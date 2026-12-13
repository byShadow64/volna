using Microsoft.Win32;
using System;
using System.IO;
using System.Security.Cryptography;
using System.Text;
using System.Text.RegularExpressions;

namespace Volna
{
    // One exact, verified ZIP and its checksums per installation. A cache hit
    // still requires current GitHub metadata and the normal full verification.
    // The small deferred-choice token lives in HKCU so elevated windows never
    // write to an executable directory controlled by a standard user.
    internal static class UpdateCache
    {
        private const string Settings = @"Software\byShadow64\Volna\Updates";
        private static byte[] Binding(string root) =>
            Encoding.UTF8.GetBytes("Volna/1|" + Path.GetFullPath(root).ToUpperInvariant() + "|" + BuildInfo.Version);

        private static string TokenName(string root)
        {
            using (var sha = SHA256.Create())
                return BitConverter.ToString(sha.ComputeHash(Encoding.UTF8.GetBytes(Path.GetFullPath(root).ToUpperInvariant()))).Replace("-", "");
        }

        public static string Deferred(string root)
        {
            try
            {
                using (var settings = Registry.CurrentUser.OpenSubKey(Settings))
                    return ReadDeferred(settings, root, TokenName(root));
            }
            catch { return null; }
        }

        private static string ReadDeferred(RegistryKey settings, string root, string name)
        {
            var protectedValue = settings?.GetValue(name) as byte[];
            if (protectedValue == null || protectedValue.Length > 4096) return null;
            string key = Encoding.ASCII.GetString(ProtectedData.Unprotect(protectedValue, Binding(root), DataProtectionScope.CurrentUser));
            return Regex.IsMatch(key, @"\A[a-f0-9]{64}\z") ? key : null;
        }

        public static bool Defer(string root, string key) => ChangeDeferred(root, key, null);

        // Another window may withdraw or replace consent while the startup
        // worker contacts GitHub. Consume only the same, still-present offer.
        public static bool ConsumeDeferred(string root, string expected) =>
            !String.IsNullOrEmpty(expected) && ChangeDeferred(root, null, expected);

        private static bool ChangeDeferred(string root, string key, string expected)
        {
            try
            {
                using (var settings = Registry.CurrentUser.CreateSubKey(Settings))
                {
                    string name = TokenName(root);
                    if (key == null)
                    {
                        if (expected != null && ReadDeferred(settings, root, name) != expected) return false;
                        settings.DeleteValue(name, throwOnMissingValue: expected != null);
                        return settings.GetValue(name) == null;
                    }
                    if (!Regex.IsMatch(key, @"\A[a-f0-9]{64}\z")) return false;
                    var token = ProtectedData.Protect(Encoding.ASCII.GetBytes(key), Binding(root), DataProtectionScope.CurrentUser);
                    settings.SetValue(name, token, RegistryValueKind.Binary);
                }
                return true;
            }
            catch { return false; }
        }

        // Sizes come from the already validated offer. Never allocate using
        // a length declared by a cache file.
        internal static bool Read(string root, string key, int hashSize, int zipSize, out byte[] hashes, out byte[] zip)
        {
            hashes = zip = null;
            var bytes = UpdateFiles.ReadCache(root, key);
            if (bytes == null || bytes.Length != hashSize + zipSize) return false;
            hashes = new byte[hashSize];
            zip = new byte[zipSize];
            Buffer.BlockCopy(bytes, 0, hashes, 0, hashSize);
            Buffer.BlockCopy(bytes, hashSize, zip, 0, zipSize);
            return true;
        }

        internal static void Save(string root, string key, byte[] hashes, byte[] zip)
        {
            var bytes = new byte[hashes.Length + zip.Length];
            Buffer.BlockCopy(hashes, 0, bytes, 0, hashes.Length);
            Buffer.BlockCopy(zip, 0, bytes, hashes.Length, zip.Length);
            // A locked, truncated or unwritable cache should not invalidate
            // an already verified in-memory update. The next launch can
            // fetch it again. Destination and install checks remain separate.
            try { UpdateFiles.PutCache(root, key, bytes); }
            catch (Exception ex) when (ex is IOException || ex is UnauthorizedAccessException ||
                                       ex is CryptographicException || ex is System.Security.SecurityException) { }
        }
    }
}
