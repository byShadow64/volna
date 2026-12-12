using System;
using System.Collections.Generic;
using System.ComponentModel;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Reflection;
using System.Threading.Tasks;
using System.Web.Script.Serialization;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Markup;
using System.Windows.Media;
using System.Windows.Shapes;
using System.Windows.Threading;

namespace Volna
{
    internal sealed partial class Desktop
    {
        public Window Window { get; }
        private readonly JavaScriptSerializer json = new JavaScriptSerializer();
        private readonly DispatcherTimer timer = new DispatcherTimer();
        private CoreClient client;
        private Task<CoreClient> starting;
        private Snapshot state;
        private Selection plan;
        private bool browser, pending, closing, finished, disconnected, changing, tuning;
        private string page = "Overview", error = "", powerAction;
        private int generation;
        private string lastSnapshot;
        private bool revealPac;

        [STAThread]
        public static int Main()
        {
            try
            {
                var app = new Application();
                var ui = new Desktop();
                ui.Window.Loaded += async (sender, args) =>
                {
                    if (ui.starting != null || ui.closing) return;
                    try { await ui.InitializeAsync(); }
                    catch (Exception ex)
                    {
                        if (ui.closing) return;
                        MessageBox.Show(ui.Window, ex.Message, "Не удалось запустить Волну",
                            MessageBoxButton.OK, MessageBoxImage.Error);
                        Environment.ExitCode = 1;
                        ui.Window.Close();
                    }
                };
                app.Run(ui.Window);
                return Environment.ExitCode;
            }
            catch (Exception ex)
            {
                MessageBox.Show(ex.GetBaseException().Message, "Волна", MessageBoxButton.OK, MessageBoxImage.Error);
                return 1;
            }
        }

        public Desktop()
        {
            using (var stream = Assembly.GetExecutingAssembly().GetManifestResourceStream("MainWindow.xaml"))
                Window = (Window)XamlReader.Load(stream);
            Window.Width = Math.Min(Window.Width, SystemParameters.WorkArea.Width);
            Window.Height = Math.Min(Window.Height, SystemParameters.WorkArea.Height);
            Window.Closing += Closing;
            timer.Tick += async (_, args) => await Exchange("state");
            Text("Version", "v" + BuildInfo.Version);
            DrawWaves();
            InitializeMotion();
            MakeGuide();
            On("Theme", ToggleTheme);
            On("OverviewTab", () => Navigate("Overview"));
            On("DnsTab", () => Navigate("Dns"));
            On("HelpTab", () => Navigate("Help"));
            On("BrowserMode", () => ChangeMode(true));
            On("SystemMode", () => ChangeMode(false));
            On("Power", Power);
            On("CopyPac", CopyPac);
            On("Export", SaveReport);
            On("Recommend", ApplyRecommended);
            On("DnsBrowser", () => SetScope(false));
            On("DnsWindows", () => SetScope(true));
            On("AutoAll", AutoAll);
            Command("Tune", "tune");
            Command("Check", "check");
            Command("Compare", "compare");
            Command("Reference", "reference");
            Command("Open", "open");
            Command("Cancel", "cancel");
            Command("DnsApply", "dns");
            Command("DnsPing", "dns-ping");
            Command("DnsTest", "dns-test");
            Command("DnsOff", "dns-off");
            foreach (string id in new [] { "Youtube", "Discord" })
                Get<CheckBox>(id).Click += (_, args) => Choose(browser, Current?.id);
            Get<ComboBox>("Profile").SelectionChanged += (_, args) =>
            {
                if (!changing && state != null) Render();
            };
        }

        private T Get<T>(string name) where T : FrameworkElement => (T)Window.FindName(name);
        private void Text(string id, string value) => Get<TextBlock>(id).Text = value ?? "";
        private void Show(string id, bool show) => Get<FrameworkElement>(id).Visibility = show ? Visibility.Visible : Visibility.Collapsed;
        private void Enable(string id, bool value) => Get<FrameworkElement>(id).IsEnabled = value;
        private void On(string name, Action click) => Get<Button>(name).Click += (_, args) => click();
        private void Command(string name, string command) => On(name, async () => await Exchange(command));
        private void Mark(string id, bool selected) => Get<Button>(id).Tag = selected ? "selected" : null;
        private bool Busy => pending || !String.IsNullOrEmpty(state.busy);
        private Choice Current => Get<ComboBox>("Profile").SelectedItem as Choice;
        private static bool Smart(string id) => id == "smart-system" || id == "smart-browser";
        private bool IsBrowser(string id) => id == "smart-browser" || state.Native.Any(c => c.id == id);

        public async Task InitializeAsync()
        {
            starting = Task.Run(() => new CoreClient());
            client = await starting;
            if (closing) return;
            var reply = await Send("state");
            if (closing) return;
            state = reply.state;
            if (state.version != BuildInfo.Version || !String.IsNullOrEmpty(reply.error))
                throw new InvalidDataException("Проверьте версию файлов приложения и распакуйте архив целиком.");
            Show("Rights", state.supported);
            MakeDns();
            var initial = state.active ?? state.Initial;
            plan = initial.routes != null ? initial : state.plan;
            SelectServices(initial.services);
            Choose(IsBrowser(initial.profile), initial.profile);
            WatchNetwork();
            StartTraffic();
            InitializeUpdates();
            Enable("Pages", true);
            Schedule();
        }

