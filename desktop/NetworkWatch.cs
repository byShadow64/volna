using System;
using System.Collections.Generic;
using System.Linq;
using System.Runtime.InteropServices;
using System.Security.Cryptography;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Threading;
using Microsoft.Win32;

namespace Volna
{
    internal sealed partial class Desktop
    {
        // Only the vtable prefix up to GetNetworkId is needed. The slot order
        // is defined in the Windows SDK netlistmgr.h (all three are dual).
        [ComImport, Guid("DCB00000-570F-4A9B-8D69-199FDBA5723B"), InterfaceType(ComInterfaceType.InterfaceIsDual)]
        private interface INetworkList
        {
            void GetNetworks(int flags, out IConnectedNetworks networks);
        }

        [ComImport, Guid("DCB00003-570F-4A9B-8D69-199FDBA5723B"), InterfaceType(ComInterfaceType.InterfaceIsDual)]
        private interface IConnectedNetworks
        {
            void SkipEnumeratorSlot();
            [PreserveSig] int Next(uint count, out IConnectedNetwork network, ref uint fetched);
        }

        [ComImport, Guid("DCB00002-570F-4A9B-8D69-199FDBA5723B"), InterfaceType(ComInterfaceType.InterfaceIsDual)]
        private interface IConnectedNetwork
        {
            void SkipNameSlot();
            void SkipSetNameSlot();
            void SkipDescriptionSlot();
            void SkipSetDescriptionSlot();
            void GetNetworkId(out Guid id);
        }

        private static string NetworkFingerprint()
        {
            INetworkList manager = null;
            IConnectedNetworks networks = null;
            try
            {
                var clsid = new Guid("DCB00C01-570F-4A9B-8D69-199FDBA5723B");
                manager = (INetworkList)Activator.CreateInstance(Type.GetTypeFromCLSID(clsid));
                manager.GetNetworks(1, out networks);
                var ids = new SortedSet<string>(StringComparer.Ordinal);
                while (true)
                {
                    uint fetched = 0;
                    int status = networks.Next(1, out var item, ref fetched);
                    if (status == 1 && fetched == 0) break;
                    if (status != 0 || fetched != 1 || item == null) return null;
                    try
                    {
                        item.GetNetworkId(out var id);
                        if (id == Guid.Empty || !ids.Add(id.ToString("N")) || ids.Count > 16) return null;
                    }
                    finally { Marshal.ReleaseComObject(item); }
                }
                if (ids.Count == 0) return null;
                using (var key = Registry.CurrentUser.CreateSubKey(UpdateSettings))
                {
                    var salt = key.GetValue("NetworkSalt") as byte[];
                    if (salt?.Length != 32)
                    {
                        salt = new byte[32];
                        using (var rng = RandomNumberGenerator.Create()) rng.GetBytes(salt);
                        key.SetValue("NetworkSalt", salt, RegistryValueKind.Binary);
                    }
                    using (var mac = new HMACSHA256(salt))
                        return BitConverter.ToString(mac.ComputeHash(Encoding.ASCII.GetBytes(String.Join(",", ids))))
                            .Replace("-", "").ToLowerInvariant();
                }
            }
            catch (Exception) { return null; } // A fresh tune is always available without NLM.
            finally
            {
                if (networks != null) Marshal.ReleaseComObject(networks);
                if (manager != null) Marshal.ReleaseComObject(manager);
            }
        }

        private readonly DispatcherTimer health = new DispatcherTimer();
        private readonly Queue<DateTime> attempts = new Queue<DateTime>();
        private bool repairing, checkingHealth, resumeWatcher;
        private string managedChoice;
        private HashSet<(string Service, string Host)> firstFailures = new HashSet<(string, string)>();
        private DateTime firstFailureAt;
        private int VolatileNetwork => Volatile.Read(ref addressVersion);

