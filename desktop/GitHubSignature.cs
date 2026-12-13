using System;
using System.IO;
using System.Linq;
using System.Runtime.Serialization;
using System.Runtime.Serialization.Json;
using System.Security.Cryptography;
using System.Text;
using System.Text.RegularExpressions;

namespace Volna
{
    // This is a shared GitHub key. Each caller MUST also pin its HTTPS
    // repository, resource and expected purpose. No signature alone proves
    // which repository produced the commit.
    internal static class GitHubSignature
    {
        private const string CommitForm = @"\Atree [a-f0-9]{40}\nparent [a-f0-9]{40}\n" +
            @"author github-actions\[bot\] <41898282\+github-actions\[bot\]@users\.noreply\.github\.com> [0-9]{10} \+0000\n" +
            @"committer GitHub <noreply@github\.com> [0-9]{10} \+0000\n\n";
        // https://github.com/web-flow.gpg  968479A1AFF927E37D1A566BB5690EEEBB952194
        private const string PublicModulus = "sjfuL4hUDOkEKCq9ANltKxnTKG0ycDmbKNkD6XsG8gbLi96zVuTph61sFwITyjalCMjs3avDKEsaE07qi5LKGoYsRC/19p8oTgcUfRpGM/6CPUd52HC0WhUKEiaFXzretaKZC1M21gHoaW4E/BCpZ/CbBDatPtJw5VkItIdkPaBpqpYFc7JMJlWfC3sr+DIO4TerMMme5qGX5JKQ+flO2dl1bqws5Ekn4OM29pTESyaLNnggHO+PRArF9LezgX7RfmKoIyF4sV7Jtka1Kr1OOzpDrWXgIbwGHp2wt6a/RYWuTcaAVBGvtdTCvVujnEYcL8VQlKzFEehU0mcgv/1aV007a0ZTqqVOcBjGz986Z/YHqjlwpfKxe/tYADxv6PkBUEwbFRK7sIuCVqIIkLkMjsACJRXv+3b2sVmRqb/8ltvi94Li+8WhyhVRrGsoZYrUEOV2vj9YkoCklw8kXgm1qLX6gHpqT8kiNuSx4d0nFyOjYHR0q0gWhaI8AH4MWz0xEOmnSLChwkKH65y6zWt1DnhgxojjitGmFd44hAxgKLmrZDX9qvORKLI9X/ZWgqgB92CyQ+3XEp3tYgoSuakUwcjLyMnkg9DWzZ1TBThqV8kslrSm9pXabvAFgUCbCbPRZmAXFgBgQNqafiMWgp+qwSByLFFRUTfDlWSrBLAZFss=";

        private static void Require(bool good)
        {
            if (!good) throw new InvalidDataException();
        }

        [DataContract] private sealed class Entry {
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

        internal static void VerifyHistory(byte[] log, string message)
        {
            Require(log != null && log.Length > 0 && log.Length <= 65536);
            var serializer = new DataContractJsonSerializer(typeof(Entry[]),
                new DataContractJsonSerializerSettings { MaxItemsInObjectGraph = 128 });
            Entry[] entries;
            using (var data = new MemoryStream(log, false))
                entries = (Entry[])serializer.ReadObject(data);
            Require(entries?.Length == 1 && entries[0]?.author?.id == 41898282);
            var proof = entries[0].commit?.verification;
            Require(proof?.verified == true && proof.reason == "valid" && proof.payload != null && proof.signature != null);
            string[] lines = proof.signature.TrimEnd('\n').Split('\n');
            Require(lines.Length >= 5 && lines[0] == "-----BEGIN PGP SIGNATURE-----" && lines[1] == "" &&
                lines[lines.Length-2].StartsWith("=", StringComparison.Ordinal) && lines.Last() == "-----END PGP SIGNATURE-----");
            var packet = Convert.FromBase64String(String.Concat(lines.Skip(2).Take(lines.Length-4)));
            Verify(new UTF8Encoding(false, true).GetBytes(proof.payload), packet, message);
        }

        internal static void Verify(byte[] payload, byte[] packet, string message)
        {
            Require(payload != null && payload.Length <= 1024 && message != null);
            Require(Regex.IsMatch(new UTF8Encoding(false, true).GetString(payload),
                CommitForm + Regex.Escape(message) + @"\z"));
            CheckSignature(payload, packet);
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
    }
}
