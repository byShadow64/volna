using System;
using System.Collections.Generic;
using System.Linq;
using System.Windows.Controls;

namespace Volna
{
    internal sealed partial class Desktop
    {
        // Only paired measurements enter this list. No hosts, network keys,
        // reports or connection settings are attached to a historical entry.
        private readonly List<(DateTime At, TuneImpact Data, bool Reserve)> comparisons =
            new List<(DateTime, TuneImpact, bool)>();
        private int insightVersion = -1, riskVersion = -1;
        private bool? historyLanguage;

        private void InitializeInsights()
        {
            On("HomeResults", () => Navigate("Diagnostics"));
            Get<ComboBox>("ImpactHistory").SelectionChanged += (_, args) => RenderComparison();
        }

        private void ClearInsights()
        {
            comparisons.Clear();
            historyLanguage = null;
            insightVersion = riskVersion = -1;
        }

        private void FinishInsight(string action)
        {
            if (!String.IsNullOrEmpty(error) || !String.IsNullOrEmpty(state.error)) return;
            if (action == "forget-networks") { ClearInsights(); return; }
            if (observationCancelled || observationVersion != VolatileNetwork || networkChanged) return;
            // A recheck on a new network can find a current risk, but it does
            // not revalidate the previous network's saved profile or standby.
            if (action == "check" && checkingHealth && lastCheck != null && state.autoManaged)
                riskVersion = observationVersion;
            if (action != "tune") return;
            insightVersion = riskVersion = observationVersion;
            // A confirmed DNS repair can keep the process alive and return
            // just the final report. Ordinary quick checks have no change.
            if (state.impact == null || state.quickCheck && !(repairing && lastCheck != null &&
                state.impact.repair && state.impact.dnsChanged && !state.impact.routesChanged)) return;
            Get<ComboBox>("ImpactHistory").SelectedIndex = -1;
            comparisons.Insert(0, (DateTime.Now, state.impact, state.reserveUsed));
            if (comparisons.Count > 8) comparisons.RemoveAt(8);
            historyLanguage = null;
        }

        private static string RouteTitle(string id) =>
            AiSites.FirstOrDefault(site => site.Key == id).Name ?? ServiceLabel(id);

        private static string RiskText(ConnectionRisk risk)
        {
            if (risk == null) return "";
            string label = ServiceLabel(risk.service) + "  ·  ";
            if (risk.kind == "latency")
                return label + (English.Enabled ? "Rising latency" : "Задержка растёт") + "  " +
                    risk.baselineMs + " → " + risk.recentMs + English.T(" мс");
            if (risk.kind == "misses")
                return label + (English.Enabled ? "Failed checks" : "Неудачные проверки") + "  " +
                    risk.misses + English.T(" из ") + risk.samples;
            return "";
        }

        private void RenderInsights()
        {
            bool en = English.Enabled;
            Text("MemorySummary", (en ? "Networks" : "Сетей") + "  " + state.memoryNetworks +
                (en ? "    ·    Configurations" : "    ·    Наборов настроек") + "  " + state.memoryChoices);
            int current = VolatileNetwork;
            bool live = !Busy && !networkChanged && insightVersion == current && state.autoManaged;
            string warning = RiskText(!networkChanged && riskVersion == current && CanRepair() ? state.risk : null);
            Text("HomeRisk", warning);
            Show("HomeRisk", warning.Length != 0);
            Text("InsightRisk", warning.Length == 0 ? "" : warning +
                (en ? "  ·  Earlier recheck scheduled" : "  ·  Следующая проверка раньше обычного"));
            Show("InsightRisk", warning.Length != 0);
            bool reserve = live && state.reserves?.Count > 0;
            Text("InsightStandby", !reserve ? "" : (en ? "Standby now" : "Текущий резерв") + "    " +
                String.Join("    ·    ", state.reserves.OrderBy(x => x.Key, StringComparer.Ordinal)
                    .Select(x => RouteTitle(x.Key) + " — " + NameOf(x.Value))));
            Show("InsightStandby", reserve);
            Text("InsightMemory", live && state.memoryHit ?
                (en ? "Saved profile verified" : "Сохранённый профиль проверен") : "");
            Show("InsightMemory", live && state.memoryHit);
            bool measured = comparisons.Count != 0;
            bool available = measured || reserve || warning.Length != 0 || live && state.memoryHit;
            Show("HomeResults", available);
            Show("InsightCard", available);
            Show("ImpactHistory", measured);
            Show("ImpactMetrics", measured);
            if (historyLanguage == en) return;
            historyLanguage = en;
            var picker = Get<ComboBox>("ImpactHistory");
            int selected = picker.SelectedIndex;
            picker.Items.Clear();
            foreach (var record in comparisons)
            {
                string kind = record.Reserve ? (en ? "Standby" : "Резерв") :
                    record.Data.repair ? (en ? "Repair" : "Исправление") : (en ? "Tune" : "Подбор");
                picker.Items.Add(record.At.ToString("HH:mm:ss") + "   ·   " + kind);
            }
            if (measured) picker.SelectedIndex = selected >= 0 && selected < comparisons.Count ? selected : 0;
        }

        private void RenderComparison()
        {
            int index = Get<ComboBox>("ImpactHistory").SelectedIndex;
            if (index < 0 || index >= comparisons.Count) return;
            var m = comparisons[index].Data;
            bool en = English.Enabled;
            Text("ImpactPassed", m.before + " → " + m.after + " / " + m.total);
            Text("ImpactRecovered", m.restored.ToString());
            Text("ImpactLatency", m.matched == 0 ? "—" : m.beforeMs + " → " + m.afterMs + English.T(" мс"));
            string method = m.routesChanged ? (en ? "Profile" : "Профиль") + (m.dnsChanged ? " + DNS" : "") : "DNS";
            Text("ImpactDetails", method + "   ·   " + Math.Max(1, (m.elapsedMs + 999) / 1000) + (en ? " s" : " с") +
                (en ? "   ·   Lost  " : "   ·   Потеряно  ") + m.lost +
                (en ? "   ·   Still unavailable  " : "   ·   По-прежнему недоступно  ") + (m.total - m.after - m.lost));
            Text("ImpactSample", m.matched == 0 ?
                (en ? "No matching responses to compare latency." : "Нет общих ответов для сравнения задержки.") :
                (en ? "Median for addresses that responded both times" : "Медиана по адресам, ответившим оба раза") + "  ·  " + m.matched);
        }
    }
}
