# Exercise the active profile in the real WPF window. Render only its header,
# excluding the PAC and any details of the runner's network.
function Test-ConnectedWaves {
    $hero = Get-UiElement 'Hero'
    $flow = Get-UiElement 'Flow'
    Wait-UiCondition { $flow.IsVisible -and $flow.Children.Count -eq 2 } 'the active wave'
    $front = $flow.Children[1].RenderTransform
    $frames = [Collections.Generic.List[object]]::new()
    $clock = [Diagnostics.Stopwatch]::StartNew()
    $initial = $front.X
    for ($i = 0; $i -lt 72; $i++) {
        while ($clock.ElapsedMilliseconds -lt (450 + 50 * $i)) {
            Invoke-UiEvents
            [Threading.Thread]::Sleep(4)
        }
        Invoke-UiEvents
        if ($i -eq 58) { $later = $front.X }
        if ($i -ne 0 -and $i -ne 71 -and $env:VOLNA_RECORD_WAVES -ne '1') { continue }
        $bitmap = [System.Windows.Media.Imaging.RenderTargetBitmap]::new(
            [Math]::Ceiling($hero.ActualWidth), [Math]::Ceiling($hero.ActualHeight),
            96, 96, [System.Windows.Media.PixelFormats]::Pbgra32)
        $bitmap.Render($hero)
        $frames.Add($bitmap)
    }
    if ([Math]::Abs($front.X - $initial) -lt 50 -or [Math]::Abs($front.X - $later) -lt 5) {
        throw 'Wave stopped during an active profile.'
    }
    for ($i = 0; $i -lt $frames.Count; $i++) {
        Save-IntroPng $frames[$i] (Join-Path $outputDir ('wave-{0:D3}.png' -f $i))
    }
    Invoke-UiButton 'DnsTab'
    if ($flow.Children.Count) { throw 'Wave still running on a hidden page.' }
    Invoke-UiButton 'OverviewTab'
    if (-not $flow.IsVisible) { throw 'Wave did not resume.' }
    $null = $configure.Invoke($desktop, @($false))
    if ($flow.Children.Count) { throw 'Wave ignored reduced motion.' }
    $null = $configure.Invoke($desktop, @($true))
    if (-not $flow.IsVisible) { throw 'Could not restart wave animation.' }
    Write-Host "Continuous wave, background pause and reduced motion passed ($($frames.Count) frames saved)."
}

function Test-VerticalScroll {
    $scroll = Get-UiElement 'Scroll'
    $bar = $scroll.Template.FindName('PART_VerticalScrollBar', $scroll)
    if (-not $bar.IsVisible -or $scroll.ScrollableHeight -le 0) { throw 'No scrollable area.' }
    $track = $bar.Template.FindName('PART_Track', $bar)
    $thumb = $track.Thumb
    $grip = $thumb.Template.FindName('Grip', $thumb)
    if (-not $grip.IsVisible -or $grip.Width -gt 7 -or $thumb.ActualWidth -lt 13) {
        throw 'Unexpected scrollbar size or default Windows grip.'
    }
    $before = $track.Thumb.TranslatePoint([System.Windows.Point]::new(0,0), $bar).Y
    $track.IncreaseRepeatButton.Command.Execute($null, $track.IncreaseRepeatButton)
    Wait-UiCondition { $scroll.VerticalOffset -gt 0 } 'page down'
    if ($track.Thumb.TranslatePoint([System.Windows.Point]::new(0,0), $bar).Y -le $before) {
        throw 'Scroll thumb did not follow content.'
    }
    $scroll.ScrollToTop()
    Wait-UiCondition { $scroll.VerticalOffset -eq 0 } 'scroll to top'
    Write-Host 'Themed scrollbar, page down and return to top passed.'
}
