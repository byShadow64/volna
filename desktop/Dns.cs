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
        private bool windowsDns;
        private readonly Dictionary<string, ComboBox> servers = new Dictionary<string, ComboBox>();
        private readonly Dictionary<string, TextBlock> answers = new Dictionary<string, TextBlock>();
        private static readonly Dictionary<string, string> providers = new Dictionary<string, string> {
            ["off"] = "Не менять", ["auto"] = "Авто", ["google"] = "Google",
            ["cloudflare"] = "Cloudflare", ["quad9"] = "Quad9",
            ["adguard"] = "AdGuard", ["mullvad"] = "Mullvad", ["controld"] = "Control D"
        };

        private void SetScope(bool windows)
        {
            windowsDns = windows;
            RenderDns();
        }

        // Depending on the WPF host, SelectionChanged can fire before
        // SelectedValue is committed. Read the actual items and coalesce a
        // batch of changes (such as AutoAll) before updating the buttons.
        private bool dnsUpdatePending;

        private Dictionary<string,string> Zones()
        {
            var zones = new Dictionary<string,string>();
            foreach (var row in servers)
                if (row.Value.SelectedItem is KeyValuePair<string,string> option && option.Key != "off")
                    zones.Add(row.Key, option.Key);
            return zones;
        }

        private void DnsSelectionChanged(object sender, SelectionChangedEventArgs args)
        {
            if (dnsUpdatePending) return;
            dnsUpdatePending = true;
            Window.Dispatcher.InvokeAsync(() =>
            {
                dnsUpdatePending = false;
                if (!closing && !disconnected) RenderDns();
            }, System.Windows.Threading.DispatcherPriority.DataBind);
        }

        private void AutoAll()
        {
            foreach (var box in servers.Values) box.SelectedValue = "auto";
        }

        private void MakeDns()
        {
            windowsDns = state.scope == "windows" || (state.supported && String.IsNullOrEmpty(state.scope));
            var items = Get<StackPanel>("Zones");
            string[] icons = {
                "M10 3 Q11,11 19 13 Q11 14 10 22 Q8 14 1 13 Q9 11 10 3 Z M19 2 V8 M16 5 H22",
                "M6 4 V20 L20 12 Z",
                "M3 4 H21 V17 H11 L5 21 V17 H3 Z M8 10 H16",
                "M8 6 L2 12 8 18 M16 6 L22 12 16 18 M14 3 L10 21",
                "M2 12 H7 L10 3 14 21 17 12 H22"
            };
            foreach (var category in state.categories)
            {
                var row = new DockPanel();
                var box = new ComboBox {
                    ItemsSource = providers.ToList(), DisplayMemberPath = "Value", SelectedValuePath = "Key",
                    SelectedValue = state.dns != null && state.dns.ContainsKey(category.id) ? state.dns[category.id].provider : "off",
                    Width = 172, VerticalAlignment = VerticalAlignment.Center, Margin = new Thickness(12,0,0,0)
                };
                AutomationProperties.SetName(box, "DNS · " + category.name);
                DockPanel.SetDock(box, Dock.Right);
                row.Children.Add(box);
                var icon = new Path { Style = (Style)Window.FindResource("Icon"), Margin = new Thickness(0),
                    HorizontalAlignment = HorizontalAlignment.Center, Data = Geometry.Parse(icons[servers.Count % icons.Length]) };
                icon.SetResourceReference(Shape.StrokeProperty, "Accent");
                var tile = new Border { Width = 39, Height = 39, CornerRadius = new CornerRadius(10), Child = icon, Margin = new Thickness(0,0,14,0) };
                tile.SetResourceReference(Border.BackgroundProperty, "Tint");
                row.Children.Add(tile);
                var detail = new StackPanel();
                var examples = new TextBlock { Text = category.examples, FontWeight = FontWeights.Normal, TextWrapping = TextWrapping.Wrap, FontSize = 13 };
                examples.SetResourceReference(TextBlock.ForegroundProperty, "Muted");
                var title = new StackPanel();
                title.Children.Add(new TextBlock { Text = category.name, FontWeight = FontWeights.SemiBold, FontSize = 15 });
                title.Children.Add(examples);
                var domains = new TextBlock { Text = String.Join(", ", category.domains), TextWrapping = TextWrapping.Wrap,
                    FontSize = 13, Margin = new Thickness(26,5,0,4) };
                domains.SetResourceReference(TextBlock.ForegroundProperty, "Muted");
                var expand = new Expander { Header = title, Content = domains, ToolTip = "Показать домены", BorderThickness = new Thickness(0) };
                expand.SetResourceReference(Control.ForegroundProperty, "Ink");
                AutomationProperties.SetName(expand, category.name);
                detail.Children.Add(expand);
                var info = new TextBlock { TextWrapping = TextWrapping.Wrap, Margin = new Thickness(26,4,0,0), FontSize = 13 };
                info.SetResourceReference(TextBlock.ForegroundProperty, "Good");
                detail.Children.Add(info);
                row.Children.Add(detail);
                var separator = new Border { BorderThickness = new Thickness(0,0,0,1), Padding = new Thickness(0,11,0,11), Child = row };
                separator.SetResourceReference(Border.BorderBrushProperty, "Line");
                items.Children.Add(separator);
                servers.Add(category.id, box);
                answers.Add(category.id, info);
                box.SelectionChanged += DnsSelectionChanged;
            }
        }

        private static string AnswerText(Answer result) =>
            providers[result.provider] + " · " + result.ms + " мс · " + result.passed + "/" + result.total +
            (String.IsNullOrEmpty(result.backup) ? "" : " · резерв " + providers[result.backup]);

        private void RenderDns()
        {
            Show("DnsDot", state.dns != null);
            Mark("DnsWindows", windowsDns);
            Mark("DnsBrowser", !windowsDns);
            Text("ScopeHint", windowsDns ? state.supported ?
                "Временные правила Windows действуют до выхода из Волны. Приложения со своим DNS могут их игнорировать." :
                "Для всей Windows запустите Volna.exe от имени администратора." :
                "После смены категорий закройте все отдельные окна браузера Волны и откройте их заново.");
            foreach (var row in servers)
            {
                var messages = new List<string>();
                if (state.dns != null && state.dns.TryGetValue(row.Key, out var answer))
                    messages.Add((state.scope == "windows" ? "Windows · " : "Браузер · ") + AnswerText(answer));
                if (state.preview != null && state.preview.TryGetValue(row.Key, out var preview))
                    messages.Add("Проверка · " + AnswerText(preview));
                answers[row.Key].Text = String.Join(Environment.NewLine, messages);
                answers[row.Key].Visibility = messages.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
                row.Value.IsEnabled = !Busy;
            }
            bool valid = !Busy && Zones().Count != 0;
            Enable("DnsBrowser", !Busy);
            Enable("DnsWindows", !Busy);
            Enable("AutoAll", !Busy);
            Enable("DnsTest", valid);
            Enable("DnsApply", valid && (!windowsDns || state.supported));
            Enable("DnsOff", !Busy && state.dns != null);
        }
    }
}
