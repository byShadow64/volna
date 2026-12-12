using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Globalization;
using System.Linq;
using System.Threading.Tasks;
using System.Web.Script.Serialization;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Media;
using System.Windows.Threading;

namespace Volna
{
    internal sealed class AiWindow
    {
        public Window Window { get; }
        private readonly Dictionary<string, Row> rows = new Dictionary<string, Row>();
        private readonly DispatcherTimer timer = new DispatcherTimer();
        private readonly Stopwatch waiting = new Stopwatch();
        private string mode, pac;
        private int port, generation;
        private bool busy, connected;
        private CoreClient core;
        private Task<CoreClient> starting;
        internal Task Stopped { get; private set; } = Task.CompletedTask;
        private AiTunnel tunnel;

        public AiWindow(bool dark)
        {
            using (var stream = typeof(AiWindow).Assembly.GetManifestResourceStream("AiWindow.xaml"))
                Window = (Window)English.Read(stream, false, true);
            Desktop.ApplyPalette(Window, dark, false);
            foreach (string key in new[] { "Auto", "Local", "Ssh" })
                Element<Button>(key).Click += (_, e) => Choose(key);
            Add("chatgpt.com", "ChatGPT");
            Add("claude.ai", "Claude");
            Add("gemini.google.com", "Gemini");
            Add("aistudio.google.com", "AI Studio");
            Add("www.perplexity.ai", "Perplexity");
            timer.Interval = TimeSpan.FromMilliseconds(500);
            timer.Tick += (_, e) => PollTunnel();
            Element<Button>("Test").Click += (_, e) => Start();
            Element<Button>("End").Click += (_, e) => Reset(English.T("Отключено"), false);
            Window.Closed += (_, e) => Stop();
            Window.Height = Math.Min(Window.Height, Math.Max(Window.MinHeight, SystemParameters.WorkArea.Height - 8));
            Choose("Auto");
        }

        public void Activate()
        {
            if (Window.WindowState == WindowState.Minimized) Window.WindowState = WindowState.Normal;
            Window.Activate();
        }

        private T Element<T>(string id) where T : FrameworkElement => (T)Window.FindName(id);
        private void Visible(string name, bool show) => Element<FrameworkElement>(name).Visibility = show ? Visibility.Visible : Visibility.Collapsed;

        private void Choose(string key)
        {
            if (busy || key == mode || tunnel != null) return;
            Stop();
            mode = key;
            foreach (string id in new[] { "Auto", "Local", "Ssh" })
                Element<Button>(id).Tag = id == key ? "selected" : null;
            Visible("Server", mode == "Ssh");
            Visible("Proxy", mode == "Local");
            Element<TextBlock>("Intro").Text = mode == "Auto"
                ? English.T("Волна дважды проверит IPv4 и IPv6 и выберет подключение для каждого сайта.")
                : mode == "Local" ? English.T("Укажите порт своего локального клиента SOCKS5 без авторизации. Все вкладки отдельного окна будут использовать этот прокси.")
                : English.T("Нужен сервер с переадресацией TCP. Все вкладки отдельного окна будут использовать SSH. Пароль вводится только в OpenSSH.");
            Element<TextBlock>("Footnote").Text = mode == "Auto"
                ? English.T("Оставьте это окно открытым. Доступ к чату зависит от региона и аккаунта. Проверяются только публичные страницы.")
                : English.T("Используйте доверенное подключение. Закройте вкладки ИИ перед отключением или сменой сервера. Сайты могут ограничивать доступ по региону и аккаунту.");
            ClearRows();
            Controls();
            Message(mode == "Ssh" && !AiTunnel.Available
                ? English.T("Включите компонент «Клиент OpenSSH» в дополнительных компонентах Windows.")
                : English.T("Настройки сети Windows останутся прежними."));
        }

        private void Controls()
        {
            var test = Element<Button>("Test");
            test.Content = busy ? (tunnel != null && !connected ? English.T("Подключение…") : English.T("Проверяем сайты…"))
                : connected ? English.T("Проверить ещё раз") : mode == "Ssh" ? English.T("Подключить и проверить") : English.T("Проверить сайты");
            test.IsEnabled = !busy && (mode != "Ssh" || AiTunnel.Available);
            Element<FrameworkElement>("Server").IsEnabled = tunnel == null;
            Element<TextBox>("LocalPort").IsEnabled = !busy && !connected;
            Element<FrameworkElement>("Modes").IsEnabled = !busy && tunnel == null;
            Visible("End", busy || connected || tunnel != null);
            Element<Button>("End").Content = busy ? English.T("Отменить") : English.T("Отключить");
        }

