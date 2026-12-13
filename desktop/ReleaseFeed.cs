using System;
using System.Collections.Generic;
using System.IO;
using System.IO.Compression;
using System.Linq;
using System.Net;
using System.Net.Http;
using System.Runtime.Serialization;
using System.Runtime.Serialization.Json;
using System.Security.Cryptography;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading;
using System.Threading.Tasks;

namespace Volna
{
    internal sealed class UpdatePayload
    {
        public string Version;
        public byte[] Desktop;
        public byte[] Core;
    }

    // Only the two verified executable images leave this class. Never load an
    // assembly, extract a path or run code while validating a remote package.
    internal static class ReleaseFeed
    {
        private const string Api = "https://api.github.com/repos/byShadow64/volna/releases/";
        private const string Repository = "https://github.com/byShadow64/volna/releases/";
        private const string Checksums = "SHA256SUMS.txt";
        private const string DesktopFile = "Volna.exe";
        private const string CoreFile = "app/Volna.Core.exe";
        private const int MiB = 1024 * 1024;
        private const int ArchiveLimit = 24 * MiB;
        private const int ChecksumsLimit = 4096;
        private static readonly object OfferLock = new object();
        private static Release offered;

        public static async Task<string> LatestAsync(string current, CancellationToken token)
        {
            var release = await Guarded(15, token, FetchRelease).ConfigureAwait(false);
            lock (OfferLock)
            {
                // A cancelled check must not replace a later manual offer.
                token.ThrowIfCancellationRequested();
                offered = Newer(current, release.Version) ? release : null;
                return offered?.Version;
            }
        }

        // Explorer starts a fresh, ordinary process. Carry across only a hash
        // of the approved metadata, never a path, URL or unverified payload.
        public static string OfferKey(string version)
        {
            lock (OfferLock)
            {
                var r = offered;
                if (r == null || version != r.Version) return null;
                return Key(r);
            }
        }

        private static string Key(Release r) => Digest(Encoding.ASCII.GetBytes(FormattableString.Invariant(
            $"{r.Version}|{r.id}|{r.Archive.id}|{r.Archive.size}|{r.Archive.digest}|{r.Hashes.id}|{r.Hashes.size}|{r.Hashes.digest}")));

        // The helper has no in-memory offer. Revalidate the exact release
        // approved by the desktop with one metadata request, not two.
        public static Task<UpdatePayload> DownloadApprovedAsync(string current, string key, CancellationToken token)
        {
            return Guarded(90, token, async (client, ct) =>
            {
                var release = await FetchRelease(client, ct).ConfigureAwait(false);
                Require(Newer(current, release.Version) && Key(release) == key);
                return await DownloadImages(client, release, ct).ConfigureAwait(false);
            });
        }

        public static Task<UpdatePayload> PrepareAsync(string root, string current, string key, CancellationToken token)
        {
            return Guarded(90, token, async (client, ct) =>
            {
                var release = await FetchRelease(client, ct).ConfigureAwait(false);
                Require(Newer(current, release.Version) && Key(release) == key);
                await VerifyPublication(client, release, ct).ConfigureAwait(false);
                byte[] hashes, zip;
                if (UpdateCache.Read(root, key, (int)release.Hashes.size, (int)release.Archive.size, out hashes, out zip) &&
                    Digest(hashes) == release.Hashes.digest.Substring(7) && Digest(zip) == release.Archive.digest.Substring(7))
                    return Verify(release, hashes, zip, ct);

                hashes = await Fetch(client, release.Hashes.download, (int)release.Hashes.size, ct).ConfigureAwait(false);
                CheckAsset(release.Hashes, hashes);
                zip = await Fetch(client, release.Archive.download, (int)release.Archive.size, ct).ConfigureAwait(false);
                var package = Verify(release, hashes, zip, ct);
                ct.ThrowIfCancellationRequested();
                UpdateCache.Save(root, key, hashes, zip);
                return package;
            });
        }

