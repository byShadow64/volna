using Microsoft.Win32;
using System;
using System.Reflection;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Input;
using System.Windows.Markup;
using System.Windows.Media;
using System.Windows.Media.Animation;
using System.Windows.Media.Imaging;
using System.Windows.Shapes;
using System.Windows.Threading;

namespace Volna
{
    // One short-lived window, independent of the core and its lifetime.
    internal sealed class Intro : Window
    {
        private readonly TaskCompletionSource<bool> ended =
            new TaskCompletionSource<bool>(TaskCreationOptions.RunContinuationsAsynchronously);
        private readonly DispatcherTimer timer = new DispatcherTimer();
        private readonly Border root;
        private readonly Storyboard story = new Storyboard();
        public Task Finished => ended.Task;

        public Intro()
        {
            Title = English.T("Волна · Запуск");
            WindowStyle = WindowStyle.None;
            ResizeMode = ResizeMode.NoResize;
            WindowStartupLocation = WindowStartupLocation.CenterScreen;
            SizeToContent = SizeToContent.WidthAndHeight;
            ShowInTaskbar = false;
            AllowsTransparency = true;
            Background = Brushes.Transparent;
            var assembly = Assembly.GetExecutingAssembly();
            using (var stream = assembly.GetManifestResourceStream("Intro.xaml"))
                Content = root = (Border)English.Read(stream, false);
            using (var stream = assembly.GetManifestResourceStream("byShadow64.jpg"))
            {
                var image = new BitmapImage();
                image.BeginInit();
                image.CacheOption = BitmapCacheOption.OnLoad;
                image.StreamSource = stream;
                image.EndInit();
                image.Freeze();
                Element<Image>("Author").Source = image;
            }
            DrawRipples();
            root.Opacity = 0;
            timer.Interval = TimeSpan.FromMilliseconds(1650);
            timer.Tick += (_, e) => Skip();
            PreviewMouseDown += (_, e) => { e.Handled = true; Skip(); };
            PreviewKeyDown += (_, e) =>
            {
                if (e.Key == Key.Escape || e.Key == Key.Enter || e.Key == Key.Space)
                {
                    e.Handled = true;
                    Skip();
                }
            };
            Loaded += Play;
            Closed += (_, e) => { timer.Stop(); story.Remove(root); ended.TrySetResult(true); };
        }

        public void Skip()
        {
            if (IsVisible) Close();
        }

        private T Element<T>(string name) where T : FrameworkElement => (T)root.FindName(name);

        private void DrawRipples()
        {
            var bed = Element<Canvas>("Ripples");
            var ink = new LinearGradientBrush { StartPoint = new Point(0,0), EndPoint = new Point(1,0) };
            ink.GradientStops.Add(new GradientStop(Color.FromRgb(28,114,252), .06));
            ink.GradientStops.Add(new GradientStop(Color.FromRgb(99,210,255), .36));
            ink.GradientStops.Add(new GradientStop(Color.FromRgb(47,108,239), .63));
            ink.GradientStops.Add(new GradientStop(Color.FromRgb(143,124,255), 1));
            ink.Freeze();
            for (int i = 0; i < 32; ++i)
            {
                double t = i / 31.0;
                var curve = new StreamGeometry();
                using (var c = curve.Open())
                {
                    c.BeginFigure(new Point(-70, 165 + 154*t), false, false);
                    c.BezierTo(new Point(42, 138 + 119*t), new Point(95, 335 - 212*t),
                        new Point(250, 232 - 8*t), true, false);
                    c.BezierTo(new Point(405, 129 + 196*t), new Point(523, 347 - 202*t),
                        new Point(660, 149 + 92*t), true, false);
                }
                curve.Freeze();
                bed.Children.Add(new Path { Data = curve, Stroke = ink,
                    StrokeThickness = .85, Opacity = .17 + .36*t });
            }
        }

        private static DoubleAnimation Tween(double from, double to, int start, int span)
        {
            return new DoubleAnimation(from, to, TimeSpan.FromMilliseconds(span)) {
                BeginTime = TimeSpan.FromMilliseconds(start),
                EasingFunction = new CubicEase { EasingMode = EasingMode.EaseOut }
            };
        }

        // A single timeline keeps the mark, name and ripples in sync even
        // when a slow first layout delays presentation of the first frame.
        private void Animate(DependencyObject target, DependencyProperty property, AnimationTimeline animation)
        {
            Storyboard.SetTarget(animation, target);
            Storyboard.SetTargetProperty(animation, new PropertyPath(property));
            story.Children.Add(animation);
        }

