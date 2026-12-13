using System;
using System.Collections.Generic;
using System.ComponentModel;
using System.IO;
using System.Runtime.InteropServices;
using System.Security.Cryptography;
using System.Text;
using Microsoft.Win32.SafeHandles;

namespace Volna
{
    // Called with ordinary user privileges. Only Install requires a stopped core.
    // No names or paths are taken from the downloaded archive or version.
    internal static class UpdateFiles
    {
        private const uint ReadAttributes = 0x80, ReadData = 0x80000000, Delete = 0x10000;
        private const uint OpenReparsePoint = 0x00200000, BackupSemantics = 0x02000000;
        private const int FileDispositionInfo = 4;
        private const string Receipt = ".volna-update.receipt";

        [StructLayout(LayoutKind.Sequential)]
        private struct FileDetails
        {
            public FileAttributes Attributes;
            public System.Runtime.InteropServices.ComTypes.FILETIME Created, Accessed, Written;
            public uint Volume, SizeHigh, SizeLow, Links, IndexHigh, IndexLow;
        }

        [DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
        private static extern SafeFileHandle CreateFile(string path, uint access, FileShare share,
            IntPtr security, FileMode mode, uint flags, IntPtr template);

        [DllImport("kernel32.dll", SetLastError = true)]
        private static extern bool GetFileInformationByHandle(SafeFileHandle file, out FileDetails details);

        [DllImport("kernel32.dll", SetLastError = true)]
        private static extern bool SetFileInformationByHandle(SafeFileHandle file, int kind, ref int value, uint length);

        private static void Require(bool ok)
        {
            if (!ok) throw new IOException(English.T("Не удалось подтвердить путь или целостность файлов Волны."));
        }

        // Open the entry itself. Reject junctions, symbolic links, hard links
        // and unexpected file types before reading, moving or deleting data.
        private static SafeFileHandle Open(string path, uint access, bool directory = false)
        {
            var handle = CreateFile(path, access, directory ? FileShare.ReadWrite : FileShare.Read,
                IntPtr.Zero, FileMode.Open, OpenReparsePoint | BackupSemantics, IntPtr.Zero);
            if (!handle.IsInvalid) return handle;
            int error = Marshal.GetLastWin32Error();
            handle.Dispose();
            if (error == 2 && !directory) return null;
            throw new IOException(English.T("Windows не удалось открыть файл обновления."), new Win32Exception(error));
        }

        private static string Identify(SafeFileHandle handle, bool directory = false, bool writable = false)
        {
            FileDetails info;
            Require(handle != null);
            Require(GetFileInformationByHandle(handle, out info));
            Require((info.Attributes & FileAttributes.ReparsePoint) == 0 &&
                ((info.Attributes & FileAttributes.Directory) != 0) == directory);
            if (writable) Require((info.Attributes & FileAttributes.ReadOnly) == 0);
            if (!directory) Require(info.Links == 1 && (info.IndexLow | info.IndexHigh) != 0);
            return info.Volume.ToString("X8") + info.IndexHigh.ToString("X8") + info.IndexLow.ToString("X8");
        }

        private static string Id(string path)
        {
            using (var file = Open(path, ReadAttributes))
                return file == null ? null : Identify(file);
        }

        // Pin each directory without FILE_SHARE_DELETE before opening its
        // children. A directory cannot be renamed away during the update.
        private sealed class Folders : IDisposable
        {
            private readonly List<SafeFileHandle> handles = new List<SafeFileHandle>();
            public readonly string Desktop, Core, Marker;

            public Folders(string root)
            {
                Require(!String.IsNullOrWhiteSpace(root));
                root = root.Replace('/', '\\').TrimEnd('\\');
                Require(root.Length > 3 && root[1] == ':' && root[2] == '\\' && root.IndexOf(':', 2) < 0 &&
                    String.Equals(root, Path.GetFullPath(root), StringComparison.OrdinalIgnoreCase));
                string app = Path.Combine(root, "app");
                Desktop = Path.Combine(root, "Volna.exe");
                Core = Path.Combine(app, "Volna.Core.exe");
                Marker = Path.Combine(root, Receipt);
                try { Pin(app); }
                catch { Dispose(); throw; }
            }

            private void Pin(string path)
            {
                var parent = Directory.GetParent(path);
                if (parent != null) Pin(parent.FullName);
                var dir = Open(path, ReadAttributes, true);
                handles.Add(dir);
                Identify(dir, true);
            }

            public void Dispose()
            {
                foreach (var dir in handles) dir.Dispose();
            }
        }

        // Request the rights needed to rename or replace an image, without
        // marking it for deletion. A running copy can deny shared deletes
        // until shutdown, so a sharing violation alone cannot decide this.
        private static string CheckImage(string path)
        {
            SafeFileHandle image;
            try { image = Open(path, ReadData | Delete); }
            catch (IOException ex) when ((ex.InnerException as Win32Exception)?.NativeErrorCode == 32)
            {
                image = Open(path, ReadAttributes);
            }
            using (image) return Identify(image, writable: true);
        }

        private static void CheckStaging(string target)
        {
            // Exercise create, write and delete rights on a new sibling only.
            // DeleteOnClose binds cleanup to this handle even if the app exits.
            string path = target + "." + Guid.NewGuid().ToString("N") + ".tmp";
            using (var probe = new FileStream(path, FileMode.CreateNew, FileAccess.ReadWrite,
                FileShare.None, 4096, FileOptions.DeleteOnClose))
                Identify(probe.SafeFileHandle);
        }

        public static void CheckDestination(string executable)
        {
            Require(String.Equals(Path.GetFileName(executable), "Volna.exe", StringComparison.OrdinalIgnoreCase));
            using (var folders = new Folders(Path.GetDirectoryName(executable)))
            {
                Require(String.Equals(executable, folders.Desktop, StringComparison.OrdinalIgnoreCase));
                string desktop = CheckImage(folders.Desktop);
                // Windows also supports case-sensitive directories.
                if (executable != folders.Desktop) Require(Id(executable) == desktop);
                CheckImage(folders.Core);
                CheckStaging(folders.Desktop);
                CheckStaging(folders.Core);
            }
        }

        private const string SetupName = "Volna.Setup.exe";
        private const string CacheName = ".volna-update.cache";
        private const string JournalName = ".volna-update.transaction";

        private static byte[] ReadOwned(string path, int maxLength, out string id)
        {
            id = null;
            using (var handle = Open(path, ReadData))
            {
                if (handle == null) return null;
                id = Identify(handle);
                using (var file = new FileStream(handle, FileAccess.Read))
                using (var reader = new BinaryReader(file))
                {
                    Require(file.Length > 0 && file.Length <= maxLength);
                    return reader.ReadBytes((int)file.Length);
                }
            }
        }

        // Reserved files are always created as new siblings and flushed before
        // publication. Links, stale identities and foreign receipts are refused.
        private static void WriteNew(string path, byte[] bytes)
        {
            string staging = path + "." + Guid.NewGuid().ToString("N") + ".tmp";
            string id = null;
            try
            {
                using (var file = new FileStream(staging, FileMode.CreateNew, FileAccess.ReadWrite, FileShare.None))
                {
                    id = Identify(file.SafeFileHandle);
                    file.Write(bytes, 0, bytes.Length);
                    file.Flush(true);
                }
                Require(Id(staging) == id);
                File.Move(staging, path);
            }
            finally { RemoveOwned(staging, id); }
        }

        private static byte[] Protect(string path, byte[] data) =>
            ProtectedData.Protect(data, Encoding.UTF8.GetBytes(path), DataProtectionScope.CurrentUser);
        private static byte[] Unprotect(string path, byte[] data) =>
            ProtectedData.Unprotect(data, Encoding.UTF8.GetBytes(path), DataProtectionScope.CurrentUser);

        internal static byte[] ReadCache(string root, string key)
        {
            try
            {
                using (var folders = new Folders(root))
                {
                    var path = Path.Combine(root, CacheName);
                    string id;
                    var token = ReadOwned(path, 25 * 1024 * 1024, out id);
                    if (token == null) return null;
                    var body = Unprotect(path, token);
                    if (body.Length <= 64 || Encoding.ASCII.GetString(body, 0, 64) != key) return null;
                    var bytes = new byte[body.Length - 64];
                    Buffer.BlockCopy(body, 64, bytes, 0, bytes.Length);
                    return bytes;
                }
            }
            catch { return null; }
        }

        internal static void PutCache(string root, string key, byte[] bytes)
        {
            using (var folders = new Folders(root))
            {
                var path = Path.Combine(root, CacheName);
                string id;
                var old = ReadOwned(path, 25 * 1024 * 1024, out id);
                if (old != null)
                {
                    // A corrupt cache or one belonging to a different
                    // Windows account cannot authorize deletion. Leave it
                    // untouched. The freshly verified in-memory package is
                    // still usable, and the next launch must fetch it again.
                    byte[] body;
                    try { body = Unprotect(path, old); }
                    catch (CryptographicException) { return; }
                    if (body.Length <= 64) return;
                    if (bytes == null && Encoding.ASCII.GetString(body, 0, 64) != key) return;
                    Require(RemoveOwned(path, id));
                }
                if (bytes == null) return;
                Require(key.Length == 64 && bytes.Length <= 24 * 1024 * 1024 + 4096);
                var data = new byte[bytes.Length + 64];
                Encoding.ASCII.GetBytes(key, 0, 64, data, 0);
                Buffer.BlockCopy(bytes, 0, data, 64, bytes.Length);
                WriteNew(path, Protect(path, data));
            }
        }

        private static string SetupPath(string root) => Path.Combine(root, "app", SetupName);

        // Only the embedded worker is eligible for launch. Verify the open
        // executable while holding the ancestor directories against renaming.
        internal static System.Diagnostics.Process EnsureSetup(string root, byte[] expected, string arguments)
        {
            using (var folders = new Folders(root))
            {
                string setup = SetupPath(root);
                if (Id(setup) == null) WriteNew(setup, expected);
                using (var handle = Open(setup, ReadData))
                {
                    Identify(handle);
                    using (var file = new FileStream(handle, FileAccess.Read))
                    using (var sha = SHA256.Create())
                    {
                        Require(file.Length == expected.Length && Convert.ToBase64String(sha.ComputeHash(file)) ==
                            Convert.ToBase64String(sha.ComputeHash(expected)));
                        if (arguments == null) return null;
                        return System.Diagnostics.Process.Start(new System.Diagnostics.ProcessStartInfo(setup, arguments) {
                            WorkingDirectory = root, UseShellExecute = false
                        });
                    }
                }
            }
        }

        // A modern replacement must provide its own exact installer before
        // announcing healthy startup. The old installer creates a zero-length
        // file and journals its identity before changing either executable.
        // On interruption even that new installer can be rolled back safely.
        internal static void CompleteSetup(string root, string nonce, byte[] expected)
        {
            using (var folders = new Folders(root))
            {
                var journal = Path.Combine(root, JournalName);
                var token = ReadOwned(journal, 4096, out var identity);
                Require(token != null && Guid.TryParseExact(nonce, "N", out _));
                var fields = Encoding.ASCII.GetString(Unprotect(journal, token)).Split('|');
                string setup = SetupPath(root);
                string staging = setup + "." + nonce + ".tmp";
                Require(fields.Length == 7 && fields[0] == nonce && Id(folders.Desktop) == fields[2] &&
                    Id(folders.Core) == fields[4] && Id(setup + "." + nonce + ".bak") == fields[5] &&
                    Id(setup) == null && fields[6].Length == 24);
                const uint write = 0x40000000;
                using (var handle = Open(staging, write | ReadAttributes))
                {
                    Require(Identify(handle) == fields[6]);
                    using (var file = new FileStream(handle, FileAccess.Write))
                    {
                        Require(file.Length == 0);
                        file.Write(expected, 0, expected.Length);
                        file.Flush(true);
                    }
                }
                Require(Id(staging) == fields[6] && Id(journal) == identity);
                File.Move(staging, setup);
                EnsureSetup(root, expected, null);
            }
        }

        private static bool RestoreSetup(string path, string nonce, string original, string replacement)
        {
            if (original == null) return true;
            try
            {
                string backup = path + "." + nonce + ".bak";
                string id = Id(path);
                if (id == original) return true;
                Require(Id(backup) == original);
                if (id != null) Require(id == replacement && RemoveOwned(path, replacement));
                File.Move(backup, path);
                return Id(path) == original;
            }
            catch { return false; }
        }

        private sealed class Image
        {
            public readonly string Target, Backup, Staging, Original;
            public string Staged;
            private string digest;

            public Image(string path, string nonce)
            {
                Target = path;
                Backup = path + "." + nonce + ".bak";
                Staging = path + "." + nonce + ".tmp";
                Original = Id(path);
                Require(Original != null && Id(Backup) == null);
            }

            public Image(string target, string nonce, string original, string staged)
            {
                Target = target;
                Backup = target + "." + nonce + ".bak";
                Staging = target + "." + nonce + ".tmp";
                Original = original;
                Staged = staged;
            }

            public void Prepare(byte[] bytes)
            {
                Require(bytes != null && bytes.Length > 0);
                using (var sha = SHA256.Create())
                    digest = Convert.ToBase64String(sha.ComputeHash(bytes));
                using (var file = new FileStream(Staging, FileMode.CreateNew, FileAccess.ReadWrite, FileShare.None))
                {
                    Staged = Identify(file.SafeFileHandle);
                    file.Write(bytes, 0, bytes.Length);
                    file.Flush(true);
                }
                Verify(Staging);
            }

            public void Verify(string path)
            {
                using (var handle = Open(path, ReadData))
                {
                    Require(Identify(handle) == Staged);
                    using (var file = new FileStream(handle, FileAccess.Read))
                    using (var sha = SHA256.Create())
                        Require(Convert.ToBase64String(sha.ComputeHash(file)) == digest);
                }
            }

            // ReplaceFile can fail after moving the original to its backup.
            // Inspect the actual file identities even if the operation threw.
            public bool Restore()
            {
                try
                {
                    string current = Id(Target);
                    if (current == Original) return true;
                    Require(Id(Backup) == Original);
                    if (current != null)
                    {
                        Require(current == Staged);
                        File.Move(Target, Staging);
                    }
                    File.Move(Backup, Target);
                    return Id(Target) == Original;
                }
                catch { return false; } // Leave recovery copies in place.
            }
        }

        // A second session can update the same folder while a package
        // waits for exit. Serialize commits and reject a stale installer.
        public static void Install(string root, UpdatePayload payload, string sourceVersion, string sourceCoreHash)
            => InstallAndConfirm(root, payload, sourceVersion, sourceCoreHash, null);

        internal static void InstallAndConfirm(string root, UpdatePayload payload, string sourceVersion,
            string sourceCoreHash, Func<string, bool> confirm, bool needSetup = false)
        {
            if (payload == null) throw new ArgumentNullException(nameof(payload));
            using (var folders = new Folders(root))
            using (var gate = new FileStream(Path.Combine(root, ".volna-update.lock"), FileMode.CreateNew,
                FileAccess.Write, FileShare.None, 4096, FileOptions.DeleteOnClose))
            {
                string nonce = Guid.NewGuid().ToString("N");
                var desktop = new Image(folders.Desktop, nonce);
                var core = new Image(folders.Core, nonce);
                string journal = Path.Combine(root, JournalName);
                string setup = SetupPath(root);
                string setupId = confirm == null ? null : Id(setup);
                string setupBackup = setup + "." + nonce + ".bak";
                string setupStaging = setup + "." + nonce + ".tmp";
                string journalId = null, stagedSetupId = null;
                Require(Id(journal) == null && Id(setupBackup) == null);
                using (var desktopFile = Open(desktop.Target, ReadData))
                using (var coreFile = Open(core.Target, ReadData))
                {
                    Require(Identify(desktopFile) == desktop.Original && Identify(coreFile) == core.Original);
                    Require(System.Diagnostics.FileVersionInfo.GetVersionInfo(desktop.Target).FileVersion == sourceVersion);
                    using (var file = new FileStream(coreFile, FileAccess.Read))
                    using (var sha = SHA256.Create())
                        Require(String.Equals(BitConverter.ToString(sha.ComputeHash(file)).Replace("-", ""),
                            sourceCoreHash, StringComparison.OrdinalIgnoreCase));
                }
                try
                {
                    desktop.Prepare(payload.Desktop);
                    // Read the version resource without loading the assembly.
                    // A release labelled with the wrong version must not replace
                    // either executable, even when all its checksums match.
                    var info = System.Diagnostics.FileVersionInfo.GetVersionInfo(desktop.Staging);
                    Require(info.FileVersion == payload.Version + ".0");
                    core.Prepare(payload.Core);
                    Require(Id(desktop.Target) == desktop.Original && Id(core.Target) == core.Original);
                    if (confirm != null)
                    {
                        Require(setupId != null);
                        if (needSetup)
                        {
                            using (var file = new FileStream(setupStaging, FileMode.CreateNew, FileAccess.ReadWrite, FileShare.None))
                                stagedSetupId = Identify(file.SafeFileHandle);
                        }
                        var transaction = String.Join("|", nonce, desktop.Original, desktop.Staged, core.Original,
                            core.Staged, setupId, stagedSetupId ?? "");
                        WriteNew(journal, Protect(journal, Encoding.ASCII.GetBytes(transaction)));
                        journalId = Id(journal);
                    }
                    try
                    {
                        // The running image can be renamed, but not overwritten.
                        // Publish the new launcher only after its core is ready.
                        File.Move(desktop.Target, desktop.Backup);
                        File.Replace(core.Staging, core.Target, core.Backup);
                        File.Move(desktop.Staging, desktop.Target);
                        core.Verify(core.Target);
                        desktop.Verify(desktop.Target);
                        if (confirm != null)
                        {
                            Require(Id(setup) == setupId);
                            File.Move(setup, setupBackup);
                            Require(confirm(nonce));
                            Require(!needSetup || Id(setup) == stagedSetupId);
                            // A complete, verified installation may now replace
                            // the original pair. Failure to clear a journal
                            // cannot silently invalidate a working installation.
                            Require(RemoveOwned(journal, journalId));
                        }
                    }
                    catch (Exception ex)
                    {
                        bool coreRestored = core.Restore();
                        bool desktopRestored = desktop.Restore();
                        bool setupRestored = RestoreSetup(setup, nonce, setupId, stagedSetupId);
                        if (!coreRestored || !desktopRestored || !setupRestored)
                            throw new IOException(English.T("Не удалось вернуть предыдущую версию. Сохраните файлы .bak и распакуйте выпуск в новую папку."), ex);
                        if (journalId != null) RemoveOwned(journal, journalId);
                        throw;
                    }
                }
                finally
                {
                    RemoveOwned(desktop.Staging, desktop.Staged);
                    RemoveOwned(core.Staging, core.Staged);
                    RemoveOwned(setupStaging, stagedSetupId);
                }

                // A background reader can temporarily pin either old image.
                // Attempt both removals and retain exact IDs for retry.
                bool coreDeleted = RemoveOwned(core.Backup, core.Original);
                bool desktopDeleted = RemoveOwned(desktop.Backup, desktop.Original);
                if (!coreDeleted || !desktopDeleted || setupId != null)
                    Remember(folders, nonce, desktop, core, setupId, coreDeleted);
            }
        }

        // A terminated installer can leave an interrupted swap. Before a
        // subsequent normal launch, restore only the original file identities
        // recorded by this Windows account. Never trust a path from the journal.
        internal static bool Recover(string root)
        {
            string path = Path.Combine(root, JournalName);
            if (!File.Exists(path)) return false;
            using (var folders = new Folders(root))
            using (var gate = new FileStream(Path.Combine(root, ".volna-update.lock"), FileMode.CreateNew,
                FileAccess.Write, FileShare.None, 4096, FileOptions.DeleteOnClose))
            {
                var token = ReadOwned(path, 4096, out var identity);
                if (token == null) return false;
                string[] fields = Encoding.ASCII.GetString(Unprotect(path, token)).Split('|');
                Guid parsed;
                Require(fields.Length == 7 && Guid.TryParseExact(fields[0], "N", out parsed));
                var nonce = fields[0];
                var desktop = new Image(folders.Desktop, nonce, fields[1], fields[2]);
                var core = new Image(folders.Core, nonce, fields[3], fields[4]);
                string setup = SetupPath(root);
                string backup = setup + "." + nonce + ".bak";
                Require(Id(setup) == fields[5] || ((Id(setup) == null || Id(setup) == fields[6]) && Id(backup) == fields[5]));
                bool changed = Id(desktop.Target) != desktop.Original;
                Require(core.Restore() && desktop.Restore());
                Require(RestoreSetup(setup, nonce, fields[5], fields[6]));
                RemoveOwned(setup + "." + nonce + ".tmp", fields[6]);
                RemoveOwned(desktop.Staging, desktop.Staged);
                RemoveOwned(core.Staging, core.Staged);
                Require(RemoveOwned(path, identity));
                return changed;
            }
        }

        // Delete through the handle whose identity was checked. Never scan
        // for backups, use a wildcard, or delete an unknown path by name.
        private static bool RemoveOwned(string path, string expected)
        {
            if (expected == null) return false;
            try
            {
                using (var file = Open(path, Delete | ReadAttributes))
                {
                    if (file == null || Identify(file) != expected) return false;
                    int delete = 1;
                    return SetFileInformationByHandle(file, FileDispositionInfo, ref delete, sizeof(int));
                }
            }
            catch { return false; }
        }

        // Windows normally keeps the old executable mapped until process exit.
        // Bind a single cleanup receipt to this user, installation and file IDs.
        private static void Remember(Folders folders, string nonce, Image desktop, Image core, string setup, bool coreDeleted)
        {
            try
            {
                // Keep receipts readable by 0.3.x when no old core remains.
                // An identity is only useful while its backup actually exists.
                var text = String.Join("|", nonce, desktop.Original, desktop.Staged, core.Staged, setup ?? "");
                if (!coreDeleted) text += "|" + core.Original;
                var token = ProtectedData.Protect(Encoding.ASCII.GetBytes(text),
                    Encoding.UTF8.GetBytes(folders.Marker), DataProtectionScope.CurrentUser);
                using (var file = new FileStream(folders.Marker, FileMode.CreateNew, FileAccess.Write, FileShare.None))
                    file.Write(token, 0, token.Length);
            }
            catch { } // Cleanup is optional once both installed files have passed verification.
        }

        public static void Cleanup(string root)
        {
            try
            {
                using (var folders = new Folders(root))
                {
                    string marker;
                    byte[] token;
                    using (var handle = Open(folders.Marker, ReadData))
                    {
                        if (handle == null) return;
                        marker = Identify(handle);
                        using (var file = new FileStream(handle, FileAccess.Read))
                        using (var reader = new BinaryReader(file))
                        {
                            Require(file.Length > 0 && file.Length <= 4096);
                            token = reader.ReadBytes((int)file.Length);
                        }
                    }
                    var text = ProtectedData.Unprotect(token, Encoding.UTF8.GetBytes(folders.Marker), DataProtectionScope.CurrentUser);
                    var fields = Encoding.ASCII.GetString(text).Split('|');
                    Guid nonce;
                    // Legacy receipts predate the setup (5) or old core (6).
                    if (fields.Length < 4 || fields.Length > 6 || !Guid.TryParseExact(fields[0], "N", out nonce) ||
                        Id(folders.Desktop) != fields[2] || Id(folders.Core) != fields[3]) return;
                    string backup = folders.Desktop + "." + nonce.ToString("N") + ".bak";
                    if (Id(backup) != null && !RemoveOwned(backup, fields[1])) return;
                    if (fields.Length >= 5 && fields[4].Length != 0)
                    {
                        string setup = SetupPath(root) + "." + nonce.ToString("N") + ".bak";
                        if (Id(setup) != null && !RemoveOwned(setup, fields[4])) return;
                    }
                    if (fields.Length == 6)
                    {
                        string core = folders.Core + "." + nonce.ToString("N") + ".bak";
                        if (Id(core) != null && !RemoveOwned(core, fields[5])) return;
                    }
                    RemoveOwned(folders.Marker, marker);
                }
            }
            catch { } // Retain every file when the receipt or any path cannot be verified.
        }
    }
}
