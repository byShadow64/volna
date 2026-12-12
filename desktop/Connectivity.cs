using System;
using System.Collections.Generic;
using System.Linq;
using System.Net.NetworkInformation;
using System.Windows;
using System.Windows.Controls;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private string observation, checkedAt;
        private int networkVersion, observationVersion;
        private bool networkChanged, outdatedReference, watchingNetwork;
        private Report lastCheck;

        private void WatchNetwork()
        {
            // Observe address changes only. Never read or save addresses, SSIDs
            // or network names, and never run a probe on a new network silently.
            try
            {
                NetworkChange.NetworkAddressChanged += OnAddressChanged;
                watchingNetwork = true;
            }
            catch (NetworkInformationException) { }
        }

        private void StopWatchingNetwork()
        {
            if (watchingNetwork) NetworkChange.NetworkAddressChanged -= OnAddressChanged;
        }

        private void OnAddressChanged(object sender, EventArgs args)
        {
            Window.Dispatcher.InvokeAsync(() =>
            {
                if (closing || disconnected || state == null) return;
                networkVersion++;
                if (state.reference != null) outdatedReference = true;
                if (state.active != null || state.measurements?.Length > 0 || state.dns != null)
                    networkChanged = true;
                Render();
            });
        }

        private void BeginObservation(string action)
        {
            if (action == "cancel")
            {
                if (observation == "dns-ping") pingCancelled = true;
                return;
            }
            if (action == "dns-ping") pingCancelled = false;
            observation = action;
            observationVersion = networkVersion;
            if (action == "start" || action == "stop" || action == "check" ||
                action == "tune" || action == "compare" || action == "dns" || action == "dns-off")
                lastCheck = null;
        }

        // Called only after the backend has finished the action, possibly
        // several polls later. Only an explicit manual start can auto-check.
        private bool CompleteObservation()
        {
            string action = observation;
            observation = null;
            if (action == null || !String.IsNullOrEmpty(error) || !String.IsNullOrEmpty(state.error)) return false;
            if (observationVersion != networkVersion)
            {
                networkChanged = true;
                if (action == "reference") outdatedReference = true;
                return false;
            }
            if (action == "dns-ping") FinishPings();
            if (action == "start" && state.active != null)
                return Get<CheckBox>("AutoCheck").IsChecked == true;
            if (action == "reference" && state.reference != null) outdatedReference = false;
            if (action != "check" && action != "tune" && action != "compare") return false;
            var reports = state.measurements;
            if (reports == null || reports.Length == 0) return false;
            if (action == "check" || !String.IsNullOrEmpty(state.best)) networkChanged = false;
            if (action == "check" || (action == "tune" && Smart(state.best)))
            {
                lastCheck = reports.Last();
                checkedAt = DateTime.Now.ToString("HH:mm:ss");
            }
            return false;
        }

        private void RenderObservation()
        {
            var profile = state.active?.profile ?? "direct";
            if (state.measurements == null || lastCheck?.profile != profile)
                lastCheck = null;
            var report = networkChanged ? null : lastCheck;
            foreach (var id in services)
            {
                var field = Get<TextBlock>(id == "youtube" ? "YoutubeHealth" : "DiscordHealth");
                var items = report?.results.Where(r => r.service == id).ToList();
                bool showing = items != null && items.Count > 0;
                bool active = state.active?.services.Contains(id) == true;
                field.Text = showing ? items.Count(r => r.ok) + "/" + items.Count + " HTTPS" :
                    active && !Busy ? "Нет замера" : "";
                field.ToolTip = showing ? "Последняя проверка в " + checkedAt + " · " + NameOf(profile) : null;
                field.SetResourceReference(TextBlock.ForegroundProperty, !showing ? "Muted" :
                    items.All(r => r.ok) ? "Good" : "Bad");
            }
            var advice = new List<string>();
            if (report != null && !Busy)
            {
                foreach (var group in report.results.Where(r => !r.ok).GroupBy(r => r.problem))
                {
                    var names = group.Select(r => Label(r.service)).Distinct();
                    advice.Add(String.Join(" и ", names) + " · " + NextStep(group.Key));
                }
            }
            Text("Advice", String.Join(Environment.NewLine, advice));
            Show("AdviceBox", advice.Count > 0);
            if (state.measurements?.Length == 1 && !Busy)
            {
                if (networkChanged) Text("Caption", "Замер выполнен до смены сети.");
                else if (report != null) Text("Caption", "HTTPS в " + checkedAt + "   ·   " + NameOf(profile));
            }
        }

        private static string ShortProblem(Result result)
        {
            var code = result.problem ?? "";
            if (code.StartsWith("proxy_", StringComparison.Ordinal)) return "Прокси " + code.Substring(6);
            if (code == "tls") return "Ошибка TLS";
            if (code == "portal") return "Вход в сеть";
            if (code == "blocked") return "Ограничение";
            if (code == "timeout") return "Нет ответа";
            if (code == "network") return "Нет связи";
            return result.detail?.Split('·').Last().Trim() ?? "Ошибка";
        }

        private static string NextStep(string code)
        {
            switch (code)
            {
                case "proxy_403": return "Прокси отклонил запрос. Уточните политику доступа у администратора сети.";
                case "proxy_407": return "Прокси требует входа. Волна не отправляет логины и пароли прокси.";
                case "proxy_502": return "Прокси не смог подключиться к сайту. Проверьте DNS и повторите замер.";
                case "dns": return "Имя сайта не разрешилось. В разделе DNS выберите нужную категорию и нажмите «Только проверить».";
                case "tls": return "Сертификат не прошёл проверку. Сверьте дату и время Windows.";
                case "portal": return "Возможно, требуется вход в сеть. Пройдите его в браузере и повторите замер.";
                case "blocked": return "Страница похожа на уведомление об ограничении доступа. Проверьте сайт в браузере.";
                case "http_403": return "Сервер отклонил запрос. Проверьте, открывается ли сайт в браузере.";
                case "http_429": return "Слишком много запросов. Повторите проверку позже.";
                case "content": case "empty": return "Сайт вернул неожиданные данные. Откройте его в браузере для проверки.";
                case "timeout": return "Истекло время ожидания. Повторите замер и сравните профили.";
                default: return "Проверьте доступ к сайту и повторите замер. Если ошибка сохраняется, сравните профили.";
            }
        }
    }
}