        private void Start()
        {
            if (busy) return;
            if (mode == "Ssh" && tunnel == null)
            {
                string host = Element<TextBox>("Host").Text.Trim();
                string login = Element<TextBox>("Login").Text.Trim();
                if (!ReadPort("Port", out int ssh) || !AiTunnel.Valid(host, login, ssh))
                {
                    Message(English.T("Проверьте адрес сервера, имя пользователя и порт SSH."), true);
                    return;
                }
                try { tunnel = AiTunnel.Start(host, login, ssh); }
                catch (InvalidOperationException)
                {
                    Message(English.T("Не удалось открыть локальный порт 19087. Проверьте, свободен ли он."), true);
                    return;
                }
                catch (Exception)
                {
                    Message(English.T("Не удалось запустить OpenSSH. Проверьте установку клиента Windows."), true);
                    return;
                }
                busy = true;
                Controls();
                waiting.Restart();
                timer.Start();
                Message(English.T("Сверьте отпечаток ключа сервера и завершите вход в окне OpenSSH. Оставьте его открытым."));
                return;
            }
            if (mode == "Local" && (!ReadPort("LocalPort", out port) || port < 1024))
            {
                Message(English.T("Укажите порт SOCKS5 от 1024 до 65535."), true);
                return;
            }
            _ = Check();
        }

        private bool ReadPort(string id, out int number) =>
            Int32.TryParse(Element<TextBox>(id).Text.Trim(), NumberStyles.None, CultureInfo.InvariantCulture, out number)
                && number >= 1 && number <= 65535;

        private void PollTunnel()
        {
            if (tunnel == null) return;
            if (!tunnel.Ready)
            {
                if (connected || tunnel.Exited || waiting.Elapsed.TotalSeconds > 120)
                    Reset(English.T("SSH отключён. Проверьте сервер, ключ и параметры входа."), true);
                return;
            }
            if (connected) return;
            waiting.Stop();
            connected = true;
            _ = Check();
        }

        private async Task Check()
        {
            int ticket = ++generation;
            busy = true;
            ClearRows();
            Controls();
            Message(mode == "Auto" ? English.T("Сравниваем IPv4 и IPv6…") : English.T("Проверяем сайты…"));
            try
            {
                if (core == null)
                {
                    // A retry must not compete with the previous core for
                    // the dedicated PAC port, even when startup was cancelled.
                    await Stopped;
                    if (ticket != generation) return;
                    starting = Task.Run(() => new CoreClient(true));
                    var next = await starting;
                    if (ticket != generation) return; // Stop owns that startup.
                    starting = null;
                    core = next;
                }
                // The SSH process can exit during startup or between timer
                // ticks. Verify ownership before sending any new requests.
                if (!TunnelReady()) return;
                string cmd = mode == "Auto" ? "{\"action\":\"ai-auto\"}" : mode == "Ssh" ? "{\"action\":\"ai-ssh\"}"
                    : new JavaScriptSerializer().Serialize(new { action = "ai-local", port });
                var raw = await core.RequestAsync(cmd);
                if (ticket != generation) return;
                if (!TunnelReady()) return;
                Render(new JavaScriptSerializer().Deserialize<Reply>(raw));
            }
            catch (Exception)
            {
                if (ticket == generation) Reset(English.T("Проверка прервана. Повторите попытку."), true);
            }
        }

        private static string FamilyStatus(string family, Result sample)
        {
            string value = String.IsNullOrEmpty(sample.problem) ? sample.ms + English.T(" мс") :
                sample.problem.StartsWith("http_", StringComparison.Ordinal) ? "HTTP " + sample.problem.Substring(5)
                : Desktop.ShortProblem(sample);
            return family + "  ·  " + sample.successes + "/" + sample.attempts + "  ·  " + value;
        }

        private void Render(Reply reply)
        {
            if (reply?.ai?.results?.Length != rows.Count || reply.ai.total != rows.Count ||
                !new HashSet<string>(reply.ai.results.Select(x => x.host)).SetEquals(rows.Keys))
                throw new InvalidOperationException();
            busy = false;
            pac = reply.pac;
            bool direct = mode == "Auto";
            bool any = false;
            foreach (var result in reply.ai.results)
            {
                string route = null;
                if (direct && pac == AiBrowser.DirectPac && reply.families != null)
                    reply.families.TryGetValue(result.host, out route);
                bool manual = result.problem == "login" || result.problem == "challenge";
                bool allowed = direct ? (route == "tcp4" || route == "tcp6") :
                    result.ok || manual || result.problem == "http_403" || result.problem == "http_429";
                allowed &= String.IsNullOrEmpty(reply.error);
                string text = result.ok ? result.ms + English.T(" мс") :
                    result.problem == "region" ? English.T("Недоступно в регионе") : Desktop.ShortProblem(result);
                if (route == "tcp4" || route == "tcp6") text = (route == "tcp4" ? "IPv4" : "IPv6") + "  ·  " + text;
                var row = rows[result.host];
                row.Text.Text = text;
                string detail = result.ok ? result.host : Desktop.NextStep(result.problem);
                if (result.ipv4 != null && result.ipv6 != null)
                    detail += Environment.NewLine + FamilyStatus("IPv4", result.ipv4)
                        + Environment.NewLine + FamilyStatus("IPv6", result.ipv6);
                row.Text.ToolTip = detail;
                AutomationProperties.SetHelpText(row.Text, detail);
                row.Text.SetResourceReference(TextBlock.ForegroundProperty, result.ok ? "Good" : manual ? "Accent" : "Bad");
                row.Open.IsEnabled = allowed;
                any |= allowed;
            }
            connected = any || tunnel != null;
            Controls();
            if (reply.error == "listen")
                Message(English.T("Не удалось открыть порт 19088 для браузера. Закройте другие окна «Доступ к ИИ» и повторите проверку."), true);
            else if (!String.IsNullOrEmpty(reply.error))
                Message(English.T("Не удалось применить выбранные маршруты. Повторите проверку."), true);
            else if (reply.ai.results.Any(x => x.problem == "region"))
                Message(English.T("Доступ ограничен по региону. Смена DNS не изменит внешний IP или регион аккаунта."), true);
            else if (any)
                Message(English.T("Откройте нужный сайт в отдельном окне Edge или Chrome."));
            else if (reply.ai.results.Any(x => x.problem == "proxy"))
                Message(English.T("Для сайта задан прокси. Прямая проверка пропущена."), true);
            else
                Message(direct ? English.T("Не удалось подтвердить доступ. Проверьте сеть и повторите замер.")
                    : English.T("Нет доступных сайтов. Проверьте прокси и разрешение переадресации TCP."), true);
        }