        private void Schedule()
        {
            if (closing || disconnected) return;
            timer.Interval = TimeSpan.FromMilliseconds(Busy ? 370 : 1600);
            timer.Start();
        }

        private async Task<Reply> Send(string action, bool skipUnchanged = false)
        {
            var data = new Dictionary<string, object> { ["action"] = action };
            if (new[] { "start", "tune", "compare", "check", "reference" }.Contains(action))
            {
                data["services"] = Selected();
                data["profile"] = Current.id;
                if (Smart(Current.id)) data["routes"] = plan.routes;
            }
            if (action == "dns" || action == "dns-test")
            {
                data["scope"] = windowsDns ? "windows" : "browser";
                data["dns"] = Zones();
            }
            string line = await client.RequestAsync(json.Serialize(data));
            // The core emits deterministic JSON. Idle snapshots can skip both
            // object allocation and the entire WPF layout/update pass.
            if (skipUnchanged && line == lastSnapshot) return null;
            lastSnapshot = line;
            var reply = json.Deserialize<Reply>(line);
            if (reply?.state == null) throw new InvalidDataException("Не удалось прочитать ответ ядра.");
            return reply;
        }

        // A click can arrive while a periodic snapshot is in flight. Drop
        // stale snapshots and schedule exactly one next poll after the reply.
        private async Task Exchange(string action)
        {
            if (pending || closing || disconnected || state == null) return;
            timer.Stop();
            int ticket = ++generation;
            if (action != "state")
            {
                error = "";
                BeginObservation(action);
                pending = true;
                if (action == "tune") tuning = true;
                Render();
            }
            try
            {
                var reply = await Send(action, action == "state");
                if (ticket != generation || closing) return;
                if (reply == null) { Schedule(); return; }
                state = reply.state;
                if (!String.IsNullOrEmpty(reply.error))
                {
                    error = reply.error;
                    tuning = false;
                }
                pending = false;
                if (!Busy && CompleteObservation())
                {
                    await Exchange("check");
                    return;
                }
                if (!Busy && tuning)
                {
                    tuning = false;
                    if (state.plan != null && Smart(state.best))
                    {
                        plan = state.plan;
                        SelectServices(plan.services);
                        Choose(IsBrowser(plan.profile), plan.profile);
                    }
                }
                Render();
                Schedule();
            }
            catch (Exception ex)
            {
                if (closing || ticket != generation) return;
                disconnected = true;
                UpdateWaves();
                Enable("Pages", false);
                Text("Status", "Нет связи");
                Text("Subtitle", "Перезапустите Волну");
                Notice(ex.Message, true, false);
            }
        }

        private async void Closing(object sender, CancelEventArgs args)
        {
            if (finished) return;
            args.Cancel = true;
            if (closing) return;
            if (!disconnected && state != null && (state.active != null || state.dns != null || Busy) &&
                MessageBox.Show(Window, "Завершить работу Волны? Профиль и правила DNS Волны будут отключены. " +
                "Отдельные окна браузера закройте вручную.", "Волна", MessageBoxButton.YesNo,
                MessageBoxImage.Question, MessageBoxResult.No) != MessageBoxResult.Yes) return;
            closing = true;
            UpdateWaves();
            StopWatchingNetwork();
            StopTraffic();
            StopUpdateCheck();
            timer.Stop();
            Enable("Root", false);
            Window.Title = "Волна · Завершение работы…";
            await Task.Yield(); // Let WPF cancel the first Close before closing again.
            try
            {
                if (starting != null && !starting.IsFaulted)
                {
                    client = await starting;
                    await client.CloseAsync();
                    if (!disconnected) await InstallOnExit();
                }
            }
            catch (Exception ex)
            {
                Environment.ExitCode = 1;
                MessageBox.Show(Window, ex.Message, "Завершение работы Волны", MessageBoxButton.OK, MessageBoxImage.Warning);
            }
            finally
            {
                client?.Dispose();
                finished = true;
                Window.Close();
            }
        }

        private void Power()
        {
            if (powerAction != "elevate") { _ = Exchange(powerAction); return; }
            if (Busy || state.active != null || state.dns != null || state.supported) return;
            try
            {
                var path = Assembly.GetExecutingAssembly().Location;
                using (var next = Process.Start(new ProcessStartInfo(path) {
                    UseShellExecute = true, Verb = "runas", WorkingDirectory = System.IO.Path.GetDirectoryName(path)
                }))
                {
                    if (next != null)
                    {
                        // A second instance is about to open these same files.
                        preparingElevation = true;
                        Window.Close();
                    }
                }
            }
            catch (Win32Exception ex)
            {
                error = ex.NativeErrorCode == 1223 ? "Перезапуск отменён." : ex.Message;
                Render();
            }
        }

        private async void CopyPac()
        {
            try
            {
                Clipboard.SetText(state.pac);
                Get<Button>("CopyPac").Content = "Скопировано";
                await Task.Delay(1800);
                Get<Button>("CopyPac").Content = "Копировать PAC";
            }
            catch (System.Runtime.InteropServices.COMException)
            {
                revealPac = true;
                Show("Pac", true);
                var field = Get<TextBox>("Pac");
                field.Focus();
                field.SelectAll();
                Notice("Адрес выделен. Нажмите Ctrl+C для копирования.", false, false);
            }
        }
    }
}
