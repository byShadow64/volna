using System;
using System.Diagnostics;
using System.Linq;
using System.Net;
using System.Net.Sockets;
using System.Security.Cryptography;
using System.Threading;
using System.Threading.Tasks;

namespace Volna
{
    // A user-initiated network sample, independent of Discord. The only
    // outbound data is a series of uncredentialed RFC 8489 Binding requests.
    internal static class CallCheck
    {
        private const int Samples = 10;
        private const int ReplyTimeout = 500;

        internal static async Task<string> MeasureAsync(CancellationToken token, bool english)
        {
            token.ThrowIfCancellationRequested();
            using (var limit = CancellationTokenSource.CreateLinkedTokenSource(token))
            {
                limit.CancelAfter(TimeSpan.FromSeconds(11));
                var ct = limit.Token;
                try
                {
                    // .NET Framework DNS does not support cancellation. Bound the
                    // wait and never start UDP work on a late resolver result.
                    var lookup = Addresses();
                    var completed = await Task.WhenAny(lookup, Task.Delay(2000, ct)).ConfigureAwait(false);
                    ct.ThrowIfCancellationRequested();
                    var addresses = completed == lookup ? await lookup.ConfigureAwait(false) : Array.Empty<IPAddress>();
                    if (addresses.Length == 0)
                        return english ? "Could not resolve the test server. UDP was not tested."
                                       : "Не удалось определить адрес сервера. UDP не проверен.";
                    var result = await Task.Run(() => Measure(addresses, ct, english), ct).ConfigureAwait(false);
                    ct.ThrowIfCancellationRequested();
                    return result;
                }
                catch (OperationCanceledException) when (!token.IsCancellationRequested)
                {
                    return Inconclusive(english);
                }
            }
        }

        private static async Task<IPAddress[]> Addresses()
        {
            try
            {
                // Absolute name, one address per family in OS preference order.
                var addresses = await Dns.GetHostAddressesAsync("stun.cloudflare.com.").ConfigureAwait(false);
                return addresses.Where(PublicAddress).GroupBy(a => a.AddressFamily).Select(g => g.First()).ToArray();
            }
            catch (SocketException) { return Array.Empty<IPAddress>(); }
        }

        // Match the special-use ranges excluded in internal/netguard.
        private static bool PublicAddress(IPAddress ip)
        {
            byte[] b = ip.GetAddressBytes();
            if (b.Length == 16)
                return ip.ScopeId == 0 && (b[0] & 0xe0) == 0x20 &&
                    !(b[0] == 0x20 && b[1] == 1 && (b[2] < 2 || b[2] == 0x0d && b[3] == 0xb8)) &&
                    !(b[0] == 0x20 && b[1] == 2) &&
                    !(b[0] == 0x26 && b[1] == 0x20 && b[2] == 0 && b[3] == 0x4f && b[4] == 0x80 && b[5] == 0) &&
                    !(b[0] == 0x3f && b[1] == 0xff && b[2] < 16);
            int prefix = (b[0] << 16) | (b[1] << 8) | b[2];
            return b[0] != 0 && b[0] != 10 && b[0] != 127 && b[0] < 224 &&
                !(b[0] == 100 && (b[1] & 192) == 64) && !(b[0] == 169 && b[1] == 254) &&
                !(b[0] == 172 && (b[1] & 240) == 16) && !(b[0] == 192 && b[1] == 168) &&
                !(b[0] == 198 && (b[1] & 254) == 18) &&
                prefix != 0xc00000 && prefix != 0xc00002 && prefix != 0xc01fc4 && prefix != 0xc034c1 &&
                prefix != 0xc05863 && prefix != 0xc0af30 && prefix != 0xc63364 && prefix != 0xcb0071;
        }

