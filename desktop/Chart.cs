using System;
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
        private sealed class TrafficChart : StackPanel
        {
            private static readonly int[] Ranges = { 60, 300, 900 };
            private readonly Button[] periods = new Button[Ranges.Length];
            private readonly TextBlock title = new TextBlock { FontSize = 19, FontWeight = FontWeights.SemiBold };
            private readonly TextBlock[] labels = { new TextBlock(), new TextBlock() };
            private readonly TextBlock[] values = { new TextBlock(), new TextBlock() };
            private readonly Path[] arrows = { new Path(), new Path() };
            private readonly TrafficHistory history;
            private readonly TrafficPlot plot;

            public TrafficChart(TrafficHistory history)
            {
                this.history = history;
                plot = new TrafficPlot(history) { Height = 190, Margin = new Thickness(0, 15, 0, 0) };
                var bar = new Grid();
                bar.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
                bar.ColumnDefinitions.Add(new ColumnDefinition());
                bar.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
                for (int i = 0; i < 3; i++)
                    bar.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
                var heading = new StackPanel { Orientation = Orientation.Horizontal, VerticalAlignment = VerticalAlignment.Center };
                var icon = new Path {
                    Width = 19, Height = 19, Stretch = Stretch.Uniform,
                    StrokeThickness = 2.4, StrokeStartLineCap = PenLineCap.Round, StrokeEndLineCap = PenLineCap.Round,
                    Data = Geometry.Parse("M2 12V18 M7 6V18 M12 2V18 M17 9V18")
                };
                icon.SetResourceReference(Shape.StrokeProperty, "Accent");
                heading.Children.Add(icon);
                title.Margin = new Thickness(10, 0, 0, 0);
                heading.Children.Add(title);
                bar.Children.Add(heading);

                var selector = new UniformGrid { Rows = 1 };
                for (int i = 0; i < periods.Length; i++)
                {
                    int range = Ranges[i];
                    var button = new Button {
                        Name = "ChartRange" + range, FontSize = 13, MinWidth = 60,
                        Padding = new Thickness(6, 3, 6, 3)
                    };
                    button.SetResourceReference(StyleProperty, "Mode");
                    button.Click += (_, __) => ChooseRange(range);
                    periods[i] = button;
                    selector.Children.Add(button);
                }
                var track = new Border { Child = selector, CornerRadius = new CornerRadius(11), Padding = new Thickness(3) };
                track.SetResourceReference(Border.BackgroundProperty, "Soft");
                bar.Children.Add(track);

                var legend = new UniformGrid { Columns = 2 };
                for (int i = 0; i < 2; i++)
                {
                    var arrow = arrows[i];
                    arrow.Data = Geometry.Parse(i == 0 ? "M8 1V16 M2 10L8 16 14 10" : "M8 16V1 M2 7L8 1 14 7");
                    arrow.StrokeThickness = 2;
                    arrow.StrokeStartLineCap = arrow.StrokeEndLineCap = PenLineCap.Round;
                    arrow.StrokeLineJoin = PenLineJoin.Round;
                    arrow.VerticalAlignment = VerticalAlignment.Center;
                    arrow.Margin = new Thickness(0, 0, 7, 0);
                    var block = new WrapPanel();
                    var label = labels[i];
                    label.Margin = new Thickness(0, 1, 8, 0);
                    label.SetResourceReference(TextBlock.ForegroundProperty, "Muted");
                    label.FontSize = 13;
                    var value = values[i];
                    value.FontWeight = FontWeights.SemiBold;
                    value.FontSize = 14;
                    Typography.SetNumeralAlignment(value, FontNumeralAlignment.Tabular);
                    block.Children.Add(label);
                    block.Children.Add(value);
                    var item = new DockPanel { VerticalAlignment = VerticalAlignment.Center };
                    item.Children.Add(arrow);
                    item.Children.Add(block);
                    legend.Children.Add(item);
                }
                bar.Children.Add(legend);
                void Layout(double width)
                {
                    bool full = width >= 758, narrow = width < 330;
                    SetLayout(track, narrow ? 1 : 0, narrow ? 0 : 2, narrow ? 3 : 1);
                    SetLayout(legend, full ? 0 : narrow ? 2 : 1, full ? 1 : 0, full ? 1 : 3);
                    track.Margin = new Thickness(0, narrow ? 10 : 0, 0, 0);
                    legend.Margin = full ? new Thickness(24, 0, 8, 0) : new Thickness(0, 11, 0, 0);
                    // Reserve space for changing units; never wrap the value on
                    // one tick and unwrap it on the next.
                    foreach (var label in labels) label.Width = width < 482 ? 101 : 71;
                    foreach (var value in values) value.Width = 108;
                }
                Layout(0);
                bar.SizeChanged += (_, e) => { if (e.WidthChanged) Layout(e.NewSize.Width); };
                Children.Add(bar);
                Children.Add(plot);
                ChooseRange(60);
            }

            private static void SetLayout(UIElement element, int row, int column, int span)
            {
                Grid.SetRow(element, row);
                Grid.SetColumn(element, column);
                Grid.SetColumnSpan(element, span);
            }

            public void SetLabels(string tip)
            {
                title.Text = English.Enabled ? "Traffic" : "Трафик";
                title.ToolTip = tip;
                labels[0].Text = English.T("Загрузка");
                labels[1].Text = English.T("Отдача");
                for (int i = 0; i < periods.Length; i++)
                    periods[i].Content = Ranges[i] / 60 + (English.Enabled ? " min" : " мин");
                ChooseRange(plot.Seconds);
            }

            private void ChooseRange(int seconds)
            {
                for (int i = 0; i < periods.Length; i++)
                {
                    bool selected = seconds == Ranges[i];
                    periods[i].Tag = selected ? "selected" : null;
                    AutomationProperties.SetItemStatus(periods[i], !selected ? "" : English.Enabled ? "Selected" : "Выбрано");
                }
                plot.Seconds = seconds;
                plot.Scroll(false);
            }

            public void Pause() => plot.Scroll(false);

            public void Update(bool dark, bool animate)
            {
                plot.Dark = dark;
                arrows[0].Stroke = plot.Down;
                arrows[1].Stroke = plot.Up;
                int count = history.Count;
                DisplayRate(values[0], count == 0 ? Double.NaN : history[count - 1].Download, animate);
                DisplayRate(values[1], count == 0 ? Double.NaN : history[count - 1].Upload, animate);
                AutomationProperties.SetName(plot, title.Text + ". " + labels[0].Text + " " + values[0].Text +
                    ". " + labels[1].Text + " " + values[1].Text);
                plot.Scroll(animate);
            }
        }
    }
}
