using Microsoft.Win32;
using System;
using System.ComponentModel;
using System.Diagnostics;
using System.IO;
using System.Security.AccessControl;
using System.Security.Principal;
using System.Threading;
using System.Collections.Generic;
using System.Linq;
using System.Windows.Controls;
using System.Security.Cryptography;
using System.Text;
using System.Threading.Tasks;

namespace Volna
{
    internal sealed partial class Desktop
    {
        // Elevated and standard sessions have separate profile files. Carry
        // only a UI selection across installation, never an instruction to
        // start a profile, launch programs, change DNS or request elevation.
        private static string RestartKey(string version)
        {
            using (var sha = SHA256.Create())
            {
                string key = Path.GetFullPath(InstallFolder).ToUpperInvariant() + "|" + version;
                return "Choice-" + BitConverter.ToString(sha.ComputeHash(Encoding.UTF8.GetBytes(key))).Replace("-", "");
            }
        }

        private sealed class RestartDraft
        {
            public Selection choice { get; set; }
            public Dictionary<string, string> dns { get; set; }
            public string dnsScope { get; set; }
            public bool tuneDns { get; set; }
            public bool full { get; set; }
            public string tune { get; set; }
            public long time { get; set; }
        }

        private RestartDraft resumeDraft;
        private string elevationKey;
        private void SaveRestartChoice(string version) => StoreDraft(version, false, false);

        private bool StoreDraft(string version, bool tune, bool full)
        {
            if (String.IsNullOrEmpty(version) || Current == null) return false;
            try
            {
                var choice = new Selection { profile = Current.id, services = Selected(),
                    routes = Smart(Current.id) ? plan?.routes : null };
                if (choice.services.Length == 0) choice.services = (state.active ?? state.Initial).services;
                string name = RestartKey(version);
                var draft = new RestartDraft { choice = choice, time = DateTime.UtcNow.Ticks,
                    dns = dnsEdited ? Zones() : null, dnsScope = windowsDns ? "windows" : "browser",
                    tuneDns = Get<CheckBox>("TuneDns").IsChecked == true,
                    tune = tune ? lastSurvey?.Encode() : null, full = full };
                var value = ProtectedData.Protect(Encoding.UTF8.GetBytes(json.Serialize(draft)),
                    Encoding.ASCII.GetBytes(name), DataProtectionScope.CurrentUser);
                using (var settings = Registry.CurrentUser.CreateSubKey(UpdateSettings + @"\Updates"))
                    settings.SetValue(name, value, RegistryValueKind.Binary);
                return true;
            }
            catch (Exception) { return false; }
        }

        private bool awaitingElevation;
        private const string ElevationPrefix = @"Local\Volna.Elevation.";

        // A successful ShellExecute only means that a process was created.
        // Confirm both the Windows token and the running core before closing
        // the original window. The event carries no settings or privileges.
        private static EventWaitHandle CreateElevationEvent(string token)
        {
            var acl = new EventWaitHandleSecurity();
            using (var identity = WindowsIdentity.GetCurrent())
                acl.AddAccessRule(new EventWaitHandleAccessRule(identity.User,
                    EventWaitHandleRights.FullControl, AccessControlType.Allow));
            acl.AddAccessRule(new EventWaitHandleAccessRule(
                new SecurityIdentifier(WellKnownSidType.BuiltinAdministratorsSid, null),
                EventWaitHandleRights.Modify, AccessControlType.Allow));
            var ready = new EventWaitHandle(false, EventResetMode.ManualReset, ElevationPrefix + token, out bool created, acl);
            if (created) return ready;
            ready.Dispose();
            throw new InvalidOperationException();
        }

        private static bool ElevationEvent(string token, bool confirm)
        {
            try
            {
                // Do not keep the parent's event alive during initialization.
                // A late child must not start tuning after a timeout.
                using (var ready = EventWaitHandle.OpenExisting(ElevationPrefix + token, EventWaitHandleRights.Modify))
                    return !confirm || ready.Set();
            }
            catch (WaitHandleCannotBeOpenedException) { return false; }
            catch (UnauthorizedAccessException) { return false; }
        }

        private static bool WaitForElevation(Process next, EventWaitHandle ready)
        {
            if (next == null) return false;
            var clock = Stopwatch.StartNew();
            while (clock.Elapsed < TimeSpan.FromSeconds(30))
            {
                if (ready.WaitOne(120)) return true;
                try { if (next.HasExited) return false; }
                catch (Win32Exception) { } // Higher integrity can deny process queries.
            }
            return false;
        }

