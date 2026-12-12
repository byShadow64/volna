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
        private const string UpdatePreference = "AutoUpdate";
        private readonly DispatcherTimer updateTimer = new DispatcherTimer();
        private CancellationTokenSource updateRequest;
        private UpdatePayload pendingUpdate;
        private string manualOffer;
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
            On("CheckUpdate", () =>
            {
                if (updateRequest != null || pendingUpdate != null)
                {
                    StopUpdateCheck();
                    UpdateState(English.T("Обновление отменено"));
                }
                else _ = CheckUpdates(manualOffer);
            });
            updateTimer.Tick += (s,e) =>
            {
                updateTimer.Stop();
                if (auto.IsChecked == true && pendingUpdate == null && updateRequest == null) _ = CheckUpdates();
            };
            // An elevated process must never deploy a downloaded program.
            // A user preference can disable checks but cannot grant permissions.
            updateRestricted = true;
            try
            {
                updateRestricted = state.supported || IsElevated();
                using (var key = Registry.CurrentUser.OpenSubKey(UpdateSettings))
                    auto.IsChecked = (key?.GetValue(UpdatePreference) ?? 1).Equals(1);
            }
            catch (Exception) { auto.IsChecked = false; }
            auto.IsEnabled = !updateRestricted;
            if (updateRestricted) auto.IsChecked = false;
            auto.Click += (sender,args) =>
            {
                manualOffer = null;
                bool enabled = auto.IsChecked == true;
                if (!enabled) StopUpdateCheck();
                bool saved = false;
                try
                {
                    using (var key = Registry.CurrentUser.CreateSubKey(UpdateSettings))
                        key.SetValue(UpdatePreference, enabled ? 1 : 0, RegistryValueKind.DWord);
                    saved = true;
                }
                catch (Exception) { /* Current window still honors this choice. */ }
                UpdateState(saved ? English.T("Версия ") + BuildInfo.Version : English.T("Настройка действует до закрытия окна"));
                if (enabled && !closing) ScheduleUpdateCheck(1);
            };
            UpdateState(updateRestricted ? English.T("Для установки откройте Волну, удерживая Shift") :
                English.T("Версия ") + BuildInfo.Version);
            if (!updateRestricted)
            {
                _ = Task.Run(() => { try { UpdateFiles.Cleanup(InstallFolder); } catch (Exception) { } });
                if (auto.IsChecked == true) ScheduleUpdateCheck(5);
            }
        }

        private void UpdateState(string message, bool available = false)
        {
            Text("UpdateStatus", message);
            Show("UpdateDot", available || pendingUpdate != null);
            Get<Button>("CheckUpdate").Content = updateRequest != null || pendingUpdate != null ? English.T("Отменить") : manualOffer == null ? English.T("Проверить") : English.T("Загрузить");
        }

        private void ScheduleUpdateCheck(double seconds)
        {
            updateTimer.Stop();
            if (closing || updateRestricted || Get<CheckBox>("AutoUpdate").IsChecked != true || pendingUpdate != null) return;
            updateTimer.Interval = TimeSpan.FromSeconds(seconds);
            updateTimer.Start();
        }

        private async Task CheckUpdates(string approved = null)
        {
            if (closing || disconnected || updateRequest != null || pendingUpdate != null) return;
            updateTimer.Stop();
            manualOffer = null;
            using (var request = new CancellationTokenSource())
            {
                updateRequest = request;
                UpdateState(English.T("Проверка выпуска…"));
                string message = null;
                bool available = false;
                try
                {
                    // A manual download must revalidate the exact release shown
                    // on the first click. DownloadAsync performs that check.
                    var next = approved ?? await Task.Run(() => ReleaseFeed.LatestAsync(BuildInfo.Version, request.Token));
                    if (request != updateRequest || closing) return;
                    if (next == null)
                        message = English.T("Установлена последняя версия · ") + BuildInfo.Version;
                    else if (updateRestricted)
                    {
                        available = true;
                        message = English.T("Доступна ") + next + English.T(". Для установки откройте Волну, удерживая Shift.");
                    }
                    else if (approved == null && Get<CheckBox>("AutoUpdate").IsChecked != true)
                    {
                        available = true;
                        manualOffer = next;
                        message = English.T("Доступна ") + next + English.T(". После загрузки установится при выходе.");
                    }
                    else
                    {
                        UpdateState(English.T("Загрузка ") + next + "…", true);
                        var payload = await Task.Run(() => ReleaseFeed.DownloadAsync(BuildInfo.Version, next, request.Token));
                        if (request != updateRequest || closing) return;
                        pendingUpdate = payload;
                        message = English.T("Версия ") + next + English.T(" установится при выходе");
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
                        if (!closing) UpdateState(message, available);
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
            active?.Cancel();
            if (!closing)
            {
                pendingUpdate = null;
                ScheduleUpdateCheck(TimeSpan.FromHours(12).TotalSeconds);
            }
        }

        private async Task InstallOnExit()
        {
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
            }
        }
    }
}
