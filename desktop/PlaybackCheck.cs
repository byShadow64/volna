using System;
using System.IO;
using System.Linq;
using System.Net;
using System.Net.Sockets;
using System.Text;
using System.Threading;
using System.Threading.Tasks;

namespace Volna
{
    // One random capability, one fixed player, a small vocabulary of results.
    // No browser debugging access, cookie collection or arbitrary URL input.
    internal sealed class PlaybackCheck : IDisposable
    {
        private readonly TcpListener listener = new TcpListener(IPAddress.Loopback, 0);
        private readonly string origin, path;
        private readonly byte[] page;
        internal string Url => origin + path;
        private static readonly string[] Results = { "ok", "interrupted", "stalled", "error", "waiting" };

        internal PlaybackCheck(bool english)
        {
            using (var stream = typeof(PlaybackCheck).Assembly.GetManifestResourceStream("Playback.html"))
            using (var reader = new StreamReader(stream, Encoding.UTF8))
                page = Encoding.UTF8.GetBytes(reader.ReadToEnd()
                    .Replace("__LANG__", english ? "en" : "ru")
                    .Replace("__TITLE__", english ? "YouTube playback" : "Проверка видео YouTube")
                    .Replace("__BRAND__", english ? "Volna" : "Волна"));
            path = "/" + Guid.NewGuid().ToString("N") + "/";
            listener.ExclusiveAddressUse = true;
            listener.Start(6);
            origin = "http://" + listener.LocalEndpoint;
        }

        private string Parse(string request)
        {
            string[] lines = request.Split(new[] { "\r\n" }, StringSplitOptions.None);
            string[] start = lines[0].Split(' ');
            if (start.Length != 3 || start[2] != "HTTP/1.1" || !start[1].StartsWith(path, StringComparison.Ordinal)) return null;
            string Header(string name)
            {
                var values = lines.Skip(1).Where(l => l.StartsWith(name + ":", StringComparison.OrdinalIgnoreCase)).ToArray();
                return values.Length == 1 ? values[0].Substring(name.Length + 1).Trim() : null;
            }
            if (Header("Host") != origin.Substring(7)) return null;
            if (start[0] == "GET" && start[1] == path) return "page";
            var code = start[1].Substring(path.Length);
            return start[0] == "POST" && Header("Origin") == origin && Results.Contains(code) ? code : null;
        }

        private async Task<string> Reply(TcpClient client, CancellationToken token)
        {
            using (var timeout = CancellationTokenSource.CreateLinkedTokenSource(token))
            using (var stream = client.GetStream())
            using (timeout.Token.Register(client.Close))
            {
                timeout.CancelAfter(2000);
                var input = new byte[8192];
                int used = 0;
                string req;
                do
                {
                    if (used == input.Length) return null;
                    int n = await stream.ReadAsync(input, used, input.Length - used, timeout.Token).ConfigureAwait(false);
                    if (n == 0) return null;
                    used += n;
                    req = Encoding.ASCII.GetString(input, 0, used);
                } while (!req.Contains("\r\n\r\n"));
                string result = Parse(req.Substring(0, req.IndexOf("\r\n\r\n", StringComparison.Ordinal)));
                var content = result == "page" ? page : Array.Empty<byte>();
                string status = result == null ? "404 Not Found" : result == "page" ? "200 OK" : "204 No Content";
                var head = Encoding.ASCII.GetBytes("HTTP/1.1 " + status +
                    "\r\nConnection: close\r\nCache-Control: no-store\r\nX-Content-Type-Options: nosniff" +
                    "\r\nReferrer-Policy: strict-origin\r\nContent-Type: text/html; charset=utf-8" +
                    "\r\nContent-Security-Policy: default-src 'none'; script-src 'unsafe-inline' https://www.youtube.com; " +
                    "frame-src https://www.youtube-nocookie.com https://www.youtube.com; connect-src 'self'; " +
                    "style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'" +
                    (content.Length == 0 && result != null ? "" : "\r\nContent-Length: " + content.Length) + "\r\n\r\n");
                await stream.WriteAsync(head, 0, head.Length, timeout.Token).ConfigureAwait(false);
                if (content.Length != 0) await stream.WriteAsync(content, 0, content.Length, timeout.Token).ConfigureAwait(false);
                return result;
            }
        }

        internal async Task<string> RunAsync(CancellationToken token)
        {
            bool opened = false;
            using (var limit = CancellationTokenSource.CreateLinkedTokenSource(token))
            using (limit.Token.Register(listener.Stop))
            {
                limit.CancelAfter(TimeSpan.FromSeconds(125));
                for (int i = 0; i < 48 && !limit.IsCancellationRequested; i++)
                {
                    try
                    {
                        using (var client = await listener.AcceptTcpClientAsync().ConfigureAwait(false))
                        {
                            var code = await Reply(client, limit.Token).ConfigureAwait(false);
                            if (code == "page") opened = true;
                            else if (opened && code != null) return code;
                        }
                    }
                    catch (Exception ex) when (ex is IOException || ex is SocketException ||
                        ex is ObjectDisposedException || ex is OperationCanceledException ||
                        (ex is InvalidOperationException && limit.IsCancellationRequested)) { }
                }
                token.ThrowIfCancellationRequested();
                return "waiting";
            }
        }

        public void Dispose() => listener.Stop();
    }
}
