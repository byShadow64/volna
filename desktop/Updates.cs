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
        private string manualOffer, downloading;
        private bool preparingElevation, updateRestricted, deferredOffer;

        private static bool IsElevated()
        {
            using (var identity = WindowsIdentity.GetCurrent())
                return new WindowsPrincipal(identity).IsInRole(WindowsBuiltInRole.Administrator);
        }

        private void InitializeUpdates()
        {
            InitializeUpdatePrompt();
            var auto = Get<CheckBox>("AutoUpdate");
            On("HeaderUpdate", () => { if (HasPreparedUpdate) Navigate("Help"); else _ = UpdateNow(); });
            On("UpdateNow", async () => await UpdateNow());
            On("CheckUpdate", () =>
            {
                if (HasPreparedUpdate) DeferUpdate();
                else if (updateRequest != null || deferredOffer)
                {
                    if (StopUpdateCheck()) UpdateState(English.T("Обновление отменено"));
                }
                else _ = CheckUpdates();
            });
            updateTimer.Tick += (s,e) =>
            {
                updateTimer.Stop();
                if (auto.IsChecked != true || HasPreparedUpdate || updateRequest != null || deferredOffer) return;
                if (decidingClose) { ScheduleUpdateCheck(60); return; }
                _ = CheckUpdates();
            };
            // Respect the previous user's choice for both startup modes.
            // Legacy "install on exit" consent is never reused.
            updateRestricted = true;
            try
            {
                updateRestricted = state.supported || IsElevated();
                using (var key = Registry.CurrentUser.OpenSubKey(UpdateSettings))
                    auto.IsChecked = (key?.GetValue(UpdatePreference) ?? 1).Equals(1);
            }
            catch { auto.IsChecked = false; }
            auto.Click += (sender,args) =>
            {
                bool enabled = auto.IsChecked == true;
                if (!enabled && !StopUpdateCheck())
                {
                    auto.IsChecked = true;
                    return;
                }
                bool saved = Remember(UpdatePreference, enabled);
                UpdateState(saved ? OfferLabel() : English.T("Настройка действует до закрытия окна"));
                if (enabled && !closing) ScheduleUpdateCheck(1);
            };
            RefreshUpdateLabel();
            if (auto.IsChecked == true) ScheduleUpdateCheck(5);
        }

        private Task<byte> installerResponse;
        private bool HasPreparedUpdate => preparedLink != null;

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
            await Task.Yield();
            if (closing || preparedLink != link) return;
            ForgetInstaller();
            UpdateState(UpdateProblem(0));
            ScheduleUpdateCheck(TimeSpan.FromHours(12).TotalSeconds);
        }

        private void DeferUpdate()
        {
            if (closing || decidingClose || !HasPreparedUpdate || manualOffer == null) return;
            string key = ReleaseFeed.OfferKey(manualOffer);
            if (key == null || !UpdateCache.Defer(InstallFolder, key))
            {
                Navigate("Help");
                UpdateState(English.T("Не удалось сохранить выбор. Повторите попытку."));
                return;
            }
            deferredOffer = true;
            ForgetInstaller();
            UpdateState(OfferLabel());
        }

        private void UpdateState(string message)
        {
            Text("UpdateStatus", message);
            RenderUpdateControls();
        }

        private string OfferLabel()
        {
            if (HasPreparedUpdate || deferredOffer)
                return English.T("Версия ") + manualOffer + (deferredOffer
                    ? English.T(" установится при следующем запуске") : English.T(" загружена"));
            if (manualOffer != null) return English.T("Доступна версия ") + manualOffer;
            if (updateRequest != null)
                return downloading == null ? English.T("Проверка выпуска…") : English.T("Загрузка ") + downloading + "…";
            return English.T("Версия ") + BuildInfo.Version;
        }

        private void RefreshUpdateLabel()
        {
            var auto = Get<CheckBox>("AutoUpdate");
            auto.Content = English.T("Автообновление");
            auto.ToolTip = English.T("Проверять GitHub при запуске и каждые 12 часов. Скачивать новые версии и спрашивать об установке.");
            System.Windows.Automation.AutomationProperties.SetHelpText(auto, (string)auto.ToolTip);
            UpdateState(OfferLabel());
        }

        private void RenderUpdateControls()
        {
            bool available = manualOffer != null && updateRequest == null;
            bool header = available && page != "Help" && !deferredOffer;
            Show("UpdateDot", available && !deferredOffer);
            Show("VersionBadge", !header);
            Show("HeaderUpdate", header);
            Show("UpdateNow", available && !deferredOffer);
            Enable("HeaderUpdate", available && CanUpdate);
            Enable("UpdateNow", available && CanUpdate);
            Get<Button>("UpdateNow").Content = HasPreparedUpdate ? English.T("Установить") : English.T("Загрузить");
            string hint = available ? OfferLabel() : English.T("Настройки и справка");
            Get<Button>("HelpTab").ToolTip = hint;
            Get<Button>("HeaderUpdate").ToolTip = hint;
            Show("CheckUpdate", !available || HasPreparedUpdate || deferredOffer);
            Get<Button>("CheckUpdate").Content = HasPreparedUpdate ? English.T("Позже")
                : updateRequest != null || deferredOffer ? English.T("Отменить") : English.T("Проверить");
            RefreshUpdatePrompt();
        }

        private void ScheduleUpdateCheck(double seconds)
        {
            updateTimer.Stop();
            if (closing || disconnected || deferredOffer || Get<CheckBox>("AutoUpdate").IsChecked != true || HasPreparedUpdate) return;
            updateTimer.Interval = TimeSpan.FromSeconds(seconds);
            updateTimer.Start();
        }

        private async Task CheckUpdates()
        {
            if (closing || disconnected || updateRequest != null || HasPreparedUpdate || deferredOffer) return;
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
                    else
                    {
                        downloading = next;
                        RefreshUpdateLabel();
                        var link = await PrepareWorker(next, request.Token);
                        if (request != updateRequest || closing) { link.Dispose(); return; }
                        TrackInstaller(link);
                        manualOffer = next;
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

        private bool StopUpdateCheck()
        {
            // A previous offline start can leave a pending decision on disk
            // without a matching in-memory offer. Never report cancellation
            // unless the scheduled installation has actually been cleared.
            if (!closing && (deferredOffer || UpdateCache.Deferred(InstallFolder) != null) &&
                !UpdateCache.Defer(InstallFolder, null))
            {
                UpdateState(English.T("Не удалось отменить установку при следующем запуске. Повторите попытку."));
                return false;
            }
            updateTimer.Stop();
            var active = updateRequest;
            updateRequest = null;
            downloading = manualOffer = null;
            active?.Cancel();
            if (!closing)
            {
                deferredOffer = false;
                if (preparedLink != null)
                    try { preparedLink.Send(CancelDownload); } catch { }
                ForgetInstaller();
                ScheduleUpdateCheck(TimeSpan.FromHours(12).TotalSeconds);
            }
            return true;
        }

        private async Task InstallOnExit()
        {
            if (!restartAfterUpdate || preparingElevation || state == null || preparedLink == null) return;
            byte result;
            // CloseAsync has already confirmed DNS cleanup and a clean core
            // exit. Only this explicit confirmation allows the file swap.
            try
            {
                var response = installerResponse;
                if (response.IsCompleted) throw new InvalidOperationException(UpdateProblem(0));
                Window.Hide();
                await Task.Run(() => preparedLink.Send(ConfirmStop));
                result = await Task.WhenAny(response, Task.Delay(45000)) == response ? await response : (byte)0;
            }
            catch { result = 0; }
            if (result != Restarted)
            {
                Environment.ExitCode = 1;
                Window.Show();
                MessageBox.Show(Window, UpdateProblem(result), English.T("Обновление Волны"),
                    MessageBoxButton.OK, MessageBoxImage.Warning);
            }
        }
    }
}
