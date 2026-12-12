# Standalone model test can run in pwsh after Add-Type desktop/ChartHistory.cs.
# The WPF portion is exercised with the real counters by check-desktop.ps1.
function Test-TrafficHistory([Reflection.Assembly]$Assembly) {
    $model = $Assembly.GetType('Volna.TrafficHistory', $true)
    $history = [Activator]::CreateInstance($model, $true)
    if ($history.Count -ne 0) { throw 'New history contains samples.' }
    if (-not [double]::IsNaN($model::Rate(1,2,1,2,1)) -or
        -not [double]::IsNaN($model::Rate(1,1,2,1,1)) -or
        -not [double]::IsNaN($model::Rate(1,1,1,2,6)) -or
        $model::Rate(1,1,9007199254740992,9007199254740993,1) -ne 1) {
        throw 'Rates must reject changed adapters, counter resets and long pauses without losing precision.'
    }
    foreach ($n in 0..1800) { $history.Add($n, $n * 1024, $n * 512) }
    if ($history.Count -ne 901 -or $history[0].Time -ne 900 -or
        $history[900].Upload -ne 921600 -or $history[900].Download -ne 1843200) {
        throw 'Traffic history lost order after wraparound.'
    }
    foreach ($seconds in 60,300,900) {
        $visible = $history.Count - $history.Start(1800 - $seconds)
        if ($visible -ne ($seconds + 1)) { throw "Incorrect history boundary for $seconds seconds." }
    }
    $history.Add(1800, 0, 0)
    $history.Add(1799, 0, 0)
    if ($history[900].Upload -ne 921600) { throw 'A duplicate or stale tick replaced the latest sample.' }
    $history.Add(1810, [double]::NaN, 0)
    if ($history.Count -ne 892 -or -not [double]::IsNaN($history[891].Download) -or $history[891].Upload -ne 0) {
        throw 'A measurement gap was confused with idle traffic.'
    }
    $history.Add(2711, 0, 0)
    if ($history.Count -ne 1 -or $history[0].Time -ne 2711) { throw 'A long sleep left stale history.' }
    $history.Clear()
    if ($history.Count -ne 0 -or $history.Start(0) -ne 0) { throw 'History was not cleared.' }
    Write-Host 'Traffic history, time range boundaries, gaps and wraparound passed.'
}

function Test-TrafficChart([Reflection.Assembly]$Assembly) {
    Test-TrafficHistory $Assembly
    $owner = $Assembly.GetType('Volna.Desktop', $true)
    $instance = [Reflection.BindingFlags]'NonPublic, Instance'
    $original = $owner.GetField('page', $instance).GetValue($desktop)
    $dark = $owner.GetField('dark', $instance)
    $initialDark = $dark.GetValue($desktop)
    try {
        Invoke-UiButton 'DiagnosticsTab'
        $panel = Get-UiElement 'TrafficChart'
        if (-not $panel.IsVisible -or $panel.Child.ActualHeight -lt 180) { throw 'Traffic chart was not laid out.' }
        $chart = $panel.Child
        $plot = $chart.GetType().GetField('plot', $instance).GetValue($chart)
        $buttons = $chart.GetType().GetField('periods', $instance).GetValue($chart)
        $values = $chart.GetType().GetField('values', $instance).GetValue($chart)
        Wait-UiCondition { $values[0].Text -match '[0-9]' -and $values[1].Text -match '[0-9]' } 'chart counters'
        foreach ($seconds in 300,900,60) {
            $button = $buttons | Where-Object { $_.Name -eq "ChartRange$seconds" }
            if (-not $button.IsVisible -or -not $button.IsEnabled) { throw "Missing $seconds range selector." }
            $evt = [System.Windows.Controls.Primitives.ButtonBase]::ClickEvent
            $button.RaiseEvent([System.Windows.RoutedEventArgs]::new($evt, $button))
            Invoke-UiEvents
            $window.UpdateLayout()
            if ($button.Tag -ne 'selected' -or $plot.Seconds -ne $seconds -or
                @($buttons | Where-Object { $_.Tag -eq 'selected' }).Count -ne 1) {
                throw "Range selector did not update the chart to $seconds."
            }
        }
        foreach ($useDark in $false,$true) {
            if ($dark.GetValue($desktop) -ne $useDark) { Invoke-UiButton 'Theme' }
            if ($useDark) { Save-UiView 'traffic-chart-dark' } else { Save-UiView 'traffic-chart' }
            if ($plot.Dark -ne $useDark -or $plot.ActualWidth -lt 400 -or
                $values[0].Text -cne (Get-UiElement 'DownloadRate').Text -or
                $values[1].Text -cne (Get-UiElement 'UploadRate').Text) {
                throw 'Traffic chart has a stale palette or disagrees with overview counters.'
            }
        }
        Write-Host 'Live diagnostics chart and all three ranges passed.'
    } finally {
        if ($dark.GetValue($desktop) -ne $initialDark) { Invoke-UiButton 'Theme' }
        Invoke-UiButton ($original + 'Tab')
    }
}
