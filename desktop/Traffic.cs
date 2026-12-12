using System;
using System.Diagnostics;
using System.Globalization;
using System.Net.NetworkInformation;
using System.Runtime.InteropServices;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Threading;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private readonly DispatcherTimer trafficTimer = new DispatcherTimer(DispatcherPriority.Background);
        private TrafficSample lastTraffic;
        private ulong lastTrafficLink;
        private int trafficEpoch, trafficNetwork;
        private bool readingTraffic;
        private readonly TrafficHistory trafficHistory = new TrafficHistory();
        private TrafficChart trafficChart;

        private void StartTraffic()
        {
            var host = Get<Border>("TrafficChart");
            trafficChart = new TrafficChart(trafficHistory);
            host.Child = trafficChart;
            trafficChart.IsVisibleChanged += ChartVisibilityChanged;
            SetTrafficTip();
            Window.IsVisibleChanged += TrafficVisibilityChanged;
            Window.StateChanged += TrafficWindowChanged;
            trafficTimer.Interval = TimeSpan.FromSeconds(1);
            trafficTimer.Tick += TrafficTick;
            UpdateTraffic();
        }

        private void SetTrafficTip()
        {
            string tip = English.T("Загрузка и отдача всех приложений Windows через основной интерфейс.\n") +
                English.T("Показана текущая активность. Тест пропускной способности не запускается.");
            Get<FrameworkElement>("Rates").ToolTip = tip;
            if (trafficChart == null) return;
            trafficChart.SetLabels(tip);
            if (trafficTimer.IsEnabled && trafficHistory.Count > 0)
            {
                var latest = trafficHistory[trafficHistory.Count - 1];
                DisplayRate(Get<TextBlock>("DownloadRate"), latest.Download, false);
                DisplayRate(Get<TextBlock>("UploadRate"), latest.Upload, false);
            }
            RefreshTrafficChart();
        }

        private void StopTraffic()
        {
            trafficEpoch++;
            trafficTimer.Stop();
            trafficTimer.Tick -= TrafficTick;
            Window.StateChanged -= TrafficWindowChanged;
            Window.IsVisibleChanged -= TrafficVisibilityChanged;
            if (trafficChart != null) trafficChart.IsVisibleChanged -= ChartVisibilityChanged;
            trafficHistory.Clear();
            lastTraffic = default;
        }

        private void ChartVisibilityChanged(object sender, DependencyPropertyChangedEventArgs args) => RefreshTrafficChart();

        private void RefreshTrafficChart()
        {
            if (trafficChart == null) return;
            if (!trafficChart.IsVisible || Window.WindowState == WindowState.Minimized || closing)
                trafficChart.Pause();
            else
                trafficChart.Update(dark, false);
        }

        private void TrafficVisibilityChanged(object sender, DependencyPropertyChangedEventArgs args) => UpdateTraffic();
        private void TrafficWindowChanged(object sender, EventArgs args) => UpdateTraffic();
        private void TrafficTick(object sender, EventArgs args) => _ = SampleTraffic();

        private void UpdateTraffic()
        {
            // Keep one sampler across tabs. Navigating away from the overview
            // must not interrupt the diagnostics timeline.
            bool visible = !closing && Window.WindowState != WindowState.Minimized && Window.IsVisible;
            if (visible == trafficTimer.IsEnabled) return;
            trafficEpoch++;
            lastTraffic = default;
            Text("DownloadRate", "—");
            Text("UploadRate", "—");
            trafficTimer.IsEnabled = visible;
            RefreshTrafficChart();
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
            if (network != networkVersion)
            {
                network = networkVersion;
                current = default;
            }
            // A missing reading (sleep, tray, no default route) invalidates
            // the delta. Remember the adapter identity across such gaps.
            if (network != trafficNetwork || current.Link != 0 && lastTrafficLink != 0 && current.Link != lastTrafficLink)
                trafficHistory.Clear();
            if (current.Link != 0) lastTrafficLink = current.Link;
            var previous = network == trafficNetwork ? lastTraffic : default;
            double seconds = (current.Time - previous.Time) / (double)Stopwatch.Frequency;
            double down = TrafficHistory.Rate(previous.Link, current.Link, previous.In, current.In, seconds);
            double up = TrafficHistory.Rate(previous.Link, current.Link, previous.Out, current.Out, seconds);
            trafficHistory.Add((current.Link == 0 ? Stopwatch.GetTimestamp() : current.Time) /
                (double)Stopwatch.Frequency, down, up);
            DisplayRate(Get<TextBlock>("DownloadRate"), down, motion);
            DisplayRate(Get<TextBlock>("UploadRate"), up, motion);
            if (trafficChart.IsVisible) trafficChart.Update(dark, motion);
            lastTraffic = current;
            trafficNetwork = network;
        }

        private static void DisplayRate(TextBlock target, double rate, bool animate)
        {
            string value = RateLabel(rate);
            if (target.Text == value) return;
            target.Text = value;
            if (animate && target.IsVisible)
                target.BeginAnimation(UIElement.OpacityProperty, Ease(.77, 1, 180));
        }

        private static string TrafficRate(ulong oldLink, ulong link, ulong before, ulong after, double seconds)
            => RateLabel(TrafficHistory.Rate(oldLink, link, before, after, seconds));

        private static string RateLabel(double rate)
        {
            if (Double.IsNaN(rate)) return "—";
            string unit = English.T(" Б/с");
            if (rate >= 1024) { rate /= 1024; unit = English.T(" КБ/с"); }
            if (rate >= 1024) { rate /= 1024; unit = English.T(" МБ/с"); }
            if (rate >= 1024) { rate /= 1024; unit = English.T(" ГБ/с"); }
            return rate.ToString(rate < 100 ? "0.#" : rate < 10000 ? "0" : "0.#E+0", TrafficCulture) + unit;
        }

        private static CultureInfo TrafficCulture => CultureInfo.GetCultureInfo(English.Enabled ? "en-US" : "ru-RU");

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