        private void InitializeRepair()
        {
            var toggle = Get<CheckBox>("AutoRepair");
            toggle.IsChecked = Preference("AutoRepair");
            toggle.Click += (_, e) =>
            {
                if (!Remember("AutoRepair", toggle.IsChecked == true))
                    Notice(English.T("Настройка действует до закрытия окна."), false, false);
                firstFailures.Clear();
                ScheduleHealth(12);
                if (state != null) RenderObservation();
            };
            health.Tick += (_, e) => RunHealth();
            try { SystemEvents.PowerModeChanged += PowerChanged; resumeWatcher = true; }
            catch (InvalidOperationException) { }
            catch (System.Runtime.InteropServices.ExternalException) { }
        }

        private void PowerChanged(object sender, PowerModeChangedEventArgs e)
        {
            if (e.Mode == PowerModes.Resume) OnAddressChanged(sender, EventArgs.Empty);
        }

        private void ScheduleHealth(int seconds)
        {
            health.Stop();
            if (closing || disconnected || state?.autoManaged != true || Get<CheckBox>("AutoRepair").IsChecked != true) return;
            health.Interval = TimeSpan.FromSeconds(seconds);
            health.Start();
        }

        private bool CanRepair() => !closing && !disconnected && state?.autoManaged == true && !Busy && !MediaBusy &&
            !surveyOpen && !decidingClose && updatePrompt?.IsVisible != true && Get<CheckBox>("AutoRepair").IsChecked == true &&
            Current?.id == managedChoice && state.autoScope == (browser ? "browser" : "windows") &&
            state.autoServices != null && new HashSet<string>(state.autoServices).SetEquals(Selected());

        // Two separate observations must fail on the same host. Server policy,
        // TLS trust errors and authentication challenges are never repair signals.
        private static HashSet<(string Service, string Host)> RepairableFailures(Report report) =>
            new HashSet<(string, string)>((report?.results ?? Array.Empty<Result>())
                .Where(r => !r.ok && (r.problem == "network" || r.problem == "timeout" ||
                    r.problem == "dns" || r.problem == "blocked")).Select(r => (r.service, r.host)));

        private static bool ReadOnlyDns(string action) =>
            action == "dns-ping" || action == "dns-test" || action == "dns-port";

        private void RunHealth()
        {
            health.Stop();
            if (!CanRepair())
            {
                if (!ReadOnlyDns(observation)) firstFailures.Clear();
                ScheduleHealth(30);
                return;
            }
            bool online;
            try { online = System.Net.NetworkInformation.NetworkInterface.GetIsNetworkAvailable(); }
            catch (System.Net.NetworkInformation.NetworkInformationException) { online = false; }
            if (!online)
            {
                firstFailures.Clear();
                ScheduleHealth(30);
                return;
            }
            checkingHealth = true;
            _ = Exchange("check");
        }

        private static int HealthInterval(bool failed, int slow, bool risk) =>
            failed || slow > 0 ? 15 : risk ? 30 : 300;

        // A late cancellation can invalidate measurements after a plan was
        // committed. An old managed session alone is not proof of a new tune.
        private bool CommittedAutoChoice()
        {
            if (state.autoScope != (browser ? "browser" : "windows") || state.autoServices == null ||
                !new HashSet<string>(state.autoServices).SetEquals(Selected())) return false;
            if (state.active == null)
                return state.best == "direct" || (newTuneChoice != null && newTuneChoice == Current?.id);
            return Smart(state.best) && state.plan?.profile == state.best &&
                state.active.profile == state.best && Current?.id == state.best;
        }

