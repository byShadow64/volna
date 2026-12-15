using System;
using System.Collections.Generic;
using System.Linq;
using System.Net.NetworkInformation;
using System.Threading;
using System.Windows;
using System.Windows.Controls;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private string observation, checkedAt, newTuneChoice;
        private int addressVersion, networkVersion, observationVersion;
        private bool networkChanged, outdatedReference, watchingNetwork, observationCancelled;
        private string completedCheckMessage;
        private bool dnsFeedback, interruptedComparison;
        private Report lastCheck;

        private void WatchNetwork()
        {
            // Coalesce address events. Only a managed session opts into rechecks.
            try
            {
                NetworkChange.NetworkAddressChanged += OnAddressChanged;
                watchingNetwork = true;
            }
            catch (NetworkInformationException) { }
        }

        private void StopWatchingNetwork()
        {
            health.Stop();
            if (resumeWatcher) Microsoft.Win32.SystemEvents.PowerModeChanged -= PowerChanged;
            if (watchingNetwork) NetworkChange.NetworkAddressChanged -= OnAddressChanged;
        }

        private void OnAddressChanged(object sender, EventArgs args)
        {
            // Record arrival on the callback thread. A queued UI update may
            // otherwise invalidate a check started after the network changed.
            Interlocked.Increment(ref addressVersion);
            Window.Dispatcher.InvokeAsync(() =>
            {
                if (closing || disconnected || state == null) return;
                if (!SyncNetwork()) return;
                if (CancelStaleComparison) _ = Exchange("cancel");
                else Render();
            });
        }

        private bool CancelStaleComparison => !pending && !observationCancelled &&
            observationVersion != networkVersion && state.busy == observation &&
            (observation == "compare" || observation == "tune");

        private bool SyncNetwork()
        {
            int current = Volatile.Read(ref addressVersion);
            if (current == networkVersion) return false;
            networkVersion = current;
            ClearMedia();
            qualityHistory.Clear();
            ClearInsights();
            firstFailures.Clear();
            ScheduleHealth(12);
            lastCheck = null;
            if (state.reference != null) outdatedReference = true;
            if (state.autoManaged || state.active != null || state.measurements?.Length > 0 || state.dns != null ||
                observation == "check" || observation == "compare" || observation == "tune")
                networkChanged = true;
            return true;
        }

        private void BeginObservation(string action)
        {
            SyncNetwork();
            if (action == "tune") newTuneChoice = state.autoManaged ? null : Current?.id;
            if (action == "stop") qualityHistory.Clear();
            if (action == "start" || action == "stop" || action == "tune" || action == "compare" ||
                action == "dns" || action == "dns-off") ClearMedia();
            if (action == "cancel")
            {
                observationCancelled = true;
                if (observation == "dns-ping") pingCancelled = true;
                return;
            }
            observationCancelled = false;
            completedCheckMessage = null;
            dnsFeedback = action == "dns-port" || action == "dns-ping" || action == "dns-test";
            if (action == "dns-ping") pingCancelled = false;
            observation = action;
            observationVersion = networkVersion;
            if (action == "start" || action == "stop" || action == "check" ||
                action == "tune" || action == "compare" || action == "dns" || action == "dns-off")
                lastCheck = null;
        }

        // A quick tune only succeeds when all three attempts worked for every
        // selected address. Matching the pairs also rejects duplicate rows.
        private bool CompleteQuickReport()
        {
            var reports = state.measurements;
            if (reports?.Length != 1 || reports[0]?.profile != (state.active?.profile ?? "direct")) return false;
            var report = reports[0];
            var selected = Selected();
            if (state.tested != null && !new HashSet<string>(state.tested).SetEquals(selected)) return false;
            var expected = new HashSet<(string, string)>(selected.SelectMany(id => HostsFor(id).Select(host => (id, host))));
            var seen = new HashSet<(string, string)>();
            // A background repair may keep the active route when a server
            // requests sign-in. Display the refusal without treating it as success.
            return expected.Count > 0 && report.results?.Length == report.total &&
                report.passed == report.results.Count(row => row?.ok == true) &&
                report.results.All(row => row != null && selected.Contains(row.service) && row.attempts == 3 &&
                    ((row.ok && row.successes == 3) || (repairing && !row.ok && row.successes < 3)) &&
                    seen.Add((row.service, row.host))) && expected.IsSubsetOf(seen);
        }

        // Called only after the backend has finished the action, possibly
        // several polls later. Only an explicit manual start can auto-check.
        private bool CompleteObservation()
        {
            SyncNetwork();
            string action = observation;
            observation = null;
            bool failed = !String.IsNullOrEmpty(error) || !String.IsNullOrEmpty(state.error);
            // Screen publishes the baseline and each candidate as it goes. A
            // single row left by a cancelled run is not a live HTTPS check.
            if (action == "check") interruptedComparison = false;
            if (action == "compare" || action == "tune")
                interruptedComparison = state.measurements?.Length > 0 && (observationCancelled || failed);
            bool quick = action == "tune" && state.quickCheck;
            if (quick && (observationCancelled || !CompleteQuickReport()))
            {
                // Reports also renders raw measurements outside the live counters.
                state.measurements = null;
                state.message = null;
                return false;
            }
            // Cancel can reach the core after the new profile was committed.
            // Reflect the running configuration even when its measurements
            // are no longer current. This never starts another connection.
            if (action == "tune" && !quick && !failed && Smart(state.best) &&
                state.plan?.profile == state.best && state.active?.profile == state.best)
            {
                interruptedComparison = false;
                plan = state.plan;
                SelectServices(plan.services);
                Choose(IsBrowser(plan.profile), plan.profile);
            }
            if (action == null || observationCancelled || failed) return false;
            if (observationVersion != networkVersion)
            {
                if (state.active != null || state.measurements?.Length > 0 || state.dns != null)
                    networkChanged = true;
                if (action == "reference") outdatedReference = true;
                return false;
            }
            if ((action == "stop" || action == "dns-off") && state.active == null &&
                state.dns == null && !(state.measurements?.Length > 0)) networkChanged = false;
            if (action == "dns-ping") FinishPings();
            if (action == "start" && state.active != null)
                return Get<CheckBox>("AutoCheck").IsChecked == true;
            if (action == "reference" && state.reference != null) outdatedReference = false;
            if (action != "check" && action != "tune" && action != "compare") return false;
            var reports = state.measurements;
            if (reports == null || reports.Length == 0) return false;
            // The core clears measurements at the start of each probe. A
            // completed probe can legitimately have zero reachable hosts.
            if (action == "check")
            {
                if (reports.Length != 1 || reports[0]?.profile != (state.active?.profile ?? "direct") ||
                    !(reports[0].results?.Length > 0)) return false;
                completedCheckMessage = state.message;
            }
            else if (!quick && !state.memoryHit && (reports.Length < 2 || (action == "compare" && String.IsNullOrEmpty(state.best)))) return false;
            networkChanged = false;
            if (action == "check" || action == "tune")
            {
                // A failed candidate can share its profile ID with the
                // restored plan while using entirely different routes.
                bool restored = action == "tune" && !quick && state.active != null && state.plan == null;
                lastCheck = restored ? null : reports.LastOrDefault(m => m.profile == (state.active?.profile ?? "direct"));
                if (lastCheck == null) return action == "tune" && (state.autoManaged || state.active != null);
                checkedAt = DateTime.Now.ToString("HH:mm:ss");
                RecordQuality();
            }
            return false;
        }

        // A comparison can contain a regional refusal for one route and a
        // successful response for another. Do not generalize that refusal.
        private static IEnumerable<Result> RegionalFailures(IEnumerable<Report> reports) =>
            reports.SelectMany(m => m.results).GroupBy(row => row.host)
                .Where(site => !site.Any(row => row.ok || row.successes > 0))
                .Select(site => site.FirstOrDefault(row => row.problem == "region"))
                .Where(row => row != null);

        private static string SiteLabel(Result row) => row.service == "ai"
            ? AiSites.FirstOrDefault(site => site.Host == row.host).Name ?? row.host
            : Label(row.service);

        private void RenderObservation()
        {
            var profile = state.active?.profile ?? "direct";
            if (state.measurements == null || lastCheck?.profile != profile)
                lastCheck = null;
            var report = lastCheck != null && ResultsVisible(Selected()) ? lastCheck : null;
            foreach (var id in services)
            {
                var field = Get<TextBlock>(ServiceKey(id) + "Health");
                var items = report?.results.Where(r => r.service == id).ToList();
                bool showing = items != null && items.Count > 0;
                bool active = state.active?.services.Contains(id) == true;
                bool webOnly = showing && !items.Any(r => r.kind == "tls" || r.kind == "gateway");
                field.Text = showing ? items.Count(r => r.ok) + "/" + items.Count + (webOnly ? " HTTPS" : "") :
                    active && !Busy ? English.T("Нет замера") : "";
                field.ToolTip = showing ? English.T("Последняя проверка в ") + checkedAt + " · " + NameOf(profile) : null;
                field.SetResourceReference(TextBlock.ForegroundProperty, !showing ? "Muted" :
                    items.All(r => r.ok) ? "Good" : items.All(r => r.ok || r.problem == "region") ? "Accent" : "Bad");
            }
            var advice = new List<string>();
            bool region = false;
            if (!Busy && (report != null || (state.measurements?.Length > 1 && ResultsVisible(Selected()))))
            {
                var failures = report != null ? report.results.Where(r => !r.ok) : RegionalFailures(state.measurements);
                foreach (var group in failures.OrderByDescending(r => r.problem == "region").GroupBy(r => NextStep(r.problem)))
                {
                    if (group.First().problem == "region") region = true;
                    var names = group.Select(SiteLabel).Distinct().ToList();
                    var label = names.Count <= 2 ? String.Join(English.T(" и "), names) :
                        String.Join(", ", names.Take(names.Count - 1)) + English.T(" и ") + names.Last();
                    advice.Add(label + " · " + group.Key);
                }
            }
            if (report != null && state.slowChecks > 0 && health.IsEnabled &&
                health.Interval == TimeSpan.FromSeconds(15) && CanRepair())
                advice.Add(English.T("Задержка выросла. Волна повторит замер."));
            // Explain explicit policy refusals before suggesting another check.
            var box = Get<Border>("AdviceBox");
            Grid.SetRow(box, region ? 0 : 2);
            box.Margin = region ? new Thickness(0,0,0,12) : new Thickness(0,12,0,0);
            Text("Advice", String.Join(Environment.NewLine, advice));
            Show("AdviceBox", advice.Count > 0);
            if (state.measurements?.Length == 1 && !Busy && report != null)
                Text("Caption", English.T("Последняя проверка в ") + checkedAt + "   ·   " + NameOf(profile));
        }

        internal static string ShortProblem(Result result)
        {
            var code = result.problem ?? "";
            if (code.StartsWith("proxy_", StringComparison.Ordinal)) return English.T("Прокси ") + code.Substring(6);
            if (code == "proxy") return "HTTPS_PROXY";
            if (code == "dns") return "DNS";
            if (code == "proxyAuth" || code == "proxyConfig") return "HTTPS_PROXY";
            if (code == "empty" || code == "content") return English.T("Ошибка ответа");
            if (code == "login") return English.T("Требуется вход");
            if (code == "challenge") return English.T("Проверка в браузере");
            if (code == "region") return English.T("Регион");
            if (code == "tls") return English.T("Ошибка TLS");
            if (code == "portal") return English.T("Вход в сеть");
            if (code == "blocked") return English.T("Ограничение");
            if (code == "timeout") return English.T("Нет ответа");
            if (code == "network") return English.T("Нет связи");
            return result.detail?.Split('·').Last().Trim() ?? English.T("Ошибка");
        }

        internal static string NextStep(string code)
        {
            switch (code)
            {
                case "login": return English.T("Откройте сайт в браузере и войдите в аккаунт.");
                case "challenge": return English.T("Сайт запрашивает подтверждение в браузере.");
                case "region": return English.T("Сервис сообщает о недоступности в регионе. DNS и обычный профиль подключения не меняют внешний IP-адрес.");
                case "proxy": return English.T("Для сайта задан прокси. Прямая проверка пропущена.");
                case "proxyAuth": return English.T("Уберите учётные данные из адреса HTTPS_PROXY. Прокси с авторизацией не поддерживается.");
                case "proxyConfig": return English.T("Проверьте адрес прокси в HTTPS_PROXY.");
                case "proxy_403": return English.T("Прокси отклонил запрос. Уточните политику доступа у администратора сети.");
                case "proxy_407": return English.T("Прокси требует входа. Волна не отправляет логины и пароли прокси.");
                case "proxy_502": return English.T("Прокси не смог подключиться к сайту. Проверьте DNS и повторите замер.");
                case "dns": return English.T("Имя сайта не разрешилось. В разделе DNS выберите нужную категорию и нажмите «Только проверить».");
                case "tls": return English.T("Сертификат не прошёл проверку. Сверьте дату и время Windows.");
                case "portal": return English.T("Возможно, требуется вход в сеть. Пройдите его в браузере и повторите замер.");
                case "blocked": return English.T("Страница похожа на уведомление об ограничении доступа. Проверьте сайт в браузере.");
                case "http_403": return English.T("Сервер отклонил запрос. Проверьте, открывается ли сайт в браузере.");
                case "http_429": return English.T("Слишком много запросов. Повторите проверку позже.");
                case "content": case "empty": return English.T("Сайт вернул неожиданные данные. Откройте его в браузере для проверки.");
                case "timeout": return English.T("Истекло время ожидания. Повторите замер и сравните профили.");
                default: return English.T("Проверьте доступ к сайту и повторите замер. Если ошибка сохраняется, сравните профили.");
            }
        }
    }
}
