using System;
using System.Reflection;
using System.Runtime.InteropServices;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Interop;
using System.Windows.Markup;
using System.Windows.Threading;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private TrayIcon tray;
        private bool decidingClose, exitRequested;

        private Window CreateDecisionDialog()
        {
            Window dialog;
            using (var stream = Assembly.GetExecutingAssembly().GetManifestResourceStream("CloseDialog.xaml"))
                dialog = (Window)English.Read(stream, false);
            dialog.Owner = Window;
            foreach (var key in new object[] { "Surface", "Line", "Soft", "Ink", "Muted", "Accent",
                                               "Brand", "Tint", typeof(Button), "Primary" })
                dialog.Resources[key] = Window.FindResource(key);
            return dialog;
        }

        private Window CreateCloseDialog()
        {
            var dialog = CreateDecisionDialog();
            ((Button)dialog.FindName("StopAndExit")).Click += (_, e) => dialog.DialogResult = true;
            return dialog;
        }

        private bool ConfirmClose()
        {
            if (exitRequested) return true;
            if (decidingClose) return false;
            decidingClose = true;
            bool deferred = false;
            try
            {
                var dialog = CreateCloseDialog();
                bool hide = false;
                ((Button)dialog.FindName("SendToTray")).Click += (_, e) =>
                {
                    hide = true;
                    dialog.DialogResult = false;
                };
                if (dialog.ShowDialog() == true) return true;
                if (!hide) return false;

                // WPF disallows Hide while the original Closing event is on the stack.
                Window.Dispatcher.InvokeAsync(() =>
                {
                    try
                    {
                        if (!closing && !finished && !HideToTray())
                            MessageBox.Show(Window, English.T("Область уведомлений Windows недоступна. Окно останется открытым."),
                                English.T("Волна"), MessageBoxButton.OK, MessageBoxImage.Information);
                    }
                    finally { decidingClose = false; }
                });
                deferred = true;
                return false;
            }
            finally { if (!deferred) decidingClose = false; }
        }

        private bool HideToTray()
        {
            if (closing || finished) return false;
            try
            {
                if (tray == null)
                {
                    tray = new TrayIcon();
                    if (!tray.Add(Window, RestoreFromTray, ExitFromTray))
                    {
                        DisposeTray();
                        return false;
                    }
                }
                if (Window.IsVisible) Window.Hide();
                return true;
            }
            catch (Exception)
            {
                DisposeTray();
                return false;
            }
        }

        private void RestoreFromTray()
        {
            if (closing || finished) return;
            if (!Window.IsVisible) Window.Show();
            if (Window.WindowState == WindowState.Minimized) Window.WindowState = WindowState.Normal;
            DisposeTray();
            Window.Activate();
        }

        private void ExitFromTray() => ExitAfterConfirmation();

        private void ExitAfterConfirmation()
        {
            if (closing || finished || decidingClose) return;
            exitRequested = true;
            try { Window.Close(); }
            finally { exitRequested = false; }
        }

        private void DisposeTray()
        {
            tray?.Dispose();
            tray = null;
        }

        // Shell_NotifyIcon reports whether Explorer actually accepted the icon.
        // Hiding the only window on a failed registration would strand the user.
        private sealed class TrayIcon : IDisposable
        {
            private const uint AddIcon = 0, DeleteIcon = 2, Message = 0x8000 + 74;
            private const int LeftUp = 0x202, RightUp = 0x205, KeySelect = 0x401;
            private readonly DispatcherTimer watch = new DispatcherTimer { Interval = TimeSpan.FromSeconds(5) };
            private System.Drawing.Icon image;
            private HwndSource source;
            private HwndSourceHook hook;
            private IconData data;
            private bool registered;

            public bool Add(Window owner, Action open, Action exit)
            {
                IntPtr shell = FindWindow("Shell_TrayWnd", null);
                if (shell == IntPtr.Zero) return false;
                IntPtr handle = new WindowInteropHelper(owner).EnsureHandle();
                source = HwndSource.FromHwnd(handle);
                image = System.Drawing.Icon.ExtractAssociatedIcon(Assembly.GetExecutingAssembly().Location);
                if (source == null || image == null) return false;
                data = new IconData {
                    Size = Marshal.SizeOf(typeof(IconData)), Window = handle, Id = 1,
                    Flags = 1 | 2 | 4, Callback = Message, Icon = image.Handle, Tip = English.T("Волна")
                };
                hook = (IntPtr hwnd, int msg, IntPtr id, IntPtr code, ref bool handled) =>
                {
                    if (!registered || msg != Message || id.ToInt64() != data.Id) return IntPtr.Zero;
                    handled = true;
                    int action = code.ToInt32();
                    if (action == LeftUp || action == KeySelect || action == RightUp)
                        owner.Dispatcher.InvokeAsync(() =>
                        {
                            if (!registered) return;
                            int choice = action == RightUp ? ShowMenu(handle) : 1;
                            if (!registered) return;
                            if (choice == 1) open();
                            if (choice == 2) exit();
                        });
                    return IntPtr.Zero;
                };
                source.AddHook(hook);
                registered = Shell_NotifyIcon(AddIcon, ref data);
                if (!registered) return false;
                // Explorer may restart while an elevated window cannot receive
                // its TaskbarCreated broadcast. Restore the window in that case.
                watch.Tick += (_, e) => { if (registered && shell != FindWindow("Shell_TrayWnd", null)) open(); };
                watch.Start();
                return true;
            }

            public void Dispose()
            {
                watch.Stop();
                if (registered) Shell_NotifyIcon(DeleteIcon, ref data);
                registered = false;
                if (hook != null && !source.IsDisposed) source.RemoveHook(hook);
                image?.Dispose();
            }

            private static int ShowMenu(IntPtr owner)
            {
                if (!GetCursorPos(out var cursor)) return 1;
                IntPtr menu = CreatePopupMenu();
                if (menu == IntPtr.Zero) return 1;
                try
                {
                    if (!AppendMenu(menu, 0, new UIntPtr(1), English.T("Открыть Волну")) ||
                        !AppendMenu(menu, 0, new UIntPtr(2), English.T("Остановить и закрыть"))) return 1;
                    SetForegroundWindow(owner);
                    // TPM_RETURNCMD | TPM_NONOTIFY | TPM_RIGHTBUTTON
                    return TrackPopupMenuEx(menu, 0x182, cursor.X, cursor.Y, owner, IntPtr.Zero);
                }
                finally
                {
                    DestroyMenu(menu);
                    PostMessage(owner, 0, IntPtr.Zero, IntPtr.Zero);
                }
            }

            [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
            private struct IconData
            {
                public int Size;
                public IntPtr Window;
                public uint Id, Flags, Callback;
                public IntPtr Icon;
                [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 128)] public string Tip;
                public uint State, StateMask;
                [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 256)] public string Info;
                public uint Version;
                [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 64)] public string InfoTitle;
                public uint InfoFlags;
                public Guid Guid;
                public IntPtr Balloon;
            }

            [StructLayout(LayoutKind.Sequential)]
            private struct CursorPoint { public int X, Y; }

            [DllImport("shell32.dll", CharSet = CharSet.Unicode)]
            private static extern bool Shell_NotifyIcon(uint action, ref IconData icon);
            [DllImport("user32.dll", CharSet = CharSet.Unicode)]
            private static extern IntPtr FindWindow(string name, string title);
            [DllImport("user32.dll")] private static extern bool GetCursorPos(out CursorPoint point);
            [DllImport("user32.dll")] private static extern IntPtr CreatePopupMenu();
            [DllImport("user32.dll", CharSet = CharSet.Unicode)]
            private static extern bool AppendMenu(IntPtr menu, uint flags, UIntPtr id, string label);
            [DllImport("user32.dll")] private static extern bool SetForegroundWindow(IntPtr window);
            [DllImport("user32.dll")]
            private static extern int TrackPopupMenuEx(IntPtr menu, uint flags, int x, int y, IntPtr owner, IntPtr parameters);
            [DllImport("user32.dll")] private static extern bool DestroyMenu(IntPtr menu);
            [DllImport("user32.dll", CharSet = CharSet.Unicode)]
            private static extern bool PostMessage(IntPtr window, uint message, IntPtr w, IntPtr l);
        }
    }
}
