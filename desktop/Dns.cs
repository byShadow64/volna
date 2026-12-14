using System;
using System.Collections.Generic;
using System.Linq;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Controls.Primitives;
using System.Windows.Documents;
using System.Windows.Media;
using System.Windows.Shapes;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private bool windowsDns, previewWindows, applyingDns;
        private int previewNetwork;
        private Dictionary<string,string> previewChoices;
        private readonly Dictionary<string,string> appliedChoices = new Dictionary<string,string>();
        private readonly Dictionary<string, DnsRow> dnsRows = new Dictionary<string, DnsRow>();
        private readonly Dictionary<string, string> providers = new Dictionary<string, string>();
        private readonly Dictionary<string, DnsChoice> dnsChoices = new Dictionary<string, DnsChoice>();

        private sealed class DnsChoice
        {
            public string Key { get; set; }
            public string Value { get; set; }
            public string Badge { get; set; }
            public string Hint { get; set; }
            public bool Smart { get; set; }
            public Visibility BadgeVisibility => Badge == null ? Visibility.Collapsed : Visibility.Visible;
            public override string ToString() => Value;
        }

        private List<DnsChoice> DnsOptions()
        {
            // The core owns both the endpoint catalog and automatic eligibility.
            // Recreate display labels after a language change, retaining stable IDs.
            var options = new List<DnsChoice> {
                new DnsChoice { Key = "off", Value = English.T("Не менять") },
                new DnsChoice { Key = "auto", Value = English.T("Авто") }
            };
            var automatic = new List<string>();
            foreach (var item in (state.dnsProviders ?? Array.Empty<DnsProvider>())
                .OrderBy(item => item.manual).ThenBy(item => item.kind).ThenBy(item => item.name))
            {
                var choice = new DnsChoice { Key = item.id, Value = item.name, Smart = item.kind == "smart" };
                if (item.manual)
                {
                    choice.Badge = choice.Smart ? English.T("Smart DNS · вручную") : item.kind == "filter" ?
                        English.T("С фильтром · вручную") : English.T("Только вручную");
                    choice.Hint = choice.Smart ? English.T("Smart DNS может направлять трафик отдельных сайтов через серверы оператора. Выбирайте только доверенные сервисы.") :
                        item.kind == "filter" ? English.T("Провайдер может блокировать некоторые сайты. В автовыборе не участвует.") :
                        English.T("Этот DNS можно выбрать вручную. В автовыборе он не участвует.");
                }
                else automatic.Add(item.name);
                options.Add(choice);
            }
            providers.Clear();
            dnsChoices.Clear();
            foreach (var choice in options)
            {
                providers.Add(choice.Key, choice.Value);
                dnsChoices.Add(choice.Key, choice);
            }
            Text("DnsProviders", String.Format(English.T("Серверов DNS · {0}     В автовыборе · {1}     Только вручную · {2}"),
                options.Count - 2, automatic.Count, options.Count - 2 - automatic.Count));
            Get<TextBlock>("DnsProviders").ToolTip = English.T("Автовыбор DNS   ·   ") + String.Join(", ", automatic);
            return options;
        }

        // Each glyph is drawn on the same 24-unit grid without stretching.
        // Resolve by category ID so reordering the catalog keeps the artwork.
        private static (string geometry, string light, string dark) CategoryArt(string id)
        {
            switch (id)
            {
                case "ai": return (
                    "M10 3 Q11 11 18 12 Q11 13 10 21 Q9 13 2 12 Q9 11 10 3 Z " +
                    "M18 2 V8 M15 5 H21 M19 16 V20 M17 18 H21", "#7042CE", "#C6A7FF");
                case "video": return (
                    "M7 5 H17 Q22 5 22 10 V14 Q22 19 17 19 H7 Q2 19 2 14 V10 Q2 5 7 5 Z " +
                    "M10 9 L15 12 10 15 Z", "#D32E49", "#FF91A2");
                case "chat": return (
                    "M7 4 H17 Q21 4 21 8 V13 Q21 17 17 17 H11 L5 21 V16.5 Q3 15.5 3 13 V8 Q3 4 7 4 Z " +
                    "M8 9 H16 M8 12.5 H13", "#00739C", "#76D6FF");
                case "dev": return (
                    "M7 7 L2 12 7 17 M17 7 L22 12 17 17 M14 4 L10 20", "#295AD9", "#94B8FF");
                case "games": return (
                    "M8 6 H16 C20 6 21 9 22 16 Q22.5 21 19 19 L15.5 16 H8.5 L5 19 " +
                    "Q1.5 21 2 16 C3 9 4 6 8 6 Z M6 11 H10 M8 9 V13 M15 12 H15.2 M18 10 H18.2",
                    "#00796C", "#60E3C9");
                default: return ("M3 7 H21 M3 12 H21 M3 17 H21", "#485D81", "#BDD0EE");
            }
        }

        private sealed class DnsRow
        {
            public readonly ComboBox Server;
            public readonly Border Tile;
            public readonly TextBlock Applied = AnswerLine();
            public readonly TextBlock Preview = AnswerLine();
            private readonly string light, dark;
            private bool? paintedDark;

            public DnsRow(string id, ComboBox server)
            {
                Server = server;
                var art = CategoryArt(id);
                light = art.light;
                dark = art.dark;
                var icon = new Path {
                    Width = 24, Height = 24, Stretch = Stretch.None,
                    HorizontalAlignment = HorizontalAlignment.Center, VerticalAlignment = VerticalAlignment.Center,
                    Data = Geometry.Parse(art.geometry), StrokeThickness = 1.85, StrokeLineJoin = PenLineJoin.Round,
                    StrokeStartLineCap = PenLineCap.Round, StrokeEndLineCap = PenLineCap.Round
                };
                Tile = new Border {
                    Width = 40, Height = 40, CornerRadius = new CornerRadius(12), Child = icon,
                    Margin = new Thickness(0,0,14,0), VerticalAlignment = VerticalAlignment.Top
                };
            }

            public void Paint(bool useDark)
            {
                if (paintedDark == useDark) return;
                paintedDark = useDark;
                string ink = useDark ? dark : light;
                ((Path)Tile.Child).Stroke = ColorBrush(ink);
                Tile.Background = ColorBrush((useDark ? "#29" : "#16") + ink.Substring(1));
            }

            private static TextBlock AnswerLine()
            {
                var line = new TextBlock { TextWrapping = TextWrapping.Wrap, Margin = new Thickness(0,5,0,0),
                    FontSize = 13, Visibility = Visibility.Collapsed };
                line.SetResourceReference(TextBlock.ForegroundProperty, "Muted");
                return line;
            }
        }

        private void SetScope(bool windows)
        {
            dnsScopeEdited = true;
            windowsDns = windows;
            RenderDns();
            RenderTuneDns();
        }

        // Depending on the WPF host, SelectionChanged can fire before
        // SelectedValue is committed. Read the actual items and coalesce a
        // batch of changes (such as AutoAll) before updating the buttons.
        private bool dnsUpdatePending, dnsEdited, dnsListener, dnsScopeEdited, syncingDns;

        private Dictionary<string,string> Zones()
        {
            var zones = new Dictionary<string,string>();
            foreach (var row in dnsRows)
                if (row.Value.Server.SelectedItem is DnsChoice option && option.Key != "off")
                    zones.Add(row.Key, option.Key);
            return zones;
        }

        // Until the first edit, the one-click tuner covers the full catalog.
        // Explicit choices (including exclusions) and live routes take priority.
        private Dictionary<string,string> TuneZones()
        {
            // The DNS tab has its own scope. Picking a system profile alone
            // must never turn a browser-only choice into a Windows rule.
            if ((browser && state.proxy) || (state.dns != null && state.scope != (browser ? "browser" : "windows")))
                return new Dictionary<string,string>();
            var zones = dnsEdited ? Zones() : dnsRows.Keys.ToDictionary(key => key, key => "auto");
            if (dnsEdited && browser == windowsDns)
            {
                // Auto is a request to measure this profile's own network.
                // Keep its categories independent of explicit server choices.
                foreach (var key in zones.Keys.ToArray())
                    if (zones[key] != "auto") zones.Remove(key);
            }
            if (state.dns != null)
                foreach (var id in state.dns.Keys)
                    if (state.autoDns?.Contains(id) != true) zones.Remove(id);
                    else if (!dnsEdited) zones[id] = "auto";
            return zones;
        }

        private void RenderTuneDns()
        {
            var control = Get<CheckBox>("TuneDns");
            var zones = TuneZones();
            control.IsEnabled = !Busy && zones.Count > 0;
            string scope = browser ? English.T("Браузер") : "Windows";
            Text("TuneDnsHint", browser && state.proxy ? English.T("DNS определяет внешний прокси") :
                zones.Count == 0 && dnsEdited && browser == windowsDns && Zones().Count != 0 ? English.T("В разделе DNS выбран другой режим") :
                zones.Count == 0 ? English.T("Правила останутся без изменений") :
                control.IsChecked != true ? English.T("Только профили подключения") :
                (zones.Count == dnsRows.Count ? English.T("Все категории") : English.T("Категории · ") + zones.Count + English.T(" из ") + dnsRows.Count) +
                "  ·  " + scope);
            control.ToolTip = English.T("В режиме «Авто» Волна сравнит системный DNS и провайдеров на адресах выбранных сервисов и контрольных сайтах каждой категории. Победитель должен пройти два раунда. ") +
                English.T("Изменить выбор можно на вкладке «DNS по категориям». Действующие правила сохранятся.");
        }

        private void DnsSelectionChanged()
        {
            if (syncingDns) return;
            dnsEdited = true;
            if (dnsUpdatePending) return;
            dnsUpdatePending = true;
            Window.Dispatcher.InvokeAsync(() =>
            {
                dnsUpdatePending = false;
                if (!closing && !disconnected) { RenderDns(); RenderTuneDns(); }
            }, System.Windows.Threading.DispatcherPriority.DataBind);
        }

        private void SyncDnsSelection()
        {
            // A trial plan may disappear on rollback. Only reflect committed
            // settings, and never replace the user's pending scope or choices.
            if (Busy || state.dns == null) return;
            if (!dnsScopeEdited) windowsDns = state.scope == "windows";
            if (dnsEdited) return;

            // Before the first edit Auto-tune can add categories whose boxes
            // still say "off". Apply sends a complete plan. Carry these rows
            // forward as Auto, including backup selection, without making
            // the next tuning run forget the rest of the catalog.
            syncingDns = true;
            try
            {
                foreach (var id in state.dns.Keys)
                    if (dnsRows.TryGetValue(id, out var row) && row.Server.SelectedValue as string == "off")
                        row.Server.SelectedValue = "auto";
            }
            finally { syncingDns = false; }
        }

        private void AutoAll()
        {
            foreach (var row in dnsRows.Values) row.Server.SelectedValue = "auto";
        }

        private void MakeDns()
        {
            windowsDns = state.scope == "windows" || (state.supported && String.IsNullOrEmpty(state.scope));
            var items = Get<StackPanel>("Zones");
            var options = DnsOptions();
            if (!dnsListener)
            {
                On("DnsTest", () =>
                {
                    previewNetwork = networkVersion;
                    previewWindows = windowsDns;
                    previewChoices = Zones();
                });
                On("DnsJump", () => Get<DockPanel>("DnsActions").BringIntoView());
                var grid = Get<UniformGrid>("PingGrid");
                grid.SizeChanged += (_, e) =>
                {
                    if (e.WidthChanged) grid.Columns = Math.Max(2, Math.Min(5, (int)(e.NewSize.Width / 218)));
                };
                dnsListener = true;
            }
            foreach (var category in state.categories)
            {
                var row = new DockPanel();
                var box = new ComboBox {
                    ItemsSource = options, IsSynchronizedWithCurrentItem = false,
                    ItemTemplate = (DataTemplate)Window.Resources["DnsChoiceTemplate"], SelectedValuePath = "Key",
                    SelectedValue = state.dns != null && state.dns.ContainsKey(category.id) ? state.dns[category.id].provider : "off",
                    Width = 220, VerticalAlignment = VerticalAlignment.Top, Margin = new Thickness(12,0,0,0)
                };
                TextSearch.SetTextPath(box, "Value");
                AutomationProperties.SetName(box, "DNS · " + category.name);
                DockPanel.SetDock(box, Dock.Right);
                row.Children.Add(box);
                var card = new DnsRow(category.id, box);
                row.Children.Add(card.Tile);
                var detail = new StackPanel { VerticalAlignment = VerticalAlignment.Center };
                var examples = new TextBlock { Text = category.examples, FontWeight = FontWeights.Normal, TextWrapping = TextWrapping.Wrap, FontSize = 13 };
                examples.SetResourceReference(TextBlock.ForegroundProperty, "Muted");
                var title = new StackPanel();
                title.Children.Add(new TextBlock { Text = category.name, FontWeight = FontWeights.SemiBold,
                    TextWrapping = TextWrapping.Wrap, FontSize = 15 });
                title.Children.Add(examples);
                var domains = new TextBlock { Text = String.Join(", ", category.domains), TextWrapping = TextWrapping.Wrap,
                    FontSize = 13, Margin = new Thickness(0,6,0,3) };
                domains.SetResourceReference(TextBlock.ForegroundProperty, "Muted");
                var expand = new Expander { Header = title, Content = domains, ToolTip = English.T("Показать домены"), BorderThickness = new Thickness(0) };
                expand.SetResourceReference(Control.ForegroundProperty, "Ink");
                AutomationProperties.SetName(expand, category.name);
                detail.Children.Add(expand);
                detail.Children.Add(card.Applied);
                detail.Children.Add(card.Preview);
                row.Children.Add(detail);
                var separator = new Border { BorderThickness = new Thickness(0,0,0,1), Padding = new Thickness(0,11,0,11), Child = row };
                separator.SetResourceReference(Border.BorderBrushProperty, "Line");
                items.Children.Add(separator);
                dnsRows.Add(category.id, card);
                box.SelectionChanged += (_, args) => DnsSelectionChanged();
            }
        }

        private string ProviderName(string id) =>
            id != null && providers.TryGetValue(id, out var name) ? name : English.T("Неизвестный DNS");

        private void ShowDnsAnswer(TextBlock line, string label, Answer result)
        {
            line.Visibility = result == null ? Visibility.Collapsed : Visibility.Visible;
            if (result == null) return;

            var key = (label, result.provider, result.backup, result.ms, result.passed, result.total, dark);
            if (key.Equals(line.Tag)) return;
            line.Tag = key;
            line.Inlines.Clear();
            line.Inlines.Add(label + "  ·  ");
            var primary = new Run(ProviderName(result.provider)) { FontWeight = FontWeights.SemiBold };
            primary.SetResourceReference(TextElement.ForegroundProperty, "Ink");
            line.Inlines.Add(primary);
            if (result.ms > 0) line.Inlines.Add("  ·  " + result.ms + English.T(" мс"));
            line.Inlines.Add("  ·  ");

            bool complete = result.total > 0 && result.passed == result.total;
            string count = result.passed + English.T(" из ") + result.total;
            var health = new Run(result.passed == 0 ? English.T("Нет ответа") : complete ? count : English.T("Частично · ") + count)
                { FontWeight = FontWeights.SemiBold };
            if (result.passed > 0 && !complete)
                health.Foreground = ColorBrush(dark ? "#FFD185" : "#935100");
            else
                health.SetResourceReference(TextElement.ForegroundProperty, complete ? "Good" : "Bad");
            line.Inlines.Add(health);
            if (!String.IsNullOrEmpty(result.backup))
                line.Inlines.Add(English.T("  ·  Резерв ") + ProviderName(result.backup));
        }

        private void RenderDnsDraft(Dictionary<string,string> zones, bool adminNeeded)
        {
            if (Busy)
            {
                if (observation == "dns") applyingDns = true;
                Show("DnsDraft", false);
                return;
            }

            // The core reports winning providers, not whether the user chose
            // Auto or picked that same provider manually. Keep the choices
            // until a successful replacement. Auto-tune can also add rows.
            if (state.dns == null || (applyingDns && !observationCancelled &&
                String.IsNullOrEmpty(error) && String.IsNullOrEmpty(state.error))) appliedChoices.Clear();
            applyingDns = false;
            if (state.dns != null)
                foreach (var id in state.dns.Keys)
                    if (!appliedChoices.ContainsKey(id))
                        appliedChoices[id] = zones.TryGetValue(id, out var selected) ? selected : "auto";

            bool removed = state.dns != null && state.dns.Keys.Any(id => !zones.ContainsKey(id));
            bool changed = removed || (state.dns != null && windowsDns != (state.scope == "windows")) ||
                zones.Any(pair => !appliedChoices.TryGetValue(pair.Key, out var choice) || choice != pair.Value);
            Show("DnsDraft", changed && (!adminNeeded || zones.Count == 0));
            if (!changed) return;
            Text("DnsPrompt", zones.Count == 0 ? English.T("DNS всё ещё включён. Чтобы снять все правила, нажмите «Отключить DNS Волны».") :
                removed ? English.T("Кнопка «Проверить и применить» снимет правила для исключённых категорий.") :
                String.Format(English.T("Выбрано {0} из {1}. Для изменения DNS нажмите «Проверить и применить»."), zones.Count, dnsRows.Count));
        }

        private void RenderDns()
        {
            SyncDnsSelection();
            var zones = Zones();
            Show("DnsDot", state.dns != null);
            Mark("DnsWindows", windowsDns);
            Mark("DnsBrowser", !windowsDns);
            bool adminNeeded = windowsDns && !state.supported;
            bool reopen = !windowsDns && state.scope == "browser";
            Show("ScopeHint", adminNeeded || reopen);
            Text("ScopeHint", adminNeeded ? English.T("Для Windows нужны права администратора.") :
                English.T("После смены категорий откройте браузер Волны заново."));
            RenderDnsDraft(zones, adminNeeded);
            bool UsesSmartDns(string id) => id != null && dnsChoices.TryGetValue(id, out var item) && item.Smart;
            Show("SmartDnsHint", zones.Values.Any(UsesSmartDns) || state.dns?.Values.Any(a => UsesSmartDns(a.provider)) == true);
            foreach (var row in dnsRows)
            {
                var card = row.Value;
                card.Paint(dark);
                card.Server.IsEnabled = !Busy;
                card.Server.ToolTip = (card.Server.SelectedItem as DnsChoice)?.Hint;
                Answer active = null, preview = null;
                state.dns?.TryGetValue(row.Key, out active);
                if (previewChoices != null && previewWindows == windowsDns && networkVersion == previewNetwork &&
                    observation != "dns-test" && zones.TryGetValue(row.Key, out var choice) &&
                    previewChoices.TryGetValue(row.Key, out var tested) && choice == tested)
                    state.preview?.TryGetValue(row.Key, out preview);
                ShowDnsAnswer(card.Applied, state.scope == "windows" ? English.T("В Windows") : English.T("В браузере"), active);
                ShowDnsAnswer(card.Preview, English.T("Проверка"), preview);
            }
            bool valid = !Busy && zones.Count != 0;
            Enable("DnsBrowser", !Busy);
            Enable("DnsWindows", !Busy);
            Show("DnsPort", windowsDns && state.supported);
            Enable("DnsPort", !Busy);
            Enable("AutoAll", !Busy);
            Enable("DnsTest", valid);
            Enable("DnsApply", valid && (!windowsDns || state.supported));
            Enable("DnsOff", !Busy && state.dns != null);
        }
    }
}
