"""Opt-in live checks on a disposable GitHub Windows runner. No account or driver."""
import json
import os
import re
import subprocess
import time
from pathlib import Path
from urllib.parse import urlsplit

from playwright.sync_api import Error as BrowserError, sync_playwright


class Results:
    def __init__(self):
        self.items = []

    def record(self, test, passed, details):
        self.items.append((test, passed, details))
        print(test, "OK" if passed else "UNAVAILABLE", details, flush=True)

    def publish(self):
        with open(os.environ["GITHUB_STEP_SUMMARY"], "a", encoding="utf-8") as out:
            print("### Volna on Windows — independent network observations\n", file=out)
            print("An unavailable result may be specific to the runner or provider. "
                  "No voice call, user login or system driver is involved.\n", file=out)
            print("| Check | Result | Details |\n|---|---|---|", file=out)
            for test, ok, info in self.items:
                print(f"| {test} | {'OK' if ok else 'Unavailable'} | {info} |", file=out)


class Session:
    def __init__(self, path):
        self.core = subprocess.Popen([str(path)], cwd=path.parent, stdin=subprocess.PIPE,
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
        deadline = time.monotonic() + 100
        while state["busy"]:
            if time.monotonic() > deadline:
                raise TimeoutError(action)
            time.sleep(.15)
            state = self.send("state")["state"]
        if state["error"] and action not in ("dns", "dns-test"):
            raise RuntimeError(f"Core failed to complete {action}")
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


def capture(results, label, state):
    report = state["measurements"][-1]
    hosts = [row["host"] for row in report["results"]]
    if hosts != ["www.youtube.com", "i.ytimg.com", "discord.com", "cdn.discordapp.com"]:
        raise RuntimeError("Unexpected targets")
    for row in report["results"]:
        results.record(f"{label} / {row['host']}", row["ok"],
                       f"{row['successes']}/{row['attempts']} · {row['ms']} ms · {row['detail']}")


def browser_check(results, pac):
    if not re.fullmatch(r"http://127[.]0[.]0[.]1:[1-9][0-9]{0,4}/volna[.]pac", pac):
        raise RuntimeError("Invalid PAC URL")
    with sync_playwright() as pw:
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
                results.record("Discord WebSocket", hello, "Gateway HELLO without login")
            except BrowserError as error:
                results.record("Discord WebSocket", False, type(error).__name__)
            finally:
                page.close()

            page = context.new_page()
            try:
                # Public YouTube Player API demo clip. Do not interact with consent,
                # account prompts, challenge pages or ads. Require advancing frames.
                resp = page.goto("https://www.youtube.com/watch?v=M7lc1UVf-VE",
                                 wait_until="domcontentloaded", timeout=20000)
                remote = resp.server_addr() or {}
                routed = remote.get("ipAddress") == "127.0.0.1" and remote.get("port") == urlsplit(pac).port
                played = page.evaluate("""async () => {
                    for (let n=0; n<30 && !document.querySelector("video"); ++n)
                        await new Promise(resolve => setTimeout(resolve,200));
                    const v = document.querySelector("#movie_player:not(.ad-showing) video");
                    if (!v || location.hostname !== "www.youtube.com") return false;
                    v.muted = true;
                    const first = v.currentTime;
                    v.play().catch(() => {});
                    for (let n=0; n<24; ++n) {
                        await new Promise(resolve => setTimeout(resolve,500));
                        if (!v.isConnected || document.querySelector(".ad-showing")) return false;
                        if (!v.paused && v.videoWidth && v.currentTime >= first+3 &&
                            v.getVideoPlaybackQuality().totalVideoFrames > 25) return true;
                    }
                    return false;
                }""")
                results.record("YouTube playback", played and routed,
                               f"Page HTTP {resp.status}, PAC route={routed}, decoded 3 seconds={played}")
            except BrowserError as error:
                results.record("YouTube playback", False, type(error).__name__)
            finally:
                page.close()
        finally:
            browser.close()


def run():
    if os.environ.get("GITHUB_ACTIONS") != "true" or os.name != "nt":
        raise RuntimeError("Only run this script in the dedicated hosted Windows job")
    results = Results()
    session = Session(Path("dist/app/Volna.Core.exe").resolve())
    try:
        initial = session.perform("state")
        print("Release", initial["version"])
        params = dict(profile="local", services=["youtube", "discord"])
        capture(results, "Baseline", session.perform("check", **params))
        active = session.perform("start", **params)
        if active["active"] != params:
            raise RuntimeError("Local profile did not start")
        capture(results, "Browser", session.perform("check", **params))
        browser_check(results, active["pac"])
        if not initial["proxy"]:
            params["profile"] = "secure"
            session.perform("start", **params)
            capture(results, "Encrypted DNS", session.perform("check", **params))
        plan = dict(scope="browser", dns={cat["id"]: "auto" for cat in initial["categories"]})
        test = session.perform("dns-test", **plan)
        if test["dns"]:
            raise RuntimeError("Preview changed DNS")
        for key in plan["dns"]:
            item = (test.get("preview") or {}).get(key)
            results.record("DNS / " + key, bool(item and item["passed"] == item["total"]),
                           f"{item['provider']} {item['passed']}/{item['total']}" if item else "No complete plan")
        if not initial["proxy"] and test.get("preview"):
            state = session.perform("dns", **plan)
            ok = state["scope"] == "browser" and set(state["dns"] or {}) == set(plan["dns"])
            results.record("Browser DNS applied", ok, "All five categories")
            if ok:
                capture(results, "Category DNS", session.perform("check", **params))
                if session.perform("dns-off")["dns"]:
                    raise RuntimeError("DNS was not removed")
        stopped = session.perform("stop")
        if stopped["active"] or stopped["pac"] or stopped["dns"]:
            raise RuntimeError("Profile was not removed")
    finally:
        try:
            session.close()
        finally:
            results.publish()
    if any(not passed for _, passed, _ in results.items):
        print("::warning::Some public endpoints were unavailable. See the individual network results.")


if __name__ == "__main__":
    run()
