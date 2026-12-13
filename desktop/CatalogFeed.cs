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
        private const string CommitForm = @"\Atree [a-f0-9]{40}\nparent [a-f0-9]{40}\n" +
            @"author github-actions\[bot\] <41898282\+github-actions\[bot\]@users\.noreply\.github\.com> [0-9]{10} \+0000\n" +
            @"committer GitHub <noreply@github\.com> [0-9]{10} \+0000\n\n";
        // https://github.com/web-flow.gpg  968479A1AFF927E37D1A566BB5690EEEBB952194
        private const string PublicModulus = "sjfuL4hUDOkEKCq9ANltKxnTKG0ycDmbKNkD6XsG8gbLi96zVuTph61sFwITyjalCMjs3avDKEsaE07qi5LKGoYsRC/19p8oTgcUfRpGM/6CPUd52HC0WhUKEiaFXzretaKZC1M21gHoaW4E/BCpZ/CbBDatPtJw5VkItIdkPaBpqpYFc7JMJlWfC3sr+DIO4TerMMme5qGX5JKQ+flO2dl1bqws5Ekn4OM29pTESyaLNnggHO+PRArF9LezgX7RfmKoIyF4sV7Jtka1Kr1OOzpDrWXgIbwGHp2wt6a/RYWuTcaAVBGvtdTCvVujnEYcL8VQlKzFEehU0mcgv/1aV007a0ZTqqVOcBjGz986Z/YHqjlwpfKxe/tYADxv6PkBUEwbFRK7sIuCVqIIkLkMjsACJRXv+3b2sVmRqb/8ltvi94Li+8WhyhVRrGsoZYrUEOV2vj9YkoCklw8kXgm1qLX6gHpqT8kiNuSx4d0nFyOjYHR0q0gWhaI8AH4MWz0xEOmnSLChwkKH65y6zWt1DnhgxojjitGmFd44hAxgKLmrZDX9qvORKLI9X/ZWgqgB92CyQ+3XEp3tYgoSuakUwcjLyMnkg9DWzZ1TBThqV8kslrSm9pXabvAFgUCbCbPRZmAXFgBgQNqafiMWgp+qwSByLFFRUTfDlWSrBLAZFss=";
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

        // Accept just the v4 binary RSA/SHA-256 layout used by GitHub.
        // Fail closed on key/format rotation. RFC 9580 sections 3.2 and 5.2.
        private static void CheckSignature(byte[] payload, byte[] packet)
        {
            Require(packet != null && packet.Length >= 540 && packet.Length <= 543);
            int length = packet.Length - 3;
            byte[] header = { 0xc2, 0xc1, (byte)(length - 448), 4, 0, 1, 8, 0, 16, 5, 2 };
            byte[] issuer = { 9, 16, 0xb5, 0x69, 0x0e, 0xee, 0xbb, 0x95, 0x21, 0x94, 0, 0 };
            Require(packet.Take(11).SequenceEqual(header) && packet.Skip(15).Take(12).SequenceEqual(issuer));
            int bytes = packet.Length - 31;
            int bits = packet[29] * 256 + packet[30];
            // GitHub encodes a full-width 4096-bit signature, including any
            // leading zero bits. Also accept a minimally encoded RSA MPI.
            Require((bits + 7) / 8 == bytes && (bits == 4096 || (packet[31] >> ((bits - 1) & 7)) == 1));
            // Hash the unmodified commit, hashed subpackets and v4 trailer.
            byte[] trailer = { 4, 255, 0, 0, 0, 22 };
            byte[] digest;
            using (var sha = SHA256.Create())
                digest = sha.ComputeHash(payload.Concat(packet.Skip(3).Take(22)).Concat(trailer).ToArray());
            Require(digest[0] == packet[27] && digest[1] == packet[28]);
            var signature = new byte[512];
            Buffer.BlockCopy(packet, 31, signature, 512 - bytes, bytes);
            using (var rsa = RSA.Create())
            {
                rsa.ImportParameters(new RSAParameters {
                    Modulus = Convert.FromBase64String(PublicModulus), Exponent = new byte[] {1, 0, 1}
                });
                Require(rsa.VerifyHash(digest, signature, HashAlgorithmName.SHA256, RSASignaturePadding.Pkcs1));
            }
        }

        private static void Check(byte[] payload, byte[] signature, byte[] data)
        {
            Require(payload.Length <= 1024 && data.Length > 0 && data.Length <= 12288);
            string hash;
            using (var sha = SHA256.Create())
                hash = BitConverter.ToString(sha.ComputeHash(data)).Replace("-", "").ToLowerInvariant();
            Require(Regex.IsMatch(Utf8.GetString(payload), CommitForm + Regex.Escape(Mark + hash) + @"\z"));
            CheckSignature(payload, signature);
        }

        internal static byte[] Verify(byte[] envelope)
        {
            Require(envelope != null && envelope.Length > 0 && envelope.Length <= 65536);
            var plain = ProtectedData.Unprotect(envelope, Purpose, DataProtectionScope.CurrentUser);
            using (var stream = new MemoryStream(plain))
            using (var reader = new BinaryReader(stream))
            {
                int n = reader.ReadUInt16(), m = reader.ReadUInt16();
                Require(n <= 1024 && m <= 543 && stream.Length > 4 + n + m && stream.Length - 4 - n - m <= 12288);
                var payload = reader.ReadBytes(n);
                var signature = reader.ReadBytes(m);
                var data = reader.ReadBytes(12288);
                Check(payload, signature, data);
                return data;
            }
        }

        private static byte[] Pack(byte[] payload, byte[] signature, byte[] data)
        {
            Check(payload, signature, data);
            using (var output = new MemoryStream())
            using (var writer = new BinaryWriter(output))
            {
                writer.Write((ushort)payload.Length);
                writer.Write((ushort)signature.Length);
                writer.Write(payload);
                writer.Write(signature);
                writer.Write(data);
                writer.Flush();
                return ProtectedData.Protect(output.ToArray(), Purpose, DataProtectionScope.CurrentUser);
            }
        }

        private static async Task<byte[]> Read(HttpClient client, string path, int max,
            CancellationToken ct, bool raw = false)
        {
            using (var req = new HttpRequestMessage(HttpMethod.Get, Api + path))
            {
                if (raw) req.Headers.Accept.ParseAdd("application/vnd.github.raw+json");
                using (var response = await client.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct).ConfigureAwait(false))
                using (ct.Register(response.Dispose))
                {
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

        internal static async Task<byte[]> DownloadAsync(CancellationToken token)
        {
            using (var deadline = CancellationTokenSource.CreateLinkedTokenSource(token))
            using (var client = new HttpClient(new HttpClientHandler {
                AllowAutoRedirect = false, UseCookies = false, UseProxy = false, UseDefaultCredentials = false
            }))
            {
                deadline.CancelAfter(TimeSpan.FromSeconds(18));
                var ct = deadline.Token;
                client.DefaultRequestHeaders.UserAgent.ParseAdd("Volna-Catalog");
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
                ct.ThrowIfCancellationRequested();
                return Pack(Utf8.GetBytes(proof.payload), packet, data);
            }
        }
    }
}
