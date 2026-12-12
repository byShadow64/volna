using System;

namespace Volna
{
    // One point per one-second tick plus the left edge of the longest range.
    // Time comes from the same monotonic clock as the adapter counters. Missing
    // measurements are NaN: drawing a zero during a gap would invent traffic.
    internal sealed class TrafficHistory
    {
        public readonly struct Point
        {
            public readonly double Time, Download, Upload;
            public Point(double time, double download, double upload)
            {
                Time = time;
                Download = download;
                Upload = upload;
            }
        }

        private readonly Point[] points = new Point[901];
        private int first;
        public int Count { get; private set; }

        public Point this[int index]
        {
            get
            {
                if (index < 0 || index >= Count) throw new ArgumentOutOfRangeException(nameof(index));
                return points[(first + index) % points.Length];
            }
        }

        public void Clear() => first = Count = 0;

        public void Add(double time, double download, double upload)
        {
            if (Count > 0 && time <= this[Count - 1].Time) return;
            while (Count > 0 && (Count == points.Length || this[0].Time < time - 900))
            {
                first = (first + 1) % points.Length;
                Count--;
            }
            points[(first + Count) % points.Length] = new Point(time, download, upload);
            Count++;
        }

        public int Start(double cutoff)
        {
            int index = Count;
            while (index > 0 && this[index - 1].Time >= cutoff) index--;
            return index;
        }

        // All units use the same binary scale as the overview counters.
        public static double Rate(ulong oldLink, ulong link, ulong before, ulong after, double seconds)
        {
            if (link == 0 || link != oldLink || after < before || !(seconds > 0 && seconds <= 5))
                return Double.NaN;
            return (after - before) / seconds;
        }
    }
}
