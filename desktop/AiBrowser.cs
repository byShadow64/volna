using System;
using System.Diagnostics;
using System.Globalization;
using System.IO;
using System.Security.Principal;
using System.Text.RegularExpressions;

namespace Volna
{
    // Chromium reuses the first process for a user data directory, including
    // its original proxy flags. Each mode and local endpoint needs its own.
    internal static class AiBrowser
    {
        public const int Port = 19087;
        public const string DirectPac = "http://127.0.0.1:19088/volna.pac";

        private static readonly string[] Hosts = {
            "chatgpt.com", "claude.ai", "gemini.google.com", "aistudio.google.com", "www.perplexity.ai"
        };

        internal static bool StandardUser()
        {
            try
            {
                // Process.Start uses the process identity, never authorize it
                // from an impersonated thread. A deny-only admin SID is inactive.
                using (var impersonated = WindowsIdentity.GetCurrent(true))
                    if (impersonated != null) return false;
                using (var identity = WindowsIdentity.GetCurrent())
                    return identity.User != null && !identity.IsSystem && !identity.IsAnonymous &&
                        !new WindowsPrincipal(identity).IsInRole(WindowsBuiltInRole.Administrator);
            }
            catch (Exception) { return false; }
        }

        private static bool LocalFolder(string path)
        {
            return !String.IsNullOrEmpty(path) && path.Length > 3 && path[1] == ':' && path[2] == '\\' &&
                path.IndexOf('"') < 0 && path.IndexOf(':', 2) < 0 &&
                String.Equals(Path.GetFullPath(path), path, StringComparison.OrdinalIgnoreCase);
        }

        private sealed class Route
        {
            public readonly string Arguments;
            private readonly string folder;

            public Route(string folder, string arguments)
            {
                this.folder = folder;
                Arguments = arguments;
            }

            public string Profile(string local, bool edge) =>
                Path.Combine(local, "Volna", "AI", folder, edge ? "Edge" : "Chrome");
        }

        private static string SocksArguments(int port) =>
            "--proxy-server=socks5://127.0.0.1:" + port.ToString(CultureInfo.InvariantCulture) +
            " --host-resolver-rules=\"MAP * ~NOTFOUND , EXCLUDE 127.0.0.1\"";

        private static readonly Route SshRoute = new Route("", SocksArguments(Port));

        private static Route LocalRoute(int port) => port >= 1024 && port <= 65535
            ? new Route(Path.Combine("Local", port.ToString(CultureInfo.InvariantCulture)), SocksArguments(port))
            : null;

        // The core resolves proxied names. Keep the system resolver available
        // for resources the PAC explicitly sends DIRECT, including sign-in pages.
        private static Route DirectRoute(string pac) => pac == DirectPac
            ? new Route("Direct", "--proxy-pac-url=" + DirectPac)
            : null;

        private static ProcessStartInfo Command(string host, bool standard, string root, string local, bool edge, Route route)
        {
            if (!standard || route == null || Array.IndexOf(Hosts, host) < 0 || !LocalFolder(root) || !LocalFolder(local))
                return null;
            string image = Path.Combine(root, edge ? @"Microsoft\Edge\Application\msedge.exe"
                                                   : @"Google\Chrome\Application\chrome.exe");
            return new ProcessStartInfo {
                FileName = image,
                WorkingDirectory = Path.GetDirectoryName(image),
                UseShellExecute = false,
                Arguments = "--user-data-dir=\"" + route.Profile(local, edge) + "\" " + route.Arguments +
                    " --disable-quic --force-webrtc-ip-handling-policy=disable_non_proxied_udp" +
                    " --disable-background-mode --disable-background-networking" +
                    " --no-first-run --no-default-browser-check --new-window https://" + host + "/"
            };
        }

        // Do not follow a junction into another profile or browser installation.
        private static bool PlainDirectory(DirectoryInfo dir, bool create)
        {
            if (dir.Parent != null && !PlainDirectory(dir.Parent, create)) return false;
            if (!dir.Exists && create)
            {
                dir.Create();
                dir.Refresh();
            }
            return dir.Exists && (dir.Attributes & FileAttributes.ReparsePoint) == 0;
        }

