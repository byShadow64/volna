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
        private readonly CallCheck.Trend callTrend = new CallCheck.Trend();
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
            callTrend.Clear();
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
                            await OpenSample(playback.Url, pac, test.Token);
                            result = ExplainPlayback(await playback.RunAsync(test.Token), en);
                        }
                    }
                    else
                    {
                        var reading = await CallCheck.ObserveAsync(test.Token);
                        // The network may have changed before its dispatcher
                        // notification, or the user may have cancelled the test.
                        if (test.IsCancellationRequested) return;
                        if (closing || disconnected || state == null ||
                            VolatileNetwork != networkVersion || mediaIdentity != identity ||
                            English.Enabled != en || identity != QualityIdentity())
                        {
                            ClearMedia();
                            return;
                        }
                        result = callTrend.Record(reading, en, DateTime.UtcNow);
                    }
                }
                catch (Exception)
                {
                    if (!video && !test.IsCancellationRequested) callTrend.Clear();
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

        private static async Task OpenSample(string url, string pac, CancellationToken cancel)
        {
            var prefix = AiBrowser.PlaybackPrefix(url, pac);
            if (prefix == null) throw new InvalidDataException();
            if (!IsElevated())
            {
                if (!OpenSampleAsUser(url, pac)) throw new IOException();
                return;
            }
            // Explorer may also be elevated. Only the installed helper can
            // open the browser, after checking its own token. Use the same
            // one-byte readiness handshake and basic-user fallback as AI.
            using (await OpenHelper(prefix, true, cancel)) { }
        }

        private static int RunPlayback(string[] args)
        {
            if (args.Length != 5) return 1;
            var url = "http://127.0.0.1:" + args[2] + "/" + args[1] + "/";
            var pac = args[3] == "0" ? null : "http://127.0.0.1:" + args[3] + "/volna.pac";
            if (AiBrowser.PlaybackPrefix(url, pac) != "--playback " + args[1] + " " + args[2] + " " + args[3] + " ") return 1;
            try
            {
                using (var link = UpdateLink.ListenAI(args[4]))
                {
                    if (!AiBrowser.StandardUser()) { link.Send(NeedStandardUser); return 1; }
                    if (!OpenSampleAsUser(url, pac)) return 1;
                    link.Send(ReadyToInstall);
                    return 0;
                }
            }
            catch (Exception) { return 1; }
        }

        private static bool OpenSampleAsUser(string url, string pac)
        {
            if (!AiBrowser.StandardUser() || AiBrowser.PlaybackPrefix(url, pac) == null) return false;
            if (String.IsNullOrEmpty(pac))
            {
                using (Process.Start(new ProcessStartInfo(url) { UseShellExecute = true })) return true;
            }
            // Never silently fall back to a direct test of the browser route.
            var cmd = AiBrowser.PlaybackCommand(url, pac);
            if (cmd == null) return false;
            using (var child = Process.Start(cmd)) return child != null;
        }
    }
}
