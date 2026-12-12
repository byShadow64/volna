#if VOLNA_SETUP
using Microsoft.Win32;
using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Globalization;
using System.IO;
using System.Reflection;
using System.Security.Principal;
using System.Threading;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Media;
using System.Windows.Media.Animation;
using System.Windows.Threading;

namespace Volna
{
    internal static partial class English
    {
        private static readonly Dictionary<string,string> Text = new Dictionary<string,string>();
        static English()
        {
            AddUpdates(Text);
            Text["Волна"] = "Volna";
            Enabled = CultureInfo.CurrentUICulture.TwoLetterISOLanguageName == "en";
            try
            {
                using (var key = Registry.CurrentUser.OpenSubKey(@"Software\byShadow64\Volna"))
                {
                    var value = key?.GetValue("Language") as string;
                    if (value == "en" || value == "ru") Enabled = value == "en";
                }
            }
            catch { }
        }
        public static bool Enabled { get; }
        public static string T(string ru) => Enabled && Text.TryGetValue(ru, out var en) ? en : ru;
    }

    internal sealed partial class Desktop
    {
        private static string InstallFolder => Directory.GetParent(
            Path.GetDirectoryName(Assembly.GetExecutingAssembly().Location)).FullName;
        private static string Launcher => Path.Combine(InstallFolder, "Volna.exe");

        private static bool IsElevated()
        {
            using (var identity = WindowsIdentity.GetCurrent())
                return new WindowsPrincipal(identity).IsInRole(WindowsBuiltInRole.Administrator);
        }

        [STAThread]
        public static int Main(string[] args)
        {
            if (IsElevated()) return 1;
            if (args.Length == 0)
            {
                // A user can also recover from an interruption between
                // renames if the desktop file itself is temporarily absent.
                try { UpdateFiles.Recover(InstallFolder); }
                catch { return 1; }
                return 0;
            }
            return RunUpdateWorker(args);
        }

        // The installer stays invisible while downloading or waiting for the
        // desktop to stop. Only an explicit install can display this window.
        private static byte InstallWithProgress(UpdatePayload package, byte command)
        {
            if (command == ConfirmTray || command == ConfirmExit)
                return ApplyPackage(package, command, null);

            var window = new Window {
                Title = English.T("Обновление Волны"), ShowInTaskbar = true,
                WindowStartupLocation = WindowStartupLocation.CenterScreen, ResizeMode = ResizeMode.NoResize,
                Width = Math.Min(440, SystemParameters.WorkArea.Width),
                SizeToContent = SizeToContent.Height, Background = new SolidColorBrush(Color.FromRgb(6,17,39)),
                Foreground = Brushes.White, FontFamily = new FontFamily("Segoe UI"), UseLayoutRounding = true
            };
            var box = new StackPanel { Margin = new Thickness(26, 22, 26, 26) };
            window.Content = box;
            var brand = new StackPanel { Orientation = Orientation.Horizontal };
            using (var icon = System.Drawing.Icon.ExtractAssociatedIcon(Assembly.GetExecutingAssembly().Location))
                brand.Children.Add(new Image {
                    Source = System.Windows.Interop.Imaging.CreateBitmapSourceFromHIcon(
                        icon.Handle, Int32Rect.Empty, System.Windows.Media.Imaging.BitmapSizeOptions.FromEmptyOptions()),
                    Width = 32, Height = 32, Margin = new Thickness(0,0,10,0)
                });
            brand.Children.Add(new TextBlock { Text = English.T("Волна") + "   " + package.Version,
                FontSize = 21, FontWeight = FontWeights.SemiBold });
            box.Children.Add(brand);
            var stage = new TextBlock { Text = English.T("Устанавливаем обновление…"), TextWrapping = TextWrapping.Wrap,
                Margin = new Thickness(0,17,0,12), FontSize = 15 };
            box.Children.Add(stage);
            bool motion = SystemParameters.ClientAreaAnimation && !SystemParameters.HighContrast;
            try
            {
                using (var settings = Registry.CurrentUser.OpenSubKey(@"Software\byShadow64\Volna"))
                    motion &= (settings?.GetValue("Motion") ?? 1).Equals(1);
            }
            catch { motion = false; }
            var progress = new ProgressBar { Height = 5, BorderThickness = new Thickness(0), Value = 20,
                Foreground = new SolidColorBrush(Color.FromRgb(34,228,255)),
                Background = new SolidColorBrush(Color.FromRgb(30,54,94)) };
            box.Children.Add(progress);
            var wave = new System.Windows.Shapes.Path {
                Data = Geometry.Parse("M0,12 C70,-20 100,44 180,12 S280,-6 350,12 M0,15 C70,-15 100,47 180,15 S280,-3 350,15"),
                StrokeThickness = 1.4, Height = 26, Stretch = Stretch.Fill,
                Stroke = new LinearGradientBrush(Color.FromRgb(49,92,255),Color.FromRgb(34,228,255),0),
                Margin = new Thickness(0,16,0,0)
            };
            if (motion)
                wave.BeginAnimation(UIElement.OpacityProperty, new DoubleAnimation(0.45, 1, TimeSpan.FromSeconds(.75)) {
                    AutoReverse = true, RepeatBehavior = RepeatBehavior.Forever
                });
            box.Children.Insert(1, wave);
            byte result = InstallFailed;
            bool finished = false;
            window.Closing += (_, e) => e.Cancel = !finished;
            window.ContentRendered += async (_, e) =>
            {
                try
                {
                    result = await Task.Run(() => ApplyPackage(package, command, () => window.Dispatcher.Invoke(() =>
                    {
                        stage.Text = English.T("Запускаем новую версию…");
                        progress.Value = 78;
                    })));
                    if (result == Restarted) progress.Value = 100;
                }
                finally
                {
                    finished = true;
                    window.Close();
                }
            };
            window.ShowDialog();
            return result;
        }

