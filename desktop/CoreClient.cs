using System;
using System.ComponentModel;
using System.Diagnostics;
using System.IO;
using System.Reflection;
using System.Security.Cryptography;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using System.Web.Script.Serialization;

namespace Volna
{
    // One process, one outstanding request. A lost reply invalidates this
    // session: there are no IDs with which to match any later replies.
    internal sealed class CoreClient : IDisposable
    {
        private static readonly Encoding Utf8 = new UTF8Encoding(false, true);
        private static string Unavailable => English.T("Нет связи с ядром Волны. Перезапустите приложение.");
        private static string Stalled => English.T("Ядро Волны не ответило вовремя. Проверьте состояние DNS после перезапуска.");
        private readonly SemaphoreSlim serial = new SemaphoreSlim(1, 1);
        private readonly object closeLock = new object();
        private readonly Process child;
        private readonly bool aiOnly;
        private readonly Stream input;
        private readonly StreamReader output;
        private readonly Task<string> diagnostic;
        private volatile Task<bool> closing;
        private string failure;

        public CoreClient() : this(false) { }

        internal CoreClient(bool aiWindow)
        {
            aiOnly = aiWindow;
            string root = Path.GetDirectoryName(Assembly.GetExecutingAssembly().Location);
            string dir = Path.Combine(root, "app");
            string exe = Path.Combine(dir, "Volna.Core.exe");
            string damaged = English.T("Не удалось проверить app\\Volna.Core.exe. Распакуйте все файлы одного выпуска Волны в новую папку.");
            try
            {
                if (((File.GetAttributes(dir) | File.GetAttributes(exe)) & FileAttributes.ReparsePoint) != 0)
                    throw new InvalidDataException();

                // Keep the verified file locked against writes and replacement
                // until CreateProcess has opened the image.
                using (var file = new FileStream(exe, FileMode.Open, FileAccess.Read, FileShare.Read))
                using (var sha = SHA256.Create())
                {
                    string digest = BitConverter.ToString(sha.ComputeHash(file)).Replace("-", "").ToLowerInvariant();
                    if (!String.Equals(digest, BuildInfo.CoreSHA256, StringComparison.Ordinal))
                        throw new InvalidDataException();

                    child = Process.Start(new ProcessStartInfo
                    {
                        FileName = exe,
                        Arguments = aiWindow ? "--ai-window" : "",
                        WorkingDirectory = dir,
                        UseShellExecute = false,
                        CreateNoWindow = true,
                        RedirectStandardInput = true,
                        RedirectStandardOutput = true,
                        RedirectStandardError = true,
                        StandardOutputEncoding = Utf8,
                        StandardErrorEncoding = new UTF8Encoding(false),
                        EnvironmentVariables = { ["VOLNA_LANGUAGE"] = English.Enabled ? "en" : "ru" }
                    });
                }
            }
            catch (Exception ex) when (ex is IOException || ex is UnauthorizedAccessException ||
                                       ex is InvalidDataException || ex is CryptographicException)
            {
                throw new InvalidOperationException(damaged, ex);
            }
            catch (Win32Exception ex)
            {
                throw new InvalidOperationException(English.T("Windows не удалось запустить ядро Волны. Код ") + ex.NativeErrorCode + ".", ex);
            }

            if (child == null)
                throw new InvalidOperationException(Unavailable);
            // .NET Framework has no ProcessStartInfo.StandardInputEncoding.
            // Write UTF-8 bytes directly, independent of the console code page.
            input = child.StandardInput.BaseStream;
            output = child.StandardOutput;
            StreamReader errors = child.StandardError;
            diagnostic = Task.Run(() => ReadDiagnostic(errors));
        }

        private static string ReadDiagnostic(StreamReader errors)
        {
            // Keep at most a short first diagnostic. Drain the rest so a full
            // stderr pipe can never block the core while it is cleaning up.
            using (errors)
            {
                var text = new StringBuilder();
                char[] buffer = new char[512];
                bool first = true;
                try
                {
                    int n;
                    while ((n = errors.Read(buffer, 0, buffer.Length)) != 0)
                    {
                        for (int i = 0; first && i < n; i++)
                        {
                            char ch = buffer[i];
                            if (ch == '\r' || ch == '\n') first = text.Length == 0;
                            else if (!Char.IsControl(ch) && text.Length < 320) text.Append(ch);
                        }
                    }
                }
                catch (IOException) { }
                return text.ToString().Trim();
            }
        }

