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

        // A setup helper can have a restricted token. The shell can return a
        // new process without elevation, or accept a launch without returning
        // a process handle. Only the ready signal confirms a usable session.
        private const int NoAdminToken = 740, StartupFailed = 1, ReadyTimeout = 1460;
        private const string RestrictedSuffix = ".restricted", FailureSuffix = ".failed";
        // Both the initial state and the validated draft can require a core
        // exchange (40 s each). This is an upper bound, not a startup delay.
        private const int ElevationTimeoutMs = 100000;

        private static int WaitForElevation(Process next, EventWaitHandle ready,
            EventWaitHandle restricted, EventWaitHandle failed, int timeoutMs)
        {
            var signals = new WaitHandle[] { ready, restricted, failed };
            var clock = Stopwatch.StartNew();
            while (true)
            {
                int left = (int)Math.Max(0, timeoutMs - clock.ElapsedMilliseconds);
                switch (WaitHandle.WaitAny(signals, Math.Min(120, left)))
                {
                    case 0: return 0;
                    case 1: return NoAdminToken;
                    case 2: return StartupFailed;
                }
                if (left == 0)
                {
                    // Retire the signal before a busy UI thread can delay
                    // cleanup. Late children cannot resume an expired survey.
                    ready.Dispose();
                    return ReadyTimeout;
                }
                if (next == null) continue;
                try
                {
                    if (!next.HasExited) continue;
                    // A signal can race the exit check. A zero exit by
                    // itself never proves that an elevated window is ready.
                    if (ready.WaitOne(0)) return 0;
                    int code = next.ExitCode;
                    return code == 0 ? StartupFailed : code;
                }
                catch (Win32Exception) { next = null; }
                catch (InvalidOperationException) { next = null; }
            }
        }

        private static string RestartProblem(int code)
        {
            switch (code)
            {
                case NoAdminToken:
                    return English.T("Windows снова запустила Волну без прав администратора (740). Откройте Volna.exe через «Запуск от имени администратора».");
                case ReadyTimeout:
                    return English.T("«Система» не подтвердила запуск за 100 секунд. Проверьте, нет ли запроса Windows за другими окнами.");
                case StartupFailed:
                    return English.T("Новое окно или ядро не запустилось. Проверьте, нет ли второй копии Волны в трее, и распакованы ли файлы одной версии.");
                case 1223:
                    return English.T("Срок действия запроса на перезапуск истёк. Повторите запуск.");
                default:
                    return English.T("Новая копия Волны завершилась до запуска «Системы». Код ") + code + ".";
            }
        }

        private static void RequestFromExplorer(string args)
        {
            dynamic shell = DesktopShell();
            shell.ShellExecute(Launcher, args, InstallFolder, "runas", 1);
        }

        private static async Task<int> LaunchSystem(string token, Action<string> progress,
            Func<string, Process> start, Action<string> retry)
        {
            using (var ready = CreateElevationEvent(token))
            using (var restricted = CreateElevationEvent(token + RestrictedSuffix))
            using (var failed = CreateElevationEvent(token + FailureSuffix))
            {
                string args = "--resume " + token;
                progress(English.T("Ожидаем разрешения Windows…"));
                using (var next = start(args))
                {
                    progress(English.T("Запускаем «Систему»…"));
                    int code = await Task.Run(() => WaitForElevation(next, ready, restricted, failed, ElevationTimeoutMs));
                    if (code != NoAdminToken) return code;
                }

                // Only an explicitly non-elevated child can reach this point.
                // That child exits before reading the draft. Retry the normal
                // Windows 'runas' verb once via the interactive desktop. Never
                // retry a user's cancellation or a denied shell request.
                restricted.Reset();
                progress(English.T("Запрашиваем права через Проводник Windows…"));
                retry(args);
                return await Task.Run(() => WaitForElevation(null, ready, restricted, failed, ElevationTimeoutMs));
            }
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
            bool confirmed = false;
            string stage = English.T("Не удалось подготовить перезапуск.");
            try
            {
                int code = await LaunchSystem(token, message => {
                    stage = message;
                    Notice(message, false, true);
                }, StartAdministrator, RequestFromExplorer);
                confirmed = code == 0;
                if (!confirmed) error = RestartProblem(code);
            }
            catch (Exception ex)
            {
                // Keep the original session usable. Do not copy exception
                // text, local file names, or the one-time token into the UI.
                int code = ex is Win32Exception win ? win.NativeErrorCode : ex.HResult;
                error = code == 1223 || code == unchecked((int)0x800704C7)
                    ? English.T("Перезапуск отменён.")
                    : stage + " " + English.T("Ошибка Windows. Код ") +
                        (code < 0 ? "0x" + code.ToString("X8") : code.ToString()) + ".";
            }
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
