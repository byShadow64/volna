using Microsoft.Win32;
using System;
using System.Collections.Generic;
using System.Globalization;
using System.IO;
using System.Linq;
using System.Text;
using System.Text.RegularExpressions;

namespace Volna
{
    internal sealed partial class Desktop
    {
        // Suggestions are search data, never profile definitions. Even a signed
        // update cannot introduce commands, paths, wildcards or new DNS scopes.
        private sealed class DirectoryEntry
        {
            internal readonly string Name, Host;
            internal readonly string[] Aliases;
            internal string Id => "site:" + Host;

            internal DirectoryEntry(string name, string host, string[] aliases)
            {
                Name = name;
                Host = host;
                Aliases = aliases;
            }

            internal bool Matches(string query) =>
                Name.IndexOf(query, StringComparison.OrdinalIgnoreCase) >= 0 ||
                Host.IndexOf(query, StringComparison.OrdinalIgnoreCase) >= 0 ||
                Aliases.Any(a => a.IndexOf(query, StringComparison.OrdinalIgnoreCase) >= 0);
        }

        private sealed class DirectoryIndex
        {
            internal readonly int Revision;
            internal readonly DirectoryEntry[] Entries;
            internal readonly byte[] Envelope;
            private readonly byte[] payload;

            private DirectoryIndex(int revision, DirectoryEntry[] entries, byte[] data, byte[] envelope)
            {
                Revision = revision;
                Entries = entries;
                payload = data;
                Envelope = envelope;
            }

            private static void Require(bool ok)
            {
                if (!ok) throw new InvalidDataException();
            }

            // The input is limited before decoding. Reject the entire revision
            // on ambiguity, duplicate identities or shadowing a built-in name.
            private static DirectoryIndex Parse(byte[] data, byte[] envelope)
            {
                Require(data != null && data.Length > 0 && data.Length <= 12 * 1024);
                string[] lines = new UTF8Encoding(false, true).GetString(data).Split('\n');
                Require(lines.Length >= 3 && lines.Length <= 66 && lines.Last() == "");
                var header = lines[0].Split('\t');
                Require(header.Length == 2 && header[0] == "volna-directory-v1");
                int revision;
                Require(Int32.TryParse(header[1], NumberStyles.None, CultureInfo.InvariantCulture, out revision)
                    && header[1].Length <= 9
                    && revision > 0 && revision.ToString(CultureInfo.InvariantCulture) == header[1]);
                var names = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
                foreach (var item in SurveyCatalog)
                {
                    names.Add(item.Name);
                    names.Add(item.Id);
                    names.UnionWith(item.Aliases);
                }
                var sites = new HashSet<string>(StringComparer.Ordinal);
                var entries = new List<DirectoryEntry>();
                for (int i = 1; i < lines.Length - 1; i++)
                {
                    var fields = lines[i].Split('\t');
                    Require(fields.Length == 3);
                    string name = fields[0], host = fields[1];
                    Require(Regex.IsMatch(name, @"\A[A-Za-z0-9][A-Za-z0-9 +\-]{0,35}\z")
                        && name == name.Trim() && names.Add(name));
                    Require(host.Length <= 96 && Regex.IsMatch(host,
                            @"\A(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}\z")
                        && !host.Split('.').Any(part => part.StartsWith("xn--", StringComparison.Ordinal))
                        && SurveyInput(host) == "site:" + host && sites.Add(host));
                    string[] aliases = fields[2].Split('|');
                    Require(aliases.Length <= 6);
                    foreach (string alias in aliases)
                        Require(Regex.IsMatch(alias, @"\A[a-zа-яё0-9][a-zа-яё0-9 +\-]{0,39}\z")
                            && alias == alias.Trim() && names.Add(alias));
                    entries.Add(new DirectoryEntry(name, host, aliases));
                }
                return new DirectoryIndex(revision, entries.ToArray(), data, envelope);
            }

