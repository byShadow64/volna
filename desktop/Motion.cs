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
            foreach (var name in new[] { "Youtube", "Discord", "Ai", "TuneDns", "AutoCheck", "Motion", "ShowIntro", "Startup", "AskAdmin", "AutoUpdate", "AutoInstall" })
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
            SetFlow(visible && state != null && (state.active != null || state.dns != null));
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
            grad.GradientStops.Add(new GradientStop(Colors.Transparent, 0));
            grad.GradientStops.Add(new GradientStop(Color.FromRgb(54,158,255), .32));
            grad.GradientStops.Add(new GradientStop(Color.FromRgb(158,247,255), .62));
            grad.GradientStops.Add(new GradientStop(Color.FromRgb(169,171,255), 1));
            grad.Freeze();
            var ribbon = Get<Canvas>("Ribbon");
            var surge = Get<Canvas>("Surge");
            for (int i = 0; i <= 52; i++)
            {
                double t = i / 52.0;
                var curve = new StreamGeometry();
                using (var c = curve.Open())
                {
                    c.BeginFigure(new Point(139, 178 + 78*t), false, false);
                    c.BezierTo(new Point(335,231-153*t), new Point(424,2+296*t), new Point(590,129-55*t), true, false);
                    c.BezierTo(new Point(756,256-406*t), new Point(797,-73+361*t), new Point(1105,170-204*t), true, false);
                }
                curve.Freeze();
                ribbon.Children.Add(new Path { Data = curve, Stroke = grad, StrokeThickness = 1, Opacity = .8-.48*t });
            }
            for (int i = 0; i < 17; i++)
            {
                double t = i / 16.0;
                var curve = new StreamGeometry();
                using (var c = curve.Open())
                {
                    c.BeginFigure(new Point(175, 118+90*t), false, false);
                    c.BezierTo(new Point(370, 327-128*t), new Point(532, 58-180*t), new Point(683, 86+33*t), true, false);
                    c.BezierTo(new Point(834, 114+246*t), new Point(953, 224-241*t), new Point(1100, 93-162*t), true, false);
                }
                curve.Freeze();
                surge.Children.Add(new Path { Data = curve, Stroke = grad, StrokeThickness = .85, Opacity = .12+.21*t });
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
