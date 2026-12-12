using System;
using System.Windows;
using System.Windows.Media;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private sealed class TrafficPlot : FrameworkElement
        {
            private static readonly Brush[] Download = { ColorBrush("#007769"), ColorBrush("#42E8C1") };
            private static readonly Brush[] Upload = { ColorBrush("#7146C7"), ColorBrush("#B39AFF") };
            private readonly TrafficHistory history;
            private readonly TranslateTransform drift = new TranslateTransform();
            private readonly Typeface typeface = new Typeface("Segoe UI");
            private const double Top = 11, Left = 80, Right = 19, Bottom = 31;
            public bool Dark { get; set; }
            public int Seconds { get; set; } = 60;
            public Brush Down => Download[Dark ? 1 : 0];
            public Brush Up => Upload[Dark ? 1 : 0];

            public TrafficPlot(TrafficHistory history) { this.history = history; }

            // The samples, labels and curves change once per second. Between
            // ticks WPF only animates the transform on the two recorded paths.
            public void Scroll(bool animate)
            {
                double offset = 0;
                if (animate && history.Count > 1)
                {
                    var current = history[history.Count - 1];
                    double interval = current.Time - history[history.Count - 2].Time;
                    if (interval > 0 && interval < 2 && !Double.IsNaN(current.Download))
                        offset = interval * (ActualWidth - Left - Right) / Seconds;
                }
                drift.BeginAnimation(TranslateTransform.XProperty, offset > 0 ? Ease(offset, 0, 245) : null);
                if (IsVisible) InvalidateVisual();
            }

            // Four equal grid intervals, in powers of 1024 for the labels.
            private static double Step(double highest)
            {
                double target = Math.Max(1, highest * 1.05 / 4);
                double unit = 1;
                while (unit * 1024 <= target) unit *= 1024;
                double decade = Math.Pow(10, Math.Floor(Math.Log10(target / unit))) * unit;
                foreach (double step in new[] { 1, 1.5, 2, 2.5, 4, 5, 8, 10 })
                    if (step * decade >= target) return step * decade;
                return 10 * decade;
            }

            protected override void OnRender(DrawingContext dc)
            {
                base.OnRender(dc);
                double width = ActualWidth - Left - Right, height = ActualHeight - Top - Bottom;
                if (width < 64 || height < 64) return;
                double end = history.Count == 0 ? 0 : history[history.Count - 1].Time;
                int start = history.Start(end - Seconds);
                double peak = -1;
                for (int i = start; i < history.Count; i++)
                {
                    var point = history[i];
                    if (point.Download > peak) peak = point.Download;
                    if (point.Upload > peak) peak = point.Upload;
                }
                var muted = (Brush)FindResource("Muted");
                var grid = new Pen((Brush)FindResource("Line"), 1);
                var dpi = VisualTreeHelper.GetDpi(this).PixelsPerDip;
                FormattedText Label(string text) => new FormattedText(text, TrafficCulture, FlowDirection.LeftToRight,
                    typeface, 12, muted, dpi);
                double step = Step(peak);
                for (int i = 0; i <= 4; i++)
                {
                    double y = Top + (4 - i) * height / 4;
                    var value = Label(i == 0 ? "0" : RateLabel(step * i));
                    dc.DrawText(value, new Point(Left - 10 - value.Width, y - value.Height / 2));
                    dc.DrawLine(grid, new Point(Left, y), new Point(Left + width, y));
                }
                int ticks = Seconds == 60 ? (width > 375 ? 6 : 3) : (width > 292 ? 5 : 2);
                for (int i = 0; i <= ticks; i++)
                {
                    double x = Left + width * i / ticks;
                    double age = (double)Seconds * (ticks - i) / ticks;
                    var text = Seconds == 60
                        ? age.ToString("0", TrafficCulture) + (English.Enabled ? " s" : " с")
                        : (age / 60).ToString("0.#", TrafficCulture) + (English.Enabled ? " min" : " мин");
                    var label = Label(text);
                    dc.DrawText(label, new Point(Math.Min(ActualWidth - label.Width, x - label.Width / 2), Top + height + 10));
                }
                if (peak < 0)
                {
                    var message = Label(English.Enabled ? "No traffic data" : "Нет данных о трафике");
                    dc.DrawText(message, new Point(Left + (width - message.Width) / 2,
                        Top + (height - message.Height) / 2 - 12));
                    return;
                }
                dc.PushClip(new RectangleGeometry(new Rect(Left - 3, Top - 3, width + 6, height + 6)));
                dc.PushTransform(drift);
                Trace(dc, true, start, end, width, height, step * 4);
                Trace(dc, false, start, end, width, height, step * 4);
                dc.Pop();
                dc.Pop();
            }

            private void Trace(DrawingContext dc, bool download, int start, double end,
                double width, double height, double ceiling)
            {
                var stroke = (SolidColorBrush)(download ? Down : Up);
                var color = stroke.Color;
                var area = new LinearGradientBrush(Color.FromArgb((byte)(Dark ? 91 : 61), color.R, color.G, color.B),
                    Color.FromArgb(0, color.R, color.G, color.B), new Point(0, 0), new Point(0, 1));
                area.Freeze();
                var curve = new StreamGeometry();
                using (var ctx = curve.Open())
                {
                    int span = 0;
                    double origin = 0;
                    Point previous = default;
                    for (int i = start; i <= history.Count; i++)
                    {
                        bool final = i == history.Count;
                        var point = final ? default : history[i];
                        double value = download ? point.Download : point.Upload;
                        if (final || Double.IsNaN(value) || span > 0 && point.Time - history[i - 1].Time > 5)
                        {
                            if (span > 0)
                            {
                                ctx.LineTo(new Point(previous.X, Top + height), false, false);
                                ctx.LineTo(new Point(origin, Top + height), false, false);
                                if (span == 1 || final)
                                    dc.DrawEllipse(stroke, null, previous, 2.6, 2.6);
                                span = 0;
                            }
                            if (final || Double.IsNaN(value)) continue;
                        }
                        var next = new Point(Left + width * (1 - (end - point.Time) / Seconds),
                            Top + height * (1 - value / ceiling));
                        if (span++ == 0)
                        {
                            origin = next.X;
                            ctx.BeginFigure(next, true, false);
                        }
                        else
                        {
                            // Stay within measured extrema and avoid a visual
                            // overshoot or a false peak across packet bursts.
                            double mid = (previous.X + next.X) / 2;
                            ctx.BezierTo(new Point(mid, previous.Y), new Point(mid, next.Y), next, true, false);
                        }
                        previous = next;
                    }
                }
                curve.Freeze();
                dc.DrawGeometry(area, new Pen(stroke, 2) { LineJoin = PenLineJoin.Round }, curve);
            }
        }
    }
}
