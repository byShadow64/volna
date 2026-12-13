using System;
using System.Diagnostics;
using System.IO;
using System.Reflection;
using System.Text.RegularExpressions;
using System.Threading;
using System.Threading.Tasks;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private const byte ReadyToInstall = 1, ConfirmStop = 2, Restarted = 3,
            NeedStandardUser = 4, DestinationBlocked = 5, NetworkFailed = 6,
            DownloadTimedOut = 7, InstallFailed = 8, RestartFailed = 9, InvalidRelease = 10, ConfirmExit = 11,
            ConfirmTray = 12, CancelDownload = 13;
#if !VOLNA_SETUP
        private static string Launcher => Assembly.GetExecutingAssembly().Location;
        private static string InstallFolder => Path.GetDirectoryName(Launcher);

        private static string UpdateProblem(byte code)
        {
            switch (code)
            {
                case NeedStandardUser:
                    return English.T("Не удалось запустить установщик с обычными правами. Проверьте параметр «Запуск от имени администратора» в свойствах Volna.exe.");
                case DestinationBlocked:
                    return English.T("Нет доступа к файлам обновления. Распакуйте весь архив в новую локальную папку и запустите Volna.exe без прав администратора.");
                case NetworkFailed:
                    return English.T("Не удалось получить обновление с GitHub. Повторите попытку позже.");
                case DownloadTimedOut:
                    return English.T("GitHub не ответил вовремя. Повторите попытку позже.");
                case InvalidRelease:
                    return English.T("Не удалось подтвердить версию или целостность выпуска. Проверьте обновления заново.");
                case RestartFailed:
                    return English.T("Не удалось запустить новую версию. Проверьте восстановление предыдущей версии.");
                case InstallFailed:
                    return English.T("Не удалось установить обновление. Закройте другие копии Волны и проверьте доступ к папке приложения. При необходимости распакуйте последний выпуск целиком.");
                default:
                    return English.T("Нет связи с установщиком. Повторите попытку.");
            }
        }

#endif
        private static bool ValidWorkerArguments(string[] args)
            => args.Length == 3 && args[0] == "--prepare" &&
                Regex.IsMatch(args[1], @"\A[a-f0-9]{64}\z") && Regex.IsMatch(args[2], @"\A[a-f0-9]{32}\z");

#if VOLNA_SETUP
        private static int RunUpdateWorker(string[] args)
        {
            if (!ValidWorkerArguments(args)) return 1;
            try
            {
                using (var link = UpdateLink.Listen(args[2]))
                {
                    if (IsElevated()) { link.Send(NeedStandardUser); return 1; }
                    try
                    {
                        UpdateFiles.CheckDestination(Launcher);
                        // An elevated window never cleans up an old installation
                        // itself. Retire a verified previous receipt here too.
                        UpdateFiles.Cleanup(InstallFolder);
                    }
                    catch (Exception) { link.Send(DestinationBlocked); return 1; }

                    using (var request = new CancellationTokenSource())
                    {
                        // Closing the progress dialog disconnects the pipe and
                        // cancels network work even while GitHub is responding.
                        var decision = link.WaitForReplyAsync();
                        var fetch = ReleaseFeed.PrepareAsync(InstallFolder, BuildInfo.Version, args[1], request.Token);
                        if (Task.WhenAny(fetch, decision).GetAwaiter().GetResult() != fetch)
                        {
                            request.Cancel();
                            try { fetch.GetAwaiter().GetResult(); } catch (Exception) { }
                            return 1;
                        }
                        UpdatePayload package;
                        try { package = fetch.GetAwaiter().GetResult(); }
                        catch (TimeoutException) { link.Send(DownloadTimedOut); return 1; }
                        catch (ReleaseFeed.VerificationFailure) { link.Send(InvalidRelease); return 1; }
                        catch (InvalidOperationException) { link.Send(NetworkFailed); return 1; }
                        if (decision.IsCompleted) return 1;
                        link.Send(ReadyToInstall);
                        byte command = decision.GetAwaiter().GetResult();
                        if (command == CancelDownload)
                        {
                            try { UpdateFiles.PutCache(InstallFolder, args[1], null); } catch { }
                            return 0;
                        }
                        if (command != ConfirmStop && command != ConfirmExit && command != ConfirmTray) return 1;
                        byte result = InstallWithProgress(package, command);
                        if (result == Restarted)
                            try { UpdateFiles.PutCache(InstallFolder, args[1], null); } catch { }
                        link.Send(result);
                        return result == Restarted ? 0 : 1;
                    }
                }
            }
            catch (Exception) { return 1; } // The parent owns all user feedback.
        }

