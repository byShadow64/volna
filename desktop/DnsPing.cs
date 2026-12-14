using System;
using System.Linq;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Controls.Primitives;
using System.Windows.Media;
using System.Windows.Shapes;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private int pingNetwork = -1;
        private bool pingCancelled;

        private void FinishPings()
        {
            if (pingCancelled || state.pings == null || state.pings.Length == 0) return;
            pingNetwork = networkVersion;
            DrawPingTiles();
            Text("PingTime", "DNS · " + DateTime.Now.ToString("HH:mm:ss"));
            Get<Expander>("PingDetails").IsExpanded = true;
            Show("PingPanel", true);
            Enter(Get<StackPanel>("PingPanel"));
        }

        // A cancelled retry retains the previous successful snapshot. A
        // language switch still needs to translate it without re-dating it.
        private void DrawPingTiles()
        {
            var grid = Get<UniformGrid>("PingGrid");
            grid.Children.Clear();
            var results = state.pings;
            int answered = results.Count(item => item.passed > 0);
            int complete = results.Count(item => item.passed > 0 && item.passed == item.total);
            Text("PingSummary", String.Format(English.T("Ответили {0} из {1}   ·   Без потерь {2}"), answered, results.Length, complete));
            // Rank by reliability first. A single fast reply should never
            // outrank a provider that answered every query.
            foreach (var item in results.OrderByDescending(p => p.total > 0 ? (double)p.passed / p.total : 0)
                .ThenBy(p => p.passed > 0 ? p.ms : Int32.MaxValue)
                .ThenBy(p => ProviderName(p.provider), StringComparer.OrdinalIgnoreCase))
            {
                bool full = item.passed > 0 && item.passed == item.total;
                string color = full ? "Good" : item.passed == 0 ? "Bad" : "Accent";
                dnsChoices.TryGetValue(item.provider, out var option);
                var tile = new StackPanel();
                var heading = new DockPanel();
                var dot = new Ellipse { Width = 7, Height = 7, Margin = new Thickness(0,0,8,0) };
                dot.SetResourceReference(Shape.FillProperty, color);
                heading.Children.Add(dot);
                var count = new TextBlock {
                    Text = item.passed + "/" + item.total, FontSize = 12,
                    FontWeight = FontWeights.SemiBold, VerticalAlignment = VerticalAlignment.Center, Margin = new Thickness(5,0,0,0)
                };
                count.SetResourceReference(TextBlock.ForegroundProperty, color);
                DockPanel.SetDock(count, Dock.Right);
                heading.Children.Add(count);
                var name = new TextBlock { Text = ProviderName(item.provider), FontWeight = FontWeights.SemiBold,
                    TextWrapping = TextWrapping.Wrap, FontSize = 14 };
                name.SetResourceReference(TextBlock.ForegroundProperty, "Ink");
                heading.Children.Add(name);
                tile.Children.Add(heading);
                var detail = new WrapPanel { Margin = new Thickness(0,2,0,0) };
                var latency = new TextBlock {
                    Text = item.passed == 0 ? English.T("Нет ответа") : item.ms + English.T(" мс"),
                    FontSize = 13, TextWrapping = TextWrapping.Wrap, Margin = new Thickness(0,0,7,0)
                };
                latency.SetResourceReference(TextBlock.ForegroundProperty, full ? "Muted" : color);
                detail.Children.Add(latency);
                if (option?.Badge != null)
                {
                    var badge = new TextBlock { Text = option.Badge, FontSize = 12, TextWrapping = TextWrapping.Wrap };
                    badge.SetResourceReference(TextBlock.ForegroundProperty, "Muted");
                    detail.Children.Add(badge);
                }
                tile.Children.Add(detail);
                string hint = English.T("Медиана успешных запросов DNS через HTTPS к example.com");
                if (option?.Hint != null) hint += Environment.NewLine + option.Hint;
                var frame = new Border {
                    Child = tile, CornerRadius = new CornerRadius(10), Margin = new Thickness(4), Tag = item.provider,
                    Padding = new Thickness(11,8,11,8), ToolTip = hint
                };
                AutomationProperties.SetName(frame, name.Text + " · " + count.Text + " · " + latency.Text +
                    (option?.Badge == null ? "" : " · " + option.Badge));
                frame.SetResourceReference(Border.BackgroundProperty, "Soft");
                grid.Children.Add(frame);
            }
        }

        private void RenderPings()
        {
            Enable("DnsPing", !Busy);
            bool measured = pingNetwork >= 0;
            bool stale = pingNetwork != networkVersion;
            bool testing = observation == "dns-ping" && Busy;
            Show("PingPanel", measured && !testing);
            Show("PingDetails", !stale);
            Show("PingStale", stale);
        }
    }
}
