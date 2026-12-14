"""Opt-in live checks on a disposable GitHub Windows runner. No account. The system driver requires explicit opt-in."""
import ctypes
import http.client
import ipaddress
import json
import os
import re
import socket
import ssl
import subprocess
import time
from contextlib import ExitStack
from pathlib import Path
from urllib.parse import urlsplit

from playwright.sync_api import Error as BrowserError, sync_playwright


class Results:
    def __init__(self):
        self.items = []
        self.version = "unknown"

    def record(self, test, passed, details):
        self.items.append((test, passed, details))
        print(test, "OK" if passed else "UNAVAILABLE", details, flush=True)

    def publish(self, completed):
        with open(os.environ["GITHUB_STEP_SUMMARY"], "a", encoding="utf-8") as out:
            print("### Volna on Windows — independent network observations\n", file=out)
            unavailable = sum(not ok for _, ok, _ in self.items)
            source = "workflow checkout" if os.environ.get("VOLNA_TEST_SOURCE") == "true" else "public release"
            print(f"Core {self.version} ({source}). {unavailable} of {len(self.items)} observations unavailable.\n", file=out)
            if not completed:
                print("**The test stopped early. The following observations are incomplete.**\n", file=out)
            print("An unavailable result may be specific to the runner or provider. "
                  "No voice call or user login is involved. The system engine is tested only on explicit request.\n", file=out)
            print("| Check | Result | Details |\n|---|---|---|", file=out)
            for test, ok, info in self.items:
                print(f"| {test} | {'OK' if ok else 'Unavailable'} | {info} |", file=out)


class Session:
    def __init__(self, path, *args):
        self.core = subprocess.Popen([str(path), *args], cwd=path.parent, stdin=subprocess.PIPE,
                                     stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                     encoding="utf-8", creationflags=subprocess.CREATE_NO_WINDOW)

    def send(self, action, **data):
        self.core.stdin.write(json.dumps(dict(action=action, **data)) + "\n")
        self.core.stdin.flush()
        reply = json.loads(self.core.stdout.readline())
        if reply.get("error"):
            raise RuntimeError(f"Core rejected {action}")
        return reply

    def perform(self, action, **data):
        state = self.send(action, **data)["state"]
        # A large selection can use the full six-minute foreground budget.
        timeout = 380 if len(data.get("services", ())) > 10 else 200
        deadline = time.monotonic() + (timeout if action == "tune" else 100)
        while state["busy"]:
            if time.monotonic() > deadline:
                raise TimeoutError(action)
            time.sleep(.15)
            state = self.send("state")["state"]
        if state["error"] and action not in ("dns", "dns-test"):
            # Never include arbitrary error text, addresses or paths in logs.
            code = re.search(r"(?:кодом|код Windows) (\d+)", state["error"])
            suffix = " (Windows " + code[1] + ")" if code else ""
            raise RuntimeError(f"Core failed to complete {action}" + suffix)
        if action in ("dns", "dns-test") and not state["error"]:
            plan = state["preview"] if action == "dns-test" else state["dns"]
            choices = data["dns"]
            if set(plan or {}) != set(choices):
                raise RuntimeError("Successful DNS response does not cover the requested categories")
            for category, row in plan.items():
                if row["total"] != dns_samples(state, category) or not 0 < row["passed"] <= row["total"]:
                    raise RuntimeError("Unexpected DNS sample count")
                provider, backup = row["provider"], row.get("backup")
                eligible = providers_for(state, auto=choices[category] == "auto")
                if (provider not in eligible or (backup and (backup not in eligible or backup == provider))
                        or (choices[category] != "auto" and (provider != choices[category] or backup))):
                    raise RuntimeError("Unexpected DNS provider or backup")
        return state

    def close(self):
        try:
            if not self.send("quit").get("quit") or self.core.wait(20) != 0:
                raise RuntimeError("Core did not shut down cleanly")
        finally:
            self.core.stdin.close()
            if self.core.poll() is None:
                self.core.kill()
                self.core.wait(5)


HTTPS_HOSTS = {
    "youtube": ("www.youtube.com", "i.ytimg.com"),
    "discord": ("discord.com", "cdn.discordapp.com"),
    "ai": ("chatgpt.com", "claude.ai", "gemini.google.com", "aistudio.google.com", "www.perplexity.ai"),
    "telegram": ("web.telegram.org",),
    "github": ("github.com",),
    "gitlab": ("gitlab.com",),
    "npm": ("registry.npmjs.org",),
    "pypi": ("pypi.org",),
    "cursor": ("cursor.com",),
    "copilot": ("api.githubcopilot.com",),
    "steam": ("store.steampowered.com",),
    "epic": ("store.epicgames.com",),
    "gog": ("www.gog.com",),
}


def ai_hosts(state):
    version = tuple(map(int, state["version"].split(".")))
    return HTTPS_HOSTS["ai"] if version >= (0, 2, 7) else HTTPS_HOSTS["ai"][:2]


def dns_samples(state, category):
    # DNS preview and apply do one pass. Network tuning verifies both passes.
    return len(ai_hosts(state)) if category == "ai" else 2


def verify_targets(state, services, report, player=False):
    hosts = dict(HTTPS_HOSTS, ai=ai_hosts(state))
    expected = [(key, host) for key in hosts if key in services for host in hosts[key]]
    if player:
        expected.append(("youtube", "www.youtube-nocookie.com"))
    if ([(row["service"], row["host"]) for row in report["results"]] != expected or
            report["total"] != len(expected) or report["passed"] != sum(row["ok"] for row in report["results"])):
        raise RuntimeError("Unexpected HTTPS targets or counts")
    if any(row["ok"] and row.get("problem") == "region" for row in report["results"]):
        raise RuntimeError("Regional restriction counted as HTTPS success")


def capture(results, label, state, services=("youtube", "discord")):
    report = state["measurements"][-1]
    verify_targets(state, services, report)
    for row in report["results"]:
        details = "Regional restriction reported by the site" if row.get("problem") == "region" else row["detail"]
        results.record(f"{label} / {row['host']}", row["ok"],
                       f"{row['successes']}/{row['attempts']} · {row['ms']} ms · {details}")


def check_ai_pac(pac, routed, direct):
    # Fetch only the core's local PAC, without redirects or environment proxies.
    match = re.fullmatch(r"http://127[.]0[.]0[.]1:([1-9][0-9]{0,4})/volna[.]pac", pac)
    if not match or int(match[1]) > 65535:
        raise RuntimeError("Invalid browser PAC address")
    conn = http.client.HTTPConnection("127.0.0.1", int(match[1]), timeout=5)
    try:
        conn.request("GET", "/volna.pac")
        response = conn.getresponse()
        if response.status != 200 or response.headers.get_content_type() != "application/x-ns-proxy-autoconfig":
            raise RuntimeError("Browser profile did not serve a PAC")
        script = response.read(65537)
        if len(script) > 65536:
            raise RuntimeError("Oversized PAC")
    finally:
        conn.close()
    # Evaluate the real routing function in an isolated offline renderer.
    # No navigation, credentials, DNS queries or AI conversations are needed.
    direct += ("chatgpt.com.invalid", "notclaude.ai", "www.google.com", "gemini.google.com.invalid",
               "notperplexity.ai")
    with sync_playwright() as pw:
        browser = pw.chromium.launch(channel="msedge", headless=True, chromium_sandbox=True)
        try:
            page = browser.new_context(offline=True).new_page()
            page.add_script_tag(content="function dnsDomainIs(h,s) { return h.endsWith(s); }\n" + script.decode())
            actual = page.evaluate('hosts => hosts.map(h => FindProxyForURL("https://" + h + "/", h))',
                                   list(routed + direct))
        finally:
            browser.close()
    if actual != [f"PROXY 127.0.0.1:{match[1]}"] * len(routed) + ["DIRECT"] * len(direct):
        raise RuntimeError("Incorrect PAC routes for the selected services")