        private static string Measure(IPAddress[] addresses, CancellationToken token, bool english)
        {
            using (var rng = RandomNumberGenerator.Create())
            {
                foreach (var ip in addresses)
                {
                    token.ThrowIfCancellationRequested();
                    try
                    {
                        // A connected UDP socket admits only the selected peer.
                        using (var socket = new Socket(ip.AddressFamily, SocketType.Dgram, ProtocolType.Udp))
                        using (token.Register(socket.Close))
                        {
                            socket.SendTimeout = ReplyTimeout;
                            socket.Connect(new IPEndPoint(ip, 3478));
                            // One warm-up per family at most. Do not mix RTTs
                            // from different paths or include initial setup.
                            if (Probe(socket, Request(rng), token) == 0) continue;
                            var times = new int[Samples];
                            for (int i = 0; i < Samples; ++i)
                            {
                                if (token.WaitHandle.WaitOne(120)) token.ThrowIfCancellationRequested();
                                times[i] = Probe(socket, Request(rng), token);
                            }
                            return Summary(times, ip.AddressFamily == AddressFamily.InterNetworkV6, english);
                        }
                    }
                    catch (SocketException) { token.ThrowIfCancellationRequested(); }
                    catch (ObjectDisposedException) when (token.IsCancellationRequested) { token.ThrowIfCancellationRequested(); }
                }
            }
            return Inconclusive(english);
        }

        private static byte[] Request(RandomNumberGenerator rng)
        {
            var query = new byte[20];
            rng.GetBytes(query);
            query[0] = 0; query[1] = 1; query[2] = query[3] = 0;
            query[4] = 0x21; query[5] = 0x12; query[6] = 0xa4; query[7] = 0x42;
            return query;
        }

        private static int Probe(Socket socket, byte[] query, CancellationToken token)
        {
            token.ThrowIfCancellationRequested();
            var reply = new byte[1024];
            var timer = Stopwatch.StartNew();
            try
            {
                if (socket.Send(query) != query.Length) return 0;
                for (int i = 0; i < 4; ++i)
                {
                    int left = ReplyTimeout - (int)timer.ElapsedMilliseconds;
                    if (left <= 0) break;
                    socket.ReceiveTimeout = left;
                    int count = socket.Receive(reply);
                    int elapsed = (int)timer.ElapsedMilliseconds;
                    if (elapsed <= ReplyTimeout && ValidReply(query, reply, count))
                        return Math.Max(1, elapsed);
                }
            }
            catch (SocketException) { token.ThrowIfCancellationRequested(); }
            finally { Array.Clear(reply, 0, reply.Length); }
            return 0;
        }

        private static bool ValidReply(byte[] query, byte[] reply, int count)
        {
            // Binding success, exact length, magic cookie and 96-bit transaction ID.
            if (query.Length != 20 || count < 20 || count > reply.Length ||
                reply[0] != 1 || reply[1] != 1 || (reply[2] << 8 | reply[3]) != count - 20)
                return false;
            for (int i = 4; i < 20; ++i)
                if (reply[i] != query[i]) return false;
            bool mapped = false;
            for (int offset = 20; offset < count;)
            {
                if (count - offset < 4) return false;
                int type = reply[offset] << 8 | reply[offset + 1];
                int size = reply[offset + 2] << 8 | reply[offset + 3];
                offset += 4;
                int padded = (size + 3) & ~3;
                if (padded > count - offset) return false;
                if (type == 0x0020)
                {
                    // Check only XOR-MAPPED-ADDRESS shape. Never decode or log
                    // the caller's public address or port.
                    if (mapped || !(size == 8 && reply[offset + 1] == 1 ||
                                   size == 20 && reply[offset + 1] == 2)) return false;
                    mapped = true;
                }
                offset += padded;
            }
            return mapped;
        }

        private static string Inconclusive(bool english) => english
            ? "No UDP reply from the test server. The result is inconclusive."
            : "Нет ответа по UDP от тестового сервера. Причину определить не удалось.";

        private static string Summary(int[] samples, bool ipv6, bool english)
        {
            int[] replies = samples.Where(ms => ms > 0).OrderBy(ms => ms).ToArray();
            int n = replies.Length;
            if (n == 0) return Inconclusive(english);
            int median = (replies[(n - 1) / 2] + replies[n / 2] + 1) / 2;
            int missing = (samples.Length - n) * 100 / samples.Length;
            string range = n < 2 ? "—" : (replies[n - 1] - replies[0]) + (english ? " ms" : " мс");
            string family = ipv6 ? "IPv6" : "IPv4";
            return english
                ? $"UDP · {family} · Median {median} ms\nRTT range {range} · Unanswered {missing}%"
                : $"UDP · {family} · Медиана {median} мс\nРазброс {range} · Без ответа {missing}%";
        }
    }
}
