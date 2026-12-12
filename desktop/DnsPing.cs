using System;
using System.Windows;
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
            Show("PingPanel", true);
            Enter(Get<StackPanel>("PingPanel"));
        }

        // A cancelled retry retains the previous successful snapshot. A
        // language switch still needs to translate it without re-dating it.
        private void DrawPingTiles()
        {
            var grid = Get<UniformGrid>("PingGrid");
            grid.Children.Clear();
            foreach (var item in state.pings)
            {
                bool full = item.passed > 0 && item.passed == item.total;
                string color = full ? "Good" : item.passed == 0 ? "Bad" : "Accent";
                var dot = new Ellipse { Width = 8, Height = 8, Margin = new Thickness(0,0,9,0) };
                dot.SetResourceReference(Shape.FillProperty, color);
                var tile = new DockPanel();
                tile.Children.Add(dot);
                var count = new TextBlock {
                    Text = item.passed + "/" + item.total, FontSize = 12,
                    FontWeight = FontWeights.SemiBold, VerticalAlignment = VerticalAlignment.Center, Margin = new Thickness(8,0,0,0)
                };
                count.SetResourceReference(TextBlock.ForegroundProperty, color);
                DockPanel.SetDock(count, Dock.Right);
                tile.Children.Add(count);
                // Keep all nine results compact, but allow long names and
                // partial-response labels to wrap at narrow window widths.
                var label = new WrapPanel { VerticalAlignment = VerticalAlignment.Center };
                label.Children.Add(new TextBlock { Text = ProviderName(item.provider), FontWeight = FontWeights.SemiBold,
                    TextWrapping = TextWrapping.Wrap, FontSize = 14, Margin = new Thickness(0,0,10,0) });
                var latency = new TextBlock {
                    Text = item.passed == 0 ? English.T("Нет ответа") : item.ms + English.T(" мс") + (full ? "" : English.T(" · потери")),
                    FontSize = 13, TextWrapping = TextWrapping.Wrap, VerticalAlignment = VerticalAlignment.Center
                };
                latency.SetResourceReference(TextBlock.ForegroundProperty, full ? "Muted" : color);
                label.Children.Add(latency);
                tile.Children.Add(label);
                var frame = new Border {
                    Child = tile, CornerRadius = new CornerRadius(11), Margin = new Thickness(4),
                    Padding = new Thickness(13,9,13,9), ToolTip = English.T("Медиана успешных запросов DNS через HTTPS к example.com")
                };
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
            Show("PingGrid", !stale);
            if (measured && stale) Text("PingTime", English.T("Сеть изменилась. Повторите пинг."));
        }
    }
}
