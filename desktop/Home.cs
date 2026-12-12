using System;
using System.Collections.Generic;
using System.ComponentModel;
using System.Linq;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Input;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private string[] extras = Array.Empty<string>();
        private string homeKey;
        private bool forceTune;

        private void FitHome(double width, double height)
        {
            foreach (string tab in new[] { "Overview", "Profiles", "Dns", "Diagnostics" })
                Show(tab + "MenuLabel", width >= 900);
            bool compact = height < 720;
            Get<Grid>("WaveStage").Height = Get<Grid>("DialStage").Height = compact ? 174 : 208;
            Get<TextBlock>("Status").FontSize = compact ? 32 : 39;
            Get<Grid>("Rates").Margin = new Thickness(38, compact ? 14 : 23, 38, compact ? 14 : 21);
        }

        private void ToggleBase(string id)
        {
            if (id == "Ai" && Get<CheckBox>("Ai").IsChecked == true)
            {
                extras = extras.Except(SurveyAi).ToArray();
                RefreshExtraControls();
            }
            Choose(browser, Current?.id);
        }

        private void RefreshExtraControls()
        {
            var list = Get<StackPanel>("ProfileExtras");
            list.Children.Clear();
            foreach (string id in extras)
            {
                var item = new CheckBox { Content = ServiceLabel(id), IsChecked = true, MinHeight = 41 };
                AutomationProperties.SetName(item, ServiceLabel(id));
                item.Click += (_, e) =>
                {
                    extras = extras.Where(other => other != id).ToArray();
                    RefreshExtraControls();
                    Choose(browser, Current?.id);
                };
                list.Children.Add(item);
            }
        }

        private async void EditServices(bool run)
        {
            if (state == null || Busy || closing || disconnected) return;
            bool full = (Keyboard.Modifiers & ModifierKeys.Shift) != 0;
            var ids = ShowSurvey(Selected(), run);
            if (ids == null || Busy || closing || disconnected) return;
            SelectServices(ids);
            Choose(browser, Current.id);
            if (!run) { Navigate("Profiles"); return; }
            if (!browser && !state.supported)
            {
                if (state.active != null || state.dns != null || state.autoManaged) return;
                // Pass only fixed flags across UAC. Do not lose manual DNS
                // exclusions when the next process recreates its controls.
                if (dnsEdited || lastSurvey == null || !StoreSurvey(lastSurvey))
                {
                    error = English.T("Откройте Волну от имени администратора и повторите выбор.");
                    Render();
                    return;
                }
                try
                {
                    if (RequestAdmin("--elevated-tune" + (full ? " --full" : "") +
                        (Get<CheckBox>("TuneDns").IsChecked == true ? "" : " --no-dns")))
                    {
                        preparingElevation = true;
                        Window.Close();
                    }
                }
                catch (Win32Exception ex)
                {
                    error = ex.NativeErrorCode == 1223 ? English.T("Перезапуск отменён.") : ex.Message;
                    Render();
                }
                return;
            }
            forceTune = full;
            try { await Exchange("tune"); }
            finally { forceTune = false; }
        }

        private void ResumeRequestedTune()
        {
            string[] args = Environment.GetCommandLineArgs().Skip(1).ToArray();
            if (args.FirstOrDefault() != "--elevated-tune" || !state.supported || !IsElevated() ||
                lastSurvey == null || state.active != null || state.dns != null || Busy || updated) return;
            SelectServices(lastSurvey.Services());
            Get<CheckBox>("TuneDns").IsChecked = !args.Contains("--no-dns");
            Choose(false, state.Initial.profile);
            forceTune = args.Contains("--full");
            _ = Exchange("tune");
        }

        private static TextBlock Cell(string text, string color, double size = 14, bool strong = false)
        {
            var cell = new TextBlock { Text = text, FontSize = size, VerticalAlignment = VerticalAlignment.Center,
                FontWeight = strong ? FontWeights.SemiBold : FontWeights.Normal, TextTrimming = TextTrimming.CharacterEllipsis };
            cell.SetResourceReference(TextBlock.ForegroundProperty, color);
            return cell;
        }

        private string LiveRoute(string id)
        {
            var live = state.active;
            if (live == null || !live.services.Contains(id)) return English.T("Напрямую");
            if (id == "ai" && live.routes != null && MixedAi(live)) return English.T("По сайтам");
            string profile = live.routes != null && live.routes.TryGetValue(id, out var route) ? route : live.profile;
            return profile == "direct" ? English.T("Напрямую") : NameOf(profile);
        }

        private string LiveDns(string id)
        {
            if (id.StartsWith("site:", StringComparison.Ordinal)) return English.T("По умолчанию");
            string group = SurveyAi.Contains(id) || id == "ai" ? "ai" : id == "youtube" ? "video" :
                id == "discord" || id == "telegram" ? "chat" :
                id == "steam" || id == "epic" || id == "gog" ? "games" : "dev";
            if (state.dns != null && state.dns.TryGetValue(group, out var answer))
                return ProviderName(answer.provider);
            if (state.active?.services.Contains(id) == true)
            {
                var active = state.active;
                if (id == "ai" && active.routes != null && MixedAi(active) && active.routes.Any(pair =>
                    (pair.Key == "ai" || pair.Key.StartsWith("ai-")) && pair.Value == "secure")) return English.T("По сайтам");
                if (active.profile == "secure" || (active.routes != null &&
                    active.routes.TryGetValue(id, out var route) && route == "secure")) return "Google";
            }
            return English.T("По умолчанию");
        }

        private static string CheckKind(Result row)
        {
            switch (row.kind)
            {
                case "gateway": return "WebSocket";
                case "tls": return "TLS";
                case "player": return English.T("Плеер");
                case "image": return English.T("Изображение");
                default: return "HTTPS";
            }
        }

        private Expander ServiceRow(string id, Result[] rows, bool diagnostic)
        {
            var header = new Grid { MinHeight = diagnostic ? 47 : 54, Margin = new Thickness(4,0,9,0) };
            int AddColumn(GridLength length)
            {
                header.ColumnDefinitions.Add(new ColumnDefinition { Width = length });
                return header.ColumnDefinitions.Count - 1;
            }
            void Place(FrameworkElement element, GridLength width)
            {
                Grid.SetColumn(element, AddColumn(width));
                header.Children.Add(element);
            }
            var icon = ServiceIcon(id, 25);
            icon.HorizontalAlignment = HorizontalAlignment.Left;
            icon.VerticalAlignment = VerticalAlignment.Center;
            Place(icon, new GridLength(40));
            var name = Cell(ServiceLabel(id), "Ink", 15, true);
            name.ToolTip = ServiceLabel(id);
            Place(name, new GridLength(1.2, GridUnitType.Star));
            var route = Cell(LiveRoute(id), "Muted");
            route.ToolTip = id == "ai" ? AiDetails(state.active) ?? route.Text : route.Text;
            Place(route, new GridLength(1.1, GridUnitType.Star));
            var dns = Cell("DNS · " + LiveDns(id), "Muted", 12);
            dns.ToolTip = dns.Text;
            Place(dns, new GridLength(1.1, GridUnitType.Star));
            bool measured = rows.Length > 0;
            var times = rows.Where(r => r.ok).Select(r => r.ms).OrderBy(ms => ms).ToArray();
            bool all = measured && times.Length == rows.Length;
            bool refusal = measured && rows.Any(r => !r.ok && r.problem == "region");
            string color = !measured ? "Muted" : all ? "Good" : refusal || times.Length != 0 ? "Accent" : "Bad";
            var latency = Cell(times.Length == 0 ? "—" : times[times.Length / 2] + English.T(" мс"), "Ink", 14, true);
            latency.TextAlignment = TextAlignment.Right;
            Place(latency, new GridLength(83));
            string result = !measured ? English.T("Нет замера") : all ? English.T("Доступно") :
                refusal ? English.T("Регион") : times.Length == 0 ? English.T("Нет связи") : times.Length + "/" + rows.Length;
            var badge = Cell(result, color, 13, true);
            badge.HorizontalAlignment = HorizontalAlignment.Right;
            badge.ToolTip = measured ? times.Length + English.T(" из ") + rows.Length + "  ·  " + checkedAt : null;
            Place(badge, new GridLength(104));

            var body = new StackPanel { Margin = new Thickness(44,0,24,12) };
            if (id == "ai" && AiDetails(state.active) is string routes)
                body.Children.Add(Cell(routes, "Muted", 13));
            if (measured)
                foreach (var row in rows) body.Children.Add(ResultRow(CheckKind(row) + "   ·   " + row.host, row));
            else
                foreach (string host in HostsFor(id)) body.Children.Add(ResultRow(host, null, 33));
            var note = Cell(id == "discord" ? English.T("Голос и видео проверяются в звонке Discord.") :
                id == "youtube" ? English.T("Для проверки воспроизведения запустите видео.") :
                English.T("Замер не проверяет вход в аккаунт и функции приложения."), "Muted", 13);
            note.Margin = new Thickness(0,9,0,0);
            note.TextWrapping = TextWrapping.Wrap;
            body.Children.Add(note);
            var rowControl = new Expander { Header = header, Content = body, Tag = id, BorderThickness = new Thickness(0,0,0,1) };
            rowControl.SetResourceReference(Control.BorderBrushProperty, "Line");
            AutomationProperties.SetName(rowControl, ServiceLabel(id) + " · " + result);
            return rowControl;
        }

        private void RenderHome()
        {
            var selected = Selected();
            var report = ResultsVisible(selected) ? lastCheck : null;
            var ids = state.active?.services ?? (state.autoManaged ? state.autoServices : null) ?? selected;
            var key = json.Serialize(new { ids, state.active, state.dns, report, checkedAt, English.Enabled, state.memoryHit });
            if (homeKey == key) return;
            homeKey = key;
            Text("Latency", report?.passed > 0 ? report.medianMs + English.T(" мс") : "—");
            Text("OverviewCount", report == null ? ids.Length.ToString() :
                checkedAt + (state.memoryHit ? English.T("  ·  Сохранённый профиль проверен") : ""));
            foreach (string panel in new[] { "HomeRows", "DetailServices" })
            {
                var list = Get<StackPanel>(panel);
                var expanded = list.Children.OfType<Expander>().Where(c => c.IsExpanded).Select(c => c.Tag).ToList();
                var focused = list.Children.OfType<Expander>().FirstOrDefault(c => c.IsKeyboardFocusWithin)?.Tag;
                list.Children.Clear();
                foreach (string id in ids)
                {
                    var items = report?.results.Where(r => r.service == id).ToArray() ?? Array.Empty<Result>();
                    var row = ServiceRow(id, items, panel == "DetailServices");
                    row.IsExpanded = expanded.Contains(id);
                    list.Children.Add(row);
                    if (Equals(focused, id)) row.MoveFocus(new TraversalRequest(FocusNavigationDirection.First));
                }
            }
        }
    }
}
