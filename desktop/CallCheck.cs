using System;
using System.Collections.Generic;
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

        // The connectivity check uses this one-shot API. The window receives
        // the same reading and decides on the UI thread whether it is current.
        internal static async Task<string> MeasureAsync(CancellationToken token, bool english) =>
            (await ObserveAsync(token).ConfigureAwait(false)).Describe(english);

        internal static async Task<Reading> ObserveAsync(CancellationToken token)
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
                    if (addresses.Length == 0) return new Reading(dnsFailed: true);
                    var result = await Task.Run(() => Measure(addresses, ct), ct).ConfigureAwait(false);
                    ct.ThrowIfCancellationRequested();
                    return result;
                }
                catch (OperationCanceledException) when (!token.IsCancellationRequested)
                {
                    return new Reading();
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

        private static Reading Measure(IPAddress[] addresses, CancellationToken token)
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
                            return new Reading(ip, times);
                        }
                    }
                    catch (SocketException) { token.ThrowIfCancellationRequested(); }
                    catch (ObjectDisposedException) when (token.IsCancellationRequested) { token.ThrowIfCancellationRequested(); }
                }
            }
            return new Reading();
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

        internal sealed class Reading
        {
            // Only the Cloudflare destination is retained in memory, never
            // the mapped client address. No individual timings are retained.
            internal readonly IPAddress Peer;
            internal readonly int Median, Range, Unanswered, Attempts;
            private readonly bool dnsFailed;

            internal Reading(bool dnsFailed = false) { this.dnsFailed = dnsFailed; }

            internal Reading(IPAddress peer, int[] samples)
            {
                Peer = peer;
                Attempts = samples.Length;
                var replies = samples.Where(ms => ms > 0).OrderBy(ms => ms).ToArray();
                int n = replies.Length;
                Unanswered = Attempts - n;
                if (n > 0) Median = (replies[(n - 1) / 2] + replies[n / 2] + 1) / 2;
                Range = n < 2 ? -1 : replies[n - 1] - replies[0];
            }

            internal string Describe(bool english)
            {
                if (dnsFailed)
                    return english ? "Could not resolve the test server. UDP was not tested."
                                   : "Не удалось определить адрес сервера. UDP не проверен.";
                if (Median == 0) return Inconclusive(english);
                string family = Peer.AddressFamily == AddressFamily.InterNetworkV6 ? "IPv6" : "IPv4";
                string range = Range < 0 ? "—" : Range + (english ? " ms" : " мс");
                int missing = Unanswered * 100 / Attempts;
                return english
                    ? $"UDP · {family} · Median {Median} ms\nRTT range {range} · Unanswered {missing}%"
                    : $"UDP · {family} · Медиана {Median} мс\nРазброс {range} · Без ответа {missing}%";
            }
        }

        // Keep the summary entry point for offline checks of older releases.
        private static string Summary(int[] samples, bool ipv6, bool english) =>
            new Reading(ipv6 ? IPAddress.IPv6None : IPAddress.None, samples).Describe(english);

        // Only explicitly requested, completed tests on one endpoint can
        // contribute. Do not mix warm-up failures with ten timed requests.
        internal sealed class Trend
        {
            private readonly List<Reading> history = new List<Reading>(5);
            private DateTime last;

            internal void Clear() => history.Clear();

            internal string Record(Reading current, bool english, DateTime now)
            {
                string text = current.Describe(english);
                if (current.Peer == null || current.Attempts != Samples)
                {
                    Clear();
                    return text;
                }
                if (history.Count > 0 && (now < last || now - last >= TimeSpan.FromMinutes(30) ||
                    !history.Last().Peer.Equals(current.Peer))) Clear();
                last = now;
                if (history.Count == 5) history.RemoveAt(0);
                history.Add(current);
                if (current.Unanswered == Samples)
                    text = english ? "After warm-up, none of 10 UDP requests received a reply."
                                   : "После пробного ответа ни один из 10 запросов UDP не получил ответа.";
                if (history.Count < 2) return text;
                var previous = history[history.Count - 2];
                string ms = english ? " ms" : " мс";
                string median = previous.Median > 0 ? previous.Median + ms : "—";
                string range = previous.Range >= 0 ? previous.Range + ms : "—";
                int missing = previous.Unanswered * 100 / Samples;
                text += english
                    ? $"\nPrevious · Median {median} · Range {range} · Unanswered {missing}%"
                    : $"\nРанее · медиана {median} · разброс {range} · без ответа {missing}%";

                // 10 attempts give 10-point resolution. One miss, or a
                // single unusually slow run, is never enough for a warning.
                string warning = null;
                if (current.Unanswered >= 2 && previous.Unanswered >= 2)
                    warning = english ? "Repeated missing replies." : "Два замера с пропусками ответов.";
                else if (history.Count >= 3 && current.Unanswered <= 5 && previous.Unanswered <= 5)
                {
                    var baseline = history.Take(history.Count - 2).Where(r => r.Unanswered <= 5).ToArray();
                    if (baseline.Length > 0)
                    {
                        // Larger middle value on even sizes is conservative.
                        int middle = baseline.Length / 2;
                        int typical = baseline.OrderBy(r => r.Median).ElementAt(middle).Median;
                        int spread = baseline.OrderBy(r => r.Range).ElementAt(middle).Range;
                        if (Math.Min(current.Median, previous.Median) >= typical + Math.Max(50, (typical + 1) / 2))
                            warning = english ? "Latency stayed high for two tests." : "Задержка повышена два замера подряд.";
                        else if (Math.Min(current.Range, previous.Range) >= spread + Math.Max(30, spread))
                            warning = english ? "RTT variation stayed high for two tests." : "Разброс вырос в двух замерах подряд.";
                    }
                }
                if (warning == null) return text;
                return text + "\n" + warning + (english ? " Pause downloads and retest." : "Приостановите загрузки и повторите тест.");
            }
        }
    }
}