        private async Task RestartAsAdmin(bool tune, bool full)
        {
            if (closing || disconnected || preparingElevation || Busy || browser || state.supported ||
                state.active != null || state.dns != null || state.autoManaged) return;
            string token = Guid.NewGuid().ToString("N");
            string key = BuildInfo.Version + "|" + token;
            if (!StoreDraft(key, tune, full))
            {
                error = English.T("Откройте Волну от имени администратора и повторите выбор.");
                Render();
                return;
            }

            preparingElevation = awaitingElevation = true;
            timer.Stop();
            ++generation;
            Enable("Root", false);
            bool confirmed = false, declined = false;
            try
            {
                using (var ready = CreateElevationEvent(token))
                using (var next = StartAdministrator("--resume " + token))
                    confirmed = await Task.Run(() =>
                    {
                        // Retire the signal before a busy dispatcher can delay
                        // the timeout. The outer using also covers launch failure.
                        try { return WaitForElevation(next, ready); }
                        finally { ready.Dispose(); }
                    });
            }
            catch (Win32Exception ex) { declined = ex.NativeErrorCode == 1223; }
            catch (Exception) { } // Keep the original session usable on a failed launch.
            finally
            {
                awaitingElevation = false;
                try
                {
                    using (var settings = Registry.CurrentUser.OpenSubKey(UpdateSettings + @"\Updates", true))
                        settings?.DeleteValue(RestartKey(key), false);
                }
                catch (Exception) { }
            }
            if (confirmed) { Window.Close(); return; }
            preparingElevation = false;
            Enable("Root", true);
            error = declined ? English.T("Перезапуск отменён.") :
                English.T("Не удалось запустить «Систему» с правами администратора. Закройте Волну и выберите для Volna.exe «Запуск от имени администратора».");
            Render();
            Schedule();
        }

        private Selection SystemSelection(Selection restored)
        {
            if (restored != null && !IsBrowser(restored.profile)) return restored;
            // Another administrator account cannot read this user's DPAPI
            // draft. Never replay a survey or inherit that account's mode.
            resumeDraft = null;
            if (String.IsNullOrEmpty(state.error))
                error = English.T("Режим «Система» открыт. Не удалось перенести настройки. Выберите сервисы и профиль заново.");
            return new Selection { profile = state.System[0].id, services = Array.Empty<string>() };
        }

        private async Task<Selection> ReadRestartChoice()
        {
            Selection choice;
            RestartDraft draft;
            try
            {
                string name = RestartKey(elevationKey ?? BuildInfo.Version);
                using (var settings = Registry.CurrentUser.OpenSubKey(UpdateSettings + @"\Updates", true))
                {
                    if (!(settings?.GetValue(name) is byte[] data) || data.Length > 16384) return null;
                    settings.DeleteValue(name, false);
                    var clear = ProtectedData.Unprotect(data, Encoding.ASCII.GetBytes(name), DataProtectionScope.CurrentUser);
                    draft = json.Deserialize<RestartDraft>(new UTF8Encoding(false, true).GetString(clear));
                    if (elevationKey != null && (DateTime.UtcNow - new DateTime(draft.time, DateTimeKind.Utc)).Duration() >
                            TimeSpan.FromMinutes(5)) return null;
                    choice = draft.choice;
                }
            }
            catch (Exception) { return null; }
            if (choice == null) return null;
            // Validate again against this version's catalog and public suffix
            // list. A saved choice is never used to bypass normal core checks.
            string request = json.Serialize(new { action = "validate-selection", choice.profile, choice.services, choice.routes });
            if (Encoding.UTF8.GetByteCount(request) > 16384) return null;
            var result = json.Deserialize<Reply>(await client.RequestAsync(request));
            if (result?.state == null || !String.IsNullOrEmpty(result.error)) return null;
            if (draft.dns != null && !draft.dns.All(pair => dnsRows.ContainsKey(pair.Key) &&
                pair.Value != null && providers.ContainsKey(pair.Value))) return null;
            if (draft.dns != null && draft.dnsScope != "windows" && draft.dnsScope != "browser")
            {
                // Older installers did not record scope. Keep the selection
                // visible in Browser, without authorizing future DNS changes.
                draft.dnsScope = "browser";
                draft.tuneDns = false;
                draft.tune = null;
            }
            resumeDraft = draft;
            return choice;
        }
    }
}
