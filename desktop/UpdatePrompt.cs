using System;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Input;
using System.Windows.Media;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private Border updatePrompt;
        private TextBlock promptVersion, promptQuestion, promptHint;
        private Button installOffer, laterOffer;
        private IInputElement oldUpdateFocus;

        private void InitializeUpdatePrompt()
        {
            var shell = Get<Grid>("Shell");
            var body = new StackPanel();
            var card = new Border {
                Child = body, CornerRadius = new CornerRadius(22), Padding = new Thickness(26),
                HorizontalAlignment = HorizontalAlignment.Center, VerticalAlignment = VerticalAlignment.Center,
                MaxWidth = 462, Margin = new Thickness(22), BorderThickness = new Thickness(1)
            };
            card.SetResourceReference(Border.BackgroundProperty, "Surface");
            card.SetResourceReference(Border.BorderBrushProperty, "Line");
            updatePrompt = new Border {
                Child = card, Visibility = Visibility.Collapsed,
                Background = new SolidColorBrush(Color.FromArgb(146, 6, 15, 36))
            };
            KeyboardNavigation.SetTabNavigation(updatePrompt, KeyboardNavigationMode.Cycle);
            KeyboardNavigation.SetControlTabNavigation(updatePrompt, KeyboardNavigationMode.Cycle);
            shell.Children.Add(updatePrompt);
            Window.RegisterName("UpdatePrompt", updatePrompt);

            var version = new StackPanel { Orientation = Orientation.Horizontal };
            var glyph = new System.Windows.Shapes.Path {
                Data = Geometry.Parse("M12 3V15 M6 9L12 15 18 9 M3 16V19Q3 21 5 21H19Q21 21 21 19V16"),
                Stroke = Brushes.White, StrokeThickness = 2,
                StrokeStartLineCap = PenLineCap.Round, StrokeEndLineCap = PenLineCap.Round,
                StrokeLineJoin = PenLineJoin.Round, Height = 24, Width = 24
            };
            var tile = new Border { Child = glyph, CornerRadius = new CornerRadius(11), Padding = new Thickness(7) };
            tile.SetResourceReference(Border.BackgroundProperty, "Brand");
            version.Children.Add(tile);
            promptVersion = new TextBlock { FontSize = 15, FontWeight = FontWeights.SemiBold,
                VerticalAlignment = VerticalAlignment.Center, Margin = new Thickness(12,0,0,0) };
            promptVersion.SetResourceReference(TextBlock.ForegroundProperty, "Accent");
            version.Children.Add(promptVersion);
            body.Children.Add(version);
            promptQuestion = new TextBlock { FontSize = 21, FontWeight = FontWeights.SemiBold,
                TextWrapping = TextWrapping.Wrap, Margin = new Thickness(0,16,0,8) };
            body.Children.Add(promptQuestion);
            promptHint = new TextBlock { FontSize = 14, TextWrapping = TextWrapping.Wrap, LineHeight = 21 };
            promptHint.SetResourceReference(TextBlock.ForegroundProperty, "Muted");
            body.Children.Add(promptHint);
            var actions = new System.Windows.Controls.Primitives.UniformGrid {
                Rows = 1, Margin = new Thickness(0,22,0,0)
            };
            laterOffer = new Button { MinHeight = 42, Margin = new Thickness(0,0,6,0) };
            installOffer = new Button { MinHeight = 42, Margin = new Thickness(6,0,0,0) };
            installOffer.SetResourceReference(FrameworkElement.StyleProperty, "Primary");
            Window.RegisterName("InstallOffer", installOffer);
            Window.RegisterName("LaterOffer", laterOffer);
            actions.Children.Add(laterOffer);
            actions.Children.Add(installOffer);
            body.Children.Add(actions);
            installOffer.Click += async (_, e) => await UpdateNow();
            laterOffer.Click += (_, e) => DeferUpdate();
            updatePrompt.PreviewKeyDown += (_, e) =>
            {
                if (e.Key != Key.Escape) return;
                // Escape only opens settings. Never interpret a dismissal as
                // consent to install on a future launch.
                e.Handled = true;
                Navigate("Help");
            };
            Window.IsVisibleChanged += (_, e) => RefreshUpdatePrompt();
            Window.StateChanged += (_, e) => RefreshUpdatePrompt();
            Window.Activated += (_, e) => Window.Dispatcher.InvokeAsync(RefreshUpdatePrompt);
        }

        private void RefreshUpdatePrompt()
        {
            if (updatePrompt == null) return;
            bool show = HasPreparedUpdate && manualOffer != null && page != "Help" && CanUpdate &&
                !decidingClose && Window.IsVisible && Window.WindowState != WindowState.Minimized;
            if (show)
                foreach (Window child in Window.OwnedWindows)
                    if (child.IsVisible) { show = false; break; }
            if (show == (updatePrompt.Visibility == Visibility.Visible)) return;
            var root = Get<DockPanel>("Root");
            root.IsHitTestVisible = !show;
            if (show)
            {
                oldUpdateFocus = Keyboard.FocusedElement;
                promptVersion.Text = English.T("Волна") + "  " + manualOffer;
                promptQuestion.Text = English.T("Обновление загружено, установить?");
                promptHint.Text = English.T("Волна отключит профиль и восстановит сетевые настройки. Если выбрать «Позже», обновление установится при следующем запуске.");
                laterOffer.Content = English.T("Позже");
                installOffer.Content = English.T("Установить");
                updatePrompt.Visibility = Visibility.Visible;
                Enter((FrameworkElement)updatePrompt.Child);
                // Keep Enter from accepting an update accidentally.
                updatePrompt.Focusable = true;
                updatePrompt.Focus();
            }
            else
            {
                updatePrompt.Visibility = Visibility.Collapsed;
                if (oldUpdateFocus != null && Window.IsActive && !closing) Keyboard.Focus(oldUpdateFocus);
                oldUpdateFocus = null;
            }
        }
    }
}