def ai_discord(session, results):
    params = dict(profile="local", services=["ai", "discord"])
    try:
        started = session.perform("start", **params)
        if started["active"] != params or started["dns"]:
            raise RuntimeError("Unexpected AI and Discord profile")
        check_ai_pac(started["pac"], ai_hosts(started) + HTTPS_HOSTS["discord"], HTTPS_HOSTS["youtube"])
        results.record("Browser / AI and Discord PAC", True, "Selected sites routed, YouTube stays direct")
        checked = session.perform("check", **params)
        if (checked["active"] != params or checked["pac"] != started["pac"] or
                checked["measurements"][-1]["profile"] != params["profile"]):
            raise RuntimeError("AI and Discord selection changed during diagnostics")
        capture(results, "Browser / AI and Discord", checked, params["services"])
    finally:
        verify_stopped(session.perform("stop"))


def mixed_ai(session, results):
    # Check both directions of an override. The other AI sites must inherit
    # the base route. No external requests or DNS rules are needed.
    openai = ("chatgpt.com", "api.openai.com", "cdn.oaistatic.com", "files.oaiusercontent.com")
    claude = ("claude.ai", "api.anthropic.com")
    studio = ("aistudio.google.com", "generativelanguage.googleapis.com")
    others = ("gemini.google.com", "www.perplexity.ai")
    cases = (
        ({"ai": "local", "ai-claude": "direct", "ai-studio": "direct"},
         openai + others, claude + studio),
        ({"ai": "direct", "ai-gemini": "local", "ai-perplexity": "local"},
         others, openai + claude + studio),
    )
    try:
        for routes, routed, direct in cases:
            params = dict(profile="smart-browser", services=["ai"], routes=routes)
            started = session.perform("start", **params)
            if started["active"] != params or started["dns"] or started["scope"]:
                raise RuntimeError("Mixed AI routes or DNS changed during activation")
            check_ai_pac(started["pac"], routed, direct + HTTPS_HOSTS["youtube"] + HTTPS_HOSTS["discord"])
            results.record("Browser / AI-only PAC", True, f"Base {routes['ai']}, proxied {', '.join(routed)}")
    finally:
        verify_stopped(session.perform("stop"))


AI_LISTENER = ("127.0.0.1", 19088)


def ai_https(results, host):
    # CONNECT uses the verified PAC endpoint. TLS still authenticates the
    # public hostname. Never follow redirects, store cookies or read page text.
    conn = http.client.HTTPSConnection(*AI_LISTENER, timeout=10, context=ssl.create_default_context())
    conn.set_tunnel(host, 443)
    label = f"AI window / TLS via PAC / {host}"
    try:
        conn.connect()
        results.record(label, True, f"{conn.sock.version()} certificate and hostname verified")
        label = f"AI window / HTTPS response / {host}"
        conn.request("GET", "/welcome" if host == "aistudio.google.com" else "/", headers={"Host": host})
        with conn.getresponse() as response:
            results.record(label, 200 <= response.status < 400, f"HTTP {response.status}, no redirects followed")
    except (OSError, http.client.HTTPException) as error:
        results.record(label, False, type(error).__name__)
    finally:
        conn.close()


def ai_window(path, initial, results):
    window = Session(path, "--ai-window")
    try:
        # This protocol has no state polling. Keep stdin open until the report
        # and the subsequent PAC checks are complete. EOF cancels the probe.
        reply = window.send("ai-auto")
        report = reply["ai"]
        verify_targets(initial, ("ai",), report)
        families = reply.get("families", {})
        names = HTTPS_HOSTS["ai"]
        if not isinstance(families, dict) or not set(families).issubset(names) or any(
                family not in ("tcp4", "tcp6") for family in families.values()):
            raise RuntimeError("Unexpected AI window route")
        for row in report["results"]:
            host = row["host"]
            problem = row.get("problem", "")
            attempts, successes = row["attempts"], row["successes"]
            if (not re.fullmatch(r"[a-zA-Z]{0,16}|(?:http|proxy)_[0-9]{3}", problem) or
                    attempts != (0 if problem == "proxy" else 2) or not 0 <= successes <= attempts or
                    row["ok"] != (successes == 2) or row["ok"] == bool(problem) or
                    (row["ok"] and host not in families) or
                    (host in families and problem not in ("", "login", "challenge"))):
                raise RuntimeError("Inconsistent AI window result")
            family = {"tcp4": "IPv4", "tcp6": "IPv6"}.get(families.get(host), "no route")
            results.record(f"AI window / {host}", row["ok"],
                           f"{family} · {problem or 'ok'} · {successes}/{attempts} · {row['ms']} ms")
        if families:
            if reply.get("pac") != "http://127.0.0.1:19088/volna.pac":
                raise RuntimeError("Missing or unexpected AI window PAC")
            routed = tuple(name for name in names if name in families)
            direct = tuple(name for name in names if name not in families)
            check_ai_pac(reply["pac"], routed, direct + HTTPS_HOSTS["youtube"] + HTTPS_HOSTS["discord"])
            results.record("AI window / PAC", True, f"{len(routed)}/{len(names)} AI sites routed")
            ai_https(results, next((row["host"] for row in report["results"] if row["ok"]), routed[0]))
        elif reply.get("pac"):
            raise RuntimeError("AI window exposed a PAC without any routes")
        else:
            results.record("AI window / PAC", False, "No available IP family, HTTPS tunnel not attempted")
    finally:
        window.close()

    # Prove a new window could actually bind the same exclusive listener.
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as listener:
        listener.setsockopt(socket.SOL_SOCKET, socket.SO_EXCLUSIVEADDRUSE, 1)
        listener.bind(AI_LISTENER)
        listener.listen(1)
    results.record("AI window / exit", True, "Quit acknowledged, port 19088 available")


def playback(context, results, pac=None, label=None):
    """Same public Player API demo clip with and without Volna, no account."""
    page = context.new_page()
    media_status = set()

    def media_response(response):
        url = urlsplit(response.url)
        if (url.hostname or "").endswith(".googlevideo.com") and "videoplayback" in url.path:
            media_status.add(response.status)

    page.on("response", media_response)
    label = label or "YouTube playback / " + ("Volna" if pac else "baseline")
    try:
        # Keep consent, login, rate limits and ads intact. Do not collect page
        # text, cookies, device identifiers or signed media URLs in CI logs.
        resp = page.goto("https://www.youtube.com/watch?v=M7lc1UVf-VE",
                         wait_until="domcontentloaded", timeout=20000)
        remote = resp.server_addr() or {}
        routed = remote.get("ipAddress") == "127.0.0.1" and pac and remote.get("port") == urlsplit(pac).port
        player_button = page.locator("#movie_player:not(.ad-showing) .ytp-large-play-button")
        if player_button.count() == 1 and player_button.is_visible():
            try:
                player_button.click(timeout=2000)
            except BrowserError:
                pass  # A visible overlay may prevent playback.
        result = page.evaluate("""async () => {
            const wait = ms => new Promise(resolve => setTimeout(resolve,ms));
            if (location.hostname !== "www.youtube.com") return "redirected";
            const start = () => document.querySelector("#movie_player video");
            let first, frames, requested=false;
            for (let n=0; n<36; ++n) {
                await wait(500);
                const visible = (document.body.innerText || "").toLowerCase();
                if (visible.includes("not a bot") || visible.includes("not a robot") ||
                    visible.includes("unusual traffic")) return "human verification required";
                if (visible.includes("before you continue to youtube")) return "consent required";
                if (visible.includes("video unavailable") || visible.includes("video is unavailable"))
                    return "video unavailable";
                if (visible.includes("sign in to confirm") || visible.includes("sign in to watch"))
                    return "sign-in required";
                const player = document.querySelector("#movie_player");
                if (!player) continue;
                if (player.classList.contains("ad-showing")) return "advertisement";
                const error = (player.querySelector(".ytp-error, .ytp-error-content-wrap")?.innerText || "").toLowerCase();
                if (error.includes("bot") || error.includes("robot")) return "human verification required";
                if (error.includes("sign in")) return "sign-in required";
                if (error.includes("unavailable")) return "video unavailable";
                if (error.trim()) return "player reports an error";
                const video = start();
                if (!video) continue;
                if (video.error) return "media error " + video.error.code;
                if (!requested) {
                    requested=true;
                    video.muted=true;
                    first=video.currentTime;
                    frames=video.getVideoPlaybackQuality().totalVideoFrames;
                    video.play().catch(() => {});
                }
                if (!video.paused && video.videoWidth && video.currentTime-first>=3 &&
                    video.getVideoPlaybackQuality().totalVideoFrames-frames>25) return "3 seconds decoded";
            }
            if (document.querySelector("ytd-enforcement-message-view-model")) return "interstitial";
            const v = start();
            if (!v) return "missing player";
            return "no playback, readyState=" + v.readyState + ", networkState=" + v.networkState +
                ", paused=" + v.paused;
        }""")
        media = ", media HTTP=" + ("/".join(str(x) for x in sorted(media_status)) or "none")
        results.record(label, result == "3 seconds decoded" and (not pac or bool(routed)),
                       f"Page HTTP {resp.status}, {result}" + media + (f", PAC route={bool(routed)}" if pac else ""))
    except BrowserError as error:
        results.record(label, False, type(error).__name__)
    finally:
        page.close()


