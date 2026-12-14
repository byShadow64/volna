using Microsoft.Win32;
using System;
using System.ComponentModel;
using System.Diagnostics;
using System.IO;
using System.Windows.Input;
using System.Reflection;
using System.Windows.Automation;
using System.Windows.Controls;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private const string RunKey = @"Software\Microsoft\Windows\CurrentVersion\Run";
        private const string RunName = "byShadow64.Volna";
        private static string RunCommand => "\"" + Assembly.GetExecutingAssembly().Location + "\" --startup";
        private bool startInTray;
        private string startupIssue;
        private bool adminPreferenceFailed;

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
            using (var next = StartAdministrator("--elevated")) return next != null;
        }

        private static Process StartAdministrator(string flags)
        {
            var path = Assembly.GetExecutingAssembly().Location;
            return Process.Start(new ProcessStartInfo(path, flags) {
                UseShellExecute = true, Verb = "runas", WorkingDirectory = Path.GetDirectoryName(path)
            });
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

        // Keep the source text of errors and localize at render time. A language
        // change must not re-read the registry or register another click handler.
        private void RefreshStartupHints()
        {
            var admin = Get<CheckBox>("AskAdmin");
            string elevation = English.T(adminPreferenceFailed ? "Не удалось сохранить настройку." :
                admin.IsChecked == true ? "Для обычного запуска удерживайте Shift при открытии Волны." :
                "Запросить права можно вручную в режиме «Система».");
            string startup = English.T(startupIssue ?? "После входа в Windows Волна откроется в трее.");
            Text("ElevationHint", elevation);
            Text("StartupHint", startup);
            AutomationProperties.SetHelpText(admin, elevation);
            AutomationProperties.SetHelpText(Get<CheckBox>("Startup"), startup);
        }

        private void InitializeStartup()
        {
            var admin = Get<CheckBox>("AskAdmin");
            admin.IsChecked = Preference("AskAdmin");
            admin.Click += (_, args) =>
            {
                adminPreferenceFailed = !Remember("AskAdmin", admin.IsChecked == true);
                if (adminPreferenceFailed) admin.IsChecked = Preference("AskAdmin");
                RefreshStartupHints();
            };
            var control = Get<CheckBox>("Startup");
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
                    startupIssue = "Не удалось прочитать параметры автозапуска Windows.";
                }
                RefreshStartupHints();
            }
            Read();
            control.Click += (_, args) =>
            {
                startupIssue = null;
                try
                {
                    using (var key = Registry.CurrentUser.CreateSubKey(RunKey))
                        Register(key, control.IsChecked == true);
                }
                catch (PathTooLongException) { startupIssue = "Для автозапуска перенесите Волну в папку с более коротким путём."; }
                catch (InvalidOperationException) { startupIssue = "Запись автозапуска занята другой копией Волны."; }
                catch (Exception) { startupIssue = "Windows не разрешила изменить автозапуск."; }
                Read();
            };
        }
    }
}
