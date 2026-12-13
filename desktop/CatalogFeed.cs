using System;
using System.IO;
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
    // A GitHub web-flow signature alone does not identify a repository.
    // Accept new entries ONLY from the fixed repository over HTTPS. Preserve
    // the authenticated payload, signature and data together in a user-bound
    // cache. The directory can suggest a host, never supply executable code.
    internal static class CatalogFeed
    {
        private const string Api = "https://api.github.com/repos/byShadow64/volna/";
        private const string Mark = "Volna byShadow64/volna directory v1 SHA256 ";
        private static readonly byte[] Purpose = Encoding.ASCII.GetBytes("Volna.Dashboard.Catalog.v1");
        private static readonly UTF8Encoding Utf8 = new UTF8Encoding(false, true);

        [DataContract] private sealed class Release {
            [DataMember] public string sha { get; set; }
            [DataMember] public Author author { get; set; }
            [DataMember] public Commit commit { get; set; }
        }
        [DataContract] private sealed class Author {
            [DataMember] public long id { get; set; }
        }
        [DataContract] private sealed class Commit {
            [DataMember] public Evidence verification { get; set; }
        }
        [DataContract] private sealed class Evidence {
            [DataMember] public bool verified { get; set; }
            [DataMember] public string reason { get; set; }
            [DataMember] public string signature { get; set; }
            [DataMember] public string payload { get; set; }
        }

        private static void Require(bool good)
        {
            if (!good) throw new InvalidDataException();
        }

        private static void Check(byte[] payload, byte[] signature, byte[] data)
        {
            Require(payload.Length <= 1024 && data.Length > 0 && data.Length <= 12288);
            string hash;
            using (var sha = SHA256.Create())
                hash = BitConverter.ToString(sha.ComputeHash(data)).Replace("-", "").ToLowerInvariant();
            GitHubSignature.Verify(payload, signature, Mark + hash);
        }

        // The workflow publishes the exact pre-DPAPI record, including the
        // original signed commit from catalog-v1. Use a branch-qualified URL.
        private const string Feed = "https://raw.githubusercontent.com/byShadow64/volna/refs/heads/catalog-feed-v1/catalog/response.bin";
        private const int MaxResponse = 4 + 1024 + 543 + 12288;

        internal static byte[] Verify(byte[] envelope)
        {
            Require(envelope != null && envelope.Length > 0 && envelope.Length <= 65536);
            return VerifyResponse(ProtectedData.Unprotect(envelope, Purpose, DataProtectionScope.CurrentUser));
        }

        private static byte[] VerifyResponse(byte[] plain)
        {
            Require(plain != null && plain.Length >= 4 && plain.Length <= MaxResponse);
            using (var stream = new MemoryStream(plain))
            using (var reader = new BinaryReader(stream))
            {
                int n = reader.ReadUInt16(), m = reader.ReadUInt16();
                Require(n > 0 && n <= 1024 && m >= 540 && m <= 543 &&
                    stream.Length > 4 + n + m && stream.Length - 4 - n - m <= 12288);
                var payload = reader.ReadBytes(n);
                var signature = reader.ReadBytes(m);
                var data = reader.ReadBytes(12288);
                Check(payload, signature, data);
                return data;
            }
        }

        private static byte[] Pack(byte[] payload, byte[] signature, byte[] data)
        {
            Require(payload.Length <= 1024 && signature.Length <= 543 && data.Length <= 12288);
            using (var output = new MemoryStream())
            using (var writer = new BinaryWriter(output))
            {
                writer.Write((ushort)payload.Length);
                writer.Write((ushort)signature.Length);
                writer.Write(payload);
                writer.Write(signature);
                writer.Write(data);
                writer.Flush();
                return output.ToArray();
            }
        }

        // Surface only the endpoint label, HTTP status and short numeric
        // rate-limit hints. Never include a response body or redirect URL.
        private sealed class Unavailable : IOException
        {
            internal Unavailable(string message) : base(message) { }
        }

        private static string Hint(HttpResponseMessage response, string name)
        {
            if (!response.Headers.TryGetValues(name, out var values)) return "";
            string number = values.FirstOrDefault();
            return number != null && number.Length <= 10 && Regex.IsMatch(number, @"\A[0-9]+\z")
                ? " " + name + "=" + number : "";
        }

        private static async Task<byte[]> Read(HttpClient client, string path, int max,
            CancellationToken ct, bool raw = false)
        {
            string source = path == null ? "Catalog feed" : raw ? "Catalog data" : "Catalog commit";
            try
            {
                using (var req = new HttpRequestMessage(HttpMethod.Get, path == null ? Feed : Api + path))
                {
                    if (raw) req.Headers.Accept.ParseAdd("application/vnd.github.raw+json");
                    using (var response = await client.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct).ConfigureAwait(false))
                    using (ct.Register(response.Dispose))
                    {
                        int status = (int)response.StatusCode;
                        if (status >= 400 && status < 600)
                            throw new Unavailable(source + " HTTP " + status +
                                Hint(response, "X-RateLimit-Remaining") + Hint(response, "Retry-After"));
                        Require(response.StatusCode == HttpStatusCode.OK && response.Content.Headers.ContentLength.GetValueOrDefault() <= max);
                        using (var input = await response.Content.ReadAsStreamAsync().ConfigureAwait(false))
                        using (var output = new MemoryStream())
                        {
                            byte[] buf = new byte[4096];
                            int n;
                            while ((n = await input.ReadAsync(buf, 0, buf.Length, ct).ConfigureAwait(false)) > 0)
                            {
                                Require(output.Length + n <= max);
                                output.Write(buf, 0, n);
                            }
                            return output.ToArray();
                        }
                    }
                }
            }
            catch (Exception ex) when (ex is HttpRequestException || ex is OperationCanceledException ||
                (ex is IOException && !(ex is Unavailable) && !(ex is InvalidDataException)) ||
                (ct.IsCancellationRequested && ex is ObjectDisposedException))
            {
                throw new Unavailable(source + " " + (ct.IsCancellationRequested ? "timeout" : ex.GetType().Name));
            }
        }

        private static async Task<byte[]> FromApi(HttpClient client, CancellationToken ct)
        {
            var json = await Read(client, "commits/catalog-v1", 131072, ct).ConfigureAwait(false);
            Release release;
            using (var stream = new MemoryStream(json))
                release = (Release)new DataContractJsonSerializer(typeof(Release)).ReadObject(stream);
            var proof = release?.commit?.verification;
            Require(release?.author?.id == 41898282 && proof?.verified == true && proof.reason == "valid" &&
                Regex.IsMatch(release.sha ?? "", @"\A[a-f0-9]{40}\z") && proof.payload != null && proof.signature != null);
            string[] lines = proof.signature.TrimEnd('\n').Split('\n');
            Require(lines.Length >= 5 && lines[0] == "-----BEGIN PGP SIGNATURE-----" && lines[1] == "" &&
                lines[lines.Length-2].StartsWith("=", StringComparison.Ordinal) &&
                lines.Last() == "-----END PGP SIGNATURE-----");
            var packet = Convert.FromBase64String(String.Concat(lines.Skip(2).Take(lines.Length-4)));
            var data = await Read(client, "contents/catalog/verified.tsv?ref=" + release.sha, 12288, ct, true).ConfigureAwait(false);
            return Pack(Utf8.GetBytes(proof.payload), packet, data);
        }

        private static async Task<byte[]> FetchAsync(HttpClient client, CancellationToken ct)
        {
            ct.ThrowIfCancellationRequested();
            byte[] plain;
            using (var first = CancellationTokenSource.CreateLinkedTokenSource(ct))
            {
                first.CancelAfter(TimeSpan.FromSeconds(6));
                try { plain = await Read(client, null, MaxResponse, first.Token).ConfigureAwait(false); }
                catch (Unavailable feed)
                {
                    ct.ThrowIfCancellationRequested();
                    try { plain = await FromApi(client, ct).ConfigureAwait(false); }
                    catch (Unavailable api) { throw new Unavailable(feed.Message + ", " + api.Message); }
                }
            }
            // Never retry on a bad length, redirect, digest, author or signature.
            // Both network sources and the local cache share the same verifier.
            ct.ThrowIfCancellationRequested();
            VerifyResponse(plain);
            return plain;
        }

        private static byte[] Protect(byte[] plain) =>
            ProtectedData.Protect(plain, Purpose, DataProtectionScope.CurrentUser);

        internal static async Task<byte[]> DownloadAsync(CancellationToken token)
        {
            using (var deadline = CancellationTokenSource.CreateLinkedTokenSource(token))
            using (var client = new HttpClient(new HttpClientHandler {
                AllowAutoRedirect = false, UseCookies = false, UseProxy = false, UseDefaultCredentials = false
            }))
            {
                deadline.CancelAfter(TimeSpan.FromSeconds(18));
                client.DefaultRequestHeaders.UserAgent.ParseAdd("Volna-Catalog");
                try
                {
                    var plain = await FetchAsync(client, deadline.Token).ConfigureAwait(false);
                    token.ThrowIfCancellationRequested();
                    return Protect(plain);
                }
                catch (Unavailable)
                {
                    token.ThrowIfCancellationRequested();
                    throw;
                }
            }
        }
    }
}
