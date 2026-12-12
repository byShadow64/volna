using System;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Media;
using System.Windows.Media.Animation;
using System.Windows.Shapes;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private bool flowing;

        // Both ribbons cover the entire viewport plus one complete period.
        // Translating by exactly that period makes the last frame meet the
        // first one. No timer, per-frame path allocation or changes to layout.
        private static Canvas FlowBand(int period, int lines, bool back)
        {
            var band = new Canvas {
                Width = 1024 + period + 4, Height = 220, IsHitTestVisible = false,
                UseLayoutRounding = false, CacheMode = new BitmapCache(1.5)
            };
            Canvas.SetTop(band, -12);
            Canvas.SetLeft(band, -2);
            var brush = new LinearGradientBrush {
                StartPoint = new Point(0,0), EndPoint = new Point(0,220),
                MappingMode = BrushMappingMode.Absolute
            };
            brush.GradientStops.Add(new GradientStop(Color.FromRgb(106,202,255), 0));
            brush.GradientStops.Add(new GradientStop(Color.FromRgb(154,255,246), .5));
            brush.GradientStops.Add(new GradientStop(Color.FromRgb(77,172,255), 1));
            brush.Freeze();
            const int segments = 96;
            for (int line = 0; line < lines; ++line)
            {
                double t = (double)line / (lines-1);
                var path = new StreamGeometry();
                using (var c = path.Open())
                {
                    for (int j = 0; ; ++j)
                    {
                        double x = j * (double)period / segments;
                        double angle = (j % segments) * (2*Math.PI / segments);
                        double phase = angle + (back ? 1.2 - 1.8*t : 1.5*t);
                        double y = 110 + (t-.5)*36 + Math.Sin(phase)*(back ? 48 : 64)
                            + Math.Sin(phase*2 - 2.8*t)*11;
                        if (j == 0) c.BeginFigure(new Point(x,y), false, false);
                        else c.LineTo(new Point(x,y), true, true);
                        if (x >= band.Width) break;
                    }
                }
                path.Freeze();
                band.Children.Add(new Path { Data = path, Stroke = brush,
                    StrokeThickness = back ? .9 : 1, Opacity = back ? .14+.14*t : .28+.49*t });
            }
            var drift = new TranslateTransform();
            band.RenderTransform = drift;
            var travel = new DoubleAnimation(-period, 0, TimeSpan.FromSeconds(back ? 14.5 : 10.5)) {
                RepeatBehavior = RepeatBehavior.Forever
            };
            var lift = new DoubleAnimation(-7, 7, TimeSpan.FromSeconds(back ? 2.6 : 3.8)) {
                RepeatBehavior = RepeatBehavior.Forever, AutoReverse = true,
                EasingFunction = new SineEase { EasingMode = EasingMode.EaseInOut }
            };
            Timeline.SetDesiredFrameRate(travel, 30);
            Timeline.SetDesiredFrameRate(lift, 30);
            drift.BeginAnimation(TranslateTransform.XProperty, travel);
            drift.BeginAnimation(TranslateTransform.YProperty, lift);
            return band;
        }

        private void SetFlow(bool run)
        {
            if (flowing == run) return;
            var flow = Get<Canvas>("Flow");
            if (run)
            {
                flow.Children.Add(FlowBand(544, 22, true));
                flow.Children.Add(FlowBand(720, 48, false));
            }
            else
            {
                foreach (Canvas band in flow.Children)
                {
                    var drift = (TranslateTransform)band.RenderTransform;
                    drift.BeginAnimation(TranslateTransform.XProperty, null);
                    drift.BeginAnimation(TranslateTransform.YProperty, null);
                }
                flow.Children.Clear();
            }
            Show("Ribbon", !run);
            Show("Surge", !run);
            Show("Flow", run);
            flowing = run;
        }
    }
}