        public static Task<bool> IsCurrentAsync(string key, CancellationToken token)
        {
            return Guarded(15, token, async (client, ct) =>
                Key(await FetchRelease(client, ct).ConfigureAwait(false)) == key);
        }

        public static async Task<UpdatePayload> DownloadAsync(string current, string expected, CancellationToken token)
        {
            Release original;
            lock (OfferLock)
            {
                token.ThrowIfCancellationRequested();
                if (offered == null || offered.Version != expected)
                    throw new InvalidOperationException(English.T("Выпуск изменился. Проверьте обновления заново."));
                // Keep the offer available after a transient failure. Every
                // attempt revalidates the original metadata before downloading.
                original = offered;
            }
            var package = await Guarded(90, token, async (client, ct) =>
            {
                var release = await FetchRelease(client, ct).ConfigureAwait(false);
                CheckOffer(original, release, current, expected);
                return await DownloadImages(client, release, ct).ConfigureAwait(false);
            }).ConfigureAwait(false);
            lock (OfferLock)
                if (ReferenceEquals(offered, original)) offered = null;
            return package;
        }

        private static async Task<UpdatePayload> DownloadImages(HttpClient client, Release release, CancellationToken ct)
        {
            await VerifyPublication(client, release, ct).ConfigureAwait(false);
            var hashes = await Fetch(client, release.Hashes.download, (int)release.Hashes.size, ct).ConfigureAwait(false);
            CheckAsset(release.Hashes, hashes);
            var archive = await Fetch(client, release.Archive.download, (int)release.Archive.size, ct).ConfigureAwait(false);
            return Verify(release, hashes, archive, ct);
        }

        internal sealed class VerificationFailure : InvalidOperationException
        {
            public VerificationFailure() : base(English.T("Не удалось подтвердить версию или целостность выпуска. Проверьте обновления заново.")) { }
        }

        private static async Task<T> Guarded<T>(int seconds, CancellationToken token,
            Func<HttpClient, CancellationToken, Task<T>> action)
        {
            using (var deadline = CancellationTokenSource.CreateLinkedTokenSource(token))
            using (var client = new HttpClient(new HttpClientHandler {
                AllowAutoRedirect = false, UseCookies = false, UseProxy = false,
                UseDefaultCredentials = false, AutomaticDecompression = DecompressionMethods.None
            }))
            {
                client.DefaultRequestHeaders.UserAgent.ParseAdd("Volna-Updater");
                deadline.CancelAfter(TimeSpan.FromSeconds(seconds));
                try
                {
                    deadline.Token.ThrowIfCancellationRequested();
                    var result = await action(client, deadline.Token).ConfigureAwait(false);
                    deadline.Token.ThrowIfCancellationRequested();
                    return result;
                }
                catch (Exception ex)
                {
                    // Neither the signed CDN URL nor response content is safe
                    // to propagate to callers, including via InnerException.
                    token.ThrowIfCancellationRequested();
                    if (deadline.IsCancellationRequested)
                        throw new TimeoutException(English.T("GitHub не ответил вовремя. Повторите попытку позже."));
                    if (ex is ResponseError)
                        throw new InvalidOperationException(ex.Message);
                    if (ex is HttpRequestException || ex is WebException || ex is IOException)
                        throw new InvalidOperationException(English.T("Не удалось получить обновление с GitHub. Повторите попытку позже."));
                    throw new VerificationFailure();
                }
            }
        }

        private static bool IsAssetRedirect(Uri uri) =>
            uri != null && uri.IsAbsoluteUri && uri.Scheme == "https" && uri.IsDefaultPort &&
            uri.Host == "release-assets.githubusercontent.com" && uri.UserInfo.Length == 0 &&
            uri.Fragment.Length == 0 && uri.AbsolutePath.StartsWith("/github-production-release-asset/", StringComparison.Ordinal);

        private sealed class ResponseError : Exception
        {
            public readonly int Delay;
            public ResponseError(string message, int delay = 0) : base(message) { Delay = delay; }
        }

