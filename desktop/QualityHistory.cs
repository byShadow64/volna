using System;
using System.Collections.Generic;
using System.Linq;

namespace Volna
{
    // One point per completed check, never per repaint. Counts represent
    // attempts, not reachable hosts. For failed rows the core returns the
    // time to failure in ms, so only tailMs can contribute to the maximum.
    internal sealed class QualitySample
    {
        public string Time { get; }
        public int Attempts { get; }
        public int Successful { get; }
        public int Median { get; }
        public int Maximum { get; }

        public QualitySample(string time, IEnumerable<Result> rows)
        {
            Time = time;
            var times = new List<int>();
            foreach (var row in rows)
            {
                if (row.attempts <= 0) continue;
                Attempts += row.attempts;
                Successful += row.successes;
                if (row.ok && row.ms > 0) times.Add(row.ms);
                if (row.successes > 0) Maximum = Math.Max(Maximum, row.tailMs);
            }
            times.Sort();
            if (times.Count > 0)
                Median = (times[(times.Count - 1) / 2] + times[times.Count / 2]) / 2;
        }
    }

    // One local, bounded history for the current route. No credentials,
    // error details or response bodies are retained. Nothing is persisted.
    internal sealed class QualityHistory
    {
        public const int Limit = 8;
        private string context;
        private readonly Queue<Dictionary<string, QualitySample>> points = new Queue<Dictionary<string, QualitySample>>();

        public void Clear()
        {
            points.Clear();
            context = null;
        }

        public void Add(string identity, string time, IEnumerable<IGrouping<string, Result>> groups)
        {
            if (context != identity) Clear();
            var point = groups.ToDictionary(g => g.Key, g => new QualitySample(time, g));
            if (point.Count == 0) return;
            context = identity;
            if (points.Count == Limit) points.Dequeue();
            points.Enqueue(point);
        }

        public QualitySample[] Series(string identity, string id) =>
            context == identity ? points.Where(p => p.ContainsKey(id)).Select(p => p[id]).ToArray()
                : Array.Empty<QualitySample>();
    }
}
