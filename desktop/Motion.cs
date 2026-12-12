using System;
using System.ComponentModel;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Controls.Primitives;
using System.Windows.Media;
using System.Windows.Media.Animation;
using System.Windows.Shapes;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private bool motion, wantsMotion = true, motionAvailable, motionSetup;
        private bool? lastRunning, lastBusy, lastDns;
        private readonly TranslateTransform ribbonMotion = new TranslateTransform();
        private readonly TranslateTransform surgeMotion = new TranslateTransform();

        // Effects operate on presentation properties only. Buttons and IPC never
        // wait on a storyboard. There is no frame timer on the UI thread.
        private static DoubleAnimation Ease(double from, double to, int ms)
        {
            return new DoubleAnimation(from, to, TimeSpan.FromMilliseconds(ms)) {
                EasingFunction = new CubicEase { EasingMode = EasingMode.EaseOut },
                FillBehavior = FillBehavior.Stop
            };
        }

        private void Enter(FrameworkElement element)
        {
            if (!motion || !element.IsVisible) return;
            var move = new TranslateTransform();
            element.RenderTransform = move;
            move.BeginAnimation(TranslateTransform.YProperty, Ease(7, 0, 230));
            element.BeginAnimation(UIElement.OpacityProperty, Ease(.54, 1, 200));
        }

        private void Tap(FrameworkElement element)
        {
            if (!motion || !element.IsVisible) return;
            double start = 1 - Math.Min(.07, 7 / Math.Max(1, element.ActualWidth));
            var scale = new ScaleTransform();
            element.RenderTransformOrigin = new Point(.5, .5);
            element.RenderTransform = scale;
            scale.BeginAnimation(ScaleTransform.ScaleXProperty, Ease(start, 1, 205));
            scale.BeginAnimation(ScaleTransform.ScaleYProperty, Ease(start, 1, 205));
        }

        private void MoveThumb(object sender, RoutedEventArgs args)
        {
            var box = (CheckBox)sender;
            if (!motion || !box.IsVisible || box.Template == null) return;
            var thumb = box.Template.FindName("Thumb", box) as Ellipse;
            if (thumb == null) return;
            var slide = new TranslateTransform();
            thumb.RenderTransform = slide;
            slide.BeginAnimation(TranslateTransform.XProperty, Ease(box.IsChecked == true ? -16 : 16, 0, 160));
        }

        private void InitializeMotion()
        {
            Get<Canvas>("Ribbon").RenderTransform = ribbonMotion;
            Get<Canvas>("Surge").RenderTransform = surgeMotion;
            foreach (var name in new[] { "Youtube", "Discord", "Ai", "TuneDns", "AutoCheck", "AutoRepair", "Motion", "ShowIntro", "Startup", "AskAdmin", "AutoUpdate" })
            {
                var toggle = Get<CheckBox>(name);
                toggle.Checked += MoveThumb;
                toggle.Unchecked += MoveThumb;
            }
            wantsMotion = Preference("Motion");
            var intro = Get<CheckBox>("ShowIntro");
            intro.IsChecked = Preference("ShowIntro");
            intro.Click += (_, args) =>
            {
                Text("IntroHint", Remember("ShowIntro", intro.IsChecked == true)
                    ? English.T("Пропустить заставку можно щелчком мыши или клавишей Esc.")
                    : English.T("Не удалось сохранить настройку."));
            };
            Get<CheckBox>("Motion").Click += (s, e) =>
            {
                wantsMotion = Get<CheckBox>("Motion").IsChecked == true;
                ConfigureMotion(motionAvailable);
                if (!Remember("Motion", wantsMotion)) Text("MotionHint", English.T("Настройка действует до закрытия окна."));
            };
            Window.AddHandler(ButtonBase.ClickEvent, new RoutedEventHandler((s,e) =>
            {
                if (e.Source is Button button && button != Get<Button>("Power")) Tap(button);
            }), true);
            Window.AddHandler(Expander.ExpandedEvent, new RoutedEventHandler((s,e) =>
            {
                if (e.Source is Expander expander && expander.Content is FrameworkElement detail) Enter(detail);
            }));
            Window.StateChanged += (s,e) => UpdateWaves();
            Window.IsVisibleChanged += (s,e) => UpdateWaves();
            Window.Closed += (s,e) => SystemParameters.StaticPropertyChanged -= MotionSettingsChanged;
            SystemParameters.StaticPropertyChanged += MotionSettingsChanged;
            ReadMotionSettings();
        }

        private void MotionSettingsChanged(object sender, PropertyChangedEventArgs args)
        {
            if (args.PropertyName == "ClientAreaAnimation" || args.PropertyName == "HighContrast")
                Window.Dispatcher.InvokeAsync(ReadMotionSettings);
        }

        private void ReadMotionSettings()
        {
            if (!closing) ConfigureMotion(SystemParameters.ClientAreaAnimation && !SystemParameters.HighContrast);
        }

        private void ConfigureMotion(bool available)
        {
            motionAvailable = available;
            motion = available && wantsMotion;
            var control = Get<CheckBox>("Motion");
            control.IsEnabled = available;
            control.IsChecked = motion;
            Text("MotionHint", !available ? English.T("Эффекты отключены в параметрах Windows.") :
                English.T("Переходы, движение волны и эффекты при запуске."));
            Get<CheckBox>("ShowIntro").IsEnabled = motion;
            Text("IntroHint", motion ? English.T("Пропустить заставку можно щелчком мыши или клавишей Esc.") :
                English.T("Для заставки нужны анимации."));
            motionSetup = true;
            UpdateWaves();
            if (state != null) Get<ProgressBar>("Progress").IsIndeterminate = motion && Busy;
        }

        private void UpdateWaves(bool accent = false)
        {
            if (!motionSetup) return;
            bool visible = motion && !closing && !disconnected && page == "Overview" &&
                Window.IsVisible && Window.WindowState != WindowState.Minimized;
            SetFlow(visible && state != null && (state.active != null || state.dns != null || state.autoManaged));
            var halo = Get<Ellipse>("Halo");
            if (flowing || (visible && state != null && Busy))
            {
                if (!halo.HasAnimatedProperties)
                {
                    var pulse = new DoubleAnimation(.35, 1, TimeSpan.FromSeconds(1.7)) {
                        AutoReverse = true, RepeatBehavior = RepeatBehavior.Forever,
                        EasingFunction = new SineEase { EasingMode = EasingMode.EaseInOut }
                    };
                    Timeline.SetDesiredFrameRate(pulse, 30);
                    halo.BeginAnimation(UIElement.OpacityProperty, pulse);
                }
            }
            else if (halo.HasAnimatedProperties) halo.BeginAnimation(UIElement.OpacityProperty, null);
            if (flowing) visible = false;
            bool cycle = visible && state != null && Busy;
            void Animate(TranslateTransform layer, DependencyProperty axis, double distance, int duration)
            {
                if (!visible || (!cycle && !accent))
                {
                    if (layer.HasAnimatedProperties) layer.BeginAnimation(axis, null);
                    return;
                }
                var wave = new DoubleAnimation(0, distance, TimeSpan.FromMilliseconds(duration)) {
                    AutoReverse = true, EasingFunction = new SineEase { EasingMode = EasingMode.EaseInOut },
                    FillBehavior = FillBehavior.Stop, RepeatBehavior = cycle ? RepeatBehavior.Forever : new RepeatBehavior(1)
                };
                Timeline.SetDesiredFrameRate(wave, 30);
                layer.BeginAnimation(axis, wave);
            }
            Animate(ribbonMotion, TranslateTransform.XProperty, -26, 1320);
            Animate(ribbonMotion, TranslateTransform.YProperty, -9, 1320);
            Animate(surgeMotion, TranslateTransform.XProperty, 23, 1060);
            Animate(surgeMotion, TranslateTransform.YProperty, 10, 1060);
        }

        private void StatusMotion(bool running)
        {
            bool hasDns = state.dns != null;
            if (lastRunning == running && lastBusy == Busy && lastDns == hasDns) return;
            lastDns = hasDns;
            var ocean = Get<Border>("ActiveOcean");
            double from = ocean.Opacity;
            ocean.Opacity = running ? 1 : 0;
            if (lastRunning != running && motion && ocean.IsVisible)
            {
                ocean.BeginAnimation(UIElement.OpacityProperty, Ease(from, running ? 1 : 0, 380));
                Tap(Get<Border>("PowerDisc"));
                Enter(Get<TextBlock>("Status"));
            }
            UpdateWaves(true);
            lastRunning = running;
            lastBusy = Busy;
        }

        private void DrawWaves()
        {
            // Frozen Beziers form two ribbons with independent motion. Only
            // the containing transforms are animated, never the individual paths.
            var grad = new LinearGradientBrush { StartPoint = new Point(0,0), EndPoint = new Point(1,0) };
            grad.GradientStops.Add(new GradientStop(Color.FromArgb(110,40,90,246), 0));
            grad.GradientStops.Add(new GradientStop(Color.FromRgb(25,109,255), .20));
            grad.GradientStops.Add(new GradientStop(Color.FromRgb(12,219,251), .44));
            grad.GradientStops.Add(new GradientStop(Color.FromRgb(67,240,255), .56));
            grad.GradientStops.Add(new GradientStop(Color.FromRgb(28,114,252), .80));
            grad.GradientStops.Add(new GradientStop(Color.FromArgb(120,58,87,255), 1));
            grad.Freeze();
            foreach (bool back in new[] { true, false })
            {
                var group = Get<Canvas>(back ? "Surge" : "Ribbon");
                int lines = back ? 25 : 42;
                for (int i = 0; i < lines; i++)
                {
                    double t = (double)i / (lines - 1);
                    double k = back ? 1 - t : t;
                    double wave = back ? -.69 : 1;
                    var curve = new StreamGeometry();
                    using (var c = curve.Open())
                    {
                        double Y(double offset) => 98 + wave * offset;
                        c.BeginFigure(new Point(-54,Y(-54 + k*64)), false, false);
                        c.BezierTo(new Point(90,Y(182 - 190*k)), new Point(216,Y(-174 + 213*k)), new Point(320,Y(-43 + 89*k)), true, true);
                        c.BezierTo(new Point(419,Y(86 - 65*k)), new Point(445,Y(24 - 48*k)), new Point(512,Y(4 - 8*k)), true, true);
                        c.BezierTo(new Point(610,Y(8 + 43*k)), new Point(644,Y(-144 + 133*k)), new Point(762,Y(-44 + 104*k)), true, true);
                        c.BezierTo(new Point(892,Y(72 + 33*k)), new Point(935,Y(63 - 241*k)), new Point(1080,Y(-62 + 63*k)), true, true);
                    }
                    curve.Freeze();
                    group.Children.Add(new Path { Data = curve, Stroke = grad, StrokeThickness = back ? .86 : 1.15,
                        Opacity = back ? .10 + .18*t : .19 + .51*Math.Pow(1-t, 1.5) });
                }
            }
        }

        private void Coverage(Report report)
        {
            var arc = Get<Ellipse>("CoverageArc");
            var symbol = Get<Path>("CoverageGlyph");
            bool ok = report != null && report.passed == report.total && report.total > 0;
            string color = report == null ? "Muted" : ok ? "Good" : report.passed > 0 ? "Accent" : "Bad";
            double portion = report == null || report.total == 0 ? 0 : (double)report.passed / report.total;
            arc.StrokeDashArray = new DoubleCollection { Math.PI * 31 / 4 * portion, 32 };
            arc.SetResourceReference(Shape.StrokeProperty, color);
            symbol.SetResourceReference(Shape.StrokeProperty, color);
            symbol.Data = Geometry.Parse(report == null ? "M12 17.5 H23" : ok ?
                "M11 18 L16 22 24 13" : "M17.5 11 V18 M17.5 23 V23.25");
            if (report != null && !Busy) Tap(Get<Grid>("Coverage"));
        }
    }
}