        private static ResponseError Failure(HttpResponseMessage response)
        {
            int status = (int)response.StatusCode;
            var headers = response.Headers;
            var retry = headers.RetryAfter;
            bool depleted = headers.TryGetValues("X-RateLimit-Remaining", out var values) && values.Contains("0");
            bool limited = status == 429 || (status == 403 && (retry != null || depleted));
            string code = " (HTTP " + status + "). ";
            string message = limited
                ? English.T("GitHub ограничил число запросов") + code + English.T("Проверьте обновления позже.")
                : English.T("Ошибка ответа GitHub") + code + English.T("Повторите попытку позже.");
            bool transient = status == 408 || status == 500 || status == 502 || status == 503 || status == 504;
            // Never ignore Retry-After or poll a depleted API quota.
            if (depleted || (!transient && !limited)) return new ResponseError(message);
            if (retry == null)
                return new ResponseError(message, limited || headers.Contains("Retry-After") ? 0 : 1000);
            var wait = retry.Delta ?? (retry.Date.Value - DateTimeOffset.UtcNow);
            return new ResponseError(message, wait.TotalSeconds > 3 ? 0 : (int)Math.Max(1000, Math.Ceiling(wait.TotalMilliseconds)));
        }

        private static bool TemporaryNetworkFailure(Exception error)
        {
            for (; error != null; error = error.InnerException)
            {
                if (!(error is WebException web)) continue;
                switch (web.Status)
                {
                    case WebExceptionStatus.Timeout:
                    case WebExceptionStatus.ConnectFailure:
                    case WebExceptionStatus.ConnectionClosed:
                    case WebExceptionStatus.ReceiveFailure:
                    case WebExceptionStatus.SendFailure:
                    case WebExceptionStatus.KeepAliveFailure:
                    case WebExceptionStatus.NameResolutionFailure:
                        return true;
                }
            }
            return false;
        }

        private static async Task<byte[]> Fetch(HttpClient client, string url, int limit, CancellationToken token)
        {
            // One retry per file, within the original time budget. Restart from
            // the canonical URL so all redirect checks run again.
            int delay;
            try { return await FetchOnce(client, url, limit, token).ConfigureAwait(false); }
            catch (ResponseError ex) when (ex.Delay > 0) { delay = ex.Delay; }
            catch (Exception ex) when (TemporaryNetworkFailure(ex)) { delay = 1000; }
            await Task.Delay(delay, token).ConfigureAwait(false);
            return await FetchOnce(client, url, limit, token).ConfigureAwait(false);
        }

        private static async Task<byte[]> FetchOnce(HttpClient client, string url, int limit, CancellationToken token)
        {
            // The API is never redirected. A canonical browser_download_url
            // may redirect exactly once, to GitHub's HTTPS release asset CDN.
            var target = new Uri(url);
            for (int hop = 0; ; hop++)
            {
                using (var response = await client.GetAsync(target, HttpCompletionOption.ResponseHeadersRead, token).ConfigureAwait(false))
                using (token.Register(response.Dispose))
                {
                    int status = (int)response.StatusCode;
                    if (status == 301 || status == 302 || status == 303 || status == 307 || status == 308)
                    {
                        target = response.Headers.Location;
                        Require(hop == 0 && url.StartsWith(Repository + "download/", StringComparison.Ordinal) && IsAssetRedirect(target));
                        continue;
                    }
                    if (status != 200) throw Failure(response);
                    Require(response.Content.Headers.ContentLength.GetValueOrDefault() <= limit);
                    using (var input = await response.Content.ReadAsStreamAsync().ConfigureAwait(false))
                    using (var output = new MemoryStream())
                    {
                        byte[] buffer = new byte[65536];
                        int n;
                        while ((n = await input.ReadAsync(buffer, 0, buffer.Length, token).ConfigureAwait(false)) > 0)
                        {
                            Require(output.Length + n <= limit);
                            output.Write(buffer, 0, n);
                        }
                        return output.ToArray();
                    }
                }
            }
        }