        private void Reveal(UIElement item, int delay, int length, double scale = 1)
        {
            item.Opacity = 0;
            Animate(item, OpacityProperty, Tween(0, 1, delay, length));
            if (scale == 1) return;
            var transform = new ScaleTransform(scale, scale);
            item.RenderTransform = transform;
            Animate(transform, ScaleTransform.ScaleXProperty, Tween(scale, 1, delay, length));
            Animate(transform, ScaleTransform.ScaleYProperty, Tween(scale, 1, delay, length));
        }

        private void Play(object sender, RoutedEventArgs args)
        {
            Loaded -= Play;
            var opacity = new DoubleAnimationUsingKeyFrames();
            void Frame(double value, int ms) => opacity.KeyFrames.Add(new LinearDoubleKeyFrame(
                value, KeyTime.FromTimeSpan(TimeSpan.FromMilliseconds(ms))));
            Frame(0, 0); Frame(1, 150); Frame(1, 1450); Frame(0, 1640);
            Animate(root, OpacityProperty, opacity);
            var drift = new TranslateTransform();
            Element<Canvas>("Ripples").RenderTransform = drift;
            Animate(drift, TranslateTransform.XProperty, Tween(-56, 20, 0, 2100));
            Animate(drift, TranslateTransform.YProperty, Tween(42, -4, 0, 1750));
            Reveal(Element<Grid>("IconTile"), 35, 430, .76);
            foreach (var id in new [] { "Wave1", "Wave2" })
            {
                var wave = Element<Path>(id);
                wave.StrokeDashOffset = 10;
                Animate(wave, Shape.StrokeDashOffsetProperty, Tween(10, 0, id == "Wave1" ? 130 : 225, 470));
            }
            var name = Element<TextBlock>("Wordmark");
            var slide = new TranslateTransform(-20, 0);
            name.RenderTransform = slide;
            Animate(slide, TranslateTransform.XProperty, Tween(-20, 0, 240, 460));
            Reveal(name, 240, 440);
            Reveal(Element<Rectangle>("Divider"), 430, 300);
            Reveal(Element<Grid>("Signature"), 460, 470, .82);
            story.Begin(root, true);
            timer.Start();
        }
    }

    internal sealed partial class Desktop
    {
        private static bool Preference(string name)
        {
            try
            {
                using (var key = Registry.CurrentUser.OpenSubKey(UpdateSettings))
                    return (key?.GetValue(name) ?? 1).Equals(1);
            }
            catch (Exception) { return true; }
        }

        private static bool Remember(string name, bool enabled)
        {
            try
            {
                using (var key = Registry.CurrentUser.CreateSubKey(UpdateSettings))
                    key.SetValue(name, enabled ? 1 : 0, RegistryValueKind.DWord);
                return true;
            }
            catch (Exception) { return false; }
        }

        private async Task RestoreVersionBadge()
        {
            await Task.Delay(TimeSpan.FromSeconds(10));
            if (!closing) Text("Version", "v" + BuildInfo.Version);
        }

        private async Task LaunchAsync()
        {
            Intro splash = null;
            if (elevationKey == null && !updated && !startInTray && motion && Get<CheckBox>("ShowIntro").IsChecked == true)
            {
                try { splash = new Intro(); splash.Show(); }
                catch (Exception) { splash?.Skip(); splash = null; }
            }
            try
            {
                if (elevationKey == null && splash == null && !startInTray) Window.Show();
                var ready = InitializeAsync();
                if (splash != null)
                {
                    // A broken core must surface immediately. A slow one must
                    // not trap the user behind the animation.
                    if (await Task.WhenAny(ready, splash.Finished) == ready && ready.IsFaulted)
                        await ready;
                    await splash.Finished;
                    if (!closing) Window.Show();
                }
                await ready;
                if (elevationKey != null && !closing)
                {
                    if (browser || Current == null || IsBrowser(Current.id)) throw new InvalidOperationException();
                    Navigate("Profiles");
                    Window.Show();
                    if (!ElevationEvent(elevationKey.Split('|')[1], true)) throw new OperationCanceledException();
                    ResumeRequestedTune();
                }
                if (updated && !closing)
                {
                    Text("Version", English.T("Обновлено до ") + BuildInfo.Version);
                    _ = RestoreVersionBadge();
                }
                if (startInTray && !closing && (!String.IsNullOrEmpty(state.error) || !HideToTray()))
                    Window.Show();
                if (!closing) ReportStartup();
            }
            catch (Exception ex)
            {
                splash?.Skip();
                if (closing) return;
                // During a handoff the original window owns error reporting.
                if (elevationKey == null)
                {
                    if (!Window.IsVisible) Window.Show();
                    MessageBox.Show(Window, ex.Message, English.T("Не удалось запустить Волну"),
                        MessageBoxButton.OK, MessageBoxImage.Error);
                }
                else ElevationEvent(elevationKey.Split('|')[1] + FailureSuffix, true);
                Environment.ExitCode = 1;
                disconnected = true;
                Window.Close();
            }
        }
    }
}
