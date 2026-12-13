using System;
using System.Collections.Generic;
using System.Linq;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Controls.Primitives;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private bool detailedCheck, qualityOpen, updatingQuality;
        private string qualityListKey, qualityViewKey;
        private readonly QualityHistory qualityHistory = new QualityHistory();
        // A private note about a real call, separate from the UDP sample,
        // network reports, saved settings and automatic profile selection.
        private bool? discordCallWorked;
        private string discordCallConnection;

        private void InitializeQuality()
        {
            On("ServiceList", () => ShowQuality(false));
            On("ServiceQuality", () => ShowQuality(true));
            On("DetailedCheck", async () =>
            {
                if (!qualityOpen || state == null || Busy || MediaBusy || detailedCheck) return;
                detailedCheck = true;
                try { await Exchange("check"); }
                finally { detailedCheck = false; }
            });
            On("PlaybackCheck", () => { if (!Busy && !MediaBusy) StartPlaybackCheck(); });
            On("CallCheck", () => { if (!Busy && !MediaBusy) StartCallCheck(); });
            On("CancelMedia", () => CancelMediaTests());
            On("DiscordWorks", () => MarkDiscordCall(true));
            On("DiscordIssues", () => MarkDiscordCall(false));
            On("DiscordReset", () => MarkDiscordCall(null));
            Get<ComboBox>("QualityService").SelectionChanged += (_, e) => RenderQuality();
        }

        private void MarkDiscordCall(bool? worked)
        {
            if (state == null || closing || disconnected || Busy || networkChanged ||
                VolatileNetwork != networkVersion || !qualityOpen || page != "Diagnostics" ||
                (Get<ComboBox>("QualityService").SelectedItem as Choice)?.id != "discord") return;
            discordCallWorked = worked;
            discordCallConnection = worked.HasValue ? QualityIdentity() : null;
            RenderQuality();
        }

        private void RenderDiscordCall(string id)
        {
            Show("DiscordFeedback", id == "discord");
            if (id != "discord") return;
            Enable("DiscordFeedback", !Busy && !networkChanged && VolatileNetwork == networkVersion);
            Enable("DiscordReset", discordCallWorked.HasValue);
            Mark("DiscordWorks", discordCallWorked == true);
            Mark("DiscordIssues", discordCallWorked == false);
            Text("DiscordCallMark", English.T(discordCallWorked == true ? "Ваша отметка · Работает" :
                discordCallWorked == false ? "Ваша отметка · Есть сбои" : "Отметьте результат после звонка."));
        }

        private void ShowQuality(bool open)
        {
            qualityOpen = open;
            Mark("ServiceList", !open);
            Mark("ServiceQuality", open);
            Show("DetailServices", !open);
            Show("QualityPanel", open);
            if (!open) return;
            RenderQuality();
            var panel = Get<StackPanel>("QualityPanel");
            Enter(panel);
            panel.Dispatcher.InvokeAsync(() => {
                if (!panel.IsVisible || closing) return;
                // Keep the tabs and action buttons together. Scrolling only
                // the result rows into view can leave a sliced chart heading.
                var scroll = Get<ScrollViewer>("Scroll");
                var card = Get<Border>("DiagnosticServices");
                var y = card.TranslatePoint(new Point(), scroll).Y;
                if (y < 0 || y + card.ActualHeight + 10 > scroll.ViewportHeight)
                    scroll.ScrollToVerticalOffset(Math.Max(0, scroll.VerticalOffset + y - 10));
            }, System.Windows.Threading.DispatcherPriority.Loaded);
        }

        // Reports keep the combined AI group so an update never rewrites a
        // saved profile. Split only the display, using the catalog ownership
        // rules for the website as well as the app and authentication hosts.
        private static string QualityOwner(Result row)
        {
            if (row.service != "ai") return row.service;
            return SurveyCatalog.FirstOrDefault(entry => SurveyAi.Contains(entry.Id) &&
                entry.Domains.Any(domain => row.host == domain || row.host.EndsWith("." + domain, StringComparison.Ordinal)))?.Id ?? "ai";
        }

        private string QualityIdentity() => json.Serialize(new {
            networkVersion, state.active, state.scope,
            dns = state.dns?.OrderBy(d => d.Key).Select(d => new { d.Key, d.Value.provider, d.Value.backup }).ToArray()
        });

        private void RecordQuality()
        {
            if (networkChanged || interruptedComparison || lastCheck?.results == null) return;
            qualityHistory.Add(QualityIdentity(), checkedAt, lastCheck.results.GroupBy(QualityOwner));
            qualityViewKey = null;
        }

        private string SelectQualityService()
        {
            var service = Get<ComboBox>("QualityService");
            var ids = state.active?.services ?? (state.autoManaged ? state.autoServices : null) ?? Selected();
            var key = json.Serialize(new { ids, English.Enabled });
            if (key != qualityListKey)
            {
                var old = (service.SelectedItem as Choice)?.id;
                var choices = ids.SelectMany(id => id == "ai" ? SurveyAi : new[] { id })
                    .Distinct().Select(id => new Choice { id = id, name = ServiceLabel(id) }).ToArray();
                service.ItemsSource = choices;
                service.SelectedItem = choices.FirstOrDefault(x => x.id == old) ?? choices.FirstOrDefault();
                qualityListKey = key;
            }
            return (service.SelectedItem as Choice)?.id;
        }

        private static string QualityTime(int ms) => ms > 0 ? ms + English.T(" мс") : "—";

        private void RenderQuality()
        {
            if (updatingQuality || closing || disconnected || state == null) return;
            // Invalidate even while the panel is hidden. Returning to the
            // previous route later must not revive an earlier call rating.
            if (discordCallWorked.HasValue && (networkChanged || VolatileNetwork != networkVersion ||
                observation == "start" || observation == "stop" || observation == "tune" ||
                observation == "compare" || observation == "dns" || observation == "dns-off" ||
                discordCallConnection != QualityIdentity()))
            {
                discordCallWorked = null;
                discordCallConnection = null;
            }
            if (!qualityOpen || page != "Diagnostics") return;
            updatingQuality = true;
            try
            {
                var id = SelectQualityService();
                var valid = id != null;
                Show("QualityHeader", valid);
                Show("CancelMedia", MediaBusy);
                Show("DetailedCheck", !MediaBusy);
                Enable("QualityService", !MediaBusy && valid);
                Enable("DetailedCheck", !Busy && !MediaBusy && valid && Selected().Length > 0);
                Enable("PlaybackCheck", !Busy && !MediaBusy && id == "youtube");
                Enable("CallCheck", !Busy && !MediaBusy && valid);
                Show("QualityPlayback", id == "youtube");
                Show("QualityCall", valid);
                RenderDiscordCall(id);

                string call = valid ? CallStatus() : null;
                if (String.IsNullOrEmpty(call)) call = English.T("Качество связи по UDP до Cloudflare ещё не проверено.");
                Text("QualityCallResult", call);
                string playback = id == "youtube" ? PlaybackStatus() : null;
                Text("QualityVideoResult", String.IsNullOrEmpty(playback)
                    ? English.T("Видео ещё не проверено. Тестовый ролик YouTube откроется в браузере.") : playback);

                var report = valid && ResultsVisible(Selected()) ? lastCheck : null;
                var rows = report?.results?.Where(r => QualityOwner(r) == id).ToArray() ?? Array.Empty<Result>();
                var identity = QualityIdentity();
                var key = json.Serialize(new { id, identity, checkedAt, rows, English.Enabled, networkChanged, state.busy });
                if (key == qualityViewKey) return;
                qualityViewKey = key;
                Get<Border>("QualityIcon").Child = valid ? ServiceIcon(id, 25) : null;
                var stages = Get<StackPanel>("QualityStages");
                stages.Children.Clear();
                Text("QualityWhen", rows.Length == 0 ? "" : checkedAt);
                Show("QualityStats", rows.Length != 0);
                foreach (var row in rows) stages.Children.Add(QualityStage(row));
                var sample = new QualitySample(checkedAt, rows);
                Text("QualityCount", sample.Successful + " / " + sample.Attempts);
                Text("QualityMedian", QualityTime(sample.Median));
                Text("QualityMax", QualityTime(sample.Maximum));
                DrawQualityStrip(rows.Length == 0 ? Array.Empty<QualitySample>() : qualityHistory.Series(identity, id));
                var notice = QualityAdvice(id, rows);
                Text("QualityNotice", notice);
                Show("QualityNotice", !String.IsNullOrEmpty(notice));
            }
            finally { updatingQuality = false; }
        }

        private string QualityAdvice(string id, Result[] rows)
        {
            if (id == null) return English.T("Выберите хотя бы один сервис.");
            if (state.busy == "check") return English.T("Проверка сервисов…");
            if (networkChanged) return English.T("Сеть изменилась. Повторите проверку.");
            if (rows.Length == 0) return English.T("Для подробной проверки нажмите «Проверить сервисы».");
            var problem = rows.FirstOrDefault(r => !r.ok && r.problem == "region") ?? rows.FirstOrDefault(r => !r.ok);
            if (problem != null) return NextStep(problem.problem);
            if (rows.Any(r => r.successes < r.attempts))
                return English.T("Часть запросов завершилась с ошибкой. Повторите проверку.");
            if (rows.Any(r => r.kind == "tls"))
                return English.T("Проверка TLS подтверждает защищённое соединение с узлом. Вход и функции приложения проверяются отдельно.");
            return id == "youtube" || id == "discord" ? "" :
                English.T("Запросы прошли. Возможность входа и функции приложения зависят от сервиса.");
        }

        private static string QualityKind(Result row)
        {
            if (row.kind == "gateway") return English.T("Шлюз Discord");
            if (row.kind == "player") return English.T("Страница плеера");
            if (row.kind == "tls") return English.T("Узел приложения") + " · TLS";
            if (row.kind == "image") return CheckKind(row);
            if (row.service == "npm" || row.service == "copilot") return "API · HTTPS";
            return English.T("Страница сайта");
        }

        private static Border QualityStage(Result row)
        {
            var grid = new Grid { MinHeight = 38, ToolTip = row.detail };
            void Add(string text, string color, double weight, bool right = false, bool strong = false)
            {
                var cell = Cell(text, color, 13, strong);
                cell.TextWrapping = TextWrapping.Wrap;
                cell.TextTrimming = TextTrimming.None;
                cell.TextAlignment = right ? TextAlignment.Right : TextAlignment.Left;
                cell.Margin = new Thickness(0,4,right ? 0 : 10,4);
                Grid.SetColumn(cell, grid.ColumnDefinitions.Count);
                grid.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(weight, GridUnitType.Star) });
                grid.Children.Add(cell);
            }
            var tint = row.ok && row.successes == row.attempts ? "Good" :
                row.ok || row.problem == "region" || row.problem == "login" || row.problem == "challenge" ? "Accent" : "Bad";
            Add(QualityKind(row), "Ink", 1.15, false, true);
            Add(row.host, "Muted", 1.7);
            Add(row.successes + " / " + row.attempts, tint, .5, true, true);
            Add(row.ok ? QualityTime(row.ms) : ShortProblem(row), tint, 1, true, true);
            var border = new Border { Child = grid, BorderThickness = new Thickness(0,0,0,1) };
            border.SetResourceReference(Border.BorderBrushProperty, "Line");
            return border;
        }

        private void DrawQualityStrip(QualitySample[] points)
        {
            var strip = Get<UniformGrid>("QualityStrip");
            strip.Children.Clear();
            var labels = new List<string>();
            for (int i = points.Length - QualityHistory.Limit; i < points.Length; i++)
            {
                var item = new Border { Margin = new Thickness(0,0,3,0), CornerRadius = new CornerRadius(3) };
                string color = "Line";
                if (i >= 0)
                {
                    var p = points[i];
                    color = p.Successful == 0 ? "Bad" : p.Successful == p.Attempts ? "Good" : "Accent";
                    string label = p.Time + " · " + p.Successful + "/" + p.Attempts + " · " + QualityTime(p.Median);
                    item.ToolTip = label;
                    labels.Add(label);
                    AutomationProperties.SetName(item, label);
                }
                item.SetResourceReference(Border.BackgroundProperty, color);
                strip.Children.Add(item);
            }
            AutomationProperties.SetName(strip, String.Join(", ", labels));
        }
    }
}
