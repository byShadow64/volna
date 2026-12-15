[Русский](README.md) · **English** · [Roadmap](https://github.com/byShadow64/volna/blob/v1.1.4/docs/ROADMAP.md)

<p align="center">
  <img src="docs/volna-en.svg" width="100%" alt="Volna">
</p>

<p align="center">
  <a href="https://github.com/byShadow64/volna/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/byShadow64/volna?label=release&amp;color=235df5"></a>
  <a href="https://github.com/byShadow64/volna/actions/workflows/ci.yml"><img alt="Windows and Linux tests" src="https://github.com/byShadow64/volna/actions/workflows/ci.yml/badge.svg?branch=main"></a>
  <img alt="Windows 10 and 11 x64" src="https://img.shields.io/badge/Windows-10%20%2F%2011%20x64-235df5">
  <a href="go.mod"><img alt="Go version" src="https://img.shields.io/github/go-mod/go-version/byShadow64/volna?color=087f96"></a>
</p>

<p align="center">
  <strong><a href="https://github.com/byShadow64/volna/releases/latest">Download for Windows</a></strong>　·　
  <a href="#quick-start">Quick start</a>　·　
  <a href="#ai-access">AI access</a>　·　
  <a href="#auto-tune">Auto-tune</a>　·　
  <a href="#dns-by-category">DNS</a>　·　
  <a href="CHANGELOG.md">Changelog</a>
</p>

**Volna** finds connection settings for your Windows PC. Select a site or app and describe the problem. Volna compares direct access, DNS providers and connection profiles, then retests the chosen routes. Auto-tune works without a server of your own.

Volna includes checks for 17 services. Add up to four more sites by typing a hostname or choosing from 20 suggestions in the [site catalog](#site-catalog). Regular profiles leave your public IP unchanged. A site may still refuse access based on your region or account.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/dark-en.png">
  <img src="docs/panel-en.png" width="100%" alt="Volna overview with service selection and network checks">
</picture>

[1.1.4 release notes](https://github.com/byShadow64/volna/releases/tag/v1.1.4) · [Auto-tune results](#auto-tune-results) · [Third-party components](THIRD_PARTY.md) · [Security](SECURITY.md)

## Quick start

Volna supports Windows 10 x64 (version 1903 or later) and Windows 11 x64. You need .NET Framework 4.8 or 4.8.1.

1. Download `Volna-1.1.4-windows-amd64.zip` and `SHA256SUMS.txt` from [release 1.1.4](https://github.com/byShadow64/volna/releases/tag/v1.1.4). [Verify the ZIP file’s SHA-256 checksum](SECURITY.md#установка-и-права). Volna executables have no Authenticode signature.
2. **Extract the entire ZIP** into a new folder. Keep `Volna.exe` next to the `app` folder. When you open `Volna.exe`, Windows asks for administrator privileges. Choose **No** for a separate browser window, or hold **Shift** while opening Volna to skip the prompt. Choose **Yes** for [System mode](#system-mode) or Windows DNS rules.
3. Click **Auto-tune** on Overview. In **What isn’t working?** select services and optionally describe the symptoms. Click **Auto-tune** to start. For manual setup, open **Profiles**, select a mode and click **Enable**.
4. In **Browser** mode, click **Open sites** for a separate Edge or Chrome window. In **System** mode open the app you normally use. Click the mode below the power button to open **Profiles**.
5. Go to **Diagnostics → Quality** and click **Test services**. Choose a service to see its results. For YouTube, you can [test playback](#connection-quality). Use the gear icon to switch languages or disable animations.

<details>
<summary>Optional ZIP provenance check with GitHub CLI</summary>

Run this command in the download folder.

```sh
gh attestation verify Volna-1.1.4-windows-amd64.zip --repo byShadow64/volna
```

This verifies that the ZIP came from a GitHub Actions build in the project repository. [How to verify the tag and workflow](SECURITY.md#происхождение-сборки).

</details>

Turn on **AI** to include ChatGPT, Claude, Gemini, Google AI Studio and Perplexity. **Auto-tune** chooses a profile for each of the five sites independently. **Open sites** opens a ChatGPT tab. Volna’s regular profiles leave your public IP address unchanged. To check just these five sites in a separate window without renting a server, choose [AI access](#ai-access).

**Connected** means a profile is running. **Direct** after tuning means Volna kept the direct route. Service rows show the active route, DNS, latest checks and latency. A dash means no measurement is available.

**Download** and **Upload** show combined traffic on the primary Windows network interface. Volna reads local counters once a second while the window is visible. **Diagnostics** charts the last 1, 5 or 15 minutes. **Latency** is the median duration of successful checks, including connection setup.

Click or press **Esc** to skip the [startup animation](https://raw.githubusercontent.com/byShadow64/volna/v1.1.0/docs/intro.mp4). You can turn it off independently of other animations under **⚙ → On startup**. If Windows animations are off or high contrast is on, Volna opens the main window immediately.

On Windows 11, the title bar matches Volna’s theme colors. In dark mode, supported Windows 10 builds use the system’s dark title bar. With high contrast enabled, Windows controls the title bar colors.

### Starting and closing Volna

- In **⚙ → Settings & help**, you can turn off **Request administrator rights on startup**. Browser mode and update installation work with standard user privileges.
- **Start with Windows** is off by default. When enabled, Volna appears in the system tray after you sign in, skipping the startup animation and the administrator prompt. You still start profiles and DNS rules manually.
- **Stop** turns off the profile and Volna’s DNS rules. It works when only DNS is active and also closes the **AI access** window. To switch profiles while connected, choose **Profiles → Apply**. If only DNS is active, **Profiles → Enable** adds a profile.
- Click **×** or press **Alt+F4**, then choose **Stop and exit** to disconnect or **Minimize to tray** to keep the connection active. Press **Esc** to cancel. Close the browser window separately.
- Click the Volna tray icon to restore the window. Right-click it to open the exit menu. If Windows cannot add the tray icon, the window stays visible.

The shield indicates administrator privileges. While connected, the wave moves on **Overview** and pauses on other tabs, in the tray and when minimized.

| Feature | Browser | System |
| --- | --- | --- |
| Where it works | A separate Edge or Chrome window, or a browser configured with a PAC URL | Windows applications |
| Administrator privileges | Not required | Required |
| Network engine | Built in, no external driver | winws2 from zapret2 v1.0.8 with WinDivert |
| Profile coverage | HTTPS and WSS on port 443 | TLS, QUIC and the first packets of Discord voice connections |
| DNS by category | In the separate browser window | Temporary Windows Name Resolution Policy Table (NRPT) rules |

### System mode

Choose this mode for the Discord desktop app and your regular browser windows. Volna starts winws2 with the WinDivert driver and rules for your selected services. For Discord, these rules also cover the initial exchange when a voice connection starts. Test call quality in Discord itself. Your public IP address stays the same.

1. Stop the profile, turn off Volna’s DNS rules and wait for any checks to finish. On **Profiles**, select **System → Restart** and accept the User Account Control (UAC) prompt. You can also start `Volna.exe` as administrator.
2. The system engine is bundled. Auto-tune verifies and installs its files on first use without contacting GitHub. For a manual start, click **Install** first.
3. Stop any other instances of winws or winws2. Select your services and click **Auto-tune**, or start a profile manually.

After an update, Volna starts with standard privileges. **Restart** asks Windows for administrator privileges through `runas`. If you cancel the prompt, Volna keeps the original window open and does not ask again.

If the new process starts without administrator privileges (code 740), Volna retries once through Windows Explorer. The original window closes only after the new window and core confirm administrator privileges. If you use a different administrator account and your service selection is unavailable, Volna opens **System** mode without running Auto-tune and asks you to select the services again.

If the engine fails, Volna tries to restart it once. Keep your security software enabled when installing the driver. See [component sources](THIRD_PARTY.md) for details.

### Browser mode

**Open sites** launches a separate Edge or Chrome profile with its own history and cookies. If only browser DNS is active, the button reads **Open browser**.

To configure another browser manually, click **Copy PAC** and paste the URL into the browser’s automatic proxy configuration field. When Volna runs as administrator, **PAC URL** appears in place of the button that opens websites.

After restarting Volna or changing services or DNS categories, close all Volna browser windows and reopen them. If you configured the PAC URL manually, update it as well. Remove it from your browser settings when you finish.

The proxy auto-configuration (PAC) script sends requests for selected domains through a local proxy on `127.0.0.1`. The browser validates website certificates. Volna leaves the system proxy settings and certificate store unchanged.

[How Volna chooses an IP address when connections are slow or fail](docs/ARCHITECTURE.md#проверка-задержки-и-устойчивости)

## AI access

**Profiles → AI access** opens a separate window with standard user privileges. The button is available in both **Browser** and **System** modes, even with the **AI** switch off. Start with **Auto**. You only need Edge or Chrome, with no VPS or external proxy.

### Auto

1. Leave **Auto** selected and click **Check sites**. Volna runs two rounds of HTTPS checks for ChatGPT, Claude, Gemini, Google AI Studio and Perplexity over IPv4 and IPv6. It selects an address family for each site independently.
2. Hover over a result to compare the IPv4 and IPv6 responses. A sign-in request or browser challenge means the service responded. Complete that step on the website.
3. Once Volna confirms a route, click **Open** next to the site. It opens in a separate Edge or Chrome window. Volna sets a proxy auto-configuration (PAC) script for this browser profile. Your regular browser windows and other applications keep their existing settings.

**Auto** uses system DNS and public destination addresses. If an environment variable specifies an external proxy for a site, Volna skips the direct check. Choosing IPv4 or IPv6 does not change your account region.

### Your own proxy or server

- For **SOCKS5**, start a trusted client on your PC and enter its port from `1024` to `65535` on `127.0.0.1`, then click **Check sites**. The local SOCKS5 endpoint must accept connections without a password.
- For **SSH**, you need your own virtual private server (VPS) that allows TCP forwarding and the Windows **OpenSSH Client** feature. Enter the host, username and SSH port (usually `22`), then click **Connect and check**. On first connection, verify the host key fingerprint with your hosting provider. Authenticate with a password or key in the standard SSH console. Leave it open while connected. Volna does not save SSH credentials.

Both options let you check the same five sites through your connection. All tabs in the separate browser profile use the proxy or VPS. Sites see the public IP address of your proxy or server. See [local ports and server trust](SECURITY.md#доступ-к-ии).

In all three modes, leave **AI access** open while browsing. When you finish, close that browser profile’s windows, then click **Disconnect** or close **AI access**. Your external SOCKS5 client will keep running.

The check visits public pages without signing in. Access to a specific model depends on your account, region and the service’s policies. Even five successful responses cannot guarantee access.

## Auto-tune

Every manual run opens the previous selection. Choose services or enter a website. App names are matched against the catalog. For an unknown app, provide a public domain. Custom sites match the exact hostname only. Volna discards paths, queries and URL fragments.

| Category | Services |
| --- | --- |
| Video and messaging | YouTube, Discord, Telegram |
| AI | ChatGPT, Claude, Gemini, Google AI Studio, Perplexity |
| Development | GitHub, GitLab, npm, PyPI, Cursor, GitHub Copilot |
| Gaming | Steam, Epic Games, GOG |

[Service selection](https://github.com/byShadow64/volna/blob/v1.1.0/docs/survey-en.png) · [Diagnostics](https://github.com/byShadow64/volna/blob/v1.1.0/docs/diagnostics-en.png) · [Quality](https://github.com/byShadow64/volna/blob/v1.1.0/docs/quality-dark-en.png) · [Catalog](https://github.com/byShadow64/volna/blob/v1.1.0/docs/directory-en.png)

**Select all** includes the 17 built-in services and every site you have added, even if you deselected it last time. Add any other sites from the catalog individually. Review the list and saved symptoms before starting. Comparisons can briefly interrupt connections.

For **YouTube**, Auto-tune checks the homepage, a thumbnail and the player page by default. You can leave **Not sure** selected or choose **Video won’t load**. Even if all three respond, [test playback separately](#connection-quality). For Discord voice issues, Volna checks the WebSocket gateway. For AI app issues, it tests connections to API endpoints.

When you start Auto-tune, the time limit ranges from three to six minutes depending on the number of endpoints. With all 17 built-in services and default symptoms, the limit is four minutes. If the check times out, try a smaller selection. Background repairs still have a three-minute limit.

### Site catalog

In **What isn’t working?**, click **Catalog** or start typing a name. The built-in list includes [20 sites](https://github.com/byShadow64/volna/blob/v1.1.4/catalog/services.tsv) such as DeepSeek, Figma, Hugging Face and Twitch. Search runs locally. Click a card to add the displayed hostname. The four-site limit includes both catalog selections and manually entered sites. Each entry covers only the exact hostname. The check excludes subdomains and account sign-in. DNS categories stay unchanged.

**Update catalog** fetches a list from GitHub. Volna verifies the [source and GitHub commit signature](SECURITY.md#обновление-каталога-сайтов), checksum and each entry. The catalog contains only names, domains and aliases. If verification fails, the current list stays in place. Choose **Previous version** when available or **Restore built-in** to return to the bundled list. Your site selections stay intact.

### Repeating auto-tune

Within 10 minutes of a successful run, Volna can start with three attempts per address. Stable results keep the current connection running. Healthy background checks keep this shortcut available for the rest of the original 10 minutes. Hold **Shift** and click **Auto-tune** to force a full comparison.

With **Saved networks**, you can switch between tasks on the same network. For example, Volna can remember separate settings for Discord calls and YouTube playback. It keeps up to four verified combinations per network for up to 20 networks. Entries expire after 30 days. Volna looks for a match on services, symptoms, mode and DNS settings, then tests that option again before using it.

**Settings → Saved networks** shows the total number of networks and combinations. **Clear** removes the history for the current privilege level. The local history file stores hashes of network identifiers, selections and probe targets, plus timestamps, response times, profiles and DNS settings. Network names stay out of this history. The survey and last profile are stored separately. Your custom domains may be visible in the profile file. [How Volna stores data](SECURITY.md).

### Automatic repair

Enable **Repair the auto profile** to check the connection on wake, after a network change and normally every five minutes. Volna schedules the next check sooner if the connection looks unstable.

- **After 15 seconds** if a connection fails or latency at one endpoint at least doubles and rises by 150 ms or more.
- **After 30 seconds** if the endpoint responds again after a failure. If the connection stays stable, Volna returns to the usual five-minute interval. An early warning about rising latency or recurring failures also shortens the interval to 30 seconds.

After two consecutive failures or three consecutive slow checks, Volna makes three more attempts to confirm the problem at the same endpoint. If failures alternate with replies (failure → reply → failure → reply → failure), at least two of the three extra attempts at that endpoint must fail before Volna tries another route. A network change resets the count.

When all endpoints across multiple services time out or fail to connect twice in a row, Volna checks again in 30 seconds. This additional check does not use a repair attempt. An isolated DNS failure follows the usual schedule.

During automatic repair, Volna checks the sites again after changing DNS. If access returns, the active profile keeps running. When only some sites recover, only routes with a confirmed recurring problem remain eligible for another profile. DNS diagnostics preserve the current check schedule.

When all five AI sites are selected, Volna only tries another route for sites with a confirmed failure or slowdown. DNS remains shared across the category.

After comparing profiles, Volna can keep a **standby route** for each service in memory for up to an hour. Direct access is eligible too. Every attempt at every endpoint on that route must succeed. If a failure recurs on the same network with the same services and DNS settings, Volna tests the standby for the affected services first. If it cannot confirm an improvement, the search continues. [Standby selection rules](internal/app/reserve.go).

Before automatically changing profiles, Volna checks network traffic and Windows activity. It defers changes when a microphone is in use, Windows reports a full-screen app or presentation, traffic is high or the activity check is inconclusive. Volna records no audio. After tuning, it verifies all selected services together. Repairs are limited to two attempts per 15 minutes. Manual profiles and DNS rules stay intact. Regional refusals, challenges and sign-in prompts alone do not trigger repairs.

### How Volna selects DNS providers

By default, Volna compares your system DNS resolver with [14 DNS over HTTPS providers](docs/DNS.md) across all five categories, including AI. The DNS categories are independent of the service switches on **Profiles**. To narrow the search, select categories and providers on the **DNS by category** tab. If you choose a provider manually, Volna tests only that provider for the category. Turn off **Tune DNS** to test profiles alone.

- Volna adds hosts for the selected services and symptoms to the category’s reference names. For example, the default Cursor check covers `cursor.com` and `api2.cursor.sh` alongside `github.com` and `gitlab.com`. Custom domains and entries from the additional site catalog are excluded from DNS selection.
- Auto-tune eliminates providers that miss any name in the first round. The second round rechecks system DNS and the remaining contenders. Both primary and backup providers must pass all checks in both rounds. Volna ranks eligible providers by latency for the selected services, using the slower of the two medians.
- If Volna has a saved primary and backup for this network, it can start with that pair. A change to the pair or a rise in primary latency of at least 60 ms and 25% triggers a full search for the affected category alone.
- If system DNS misses a name, Volna considers delays for that specific name in both rounds, even when other sites respond quickly. If both previously selected resolvers are slow on these names, Volna expands the search in that category.
- With automatic selection, Volna may start a backup query before the primary finishes and use the first valid result. Manual selection sends requests only to the chosen provider.
- Auto-tune skips unreliable providers. If any hostname takes at least 60 ms and 25% longer to resolve than with system DNS in both rounds, the provider is excluded from automatic selection, including as a backup.
- If the system resolver misses a query or returns an unusable address, Volna looks for a reliable alternative. If all system queries succeed, a replacement must be at least 25% and 20 ms faster in both rounds.
- Volna compares HTTPS responses for the selected services before and after a DNS change. If any endpoint performs worse, Volna can retest all services once, keeping changes only in categories that improved without any setbacks. It restores the previous rules if any remaining category fails to confirm its gain or any endpoint still performs worse.
- Only automatic DNS choices qualify for this retry. Volna preserves active manual DNS rules. Click **Stop** to start from scratch.
- If no profile improves the connection, confirmed DNS improvements stay active until you stop Volna. If you cancel, Volna tries to restore the initial configuration. See the **DNS by category** tab for individual results.

DNS selection applies only to sites in the [domain catalog](internal/catalog/catalog.go). It leaves system routing, network adapter DNS settings and the Windows proxy unchanged.

### How Volna selects profiles

By default, Volna checks the YouTube homepage, a thumbnail and the player page, plus a page and an image for Discord. It checks the five AI websites individually. Auto-tune runs without signing in or sending cookies. [Additional probes](internal/probe/services.go).

1. In a full comparison, Volna measures the active connection before pausing the profile. It then tests a direct connection and each profile in the selected mode. It makes three attempts per URL.
2. Volna compares availability, success rates and response times per service. Among eligible routes, it favors those that reach the service’s home page. For example, ChatGPT may use a profile while Claude connects directly. DNS rules apply independently.
3. Volna repeats the direct test and tests the combined routes, making five attempts per URL in each test. It also checks the previous profile if that profile handled any of the selected services.
4. If one route helps while another makes things worse, Volna can restore the previous route for the affected service. If direct access and the first candidate both fail, Volna can test a standby. For a one-off failure on an unchanged route, Volna can retest without restarting the engine. This step allows one extra check across all selected services, with five attempts per endpoint.
5. Volna keeps changes only if it can confirm the improvement against the direct tests and, where applicable, the previous profile. It also compares the final combination against the connection measured at the start. It restores the previous mode if you cancel, reliability drops or the new combination shows no improvement.

**Direct** means the service connects without a profile. For example, a new route may help YouTube while Discord already works reliably and shows no speed gain. Volna can leave Discord on a direct connection. A service may also remain on a direct connection when none of the alternatives restored access. Check **Diagnostics → Quality** for the test results.

For a previously unreachable URL, at least 2 of 3 attempts must succeed in the first round and 4 of 5 in the confirmation round. To qualify on speed alone, a profile must complete every request successfully. Volna calculates the median response time for each URL and averages those medians for each route. Each AI site has its own median. The response time for the route must fall by at least 25% and 60 ms. If the success rate drops for any URL, Volna restores the previous profile. See the [selection criteria](internal/tune/tune.go) for details.

### Auto-tune results

When Volna changes DNS or routes and has both measurements, click **Results** on Overview or open **Diagnostics → Auto-tune results**. [View an example](https://github.com/byShadow64/volna/blob/v1.1.0/docs/impact-en.png).

The card shows how many endpoints responded before and after tuning, how many became reachable and how many stopped responding. Volna compares median response times only for endpoints that responded in both tests without service restrictions. If two endpoints responded at first and a third came online, the latency comparison still covers the first two. This keeps changes in availability separate from changes in speed.

You can also see signs of instability and available standby routes. Volna keeps up to eight comparisons in memory for the current network. Exiting, changing networks or clearing saved networks removes the list. Quick checks with no changes stay out of the list.

### Network checks

Volna checks TLS, the HTTP status code, the content type and the first 512 bytes of the response. Even when a server returns HTTP 200, Volna can recognize some block pages and captive portal sign-in screens in English and Russian. For AI sites, it distinguishes explicit regional restrictions, sign-in requests and browser challenges. Across multiple attempts, a later timeout no longer hides a sign-in prompt, a refusal from the service or a certificate error. HTTP 403 alone does not establish why a site denied access.

- **Auto-check** runs a test after you manually start or switch profiles. This setting lasts until you exit Volna.
- **Compare profiles** tests the alternatives and restores your previous mode. If an endpoint responds to all three attempts instead of two, Volna may recommend the more reliable profile even if response times stay the same.
- **Baseline** keeps a reference result until you exit Volna. To compare Volna with another application, stop Volna’s profile and DNS rules, start the other application and record a baseline. Then stop that application and click **Compare profiles** on the same network.
- **Save report** in **Network check** exports the results as JSON.

When your network address changes, Volna marks the results as outdated. Click **Check now**. The warning clears when the test finishes, even if some sites did not respond. If you cancel or the network changes again, run a new test.

### Connection quality

Open **Diagnostics → Quality** and click **Test services**. Volna makes three attempts per endpoint for all selected services without changing your profile or DNS rules. Choose a service to view its successful requests, median response time across reachable endpoints and slowest successful response. Volna keeps up to eight checks in memory for the current connection. The newest appears on the right.

If a check fails, Volna compares the selected service with the other results from the same run and suggests a next step. For example, it may suggest testing DNS providers after a lookup failure or checking the Windows clock after a TLS certificate error. If the Discord page opens but the gateway fails, you can see which step failed. Volna generates these suggestions on your device without extra requests.

- **YouTube → Play video** opens a sample in your browser. Press play and leave the tab open. Volna checks for ten seconds of playback and reports buffering interruptions. YouTube receives the browser’s usual requests. If the player requests verification or reports an error, check the message in the browser.
- **Test UDP** asks for confirmation before sending short requests to `stun.cloudflare.com:3478`. Cloudflare sees your public IP. After a successful warm-up, Volna takes ten samples and shows the IP family, median round-trip time, range and percentage of unanswered requests. This measures the path to Cloudflare. Discord call quality depends on the connection to its voice server.
  - Repeat the test within 30 minutes. If the test server’s IP is unchanged, Volna also shows the previous result. It keeps up to five summaries of manual tests in memory to detect repeated missing replies, higher latency or greater variation. UDP results do not affect profile selection.
- **Discord → Discord call** lets you mark a real call as **Works** or **Has issues**. Choose **Reset** to clear your rating. It applies only to the current connection, has no effect on routing and stays out of diagnostic reports.
- **App endpoint · TLS** shows whether Volna established a secure connection to the server. Check sign-in and feature access in the app itself.

## DNS by category

**Test DNS** looks up `example.com` three times on every server in the [DNS directory](docs/DNS.md), including manual options. Volna runs up to 18 checks at a time. Servers with more successful replies appear first. Median response time breaks ties. Your profile and DNS rules stay unchanged. To test the categories you use, select them and click **Check only**.

<details>
<summary>Show the DNS settings in Volna</summary>

![Five categories with a DNS provider selector for each](docs/dns-en.png)

</details>

1. On the **DNS by category** tab, select **Browser** for a separate window or **Windows** for system-wide rules. Windows DNS rules require administrator privileges. You can use DNS without installing zapret2.
2. Select a provider or **Auto** for each category you want to use. **Auto for all** selects Auto in all five rows. Apply the selection in the next step.
3. **Check only** displays results without changing settings. **Check and apply** repeats the checks and activates the rules.

| Category | Examples |
| --- | --- |
| Artificial intelligence | ChatGPT, Claude, Gemini, Google AI Studio, Perplexity |
| Video | YouTube and YouTube Music |
| Messaging | Discord and Telegram |
| Development | GitHub, GitLab, npm, PyPI, Cursor, GitHub Copilot |
| Gaming | Steam, Epic Games, GOG |

Rules apply only to [domains in the selected categories](internal/catalog/catalog.go) and their subdomains. [Third-party DNS providers see the queried names](SECURITY.md#кто-видит-запросы-dns) even when you run a check without applying the results.

- On this tab, **Auto** checks each hostname once with all 14 providers. Across all categories that means 13 names and 182 checks per click. Each check can include separate DNS queries for IPv4 and IPv6. Volna ranks providers by successful responses and latency. If a query fails temporarily, Volna can retry it once with a backup provider that resolved every hostname in the category.
- With **manual selection**, only the provider you choose receives that category’s test hostnames and subsequent queries. There is no backup provider.
- Volna excludes servers marked **manual** from automatic selection, including backups. **Filtered** DNS servers may block sites. **Smart DNS** may route connections to certain sites through the operator’s servers. Choose only operators you trust.

If any selected category returns no usable addresses, Volna keeps the previous settings. Encrypted DNS may help if a network substitutes a website’s address or reports that its domain does not exist. Your network also determines which DNS servers are reachable. Changing DNS alone may be insufficient for restrictions based on IP address or service policies.

**Auto-tune** on the **Overview** tab may keep the system resolver for some or all categories if no consistent benefit is measured. To assign providers to every category, choose **Auto for all → Check and apply**. Each active row shows the provider and where the rule applies.

### If port 53 is unavailable

In **DNS by category → Windows**, click **Port 53**. Volna’s core opens both TCP and UDP on the same local address, then releases both sockets without changing DNS settings. If Volna is already providing Windows DNS, the check reports this and leaves the connection alone.

Volna tries `127.0.0.1` through `127.0.0.4`, then `::1`. If every address fails, it retries once. It uses the first available address for temporary NRPT rules and supports both A and AAAA records. The IPv6 loopback address `::1` is local to your PC and works without IPv6 from your ISP.

- If you see a PID, look it up under **Details** in Task Manager. Volna leaves other processes running.
- Code `10013` means access was denied. Code `10048` means the address is in use. An empty `netstat` result does not guarantee that Windows will let the app open both sockets. For troubleshooting, keep the operation name, error code and result of the check on a different port.
- If the port stays unavailable, select **Browser → Auto for all → Check and apply**. This applies only to the separate browser window and requires no local port 53.

**Turn off Volna DNS** removes only Volna’s DNS rules and keeps the current profile active. When you click **Stop** or exit, Volna removes its temporary rules, disables its local browser routes and stops its engine process. It leaves network adapter DNS settings, the system proxy and other applications’ rules intact. After a crash, start Volna as administrator to [clean up any remaining rules](SECURITY.md#восстановление-dns).

## Limitations

- HTTPS and TLS checks measure endpoint availability. Use the [YouTube test](#connection-quality) for playback and Discord itself for calls. The UDP result applies only to the test server. Access to an AI model also depends on the account and region.
- Standard DNS leaves your public IP address unchanged. With Smart DNS, some sites may see the operator’s IP address. Each service controls its own account regions and access policies. Applications with their own DNS resolver may ignore NRPT. The **Secure DNS** profile uses Google. Browser DNS rules take precedence.
- In Browser mode, the server name in the TLS ClientHello must be visible and match the requested domain. Sites that use Encrypted Client Hello (ECH) may be incompatible. UDP voice traffic requires System mode.
- The **Standard** profile respects `HTTPS_PROXY` and `NO_PROXY`. If the configured proxy sends an interim HTTP response, Volna waits for the final status. Proxies that require authentication are unsupported. Browser DNS is unavailable for domains reached through an external proxy.
- Volna collects no telemetry. Reports are saved locally only when you request one. Review a report before sharing it.

## Troubleshooting

| Symptom | What to check |
| --- | --- |
| The window does not appear | Check your Windows version and confirm that .NET Framework 4.8 or 4.8.1 is installed. Run `Volna.exe` from the extracted folder. |
| Volna cannot verify `app\Volna.Core.exe` | Verify the ZIP checksum and extract both executables from the same release into an empty folder. |
| winws2 reports `0xc0000142` at startup | Volna retries up to twice. If the error persists, check the zapret2 installation. |
| The button to open sites is missing | Select **Browser**. If running as administrator, use **PAC URL** or restart Volna with standard privileges. |
| Port 19088 is unavailable in **AI access → Auto** | Close other **AI access** windows and try again. The browser needs local port `127.0.0.1:19088` to be free. |
| **AI access → SSH** cannot connect | Check that Windows OpenSSH Client is installed, the SSH address and port are correct, TCP forwarding is allowed and local port `127.0.0.1:19087` is available. Look for sign-in errors in the SSH console. |
| Proxy 403 | The proxy refused the connection. Check your network policy. Changing DNS will not resolve a proxy denial. |
| HTTP 403 or 429 | The site refused the request or limited the request rate. Check the site in your browser or try again later. |
| The site responds but a video or call will not start | Run the playback or UDP test in **Diagnostics → Quality**. Check the player message, account sign-in and permission to join the call. |
| Auto-tune made no changes | Compare the results for each URL. An improvement on one URL can come at the cost of reliability on another. |
| Windows does not apply DNS rules | Check administrator privileges and port 53 availability. If Group Policy conflicts with the rules, contact your network administrator. |

[Report a problem](https://github.com/byShadow64/volna/issues/new?template=troubleshooting-en.yml) · [Request a feature](https://github.com/byShadow64/volna/issues/new?template=feature-en.yml) · [Security](SECURITY.md)

## Updates

By default Volna checks for stable GitHub releases at startup and every 12 hours until an update is ready or scheduled. If you disabled these checks, Volna keeps your choice. Before offering installation, Volna checks the file digests, app version and core hash embedded in the desktop app. A mismatch leaves the active profile running. After verification, the app asks **Update downloaded. Install now?** The same controls are available in **Settings → Updates · GitHub**.

- **Install** stops connections and removes Volna’s DNS rules. A separate installer replaces the files only after the core confirms cleanup. The new version opens with the profile off. Setup runs with standard permissions and verifies startup.
- **Later** keeps the current version until the next launch. Windows sign-in counts as a launch and returns Volna to the tray after installation. You can cancel in Settings before restarting. The installer requires GitHub access to revalidate the release and checks that the same update is still scheduled.
- **Automatic updates** controls background checks and downloads. Normal and administrator sessions have separate preferences.

Starting with 1.0.0, the installer also verifies the GitHub signature on a commit containing the checksum manifest digest for the selected version. [How verification works](SECURITY.md#обновления).

**To update from 1.1.3, 1.1.2, 1.1.1, 1.1.0 or 1.0.0**, open **⚙ → Updates · GitHub**. If automatic checks are off, click **Check**. Once the download finishes, click **Install**. After Volna restarts, check for 1.1.4 beside the app name and turn your profile back on. Auto-tune can recheck matching network settings saved by any of these versions.

In 0.3.0 and 0.3.1, also click **Install** after the download. In 0.2.9, click **Update**.

**If an earlier version asks you to hold Shift or reopens the old version**, check **⚙ → Updates**. If the version stays the same, use **× → Stop and exit** in every copy, including tray instances. Download the [latest release](https://github.com/byShadow64/volna/releases/latest), [verify SHA-256](SECURITY.md#установка-и-права) and extract the entire archive into a new writable local folder. Launch `Volna.exe` from that folder, check the version and update your shortcut. If you use launch at sign-in, disable it in the old copy before moving and enable it in the new one.

## Uninstalling

Before moving or deleting the folder, turn off **Start with Windows** in settings. Close Volna and its separate browser windows. Remove any PAC URL you entered manually, the extracted files and any remaining data you no longer need.

| Folder | Contents |
| --- | --- |
| `%APPDATA%\Volna` | Settings for standard launches |
| `%ProgramFiles%\Volna` | Settings for administrator launches and the installed zapret2 engine |
| `%LOCALAPPDATA%\Volna\Browser` | Browser profile. Deleting this folder erases the profile’s history, cookies and saved data. |
| `%LOCALAPPDATA%\Volna\AI` | Edge and Chrome profiles for **AI access**, stored separately by mode and local SOCKS5 port. Deleting this folder erases their history, cookies and saved data. |

Startup uses the `byShadow64.Volna` value under `HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\Run`. UI preferences, the encrypted survey and downloaded catalog versions are stored in `HKEY_CURRENT_USER\Software\byShadow64\Volna`. See [data storage](SECURITY.md). Keep shared WinDivert components if other apps need them.

## Building from source

You need Go 1.26.12 and .NET SDK 10.0.405 on your `PATH`. Run these commands from the repository root.

```sh
go mod verify
go vet ./...
go test ./...
go run ./scripts/build.go
```

The [build script](scripts/build.go) downloads the system engine, C# compiler and .NET Framework reference assemblies and verifies their SHA-256 checksums. It writes the ZIP and checksums to `dist/`.

[GitHub Actions](.github/workflows/ci.yml) tests the desktop window, profiles and temporary NRPT rules on a disposable Windows runner. The pre-release checks also upgrade an installed copy of 1.1.3. Linux tests run with the Go race detector. See [how to run the checks locally](CONTRIBUTING.md#проверить-код).

### Performance tests

These tests simulate specific conditions using Go’s virtual clock. Results on your PC depend on your network.

| Scenario | Expected result |
| --- | --- |
| [Fast system DNS](internal/catalog/services_test.go) with YouTube, Discord and AI selected and all categories set to Auto | 224 measurements across 14 hosts. Version 0.3.1 took 260 measurements in two full rounds across 13 hosts. |
| [First address unresponsive](internal/resolver/load_test.go) with a 150 ms deadline | The fallback TCP connection is ready after 95 ms. |
| [Only the fourth DoH address responds](internal/dnsroute/availability_test.go) with a 400 ms deadline | The TLS connection is ready after 330 ms. |

```sh
go test -count=1 -v -run 'TestDNSColdCostWithHealthySystem|TestDialShortBudgetFallback|TestTLSLastEndpointWithShortBudget' ./internal/catalog ./internal/resolver ./internal/dnsroute
```

## Development

- [Architecture and connection lifecycle](docs/ARCHITECTURE.md)
- [Contributing](CONTRIBUTING.md)
- [Third-party components and licenses](THIRD_PARTY.md)
- [Edge connectivity tests](https://github.com/byShadow64/volna/actions/workflows/connectivity.yml). The run summary reflects conditions on GitHub’s network.
- [Windows and Linux test runs](https://github.com/byShadow64/volna/actions)