#else
        private static byte[] EmbeddedSetup()
        {
            using (var stream = Assembly.GetExecutingAssembly().GetManifestResourceStream("Volna.Setup.exe"))
            using (var reader = new BinaryReader(stream))
            {
                if (stream.Length < 4096 || stream.Length > 2 * 1024 * 1024) throw new InvalidDataException();
                return reader.ReadBytes((int)stream.Length);
            }
        }

        // Preserve the entry point expected by older launchers. Only the
        // ordinary process can stage and run the matching embedded installer.
        private static int RunUpdateWorker(string[] args)
        {
            if (!ValidWorkerArguments(args)) return 1;
            byte code = NeedStandardUser;
            try
            {
                if (!IsElevated())
                {
                    code = DestinationBlocked;
                    using (var worker = UpdateFiles.EnsureSetup(InstallFolder, EmbeddedSetup(), String.Join(" ", args)))
                    {
                        if (worker == null) throw new IOException();
                        worker.WaitForExit();
                        UpdateFiles.Cleanup(InstallFolder);
                        return worker.ExitCode;
                    }
                }
            }
            catch { }
            try { using (var link = UpdateLink.Listen(args[2])) link.Send(code); }
            catch { }
            return 1;
        }

        private string startupConfirmation;
        private static bool ValidRestart(string[] args) =>
            args.Length == 1 || ((args.Length == 2 || args.Length == 3 || (args.Length == 4 && args[3] == "tray")) &&
            args[1] == BuildInfo.Version && (args.Length == 2 || Regex.IsMatch(args[2], @"\A[a-f0-9]{32}\z")));

        private void ReportStartup()
        {
            if (!updated || IsElevated()) return;
            if (startupConfirmation != null)
            {
                using (var ready = EventWaitHandle.OpenExisting(@"Local\Volna.Ready." + startupConfirmation))
                {
                    UpdateFiles.CompleteSetup(InstallFolder, startupConfirmation, EmbeddedSetup());
                    ready.Set();
                }
                startupConfirmation = null;
            }
            _ = Task.Run(() =>
            {
                // Both the launcher and the previous broker may still have
                // their executable images mapped. Cleanup checks exact IDs.
                foreach (var delay in new[] { 300, 1200, 4000, 10000 })
                {
                    Thread.Sleep(delay);
                    try
                    {
                        if (File.Exists(Path.Combine(InstallFolder, ".volna-update.transaction"))) continue;
                        UpdateFiles.EnsureSetup(InstallFolder, EmbeddedSetup(), null);
                        UpdateFiles.Cleanup(InstallFolder);
                        if (!File.Exists(Path.Combine(InstallFolder, ".volna-update.receipt"))) break;
                    }
                    catch { }
                }
            });
        }

        // This runs only on a real launch, before elevation and before any
        // profile, DNS, UI or core is opened. An internal relaunch is not a
        // user choosing to start Volna again.
        private static bool HandlePendingStartup(string[] args)
        {
            bool tray = args.Length == 1 && args[0] == "--startup";
            if (args.Length != 0 && !tray) return false;
            if (!IsElevated())
            {
                if (UpdateFiles.Recover(InstallFolder))
                {
                    using (var app = Process.Start(new ProcessStartInfo(Launcher, tray ? "--startup" : "") {
                        WorkingDirectory = InstallFolder, UseShellExecute = false }))
                        return app != null;
                }
                try
                {
                    UpdateFiles.Cleanup(InstallFolder);
                    UpdateFiles.EnsureSetup(InstallFolder, EmbeddedSetup(), null);
                }
                catch { } // Read-only portable installs remain usable.
            }
            string key = UpdateCache.Deferred(InstallFolder);
            if (key == null) return false;
            try
            {
                // A failed network check does not strand a user on startup.
                using (var deadline = new CancellationTokenSource(TimeSpan.FromSeconds(15)))
                using (var link = PrepareAsUser(key, deadline.Token, false).GetAwaiter().GetResult())
                {
                    // Consume the user's decision before changing any files.
                    if (!UpdateCache.ConsumeDeferred(InstallFolder, key)) return false;
                    link.Send(tray ? ConfirmTray : ConfirmStop);
                    if (link.Receive(45000) == Restarted) return true;
                }
            }
            catch (ReleaseFeed.VerificationFailure) { UpdateCache.ConsumeDeferred(InstallFolder, key); }
            catch { }
            return false;
        }
#endif
    }
}
