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

function Set-IntroTime($Story, $Root, [int]$Milliseconds) {
    # Seek changes the timeline on the next tick. SeekAlignedToLastTick
    # updates the real animated properties before we inspect the frame.
    $Story.SeekAlignedToLastTick($Root, [TimeSpan]::FromMilliseconds($Milliseconds),
        [System.Windows.Media.Animation.TimeSeekOrigin]::BeginTime)
}

function Save-IntroFrames($Story, $Root) {
    $directory = Join-Path $outputDir 'intro-frames'
    $null = New-Item -ItemType Directory -Force -Path $directory
    for ($i = 0; $i -lt 40; $i++) {
        Set-IntroTime $Story $Root (40 * $i)
        Save-IntroPng (Get-IntroFrame $Root) (Join-Path $directory ('{0:D3}.png' -f $i))
    }
    Write-Host 'Rendered 40 intro frames at 25 fps.'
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

    # Exercise the production timer without sampling individual frames.
    $intro = [Activator]::CreateInstance($introType, $true)
    try {
        $intro.Show()
        Wait-UiCondition { $intro.Finished.IsCompleted } 'the animated intro to close automatically'
        if ($intro.IsVisible -or $intro.Finished.IsFaulted -or $intro.Finished.IsCanceled) {
            throw 'Intro did not finish normally.'
        }
    } finally { if ($intro.IsVisible) { $intro.Close() } }

    # Hold a different instance open for deterministic visual checks.
    $intro = [Activator]::CreateInstance($introType, $true)
    $flags = [Reflection.BindingFlags]'Instance,NonPublic'
    $clock = $introType.GetField('timer',$flags).GetValue($intro)
    $story = $introType.GetField('story',$flags).GetValue($intro)
    $root = $intro.Content.FindName('IntroRoot')
    $hold = [System.Windows.RoutedEventHandler]{
        param($sender, $eventArgs)
        $clock.Stop()
        $story.Pause($sender.Content)
    }
    try {
        $intro.add_Loaded($hold)
        $intro.Show()
        Invoke-UiEvents
        $wave = $root.FindName('Wave1')
        $title = $root.FindName('Wordmark')
        $author = $root.FindName('Author')
        if (-not $author.IsVisible -or $null -eq $author.Source -or $author.Source.PixelWidth -le 0 -or
            -not $title.IsVisible -or [string]::IsNullOrWhiteSpace($title.Text) -or -not $wave.IsVisible) {
            throw 'Missing intro image, title or wave.'
        }
        Set-IntroTime $story $root 320
        if ($wave.StrokeDashOffset -le 0 -or $wave.StrokeDashOffset -ge 10 -or
            $title.Opacity -le 0 -or $title.Opacity -ge 1) {
            throw 'Missing intro wave or title interpolation at 320 ms.'
        }
        Set-IntroTime $story $root 1000
        if ($root.Opacity -lt 0.99 -or $title.Opacity -lt 0.99 -or $wave.StrokeDashOffset -gt 0.01 -or
            $root.FindName('Signature').Opacity -lt 0.99) { throw 'Incomplete intro at 1000 ms.' }
        Save-IntroPng (Get-IntroFrame $root) (Join-Path $outputDir 'intro.png')
        Set-IntroTime $story $root 1550
        if ($root.Opacity -le 0 -or $root.Opacity -ge 1) { throw 'Intro did not fade out.' }
        if ($env:VOLNA_TEST_DNS_PING -eq '1') { Save-IntroFrames $story $root }
        Write-Host 'Intro animation, automatic close, skip and intro.png passed.'
    } finally {
        $intro.remove_Loaded($hold)
        if ($intro.IsVisible) { $intro.Close() }
    }
}
