using System;
using System.Runtime.InteropServices;
using System.Threading;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private bool restartAfterUpdate;
        private UpdateLink preparedLink;
        private bool CanUpdate => state != null && !Busy && !closing && !disconnected && !preparingElevation;

        private Window CreateUpdateDialog(string version)
        {
            var dialog = CreateDecisionDialog();
            dialog.Title = English.T("Обновление Волны");
            ((TextBlock)dialog.FindName("Question")).Text = English.T("Обновить Волну до версии ") + version + "?";
            ((TextBlock)dialog.FindName("DialogHint")).Text =
                English.T("Волна проверит файлы до отключения профиля и DNS. После установки приложение откроется без прав администратора. Подключение можно включить вручную.");
            var later = (Button)dialog.FindName("StopAndExit");
            var install = (Button)dialog.FindName("SendToTray");
            later.Content = English.T("Позже");
            install.Content = English.T("Обновить");
            later.Click += (_, e) => dialog.DialogResult = false;
            install.Click += (_, e) => dialog.DialogResult = true;
            return dialog;
        }

        private static async Task CheckInstallLocation(CancellationToken cancel)
        {
            try { await Task.Run(() => UpdateFiles.CheckDestination(Launcher), cancel); }
            catch (OperationCanceledException) { throw; }
            catch (Exception) { throw new InvalidOperationException(UpdateProblem(DestinationBlocked)); }
        }

        private async Task UpdateNow()
        {
            string target = pendingUpdate?.Version ?? manualOffer;
            if (target == null || !CanUpdate || decidingClose || updateRequest != null) return;
            decidingClose = true;
            updateTimer.Stop();
            bool ready = false;
            try
            {
                if (CreateUpdateDialog(target).ShowDialog() != true || !CanUpdate ||
                    target != (pendingUpdate?.Version ?? manualOffer)) return;

                // Only this modal operation can request the restart. Switching
                // pages or a background poll cannot silently drop the request.
                using (var request = new CancellationTokenSource())
                {
                    var dialog = CreateProgressDialog(target);
                    string problem = null;
                    bool invalid = false;
                    dialog.Closing += (_, e) => { if (!ready) request.Cancel(); };
                    Task prepare = null;
                    async Task Prepare()
                    {
                        try
                        {
                            if (updateRestricted)
                            {
                                if (preparedLink == null) TrackInstaller(await PrepareWorker(target, request.Token));
                                if (installerResponse.IsCompleted) throw new InvalidOperationException(UpdateProblem(0));
                            }
                            else
                            {
                                await CheckInstallLocation(request.Token);
                                if (pendingUpdate == null)
                                {
                                    var package = await Task.Run(() =>
                                        ReleaseFeed.DownloadAsync(BuildInfo.Version, target, request.Token));
                                    request.Token.ThrowIfCancellationRequested();
                                    pendingUpdate = package;
                                }
                            }
                            request.Token.ThrowIfCancellationRequested();
                            ready = true;
                        }
                        catch (OperationCanceledException) { }
                        catch (TimeoutException) { problem = UpdateProblem(DownloadTimedOut); }
                        catch (ReleaseFeed.VerificationFailure ex) { problem = ex.Message; invalid = true; }
                        catch (InvalidOperationException ex) { problem = ex.Message; }
                        catch (Exception) { problem = UpdateProblem(0); }
                        finally { if (dialog.IsVisible) dialog.Close(); }
                    }
                    dialog.ContentRendered += (_, e) => { if (prepare == null) prepare = Prepare(); };
                    dialog.ShowDialog();
                    if (prepare != null) await prepare;
                    if (ready && updateRestricted && (installerResponse == null || installerResponse.IsCompleted))
                    {
                        ready = false;
                        problem = UpdateProblem(0);
                    }
                    if (!ready || !CanUpdate)
                    {
                        ForgetInstaller();
                        if (!ready)
                        {
                            manualOffer = !invalid && ReleaseFeed.OfferKey(target) != null ? target : null;
                            pendingUpdate = null;
                        }
                        Navigate("Help");
                        UpdateState(problem ?? (ready ? OfferLabel() : English.T("Обновление отменено")));
                        return;
                    }
                }
            }
            finally
            {
                decidingClose = false;
                if (!ready && pendingUpdate == null)
                    ScheduleUpdateCheck(TimeSpan.FromHours(12).TotalSeconds);
            }
            restartAfterUpdate = true;
            ExitAfterConfirmation();
        }

        private Window CreateProgressDialog(string version)
        {
            var dialog = CreateDecisionDialog();
            dialog.Title = English.T("Обновление Волны");
            ((TextBlock)dialog.FindName("Question")).Text = English.T("Подготовка версии ") + version;
            ((TextBlock)dialog.FindName("DialogHint")).Text =
                English.T("Проверяем файлы и доступ к папке приложения. Профиль и DNS пока останутся без изменений.");
            var cancel = (Button)dialog.FindName("StopAndExit");
            var install = (Button)dialog.FindName("SendToTray");
            install.Visibility = Visibility.Collapsed;
            install.IsDefault = false;
            Grid.SetColumnSpan(cancel, 3);
            cancel.Content = English.T("Отменить");
            cancel.Click += (_, e) => dialog.DialogResult = false;
            var bar = new ProgressBar { Height = 4, Margin = new Thickness(0, 20, 0, 0),
                IsIndeterminate = motion, Value = motion ? 0 : 100, BorderThickness = new Thickness(0) };
            bar.SetResourceReference(Control.ForegroundProperty, "Accent");
            bar.SetResourceReference(Control.BackgroundProperty, "Soft");
            var panel = (StackPanel)((TextBlock)dialog.FindName("DialogHint")).Parent;
            panel.Children.Insert(panel.Children.Count - 1, bar);
            return dialog;
        }

        // Explorer starts only this executable with fixed-format arguments.
        // No downloaded file is ever written or launched at elevated rights.
        [ComImport, Guid("85CB6900-4D95-11CF-960C-0080C7F4EE85"), InterfaceType(ComInterfaceType.InterfaceIsDual)]
        private interface IShellWindows
        {
            void _VtblGap1_8(); // Count through OnActivated in exdisp.h
            [return: MarshalAs(UnmanagedType.IDispatch)]
            object FindWindowSW([In, MarshalAs(UnmanagedType.Struct)] ref object location,
                [In, MarshalAs(UnmanagedType.Struct)] ref object root, int windowClass, out int hwnd, int options);
        }

        private static object DesktopShell()
        {
            var clsid = new Guid("9BA05972-F6A8-11CF-A442-00A0C90A8F39");
            var windows = (IShellWindows)Activator.CreateInstance(Type.GetTypeFromCLSID(clsid, true));
            object location = 0, root = null; // CSIDL_DESKTOP
            int hwnd;
            dynamic desktop = windows.FindWindowSW(ref location, ref root, 8, out hwnd, 1); // SWC_DESKTOP, SWFO_NEEDDISPATCH
            return desktop.Document.Application;
        }

        private static Task<UpdateLink> PrepareWorker(string target, CancellationToken cancel)
        {
            return PrepareAsUser(ReleaseFeed.OfferKey(target), cancel, false);
        }

        internal static Task<UpdateLink> PrepareAsUser(string key, CancellationToken cancel, bool simulateElevatedShell)
        {
            if (key == null || !System.Text.RegularExpressions.Regex.IsMatch(key, @"\A[a-f0-9]{64}\z"))
                throw new ReleaseFeed.VerificationFailure();
            return OpenHelper("--prepare " + key + " ", false, cancel, simulateElevatedShell);
        }
    }
}
