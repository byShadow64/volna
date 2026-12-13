using System;
using System.Diagnostics;
using System.IO;
using System.Text.RegularExpressions;
using System.Threading;
using System.Threading.Tasks;

namespace Volna
{
    internal sealed partial class Desktop
    {
        // Only the installed executable can be started. No user text, paths
        // from the feed, shell commands or credentials enter this interface.
        internal static void StartBasicUser(string args)
        {
            if (args == null || !Regex.IsMatch(args, @"\A(?:--prepare [a-f0-9]{64} |--ai-window |--playback [a-f0-9]{32} [1-9][0-9]{3,4} (?:0|[1-9][0-9]{3,4}) )[a-f0-9]{32}\z"))
                throw new ArgumentException(nameof(args));
            var start = new ProcessStartInfo(Path.Combine(Environment.SystemDirectory, "runas.exe")) {
                Arguments = "/trustlevel:0x20000 \"\\\"" + Launcher + "\\\" " + args + "\"",
                WorkingDirectory = InstallFolder, UseShellExecute = false, CreateNoWindow = true
            };
            using (var broker = Process.Start(start))
                if (broker == null || !broker.WaitForExit(10000) || broker.ExitCode != 0)
                    throw new InvalidOperationException(UpdateProblem(NeedStandardUser));
        }

        // Explorer can itself run elevated, or be absent in a remote session.
        // Each attempt has a fresh channel. The child checks its own rights
        // before opening a window, fetching a release or touching files.
        private static async Task<UpdateLink> OpenHelper(string prefix, bool ai, CancellationToken cancel,
            bool simulateElevatedShell = false)
        {
            bool direct = simulateElevatedShell || !IsElevated();
            for (int attempt = 0; attempt < 2; attempt++)
            {
                cancel.ThrowIfCancellationRequested();
                string nonce = Guid.NewGuid().ToString("N");
                string args = prefix + nonce;
                UpdateLink link = null;
                try
                {
                    if (attempt != 0)
                        await Task.Run(() => StartBasicUser(args), cancel);
                    else if (direct)
                    {
                        using (var child = Process.Start(new ProcessStartInfo(Launcher, args) {
                            WorkingDirectory = InstallFolder, UseShellExecute = false
                        }))
                            if (child == null) throw new IOException();
                    }
                    else
                    {
                        dynamic shell = DesktopShell();
                        shell.ShellExecute(Launcher, args, InstallFolder, "open", 1);
                    }
                    link = await Task.Run(() => ai ? UpdateLink.ConnectAI(nonce) : UpdateLink.Connect(nonce), cancel);
                }
                catch (OperationCanceledException) { throw; }
                catch (Exception) when (attempt == 0 && !simulateElevatedShell) { continue; }
                catch (Exception) { throw new InvalidOperationException(UpdateProblem(NeedStandardUser)); }

                try
                {
                    byte code = await Task.Run(() => link.Read(ai ? 15000 : 100000, cancel), cancel);
                    if (simulateElevatedShell && attempt == 0 && code != NeedStandardUser)
                        throw new InvalidOperationException("The first worker did not report elevation.");
                    if (code == ReadyToInstall) return link;
                    if (code == InvalidRelease) throw new ReleaseFeed.VerificationFailure();
                    if (attempt != 0 || code != NeedStandardUser)
                        throw new InvalidOperationException(UpdateProblem(code));
                }
                catch { link.Dispose(); throw; }
                link.Dispose();
            }
            throw new InvalidOperationException(UpdateProblem(NeedStandardUser));
        }
    }
}
