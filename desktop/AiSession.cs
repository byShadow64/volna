using System;
using System.IO;
using System.Threading;
using System.Threading.Tasks;
using System.Windows;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private UpdateLink aiLink;
        private Task<bool> aiSession;
        private bool aiLaunching;
        private int aiGeneration;

        // Only activation and shutdown notifications cross the privilege
        // boundary. The standard-user window owns SSH, the core and all input.
        private Task OpenAiWindow()
        {
            if (closing || aiLaunching) return Task.CompletedTask;
            if (aiLink != null)
            {
                try { aiLink.Send(1); }
                catch (Exception) { StopAiWindow(); }
                return Task.CompletedTask;
            }
            if (aiSession != null && !aiSession.IsCompleted) return Task.CompletedTask;
            return aiSession = OwnAiWindow(aiGeneration);
        }

        private async Task<bool> OwnAiWindow(int ticket)
        {
            aiLaunching = true;
            UpdateLink link = null;
            try
            {
                link = await OpenHelper("--ai-window ", true, CancellationToken.None);
                // Stop may arrive while Explorer is still launching the helper.
                // Ask even a late helper to acknowledge that its core is gone.
                if (closing || ticket != aiGeneration) link.Send(2);
                else
                {
                    aiLink = link;
                    aiLaunching = false;
                }
                return await Task.Run(() => link.Receive(Timeout.Infinite)) == 2;
            }
            catch (Exception)
            {
                if (!closing && ticket == aiGeneration)
                    Notice(English.T("Не удалось открыть «Доступ к ИИ». Запустите Волну без прав администратора и повторите попытку."), true, false);
                return false;
            }
            finally
            {
                if (aiLink == link) aiLink = null;
                if (ticket == aiGeneration) aiLaunching = false;
                link?.Dispose();
            }
        }

        private void StopAiWindow()
        {
            ++aiGeneration;
            aiLaunching = false;
            if (aiSession?.IsCompleted == true) aiSession = null;
            var link = aiLink;
            aiLink = null;
            if (link == null) return;
            try { link.Send(2); }
            catch (Exception) { link.Dispose(); }
        }

        private async Task WaitForAiShutdown()
        {
            var pending = aiSession;
            if (pending == null) return;
            if (await Task.WhenAny(pending, Task.Delay(10000)).ConfigureAwait(false) != pending ||
                !await pending.ConfigureAwait(false))
                throw new InvalidOperationException(English.T("Окно «Доступ к ИИ» не подтвердило завершение работы. Закройте его и повторите обновление."));
        }

        private static int RunAiWindow(string[] args)
        {
            if (args.Length != 2) return 1;
            try
            {
                using (var link = UpdateLink.ListenAI(args[1]))
                {
                    if (!AiBrowser.StandardUser()) { link.Send(NeedStandardUser); return 1; }
                    var app = new Application { ShutdownMode = ShutdownMode.OnMainWindowClose };
                    var panel = new AiWindow(!Preference("LightTheme"));
                    app.MainWindow = panel.Window;
                    panel.Window.Loaded += async (_, e) =>
                    {
                        try
                        {
                            link.Send(1);
                            panel.Activate();
                            while (await Task.Run(() => link.Receive(Timeout.Infinite)) == 1)
                                panel.Activate();
                        }
                        catch (Exception) { } // Parent exit also ends the session.
                        if (panel.Window.IsLoaded) panel.Window.Close();
                    };
                    app.Run(panel.Window);
                    // The updater may replace Volna.Core.exe after this signal.
                    // A dispatcher shutdown cannot await a UI continuation.
                    if (!panel.Stopped.Wait(8000)) return 1;
                    try { link.Send(2); } catch (IOException) { }
                    return 0;
                }
            }
            catch (Exception) { return 1; }
        }
    }
}
