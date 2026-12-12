using Microsoft.Win32;
using System;
using System.IO;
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

        private void SaveRestartChoice(string version)
        {
            if (String.IsNullOrEmpty(version) || Current == null) return;
            try
            {
                var choice = new Selection { profile = Current.id, services = Selected(),
                    routes = Smart(Current.id) ? plan?.routes : null };
                if (choice.services.Length == 0) choice = state.active ?? state.Initial;
                string name = RestartKey(version);
                var value = ProtectedData.Protect(Encoding.UTF8.GetBytes(json.Serialize(choice)),
                    Encoding.ASCII.GetBytes(name), DataProtectionScope.CurrentUser);
                using (var settings = Registry.CurrentUser.CreateSubKey(UpdateSettings + @"\Updates"))
                    settings.SetValue(name, value, RegistryValueKind.Binary);
            }
            catch (Exception) { } // The core's saved selection remains the fallback.
        }

        private async Task<Selection> ReadRestartChoice()
        {
            Selection choice;
            try
            {
                string name = RestartKey(BuildInfo.Version);
                using (var settings = Registry.CurrentUser.OpenSubKey(UpdateSettings + @"\Updates", true))
                {
                    if (!(settings?.GetValue(name) is byte[] data) || data.Length > 16384) return null;
                    settings.DeleteValue(name, false);
                    var clear = ProtectedData.Unprotect(data, Encoding.ASCII.GetBytes(name), DataProtectionScope.CurrentUser);
                    choice = json.Deserialize<Selection>(new UTF8Encoding(false, true).GetString(clear));
                }
            }
            catch (Exception) { return null; }
            if (choice == null) return null;
            // Validate again against this version's catalog and public suffix
            // list. A saved choice is never used to bypass normal core checks.
            string request = json.Serialize(new { action = "validate-selection", choice.profile, choice.services, choice.routes });
            if (Encoding.UTF8.GetByteCount(request) > 16384) return null;
            var result = json.Deserialize<Reply>(await client.RequestAsync(request));
            return result?.state != null && String.IsNullOrEmpty(result.error) ? choice : null;
        }
    }
}
