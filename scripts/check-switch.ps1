function Test-SwitchLayout {
    try {
        Invoke-UiButton 'ProfilesTab'
        $source = Get-UiElement 'AutoCheck'
        $source.BringIntoView()
        Invoke-UiEvents
        $window.UpdateLayout()
        if (-not $source.IsVisible -or -not $source.Focusable -or -not $source.IsTabStop) {
            throw 'The automatic check switch must be accessible by keyboard on Profiles.'
        }
        Test-SwitchFocusRing $source
    } finally { Invoke-UiButton 'OverviewTab' }
}

# Emulate the keyboard focus adorner without taking focus or changing AutoCheck.
function Test-SwitchFocusRing($source) {
    foreach ($percent in 100, 125, 150, 175, 200) {
        $scale = $percent / 100.0
        $view = [System.Windows.Controls.Grid]::new()
        $view.UseLayoutRounding = $source.UseLayoutRounding
        $view.Background = $window.FindResource('Surface')
        foreach ($key in 'Accent', 'Ink') { $view.Resources[$key] = $window.FindResource($key) }

        $box = [System.Windows.Controls.CheckBox]::new()
        foreach ($key in 'Style', 'Content', 'Height', 'FontFamily', 'FontSize', 'Language', 'IsChecked') {
            $box.$key = $source.$key
        }
        [System.Windows.Media.TextOptions]::SetTextFormattingMode($box,
            [System.Windows.Media.TextOptions]::GetTextFormattingMode($source))
        $box.IsChecked = $true
        $box.Margin = [System.Windows.Thickness]::new(12)
        $null = $view.Children.Add($box)
        [System.Windows.Media.VisualTreeHelper]::SetRootDpi($view, [System.Windows.DpiScale]::new($scale, $scale))

        # Size the row before adding the focus visual. Its own desired height
        # must not conceal a ring that would be clipped in the real template.
        $view.Measure([System.Windows.Size]::new([double]::PositiveInfinity, [double]::PositiveInfinity))
        $size = $view.DesiredSize
        $focus = [System.Windows.Controls.Control]::new()
        $focus.Style = $source.FocusVisualStyle
        $focus.Margin = $box.Margin
        $null = $view.Children.Add($focus)
        $view.Measure($size)
        $view.Arrange([System.Windows.Rect]::new($size))
        $view.UpdateLayout()

        $ring = $focus.Template.FindName('FocusRing', $focus)
        $track = $box.Template.FindName('Track', $box)
        if ($null -eq $ring -or $null -eq $ring.BorderBrush -or $null -eq $track) {
            throw "Missing switch or keyboard focus visual at $percent%."
        }
        $r = $ring.TransformToVisual($box).TransformBounds([System.Windows.Rect]::new($ring.RenderSize))
        $t = $track.TransformToVisual($box).TransformBounds([System.Windows.Rect]::new($track.RenderSize))
        $dx = ($r.Left + $r.Right - $t.Left - $t.Right) / 2
        $dy = ($r.Top + $r.Bottom - $t.Top - $t.Bottom) / 2
        if ($ring.ActualWidth -lt 46 -or $ring.ActualHeight -lt 30 -or
            $source.ActualHeight -lt $ring.ActualHeight -or -not $r.Contains($t) -or
            -not ([System.Windows.Rect]::new($box.RenderSize)).Contains($r) -or
            [Math]::Abs($dx * $scale) -gt 0.51 -or [Math]::Abs($dy * $scale) -gt 0.51) {
            throw "Misaligned or clipped focus at $percent%: box=$($box.RenderSize), ring=$r, track=$t."
        }

        $dpi = 96 * $scale
        $bitmap = [System.Windows.Media.Imaging.RenderTargetBitmap]::new(
            [Math]::Ceiling($size.Width * $scale), [Math]::Ceiling($size.Height * $scale),
            $dpi, $dpi, [System.Windows.Media.PixelFormats]::Pbgra32)
        $bitmap.Render($view)
        $encoder = [System.Windows.Media.Imaging.PngBitmapEncoder]::new()
        $encoder.Frames.Add([System.Windows.Media.Imaging.BitmapFrame]::Create($bitmap))
        $stream = [IO.File]::Create((Join-Path $outputDir "switch-$percent.png"))
        try { $encoder.Save($stream) } finally { $stream.Dispose() }
        Write-Host "AutoCheck at $percent%: box=$($box.RenderSize), ring=$r, track=$t."
    }
}
