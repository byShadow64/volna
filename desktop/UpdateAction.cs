using System;
using System.Reflection;
using System.Runtime.InteropServices;
using System.Text.RegularExpressions;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private bool restartAfterUpdate;
        private string transferOffer, initialOffer;
        private bool CanUpdate => state != null && !Busy && !closing && !disconnected && !preparingElevation;

        private Window CreateUpdateDialog(string version)
        {
            var dialog = CreateDecisionDialog();
            dialog.Title = English.T("Обновление Волны");
            ((TextBlock)dialog.FindName("Question")).Text = English.T("Обновить Волну до версии ") + version + "?";
            ((TextBlock)dialog.FindName("DialogHint")).Text =
                English.T("Волна остановит профиль, отключит свои правила DNS и перезапустится без прав администратора. После обновления подключение можно включить вручную.");
            var later = (Button)dialog.FindName("StopAndExit");
            var install = (Button)dialog.FindName("SendToTray");
            later.Content = English.T("Позже");
            install.Content = English.T("Обновить");
            later.Click += (_, e) => dialog.DialogResult = false;
            install.Click += (_, e) => dialog.DialogResult = true;
            return dialog;
        }

        private async Task UpdateNow()
        {
            string target = pendingUpdate?.Version ?? manualOffer;
            if (target == null || !CanUpdate || decidingClose || updateRequest != null) return;
            decidingClose = true;
            try
            {
                if (CreateUpdateDialog(target).ShowDialog() != true) return;
            }
            finally { decidingClose = false; }
            if (!CanUpdate || target != (pendingUpdate?.Version ?? manualOffer)) return;
            if (updateRestricted)
            {
                transferOffer = ReleaseFeed.OfferKey(target);
                if (transferOffer == null)
                {
                    Navigate("Help");
                    manualOffer = null;
                    UpdateState(English.T("Выпуск изменился. Проверьте обновления заново."));
                    return;
                }
                ExitAfterConfirmation();
                return;
            }
            if (pendingUpdate == null)
            {
                Navigate("Help");
                await CheckUpdates(target);
                if (page != "Help") return;
            }
            if (pendingUpdate?.Version == target) RestartForUpdate();
        }

        private void RestartForUpdate()
        {
            // A new task or user action during download takes precedence.
            if (pendingUpdate == null || !CanUpdate || decidingClose || !Window.IsVisible) return;
            restartAfterUpdate = true;
            ExitAfterConfirmation();
        }

        private static string ReadOfferArgument(string[] args)
            => args.Length == 2 && args[0] == "--update" && Regex.IsMatch(args[1], @"\A[a-f0-9]{64}\z")
                ? args[1] : null;

        private async Task ResumeUpdate()
        {
            Navigate("Help");
            if (updateRestricted)
            {
                UpdateState(English.T("Для установки откройте Волну, удерживая Shift"));
                return;
            }
            await CheckUpdates(null, initialOffer);
            if (page == "Help") RestartForUpdate();
        }

        // Use the interactive desktop's Shell object. It launches only this
        // executable with a fixed verb and a hex hash. The child checks its own
        // rights before downloading, and again before replacing either file.
        [ComImport, Guid("85CB6900-4D95-11CF-960C-0080C7F4EE85"), InterfaceType(ComInterfaceType.InterfaceIsDual)]
        private interface IShellWindows
        {
            void _VtblGap1_8(); // Count through OnActivated in exdisp.h
            [return: MarshalAs(UnmanagedType.IDispatch)]
            object FindWindowSW([In, MarshalAs(UnmanagedType.Struct)] ref object location,
                [In, MarshalAs(UnmanagedType.Struct)] ref object root, int windowClass, out int hwnd, int options);
        }

        private static object DesktopShell()
        {
            var clsid = new Guid("9BA05972-F6A8-11CF-A442-00A0C90A8F39");
            var windows = (IShellWindows)Activator.CreateInstance(Type.GetTypeFromCLSID(clsid, true));
            object location = 0, root = null; // CSIDL_DESKTOP
            int hwnd;
            dynamic desktop = windows.FindWindowSW(ref location, ref root, 8, out hwnd, 1); // SWC_DESKTOP, SWFO_NEEDDISPATCH
            return desktop.Document.Application;
        }

        private void LaunchOrdinaryUpdater()
        {
            try
            {
                dynamic shell = DesktopShell();
                shell.ShellExecute(Assembly.GetExecutingAssembly().Location, "--update " + transferOffer,
                    InstallFolder, "open", 1);
            }
            catch (Exception)
            {
                MessageBox.Show(Window, English.T("Для установки откройте Волну, удерживая Shift"),
                    English.T("Обновление Волны"), MessageBoxButton.OK, MessageBoxImage.Warning);
            }
        }
    }
}