def discord_gateway(context, results, label):
    page = context.new_page()
    try:
        # A public, unauthenticated gateway hello. Never identify or join a server.
        hello = page.evaluate("""() => new Promise(resolve => {
            const ws = new WebSocket("wss://gateway.discord.gg/?v=10&encoding=json");
            const done = ok => { clearTimeout(timer); ws.close(); resolve(ok); };
            const timer = setTimeout(() => done(false), 9000);
            ws.onmessage = event => {
                try {
                    const msg = JSON.parse(event.data);
                    done(msg.op === 10 && msg.d.heartbeat_interval > 0);
                } catch { done(false); }
            };
            ws.onerror = () => done(false);
        })""")
        results.record(label, hello, "Gateway HELLO without login" if hello else "No valid Gateway HELLO")
    except BrowserError as error:
        results.record(label, False, type(error).__name__)
    finally:
        page.close()


def browser_check(results, pac):
    if not re.fullmatch(r"http://127[.]0[.]0[.]1:[1-9][0-9]{0,4}/volna[.]pac", pac):
        raise RuntimeError("Invalid PAC URL")
    with sync_playwright() as pw:
        baseline = pw.chromium.launch(channel="msedge", headless=True, chromium_sandbox=True,
                                      args=["--disable-quic", "--no-first-run",
                                            "--no-default-browser-check", "--disable-background-mode"])
        try:
            playback(baseline.new_context(), results)
        finally:
            baseline.close()
        browser = pw.chromium.launch(channel="msedge", headless=True, chromium_sandbox=True,
                                     args=["--proxy-pac-url=" + pac, "--disable-quic",
                                           "--no-first-run", "--no-default-browser-check",
                                           "--disable-background-mode"])
        try:
            context = browser.new_context()
            for site, url in (("YouTube", "https://www.youtube.com/"),
                              ("Discord", "https://discord.com/app")):
                page = context.new_page()
                try:
                    resp = page.goto(url, wait_until="domcontentloaded", timeout=20000)
                    addr = resp.server_addr() or {}
                    routed = addr.get("ipAddress") == "127.0.0.1" and addr.get("port") == urlsplit(pac).port
                    same_site = urlsplit(resp.url).hostname == urlsplit(url).hostname
                    results.record(f"Edge / {site}", resp.ok and same_site and routed,
                                   f"HTTP {resp.status}, original site={same_site}, PAC route={routed}")
                except BrowserError as error:
                    results.record(f"Edge / {site}", False, type(error).__name__)
                finally:
                    page.close()

            discord_gateway(context, results, "Discord WebSocket")
            playback(context, results, pac)
        finally:
            browser.close()


def dns_recovery(results, pac, manual=None):
    """Fail name resolution only inside two isolated Edge instances.

    The second instance gets the exact same DNS failure plus the real PAC.
    The browser profile is stopped, so only category DNS can route these names.
    """
    if not re.fullmatch(r"http://127[.]0[.]0[.]1:[1-9][0-9]{0,4}/volna[.]pac", pac):
        raise RuntimeError("Missing DNS-only PAC URL")
    hosts = manual or ("chatgpt.com", "www.youtube.com", "discord.com", "github.com", "store.steampowered.com")
    rules = ",".join(f"MAP {host} ~NOTFOUND" for host in hosts)
    failed = set()
    with sync_playwright() as pw:
        for enabled in (False, True):
            flags = ["--disable-quic", "--host-resolver-rules=" + rules, "--no-first-run",
                     "--no-default-browser-check", "--disable-background-mode"]
            if enabled:
                flags.append("--proxy-pac-url=" + pac)
            browser = pw.chromium.launch(channel="msedge", headless=True, chromium_sandbox=True, args=flags)
            try:
                context = browser.new_context()
                for host in hosts:
                    label = f"Manual DNS / {manual[host]} / {host}" if manual else f"Simulated DNS failure / {host}"
                    page = context.new_page()
                    try:
                        response = page.goto(f"https://{host}/robots.txt", wait_until="commit", timeout=12000)
                        if enabled:
                            addr = response.server_addr() or {}
                            routed = addr.get("ipAddress") == "127.0.0.1" and addr.get("port") == urlsplit(pac).port
                            original = urlsplit(response.url).hostname == host
                            ok = host in failed and routed and original and response.ok
                            results.record(label, ok,
                                           f"Direct DNS failed={host in failed}, DNS-only PAC={routed}, "
                                           f"original site={original}, HTTP {response.status}")
                    except BrowserError as error:
                        if not enabled and "ERR_NAME_NOT_RESOLVED" in str(error):
                            failed.add(host)
                        if enabled:
                            results.record(label, False,
                                           f"Direct DNS failed={host in failed}, {type(error).__name__}")
                    finally:
                        page.close()
            finally:
                browser.close()


def manual_dns_recovery(session, results):
    # No automatic fallback or browser profile. Each operator must serve its
    # own category, including when Edge cannot resolve the test name itself.
    routes = {"ai": ("chatgpt.com", "libredns"), "video": ("www.youtube.com", "digiges"),
              "chat": ("discord.com", "uncensored")}
    choices = {category: provider for category, (_, provider) in routes.items()}
    active = session.perform("dns", scope="browser", dns=choices)
    if not active["dns"]:
        results.record("Manual DNS", False, "Could not apply all three categories")
        return
    try:
        if active["active"] or active["scope"] != "browser" or any(
                row.get("backup") for row in active["dns"].values()) or {
                    k: v["provider"] for k, v in active["dns"].items()} != choices:
            raise RuntimeError("Unexpected manual DNS route")
        dns_recovery(results, active["pac"], dict(routes.values()))
    finally:
        if session.perform("dns-off")["dns"]:
            raise RuntimeError("Manual DNS was not removed")