            internal static DirectoryIndex Bundled()
            {
                using (var stream = typeof(Desktop).Assembly.GetManifestResourceStream("directory.tsv"))
                using (var bytes = new MemoryStream())
                {
                    stream.CopyTo(bytes);
                    return Parse(bytes.ToArray(), null);
                }
            }

            internal static DirectoryIndex Signed(byte[] envelope)
            {
                Require(envelope != null && envelope.Length > 0 && envelope.Length <= 65536);
                return Parse(CatalogFeed.Verify(envelope), envelope);
            }

            internal bool SameContent(DirectoryIndex other) => payload.SequenceEqual(other.payload);
        }

        private sealed class DirectoryStore
        {
            private const string ValueName = "ServiceDirectoryV1";
            private readonly string location;
            private readonly DirectoryIndex bundled = DirectoryIndex.Bundled();
            private DirectoryIndex latest, previous;

            internal DirectoryIndex Current { get; private set; }
            internal bool Recovered { get; private set; }
            internal bool CanUndo => Current == latest && previous != null;
            internal bool IsBundled => Current == bundled;

            // Both slots are signed independently. Never accept plaintext from
            // HKCU, even when the process itself is running with elevation.
            private DirectoryIndex Decode(string slot)
            {
                if (slot == "-") return null;
                try
                {
                    if (slot.Length > 87384) throw new InvalidDataException();
                    var next = DirectoryIndex.Signed(Convert.FromBase64String(slot));
                    return next.Revision > bundled.Revision ? next : null;
                }
                catch (Exception) { Recovered = true; return null; }
            }

            internal DirectoryStore() : this(UpdateSettings) { }

            private DirectoryStore(string location)
            {
                this.location = location;
                Current = bundled;
                try
                {
                    using (var key = Registry.CurrentUser.OpenSubKey(location))
                    {
                        var stored = key?.GetValue(ValueName, null, RegistryValueOptions.DoNotExpandEnvironmentNames);
                        if (stored == null) return;
                        var slots = stored as string[];
                        if (slots == null || slots.Length != 3 ||
                            (slots[0] != "latest" && slots[0] != "previous" && slots[0] != "bundled"))
                            throw new InvalidDataException();
                        latest = Decode(slots[1]);
                        previous = Decode(slots[2]);
                        if (latest == null) { latest = previous; previous = null; }
                        if (previous != null && previous.Revision >= latest.Revision)
                        {
                            previous = null;
                            Recovered = true;
                        }
                        if (slots[0] == "latest") Current = latest ?? bundled;
                        if (slots[0] == "previous") Current = previous ?? bundled;
                    }
                }
                catch (Exception) { Recovered = true; }
            }

            // Write the choice and both complete envelopes in a single operation.
            // Rollback keeps the highest verified version as the update floor.
            private void Save(DirectoryIndex selected, DirectoryIndex newest, DirectoryIndex older)
            {
                string Encode(DirectoryIndex version) =>
                    version == null ? "-" : Convert.ToBase64String(version.Envelope);
                string choice = selected == bundled ? "bundled" : selected == newest ? "latest" : "previous";
                using (var key = Registry.CurrentUser.CreateSubKey(location))
                    key.SetValue(ValueName, new[] { choice, Encode(newest), Encode(older) }, RegistryValueKind.MultiString);
                latest = newest;
                previous = older;
                Current = selected;
                Recovered = false;
            }

            internal bool Install(DirectoryIndex candidate)
            {
                var high = latest ?? bundled;
                if (candidate.Revision < high.Revision ||
                    candidate.Revision == high.Revision && !candidate.SameContent(high))
                    throw new InvalidDataException();
                if (candidate.Revision == high.Revision && Current == high) return false;
                Save(candidate, candidate, candidate.Revision == high.Revision ? previous : latest);
                return true;
            }

            internal void Undo()
            {
                if (CanUndo) Save(previous, latest, previous);
            }

            internal void Reset() => Save(bundled, latest, previous);
        }
    }
}
