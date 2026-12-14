using System;
using System.Collections.Generic;
using System.Globalization;
using System.Linq;
using System.Net;
using System.Security.Cryptography;
using System.Text;
using Microsoft.Win32;

namespace Volna
{
    internal sealed partial class Desktop
    {
        // Only canonical service IDs are passed to the core. Search text, URLs,
        // paths and credentials are never stored. The core validates domains
        // independently, including public suffix and public address checks.
        private sealed class SurveyService
        {
            internal readonly string Id, Name, Group;
            internal readonly string[] Aliases, Domains;
            internal SurveyService(string id, string name, string group, string aliases, string domains)
            {
                Id = id;
                Name = name;
                Group = group;
                Aliases = aliases.Split('|');
                Domains = domains.Split(',');
            }
        }

        private static readonly SurveyService[] SurveyCatalog = {
            new SurveyService("youtube", "YouTube", "Видео и общение", "youtube music|ютуб|ютуб мьюзик",
                "youtube.com,youtube-nocookie.com,youtu.be,ytimg.com,googlevideo.com,youtubei.googleapis.com,youtube.googleapis.com,yt3.ggpht.com"),
            new SurveyService("discord", "Discord", "Видео и общение", "дискорд|discord desktop",
                "discord.com,discord.gg,discordapp.com,discordapp.net,discord.media,discordcdn.com,discordstatus.com,discord.gift,dis.gd"),
            new SurveyService("telegram", "Telegram", "Видео и общение", "телеграм|телеграмм|telegram desktop", "telegram.org,telegram.me,t.me,telegram-cdn.org"),
            new SurveyService("chatgpt", "ChatGPT", "Искусственный интеллект", "openai|chat gpt|chatgpt desktop|чатгпт", "chatgpt.com,openai.com,oaistatic.com,oaiusercontent.com"),
            new SurveyService("claude", "Claude", "Искусственный интеллект", "anthropic|claude desktop|клод", "claude.ai,anthropic.com"),
            new SurveyService("gemini", "Gemini", "Искусственный интеллект", "google gemini|джемини", "gemini.google.com"),
            new SurveyService("studio", "Google AI Studio", "Искусственный интеллект", "ai studio|aistudio", "aistudio.google.com,generativelanguage.googleapis.com"),
            new SurveyService("perplexity", "Perplexity", "Искусственный интеллект", "perplexity ai", "perplexity.ai"),
            new SurveyService("github", "GitHub", "Разработка", "github desktop|гитхаб", "github.com,githubassets.com,githubusercontent.com"),
            new SurveyService("gitlab", "GitLab", "Разработка", "гитлаб", "gitlab.com"),
            new SurveyService("npm", "npm", "Разработка", "node package manager", "npmjs.com,npmjs.org"),
            new SurveyService("pypi", "PyPI", "Разработка", "python package index|pip", "pypi.org,files.pythonhosted.org"),
            new SurveyService("cursor", "Cursor", "Разработка", "cursor ai|курсор", "cursor.com,cursor.sh,cursorapi.com"),
            new SurveyService("copilot", "GitHub Copilot", "Разработка", "copilot|копилот", "githubcopilot.com,githubcopilot.net"),
            new SurveyService("steam", "Steam", "Игры", "стим", "steampowered.com,steamcommunity.com,steamstatic.com,steamcontent.com"),
            new SurveyService("epic", "Epic Games", "Игры", "epic games launcher|эпик геймс", "epicgames.com"),
            new SurveyService("gog", "GOG", "Игры", "gog galaxy", "gog.com")
        };

        private const int MaxSurveySites = 4;
        private static readonly string[] SurveyIds = SurveyCatalog.Select(s => s.Id).ToArray();
        private static readonly string[] SurveyAi = { "chatgpt", "claude", "gemini", "studio", "perplexity" };
        private static readonly string[] SurveyIssues = { "auto", "website", "app", "video", "voice", "latency", "disconnect", "region" };

        private static string ServiceLabel(string id)
        {
            if (id == "ai") return English.T("ИИ");
            if (id?.StartsWith("site:", StringComparison.Ordinal) == true) return id.Substring(5);
            return SurveyCatalog.FirstOrDefault(s => s.Id == id)?.Name ?? id ?? "";
        }

        private static string SymptomLabel(string code)
        {
            switch (code)
            {
                case "website": return English.T("Не открывается сайт");
                case "app": return English.T("Не подключается приложение");
                case "video": return English.T("Не загружается видео");
                case "voice": return English.T("Не работает голосовая связь");
                case "latency": return English.T("Высокая задержка");
                case "disconnect": return English.T("Соединение обрывается");
                case "region": return English.T("Региональное ограничение");
                default: return English.T("Не знаю причину");
            }
        }

