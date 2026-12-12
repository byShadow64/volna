using Microsoft.Win32;
using System;
using System.Collections.Generic;
using System.Globalization;
using System.IO;
using System.Linq;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Markup;
using System.Xml.Linq;

namespace Volna
{
    internal static partial class English
    {
        public static bool Enabled { get; set; }
        private static readonly Dictionary<string,string> translations = Build();
        private static readonly Dictionary<string,string> keys = new Dictionary<string,string>();

        private static Dictionary<string,string> Build()
        {
            var map = new Dictionary<string,string>(StringComparer.Ordinal);
            AddNetwork(map);
            AddLayout(map);
            AddUpdates(map);
            map["ИИ"] = "AI";
            map["Язык интерфейса"] = "Language";
            map["Требуется вход"] = "Sign-in required";
            map["Проверка в браузере"] = "Browser check";
            map["Откройте сайт в браузере и войдите в аккаунт."] = "Open the site in a browser and sign in.";
            map["Сайт запрашивает подтверждение в браузере."] = "The site requires verification in a browser.";
            return map;
        }

        public static string T(string ru)
            => Enabled && ru != null && translations.TryGetValue(ru, out var value) ? value : ru;

        public static void LoadPreference()
        {
            Enabled = CultureInfo.CurrentUICulture.TwoLetterISOLanguageName == "en";
            try
            {
                using (var key = Registry.CurrentUser.OpenSubKey(@"Software\byShadow64\Volna"))
                {
                    var value = key?.GetValue("Language") as string;
                    if (value == "en" || value == "ru") Enabled = value == "en";
                }
            }
            catch (Exception) { }
        }

        // Embedded templates are trusted resources. The main window keeps
        // dynamic keys so a language change never tears down a connection.
        public static object Read(Stream source, bool live)
        {
            var doc = XDocument.Load(source, LoadOptions.PreserveWhitespace);
            foreach (var a in doc.Root.DescendantsAndSelf().Attributes())
            {
                string ru = a.Value;
                if (a.Name.LocalName == "Language" && Enabled) a.Value = "en-US";
                if (!translations.ContainsKey(ru)) continue;
                if (!live) { a.Value = T(ru); continue; }
                if (!keys.ContainsKey(ru)) keys.Add(ru, "LanguageString" + keys.Count);
                a.Value = "{DynamicResource " + keys[ru] + "}";
            }
            using (var reader = doc.CreateReader()) return XamlReader.Load(reader);
        }

        public static void Apply(Window window)
        {
            window.Language = XmlLanguage.GetLanguage(Enabled ? "en-US" : "ru-RU");
            foreach (var pair in keys) window.Resources[pair.Value] = T(pair.Key);
        }
    }

    internal sealed partial class Desktop
    {
        private void MarkLanguage()
        {
            Mark("Russian", !English.Enabled);
            Mark("EnglishUI", English.Enabled);
        }

        private async Task SetLanguage(bool english, bool persist)
        {
            if (closing || disconnected || state == null || Busy || English.Enabled == english) return;
            timer.Stop();
            ++generation;
            pending = true;
            Enable("Pages", false);
            var zones = Zones();
            var wasEdited = dnsEdited;
            var windows = windowsDns;
            var selected = Current?.id;
            try
            {
                var reply = await Send(english ? "state-en" : "state-ru");
                if (closing || reply == null) return;
                state = reply.state;
                English.Enabled = english;
                English.Apply(Window);
                MarkLanguage();
                error = "";
                if (persist)
                {
                    try
                    {
                        using (var key = Registry.CurrentUser.CreateSubKey(UpdateSettings))
                            key.SetValue("Language", english ? "en" : "ru", RegistryValueKind.String);
                    }
                    catch (Exception) { error = English.T("Настройка действует до закрытия окна"); }
                }
                reportKey = null;
                if (completedCheckMessage != null) completedCheckMessage = state.message;
                if (lastCheck != null) lastCheck = state.measurements?.LastOrDefault();
                providers["off"] = English.T("Не менять");
                providers["auto"] = English.T("Авто");
                Get<StackPanel>("Zones").Children.Clear();
                dnsRows.Clear();
                MakeDns();
                windowsDns = windows;
                foreach (var row in dnsRows)
                    row.Value.Server.SelectedValue = zones.TryGetValue(row.Key, out var id) ? id : "off";
                dnsEdited = wasEdited;
                if (pingNetwork == networkVersion && pingNetwork >= 0)
                {
                    var stamp = Get<TextBlock>("PingTime").Text;
                    FinishPings();
                    Text("PingTime", stamp);
                }
                Get<StackPanel>("Guide").Children.Clear();
                MakeGuide();
                ConfigureMotion(motionAvailable);
                SetTrafficTip();
                if (updateRequest == null) RefreshUpdateLabel();
                pending = false;
                Choose(browser, selected);
            }
            catch (Exception ex)
            {
                disconnected = true;
                Notice(ex.GetBaseException().Message, true, false);
            }
            finally
            {
                pending = false;
                if (!closing && !disconnected) { Enable("Pages", true); Schedule(); }
            }
        }

        private void RefreshUpdateLabel()
        {
            if (pendingUpdate != null)
                UpdateState(English.T("Версия ") + pendingUpdate.Version + English.T(" установится при выходе"), true);
            else if (manualOffer != null)
                UpdateState(English.T("Доступна ") + manualOffer + English.T(". После загрузки установится при выходе."), true);
            else
                UpdateState(updateRestricted ? English.T("Для установки откройте Волну, удерживая Shift") :
                    English.T("Версия ") + BuildInfo.Version);
        }
    }
}