        private static void Require(bool condition)
        {
            if (!condition) throw new InvalidDataException(English.T("Проверка выпуска не пройдена."));
        }

        private static Version NumericVersion(string text)
        {
            Version number;
            Require(Version.TryParse(text, out number) && number.Build >= 0 && number.Revision == -1 &&
                number.Major < 65535 && number.Minor < 65535 && number.Build < 65535 && number.ToString() == text);
            return number;
        }

        private static bool Newer(string current, string next) => NumericVersion(next) > NumericVersion(current);

        [DataContract]
        private sealed class Actor
        {
            [DataMember(IsRequired = true)] public string login { get; set; }
            [DataMember(IsRequired = true)] public long id { get; set; }
            [DataMember(IsRequired = true)] public string type { get; set; }

            public bool IsActions => login == "github-actions[bot]" && id == 41898282 && type == "Bot";
        }

        [DataContract]
        private sealed class Asset
        {
            [DataMember(IsRequired = true)] public long id { get; set; }
            [DataMember(IsRequired = true)] public string name { get; set; }
            [DataMember(IsRequired = true)] public Actor uploader { get; set; }
            [DataMember(IsRequired = true)] public string url { get; set; }
            [DataMember(IsRequired = true, Name = "browser_download_url")] public string download { get; set; }
            [DataMember(IsRequired = true)] public long size { get; set; }
            [DataMember(IsRequired = true)] public string digest { get; set; }
            [DataMember(IsRequired = true)] public string state { get; set; }

            public bool Matches(Asset other) => id == other.id && digest == other.digest && size == other.size;
        }

        [DataContract]
        private sealed class Release
        {
            [DataMember(IsRequired = true)] public long id { get; set; }
            [DataMember(IsRequired = true)] public string url { get; set; }
            [DataMember(IsRequired = true)] public string html_url { get; set; }
            [DataMember(IsRequired = true)] public Actor author { get; set; }
            [DataMember(IsRequired = true)] public bool draft { get; set; }
            [DataMember(IsRequired = true)] public bool prerelease { get; set; }
            [DataMember(IsRequired = true)] public string tag_name { get; set; }
            [DataMember(IsRequired = true)] public Asset[] assets { get; set; }

            public string Version => tag_name.Substring(1);
            public Asset Archive, Hashes;
        }

        private static async Task<Release> FetchRelease(HttpClient client, CancellationToken token)
        {
            var metadata = await Fetch(client, Api + "latest", 256 * 1024, token).ConfigureAwait(false);
            return ParseRelease(metadata);
        }

        private static async Task VerifyPublication(HttpClient client, Release release, CancellationToken token)
        {
            // Historical packages are downloaded only by the live compatibility
            // test. Production always requires a strictly newer version.
            if (!Newer("0.3.1", release.Version)) return;
            var url = "https://api.github.com/repos/byShadow64/volna/commits?sha=release-manifests-v1" +
                "&path=manifests/" + release.tag_name + ".txt&per_page=1";
            var log = await Fetch(client, url, 65536, token).ConfigureAwait(false);
            CheckPublication(log, release);
        }

        private static void CheckPublication(byte[] log, Release release)
        {
            // ParseRelease has already validated the canonical tag and both
            // asset digests. Verify the signed digest before trusting a cache
            // hit or downloading a single image. The manifest covers the ZIP
            // and BOTH binaries, including the versioned embedded installer.
            GitHubSignature.VerifyHistory(log, "Volna byShadow64/volna update " +
                release.tag_name + " SHA256 " + release.Hashes.digest.Substring(7));
        }

