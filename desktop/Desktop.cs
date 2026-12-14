using System;
using System.Collections.Generic;
using System.ComponentModel;
using System.IO;
using System.Linq;
using System.Reflection;
using System.Threading.Tasks;
using System.Web.Script.Serialization;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Input;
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
        private bool browser, pending, closing, finished, disconnected, changing;
        private string page = "Overview", error = "", powerAction;
        private int generation;
        private string lastSnapshot;
        private bool revealPac, updated;

        [STAThread]
        public static int Main(string[] args)
        {
            try
            {
                English.LoadPreference();
                if (HandlePendingStartup(args) || TryElevatedStartup(args)) return 0;
                if (args.Length != 0 && args[0] == "--playback") return RunPlayback(args);
                if (args.Length != 0 && args[0] == "--ai-window") return RunAiWindow(args);
                if (args.Length != 0 && args[0] == "--prepare") return RunUpdateWorker(args);
                if (args.Length > 0 && args[0] == "--updated" && !ValidRestart(args))
                    throw new InvalidDataException(English.T("После обновления запущена другая версия. Проверьте папку Волны и ярлык."));
                bool resume = args.Length > 0 && args[0] == "--resume";
                if (resume)
                {
                    if (args.Length != 2 || !Guid.TryParseExact(args[1], "N", out _)) return 1;
                    if (!IsElevated())
                    {
                        ElevationEvent(args[1] + RestrictedSuffix, true);
                        return NoAdminToken;
                    }
                    if (!ElevationEvent(args[1], false)) return 1223;
                }
                var app = new Application();
                var ui = new Desktop { startInTray = args.Length == 1 && args[0] == "--startup" };
                if (resume)
                    ui.elevationKey = BuildInfo.Version + "|" + args[1];
                ui.updated = args.Length > 0 && args[0] == "--updated";
                if (ui.updated && args.Length >= 3)
                {
                    ui.startupConfirmation = args[2];
                    ui.startInTray = args.Length == 4;
                }
                if (!Preference("LightTheme")) ui.ToggleTheme();
                ui.On("Theme", () => Remember("LightTheme", !ui.dark));
                app.MainWindow = ui.Window;
                app.ShutdownMode = ShutdownMode.OnMainWindowClose;
                app.Startup += async (_, e) => await ui.LaunchAsync();
                app.Run();
                return Environment.ExitCode;
            }
            catch (Exception ex)
            {
                if (args.Length > 0 && args[0] == "--resume")
                {
                    if (args.Length == 2 && Guid.TryParseExact(args[1], "N", out _))
                        ElevationEvent(args[1] + FailureSuffix, true);
                    return StartupFailed;
                }
                MessageBox.Show(ex.GetBaseException().Message, English.T("Волна"), MessageBoxButton.OK, MessageBoxImage.Error);
                return 1;
            }
        }

        public Desktop()
        {
            using (var stream = Assembly.GetExecutingAssembly().GetManifestResourceStream("MainWindow.xaml"))
                Window = (Window)English.Read(stream, true);
            English.Apply(Window);
            MarkLanguage();
            On("Russian", async () => await SetLanguage(false, true));
            On("EnglishUI", async () => await SetLanguage(true, true));
            FitWorkspace();
            Window.Closing += Closing;
            timer.Tick += async (_, args) => await Exchange("state");
            Text("Version", "v" + BuildInfo.Version);
            DrawWaves();
            InitializeMotion();
            InitializeStartup();
            MakeGuide();
            On("Theme", ToggleTheme);
            On("OverviewTab", () => Navigate("Overview"));
            On("ProfilesTab", () => Navigate("Profiles"));
            On("DiagnosticsTab", () => Navigate("Diagnostics"));
            On("ModeSummary", () => Navigate("Profiles"));
            On("ChooseServices", () => EditServices(false));
            On("EditServices", () => EditServices(false));
            On("HomeCheck", () => _ = Exchange("check"));
            On("DiagCompare", () => _ = Exchange("compare"));
            On("ForgetNetworks", () => _ = Exchange("forget-networks"));
            InitializeRepair();
            InitializeQuality();
            InitializeInsights();
            Window.SizeChanged += (_, e) => FitHome(e.NewSize.Width, e.NewSize.Height);
            FitHome(Window.Width, Window.Height);
            On("DnsTab", () => Navigate("Dns"));
            On("HelpTab", () => Navigate("Help"));
            On("BrowserMode", () => ChangeMode(true));
            On("SystemMode", () => ChangeMode(false));
            On("Power", Power);
            On("AiAccess", async () => await OpenAiWindow());
            On("ApplyProfile", () =>
            {
                if (powerAction == "elevate") Power();
                else _ = Exchange(browser || state.ready ? "start" : "install");
            });
            On("CopyPac", CopyPac);
            On("CopyProblem", CopyProblem);
            On("Export", SaveReport);
            On("Recommend", ApplyRecommended);
            On("DnsBrowser", () => SetScope(false));
            On("DnsWindows", () => SetScope(true));
            On("AutoAll", AutoAll);
            Get<CheckBox>("TuneDns").Click += (_, args) => Render();
            On("Tune", () => EditServices(true));
            Command("Check", "check");
            Get<DockPanel>("CheckHeader").SizeChanged += (_, args) =>
            {
                bool wide = args.NewSize.Width >= 390;
                Show("NetworkIcon", wide);
                Show("CheckIcon", wide);
                Show("CheckLongLabel", wide);
                Show("CheckShortLabel", !wide);
            };
            On("Compare", () => { Navigate("Diagnostics"); _ = Exchange("compare"); });
            On("Reference", () => { Navigate("Diagnostics"); _ = Exchange("reference"); });
            Command("Open", "open");
            Command("Cancel", "cancel");
            Command("DnsApply", "dns");
            Command("DnsPing", "dns-ping");
            Command("DnsPort", "dns-port");
            Command("DnsTest", "dns-test");
            Command("DnsOff", "dns-off");
            foreach (string id in new [] { "Youtube", "Discord", "Ai" })
                Get<CheckBox>(id).Click += (_, args) => ToggleBase(id);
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
            var reply = await Send(English.Enabled ? "state-en" : "state-ru");
            if (closing) return;
            state = reply.state;
            if (state.version != BuildInfo.Version || !String.IsNullOrEmpty(reply.error))
                throw new InvalidDataException(English.T("Проверьте версию файлов приложения и распакуйте архив целиком."));
            if (elevationKey != null && (!state.supported || state.active != null || state.dns != null || state.autoManaged))
                throw new InvalidOperationException();
            Show("Rights", state.supported);
            MakeDns();
            var restored = updated || elevationKey != null ? await ReadRestartChoice() : null;
            if (closing) return;
            var initial = elevationKey != null ? SystemSelection(restored) : state.active ?? restored ?? state.Initial;
            plan = initial.routes != null ? initial : state.plan;
            lastSurvey = ReadSurvey();
            SelectServices(initial.services);
            Choose(IsBrowser(initial.profile), initial.profile);
            WatchNetwork();
            StartTraffic();
            InitializeUpdates();
            Enable("Pages", true);
            Schedule();
            if (elevationKey == null) ResumeRequestedTune();
        }

        private void Schedule()
        {
            if (closing || disconnected || preparingElevation) return;
            timer.Interval = TimeSpan.FromMilliseconds(Busy ? 370 : 1600);
            timer.Start();
        }

        private async Task<Reply> Send(string action, bool skipUnchanged = false)
        {
            int requestGeneration = generation;
            var data = new Dictionary<string, object> { ["action"] = action };
            if (action == "check" && detailedCheck) data["full"] = true;
            if (new[] { "start", "tune", "compare", "check", "reference" }.Contains(action))
            {
                data["services"] = Selected();
                data["profile"] = Current.id;
                if (Smart(Current.id)) data["routes"] = plan.routes;
            }
            if (action == "tune" || action == "check" || action == "compare" || action == "reference")
            {
                var symptoms = repairing || checkingHealth ? null : SurveySymptoms(Selected());
                if (symptoms?.Count > 0) data["symptoms"] = symptoms;
            }
            if (checkingHealth && action == "check" && watchingNetwork) data["network"] = observationVersion;
            if (action == "tune")
            {
                var fingerprint = Task.Run(NetworkFingerprint);
                string key = await Task.WhenAny(fingerprint, Task.Delay(1500)) == fingerprint ? await fingerprint : null;
                if (closing || requestGeneration != generation) return null;
                if (key != null && VolatileNetwork == observationVersion) data["networkKey"] = key;
                if (repairing) data["repair"] = true;
                if (watchingNetwork) data["network"] = observationVersion;
                if (forceTune || repairing || (Keyboard.Modifiers & ModifierKeys.Shift) != 0) data["full"] = true;
                var zones = repairing ? null :
                    Get<CheckBox>("TuneDns").IsChecked == true ? TuneZones() : null;
                if (zones?.Count > 0)
                {
                    data["scope"] = browser ? "browser" : "windows";
                    data["dns"] = zones;
                }
            }
            if (action == "dns" || action == "dns-test")
            {
                data["scope"] = windowsDns ? "windows" : "browser";
                data["dns"] = Zones();
            }
            string line = await client.RequestAsync(json.Serialize(data));
            if (requestGeneration != generation || closing) return null;
            // The core emits deterministic JSON. Idle snapshots can skip both
            // object allocation and the entire WPF layout/update pass.
            if (skipUnchanged && line == lastSnapshot) return null;
            lastSnapshot = line;
            var reply = json.Deserialize<Reply>(line);
            if (reply?.state == null) throw new InvalidDataException(English.T("Не удалось прочитать ответ ядра."));
            return reply;
        }

        // A click can arrive while a periodic snapshot is in flight. Drop
        // stale snapshots and schedule exactly one next poll after the reply.
        private async Task Exchange(string action)
        {
            if (pending || closing || disconnected || preparingElevation || state == null) return;
            timer.Stop();
            int ticket = ++generation;
            if (action == "stop") StopAiWindow();
            if (action != "state")
            {
                error = "";
                BeginObservation(action);
                pending = true;
                Render();
            }
            try
            {
                var reply = await Send(action, action == "state");
                if (ticket != generation || closing) return;
                if (reply == null) { Schedule(); return; }
                state = reply.state;
                // Only a new core snapshot confirms that the interrupted
                // trial has been cleared and progress belongs to this run.
                if (state.busy == "compare" || state.busy == "tune" || state.busy == "check")
                    interruptedComparison = false;
                if (!String.IsNullOrEmpty(reply.error)) error = reply.error;
                pending = false;
                // A network change can race with the acknowledgement of a
                // comparison. Request rollback once the core is cancellable.
                SyncNetwork();
                if (CancelStaleComparison)
                {
                    await Exchange("cancel");
                    return;
                }
                if (!Busy)
                {
                    string operation = observation;
                    bool autoCheck = CompleteObservation();
                    FinishInsight(operation);
                    AfterOperation(operation);
                    if (autoCheck) { await Exchange("check"); return; }
                }
                Render();
                Schedule();
            }
            catch (Exception ex)
            {
                if (closing || ticket != generation) return;
                disconnected = true;
                if (!Window.IsVisible) RestoreFromTray();
                UpdateWaves();
                Enable("Pages", false);
                Text("Status", English.T("Нет связи"));
                Text("Subtitle", English.T("Перезапустите Волну"));
                Notice(ex.Message, true, false);
            }
        }

        private async void Closing(object sender, CancelEventArgs args)
        {
            if (finished) return;
            args.Cancel = true;
            if (closing || awaitingElevation) return;
            if (!preparingElevation && state != null && !disconnected && !ConfirmClose()) return;
            if (restartAfterUpdate || deferredOffer) SaveRestartChoice(manualOffer);
            closing = true;
            ClearMedia();
            StopAiWindow();
            DisposeTray();
            UpdateWaves();
            StopWatchingNetwork();
            StopTraffic();
            StopUpdateCheck();
            timer.Stop();
            Enable("Root", false);
            Window.Title = English.T("Волна · Завершение работы…");
            await Task.Yield(); // Let WPF cancel the first Close before closing again.
            try
            {
                if (starting != null && !starting.IsFaulted)
                {
                    client = await starting;
                    bool confirmed = await client.CloseAsync();
                    if (!confirmed && !disconnected)
                        throw new InvalidOperationException(English.T("Ядро не подтвердило завершение работы Волны. Проверьте состояние DNS после перезапуска."));
                    if (confirmed && !disconnected && restartAfterUpdate && HasPreparedUpdate && !preparingElevation)
                    {
                        await WaitForAiShutdown();
                        await InstallOnExit();
                    }
                }
            }
            catch (Exception ex)
            {
                Environment.ExitCode = 1;
                MessageBox.Show(Window, ex.Message, English.T("Завершение работы Волны"), MessageBoxButton.OK, MessageBoxImage.Warning);
            }
            finally
            {
                preparedLink?.Dispose();
                client?.Dispose();
                finished = true;
                Window.Close();
            }
        }

        private void Power()
        {
            if (powerAction != "elevate") { _ = Exchange(powerAction); return; }
            _ = RestartAsAdmin(false, false);
        }

        private int pacCopy;

        private void RefreshCopyLabel() => Get<Button>("CopyPac").Content =
            pacCopy != 0 ? English.T("Скопировано") : English.T("Копировать PAC");

        private async void CopyPac()
        {
            try
            {
                Clipboard.SetText(state.pac);
                ++pacCopy;
                RefreshCopyLabel();
                await Task.Delay(1800);
                if (--pacCopy == 0 && !closing) RefreshCopyLabel();
            }
            catch (System.Runtime.InteropServices.COMException)
            {
                revealPac = true;
                Show("Pac", true);
                var field = Get<TextBox>("Pac");
                field.Focus();
                field.SelectAll();
                Notice(English.T("Адрес выделен. Нажмите Ctrl+C для копирования."), false, false);
            }
        }
    }
}