        public async Task<string> RequestAsync(string json)
        {
            if (String.IsNullOrWhiteSpace(json) || json.Contains("\n") || json.Contains("\r") ||
                Utf8.GetByteCount(json) > 16 * 1024)
                throw new ArgumentException(English.T("Ожидалась одна команда JSON длиной до 16384 байт."));
            if (closing != null) throw new ObjectDisposedException(nameof(CoreClient));
            await serial.WaitAsync().ConfigureAwait(false);
            try
            {
                if (closing != null) throw new ObjectDisposedException(nameof(CoreClient));
                if (failure != null) throw new InvalidOperationException(failure);
                return await ExchangeAsync(json).ConfigureAwait(false);
            }
            finally { serial.Release(); }
        }

        private async Task<string> SendAsync(string json)
        {
            byte[] frame = Utf8.GetBytes(json + "\n");
            await input.WriteAsync(frame, 0, frame.Length).ConfigureAwait(false);
            await input.FlushAsync().ConfigureAwait(false);
            return await output.ReadLineAsync().ConfigureAwait(false);
        }

        private async Task<string> ExchangeAsync(string json)
        {
            string reason = Unavailable;
            try
            {
                using (var timer = new CancellationTokenSource())
                {
                    Task<string> pending = SendAsync(json);
                    Task timeout = Task.Delay(TimeSpan.FromSeconds(40), timer.Token);
                    if (await Task.WhenAny(pending, timeout).ConfigureAwait(false) == pending)
                    {
                        timer.Cancel();
                        string line = await pending.ConfigureAwait(false);
                        if (!String.IsNullOrWhiteSpace(line)) return line;
                    }
                    else
                    {
                        reason = Stalled;
                        // Closing the pipes below may fault the outstanding I/O.
                        _ = pending.ContinueWith(t => { var ignored = t.Exception; },
                            TaskContinuationOptions.OnlyOnFaulted);
                    }
                }
            }
            catch (Exception ex) when (ex is IOException || ex is ObjectDisposedException ||
                                       ex is DecoderFallbackException) { }

            failure = await FinishAsync().ConfigureAwait(false) ?? reason;
            throw new InvalidOperationException(failure);
        }

        internal void CancelAi()
        {
            if (!aiOnly) return;
            try { input.Close(); } catch (IOException) { }
        }

        public Task<bool> CloseAsync()
        {
            lock (closeLock)
            {
                if (closing == null) closing = CloseCoreAsync();
                return closing;
            }
        }

        private async Task<bool> CloseCoreAsync()
        {
            await serial.WaitAsync().ConfigureAwait(false);
            try
            {
                // A failed request can finish after the window starts closing.
                // Its pipes are already closed, but quit was never acknowledged.
                Reply reply = null;
                string exitProblem = null;
                if (failure == null)
                {
                    string raw = await ExchangeAsync("{\"action\":\"quit\"}").ConfigureAwait(false);
                    exitProblem = await FinishAsync().ConfigureAwait(false);
                    try { reply = new JavaScriptSerializer().Deserialize<Reply>(raw); }
                    catch (Exception ex) when (ex is ArgumentException || ex is InvalidOperationException)
                    {
                        throw new InvalidOperationException(exitProblem ?? English.T("Не удалось проверить завершение работы Волны."), ex);
                    }
                }
                return ConfirmedQuit(failure, reply, exitProblem);
            }
            finally { serial.Release(); }
        }

        private static bool ConfirmedQuit(string previousFailure, Reply reply, string exitProblem)
        {
            if (previousFailure != null) return false;
            if (reply != null && !String.IsNullOrWhiteSpace(reply.error))
                throw new InvalidOperationException(reply.error.Trim());
            if (exitProblem != null) throw new InvalidOperationException(exitProblem);
            if (reply == null || !reply.quit)
                throw new InvalidOperationException(English.T("Ядро не подтвердило завершение работы Волны."));
            return true;
        }

        private Task<string> FinishAsync()
        {
            return Task.Run(() =>
            {
                try
                {
                    // EOF is also a cleanup request if the quit exchange failed.
                    try { input.Close(); } catch (IOException) { }
                    if (!child.WaitForExit(6000))
                    {
                        try { child.Kill(); }
                        catch (InvalidOperationException) { } // Exited between wait and kill.
                        child.WaitForExit(2000);
                        return Stalled;
                    }
                    if (child.ExitCode == 0) return null;
                    string detail = diagnostic.Wait(1000) ? diagnostic.Result : "";
                    return String.IsNullOrWhiteSpace(detail) ? Unavailable : detail;
                }
                catch (Win32Exception) { return English.T("Windows не подтвердила остановку ядра Волны."); }
                finally
                {
                    output.Dispose();
                    child.Dispose();
                }
            });
        }

        public void Dispose()
        {
            // The window awaits CloseAsync and presents any cleanup error.
            // Repeated disposal in a finally block must not show it twice.
            try { CloseAsync().GetAwaiter().GetResult(); }
            catch (InvalidOperationException) { }
        }
    }
}