        private static Release ParseRelease(byte[] metadata)
        {
            var serializer = new DataContractJsonSerializer(typeof(Release),
                new DataContractJsonSerializerSettings { MaxItemsInObjectGraph = 2048 });
            Release r;
            using (var data = new MemoryStream(metadata, false)) r = (Release)serializer.ReadObject(data);
            Require(r != null && !r.draft && !r.prerelease && r.id > 0 && r.author?.IsActions == true &&
                r.url == Api + r.id && r.html_url == Repository + "tag/" + r.tag_name &&
                r.tag_name != null && r.tag_name.StartsWith("v", StringComparison.Ordinal));
            NumericVersion(r.Version);
            string archive = "Volna-" + r.Version + "-windows-amd64.zip";
            Require(r.assets?.Length == 2);
            foreach (var a in r.assets)
            {
                Require(a != null && a.uploader?.IsActions == true && a.state == "uploaded" &&
                    a.id > 0 && a.url == Api + "assets/" + a.id && a.size > 0 &&
                    a.download == Repository + "download/" + r.tag_name + "/" + a.name &&
                    Regex.IsMatch(a.digest ?? "", @"\Asha256:[a-f0-9]{64}\z"));
                if (a.name == archive && a.size <= ArchiveLimit) r.Archive = a;
                else if (a.name == Checksums && a.size <= ChecksumsLimit) r.Hashes = a;
                else Require(false);
            }
            Require(r.Archive != null && r.Hashes != null && r.Archive.id != r.Hashes.id);
            return r;
        }

        private static void CheckOffer(Release original, Release release, string current, string expected)
        {
            Require(original != null && release.Version == expected && original.Version == expected &&
                Newer(current, expected) && release.id == original.id &&
                release.Archive.Matches(original.Archive) && release.Hashes.Matches(original.Hashes));
        }

        private static string Digest(byte[] bytes)
        {
            using (var sha = SHA256.Create())
                return BitConverter.ToString(sha.ComputeHash(bytes)).Replace("-", "").ToLowerInvariant();
        }

        private static void CheckAsset(Asset asset, byte[] bytes)
        {
            Require(asset.size == bytes.Length && asset.digest == "sha256:" + Digest(bytes));
        }

        // Mirrors the explicit package layout in scripts/build.go. Documents
        // are never opened. The two executable names are case-sensitive.
        private static readonly HashSet<string> Allowed = new HashSet<string>(StringComparer.Ordinal) {
            DesktopFile, CoreFile, "README.md", "THIRD_PARTY.md", "CHANGELOG.md", "SECURITY.md", "CONTRIBUTING.md",
            "licenses/go.txt", "licenses/winws2-notices.txt", "licenses/zapret2.txt",
            "docs/panel.png", "docs/dns.png", "docs/dark.png", "docs/volna.svg", "docs/ARCHITECTURE.md"
        };