        public static bool Open(string host) => Launch(host, SshRoute);
        public static bool OpenLocal(string host, int port) => Launch(host, LocalRoute(port));
        public static bool OpenDirect(string host, string pac) => Launch(host, DirectRoute(pac));

        // A helper only receives the two validated loopback ports (zero
        // means system browser) and the randomly generated sample token.
        internal static string PlaybackPrefix(string url, string pac)
        {
            var sample = Regex.Match(url ?? "", @"\Ahttp://127\.0\.0\.1:([1-9][0-9]{3,4})/([0-9a-f]{32})/\z");
            if (!sample.Success || !UInt16.TryParse(sample.Groups[1].Value, out var port) || port < 1024) return null;
            var proxy = "0";
            if (!String.IsNullOrEmpty(pac))
            {
                var route = Regex.Match(pac, @"\Ahttp://127\.0\.0\.1:([1-9][0-9]{3,4})/volna\.pac\z");
                if (!route.Success || !UInt16.TryParse(route.Groups[1].Value, out var p) || p < 1024 || p == port) return null;
                proxy = route.Groups[1].Value;
            }
            return "--playback " + sample.Groups[2].Value + " " + sample.Groups[1].Value + " " + proxy + " ";
        }

        // A sample always uses the same flags and user data directory as
        // internal/browser. Only the standard user opens or creates the profile.
        internal static ProcessStartInfo PlaybackCommand(string url, string pac)
        {
            if (!StandardUser() || String.IsNullOrEmpty(pac) || PlaybackPrefix(url, pac) == null) return null;
            var local = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            if (!LocalFolder(local)) return null;
            foreach (bool edge in new[] { true, false })
            foreach (var id in new[] { Environment.SpecialFolder.ProgramFiles, Environment.SpecialFolder.ProgramFilesX86 })
            {
                var root = Environment.GetFolderPath(id);
                if (!LocalFolder(root)) continue;
                var exe = Path.Combine(root, edge ? @"Microsoft\Edge\Application\msedge.exe" : @"Google\Chrome\Application\chrome.exe");
                string folder = Path.GetDirectoryName(exe);
                if (!File.Exists(exe) || !PlainDirectory(new DirectoryInfo(folder), false) ||
                    (File.GetAttributes(exe) & FileAttributes.ReparsePoint) != 0) continue;
                var profile = Path.Combine(local, "Volna", "Browser", edge ? "Edge" : "Chrome");
                if (!PlainDirectory(new DirectoryInfo(profile), true)) return null;
                return new ProcessStartInfo(exe) {
                    UseShellExecute = false, WorkingDirectory = folder,
                    Arguments = "--user-data-dir=\"" + profile + "\" --proxy-pac-url=" + pac +
                        " --disable-quic --no-first-run --no-default-browser-check --disable-background-mode --new-window " + url
                };
            }
            return null;
        }

        private static bool Launch(string host, Route route)
        {
            if (route == null) return false;
            try
            {
                bool standard = StandardUser();
                string local = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
                foreach (bool edge in new[] { true, false })
                foreach (var id in new[] { Environment.SpecialFolder.ProgramFiles, Environment.SpecialFolder.ProgramFilesX86 })
                {
                    var start = Command(host, standard, Environment.GetFolderPath(id), local, edge, route);
                    if (start == null || !File.Exists(start.FileName) ||
                        !PlainDirectory(new DirectoryInfo(start.WorkingDirectory), false) ||
                        (File.GetAttributes(start.FileName) & FileAttributes.ReparsePoint) != 0) continue;
                    if (!PlainDirectory(new DirectoryInfo(route.Profile(local, edge)), true)) return false;
                    using (var browser = Process.Start(start)) return browser != null;
                }
            }
            catch (Exception) { return false; }
            return false;
        }
    }
}