        private bool TunnelReady()
        {
            if (mode != "Ssh" || tunnel?.Ready == true) return true;
            Reset(English.T("SSH отключён. Проверьте сервер, ключ и параметры входа."), true);
            return false;
        }

        private void Open(string host)
        {
            if (busy || !connected || !rows[host].Open.IsEnabled) return;
            if (!TunnelReady()) return;
            bool opened = mode == "Auto" ? AiBrowser.OpenDirect(host, pac) :
                mode == "Local" ? AiBrowser.OpenLocal(host, port) : AiBrowser.Open(host);
            if (!opened) Message(English.T("Браузер не открылся. Установите Edge или Chrome в Program Files."), true);
        }

        private void Message(string text, bool warn = false)
        {
            var label = Element<TextBlock>("Message");
            label.SetResourceReference(TextBlock.ForegroundProperty, warn ? "Bad" : "Muted");
            label.Text = text;
        }

        private void Stop()
        {
            ++generation;
            timer.Stop();
            waiting.Reset();
            tunnel?.Dispose();
            tunnel = null;
            var old = core;
            var pending = starting;
            core = null;
            starting = null;
            if (old != null || pending != null)
            {
                if (busy) old?.CancelAi();
                // The window can close before the constructor finishes.
                // Dispose that core even if the UI dispatcher is already gone.
                Stopped = Task.Run(async () =>
                {
                    if (pending != null)
                    {
                        try { old = await pending.ConfigureAwait(false); }
                        catch (Exception) { return; } // Creation failed.
                    }
                    old.Dispose();
                });
            }
            busy = connected = false;
            pac = null;
        }

        private void Reset(string text, bool warn)
        {
            Stop();
            ClearRows();
            Controls();
            Message(text, warn);
        }

        private sealed class Row
        {
            public TextBlock Text;
            public Button Open;
        }

        private void ClearRows()
        {
            foreach (var row in rows.Values)
            {
                row.Text.Text = "—";
                row.Text.ToolTip = null;
                AutomationProperties.SetHelpText(row.Text, "");
                row.Text.SetResourceReference(TextBlock.ForegroundProperty, "Muted");
                row.Open.IsEnabled = false;
            }
        }

        private void Add(string host, string label)
        {
            var sites = Element<StackPanel>("Sites");
            if (rows.Count != 0)
            {
                var line = new Border { Height = 1 };
                line.SetResourceReference(Border.BackgroundProperty, "Line");
                sites.Children.Add(line);
            }
            var panel = new DockPanel { MinHeight = 48 };
            var button = new Button { Content = English.T("Открыть"), MinHeight = 30,
                Padding = new Thickness(12,4,12,4), VerticalAlignment = VerticalAlignment.Center, FontSize = 13 };
            button.Click += (_,e) => Open(host);
            AutomationProperties.SetName(button, button.Content + " " + label);
            DockPanel.SetDock(button, Dock.Right);
            panel.Children.Add(button);
            panel.Children.Add(new TextBlock { Text = label, ToolTip = host, Width = 110, FontWeight = FontWeights.SemiBold, VerticalAlignment = VerticalAlignment.Center });
            var value = new TextBlock { VerticalAlignment = VerticalAlignment.Center, TextWrapping = TextWrapping.Wrap, FontSize = 13, Margin = new Thickness(0,4,8,4) };
            panel.Children.Add(value);
            sites.Children.Add(panel);
            rows.Add(host, new Row { Text = value, Open = button });
        }
    }
}
