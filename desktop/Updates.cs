using Microsoft.Win32;
using System;
using System.IO;
using System.Reflection;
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
        private string InstallFolder => Path.GetDirectoryName(Assembly.GetExecutingAssembly().Location);

        private static bool IsElevated()
        {
            using (var identity = WindowsIdentity.GetCurrent())
                return new WindowsPrincipal(identity).IsInRole(WindowsBuiltInRole.Administrator);
        }

        private void InitializeUpdates()
        {
            var auto = Get<CheckBox>("AutoUpdate");
            On("HeaderUpdate", async () => await UpdateNow());
            On("UpdateNow", async () => await UpdateNow());
            On("CheckUpdate", () =>
            {
                if (updateRequest != null || pendingUpdate != null)
                {
                    StopUpdateCheck();
                    UpdateState(English.T("Обновление отменено"));
                }
                else _ = CheckUpdates();
            });
            updateTimer.Tick += (s,e) =>
            {
                updateTimer.Stop();
                if (auto.IsChecked != true || pendingUpdate != null || updateRequest != null) return;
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
                    // Do not introduce background requests for elevated launches
                    // until this user explicitly opts in to release checks.
                    auto.IsChecked = (key?.GetValue(UpdatePreference) ?? (updateRestricted ? 0 : 1)).Equals(1);
            }
            catch (Exception) { auto.IsChecked = false; }
            auto.Click += (sender,args) =>
            {
                bool enabled = auto.IsChecked == true;
                if (!enabled) StopUpdateCheck();
                bool saved = Remember(UpdatePreference, enabled);
                UpdateState(saved ? OfferLabel() : English.T("Настройка действует до закрытия окна"));
                if (enabled && !closing) ScheduleUpdateCheck(1);
            };
            RefreshUpdateLabel();
            if (!updateRestricted)
                _ = Task.Run(() => { try { UpdateFiles.Cleanup(InstallFolder); } catch (Exception) { } });
            if (initialOffer == null && auto.IsChecked == true) ScheduleUpdateCheck(5);
        }

        private bool CanDownloadUpdate(bool approved)
            => !updateRestricted && (approved || Get<CheckBox>("AutoUpdate").IsChecked == true);

        private void UpdateState(string message)
        {
            Text("UpdateStatus", message);
            RenderUpdateControls();
        }

        private string OfferLabel()
        {
            if (pendingUpdate != null)
                return English.T("Версия ") + pendingUpdate.Version + English.T(" установится при выходе");
            if (manualOffer != null) return English.T("Доступна версия ") + manualOffer;
            if (updateRequest != null)
                return downloading == null ? English.T("Проверка выпуска…") : English.T("Загрузка ") + downloading + "…";
            return English.T("Версия ") + BuildInfo.Version +
                (updateRestricted ? English.T(" · Установка с подтверждением") : "");
        }

        private void RefreshUpdateLabel()
        {
            var auto = Get<CheckBox>("AutoUpdate");
            auto.Content = updateRestricted ? English.T("Автопроверка") : English.T("Автообновление");
            auto.ToolTip = updateRestricted
                ? English.T("Искать новые версии на GitHub. Для установки нажмите «Обновить».")
                : English.T("Загружать стабильные выпуски с GitHub и устанавливать при выходе");
            System.Windows.Automation.AutomationProperties.SetHelpText(auto, (string)auto.ToolTip);
            UpdateState(OfferLabel());
        }

        private void RenderUpdateControls()
        {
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
            Show("CheckUpdate", manualOffer == null);
            Get<Button>("CheckUpdate").Content = updateRequest != null || pendingUpdate != null
                ? English.T("Отменить") : English.T("Проверить");
        }

        private void ScheduleUpdateCheck(double seconds)
        {
            updateTimer.Stop();
            if (closing || disconnected || Get<CheckBox>("AutoUpdate").IsChecked != true || pendingUpdate != null) return;
            updateTimer.Interval = TimeSpan.FromSeconds(seconds);
            updateTimer.Start();
        }

        private async Task CheckUpdates(string approved = null, string offerKey = null)
        {
            if (closing || disconnected || updateRequest != null || pendingUpdate != null) return;
            updateTimer.Stop();
            manualOffer = null;
            using (var request = new CancellationTokenSource())
            {
                updateRequest = request;
                UpdateState(English.T("Проверка выпуска…"));
                string message = null;

                try
                {
                    // A manual download must revalidate the exact release shown
                    // on the first click. DownloadAsync performs that check.
                    var next = approved ?? await Task.Run(() => ReleaseFeed.LatestAsync(BuildInfo.Version, request.Token));
                    if (request != updateRequest || closing) return;
                    if (offerKey != null && (next == null || ReleaseFeed.OfferKey(next) != offerKey))
                        throw new InvalidOperationException(English.T("Выпуск изменился. Проверьте обновления заново."));
                    if (next == null)
                        message = English.T("Установлена последняя версия · ") + BuildInfo.Version;
                    else if (!CanDownloadUpdate(approved != null || offerKey != null))
                    {
                        manualOffer = next;
                        message = OfferLabel();
                    }
                    else
                    {
                        downloading = next;
                        RefreshUpdateLabel();
                        var payload = await Task.Run(() => ReleaseFeed.DownloadAsync(BuildInfo.Version, next, request.Token));
                        if (request != updateRequest || closing) return;
                        pendingUpdate = payload;
                        message = OfferLabel();
                    }
                }
                catch (OperationCanceledException) { message = English.T("Обновление отменено"); }
                catch (TimeoutException) { message = English.T("GitHub не ответил вовремя"); }
                catch (InvalidOperationException ex) { message = ex.Message; }
                catch (Exception) { message = English.T("Не удалось проверить обновление"); }
                finally
                {
                    if (request == updateRequest)
                    {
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
                pendingUpdate = null;
                ScheduleUpdateCheck(TimeSpan.FromHours(12).TotalSeconds);
            }
        }

        private async Task InstallOnExit()
        {
            if (transferOffer != null && !preparingElevation)
            {
                LaunchOrdinaryUpdater();
                return;
            }
            var package = pendingUpdate;
            if (package == null || preparingElevation || updateRestricted || state == null || state.supported) return;
            Window.Title = English.T("Волна · Установка ") + package.Version;
            try
            {
                await Task.Run(() =>
                {
                    if (IsElevated()) throw new UnauthorizedAccessException();
                    UpdateFiles.Install(InstallFolder, package);
                });
            }
            catch (Exception)
            {
                MessageBox.Show(Window, English.T("Не удалось установить обновление. Закройте другие копии Волны и проверьте доступ к папке приложения. При необходимости распакуйте последний выпуск целиком."),
                    English.T("Обновление Волны"), MessageBoxButton.OK, MessageBoxImage.Warning);
                return;
            }
            if (restartAfterUpdate)
            {
                try
                {
                    using (var app = System.Diagnostics.Process.Start(new System.Diagnostics.ProcessStartInfo(
                        Assembly.GetExecutingAssembly().Location, "--updated") { WorkingDirectory = InstallFolder, UseShellExecute = false }))
                        if (app == null) throw new IOException();
                }
                catch (Exception)
                {
                    MessageBox.Show(Window, English.T("Обновление установлено. Откройте Волну вручную."),
                        English.T("Обновление Волны"), MessageBoxButton.OK, MessageBoxImage.Information);
                }
            }
        }
    }
}
