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
            DownloadTimedOut = 7, InstallFailed = 8, RestartFailed = 9, InvalidRelease = 10, ConfirmExit = 11;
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
                    return English.T("Обновление установлено. Откройте Волну вручную.");
                case InstallFailed:
                    return English.T("Не удалось установить обновление. Закройте другие копии Волны и проверьте доступ к папке приложения. При необходимости распакуйте последний выпуск целиком.");
                default:
                    return English.T("Нет связи с установщиком. Повторите попытку.");
            }
        }

        // Windows starts this worker with standard rights. It
        // never opens a main window, starts a core or changes any network rule.
        private static bool ValidWorkerArguments(string[] args)
            => args.Length == 3 && args[0] == "--prepare" &&
                Regex.IsMatch(args[1], @"\A[a-f0-9]{64}\z") && Regex.IsMatch(args[2], @"\A[a-f0-9]{32}\z");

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
                        var fetch = ReleaseFeed.DownloadApprovedAsync(BuildInfo.Version, args[1], request.Token);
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
                        if (command != ConfirmStop && command != ConfirmExit) return 1;
                        byte result = ApplyPackage(package, command == ConfirmStop);
                        link.Send(result);
                        return result == Restarted ? 0 : 1;
                    }
                }
            }
            catch (Exception) { return 1; } // The parent owns all user feedback.
        }

        // Called only after the core confirms cleanup. Always relaunch the
        // verified target, even on a case-sensitive filesystem.
        private static byte ApplyPackage(UpdatePayload package, bool restart)
        {
            try
            {
                if (IsElevated()) return NeedStandardUser;
                UpdateFiles.CheckDestination(Launcher);
                UpdateFiles.Install(InstallFolder, package, BuildInfo.Version + ".0", BuildInfo.CoreSHA256);
            }
            catch (Exception) { return InstallFailed; }
            if (restart)
            {
                try
                {
                    var path = Path.Combine(InstallFolder, "Volna.exe");
                    using (var app = Process.Start(new ProcessStartInfo(path, "--updated " + package.Version) {
                        WorkingDirectory = InstallFolder, UseShellExecute = false }))
                        if (app == null) return RestartFailed;
                }
                catch (Exception) { return RestartFailed; }
            }
            return Restarted;
        }
    }
}
