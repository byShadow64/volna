using System;
using System.Collections.Generic;
using System.Linq;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Controls.Primitives;
using System.Windows.Input;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private bool surveyOpen;

        private string[] ShowSurvey(string[] defaults, bool tune)
        {
            if (surveyOpen || closing || disconnected) return null;
            var draft = NewSurvey(defaults, tune);
            var focus = Keyboard.FocusedElement;
            surveyOpen = true;
            try
            {
                var dialog = CreateSurvey(draft);
                if (!tune) ((Button)dialog.FindName("SurveyStart")).Content = English.T("Сохранить");
                if (dialog.ShowDialog() != true || closing || disconnected) return null;
                lastSurvey = draft;
                if (!StoreSurvey(draft))
                    MessageBox.Show(Window, English.T("Не удалось сохранить выбор. Он действует до закрытия Волны."),
                        English.T("Волна"), MessageBoxButton.OK, MessageBoxImage.Warning);
                return draft.Services();
            }
            finally
            {
                surveyOpen = false;
                if (focus != null && Window.IsVisible && Window.IsActive) Keyboard.Focus(focus);
            }
        }

        // Edits are isolated. Escape and cancellation do not overwrite a saved choice.
        private SurveyDraft NewSurvey(string[] defaults, bool tune)
        {
            // Tune reopens the last confirmation. Manual edits start with the
            // live profile checkboxes, including an intentionally empty set.
            if (tune && lastSurvey != null) return SurveyDraft.Decode(lastSurvey.Encode());
            var draft = new SurveyDraft();
            foreach (var id in defaults ?? Array.Empty<string>())
            {
                draft.Select(id);
                // An explicit choice of all AI sites is an aggregate again.
                // Do not turn it into five routes with old per-site symptoms.
                string issue = lastSurvey?.Issue(id) ?? "auto";
                if (issue != "auto") draft.Issues[id] = issue;
            }
            if (lastSurvey != null)
                foreach (var id in lastSurvey.Custom.Except(draft.Custom).Take(MaxSurveySites - draft.Custom.Count))
                    draft.Custom.Add(id);
            return draft;
        }

        private async Task<bool> IsPublicSite(string id)
        {
            // The core owns the public suffix list. This call does no DNS lookup.
            var request = json.Serialize(new { action = "validate-site", services = new[] { id } });
            var reply = json.Deserialize<Reply>(await client.RequestAsync(request));
            return reply != null && String.IsNullOrEmpty(reply.error);
        }

        private Window CreateSurvey(SurveyDraft draft)
        {
            Window dialog;
            using (var stream = typeof(Desktop).Assembly.GetManifestResourceStream("Survey.xaml"))
                dialog = (Window)English.Read(stream, false, true);
            ApplyPalette(dialog, dark, false);
            dialog.Owner = Window;
            var minimum = new Size(480, 386);
            var preferred = new Size(dialog.Width, dialog.Height);
            void Fit() => FitToArea(dialog, minimum, preferred, new Size(Window.ActualWidth, Window.ActualHeight));
            Fit();
            dialog.DpiChanged += (_, e) => dialog.Dispatcher.BeginInvoke(new Action(Fit));

            T Control<T>(string name) where T : FrameworkElement => (T)dialog.FindName(name);
            var root = Control<Grid>("SurveyRoot");
            var list = Control<StackPanel>("SurveyTiles");
            var issues = Control<StackPanel>("SurveyIssues");
            var search = Control<TextBox>("SurveySearch");
            var scroll = Control<ScrollViewer>("SurveyScroll");
            var add = Control<Button>("SurveyAdd");
            var all = Control<Button>("SurveyAll");
            var none = Control<Button>("SurveyNone");
            var submit = Control<Button>("SurveyStart");
            var toggle = Control<Button>("IssueToggle");
            var clear = Control<Button>("SearchClear");
            var notice = Control<TextBlock>("SurveyMessage");
            var tiles = new Dictionary<string,ToggleButton>();
            var groups = new List<UniformGrid>();
            var inIssues = false;
            var validating = false;
            DirectoryView directory = null;
            directory = new DirectoryView(dialog, draft, Add, IsPublicSite, Filter);

            void Message(string text, bool invalid = false)
            {
                notice.Text = English.T(text);
                notice.SetResourceReference(TextBlock.ForegroundProperty, invalid ? "Bad" : "Muted");
                notice.Visibility = String.IsNullOrEmpty(text) ? Visibility.Collapsed : Visibility.Visible;
            }

            void Refresh()
            {
                directory.SyncSelection();
                int n = draft.Selected.Count;
                Control<TextBlock>("SurveyCount").Text = English.T("Выбрано") + "  " + n;
                bool pendingInput = !String.IsNullOrWhiteSpace(search.Text) &&
                    (notice.Visibility == Visibility.Visible || add.Tag is string id && !draft.Selected.Contains(id));
                toggle.IsEnabled = submit.IsEnabled = !validating && n > 0 && !pendingInput;
                none.IsEnabled = n > 0;
                all.IsEnabled = n < tiles.Count;
                submit.IsDefault = inIssues || String.IsNullOrWhiteSpace(search.Text);
            }

            void Resize()
            {
                var width = list.ActualWidth;
                int columns = width >= 609 ? 3 : width >= 398 ? 2 : 1;
                foreach (var group in groups) group.Columns = columns;
                var actions = Control<StackPanel>("SurveyActions");
                bool narrow = dialog.ActualWidth < 718;
                DockPanel.SetDock(actions, narrow ? Dock.Top : Dock.Right);
                actions.HorizontalAlignment = HorizontalAlignment.Right;
            }

            DockPanel Service(string id)
            {
                var panel = new DockPanel();
                var icon = ServiceIcon(id, 22);
                icon.Margin = new Thickness(0,0,9,0);
                panel.Children.Add(icon);
                var name = new TextBlock { Text = ServiceLabel(id), TextWrapping = TextWrapping.Wrap, FontSize = 14,
                    FontWeight = FontWeights.SemiBold, VerticalAlignment = VerticalAlignment.Center };
                name.SetResourceReference(TextBlock.ForegroundProperty, "Ink");
                panel.Children.Add(name);
                return panel;
            }

            void Choices()
            {
                issues.Children.Clear();
                foreach (var id in draft.Ordered.Where(draft.Selected.Contains))
                {
                    var row = new DockPanel { Margin = new Thickness(0,0,0,8) };
                    var picker = new ComboBox { Width = 282, Margin = new Thickness(12,0,0,0), Tag = id };
                    AutomationProperties.SetAutomationId(picker, "Symptom-" + id);
                    AutomationProperties.SetName(picker, ServiceLabel(id));
                    foreach (var code in SurveyIssues) picker.Items.Add(SymptomLabel(code));
                    picker.SelectedIndex = Array.IndexOf(SurveyIssues, draft.Issue(id));
                    picker.SelectionChanged += (_, args) =>
                    {
                        if (picker.SelectedIndex >= 0) draft.Issues[id] = SurveyIssues[picker.SelectedIndex];
                    };
                    void FitIssue()
                    {
                        bool stack = issues.ActualWidth < 504;
                        DockPanel.SetDock(picker, stack ? Dock.Bottom : Dock.Right);
                        picker.Width = stack ? Double.NaN : 282;
                        picker.Margin = stack ? new Thickness(0,7,0,0) : new Thickness(12,0,0,0);
                    }
                    row.SizeChanged += (_, args) => FitIssue();
                    FitIssue();
                    row.Children.Add(picker);
                    row.Children.Add(Service(id));
                    var card = new Border { Child = row, Padding = new Thickness(12,9,12,1),
                        CornerRadius = new CornerRadius(10), Margin = new Thickness(0,0,0,8) };
                    card.SetResourceReference(Border.BackgroundProperty, "Surface");
                    issues.Children.Add(card);
                }
            }

            void Rebuild()
            {
                tiles.Clear();
                groups.Clear();
                list.Children.Clear();
                void Group(string groupName, IEnumerable<string> ids)
                {
                    var heading = new TextBlock { Text = English.T(groupName), Margin = new Thickness(5,9,4,3),
                        FontSize = 13, FontWeight = FontWeights.SemiBold };
                    heading.SetResourceReference(TextBlock.ForegroundProperty, "Muted");
                    list.Children.Add(heading);
                    var group = new UniformGrid { Columns = 3, Tag = heading };
                    groups.Add(group);
                    list.Children.Add(group);
                    foreach (string id in ids)
                    {
                        var tile = new ToggleButton { Style = (Style)root.FindResource("SurveyTile"),
                            Content = Service(id), Tag = id, IsChecked = draft.Selected.Contains(id) };
                        AutomationProperties.SetAutomationId(tile, "Service-" + id);
                        AutomationProperties.SetName(tile, ServiceLabel(id));
                        tiles.Add(id, tile);
                        tile.Click += (_, args) =>
                        {
                            if (tile.IsChecked == true) draft.Selected.Add(id);
                            else draft.Selected.Remove(id);
                            Tap(tile);
                            Refresh();
                        };
                        var shell = new DockPanel { Margin = new Thickness(4) };
                        if (id.StartsWith("site:", StringComparison.Ordinal))
                        {
                            var remove = new Button { Style = (Style)dialog.FindResource("Quiet"), Width = 28,
                                Padding = new Thickness(), Content = "×", FontSize = 19, ToolTip = English.T("Удалить сайт") };
                            AutomationProperties.SetAutomationId(remove, "Remove-" + id);
                            AutomationProperties.SetName(remove, English.T("Удалить сайт") + " " + ServiceLabel(id));
                            remove.Click += (_, args) =>
                            {
                                draft.Custom.Remove(id);
                                draft.Selected.Remove(id);
                                draft.Issues.Remove(id);
                                Rebuild();
                                Filter();
                                search.Focus();
                            };
                            DockPanel.SetDock(remove, Dock.Right);
                            shell.Children.Add(remove);
                        }
                        shell.Children.Add(tile);
                        group.Children.Add(shell);
                    }
                }
                if (draft.Custom.Count != 0) Group("Свои сайты", draft.Custom);
                foreach (var group in SurveyCatalog.GroupBy(s => s.Group)) Group(group.Key, group.Select(s => s.Id));
                Resize();
                Refresh();
            }

            void Filter()
            {
                string query = search.Text.Trim();
                bool empty = query.Length == 0;
                bool Contains(string s) => s.IndexOf(query, StringComparison.OrdinalIgnoreCase) >= 0;
                string exact = empty ? null : SurveyInput(query);
                clear.Visibility = add.Visibility = empty ? Visibility.Collapsed : Visibility.Visible;
                Control<TextBlock>("SurveyPlaceholder").Visibility = empty ? Visibility.Visible : Visibility.Collapsed;
                var matches = new HashSet<string>(SurveyCatalog.Where(s => Contains(s.Name) || Contains(English.T(s.Group))
                    || s.Aliases.Any(Contains) || s.Domains.Any(Contains)).Select(s => s.Id));
                matches.UnionWith(draft.Custom.Where(id => Contains(ServiceLabel(id))));
                if (exact != null && tiles.ContainsKey(exact)) matches.Add(exact);
                var suggestions = directory.Filter(query);
                if (!empty && exact == null && matches.Count == 0 && suggestions.Length == 1)
                    exact = suggestions[0].Id;
                foreach (var pair in tiles) ((DockPanel)pair.Value.Parent).Visibility =
                    empty || matches.Contains(pair.Key) ? Visibility.Visible : Visibility.Collapsed;
                foreach (var group in groups)
                    ((TextBlock)group.Tag).Visibility = group.Visibility =
                        group.Children.Cast<DockPanel>().Any(p => p.Visibility == Visibility.Visible)
                        ? Visibility.Visible : Visibility.Collapsed;
                bool custom = exact != null && !tiles.ContainsKey(exact);
                add.IsEnabled = exact != null || matches.Count == 1;
                add.Tag = exact ?? (matches.Count == 1 ? matches.First() : null);
                add.Content = English.T(custom ? "Добавить сайт" : "Выбрать сервис");
                if (!empty && custom) Message(ServiceLabel(exact));
                else if (!empty && matches.Count == 0 && suggestions.Length == 0)
                    Message(query.Contains(".")
                        ? "Введите публичное доменное имя без логина и пароля." : "Сервис не найден. Введите адрес его сайта.");
                else Message("");
                scroll.ScrollToTop();
                Refresh();
            }

            async Task Add(string id)
            {
                if (validating || id == null) return;
                if (!tiles.ContainsKey(id))
                {
                    if (draft.Custom.Count >= MaxSurveySites)
                    {
                        Message("Можно добавить до четырёх сайтов. Удалите один из списка.", true);
                        return;
                    }
                    validating = true;
                    Control<StackPanel>("SearchBar").IsEnabled = list.IsEnabled = false;
                    Refresh();
                    try
                    {
                        if (!await IsPublicSite(id))
                        {
                            Message("Введите публичное доменное имя без логина и пароля.", true);
                            return;
                        }
                    }
                    catch (Exception)
                    {
                        Message("Нет связи с ядром Волны. Перезапустите приложение.", true);
                        return;
                    }
                    finally
                    {
                        validating = false;
                        Control<StackPanel>("SearchBar").IsEnabled = list.IsEnabled = true;
                        Refresh();
                    }
                    if (!dialog.IsVisible) return;
                    draft.Select(id);
                    Rebuild();
                }
                draft.Select(id);
                tiles[id].IsChecked = true;
                directory.Browsing = false;
                if (search.Text.Length == 0) Filter();
                else search.Clear();
                tiles[id].Focus();
                tiles[id].BringIntoView();
                Refresh();
            }

            void SelectAll(bool value)
            {
                search.Clear();
                if (value) draft.Selected.UnionWith(draft.Ordered);
                else draft.Selected.Clear();
                foreach (var tile in tiles.Values) tile.IsChecked = value;
                Refresh();
            }

            toggle.Click += (_, args) =>
            {
                inIssues = !inIssues;
                if (inIssues) Choices();
                Control<StackPanel>("SearchBar").Visibility = Control<StackPanel>("SurveyPanels").Visibility =
                    inIssues ? Visibility.Collapsed : Visibility.Visible;
                issues.Visibility = inIssues ? Visibility.Visible : Visibility.Collapsed;
                Control<TextBlock>("SurveyTitle").Text = English.T(inIssues ? "Уточните проблему" : "Что не работает?");
                toggle.Content = English.T(inIssues ? "К выбору" : "Указать симптомы");
                scroll.ScrollToTop();
                Enter(inIssues ? issues : list);
                Refresh();
            };
            Control<Button>("DirectoryToggle").Click += (_, args) =>
            {
                directory.Browsing = !directory.Browsing;
                if (search.Text.Length == 0) Filter();
                else search.Clear();
                search.Focus();
            };
            search.TextChanged += (_, args) => Filter();
            search.PreviewKeyDown += async (_, args) =>
            {
                if (args.Key != Key.Enter || String.IsNullOrWhiteSpace(search.Text)) return;
                args.Handled = true;
                await Add(add.Tag as string);
            };
            clear.Click += (_, args) => { search.Clear(); search.Focus(); };
            all.Click += (_, args) => SelectAll(true);
            none.Click += (_, args) => SelectAll(false);
            add.Click += async (_, args) => await Add(add.Tag as string);
            submit.Click += (_, args) =>
            {
                if (submit.IsEnabled) dialog.DialogResult = true;
            };
            list.SizeChanged += (_, args) => Resize();
            dialog.Loaded += (_, args) => { Resize(); Enter(root); search.Focus(); };
            Rebuild();
            Filter();
            return dialog;
        }
    }
}
