using System;
using System.Collections.Generic;
using System.Globalization;
using System.IO;
using System.Linq;
using System.Threading;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Controls.Primitives;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private sealed class DirectoryView
        {
            private readonly DirectoryStore store = new DirectoryStore();
            private readonly Window dialog;
            private readonly SurveyDraft draft;
            private readonly Func<string, Task> add;
            private readonly Func<string, Task<bool>> validate;
            private readonly Action refresh;
            private readonly WrapPanel actions;
            private readonly UniformGrid list;
            private readonly TextBlock status;
            private readonly Dictionary<DirectoryEntry, Button> cards = new Dictionary<DirectoryEntry, Button>();
            private CancellationTokenSource download;
            internal bool Browsing { get; set; }

            internal DirectoryView(Window dialog, SurveyDraft draft, Func<string, Task> add,
                                   Func<string, Task<bool>> validate, Action refresh)
            {
                this.dialog = dialog;
                this.draft = draft;
                this.add = add;
                this.validate = validate;
                this.refresh = refresh;
                actions = Find<WrapPanel>("DirectoryActions");
                list = Find<UniformGrid>("DirectorySites");
                status = Find<TextBlock>("DirectoryStatus");
                list.SizeChanged += (_, e) => list.Columns = list.ActualWidth >= 476 ? 2 : 1;
                dialog.Closed += (_, e) => download?.Cancel();
                Find<Button>("DirectoryUpdate").Click += async (_, e) => await Update();
                Find<Button>("DirectoryUndo").Click += (_, e) => Restore(store.Undo);
                Find<Button>("DirectoryReset").Click += (_, e) => Restore(store.Reset);
                if (store.Recovered) Notice("Часть сохранённых данных каталога не прошла проверку.", true);
            }

            private T Find<T>(string name) where T : FrameworkElement => (T)dialog.FindName(name);

            private void Notice(string text, bool error = false)
            {
                status.Text = English.T(text);
                status.SetResourceReference(TextBlock.ForegroundProperty, error ? "Bad" : "Muted");
                status.Visibility = Visibility.Visible;
            }

            private Button MakeCard(DirectoryEntry site)
            {
                var name = new TextBlock { Text = site.Name, TextWrapping = TextWrapping.Wrap, FontWeight = FontWeights.SemiBold };
                name.SetResourceReference(TextBlock.ForegroundProperty, "Ink");
                var domain = new TextBlock { Text = site.Host, TextWrapping = TextWrapping.Wrap, FontSize = 12 };
                domain.SetResourceReference(TextBlock.ForegroundProperty, "Muted");
                var card = new Button { Style = (Style)Find<Grid>("SurveyRoot").FindResource("SiteCard"),
                    Content = new StackPanel { Children = { name, domain } }, Tag = site.Id };
                AutomationProperties.SetAutomationId(card, "Directory-" + site.Host);
                AutomationProperties.SetName(card, English.T("Добавить сайт") + " " + site.Name + " · " + site.Host);
                card.Click += async (_, e) => await add(site.Id);
                return card;
            }

            // A filtered view can contain both a custom tile and its directory
            // suggestion. They must agree even if the tile is unchecked.
            internal void SyncSelection()
            {
                foreach (Button card in list.Children)
                    card.IsEnabled = !draft.Selected.Contains((string)card.Tag);
            }

            // Match on names and short aliases, never reinterpret an explicitly
            // typed public URL as a different domain. Selection is always manual.
            internal DirectoryEntry[] Filter(string text)
            {
                var term = text.EndsWith(".exe", StringComparison.OrdinalIgnoreCase)
                    ? text.Substring(0, text.Length - 4).Trim() : text;
                var matches = term == "" && !Browsing ? Array.Empty<DirectoryEntry>() :
                    store.Current.Entries.Where(site => site.Matches(term)).ToArray();
                var visible = Browsing || matches.Length > 0;
                Find<StackPanel>("DirectoryPanel").Visibility = visible ? Visibility.Visible : Visibility.Collapsed;
                Find<StackPanel>("SurveyTiles").Visibility =
                    Browsing && text.Length == 0 ? Visibility.Collapsed : Visibility.Visible;
                Find<Button>("DirectoryToggle").Content = English.T(Browsing ? "К выбору" : "Каталог");
                Find<Button>("SurveyAll").Visibility = Find<Button>("SurveyNone").Visibility =
                    Browsing ? Visibility.Collapsed : Visibility.Visible;
                list.Children.Clear();
                if (!visible) return matches;

                Find<TextBlock>("DirectorySource").Text = English.T(store.IsBundled ? "Встроенный каталог" : "Каталог")
                    + "  ·  v" + store.Current.Revision.ToString(CultureInfo.InvariantCulture);
                actions.Visibility = Browsing ? Visibility.Visible : Visibility.Collapsed;
                Find<Button>("DirectoryUndo").Visibility = store.CanUndo ? Visibility.Visible : Visibility.Collapsed;
                Find<Button>("DirectoryReset").Visibility = store.IsBundled ? Visibility.Collapsed : Visibility.Visible;
                Find<TextBlock>("DirectoryHint").Visibility = Browsing ? Visibility.Visible : Visibility.Collapsed;
                foreach (var site in matches)
                {
                    if (!cards.TryGetValue(site, out var card)) cards[site] = card = MakeCard(site);
                    list.Children.Add(card);
                }
                return matches;
            }

            private void Restore(Action restore)
            {
                if (download != null) return;
                try
                {
                    restore();
                    cards.Clear();
                    Notice("Каталог восстановлен. Выбор сайтов сохранён.");
                    refresh();
                }
                catch (Exception) { Notice("Не удалось сохранить каталог.", true); }
            }

            private async Task Update()
            {
                if (download != null) return;
                actions.IsEnabled = false;
                download = new CancellationTokenSource();
                var token = download.Token;
                Notice("Проверяем каталог на GitHub…");
                try
                {
                    var envelope = await CatalogFeed.DownloadAsync(token);
                    token.ThrowIfCancellationRequested();
                    var next = DirectoryIndex.Signed(envelope);
                    // The same offline core check used for typed sites rejects
                    // public suffixes and reserved names, including private TLDs.
                    foreach (var site in next.Entries)
                    {
                        if (!await validate(site.Id)) throw new InvalidDataException();
                        token.ThrowIfCancellationRequested();
                    }
                    try
                    {
                        bool changed = store.Install(next);
                        cards.Clear();
                        Notice(changed ? "Каталог обновлён. Выбор сайтов сохранён." : "Каталог актуален.");
                        refresh();
                    }
                    catch (UnauthorizedAccessException) { Notice("Не удалось сохранить каталог.", true); }
                }
                catch (Exception) when (token.IsCancellationRequested) { }
                catch (Exception)
                {
                    Notice("Не удалось загрузить или проверить каталог. Сохранена текущая версия.", true);
                }
                finally
                {
                    download.Dispose();
                    download = null;
                    actions.IsEnabled = true;
                }
            }
        }
    }
}