        private void AfterOperation(string operation)
        {
            if (operation == null) return;
            bool cancelled = observationCancelled || observationVersion != VolatileNetwork;
            if (operation == "tune")
            {
                if (state.autoManaged && String.IsNullOrEmpty(error) && String.IsNullOrEmpty(state.error) &&
                    (!cancelled || CommittedAutoChoice()))
                    managedChoice = Current.id;
                repairing = false;
                forceTune = false;
            }
            bool healthResult = checkingHealth && operation == "check";
            checkingHealth = false;
            bool failed = !String.IsNullOrEmpty(error) || !String.IsNullOrEmpty(state.error);
            // Read-only DNS diagnostics must not postpone a scheduled probe
            // or consume an earlier observation retained by the core.
            if (ReadOnlyDns(operation) && CanRepair())
            {
                if (!health.IsEnabled) ScheduleHealth(30);
                return;
            }
            if (!healthResult || cancelled || !CanRepair() || failed)
            {
                firstFailures.Clear();
                // A verification series is a reason for another observation,
                // never a first failure eligible to interrupt a connection.
                bool recheck = operation == "tune" && !cancelled && !failed && CanRepair() &&
                    (RepairableFailures(lastCheck).Count != 0 ||
                     lastCheck?.results?.Any(r => r.ok && r.successes < r.attempts) == true);
                ScheduleHealth(networkChanged ? 12 : recheck ? 30 : 300);
                return;
            }
            var failures = RepairableFailures(lastCheck);
            var now = DateTime.UtcNow;
            // Match the core's evidence window, including time spent waiting
            // for the UI, the network or a read-only diagnostic.
            if (now < firstFailureAt || now - firstFailureAt > TimeSpan.FromSeconds(90)) firstFailures.Clear();
            if (state.networkSettling || (!failures.Overlaps(firstFailures) && state.slowChecks < 3 &&
                !(state.intermittent && failures.Count > 0)))
            {
                // Give an apparent recovery one extra observation before idling.
                bool recovered = failures.Count == 0 && firstFailures.Count > 0 &&
                    lastCheck?.results?.Any(r => r.ok && firstFailures.Contains((r.service, r.host))) == true;
                firstFailures = failures;
                firstFailureAt = now;
                // Allow a network-wide interruption to clear before spending
                // either of the two repair attempts on an active session.
                ScheduleHealth(state.networkSettling ? 30 :
                    HealthInterval(failures.Count != 0, state.slowChecks, recovered || state.risk != null));
                return;
            }
            firstFailures.Clear();
            while (attempts.Count > 0 && now - attempts.Peek() >= TimeSpan.FromMinutes(15)) attempts.Dequeue();
            if (attempts.Count >= 2) { ScheduleHealth(300); return; }
            int ticket = generation;
            Window.Dispatcher.InvokeAsync(() => { _ = ConsiderRepair(ticket); }, DispatcherPriority.Background);
        }

        private async Task ConsiderRepair(int ticket)
        {
            // A network change or a new operation may already have scheduled
            // a more urgent probe while this callback was queued.
            if (health.IsEnabled) return;
            // Polling increments generation. Pause just the idle poll for this
            // bounded check; user actions and network callbacks remain active.
            if (ticket != generation || !CanRepair() || networkVersion != VolatileNetwork)
            {
                ScheduleHealth(30);
                return;
            }
            // Never reuse a previous sample that outlived its own deadline.
            if (activityScan != null && !activityScan.IsCompleted)
            {
                ScheduleHealth(120);
                return;
            }
            timer.Stop();
            var scan = activityScan = Task.Run(CheckActivity);
            bool quiet = await Task.WhenAny(scan, Task.Delay(4000)) == scan && await scan;
            if (closing || disconnected) return;
            if (ticket != generation)
            {
                // A concurrent language change owns the regular poll but
                // does not complete an operation that rearms this timer.
                if (!health.IsEnabled) ScheduleHealth(30);
                return;
            }
            if (!quiet || !CanRepair() || networkVersion != VolatileNetwork || health.IsEnabled)
            {
                Schedule();
                if (!health.IsEnabled) ScheduleHealth(quiet ? 30 : 120);
                return;
            }
            attempts.Enqueue(DateTime.UtcNow);
            repairing = true;
            await Exchange("tune");
        }
    }
}
