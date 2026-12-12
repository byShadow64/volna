using Microsoft.Win32;
using System;
using System.IO;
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
                if (choice.services.Length == 0) choice = state.active ?? state.Initial;
                string name = RestartKey(version);
                var draft = new RestartDraft { choice = choice, time = DateTime.UtcNow.Ticks,
                    dns = dnsEdited ? Zones() : null, tuneDns = Get<CheckBox>("TuneDns").IsChecked == true,
                    tune = tune ? lastSurvey?.Encode() : null, full = full };
                var value = ProtectedData.Protect(Encoding.UTF8.GetBytes(json.Serialize(draft)),
                    Encoding.ASCII.GetBytes(name), DataProtectionScope.CurrentUser);
                using (var settings = Registry.CurrentUser.CreateSubKey(UpdateSettings + @"\Updates"))
                    settings.SetValue(name, value, RegistryValueKind.Binary);
                return true;
            }
            catch (Exception) { return false; }
        }

        private bool RestartAsAdmin(bool tune, bool full)
        {
            string token = Guid.NewGuid().ToString("N");
            string key = BuildInfo.Version + "|" + token;
            if (!StoreDraft(key, tune, full))
            {
                error = English.T("Откройте Волну от имени администратора и повторите выбор.");
                Render();
                return false;
            }
            bool started = false;
            try { return started = RequestAdmin("--resume " + token); }
            finally
            {
                if (!started)
                {
                    try
                    {
                        using (var settings = Registry.CurrentUser.OpenSubKey(UpdateSettings + @"\Updates", true))
                            settings?.DeleteValue(RestartKey(key), false);
                    }
                    catch (Exception) { }
                }
            }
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
            resumeDraft = draft;
            return choice;
        }
    }
}