        private static bool RestartAndConfirm(string version, bool tray, string nonce, bool modern)
        {
            string arguments = "--updated " + version + (modern ? " " + nonce + (tray ? " tray" : "") : "");
            using (var ready = new EventWaitHandle(false, EventResetMode.ManualReset, @"Local\Volna.Ready." + nonce))
            using (var app = Process.Start(new ProcessStartInfo(Launcher, arguments) {
                WorkingDirectory = InstallFolder, UseShellExecute = false }))
            {
                if (app == null) return false;
                // Older versions in compatibility tests predate the handshake.
                if (!modern) return !app.WaitForExit(1700);
                var elapsed = Stopwatch.StartNew();
                while (elapsed.Elapsed < TimeSpan.FromSeconds(22) && !app.HasExited)
                    if (ready.WaitOne(100)) return !app.HasExited;
                // Only this unconfirmed child can be stopped. Its core owns
                // no profile on startup and observes EOF on the parent pipe.
                if (!app.HasExited)
                {
                    app.Kill();
                    app.WaitForExit(2000);
                }
                return false;
            }
        }

        private static byte ApplyPackage(UpdatePayload package, byte command, Action restarting)
        {
            bool triedStart = false;
            try
            {
                if (IsElevated()) return NeedStandardUser;
                UpdateFiles.CheckDestination(Launcher);
                bool modern = command != ConfirmExit && Version.Parse(package.Version) >= new Version(0,3,0);
                UpdateFiles.InstallAndConfirm(InstallFolder, package, BuildInfo.Version + ".0", BuildInfo.CoreSHA256, nonce =>
                {
                    if (command == ConfirmExit) return true;
                    triedStart = true;
                    restarting?.Invoke();
                    return RestartAndConfirm(package.Version, command == ConfirmTray, nonce, modern);
                }, modern);
                return Restarted;
            }
            catch { return triedStart ? RestartFailed : InstallFailed; }
        }
    }
}
#endif
