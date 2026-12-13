# Dot-sourced by check-desktop.ps1 on the WPF dispatcher thread.
function Get-IntroFrame([System.Windows.Controls.Border]$Root) {
    $Root.UpdateLayout()
    if ($Root.ActualWidth -ne 588 -or $Root.ActualHeight -ne 264) {
        throw "Unexpected intro layout ($($Root.ActualWidth) x $($Root.ActualHeight))."
    }
    $bitmap = [System.Windows.Media.Imaging.RenderTargetBitmap]::new(
        588, 264, 96, 96, [System.Windows.Media.PixelFormats]::Pbgra32)
    $bitmap.Render($Root)
    return $bitmap
}

function Save-IntroPng($Bitmap, [string]$Path) {
    $encoder = [System.Windows.Media.Imaging.PngBitmapEncoder]::new()
    $encoder.Frames.Add([System.Windows.Media.Imaging.BitmapFrame]::Create($Bitmap))
    $stream = [IO.File]::Create($Path)
    try { $encoder.Save($stream) } finally { $stream.Dispose() }
}

function Save-IntroFrames([Reflection.Assembly]$Assembly) {
    # Record a separate playback. Keep PNG compression off the animation clock.
    $intro = [Activator]::CreateInstance($Assembly.GetType('Volna.Intro', $true), $true)
    $frames = [Collections.Generic.List[object]]::new()
    try {
        $intro.Show()
        Invoke-UiEvents
        $clock = [Diagnostics.Stopwatch]::StartNew()
        for ($i = 0; $i -lt 40; $i++) {
            # Deadlines are relative to the start, not the previous render.
            while ($clock.ElapsedMilliseconds -lt 40 * $i -and $intro.IsVisible) {
                Invoke-UiEvents
                [Threading.Thread]::Sleep(3)
            }
            Invoke-UiEvents
            if (-not $intro.IsVisible) { break }
            $frames.Add((Get-IntroFrame $intro.Content))
        }
    } finally {
        if ($intro.IsVisible) { $intro.Close() }
    }
    if ($frames.Count -eq 0) { throw 'No intro frames recorded.' }
    $directory = Join-Path $outputDir 'intro-frames'
    $null = New-Item -ItemType Directory -Force -Path $directory
    for ($i = 0; $i -lt $frames.Count; $i++) {
        Save-IntroPng $frames[$i] (Join-Path $directory ('{0:D3}.png' -f $i))
    }
    Write-Host "Rendered $($frames.Count) intro frames at 25 fps."
}

function Test-Intro([Reflection.Assembly]$Assembly) {
    $introType = $Assembly.GetType('Volna.Intro', $true)
    $intro = [Activator]::CreateInstance($introType, $true)
    # Check Skip inside Loaded. On a cold runner the first dispatcher pump
    # can also process the auto-close timer before it returns to PowerShell.
    $skipCheck = @{ Opened = $false; Closed = $false }
    $onLoaded = [System.Windows.RoutedEventHandler]{
        param($sender, $eventArgs)
        $skipCheck.Opened = $sender.IsVisible -and -not $sender.Finished.IsCompleted
        $sender.Skip()
        $skipCheck.Closed = -not $sender.IsVisible -and $sender.Finished.IsCompleted
    }
    try {
        $intro.add_Loaded($onLoaded)
        $intro.Show()
        Invoke-UiEvents
        if (-not $skipCheck.Opened) { throw 'Intro was not visible at Loaded.' }
        if (-not $skipCheck.Closed) { throw 'Skip did not close the intro immediately.' }
    } finally {
        $intro.remove_Loaded($onLoaded)
        if ($intro.IsVisible) { $intro.Close() }
    }

    $intro = [Activator]::CreateInstance($introType, $true)
    try {
        $root = $intro.Content.FindName('IntroRoot')
        $wave = $root.FindName('Wave1')
        $title = $root.FindName('Wordmark')
        $author = $root.FindName('Author')
        $intro.Show()
        Invoke-UiEvents
        if (-not $author.IsVisible -or $null -eq $author.Source -or $author.Source.PixelWidth -le 0 -or
            -not $title.IsVisible -or [string]::IsNullOrWhiteSpace($title.Text) -or -not $wave.IsVisible) {
            throw 'Missing intro image, title or wave.'
        }

        # Observe interpolation, then take the still during the fully visible
        # portion. Do not expect any particular frame at a precise timestamp.
        $clock = [Diagnostics.Stopwatch]::StartNew()
        $seen = @{ Drawing = $false; Fading = $false; Still = $null }
        Wait-UiCondition {
            if ($intro.Finished.IsCompleted) { return $true }
            if ($wave.StrokeDashOffset -gt 0 -and $wave.StrokeDashOffset -lt 10) { $seen.Drawing = $true }
            if ($title.Opacity -gt 0 -and $title.Opacity -lt 1) { $seen.Fading = $true }
            if ($null -eq $seen.Still -and $clock.ElapsedMilliseconds -ge 900 -and
                $root.Opacity -ge 0.99 -and $title.Opacity -ge 0.99 -and $wave.StrokeDashOffset -le 0.01) {
                $seen.Still = Get-IntroFrame $root
            }
            return $false
        } 'the animated intro to close automatically'
        if ($intro.IsVisible -or $intro.Finished.IsFaulted -or $intro.Finished.IsCanceled) {
            throw 'Intro did not finish normally.'
        }
        if (-not $seen.Drawing -or -not $seen.Fading -or $null -eq $seen.Still) {
            throw "Incomplete intro animation (wave=$($seen.Drawing), title=$($seen.Fading), still=$($null -ne $seen.Still))."
        }
        Save-IntroPng $seen.Still (Join-Path $outputDir 'intro.png')
        Write-Host 'Intro animation, automatic close, skip and intro.png passed.'
    } finally {
        if ($intro.IsVisible) { $intro.Close() }
    }
    if ($env:VOLNA_TEST_DNS_PING -eq '1') { Save-IntroFrames $Assembly }
}
