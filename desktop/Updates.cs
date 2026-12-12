using Microsoft.Win32;
using System;
using System.Security.Principal;
using System.Threading;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Threading;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private const string UpdateSettings = @"Software\byShadow64\Volna";
        private string UpdatePreference => updateRestricted ? "AdminUpdateChecks" : "AutoUpdate";
        private readonly DispatcherTimer updateTimer = new DispatcherTimer();
        private CancellationTokenSource updateRequest;
        private UpdatePayload pendingUpdate;
        private string manualOffer, downloading;
        private bool preparingElevation, updateRestricted;

        private static bool IsElevated()
        {
            using (var identity = WindowsIdentity.GetCurrent())
                return new WindowsPrincipal(identity).IsInRole(WindowsBuiltInRole.Administrator);
        }

        private void InitializeUpdates()
        {
            var auto = Get<CheckBox>("AutoUpdate");
            var install = Get<CheckBox>("AutoInstall");
            On("HeaderUpdate", async () => await UpdateNow());
            On("UpdateNow", async () => await UpdateNow());
            On("CheckUpdate", () =>
            {
                if (updateRequest != null || HasPreparedUpdate)
                {
                    StopUpdateCheck();
                    UpdateState(English.T("Обновление отменено"));
                }
                else _ = CheckUpdates();
            });
            updateTimer.Tick += (s,e) =>
            {
                updateTimer.Stop();
                if (auto.IsChecked != true || HasPreparedUpdate || updateRequest != null) return;
                if (decidingClose) { ScheduleUpdateCheck(60); return; }
                _ = CheckUpdates();
            };
            // An elevated process must never deploy a downloaded program.
            // A user preference can disable checks but cannot grant permissions.
            updateRestricted = true;
            try
            {
                updateRestricted = state.supported || IsElevated();
                using (var key = Registry.CurrentUser.OpenSubKey(UpdateSettings))
                {
                    // Do not introduce background requests for elevated launches
                    // until this user explicitly opts in to release checks.
                    auto.IsChecked = (key?.GetValue(UpdatePreference) ?? (updateRestricted ? 0 : 1)).Equals(1);
                    install.IsChecked = updateRestricted && (key?.GetValue("AdminInstallOnExit") ?? 0).Equals(1);
                }
            }
            catch (Exception) { auto.IsChecked = install.IsChecked = false; }
            auto.Click += (sender,args) =>
            {
                bool enabled = auto.IsChecked == true;
                if (!enabled) StopUpdateCheck();
                bool saved = Remember(UpdatePreference, enabled);
                UpdateState(saved ? OfferLabel() : English.T("Настройка действует до закрытия окна"));
                if (enabled && !closing) ScheduleUpdateCheck(1);
            };
            install.Click += (sender, args) =>
            {
                if (!updateRestricted) return;
                bool enabled = install.IsChecked == true;
                if (!enabled) StopUpdateCheck();
                bool saved = Remember("AdminInstallOnExit", enabled);
                UpdateState(saved ? OfferLabel() : English.T("Настройка действует до закрытия окна"));
                if (enabled && !closing) ScheduleUpdateCheck(1);
            };
            RefreshUpdateLabel();
            if (!updateRestricted)
                _ = Task.Run(() => { try { UpdateFiles.Cleanup(InstallFolder); } catch (Exception) { } });
            if (auto.IsChecked == true) ScheduleUpdateCheck(5);
        }

        private Task<byte> installerResponse;

        private void ForgetInstaller()
        {
            var link = preparedLink;
            preparedLink = null;
            installerResponse = null;
            link?.Dispose();
        }

        private void TrackInstaller(UpdateLink link)
        {
            preparedLink = link;
            installerResponse = link.WaitForReplyAsync();
            _ = ObserveInstaller(link, installerResponse);
        }

        private async Task ObserveInstaller(UpdateLink link, Task<byte> response)
        {
            await response;
            // Publish after the ready state even if the worker has already
            // exited. A canceled or replaced worker no longer owns this UI.
            await Task.Yield();
            if (closing || preparedLink != link) return;
            ForgetInstaller();
            UpdateState(UpdateProblem(0));
            ScheduleUpdateCheck(TimeSpan.FromHours(12).TotalSeconds);
        }

        private bool HasPreparedUpdate => pendingUpdate != null || preparedLink != null;

        private bool CanPrepareInBackground() => updateRestricted && Get<CheckBox>("AutoUpdate").IsChecked == true &&
            Get<CheckBox>("AutoInstall").IsChecked == true;

        private bool CanDownloadUpdate(bool approved)
            => !updateRestricted && (approved || Get<CheckBox>("AutoUpdate").IsChecked == true);

        private void UpdateState(string message)
        {
            Text("UpdateStatus", message);
            RenderUpdateControls();
        }

        private string OfferLabel()
        {
            if (HasPreparedUpdate)
                return English.T("Версия ") + (pendingUpdate?.Version ?? manualOffer) + English.T(" установится при выходе");
            if (manualOffer != null) return English.T("Доступна версия ") + manualOffer;
            if (updateRequest != null)
                return downloading == null ? English.T("Проверка выпуска…") : English.T("Загрузка ") + downloading + "…";
            return English.T("Версия ") + BuildInfo.Version +
                (updateRestricted && !CanPrepareInBackground() ? English.T(" · Установка с подтверждением") : "");
        }

        private void RefreshUpdateLabel()
        {
            var auto = Get<CheckBox>("AutoUpdate");
            auto.Content = updateRestricted ? English.T("Автопроверка") : English.T("Автообновление");
            auto.ToolTip = updateRestricted
                ? English.T("Искать новые версии на GitHub каждые 12 часов.")
                : English.T("Загружать стабильные выпуски с GitHub и устанавливать при выходе");
            System.Windows.Automation.AutomationProperties.SetHelpText(auto, (string)auto.ToolTip);
            UpdateState(OfferLabel());
        }

        private void RenderUpdateControls()
        {
            Show("AutoInstall", updateRestricted);
            Enable("AutoInstall", updateRestricted && Get<CheckBox>("AutoUpdate").IsChecked == true);
            string target = pendingUpdate?.Version ?? manualOffer;
            bool available = target != null && updateRequest == null;
            bool header = available && page != "Help";
            Show("UpdateDot", available);
            Show("VersionBadge", !header);
            Show("HeaderUpdate", header);
            Show("UpdateNow", available);
            bool ready = available && CanUpdate;
            Enable("HeaderUpdate", ready);
            Enable("UpdateNow", ready);
            string hint = available ? English.T("Доступна версия ") + target : English.T("Настройки и справка");
            Get<Button>("HelpTab").ToolTip = hint;
            Get<Button>("HeaderUpdate").ToolTip = hint;
            Show("CheckUpdate", manualOffer == null || HasPreparedUpdate);
            Get<Button>("CheckUpdate").Content = updateRequest != null || HasPreparedUpdate
                ? English.T("Отменить") : English.T("Проверить");
        }

        private void ScheduleUpdateCheck(double seconds)
        {
            updateTimer.Stop();
            if (closing || disconnected || Get<CheckBox>("AutoUpdate").IsChecked != true || HasPreparedUpdate) return;
            updateTimer.Interval = TimeSpan.FromSeconds(seconds);
            updateTimer.Start();
        }

        private async Task CheckUpdates()
        {
            if (closing || disconnected || updateRequest != null || HasPreparedUpdate) return;
            updateTimer.Stop();
            manualOffer = null;
            using (var request = new CancellationTokenSource())
            {
                updateRequest = request;
                UpdateState(English.T("Проверка выпуска…"));
                string message = null;
                bool invalid = false;

                try
                {
                    var next = await Task.Run(() => ReleaseFeed.LatestAsync(BuildInfo.Version, request.Token));
                    if (request != updateRequest || closing) return;
                    if (next == null)
                        message = English.T("Установлена последняя версия · ") + BuildInfo.Version;
                    else if (CanPrepareInBackground())
                    {
                        downloading = next;
                        RefreshUpdateLabel();
                        var link = await PrepareWorker(next, request.Token);
                        if (request != updateRequest || closing) { link.Dispose(); return; }
                        TrackInstaller(link);
                        manualOffer = next;
                        message = OfferLabel();
                    }
                    else if (!CanDownloadUpdate(false))
                    {
                        manualOffer = next;
                        message = OfferLabel();
                    }
                    else
                    {
                        downloading = next;
                        RefreshUpdateLabel();
                        await CheckInstallLocation(request.Token);
                        var payload = await Task.Run(() => ReleaseFeed.DownloadAsync(BuildInfo.Version, next, request.Token));
                        if (request != updateRequest || closing) return;
                        pendingUpdate = payload;
                        message = OfferLabel();
                    }
                }
                catch (OperationCanceledException) { message = English.T("Обновление отменено"); }
                catch (TimeoutException) { message = English.T("GitHub не ответил вовремя"); }
                catch (ReleaseFeed.VerificationFailure ex) { message = ex.Message; invalid = true; }
                catch (InvalidOperationException ex) { message = ex.Message; }
                catch (Exception) { message = English.T("Не удалось проверить обновление"); }
                finally
                {
                    if (request == updateRequest)
                    {
                        if (!invalid && !HasPreparedUpdate && downloading != null && ReleaseFeed.OfferKey(downloading) != null)
                            manualOffer = downloading;
                        updateRequest = null;
                        downloading = null;
                        if (!closing) UpdateState(message);
                        ScheduleUpdateCheck(TimeSpan.FromHours(12).TotalSeconds);
                    }
                }
            }
        }

        private void StopUpdateCheck()
        {
            updateTimer.Stop();
            var active = updateRequest;
            updateRequest = null;
            downloading = manualOffer = null;
            active?.Cancel();
            if (!closing)
            {
                ForgetInstaller();
                pendingUpdate = null;
                ScheduleUpdateCheck(TimeSpan.FromHours(12).TotalSeconds);
            }
        }

        private async Task InstallOnExit()
        {
            if (preparingElevation || state == null) return;
            byte result;
            if (preparedLink != null)
            {
                // This point is reached only after CloseAsync confirmed DNS
                // cleanup and a clean core exit. A broken pipe never commits.
                try
                {
                    var response = installerResponse;
                    if (response.IsCompleted) throw new InvalidOperationException(UpdateProblem(0));
                    await Task.Run(() => preparedLink.Send(restartAfterUpdate ? ConfirmStop : ConfirmExit));
                    result = await Task.WhenAny(response, Task.Delay(30000)) == response ? await response : (byte)0;
                }
                catch (Exception) { result = 0; }
            }
            else
            {
                var package = pendingUpdate;
                if (package == null || updateRestricted || state.supported) return;
                Window.Title = English.T("Волна · Установка ") + package.Version;
                result = await Task.Run(() => ApplyPackage(package, restartAfterUpdate));
            }
            if (result != Restarted)
            {
                Environment.ExitCode = 1;
                MessageBox.Show(Window, UpdateProblem(result), English.T("Обновление Волны"),
                    MessageBoxButton.OK, MessageBoxImage.Warning);
            }
        }
    }
}