        private static string SurveyInput(string text)
        {
            text = text?.Trim();
            if (String.IsNullOrEmpty(text) || text.Length > 1024 || text.Any(Char.IsControl)) return null;
            var app = text.EndsWith(".exe", StringComparison.OrdinalIgnoreCase) ? text.Substring(0, text.Length - 4) : text;
            var service = SurveyCatalog.FirstOrDefault(s => s.Name.Equals(app, StringComparison.OrdinalIgnoreCase)
                || s.Aliases.Contains(app, StringComparer.OrdinalIgnoreCase));
            if (service != null) return service.Id;
            if (text.Contains("\\") || text.EndsWith(".exe", StringComparison.OrdinalIgnoreCase)) return null;
            string url = text.Contains("://") ? text : "https://" + text;
            if (!Uri.TryCreate(url, UriKind.Absolute, out var uri) || !uri.IsDefaultPort || uri.UserInfo.Length != 0 ||
                (uri.Scheme != "https" && uri.Scheme != "http") || uri.HostNameType != UriHostNameType.Dns) return null;
            string host;
            try { host = new IdnMapping { UseStd3AsciiRules = true }.GetAscii(uri.Host.TrimEnd('.')).ToLowerInvariant(); }
            catch (ArgumentException) { return null; }
            var parts = host.Split('.');
            var tld = parts.Last();
            if (host.Length > 253 || parts.Length < 2 || parts.Any(part => part.Length == 0 || part.Length > 63) ||
                IPAddress.TryParse(host, out _) || tld.Length < 2 || !tld.Any(Char.IsLetter) ||
                new[] { "local", "localhost", "internal", "lan", "home", "test", "example", "invalid", "onion", "arpa" }.Contains(tld)) return null;
            foreach (var owner in SurveyCatalog)
                foreach (var domain in owner.Domains)
                {
                    if (domain == host || host.EndsWith("." + domain, StringComparison.Ordinal)) return owner.Id;
                }
            return "site:" + host;
        }

        private sealed class SurveyDraft
        {
            internal readonly List<string> Custom = new List<string>();
            internal readonly HashSet<string> Selected = new HashSet<string>();
            internal readonly Dictionary<string,string> Issues = new Dictionary<string,string>();
            internal IEnumerable<string> Ordered => SurveyIds.Concat(Custom);
            internal string Issue(string id) => Issues.TryGetValue(id, out var code) ? code : "auto";

            internal bool ValidSite(string id) => id != null && id.StartsWith("site:", StringComparison.Ordinal)
                && SurveyInput(id.Substring(5)) == id;

            internal void Select(string id)
            {
                if (id == "ai") Selected.UnionWith(SurveyAi);
                else if (SurveyIds.Contains(id) || Custom.Contains(id)) Selected.Add(id);
                else if (Custom.Count < MaxSurveySites && ValidSite(id))
                {
                    Custom.Add(id);
                    Selected.Add(id);
                }
            }

            internal string[] Services()
            {
                var ids = Ordered.Where(Selected.Contains).ToList();
                // Preserve the v1 aggregate ID only for automatic checks.
                if (SurveyAi.All(Selected.Contains) && SurveyAi.All(id => Issue(id) == "auto"))
                {
                    ids.Insert(ids.IndexOf(SurveyAi[0]), "ai");
                    ids.RemoveAll(id => SurveyAi.Contains(id));
                }
                return ids.ToArray();
            }

            internal string Encode() => String.Join("\n", Ordered.Where(id => Selected.Contains(id) || Custom.Contains(id))
                .Select(id => id + "\t" + (Selected.Contains(id) ? Issue(id) : "off")));

            internal static SurveyDraft Decode(string saved)
            {
                if (String.IsNullOrEmpty(saved) || saved.Length > 2048) return null;
                var draft = new SurveyDraft();
                foreach (var entry in saved.Split('\n'))
                {
                    var fields = entry.Split('\t');
                    if (fields.Length != 2 || draft.Selected.Contains(fields[0]) || draft.Custom.Contains(fields[0])) return null;
                    string id = fields[0], code = fields[1];
                    draft.Select(id);
                    if (id == "ai" || !draft.Selected.Contains(id)) return null;
                    if (code == "off" && draft.Custom.Contains(id)) draft.Selected.Remove(id);
                    else if (!SurveyIssues.Contains(code)) return null;
                    else if (code != "auto") draft.Issues[id] = code;
                }
                return draft.Selected.Count == 0 ? null : draft;
            }
        }

        private const string SurveyKey = "SurveyV1";
        private SurveyDraft lastSurvey;

        private static SurveyDraft ReadSurvey()
        {
            try
            {
                using (var key = Registry.CurrentUser.OpenSubKey(UpdateSettings))
                {
                    var bytes = key?.GetValue(SurveyKey) as byte[];
                    if (bytes == null || bytes.Length > 8192) return null;
                    var plain = ProtectedData.Unprotect(bytes, null, DataProtectionScope.CurrentUser);
                    return SurveyDraft.Decode(new UTF8Encoding(false, true).GetString(plain));
                }
            }
            catch (Exception) { return null; }
        }

        private static bool StoreSurvey(SurveyDraft draft)
        {
            try
            {
                byte[] value = ProtectedData.Protect(Encoding.UTF8.GetBytes(draft.Encode()), null, DataProtectionScope.CurrentUser);
                using (var key = Registry.CurrentUser.CreateSubKey(UpdateSettings))
                    key.SetValue(SurveyKey, value, RegistryValueKind.Binary);
                return true;
            }
            catch (Exception) { return false; }
        }

        private Dictionary<string,string> SurveySymptoms(string[] ids)
        {
            var result = new Dictionary<string,string>();
            if (lastSurvey == null || ids == null) return result;
            foreach (string id in ids)
            {
                var issue = lastSurvey.Issue(id);
                // Explicit auto includes the player page for YouTube. Keep
                // the user's actual symptom distinct from a video complaint.
                if (issue != "auto" || id == "youtube") result[id] = issue;
            }
            return result;
        }
    }
}