        private static UpdatePayload Verify(Release release, byte[] hashes, byte[] archive, CancellationToken token)
        {
            token.ThrowIfCancellationRequested();
            CheckAsset(release.Hashes, hashes);
            CheckAsset(release.Archive, archive);
            var expected = new Dictionary<string, string>(StringComparer.Ordinal);
            var lines = new UTF8Encoding(false, true).GetString(hashes).Replace("\r\n", "\n").Split('\n');
            Require(lines.Length == 4 && lines[3] == "");
            for (int i = 0; i < 3; i++)
            {
                var match = Regex.Match(lines[i], @"\A([0-9a-f]{64})  ([A-Za-z0-9./-]+)\z");
                Require(match.Success && !expected.ContainsKey(match.Groups[2].Value));
                expected.Add(match.Groups[2].Value, match.Groups[1].Value);
            }
            Require(expected.TryGetValue(release.Archive.name, out var hash) &&
                "sha256:" + hash == release.Archive.digest && expected.ContainsKey(DesktopFile) && expected.ContainsKey(CoreFile));

            // Plain ZIP with no comment or ZIP64, as emitted by the builder.
            // Bound the central directory before ZipArchive allocates entries.
            int end = archive.Length - 22;
            Require(end > 0 && BitConverter.ToUInt32(archive, end) == 0x06054b50 &&
                BitConverter.ToUInt32(archive, end + 4) == 0 && BitConverter.ToUInt16(archive, end + 20) == 0 &&
                BitConverter.ToUInt16(archive, end + 10) <= Allowed.Count &&
                BitConverter.ToUInt32(archive, end + 12) <= 64 * 1024 &&
                (long)BitConverter.ToUInt32(archive, end + 16) + BitConverter.ToUInt32(archive, end + 12) == end);

            var payload = new UpdatePayload { Version = release.Version };
            var seen = new HashSet<string>(StringComparer.Ordinal);
            using (var zip = new ZipArchive(new MemoryStream(archive, false), ZipArchiveMode.Read))
            {
                long remaining = 48 * MiB;
                foreach (var e in zip.Entries)
                {
                    token.ThrowIfCancellationRequested();
                    Require(Allowed.Contains(e.FullName) && seen.Add(e.FullName) &&
                        e.Length > 0 && e.Length <= remaining && e.CompressedLength <= archive.Length &&
                        (e.ExternalAttributes & 0x410) == 0 && ((e.ExternalAttributes >> 16) & 0xF000) != 0xA000);
                    remaining -= e.Length;
                    if (e.FullName == DesktopFile) payload.Desktop = ReadImage(e, 8 * MiB, expected[DesktopFile], token);
                    if (e.FullName == CoreFile) payload.Core = ReadImage(e, 32 * MiB, expected[CoreFile], token);
                }
            }
            Require(payload.Desktop != null && payload.Core != null);
            CheckBuild(payload.Desktop, NumericVersion(payload.Version), expected[CoreFile]);
            return payload;
        }

        // Match the same Roslyn resource and embedded core digest as the CI
        // package checker. Catch accidentally mixed releases before showing
        // Install or stopping a working profile. No downloaded assembly loads.
        // The installer still verifies the actual file version on disk.
        private static void CheckBuild(byte[] desktop, Version version, string coreHash)
        {
            using (var buffer = new MemoryStream())
            using (var writer = new BinaryWriter(buffer))
            {
                writer.Write(Encoding.Unicode.GetBytes("VS_VERSION_INFO\0\0"));
                writer.Write(0xFEEF04BDu); // VS_FIXEDFILEINFO.dwSignature
                writer.Write(0x10000u);
                writer.Write((uint)version.Major << 16 | (uint)version.Minor);
                writer.Write((uint)version.Build << 16);
                Require(ContainsBytes(desktop, buffer.ToArray()));
            }
            Require(ContainsBytes(desktop, Encoding.Unicode.GetBytes(coreHash)));
        }

        private static bool ContainsBytes(byte[] image, byte[] marker)
        {
            int offset = 0, last = image.Length - marker.Length;
            while (offset <= last)
            {
                offset = Array.IndexOf(image, marker[0], offset, last - offset + 1);
                if (offset < 0) break;
                int i = 1;
                while (i < marker.Length && image[offset + i] == marker[i]) ++i;
                if (i == marker.Length) return true;
                ++offset;
            }
            return false;
        }

        private static byte[] ReadImage(ZipArchiveEntry entry, int limit, string hash, CancellationToken token)
        {
            Require(entry.Length <= limit);
            byte[] data = new byte[(int)entry.Length];
            using (var input = entry.Open())
            {
                int offset = 0;
                while (offset < data.Length)
                {
                    token.ThrowIfCancellationRequested();
                    int n = input.Read(data, offset, Math.Min(data.Length - offset, 65536));
                    Require(n > 0);
                    offset += n;
                }
                Require(input.ReadByte() == -1);
            }
            Require(Digest(data) == hash && data.Length >= 64 && data[0] == 'M' && data[1] == 'Z');
            int pe = BitConverter.ToInt32(data, 60);
            Require(pe >= 64 && pe <= data.Length - 6 && BitConverter.ToUInt32(data, pe) == 0x4550 &&
                BitConverter.ToUInt16(data, pe + 4) == 0x8664);
            return data;
        }
    }
}
