using System;
using System.Diagnostics;
using System.IO;
using System.Threading;
using System.Threading.Tasks;
using System.Windows;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private CancellationTokenSource mediaPending;
        private bool MediaBusy => mediaPending != null;
        private string mediaIdentity, callResult, videoResult;
        private bool mediaEnglish;
        private string MediaText(bool video) => mediaEnglish == English.Enabled && mediaIdentity != null &&
            mediaIdentity == QualityIdentity() ? video ? videoResult : callResult : null;
        private string PlaybackStatus() => MediaText(true);
        private string CallStatus() => MediaText(false);

        private void CancelMediaTests() => mediaPending?.Cancel();

        private void ClearMedia()
        {
            CancelMediaTests();
            mediaIdentity = videoResult = callResult = null;
        }

        private void StartPlaybackCheck() => RunMedia(true);
        private void StartCallCheck() => RunMedia(false);

        private async void RunMedia(bool video)
        {
            if (closing || disconnected || MediaBusy || state == null || Busy) return;
            bool en = English.Enabled;
            if (!video && MessageBox.Show(Window, en
                ? "Measure UDP quality with Cloudflare? The test sends short requests to stun.cloudflare.com. Cloudflare sees your public IP address. This does not start a Discord call."
                : "Проверить качество UDP через Cloudflare? Волна отправит короткие запросы на stun.cloudflare.com. Сервер увидит ваш внешний IP-адрес. Звонок в Discord не начнётся.",
                en ? "UDP quality" : "Качество UDP", MessageBoxButton.OKCancel, MessageBoxImage.Question) != MessageBoxResult.OK)
                return;
            if (closing || disconnected || MediaBusy || state == null || Busy) return;
            string identity = QualityIdentity();
            if (identity != mediaIdentity || mediaEnglish != en) ClearMedia();
            mediaIdentity = identity;
            mediaEnglish = en;
            using (var test = new CancellationTokenSource())
            {
                mediaPending = test;
                string result = null;
                if (video) videoResult = en ? "Press play in the browser." : "Запустите видео в браузере.";
                else callResult = en ? "Measuring UDP response times…" : "Проверяем ответы по UDP…";
                try
                {
                    RenderQuality();
                    if (video)
                    {
                        using (var playback = new PlaybackCheck(en))
                        {
                            string pac = state.pac;
                            if (!OpenSample(playback.Url, pac)) throw new IOException();
                            result = ExplainPlayback(await playback.RunAsync(test.Token), en);
                        }
                    }
                    else result = await CallCheck.MeasureAsync(test.Token, en);
                }
                catch (Exception)
                {
                    result = video ? (en ? "Unable to open the test in your browser." : "Не удалось открыть тест в браузере.")
                        : (en ? "Could not complete the UDP test." : "Не удалось завершить проверку UDP.");
                }
                finally
                {
                    if (test.IsCancellationRequested) result = en ? "Test cancelled." : "Проверка отменена.";
                    if (video) videoResult = result;
                    else callResult = result;
                    mediaPending = null;
                    if (!closing) RenderQuality();
                }
            }
        }

        private static string ExplainPlayback(string code, bool en)
        {
            switch (code)
            {
                case "ok": return en ? "YouTube played for 10 seconds." : "YouTube воспроизвёл 10 секунд видео.";
                case "interrupted": return en ? "10 seconds played with buffering." : "10 секунд видео с остановками на буферизацию.";
                case "error": return en ? "Player error. Check the message in the browser." : "Ошибка плеера. Проверьте сообщение в браузере.";
                case "stalled": return en ? "Playback started but 10 seconds could not be confirmed." : "Видео началось, но 10 секунд воспроизведения подтвердить не удалось.";
                default: return en ? "No result. Restart the test and press play." : "Нет результата. Повторите тест и нажмите кнопку воспроизведения.";
            }
        }

        private static bool OpenSample(string url, string pac)
        {
            // Generated locally. Never pass a website, user input or arbitrary
            // protocol to the desktop shell, especially when Volna is elevated.
            if (!System.Text.RegularExpressions.Regex.IsMatch(url,
                @"\Ahttp://127\.0\.0\.1:[1-9][0-9]{3,4}/[0-9a-f]{32}/\z")) return false;
            if (!String.IsNullOrEmpty(pac))
            {
                // In browser mode use the same local PAC and browser profile
                // as the core. Never silently fall back to a direct test.
                var cmd = AiBrowser.PlaybackCommand(url, pac);
                if (cmd == null) return false;
                if (IsElevated())
                {
                    dynamic desktop = DesktopShell();
                    desktop.ShellExecute(cmd.FileName, cmd.Arguments, cmd.WorkingDirectory, "open", 1);
                    return true;
                }
                if (!AiBrowser.StandardUser()) return false;
                using (var child = Process.Start(cmd)) return child != null;
            }
            if (IsElevated())
            {
                dynamic shell = DesktopShell();
                shell.ShellExecute(url, "", "", "open", 1);
                return true;
            }
            if (!AiBrowser.StandardUser()) return false;
            using (Process.Start(new ProcessStartInfo(url) { UseShellExecute = true })) return true;
        }
    }
}
