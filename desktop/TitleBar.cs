using System;
using System.ComponentModel;
using System.Runtime.InteropServices;
using System.Windows;
using System.Windows.Interop;
using System.Windows.Media;

namespace Volna
{
    // Keep the native non-client area, including Snap Layouts, the window
    // menu, system caption buttons and per-monitor DPI handling.
    internal static class TitleBar
    {
        private static readonly DependencyProperty DarkProperty = DependencyProperty.RegisterAttached(
            "Dark", typeof(bool), typeof(TitleBar), new PropertyMetadata(false));

        internal static void SetTheme(Window window, bool dark)
        {
            if (window.WindowStyle == WindowStyle.None) return;
            window.SetValue(DarkProperty, dark);
            if (new WindowInteropHelper(window).Handle != IntPtr.Zero)
            {
                Refresh(window);
                return;
            }
            // The saved theme may be selected before the intro finishes.
            // Don't force creation of the main HWND just to style its frame.
            window.SourceInitialized -= SourceReady;
            window.SourceInitialized += SourceReady;
        }

        private static void SourceReady(object sender, EventArgs args)
        {
            var window = (Window)sender;
            window.SourceInitialized -= SourceReady;
            void SettingsChanged(object source, PropertyChangedEventArgs change)
            {
                if (change.PropertyName == nameof(SystemParameters.HighContrast))
                    window.Dispatcher.InvokeAsync(() => Refresh(window));
            }
            SystemParameters.StaticPropertyChanged += SettingsChanged;
            window.Closed += (_, e) => SystemParameters.StaticPropertyChanged -= SettingsChanged;
            Refresh(window);
        }

        private static int ColorRef(Window window, string name)
        {
            var brush = (SolidColorBrush)window.Resources[name];
            // During a transition Color still holds the previous frame.
            var color = (Color)brush.GetAnimationBaseValue(SolidColorBrush.ColorProperty);
            return color.R | (color.G << 8) | (color.B << 16);
        }

        private static void Refresh(Window window)
        {
            var handle = new WindowInteropHelper(window).Handle;
            if (handle == IntPtr.Zero) return;
            try
            {
                CaptionPalette.Apply((bool)window.GetValue(DarkProperty), SystemParameters.HighContrast,
                    ColorRef(window, "Surface"), ColorRef(window, "Ink"),
                    (id, value) => DwmSetWindowAttribute(handle, id, ref value, sizeof(int)) >= 0);
            }
            catch (DllNotFoundException) { }
            catch (EntryPointNotFoundException) { }
            catch (BadImageFormatException) { }
        }

        [DefaultDllImportSearchPaths(DllImportSearchPath.System32)]
        [DllImport("dwmapi.dll", ExactSpelling = true)]
        private static extern int DwmSetWindowAttribute(IntPtr window, int attribute, ref int value, int size);
    }

    internal static class CaptionPalette
    {
        private const int ImmersiveDarkMode = 20, CaptionColor = 35, TextColor = 36;
        private const int SystemDefault = -1; // DWMWA_COLOR_DEFAULT

        internal static void Apply(bool dark, bool highContrast, int surface, int ink, Func<int, int, bool> set)
        {
            // Modern Windows 10 builds can honor dark mode even when the
            // Windows 11 color attributes aren't available. Unsupported
            // attributes return a failed HRESULT and leave the native frame.
            set(ImmersiveDarkMode, dark && !highContrast ? 1 : 0);
            bool colored = set(CaptionColor, highContrast ? SystemDefault : surface);
            set(TextColor, colored && !highContrast ? ink : SystemDefault);
        }
    }
}
