using Microsoft.Win32;
using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Text;
using System.Windows;
using System.Windows.Controls;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private string reportKey;
        // The base route also covers every site without an override.
        private static readonly (string Key, string Name, string Host)[] AiSites = {
            ("ai", "ChatGPT", "chatgpt.com"),
            ("ai-claude", "Claude", "claude.ai"),
            ("ai-gemini", "Gemini", "gemini.google.com"),
            ("ai-studio", "Google AI Studio", "aistudio.google.com"),
            ("ai-perplexity", "Perplexity", "www.perplexity.ai")
        };
        private static readonly Dictionary<string,string[]> endpoints = new Dictionary<string,string[]> {
            ["youtube"] = new [] { "www.youtube.com", "i.ytimg.com" },
            ["discord"] = new [] { "discord.com", "cdn.discordapp.com" },
            ["ai"] = AiSites.Select(site => site.Host).ToArray(),
            ["telegram"] = new[] { "web.telegram.org" }, ["github"] = new[] { "github.com" },
            ["gitlab"] = new[] { "gitlab.com" }, ["npm"] = new[] { "registry.npmjs.org" },
            ["pypi"] = new[] { "pypi.org" }, ["cursor"] = new[] { "cursor.com" },
            ["copilot"] = new[] { "api.githubcopilot.com" }, ["steam"] = new[] { "store.steampowered.com" },
            ["epic"] = new[] { "store.epicgames.com" }, ["gog"] = new[] { "www.gog.com" }
        };

        private static IEnumerable<string> HostsFor(string id)
        {
            if (endpoints.TryGetValue(id, out var hosts)) return hosts;
            int ai = Array.IndexOf(SurveyAi, id);
            if (ai >= 0) return new[] { AiSites[ai].Host };
            return id.StartsWith("site:", StringComparison.Ordinal) ? new[] { id.Substring(5) } : Array.Empty<string>();
        }

        // A live check follows the running profile while the user edits a
        // draft. Other results only describe the selection that was tested.
        private bool ResultsVisible(string[] selected) => !networkChanged && !interruptedComparison &&
            (((state.active != null || state.autoManaged) && lastCheck?.profile == (state.active?.profile ?? "direct")) ||
             state.tested == null || new HashSet<string>(state.tested).SetEquals(selected));

        // Preserve expanded rows, keyboard focus and scroll position across polls.
        private void Reports()
        {
            // Stale measurements remain exportable with their network flag.
            // Keep them out of the live counters, rows and recommendations.
            var selected = Selected();
            var set = ResultsVisible(selected) ? state.measurements ?? Array.Empty<Report>() : Array.Empty<Report>();
            var key = json.Serialize(new { set, selected, state.reference, state.best, state.busy, state.plan, networkChanged, outdatedReference });
            Enable("Recommend", !Busy && !networkChanged && !interruptedComparison);
            if (reportKey == key) return;
            reportKey = key;
            var rows = Get<StackPanel>("Results");
            var expanded = rows.Children.OfType<Expander>().Where(row => row.IsExpanded).Select(row => row.Tag).ToList();
            rows.Children.Clear();
            var hosts = set.Length > 0 ? set[0].results.Select(r => r.host).ToArray() :
                selected.SelectMany(HostsFor).ToArray();
            var baseline = state.reference;
            Show("Baseline", baseline != null);
            if (baseline != null)
                Text("Baseline", outdatedReference ? English.T("Контрольный замер выполнен до смены сети") : baseline.results.Select(r => r.host).SequenceEqual(hosts) ?
                    English.T("Контрольный замер   ·   ") + Score(baseline) : English.T("Контрольный замер выполнен для других сервисов"));
            bool compare = set.Length > 1 || state.busy == "compare" || state.busy == "tune";
            Show("Metrics", !compare);
            Show("Caption", set.Length > 0);
            Get<Border>("Metrics").ToolTip = English.T("Доступность узлов. Видео и голосовая связь проверяются отдельно.");
            Show("Recommend", false);
            if (!compare)
            {
                var m = set.FirstOrDefault();
                Coverage(m);
                Text("Passed", (m == null ? "—" : m.passed.ToString()) + English.T(" из ") + hosts.Length);
                Text("Median", m?.passed > 0 ? m.medianMs + English.T(" мс") : English.T("— мс"));
                // Fit all nine sites while leaving room for wrapped statuses.
                double height = hosts.Length >= 9 ? 30 : hosts.Length >= 7 ? 36 : 50;
                if (m == null)
                    foreach (string host in hosts) rows.Children.Add(ResultRow(host, null, height));
                else
                    foreach (var r in m.results) rows.Children.Add(ResultRow(r.host, r, height));
                Text("Caption", m == null ? "" :
                    English.T("Последняя проверка   ·   ") + NameOf(m.profile));
                return;
            }
            foreach (var report in set)
            {
                var details = new StackPanel();
                foreach (var r in report.results) details.Children.Add(ResultRow(r.host, r));
                // Keep latency and unit together even if the profile name wraps.
                var summary = new DockPanel();
                var score = new TextBlock { Text = Score(report), VerticalAlignment = VerticalAlignment.Center,
                    FontWeight = FontWeights.SemiBold, Margin = new Thickness(8,0,0,0) };
                DockPanel.SetDock(score, Dock.Right);
                var title = new TextBlock { Text = NameOf(report.profile), FontWeight = FontWeights.SemiBold,
                    TextWrapping = TextWrapping.Wrap, VerticalAlignment = VerticalAlignment.Center };
                foreach (var item in new[] { score, title })
                {
                    item.SetResourceReference(TextBlock.ForegroundProperty, report.profile == state.best ? "Good" : "Ink");
                    summary.Children.Add(item);
                }
                var expander = new Expander { Header = summary, Content = details, Tag = report.profile,
                    IsExpanded = expanded.Contains(report.profile), Padding = new Thickness(0,8,0,8),
                    BorderThickness = new Thickness(0,0,0,1), HorizontalContentAlignment = HorizontalAlignment.Stretch };
                expander.SetResourceReference(Control.BorderBrushProperty, "Line");
                expander.SetResourceReference(Control.ForegroundProperty, "Ink");
                rows.Children.Add(expander);
            }
            if (networkChanged) return;
            if (Smart(state.best) && state.plan != null)
            {
                var summary = new List<string> { Describe(state.plan) };
                var before = set.FirstOrDefault(m => m.profile == "verify-direct");
                var after = set.FirstOrDefault(m => m.profile == state.best);
                if (before != null && after != null)
                    foreach (var id in state.plan.services)
                        summary.Add(Label(id) + "    " + ServiceScore(before,id) + "  →  " + ServiceScore(after,id));
                Text("Caption", String.Join(Environment.NewLine, summary));
            }
            else
            {
                string best = state.best;
                Text("Caption", String.IsNullOrEmpty(best) || (best == "none" && RegionalFailures(set).Any()) ?
                    English.T("Раскройте строку для просмотра ответов и времени каждого адреса.") :
                    best == "none" ? English.T("Нет стабильного ответа. Проверьте подключение и DNS.") :
                    best == "direct" ? English.T("Профили не дали устойчивого преимущества.") :
                    English.T("Рекомендуем профиль «") + NameOf(best) + English.T("»."));
                Show("Recommend", !Smart(best) && state.Native.Concat(state.System).Any(c => c.id == best));
            }
        }

        private string Score(Report m) => m.passed + English.T(" из ") + m.total + (m.passed > 0 ? "  ·  " + m.medianMs + English.T(" мс") : "");

        private string ServiceScore(Report m, string id)
        {
            var rows = m.results.Where(r => r.service == id).ToList();
            var successful = rows.Where(r => r.ok).ToList();
            return rows.Sum(r => r.successes) + "/" + rows.Sum(r => r.attempts) +
                (successful.Count == 0 ? "" : " · " + Math.Round(successful.Average(r => r.ms)) + English.T(" мс"));
        }

        private Border ResultRow(string host, Result r, double minHeight = 42)
        {
            bool region = r?.problem == "region" && !r.ok;
            var panel = new DockPanel { MinHeight = minHeight, ToolTip = region ? NextStep("region") : r?.detail };
            if (r?.attempts > 1)
            {
                // Give the second line the full width under both the host
                // and status, including when a timeout is four digits long.
                var detail = new TextBlock { FontSize = 12, TextWrapping = TextWrapping.Wrap, Margin = new Thickness(29,0,0,3),
                    Text = r.successes + English.T(" из ") + r.attempts +
                    English.T(" успешно") + (r.tailMs > 0 ? English.T(" · до ") + r.tailMs + English.T(" мс") : "") };
                DockPanel.SetDock(detail, Dock.Bottom);
                detail.SetResourceReference(TextBlock.ForegroundProperty, "Muted");
                panel.Children.Add(detail);
            }
            string color = r == null ? "Muted" : r.ok ? "Good" : region ? "Accent" : "Bad";
            var symbol = new TextBlock { Text = r == null ? "–" : r.ok ? "✓" : region ? "i" : "×", HorizontalAlignment = HorizontalAlignment.Center,
                VerticalAlignment = VerticalAlignment.Center, FontWeight = FontWeights.SemiBold };
            symbol.SetResourceReference(TextBlock.ForegroundProperty, color);
            var mark = new Border { CornerRadius = new CornerRadius(10), Width = 20, Height = 20,
                Child = symbol, Margin = new Thickness(0,0,9,0) };
            mark.SetResourceReference(Border.BackgroundProperty, "Soft");
            panel.Children.Add(mark);
            string label = r == null ? "—" : r.ok ? r.ms + English.T(" мс") : ShortProblem(r);
            var result = new TextBlock { Text = label, FontSize = 13, MaxWidth = 115, TextWrapping = TextWrapping.Wrap, Margin = new Thickness(8,0,0,0),
                VerticalAlignment = VerticalAlignment.Center, TextAlignment = TextAlignment.Right };
            DockPanel.SetDock(result, Dock.Right);
            result.SetResourceReference(TextBlock.ForegroundProperty, color);
            panel.Children.Add(result);
            // An Expander can supply the system text brush instead of the window palette.
            var address = new TextBlock { Text = host, TextWrapping = TextWrapping.Wrap, VerticalAlignment = VerticalAlignment.Center };
            address.SetResourceReference(TextBlock.ForegroundProperty, "Ink");
            panel.Children.Add(address);
            var row = new Border { Child = panel, BorderThickness = new Thickness(0,0,0,1) };
            if (r != null && motion)
                row.Loaded += (s,e) => Enter(row);
            row.SetResourceReference(Border.BorderBrushProperty, "Line");
            return row;
        }

        private void ApplyRecommended()
        {
            if (SyncNetwork()) Render();
            if (Busy || networkChanged || interruptedComparison || state.tested == null || !new HashSet<string>(state.tested).SetEquals(Selected()) ||
                !state.Native.Concat(state.System).Any(c => c.id == state.best)) return;
            Choose(IsBrowser(state.best), state.best);
            _ = Exchange("start");
        }

        private object ReportPayload() => new {
            state.version, state.engine, state.tested, state.measurements, state.best, state.reference,
            state.plan, state.dns, state.scope, state.preview, state.pings,
            previewOutdated = state.preview != null && previewNetwork != networkVersion,
            pingsOutdated = state.pings?.Length > 0 && pingNetwork != networkVersion,
            networkChanged, outdatedReference, interruptedComparison
        };

        private void SaveReport()
        {
            if (SyncNetwork()) Render();
            var report = ReportPayload();
            var dialog = new SaveFileDialog { Filter = "JSON (*.json)|*.json", DefaultExt = ".json",
                FileName = "volna-report.json", Title = English.T("Сохранить отчёт") };
            if (dialog.ShowDialog(Window) != true) return;
            try { File.WriteAllText(dialog.FileName, json.Serialize(report), new UTF8Encoding(false)); }
            catch (Exception ex) when (ex is IOException || ex is UnauthorizedAccessException)
            {
                MessageBox.Show(Window, ex.Message, English.T("Не удалось сохранить отчёт"), MessageBoxButton.OK, MessageBoxImage.Warning);
            }
        }
    }
}
