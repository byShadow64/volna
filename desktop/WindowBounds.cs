using System;
using System.Windows;
using System.Windows.Interop;
using System.Windows.Media;
using System.Windows.Forms;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private void FitWorkspace()
        {
            TitleBar.SetTheme(Window, false);
            var minimum = new Size(Window.MinWidth, Window.MinHeight);
            var preferred = new Size(Window.Width, Window.Height);
            FitToArea(Window, minimum, preferred, SystemParameters.WorkArea.Size);

            // CenterScreen can choose a secondary display. Use its taskbar and
            // DPI once WPF has created the native window on that monitor.
            void AdjustMonitor(bool initial)
            {
                var handle = new WindowInteropHelper(Window).Handle;
                if (handle == IntPtr.Zero) return;
                var screen = Screen.FromHandle(handle);
                if (initial && screen.Primary) return;
                var area = screen.WorkingArea;
                var dpi = VisualTreeHelper.GetDpi(Window);
                var available = new Size(area.Width / dpi.DpiScaleX, area.Height / dpi.DpiScaleY);
                FitToArea(Window, minimum, initial ? preferred : new Size(Window.Width, Window.Height), available);
                if (initial)
                {
                    Window.Left = area.Left / dpi.DpiScaleX + (available.Width - Window.Width) / 2;
                    Window.Top = area.Top / dpi.DpiScaleY + (available.Height - Window.Height) / 2;
                }
            }
            Window.SourceInitialized += (_, args) => AdjustMonitor(true);
            Window.DpiChanged += (_, args) => Window.Dispatcher.BeginInvoke(new Action(() => AdjustMonitor(false)));
            Window.SizeChanged += (_, args) => ScaleWorkspace(Window, minimum, args.NewSize);
        }

        private static void FitToArea(Window window, Size minimum, Size preferred, Size available)
        {
            if (available.Width <= 0 || available.Height <= 0) return;
            // WPF gives MinWidth/MinHeight priority over Width/Height.
            window.MinWidth = Math.Min(minimum.Width, available.Width);
            window.MinHeight = Math.Min(minimum.Height, available.Height);
            window.Width = Math.Max(window.MinWidth, Math.Min(preferred.Width, available.Width));
            window.Height = Math.Max(window.MinHeight, Math.Min(preferred.Height, available.Height));
            ScaleWorkspace(window, minimum, new Size(window.Width, window.Height));
        }

        private static void ScaleWorkspace(Window window, Size minimum, Size actual)
        {
            // The title bar and resize borders are outside the scaled content.
            var root = (FrameworkElement)window.Content;
            if (actual.Width >= minimum.Width && actual.Height >= minimum.Height)
            {
                if (!root.LayoutTransform.Value.IsIdentity) root.ClearValue(FrameworkElement.LayoutTransformProperty);
                return;
            }
            var frame = SystemParameters.WindowNonClientFrameThickness;
            double x = frame.Left + frame.Right, y = frame.Top + frame.Bottom;
            if (actual.Width <= x || actual.Height <= y) return;
            double scale = Math.Min((actual.Width - x) / (minimum.Width - x),
                                    (actual.Height - y) / (minimum.Height - y));
            root.LayoutTransform = new ScaleTransform(scale, scale);
        }
    }
}
