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
        private UpdateLink aiLink;
        private bool aiLaunching;
        private int aiGeneration;

        // Only activation and shutdown notifications cross the privilege
        // boundary. The standard-user window owns SSH, the core and all input.
        private async Task OpenAiWindow()
        {
            if (closing || aiLaunching) return;
            int ticket = aiGeneration;
            if (aiLink != null)
            {
                try { aiLink.Send(1); }
                catch (Exception) { StopAiWindow(); }
                return;
            }
            aiLaunching = true;
            UpdateLink link = null;
            try
            {
                string nonce = Guid.NewGuid().ToString("N");
                string args = "--ai-window " + nonce;
                if (IsElevated())
                {
                    dynamic shell = DesktopShell();
                    shell.ShellExecute(Launcher, args, InstallFolder, "open", 1);
                }
                else
                {
                    using (var child = Process.Start(new ProcessStartInfo(Launcher, args) {
                        WorkingDirectory = InstallFolder, UseShellExecute = false
                    }))
                        if (child == null) throw new InvalidOperationException();
                }
                link = await Task.Run(() => UpdateLink.ConnectAI(nonce));
                if (closing || ticket != aiGeneration) return;
                aiLink = link;
                if (await Task.Run(() => link.Receive(15000)) != 1) throw new InvalidDataException();
                aiLaunching = false;
                await Task.Run(() => link.Receive(Timeout.Infinite));
            }
            catch (Exception)
            {
                if (!closing && ticket == aiGeneration)
                    Notice(English.T("Не удалось открыть «Доступ к ИИ». Запустите Волну без прав администратора и повторите попытку."), true, false);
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
            var link = aiLink;
            aiLink = null;
            if (link == null) return;
            try { link.Send(2); }
            catch (Exception) { link.Dispose(); }
        }

        private static int RunAiWindow(string[] args)
        {
            if (args.Length != 2 || !AiBrowser.StandardUser()) return 1;
            try
            {
                using (var link = UpdateLink.ListenAI(args[1]))
                {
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
                    try { link.Send(2); } catch (IOException) { }
                    return 0;
                }
            }
            catch (Exception) { return 1; }
        }
    }
}
