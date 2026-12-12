using Microsoft.Win32;
using System;
using System.ComponentModel;
using System.Diagnostics;
using System.IO;
using System.Windows.Input;
using System.Reflection;
using System.Windows.Controls;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private const string RunKey = @"Software\Microsoft\Windows\CurrentVersion\Run";
        private const string RunName = "byShadow64.Volna";
        private static string RunCommand => "\"" + Assembly.GetExecutingAssembly().Location + "\" --startup";
        private bool startInTray;

        // Only a normal, interactive start may ask the shell to elevate.
        // Neither the child nor Windows sign-in should ever prompt again.
        private static bool ShouldRequestAdmin(bool interactive, bool admin, bool enabled, bool shift)
            => interactive && !admin && enabled && !shift;

        private static bool TryElevatedStartup(string[] args)
        {
            try
            {
                return ShouldRequestAdmin(args.Length == 0, IsElevated(), Preference("AskAdmin"),
                    (Keyboard.Modifiers & ModifierKeys.Shift) != 0) && RequestAdmin();
            }
            catch (Win32Exception) { return false; } // UAC declined or unavailable
            catch (UnauthorizedAccessException) { return false; }
            catch (System.Security.SecurityException) { return false; }
        }

        private static bool RequestAdmin()
        {
            var path = Assembly.GetExecutingAssembly().Location;
            using (var next = Process.Start(new ProcessStartInfo(path, "--elevated") {
                UseShellExecute = true, Verb = "runas", WorkingDirectory = Path.GetDirectoryName(path)
            })) return next != null;
        }

        private static bool IsRegistered(RegistryKey key)
        {
            return String.Equals(key?.GetValue(RunName, null, RegistryValueOptions.DoNotExpandEnvironmentNames)
                as string, RunCommand, StringComparison.OrdinalIgnoreCase);
        }

        // Never start with elevated rights or register arbitrary arguments.
        // Leave values for other applications and other paths untouched.
        private static void Register(RegistryKey key, bool enable)
        {
            if (enable)
            {
                if (RunCommand.Length > 260) throw new PathTooLongException();
                var current = key.GetValue(RunName, null, RegistryValueOptions.DoNotExpandEnvironmentNames);
                if (current != null && !IsRegistered(key))
                    throw new InvalidOperationException();
                key.SetValue(RunName, RunCommand, RegistryValueKind.String);
            }
            else if (IsRegistered(key)) key.DeleteValue(RunName, false);
            if (IsRegistered(key) != enable) throw new IOException();
        }

        private void InitializeStartup()
        {
            var admin = Get<CheckBox>("AskAdmin");
            admin.IsChecked = Preference("AskAdmin");
            admin.Click += (_, args) =>
            {
                if (!Remember("AskAdmin", admin.IsChecked == true))
                {
                    admin.IsChecked = Preference("AskAdmin");
                    Text("ElevationHint", English.T("Не удалось сохранить настройку."));
                }
                else Text("ElevationHint", admin.IsChecked == true
                    ? English.T("Для обычного запуска удерживайте Shift при открытии Волны.")
                    : English.T("Запросить права можно вручную в режиме «Система»."));
            };
            var control = Get<CheckBox>("Startup");
            string detail = English.T("После входа в Windows Волна откроется в трее.");
            void Read()
            {
                try
                {
                    using (var key = Registry.CurrentUser.OpenSubKey(RunKey))
                        control.IsChecked = IsRegistered(key);
                }
                catch (Exception)
                {
                    control.IsEnabled = false;
                    Text("StartupHint", English.T("Не удалось прочитать параметры автозапуска Windows."));
                }
            }
            Read();
            control.Click += (_, args) =>
            {
                string message = detail;
                try
                {
                    using (var key = Registry.CurrentUser.CreateSubKey(RunKey))
                        Register(key, control.IsChecked == true);
                }
                catch (PathTooLongException) { message = English.T("Для автозапуска перенесите Волну в папку с более коротким путём."); }
                catch (InvalidOperationException) { message = English.T("Запись автозапуска занята другой копией Волны."); }
                catch (Exception) { message = English.T("Windows не разрешила изменить автозапуск."); }
                Text("StartupHint", message);
                Read();
            };
        }
    }
}
