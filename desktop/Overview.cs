using System;
using System.Collections.Generic;
using System.Linq;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Media;
using System.Windows.Shapes;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private bool dark;
        private static readonly string[] services = { "youtube", "discord", "ai" };
        private static string ServiceKey(string id) => id == "youtube" ? "Youtube" : id == "discord" ? "Discord" : "Ai";
        private static string Label(string id) => ServiceLabel(id);
        private string[] Selected() => services.Where(id => Get<CheckBox>(ServiceKey(id)).IsChecked == true)
            .Concat(extras.Where(id => !SurveyAi.Contains(id) || Get<CheckBox>("Ai").IsChecked != true)).ToArray();

        private void SelectServices(string[] selected)
        {
            Get<CheckBox>("Youtube").IsChecked = selected.Contains("youtube");
            Get<CheckBox>("Discord").IsChecked = selected.Contains("discord");
            Get<CheckBox>("Ai").IsChecked = selected.Contains("ai");
            extras = selected.Except(services).ToArray();
            RefreshExtraControls();
        }

        private string NameOf(string id)
        {
            switch (id)
            {
                case "direct": return English.T("Без профиля");
                case "verify-direct": return English.T("Повтор без профиля");
                case "verify-previous": return English.T("Прежний профиль");
                case "smart-system": case "smart-browser": return English.T("Автонастройка");
            }
            return state.Native.Concat(state.System).FirstOrDefault(c => c.id == id)?.name ?? id;
        }

        private static string AiProfile(Selection s, string key) =>
            s.routes.TryGetValue(key, out var route) ? route : s.routes["ai"];

        private static bool MixedAi(Selection s) => s.routes.ContainsKey("ai") &&
            AiSites.Any(site => AiProfile(s, site.Key) != s.routes["ai"]);

        private string Describe(Selection s) => s.routes == null
            ? NameOf(s.profile) + "   ·   " + String.Join(English.T(" и "), s.services.Select(Label))
            : String.Join("   /   ", s.services.Select(id => (Label(id) + " · " +
                (id == "ai" && MixedAi(s) ? English.T("по сайтам") : NameOf(s.routes[id]))).Replace(' ', '\u00a0')));

        private string AiDetails(Selection s)
        {
            if (s?.routes?.ContainsKey("ai") != true) return null;
            var sites = AiSites.Select(site => site.Name + " · " + NameOf(AiProfile(s, site.Key)));
            var details = String.Join(Environment.NewLine, sites);
            if (AiSites.Any(site => AiProfile(s, site.Key) == "direct"))
                details += Environment.NewLine + Environment.NewLine +
                    English.T("«Без профиля» означает обычное подключение. Правила DNS по категориям действуют отдельно.");
            return details;
        }

        private void RenderAiRoutes(Selection active)
        {
            // The status describes the running connection, even if a different
            // profile is being previewed in the settings card.
            string live = AiDetails(active);
            string details = Smart(Current.id) ? AiDetails(plan) : null;
            Get<TextBlock>("Subtitle").ToolTip = live;
            Get<CheckBox>("Ai").ToolTip = details ?? String.Join(", ", AiSites.Select(site => site.Name));
            Get<ComboBox>("Profile").ToolTip = details == null ? Current.description :
                Current.description + Environment.NewLine + details;
            Show("AiRoutes", details != null);
            Text("AiRouteDetails", details ?? "");
        }

        private void ChangeMode(bool useBrowser)
        {
            if (state == null || Busy || useBrowser == browser) return;
            Choose(useBrowser, state.active?.profile ?? state.Initial.profile);
        }

        private void Choose(bool useBrowser, string requested)
        {
            changing = true;
            browser = useBrowser;
            var options = (browser ? state.Native : state.System).Where(c => !state.proxy || c.id != "secure").ToList();
            if (plan != null && IsBrowser(plan.profile) == browser &&
                new HashSet<string>(plan.services).SetEquals(Selected()) &&
                (!state.proxy || !plan.routes.ContainsValue("secure")))
                options.Add(new Choice { id = plan.profile, name = English.T("Автонастройка"), description = Describe(plan) });
            var profile = Get<ComboBox>("Profile");
            profile.ItemsSource = options;
            profile.SelectedItem = options.FirstOrDefault(c => c.id == requested) ?? options[0];
            changing = false;
            Render();
        }

        private void Navigate(string target)
        {
            bool changedPage = page != target;
            page = target;
            foreach (string id in new [] { "Overview", "Profiles", "Dns", "Diagnostics", "Help" }) Mark(id + "Tab", target == id);
            Show("Hero", target == "Overview");
            Show("OverviewServices", target == "Overview");
            Show("Cards", target == "Profiles" || target == "Diagnostics" || target == "Overview");
            Show("ProfilesPanel", target == "Profiles");
            Show("DiagnosticsHead", target == "Diagnostics");
            Show("ResultsPanel", target == "Diagnostics");
            Show("DnsPage", target == "Dns");
            Show("Help", target == "Help");
            Get<ScrollViewer>("Scroll").ScrollToTop();
            if (state != null && !disconnected) Render();
            if (changedPage)
            {
                Enter(Get<StackPanel>("Pages"));
                UpdateWaves(target == "Overview");
            }
        }

        private void Render()
        {
            if (state == null || closing || disconnected || Current == null) return;
            var active = state.active;
            var selected = Selected();
            bool valid = selected.Length != 0;
            bool available = browser || (state.supported && state.ready);
            bool changed = active != null && (active.profile != Current.id ||
                !new HashSet<string>(active.services).SetEquals(selected));
            bool isBrowser = active == null ? browser : IsBrowser(active.profile);
            bool running = active != null;
            Mark("BrowserMode", browser);
            Mark("SystemMode", !browser);
            bool connected = running || state.dns != null || state.autoManaged;
            StatusMotion(connected);
            Get<Border>("Led").Background = ColorBrush(connected ? "#72FFDC" : "#B2CFFF");
            string dnsMode = state.scope == "windows" ? English.T("DNS Windows") : English.T("DNS браузера");
            string mode = isBrowser ? English.T("Браузер") : English.T("Система");
            Text("Mode", state.dns == null ? mode : running ? mode + "  ·  " + dnsMode : dnsMode);
            Text("Status", state.busy == "tune" ? English.T("Автонастройка") : state.busy == "compare" ? English.T("Сравнение") :
                running ? English.T("Подключено") : state.dns != null ? English.T("DNS активен") :
                state.autoManaged ? English.T("Напрямую") : English.T("Отключено"));
            Show("Subtitle", connected);
            string chosen = state.autoManaged || Smart(active?.profile) ? English.T("Автопрофиль") :
                running ? NameOf(active.profile) : English.T("По категориям");
            Text("Subtitle", connected ? " ·  " + chosen : "");

            // The main switch always undoes the entire session, even when
            // only category DNS is active or a new selection is pending.
            powerAction = connected ? "stop" : available ? "start" : state.supported ? "install" : "elevate";
            bool apply = !connected || (running ? changed && available : available || state.supported);
            Show("ApplyProfile", apply);
            Enable("ApplyProfile", apply && !Busy && (valid || !available));
            Get<Button>("ApplyProfile").Content = powerAction == "elevate" ? English.T("Перезапустить") : !available ? English.T("Установить") : running ? English.T("Применить") : English.T("Включить");
            Get<Button>("Power").ToolTip = state.dns != null
                ? (running ? English.T("Остановить профиль и отключить DNS Волны") : English.T("Отключить DNS Волны")) : null;
            string label = powerAction == "stop" ? English.T("Остановить") : powerAction == "install" ? English.T("Установить") :
                powerAction == "elevate" ? English.T("Перезапустить") : English.T("Включить");
            Text("PowerLabel", label);
            if (state.dns == null) Get<Button>("Power").ToolTip = label;
            AutomationProperties.SetName(Get<Button>("Power"), label);
            Get<Path>("PowerGlyph").Stroke = ColorBrush(connected ? "#00887B" : "#235DF5");
            var glyph = powerAction == "install" ? "M12 2 V15 M7 10 L12 15 17 10 M3 16 V21 H21 V16" :
                powerAction == "elevate" ? "M12 2 L21 6 V12 Q20 18 12 22 Q4 18 3 12 V6 Z" :
                powerAction == "start" && running ? "M4 13 L9 18 20 6" : "M12 2 V11 M6 5 A9 9 0 1 0 18 5";
            Get<Path>("PowerGlyph").Data = Geometry.Parse(glyph);
            RenderAiRoutes(active);
            string hint = Smart(Current.id) ? Current.description : "";
            if (!browser && !state.supported)
                hint = state.dns != null || running ? English.T("Отключите профиль и DNS Волны перед перезапуском от администратора.") :
                    English.T("Нажмите «Перезапустить», чтобы открыть Волну от имени администратора.");
            else if (!browser && !state.ready)
                hint = running ? English.T("Остановите профиль перед установкой zapret2.") :
                    English.T("Движок входит в комплект. Волна установит его при автонастройке.");
            else if (browser && state.proxy)
                hint = English.T("Используется HTTPS_PROXY. Профиль «Защищённый DNS» недоступен.");
            Text("Hint", hint);
            Show("Hint", hint.Length != 0);
            foreach (var id in new [] { "BrowserMode", "SystemMode", "Profile", "Youtube", "Discord", "Ai" }) Enable(id, !Busy);
            Enable("Power", !Busy && (powerAction != "start" || valid) && (powerAction != "elevate" || state.dns == null));
            Enable("Tune", !Busy && (browser || (state.supported && (state.ready || !running)) || !connected));
            Enable("EditServices", !Busy);
            Enable("ChooseServices", !Busy);
            Enable("ForgetNetworks", !Busy);
            Enable("ProfileExtras", !Busy);
            Enable("HomeCheck", !Busy && valid);
            Enable("DiagCompare", !Busy && valid && available);
            Enable("Compare", !Busy && valid && available);
            Enable("AutoCheck", !Busy);
            Enable("Languages", !Busy);
            Enable("Check", !Busy && valid);
            Enable("Reference", !Busy && valid && !running && state.dns == null);
            Get<Button>("Reference").ToolTip = running || state.dns != null ? English.T("Сначала отключите профиль и DNS Волны") :
                English.T("Измерить доступность и время отклика без Волны");
            Enable("Export", !Busy && (state.measurements?.Length > 0 || state.reference != null || state.preview != null || state.pings?.Length > 0));

            Show("Running", page != "Help" && !String.IsNullOrEmpty(state.pac));
            Show("Open", !state.supported);
            Show("Pac", state.supported || revealPac);
            Enable("Open", !Busy);
            Enable("CopyPac", !Busy);
            Get<TextBox>("Pac").Text = state.pac ?? "";
            Get<Button>("Open").Content = running && isBrowser ? English.T("Открыть сайты") : English.T("Открыть браузер");
            Text("RunningTitle", state.supported ? English.T("Адрес PAC") : English.T("Edge или Chrome"));
            string problem = String.IsNullOrEmpty(error) ? state.error : error;
            string message = !String.IsNullOrEmpty(problem) ? problem : !String.IsNullOrEmpty(state.progress) ? state.progress :
                page == "Overview" && !valid ? English.T("Выберите хотя бы один сервис.") :
                page == "Overview" && state.quickCheck && lastCheck != null && !Busy && !dnsFeedback ? state.message :
                (page == "Overview" || page == "Profiles") && changed && apply ? English.T("Нажмите «Применить» в разделе «Профили», чтобы сменить настройки.") :
                state.message == completedCheckMessage || (dnsFeedback && page != "Dns") ? "" : state.message;
            if (networkChanged && page == "Overview" && !Busy && String.IsNullOrEmpty(problem))
                message = English.T("Изменилось сетевое подключение. Нажмите «Проверить сейчас», чтобы обновить результаты.");
            Notice(message, !String.IsNullOrEmpty(problem), Busy);
            RenderUpdateControls();
            RenderDns();
            RenderTuneDns();
            RenderPings();
            Reports();
            RenderObservation();
            RenderHome();
        }

        private void Notice(string message, bool problem, bool busy)
        {
            Show("Notice", !String.IsNullOrWhiteSpace(message) || busy);
            Text("Message", busy && String.IsNullOrWhiteSpace(message) ? English.T("Подготовка…") : message);
            Get<TextBlock>("Message").SetResourceReference(TextBlock.ForegroundProperty, problem ? "Bad" : "Ink");
            Show("CopyProblem", problem && !busy && !String.IsNullOrWhiteSpace(message));
            Show("Progress", busy);
            Get<ProgressBar>("Progress").IsIndeterminate = busy && motion;
            Show("Cancel", busy && new[] { "tune", "compare", "check", "install", "recover", "dns-ping", "dns-test", "dns", "reference" }.Contains(state.busy));
            Enable("Cancel", !pending);
        }

        private async void CopyProblem()
        {
            var icon = Get<Path>("ProblemIcon");
            if (icon.Tag != null) return;
            var original = icon.Data;
            icon.Tag = original;
            try
            {
                Clipboard.SetText(Get<TextBlock>("Message").Text);
                icon.Data = Geometry.Parse("M3 12L9 18 21 5");
            }
            catch (System.Runtime.InteropServices.COMException)
            {
                icon.Data = Geometry.Parse("M4 4L20 20 M20 4L4 20");
            }
            await System.Threading.Tasks.Task.Delay(1300);
            icon.Data = original;
            icon.Tag = null;
        }

        private static SolidColorBrush ColorBrush(string hex)
        {
            var brush = new SolidColorBrush((Color)ColorConverter.ConvertFromString(hex));
            brush.Freeze();
            return brush;
        }

        private void ToggleTheme()
        {
            dark = !dark;
            ApplyPalette(Window, dark, motion);
            RefreshTrafficChart();
            if (state != null && !disconnected) RenderDns();
            Get<Path>("ThemeIcon").Data = Geometry.Parse(dark ?
                "M12 8 A4 4 0 1 1 11.99 8 M12 2 V4 M12 20 V22 M2 12 H4 M20 12 H22 M5 5 L6.5 6.5 M19 19 L17.5 17.5 M5 19 L6.5 17.5 M19 5 L17.5 6.5" :
                "M21 13A9 9 0 0 1 11 3A9 9 0 1 0 21 13Z");
        }

        internal static void ApplyPalette(Window target, bool dark, bool motion)
        {
            string[] keys = { "Paper", "Surface", "Soft", "Line", "Ink", "Muted", "Accent", "Tint", "Good", "Bad" };
            string[] colors = dark
                ? new[] { "#061127", "#0B1935", "#122748", "#213959", "#F4F8FF", "#A9BDDA", "#77C7FF", "#10294E", "#42E8C1", "#FFA5B1" }
                : new[] { "#F3F6FB", "#FFFFFF", "#F0F4FA", "#DFE6F2", "#132342", "#54698A", "#1C56E0", "#EAF1FF", "#007A60", "#BE344A" };
            for (int i = 0; i < keys.Length; i++)
            {
                var old = (SolidColorBrush)target.Resources[keys[i]];
                // WPF can freeze an unanimated brush when the first template
                // resolves it. Start the transition before publishing it.
                var next = new SolidColorBrush((Color)ColorConverter.ConvertFromString(colors[i]));
                if (motion && target.IsVisible)
                {
                    var color = new System.Windows.Media.Animation.ColorAnimation(old.Color, next.Color, TimeSpan.FromMilliseconds(225)) {
                        FillBehavior = System.Windows.Media.Animation.FillBehavior.Stop
                    };
                    next.BeginAnimation(SolidColorBrush.ColorProperty, color);
                }
                target.Resources[keys[i]] = next;
            }
        }

        private void MakeGuide()
        {
            var box = Get<StackPanel>("Guide");
            void Block(string title, string body)
            {
                box.Children.Add(new TextBlock { Text = title, FontSize = 17, FontWeight = FontWeights.SemiBold });
                var paragraph = new TextBlock { Text = body, Margin = new Thickness(0,5,0,17), TextWrapping = TextWrapping.Wrap };
                paragraph.SetResourceReference(TextBlock.ForegroundProperty, "Muted");
                box.Children.Add(paragraph);
            }
            Block(English.T("Быстрый старт"), English.T("На вкладке «Обзор» выберите нужные сервисы. Нажмите «Автонастройка» или выберите профиль вручную и нажмите «Включить». Кнопка «Остановить» и выход из программы отключают профиль и правила DNS Волны. В трее подключение остаётся активным."));
            Block(English.T("В браузере"), English.T("При открытии Волны удерживайте Shift или отклоните запрос прав администратора. После включения нажмите «Открыть сайты». Сайты откроются в отдельном окне Edge или Chrome. При смене сервисов, категорий DNS или перезапуске Волны закройте все такие окна и откройте их заново. Для ручной настройки можно скопировать адрес PAC."));
            Block(English.T("В приложениях Windows"), English.T("Для настольных приложений и голосовой связи Discord выберите «Система». При необходимости перезапустите Волну от имени администратора и установите zapret2. Если загрузка недоступна, заранее положите официальный ZIP рядом с Volna.exe. Волна проверяет контрольные суммы."));
            Block(English.T("Автонастройка"), English.T("Сначала Волна сравнивает DNS системы и провайдеров для пяти категорий. На вкладке DNS можно выбрать отдельные категории и операторов. Действующие правила сохраняются. Чтобы проверить только профили, отключите «DNS при автонастройке». Затем Волна подбирает профиль для каждого выбранного сервиса, а для ИИ — отдельно для каждого сайта. Если новая серия из пяти попыток подтверждает выигрыш без ухудшения стабильности, стратегия включается и сохраняется. Во время подбора возможны краткие разрывы соединений."));
            Block(English.T("Повторная автонастройка"), English.T("В течение 10 минут после полного подбора Волна может сначала проверить текущее подключение, если сеть, режим, сервисы и выбор DNS не изменились. Если каждый адрес ответит три раза из трёх без заметного замедления, настройки останутся прежними. Чтобы сразу запустить полный подбор, удерживайте Shift и нажмите «Автонастройка»."));
            Block(English.T("Порт 53"), English.T("Для DNS в Windows нужны свободные TCP и UDP на одном локальном адресе. Если порт недоступен, найдите указанный PID на вкладке «Подробности» в диспетчере задач. Для отдельного окна выберите «DNS по категориям» → «Браузер» → «Авто для всех» → «Проверить и применить»."));
            Block(English.T("DNS по категориям"), English.T("Выберите браузер или Windows и укажите нужные категории. В режиме «Авто» Волна сравнивает девять провайдеров. На вкладке DNS проверка идёт в один раунд — на каждом сервере Волна проверяет 5 имён для ИИ и по 2 для остальных выбранных категорий. При полной автонастройке Волна также сравнивает их с системным DNS и проводит два раунда — 10 проверок для ИИ и по 4 для других категорий на каждом сервере. Волна выбирает основной DNS и, если возможно, резервный. При сбое запрос может получить резервный сервер. Смена DNS не меняет ваш IP-адрес. При выборе вручную запросы получает только один оператор. Для AdGuard, Mullvad и Control D используются варианты без фильтрации. Для Windows нужны права администратора. Чтобы отключить только DNS, нажмите «Отключить DNS Волны»."));
            Block(English.T("Пинг DNS"), English.T("В разделе DNS нажмите «Пинг DNS». Волна отправит каждому серверу три запроса для example.com и покажет число успешных ответов и медиану задержки. Профиль и правила DNS не изменятся."));
            Block(English.T("Проверка соединения"), English.T("«Профиль активен» означает, что движок запущен. Нажмите «Проверить сейчас». Если выбраны все сервисы, Волна проверит девять адресов по HTTPS — по два у YouTube и Discord и пять у ИИ. Счётчик рядом с сервисом показывает число доступных адресов по HTTPS на момент замера. Чтобы запускать проверку после каждого ручного включения или смены профиля, включите «Автопроверку». Выбор действует до закрытия окна. При смене сети Волна предложит повторить замер."));
            Block(English.T("Обновления"), English.T("Волна проверяет GitHub при запуске и каждые 12 часов. «Установить» отключит профиль и запустит установщик. «Позже» отложит установку до следующего запуска, в том числе в трее. Выбор можно отменить в настройках. После обновления включите профиль вручную."));
            Block(English.T("Сравнение и отчёты"), English.T("Отключите профиль и DNS Волны. Выполните контрольный замер с другой программой, остановите её и нажмите «Сравнить профили». Строки результатов раскрываются по нажатию. Значок загрузки в разделе проверки сохраняет отчёт JSON. Тест HTTPS не оценивает качество видео и голосовой связи."));
        }
    }
}