def windows_settings():
    """Return only local fingerprints and the number of Volna leases."""
    if os.environ.get("RUNNER_ENVIRONMENT") != "github-hosted":
        raise RuntimeError("System DNS test requires a disposable runner")
    script = r"""
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$sha = [Security.Cryptography.SHA256]::Create()
function Get-Digest($value) {
    $json = ConvertTo-Json -InputObject $value -Depth 8 -Compress
    [Convert]::ToBase64String($sha.ComputeHash([Text.Encoding]::UTF8.GetBytes($json)))
}
function Get-PolicyHash($row) {
    # Include the complete policy, excluding the CIM session metadata.
    $data = [ordered]@{}
    foreach ($p in ($row.PSObject.Properties | Sort-Object Name)) {
        if ($p.Name -notmatch '^(Cim|PSComputerName$|PSShowComputerName$|RunspaceId$)') {
            $data[$p.Name] = $p.Value
        }
    }
    Get-Digest $data
}
function Get-Server($rule) {
    $addr = @($rule.NameServers) -join ','
    if ($addr -cmatch '^(?:0{1,4}:){7}0{0,3}1\z') { return '::1' }
    return $addr
}
$owned = 0
$ipv6Names = @()
$foreign = @(
    foreach ($rule in Get-DnsClientNrptRule) {
        if ($rule.DisplayName -ceq 'Volna temporary DNS' -and
            $rule.Comment -cmatch '^github[.]com/byShadow64/volna/nrpt/(?:v1|v2/(127[.]0[.]0[.][234])|v3/(::1)|v4/(127[.]0[.]0[.][1234]|::1))/[0-9a-f]{32}\z') {
            $server = if ($Matches[3]) { $Matches[3] } elseif ($Matches[2]) { '::1' } elseif ($Matches[1]) { $Matches[1] } else { '127.0.0.1' }
            if ((Get-Server $rule) -ne $server) { throw 'Unexpected lease target' }
            if ($server -eq '::1') { $ipv6Names = @($rule.Namespace) }
            $owned++
        } else { Get-PolicyHash $rule }
    }
)
$policy = @(Get-DnsClientNrptPolicy -Effective)
$effective = @($policy | ForEach-Object { Get-PolicyHash $_ })
$ipv6Count = 0
if ($ipv6Names.Count) {
    $names = @(foreach ($r in $policy) { if ((Get-Server $r) -eq '::1') { $r.Namespace } })
    foreach ($n in 'chatgpt.com','.youtube.com','discord.com','github.com','.steampowered.com') {
        if ($ipv6Names -contains $n -and $names -contains $n) { $ipv6Count++ }
    }
}
$dns = [ordered]@{
    adapters = @(Get-DnsClientServerAddress | Sort-Object InterfaceIndex, AddressFamily |
        Select-Object InterfaceIndex, AddressFamily, ServerAddresses)
    global = Get-DnsClientGlobalSetting | Select-Object SuffixSearchList, UseDevolution, DevolutionLevel
    # A static override can match today's DHCP addresses while breaking a
    # future lease. Check the configured source as well as effective values.
    static = @(
        foreach ($stack in 'Tcpip', 'Tcpip6') {
            $path = "HKLM:\SYSTEM\CurrentControlSet\Services\$stack\Parameters\Interfaces"
            if (Test-Path -LiteralPath $path) {
                Get-ChildItem -LiteralPath $path | Sort-Object PSChildName | ForEach-Object {
                    $value = (Get-ItemProperty -LiteralPath $_.PSPath).NameServer
                    if ($value) { [ordered]@{ key = $_.PSPath; servers = $value } }
                }
            }
        }
    )
}
if (!$dns.adapters.Count) { throw 'Missing DNS configuration' }
$proxy = [ordered]@{}
foreach ($hive in 'HKCU:', 'HKLM:') {
    $key = "$hive\Software\Microsoft\Windows\CurrentVersion\Internet Settings"
    if (Test-Path -LiteralPath $key) {
        $proxy[$hive] = Get-ItemProperty -LiteralPath $key |
            Select-Object ProxyEnable, ProxyServer, ProxyOverride, AutoConfigURL, AutoDetect
    }
    if (Test-Path -LiteralPath "$key\Connections") {
        $proxy["$hive\Connections"] = Get-ItemProperty -LiteralPath "$key\Connections" |
            Select-Object DefaultConnectionSettings, WinHttpSettings, WinHttpSettingsEx
    }
}
[ordered]@{
    owned = $owned
    ipv6 = $ipv6Count
    dns = Get-Digest $dns
    proxy = Get-Digest $proxy
    nrpt = Get-Digest @($foreign | Sort-Object)
    effective = Get-Digest @($effective | Sort-Object)
} | ConvertTo-Json -Compress
"""
    try:
        proc = subprocess.run(["powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script],
                              timeout=30, check=True, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
        snapshot = json.loads(proc.stdout)
    except (OSError, ValueError, subprocess.SubprocessError):
        raise RuntimeError("Could not verify local Windows settings") from None
    if not isinstance(snapshot, dict) or set(snapshot) != {"dns", "proxy", "nrpt", "effective", "owned", "ipv6"}:
        raise RuntimeError("Incomplete Windows settings snapshot")
    return snapshot


def verify_windows(before, phase, active=False):
    current = windows_settings()
    if current["owned"] != int(active):
        raise RuntimeError(f"Unexpected Windows DNS rule count {phase}")
    # The effective policy includes the application's own temporary rule.
    for key in ("dns", "proxy", "nrpt", "effective"):
        if active and key == "effective":
            continue
        if current[key] != before[key]:
            raise RuntimeError(f"Windows {key} settings changed {phase}")
    return current


def verify_stopped(state):
    if state["active"] or state["pac"] or state["dns"] or state["scope"]:
        raise RuntimeError("Stop left a profile, PAC or DNS configuration active")


def uncached_windows_a(host):
    """Use Windows NRPT without reusing answers cached by earlier Edge checks."""
    class Record(ctypes.Structure):
        # DNS_RECORDW header followed by DNS_A_DATA.
        _fields_ = [("next", ctypes.c_void_p), ("name", ctypes.c_void_p),
                    ("type", ctypes.c_uint16), ("size", ctypes.c_uint16),
                    ("flags", ctypes.c_uint32), ("ttl", ctypes.c_uint32),
                    ("reserved", ctypes.c_uint32), ("address", ctypes.c_ubyte * 4)]

    api = ctypes.WinDLL("dnsapi.dll")
    api.DnsQuery_W.argtypes = [ctypes.c_wchar_p, ctypes.c_uint16, ctypes.c_uint32, ctypes.c_void_p,
                               ctypes.POINTER(ctypes.c_void_p), ctypes.c_void_p]
    api.DnsFree.argtypes = [ctypes.c_void_p, ctypes.c_int]
    api.DnsFree.restype = None
    head = ctypes.c_void_p()
    try:
        # DNS_QUERY_BYPASS_CACHE | DNS_QUERY_NO_HOSTS_FILE. Leave the server
        # parameter unset so the Windows resolver itself selects the route.
        if api.DnsQuery_W(host + ".", 1, 0x08 | 0x40, None, ctypes.byref(head), None):
            return False
        address = head.value
        while address:
            row = Record.from_address(address)
            if row.type == 1 and row.size == 4 and ipaddress.IPv4Address(bytes(row.address)).is_global:
                return True
            address = row.next
        return False
    finally:
        if head.value:
            api.DnsFree(head, 1)  # DnsFreeRecordList


def windows_dns_conflicts(session, results, before):
    if (os.name != "nt" or os.environ.get("GITHUB_ACTIONS") != "true" or
            os.environ.get("RUNNER_ENVIRONMENT") != "github-hosted" or
            os.environ.get("VOLNA_LIVE_SYSTEM") != "true"):
        raise RuntimeError("Port tests require the opted-in hosted Windows runner")
    samples = {"ai": "chatgpt.com", "video": "www.youtube.com", "chat": "discord.com",
               "dev": "github.com", "games": "store.steampowered.com"}
    with ExitStack() as listeners:
        def reserve(address, family):
            sock = listeners.enter_context(socket.socket(family, socket.SOCK_STREAM))
            sock.setsockopt(socket.SOL_SOCKET, socket.SO_EXCLUSIVEADDRUSE, 1)
            if family == socket.AF_INET6:
                sock.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_V6ONLY, 1)
            sock.bind((address, 53))
            sock.listen(1)

        for i in range(1, 5):
            reserve(f"127.0.0.{i}", socket.AF_INET)
        try:
            check = session.perform("dns-port")
            verify_stopped(check)
            if "::1" not in check["message"]:
                raise RuntimeError("The port test did not report IPv6 fallback")
            verify_windows(before, "after an isolated port test")
            state = session.perform("dns", scope="windows", dns=dict.fromkeys(samples, "auto"))
            if (state["error"] or state["scope"] != "windows" or state["active"] or state["pac"] or
                    set(state["dns"] or {}) != set(samples)):
                raise RuntimeError("Could not activate all five categories on IPv6 loopback")
            current = verify_windows(before, "during IPv6 fallback", active=True)
            if current["ipv6"] != len(samples):
                raise RuntimeError("Missing IPv6 loopback routes in the effective Windows policy")
            for name in samples.values():
                results.record("Windows IPv6 DNS / " + name, uncached_windows_a(name),
                               "Uncached Windows A lookup, effective NRPT on ::1")
        finally:
            verify_stopped(session.perform("stop"))
            verify_windows(before, "after IPv6 fallback")
        results.record("Windows IPv6 fallback", True, "Five categories on ::1, settings restored on stop")

        # Rebinding also confirms that Volna released the IPv6 listener.
        reserve("::1", socket.AF_INET6)
        choices = {"dev": state["dns"]["dev"]["provider"]}
        try:
            blocked = session.perform("dns", scope="windows", dns=choices)
            verify_stopped(blocked)
            if "53" not in blocked["error"]:
                raise RuntimeError("Missing DNS port conflict diagnostic")
            owners = re.findall(r"\bTCP[46] [^,]*?PID (\d+)\b", blocked["error"])
            if str(os.getpid()) not in owners:
                raise RuntimeError("Missing or incorrect TCP port owner")
            if not re.search(r"TCP[46] bind (?:10013|10048)", blocked["error"]):
                raise RuntimeError("Missing socket stage or Windows error number")
            results.record("Windows DNS port conflict", True, "No rule installed, bind error and test PID confirmed")
            verify_windows(before, "after conflict on both IP versions")
            if not state["proxy"]:
                browser = session.perform("dns", scope="browser", dns=choices)
                if browser["error"] or browser["scope"] != "browser" or set(browser["dns"] or {}) != {"dev"}:
                    raise RuntimeError("Browser DNS failed while local port 53 was occupied")
                dns_recovery(results, browser["pac"], {samples["dev"]: choices["dev"]})
        finally:
            verify_stopped(session.perform("stop"))
            verify_windows(before, "after port conflict recovery")


def windows_dns(session, results, before, full_stop):
    """Exercise all teardown paths. The caller quits with the last rule active."""
    if os.environ.get("RUNNER_ENVIRONMENT") != "github-hosted":
        raise RuntimeError("System DNS test requires a disposable runner")

    def enable(provider):
        active = session.perform("dns", scope="windows", dns={"ai": provider})
        if active["error"] or active["scope"] != "windows" or set(active["dns"] or {}) != {"ai"}:
            raise RuntimeError("Windows did not apply the DNS rule")
        verify_windows(before, "while Windows DNS was active", active=True)
        return active

    try:
        active = enable("auto")
        provider = active["dns"]["ai"]["provider"]
        # Browser checks have already resolved these names. A cached answer
        # would not exercise the newly installed Windows policy.
        for host in ai_hosts(active):
            results.record("Windows DNS / " + host, uncached_windows_a(host),
                           "Uncached Windows A lookup with the temporary AI rule")
    finally:
        verify_stopped(session.perform("dns-off"))
        verify_windows(before, "after dns-off")
    results.record("Windows DNS cleanup", True, "Adapter DNS, proxy and NRPT restored after dns-off")

    # Reuse the validated operator for the mandatory category recheck.
    # No extra Windows resolver probes are needed to verify teardown.
    if full_stop:
        enable(provider)
        verify_stopped(session.perform("stop"))
        verify_windows(before, "after DNS-only stop")
        results.record("Windows DNS-only stop", True, "No profile, PAC or residual DNS policy")
    enable(provider)


PROVIDERS = ["google", "cloudflare", "quad9", "adguard", "mullvad", "controld",
             "digiges", "libredns", "uncensored"]


def providers_for(state, auto=False):
    if "dnsProviders" not in state:
        return PROVIDERS  # Releases through 1.1.0.
    entries = state["dnsProviders"]
    ids = [row["id"] for row in entries]
    if (ids[:len(PROVIDERS)] != PROVIDERS or len(set(ids)) != len(ids)
            or any(row["manual"] != bool(row["kind"]) for row in entries)):
        raise RuntimeError("Invalid DNS catalog")
    return [row["id"] for row in entries if not auto or not row["manual"]]


def provider_checks(session, results, categories):
    # Manual-only providers receive example.com in the explicit ping test.
    # Do not send sample names for all categories to opt-in Smart DNS services.
    for provider in providers_for(session.perform("state"), auto=True):
        preview = session.perform("dns-test", scope="browser", dns=dict.fromkeys(categories, provider))
        if preview["dns"]:
            raise RuntimeError("DNS preview installed a rule")
        plan = preview.get("preview") or {}
        if any(row["provider"] != provider or row.get("backup") for row in plan.values()):
            raise RuntimeError("Manual provider was not exclusive")
        passed = sum(row["passed"] for row in plan.values())
        total = sum(dns_samples(preview, category) for category in categories)
        details = f"{passed}/{total} sample names" if plan else "No complete plan returned"
        results.record(f"DoH / {provider}", passed == total, details)


def verify_browser_tune(results, params, out, previous=None):
    rows = out["measurements"] or []
    for report in rows:
        verify_targets(out, params["services"], report)
    profiles = [report["profile"] for report in rows]
    original = previous["active"] if previous else None
    label = "Browser tuning" if previous is None else "Repeat browser tuning"
    if out.get("quickCheck") is True:
        current = original["profile"] if original else "direct"
        if previous is None or profiles != [current] or out["best"] or out["plan"] is not None:
            raise RuntimeError("Unexpected quick check results")
        if any(out[key] != previous[key] for key in ("active", "dns", "scope", "pac")):
            raise RuntimeError("Quick check changed the browser profile, DNS or PAC")
        report = rows[0]
        if any(not r["ok"] or r["attempts"] != 3 or r["successes"] != 3 for r in report["results"]):
            raise RuntimeError("Quick check requires three successful attempts per selected host")
        detail = "quick check with unchanged profile, DNS and PAC"
    else:
        expected = ["direct", "local"] if out["proxy"] else ["direct", "local", "secure"]
        if profiles[:len(expected)] != expected:
            raise RuntimeError("Missing browser measurements")
        # A full retry can restore the working profile without publishing a new plan.
        if out["active"] != (out["plan"] if out["plan"] is not None else original):
            raise RuntimeError("Unconfirmed profile after tuning")
        if original and "verify-direct" in profiles and "verify-previous" not in profiles:
            raise RuntimeError("Confirmation skipped the previous browser profile")
        detail = "full tuning, " + ("verified profile" if out["plan"] else "original settings retained")

    dns = {} if out["dns"] is None else out["dns"]
    categories = params.get("dns", {})
    if not isinstance(dns, dict) or not set(dns).issubset(categories):
        raise RuntimeError("Unexpected DNS categories after tuning")
    if dns and out["scope"] != "browser":
        raise RuntimeError("Unexpected DNS scope after tuning")
    if previous and any(dns.get(key) != row for key, row in (previous["dns"] or {}).items()):
        raise RuntimeError("Repeat tuning replaced an existing DNS rule")
    if bool(out["active"] or dns) != bool(out["pac"]):
        raise RuntimeError("PAC does not match the tuned browser settings")
    replies = 0
    for category, item in dns.items():
        expected = 2 * dns_samples(out, category)
        # 1.0 adds cdn.discordapp.com to both chat rounds in this scenario.
        # The standalone DNS preview and earlier releases use fixed samples.
        if (category == "chat" and "discord" in params["services"] and
                tuple(map(int, out["version"].split("."))) >= (1, 0, 0)):
            expected += 2
        if item["passed"] != expected or item["total"] != expected or item["provider"] not in providers_for(out, auto=True):
            raise RuntimeError("Unverified DNS selection after tuning")
        replies += expected
        backup = item.get("backup")
        if backup and (backup not in providers_for(out, auto=True) or backup == item["provider"]):
            raise RuntimeError("Unexpected DNS backup after tuning")
    if categories:
        selected = (f"{len(dns)}/{len(categories)} categories selected, {replies}/{replies} DNS replies"
                    if dns else "System DNS retained for all categories")
        results.record(label + " / DNS", True, selected)
    completed = sum(row["successes"] for report in rows for row in report["results"])
    attempts = sum(row["attempts"] for report in rows for row in report["results"])
    results.record(label, completed == attempts and attempts > 0,
                   f"{completed}/{attempts} HTTPS replies, {detail}")


def tune(session, results, params, combined, repeat=True):
    if combined:
        categories = ("ai", "video", "chat", "dev", "games")
        params = dict(params, scope="browser", dns=dict.fromkeys(categories, "auto"))
    if repeat:
        # The same local network generation must reach both requests.
        params = dict(params, network=0)
    try:
        first = session.perform("tune", **params)
        verify_browser_tune(results, params, first)
        if repeat:
            second = session.perform("tune", **params)
            verify_browser_tune(results, params, second, first)
    finally:
        verify_stopped(session.perform("stop"))


def system_media(results):
    # Separate the public Discord handshake from a strictly local media test.
    # No account, external peer, real microphone, camera, STUN or TURN server.
    with sync_playwright() as pw:
        browser = pw.chromium.launch(channel="msedge", headless=True, chromium_sandbox=True)
        try:
            context = browser.new_context()
            discord_gateway(context, results, "System / Discord WebSocket")
            context.close()
            page = browser.new_context().new_page()
            try:
                # WebCodecs needs a secure context. Serve a blank loopback origin
                # entirely inside Playwright, with no listener or HTTP traffic.
                page.route("**/*", lambda route: route.fulfill(content_type="text/html", body="<!doctype html>"))
                page.goto("http://127.0.0.1/")
                stats = page.evaluate("""async () => {
                    const a = new RTCPeerConnection({iceServers: []});
                    const b = new RTCPeerConnection({iceServers: [], encodedInsertableStreams: true});
                    // Feed 20 ms frames of 500 Hz PCM without any audio hardware.
                    const source = new MediaStreamTrackGenerator({kind: "audio"});
                    const writer = source.writable.getWriter();
                    const tone = Float32Array.from({length: 960}, (_, i) => 0.5 * Math.sin(i * Math.PI / 48));
                    const wait = n => new Promise(resolve => setTimeout(resolve, n));
                    let running = true, sending, energy = 0, samples = 0, decoded = 0, failed = false;
                    async function sendAudio() {
                        for (let timestamp = 0; running; timestamp += 20000) {
                            const pcm = new AudioData({format: "f32", sampleRate: 48000,
                                numberOfFrames: tone.length, numberOfChannels: 1, timestamp, data: tone});
                            try { await writer.write(pcm); }
                            finally { pcm.close(); }
                            await wait(20);
                        }
                    }
                    // A VM without a playback device can leave the native audio
                    // renderer idle. Decode the remote Opus payloads directly.
                    const decoder = new AudioDecoder({
                        error: () => { failed = true; },
                        output: pcm => {
                            try {
                                const channel = new Float32Array(pcm.numberOfFrames);
                                pcm.copyTo(channel, {planeIndex: 0, format: "f32-planar"});
                                for (const sample of channel) energy += sample * sample;
                                samples += channel.length;
                                decoded++;
                            } finally { pcm.close(); }
                        }
                    });
                    decoder.configure({codec: "opus", sampleRate: 48000, numberOfChannels: 1});
                    function decodeOpus(frame, controller) {
                        if (running && frame.data.byteLength) {
                            decoder.decode(new EncodedAudioChunk({type: "key", data: frame.data,
                                timestamp: Math.round(frame.timestamp * 1000 / 48)}));
                        }
                        controller.enqueue(frame);
                    }
                    const canvas = document.createElement('canvas');
                    canvas.width=160; canvas.height=90;
                    const ctx = canvas.getContext("2d");
                    let frame=0;
                    const paint = setInterval(() => {
                        ctx.fillStyle = (++frame % 2) ? '#1988aa' : '#4ddd80';
                        ctx.fillRect(0,0,160,90);
                    }, 65);
                    const stream = canvas.captureStream(15);
                    async function description(pc, offer) {
                        await pc.setLocalDescription(offer);
                        for (let n=0; n<40 && pc.iceGatheringState!=="complete"; n++) await wait(50);
                        return pc.localDescription;
                    }
                    try {
                        const audioSender = a.addTrack(source);
                        const codecs = RTCRtpSender.getCapabilities("audio").codecs
                            .filter(c => c.mimeType.toLowerCase() === "audio/opus");
                        if (!codecs.length) throw new Error("Missing Opus");
                        a.getTransceivers().find(t => t.sender === audioSender).setCodecPreferences(codecs);
                        sending = sendAudio();
                        a.addTrack(stream.getVideoTracks()[0]);
                        const sink = document.createElement('video');
                        sink.muted = true; sink.autoplay = true;
                        sink.srcObject = new MediaStream();
                        b.ontrack = e => {
                            const {readable, writable} = e.receiver.createEncodedStreams();
                            let frames = readable;
                            if (e.track.kind === "video") sink.srcObject.addTrack(e.track);
                            else frames = readable.pipeThrough(new TransformStream({transform: decodeOpus}));
                            frames.pipeTo(writable).catch(() => { if (running) failed = true; });
                        };
                        await b.setRemoteDescription(await description(a,await a.createOffer()));
                        await a.setRemoteDescription(await description(b,await b.createAnswer()));
                        let audio=0, video=0, udp=false;
                        for (let n=0;n<40;n++) {
                            await wait(250);
                            const stats = await b.getStats();
                            for (const r of stats.values()) {
                                if (r.type==="inbound-rtp" && r.kind==="audio")
                                    audio=r.packetsReceived;
                                if (r.type==="inbound-rtp" && r.kind==="video") video=r.framesDecoded||0;
                                if (r.type==="candidate-pair" && r.state==="succeeded" && r.nominated)
                                    udp=stats.get(r.localCandidateId)?.protocol==="udp";
                            }
                            // Opus can decode digital silence to tiny nonzero
                            // floats. Require mean square above -40 dBFS.
                            if (failed || (audio>=50 && energy>samples*0.0001 && video>=20 && udp)) break;
                        }
                        return {audio, video, udp, decoded, failed, energy: samples ? energy / samples : 0};
                    } finally {
                        running = false;
                        clearInterval(paint);
                        await sending;
                        await writer.close();
                        a.close(); b.close();
                        if (decoder.state !== "closed") decoder.close();
                        stream.getTracks().forEach(t=>t.stop());
                    }
                }""")
                passed = (stats["audio"] >= 50 and stats["energy"] > 0.0001 and stats["video"] >= 20
                          and stats["udp"] and not stats["failed"])
                results.record("System / local WebRTC", passed,
                               f"UDP={stats['udp']}, {stats['audio']} audio packets, "
                               f"{stats['decoded']} decoded Opus frames, mean square={stats['energy']:.4g}, "
                               f"{stats['video']} decoded video frames. "
                               "Local peers only, no Discord call.")
            except BrowserError as error:
                results.record("System / local WebRTC", False, type(error).__name__)
        finally:
            browser.close()


def ai_client_tls(results):
    # A separate Windows process checks only TLS with normal certificate and
    # hostname validation. No login, cookies, app tokens or messages.
    context = ssl.create_default_context()
    context.set_alpn_protocols(["h2", "http/1.1"])
    # Vendor allowlists include both desktop names. Distinguish an
    # unavailable optional hostname from the web, auth and streaming paths.
    for host in ("desktop.chat.openai.com", "desktop.chatgpt.com", "chatgpt.com",
                 "auth.openai.com", "ws.chatgpt.com", "api.openai.com",
                 "claude.ai", "api.anthropic.com", "api2.cursor.sh", "api3.cursor.sh",
                 "api4.cursor.sh", "marketplace.visualstudio.com"):
        label = "System / AI client TLS / " + host
        try:
            with socket.create_connection((host, 443), timeout=5) as raw:
                with context.wrap_socket(raw, server_hostname=host) as stream:
                    protocol = stream.selected_alpn_protocol() or "no ALPN"
                    results.record(label, True, f"{stream.version()} verified, {protocol}, no login")
        except OSError as error:
            results.record(label, False, type(error).__name__)

    # The two GitHub endpoints below are public health checks for Copilot
    # completion and chat. No account-dependent URLs or redirects.
    for host in ("copilot-proxy.githubusercontent.com", "api.githubcopilot.com"):
        label = "System / VS Code Copilot / " + host
        conn = http.client.HTTPSConnection(host, timeout=6, context=ssl.create_default_context())
        try:
            conn.request("GET", "/_ping")
            with conn.getresponse() as response:
                results.record(label, response.status == 200, f"HTTP {response.status}, public health check")
        except (OSError, http.client.HTTPException) as error:
            results.record(label, False, type(error).__name__)
        finally:
            conn.close()


def expanded_checks(session, results):
    """One public request per catalog target, no cookies, credentials or account."""
    services = ["youtube", "discord", "telegram", "chatgpt", "claude", "gemini", "studio",
                "perplexity", "github", "gitlab", "npm", "pypi", "cursor", "copilot",
                "steam", "epic", "gog", "site:example.org"]
    symptoms = dict.fromkeys(services, "app")
    symptoms.update(discord="voice", youtube="video")
    state = session.perform("check", services=services, profile="local", symptoms=symptoms)
    report = state["measurements"][0]
    rows = report["results"]
    if (state["active"] or len(rows) != 34 or set(r["service"] for r in rows) != set(services)
            or len(set((r["service"], r["host"]) for r in rows)) != len(rows)
            or {r["kind"] for r in rows} != {"tls", "gateway", "image", "player", "https"}):
        raise RuntimeError("The live symptom check did not cover the expected targets")
    for row in rows:
        results.record(f"Survey / {row['kind']} / {row['host']}", row["ok"],
                       f"{row['ms']} ms" if row["ok"] else row.get("problem", "no response"))


def automatic_system(session, results, before):
    # First use on the hosted VM must not require a separate installation.
    params = dict(services=["github"], profile="split", network=0,
                  networkKey="c" * 64, symptoms={"github": "app"})
    try:
        state = session.perform("tune", **params)
        if not state["ready"] or not state["measurements"]:
            raise RuntimeError("First system auto-tune did not install and measure")
        direct = state["measurements"][0]
        if (direct["profile"] != "direct" or direct["total"] != 2 or
                any(r["attempts"] != 3 for r in direct["results"])):
            raise RuntimeError("First system auto-tune dropped a service or symptom")
        results.record("First system auto-tune", True, "Engine prepared and two targets tested")
        if state.get("autoManaged"):
            if state.get("autoServices") != ["github"] or state.get("autoScope") != "windows":
                raise RuntimeError("Wrong automatic profile scope")
            # A repair request must use the previous, validated service list.
            repaired = session.perform("tune", repair=True, **params)
            if not repaired.get("autoManaged") or not repaired.get("measurements"):
                raise RuntimeError("Recheck lost the managed session")
            results.record("System auto profile check", True, "Rechecked the automatic session")
    finally:
        stopped = session.perform("stop")
        verify_stopped(stopped)
        if stopped.get("autoManaged"):
            raise RuntimeError("Automatic profile stayed enabled after stop")
        verify_windows(before, "after automatic system trial")
        session.perform("forget-networks")


def select_all_report(results, state, report, attempts, player, health=False):
    verify_targets(state, list(HTTPS_HOSTS), report, player)
    if report["total"] != (20 if player else 19):
        raise RuntimeError("Select All did not measure every default target")
    phase = "health" if health else report["profile"]
    for row in report["results"]:
        successes = row["successes"]
        if (row["attempts"] != attempts or not 0 <= successes <= attempts or
                row["ok"] != (successes > attempts // 2)):
            raise RuntimeError("Select All returned an incomplete probe series")
        if not health and row["service"] not in ("youtube", "discord"):
            continue
        # A completed probe that the site declined is an observation, not
        # a broken harness. Never publish page content, URLs or local errors.
        detail = f"{successes}/{attempts} · {row['ms']} ms"
        problem = row.get("problem", "")
        if re.fullmatch("[a-z-]{1,32}", problem):
            detail += " · " + problem
        results.record(f"Select All / {phase} / {row['host']}", row["ok"], detail)


def select_all_system(session, results, before, player):
    # Match SurveyDraft.Services and Overview.Selected on a fresh install:
    # 17 cards, five automatic AI choices grouped under "ai", no custom sites.
    services = list(HTTPS_HOSTS)
    dns = dict.fromkeys(("ai", "video", "chat", "dev", "games"), "auto")
    params = dict(services=services, profile="split", network=0, networkKey="d" * 64,
                  scope="windows", dns=dns)
    if player:
        params["symptoms"] = {"youtube": "auto"}
    try:
        tuned = session.perform("tune", **params)
        reports = tuned["measurements"] or []
        profiles = [report["profile"] for report in reports]
        if (not tuned["ready"] or tuned["tested"] != services or
                profiles[:4] != ["direct", "split", "reverse", "combined"] or
                any(p not in ("verify-direct", "verify-candidate", "smart-system") for p in profiles[4:])):
            raise RuntimeError("Select All skipped a service or system profile")
        for i, report in enumerate(reports):
            select_all_report(results, tuned, report, 3 if i < 4 else 5, player)
        active = tuned["active"]
        selected = tuned["dns"] or {}
        if (active != tuned["plan"] or tuned["pac"] or not set(selected).issubset(dns)
                or set(tuned.get("autoDns", [])) != set(selected)
                or tuned["scope"] != ("windows" if selected else "")):
            raise RuntimeError("Select All applied unconfirmed settings")
        if active and (active["profile"] != "smart-system" or active["services"] != services
                       or not set(services).issubset(active["routes"])):
            raise RuntimeError("Select All lost a route")
        if tuned.get("autoManaged"):
            if tuned.get("autoServices") != services or tuned.get("autoScope") != "windows":
                raise RuntimeError("Select All changed the automatic scope")
        elif active or selected or reports[0]["passed"]:
            raise RuntimeError("Select All lost automatic management")
        routes = active["routes"] if active else dict.fromkeys(services, "direct")
        if not set(routes.values()).issubset(profiles[:4]):
            raise RuntimeError("Select All applied a route it did not test")
        results.record("Select All / system", True,
                       f"17 services, {reports[0]['total']} targets per pass, {len(selected)}/5 DNS overrides, "
                       f"YouTube {routes['youtube']}, Discord {routes['discord']}")
        verify_windows(before, "after Select All", active=bool(selected))

        # Exercise the actual final configuration with Edge's default transport.
        with sync_playwright() as pw:
            browser = pw.chromium.launch(channel="msedge", headless=True, chromium_sandbox=True)
            try:
                context = browser.new_context()
                playback(context, results, label="Select All / YouTube playback")
                discord_gateway(context, results, "Select All / Discord WebSocket")
            finally:
                browser.close()

        # Health checks inherit the selected symptoms from the managed core.
        check = dict(active or {"profile": "split", "services": services}, network=0)
        if player and not tuned.get("autoManaged"):
            check["symptoms"] = params["symptoms"]
        health = session.perform("check", **check)
        keys = ("active", "autoManaged", "autoServices", "autoScope", "autoDns", "dns", "scope", "pac")
        if (any(health.get(key) != tuned.get(key) for key in keys) or health["tested"] != services or
                len(health["measurements"] or []) != 1 or
                health["measurements"][0]["profile"] != (active["profile"] if active else "direct")):
            raise RuntimeError("Select All changed settings or lost targets during the health check")
        select_all_report(results, health, health["measurements"][0], 1, player, health=True)
    finally:
        stopped = session.perform("stop")
        verify_stopped(stopped)
        verify_windows(before, "after Select All stop")
        reset = session.perform("forget-networks")
        if (any(stopped.get(key) for key in ("autoManaged", "autoServices", "autoScope", "autoDns"))
                or reset.get("memoryNetworks") or reset.get("memoryChoices")):
            raise RuntimeError("Select All left automatic settings or history behind")
        results.record("Select All / stop", True, "Windows settings restored, automatic session and history cleared")


def system_profile(session, results, combined=False):
    """Use only the published app's normal installer and start/stop controls."""
    if os.environ.get("RUNNER_ENVIRONMENT") != "github-hosted":
        raise RuntimeError("System profile requires a disposable runner")
    if not session.perform("state")["supported"]:
        raise RuntimeError("Runner has no Windows administrator rights")
    installed = session.perform("install")
    if not installed["ready"]:
        raise RuntimeError("Engine did not pass its file checks")
    results.record("System installation", True, "Verified " + installed["engine"])
    services = ["youtube", "discord"] + (["ai"] if combined else [])
    params = dict(profile="split", services=services)
    try:
        started = session.perform("start", **params)
        if started["active"] != params:
            raise RuntimeError("System profile did not start")
        results.record("System start", True, "Standard app controls")
        checked = session.perform("check", **params)
        if checked["active"] != params or checked["measurements"][-1]["profile"] != params["profile"]:
            raise RuntimeError("System profile stopped during HTTPS checks")
        capture(results, "System", checked, services)
        if combined:
            categories = dict.fromkeys(("ai", "video", "chat", "dev", "games"), "auto")
            # Repeat the same operation as Auto for all -> Check and apply
            # while the desktop profile is using the system engine.
            for attempt in range(2):
                applied = session.perform("dns", scope="windows", dns=categories)
                if (applied["active"] != params or applied["error"] or applied["scope"] != "windows"
                        or set(applied["dns"] or {}) != set(categories)):
                    raise RuntimeError(f"All-category DNS activation {attempt + 1} failed with the system profile")
                port = session.perform("dns-port")
                if port["active"] != params or port["dns"] != applied["dns"] or "53" not in port["message"]:
                    raise RuntimeError("Port check disrupted active DNS or system profile")
            results.record("System and Windows DNS", True, "All five categories applied twice with all three services active")
            capture(results, "System with category DNS", session.perform("check", **params), services)
            ai_client_tls(results)
            if os.environ.get("VOLNA_TEST_CLIENTS") == "true":
                # Never turn the absence of an installed app into a pass.
                # A window check is independent from TLS or account access.
                for script in ("check-ai-desktop.ps1", "check-ai-editors.ps1"):
                    subprocess.run(["powershell.exe", "-NoProfile", "-NonInteractive", "-File",
                                    str(Path(__file__).with_name(script))], check=True, timeout=320)
        system_media(results)
        if session.perform("state")["active"] != params:
            raise RuntimeError("System profile stopped during media checks")
    finally:
        if session.perform("stop")["active"]:
            raise RuntimeError("System profile remained active")
    results.record("System stop", True, "Core confirmed process exit")


def run():
    if (os.name != "nt" or os.environ.get("GITHUB_ACTIONS") != "true"
            or os.environ.get("RUNNER_ENVIRONMENT") != "github-hosted"
            or os.environ.get("GITHUB_EVENT_NAME") != "workflow_dispatch"):
        raise RuntimeError("Only run this script in the dedicated hosted Windows job")
    results = Results()
    before_windows = windows_settings()
    if before_windows["owned"]:
        raise RuntimeError("Unexpected preexisting Volna rules")
    completed = quit_with_dns = False
    path = Path("dist/app/Volna.Core.exe").resolve()
    session = Session(path)
    try:
        initial = session.perform("state")
        if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", initial["version"]):
            raise RuntimeError("Unexpected core version")
        results.version = initial["version"]
        print("Core version", results.version)
        # A workflow run can also download the previous public release.
        full_stop = initial["version"] not in ("0.1.0", "0.2.0", "0.2.1")
        version = tuple(map(int, initial["version"].split(".")))
        params = dict(profile="local", services=["youtube", "discord"])
        capture(results, "Baseline", session.perform("check", **params))
        if version >= (0, 3, 0):
            expanded_checks(session, results)
        if version >= (0, 2, 3):
            ai_discord(session, results)
        if version >= (0, 2, 7):
            mixed_ai(session, results)
            ai_window(path, initial, results)
        active = session.perform("start", **params)
        if active["active"] != params:
            raise RuntimeError("Local profile did not start")
        checked = session.perform("check", **params)
        capture(results, "Browser", checked)
        if version >= (0, 2, 5):
            # The hub can reuse the same PAC URL even after a restart. A real
            # profile switch also clears the last check, so verify both.
            repeated = session.perform("start", **params)
            if (not active["pac"] or repeated["measurements"] != checked["measurements"] or
                    any(repeated[key] != active[key] for key in ("active", "dns", "scope", "pac"))):
                raise RuntimeError("Repeating browser start changed the profile, DNS, PAC or last check")
            results.record("Repeat browser start", True, "Local profile, PAC and last check retained")
        browser_check(results, active["pac"])
        if not initial["proxy"]:
            params["profile"] = "secure"
            session.perform("start", **params)
            capture(results, "Encrypted DNS", session.perform("check", **params))
        plan = dict(scope="browser", dns={cat["id"]: "auto" for cat in initial["categories"]})
        if initial["version"] not in ("0.1.0", "0.2.0"):
            provider_checks(session, results, plan["dns"])
            if "pings" in initial:
                before = session.perform("state")
                ping = session.perform("dns-ping")
                if any(ping[key] != before[key] for key in ("dns", "preview", "active", "pac")):
                    raise RuntimeError("DNS latency check changed the active configuration")
                if [row["provider"] for row in ping["pings"]] != providers_for(initial):
                    raise RuntimeError("Missing or repeated DNS provider")
                for row in ping["pings"]:
                    results.record("DNS latency / " + row["provider"], row["passed"] == row["total"] == 3,
                                   f"{row['passed']}/{row['total']}, {row['ms']} ms")
        test = session.perform("dns-test", **plan)
        if test["dns"]:
            raise RuntimeError("Preview changed DNS")
        for key in plan["dns"]:
            item = (test.get("preview") or {}).get(key)
            info = "No complete plan"
            if item:
                info = f"{item['provider']} {item['passed']}/{item['total']}"
                if item.get("backup"):
                    if item["provider"] == item["backup"]:
                        raise RuntimeError("DNS backup equals primary")
                    info += f", backup {item['backup']}"
            results.record("DNS / " + key, bool(item and item["passed"] == item["total"]), info)
        if not initial["proxy"] and test.get("preview"):
            state = session.perform("dns", **plan)
            ok = (not state["error"] and state["scope"] == "browser"
                  and set(state["dns"] or {}) == set(plan["dns"]))
            results.record("Browser DNS applied", ok, "All five categories" if ok else "Application failed")
            if ok:
                capture(results, "Category DNS", session.perform("check", **params))
                stopped = session.perform("stop")
                if full_stop:
                    verify_stopped(stopped)
                    verify_windows(before_windows, "after browser profile and DNS stop")
                    results.record("Browser profile and DNS stop", True, "Profile, PAC and category DNS disabled")
                    choices = {k: v["provider"] for k, v in state["dns"].items()}
                    dns_only = session.perform("dns", scope="browser", dns=choices)
                    if (dns_only["error"] or dns_only["active"] or dns_only["scope"] != "browser" or
                            {k: v["provider"] for k, v in (dns_only["dns"] or {}).items()} != choices):
                        raise RuntimeError("Could not re-enable browser DNS without a profile")
                else:
                    dns_only = stopped
                    if dns_only["active"] or dns_only["dns"] != state["dns"]:
                        raise RuntimeError("Unexpected legacy DNS stop behavior")
                dns_recovery(results, dns_only["pac"])
                verify_stopped(session.perform("dns-off"))
                if "pings" in initial:
                    manual_dns_recovery(session, results)
        verify_stopped(session.perform("stop"))
        tune(session, results, params, combined=full_stop, repeat=version >= (0, 2, 5))
        if os.environ.get("VOLNA_LIVE_SYSTEM") == "true":
            if version >= (0, 3, 0):
                automatic_system(session, results, before_windows)
            if version >= (1, 0, 0):
                select_all_system(session, results, before_windows, player=version >= (1, 1, 0))
            system_profile(session, results, combined=version >= (0, 2, 3))
            if initial["supported"] and version >= (0, 2, 3):
                verify_stopped(session.perform("state"))
                verify_windows(before_windows, "after stopping profile and all five DNS categories")
                windows_dns_conflicts(session, results, before_windows)
        if initial["supported"]:
            windows_dns(session, results, before_windows, full_stop)
            quit_with_dns = True
        completed = True
    finally:
        cleanup = False
        try:
            try:
                session.close()
            finally:
                verify_windows(before_windows, "after core exit")
            if quit_with_dns:
                results.record("Exit with Windows DNS", True, "Adapter DNS, proxy and NRPT restored after quit")
            cleanup = True
        finally:
            results.publish(completed and cleanup)
    if any(not passed for _, passed, _ in results.items):
        print("::warning::Some public endpoints were unavailable. See the individual network results.")


if __name__ == "__main__":
    run()
