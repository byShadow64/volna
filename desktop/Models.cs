using System.Collections.Generic;

namespace Volna
{
    // Wire names match the Go types in internal/panel, internal/app and internal/probe.
    internal sealed class Reply
    {
        public Snapshot state { get; set; }
        public Report ai { get; set; }
        public Dictionary<string, string> families { get; set; }
        public string pac { get; set; }
        public string error { get; set; }
        public bool quit { get; set; }
    }

    internal sealed class ConnectionRisk
    {
        public string kind { get; set; }
        public string service { get; set; }
        public string host { get; set; }
        public int baselineMs { get; set; }
        public int recentMs { get; set; }
        public int misses { get; set; }
        public int samples { get; set; }
    }

    internal sealed class TuneImpact
    {
        public int total { get; set; }
        public int before { get; set; }
        public int after { get; set; }
        public int restored { get; set; }
        public int lost { get; set; }
        public int matched { get; set; }
        public int beforeMs { get; set; }
        public int afterMs { get; set; }
        public int elapsedMs { get; set; }
        public bool dnsChanged { get; set; }
        public bool routesChanged { get; set; }
        public bool repair { get; set; }
    }

    internal sealed class Snapshot
    {
        public string version { get; set; }
        public string engine { get; set; }
        public bool supported { get; set; }
        public bool ready { get; set; }
        public bool proxy { get; set; }
        public string pac { get; set; }
        public string busy { get; set; }
        public string progress { get; set; }
        public string error { get; set; }
        public string message { get; set; }
        public Choice[] Native { get; set; }
        public Choice[] System { get; set; }
        public Selection Initial { get; set; }
        public Selection active { get; set; }
        public Selection plan { get; set; }
        public Report reference { get; set; }
        public Report[] measurements { get; set; }
        public bool autoManaged { get; set; }
        public bool networkSettling { get; set; }
        public bool intermittent { get; set; }
        public int slowChecks { get; set; }
        public string[] autoServices { get; set; }
        public string autoScope { get; set; }
        public string[] autoDns { get; set; }
        public TuneImpact impact { get; set; }
        public ConnectionRisk risk { get; set; }
        public Dictionary<string, string> reserves { get; set; }
        public bool reserveUsed { get; set; }
        public int memoryNetworks { get; set; }
        public int memoryChoices { get; set; }
        public bool memoryHit { get; set; }
        public bool quickCheck { get; set; }
        public string[] tested { get; set; }
        public string best { get; set; }
        public Category[] categories { get; set; }
        public string scope { get; set; }
        public DnsProvider[] dnsProviders { get; set; }
        public Answer[] pings { get; set; }
        public Dictionary<string, Answer> dns { get; set; }
        public Dictionary<string, Answer> preview { get; set; }
    }

    internal sealed class DnsProvider
    {
        public string id { get; set; }
        public string name { get; set; }
        public string kind { get; set; }
        public bool manual { get; set; }
    }

    internal sealed class Choice
    {
        public string id { get; set; }
        public string name { get; set; }
        public string description { get; set; }
        public override string ToString() => name;
    }

    internal sealed class Selection
    {
        public string profile { get; set; }
        public string[] services { get; set; }
        public Dictionary<string, string> routes { get; set; }
    }

    internal sealed class Category
    {
        public string id { get; set; }
        public string name { get; set; }
        public string examples { get; set; }
        public string[] domains { get; set; }
    }

    internal sealed class Answer
    {
        public string provider { get; set; }
        public string backup { get; set; }
        public int ms { get; set; }
        public int passed { get; set; }
        public int total { get; set; }
    }

    internal sealed class Report
    {
        public string profile { get; set; }
        public int passed { get; set; }
        public int total { get; set; }
        public int medianMs { get; set; }
        public Result[] results { get; set; }
    }

    internal sealed class Result
    {
        public Result ipv4 { get; set; }
        public Result ipv6 { get; set; }
        public string service { get; set; }
        public string host { get; set; }
        public string kind { get; set; }
        public bool ok { get; set; }
        public int ms { get; set; }
        public string detail { get; set; }
        public string problem { get; set; }
        public int attempts { get; set; }
        public int successes { get; set; }
        public int tailMs { get; set; }
    }
}
