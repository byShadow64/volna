using System;
using System.Diagnostics;
using System.Globalization;
using System.Net.NetworkInformation;
using System.Runtime.InteropServices;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Threading;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private readonly DispatcherTimer trafficTimer = new DispatcherTimer(DispatcherPriority.Background);
        private TrafficSample lastTraffic;
        private int trafficEpoch, trafficNetwork;
        private bool readingTraffic;

        private void StartTraffic()
        {
            var rates = Get<FrameworkElement>("Rates");
            SetTrafficTip();
            rates.IsVisibleChanged += TrafficVisibilityChanged;
            Window.StateChanged += TrafficWindowChanged;
            trafficTimer.Interval = TimeSpan.FromSeconds(1);
            trafficTimer.Tick += TrafficTick;
            UpdateTraffic();
        }

        private void SetTrafficTip()
        {
            Get<FrameworkElement>("Rates").ToolTip = English.T("Загрузка и отдача всех приложений Windows через основной интерфейс.\n") +
                English.T("Показана текущая активность. Тест пропускной способности не запускается.");
        }

        private void StopTraffic()
        {
            trafficEpoch++;
            trafficTimer.Stop();
            trafficTimer.Tick -= TrafficTick;
            Window.StateChanged -= TrafficWindowChanged;
            Get<FrameworkElement>("Rates").IsVisibleChanged -= TrafficVisibilityChanged;
            lastTraffic = default;
        }

        private void TrafficVisibilityChanged(object sender, DependencyPropertyChangedEventArgs args) => UpdateTraffic();
        private void TrafficWindowChanged(object sender, EventArgs args) => UpdateTraffic();
        private void TrafficTick(object sender, EventArgs args) => _ = SampleTraffic();

        private void UpdateTraffic()
        {
            bool visible = !closing && Window.WindowState != WindowState.Minimized && Get<FrameworkElement>("Rates").IsVisible;
            if (visible == trafficTimer.IsEnabled) return;
            trafficEpoch++;
            lastTraffic = default;
            Text("DownloadRate", "—");
            Text("UploadRate", "—");
            trafficTimer.IsEnabled = visible;
            if (visible) _ = SampleTraffic();
        }

        private async Task SampleTraffic()
        {
            if (readingTraffic || !trafficTimer.IsEnabled) return;
            readingTraffic = true;
            int epoch = trafficEpoch, network = networkVersion;
            TrafficSample current;
            try { current = await Task.Run(ReadTraffic); }
            catch (DllNotFoundException) { current = default; }
            catch (EntryPointNotFoundException) { current = default; }
            finally { readingTraffic = false; }

            if (closing || epoch != trafficEpoch) return;
            if (network != networkVersion) current = default;
            var previous = network == trafficNetwork ? lastTraffic : default;
            double seconds = (current.Time - previous.Time) / (double)Stopwatch.Frequency;
            Text("DownloadRate", TrafficRate(previous.Link, current.Link, previous.In, current.In, seconds));
            Text("UploadRate", TrafficRate(previous.Link, current.Link, previous.Out, current.Out, seconds));
            lastTraffic = current;
            trafficNetwork = network;
        }

        private static string TrafficRate(ulong oldLink, ulong link, ulong before, ulong after, double seconds)
        {
            // Drop intervals spanning a disconnect, counter reset or system sleep.
            if (link == 0 || link != oldLink || after < before || !(seconds > 0 && seconds <= 5)) return "—";
            double rate = (after - before) / seconds;
            string unit = English.T(" Б/с");
            if (rate >= 1024) { rate /= 1024; unit = English.T(" КБ/с"); }
            if (rate >= 1024) { rate /= 1024; unit = English.T(" МБ/с"); }
            if (rate >= 1024) { rate /= 1024; unit = English.T(" ГБ/с"); }
            return rate.ToString(rate < 100 ? "0.#" : "0", CultureInfo.GetCultureInfo(English.Enabled ? "en-US" : "ru-RU")) + unit;
        }

        private struct TrafficSample
        {
            public ulong Link, In, Out;
            public long Time;
        }

        private static TrafficSample ReadTraffic()
        {
            // AF_UNSPEC includes IPv6-only networks. No socket or remote probe
            // is needed to find the default routes in the local routing table.
            if (GetIpForwardTable2(0, out var table) != 0) return default;
            try
            {
                int count = Marshal.ReadInt32(table);
                var best = default(TrafficSample);
                ulong bestCost = ulong.MaxValue;
                // MIB_IPFORWARD_TABLE2 aligns its first row on an 8-byte boundary.
                var ptr = IntPtr.Add(table, 8);
                for (int i = 0; i < count; i++, ptr = IntPtr.Add(ptr, Route.Size))
                {
                    var route = Marshal.PtrToStructure<Route>(ptr);
                    if (route.PrefixLength != 0 || route.Loopback != 0 || route.Luid == 0) continue;
                    var ip = new IpInterface { Family = route.Family, Luid = route.Luid };
                    if (GetIpInterfaceEntry(ref ip) != 0 || ip.Connected == 0) continue;
                    ulong cost = (ulong)route.Metric + ip.Metric;
                    if (cost > bestCost || (cost == bestCost && route.Luid >= best.Link)) continue;
                    var row = new InterfaceCounters { Luid = route.Luid };
                    if (GetIfEntry2(ref row) != 0 || row.Status != OperationalStatus.Up ||
                        row.Type == NetworkInterfaceType.Loopback) continue;
                    // A VPN tunnel and its physical adapter can both be active.
                    // Keep a single route, using the LUID to break metric ties.
                    bestCost = cost;
                    best = new TrafficSample { Link = row.Luid, In = row.InOctets, Out = row.OutOctets,
                        Time = Stopwatch.GetTimestamp() };
                }
                return best;
            }
            finally { FreeMibTable(table); }
        }

        // Windows x64 IP Helper ABI (netioapi.h). Leave names and addresses
        // opaque and reserve the full native row for each in/out parameter.
        [StructLayout(LayoutKind.Explicit, Size = Route.Size)]
        private struct Route // MIB_IPFORWARD_ROW2
        {
            public const int Size = 104;
            [FieldOffset(0)] public ulong Luid;
            [FieldOffset(12)] public ushort Family;
            [FieldOffset(40)] public byte PrefixLength;
            [FieldOffset(84)] public uint Metric;
            [FieldOffset(92)] public byte Loopback;
        }

        [StructLayout(LayoutKind.Explicit, Size = 176)]
        private struct IpInterface // MIB_IPINTERFACE_ROW
        {
            [FieldOffset(0)] public ushort Family;
            [FieldOffset(8)] public ulong Luid;
            [FieldOffset(148)] public uint Metric;
            [FieldOffset(156)] public byte Connected;
        }

        [StructLayout(LayoutKind.Explicit, Size = 1352)]
        private struct InterfaceCounters // MIB_IF_ROW2
        {
            [FieldOffset(0)] public ulong Luid;
            [FieldOffset(1128)] public NetworkInterfaceType Type;
            [FieldOffset(1156)] public OperationalStatus Status;
            [FieldOffset(1208)] public ulong InOctets;
            [FieldOffset(1280)] public ulong OutOctets;
        }

        [DefaultDllImportSearchPaths(DllImportSearchPath.System32)]
        [DllImport("iphlpapi.dll", ExactSpelling = true)]
        private static extern uint GetIpForwardTable2(ushort family, out IntPtr table);
        [DefaultDllImportSearchPaths(DllImportSearchPath.System32)]
        [DllImport("iphlpapi.dll", ExactSpelling = true)]
        private static extern void FreeMibTable(IntPtr table);
        [DefaultDllImportSearchPaths(DllImportSearchPath.System32)]
        [DllImport("iphlpapi.dll", ExactSpelling = true)]
        private static extern uint GetIpInterfaceEntry(ref IpInterface row);
        [DefaultDllImportSearchPaths(DllImportSearchPath.System32)]
        [DllImport("iphlpapi.dll", ExactSpelling = true)]
        private static extern uint GetIfEntry2(ref InterfaceCounters row);
    }
}
