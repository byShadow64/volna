# Run on the WPF dispatcher. Synthetic work areas leave the desktop untouched.
function Test-WindowBounds([Reflection.Assembly]$Assembly) {
    $fit = $Assembly.GetType('Volna.Desktop', $true).GetMethod(
        'FitToArea', [Reflection.BindingFlags]'NonPublic, Static')
    $minimum = [System.Windows.Size]::new(790, 480)
    $preferred = [System.Windows.Size]::new(1080, 820)
    $sample = [System.Windows.Window]::new()
    try {
        $sample.Content = [System.Windows.Controls.Grid]::new()
        $frame = [System.Windows.SystemParameters]::WindowNonClientFrameThickness
        $x = $frame.Left + $frame.Right
        $y = $frame.Top + $frame.Bottom
        foreach ($area in @(
            [System.Windows.Size]::new(1920, 1040)
            [System.Windows.Size]::new(1024, 720)
            [System.Windows.Size]::new(790, 480)
            [System.Windows.Size]::new(660, 700)
            [System.Windows.Size]::new(1200, 420)
            [System.Windows.Size]::new(789, 480)
            [System.Windows.Size]::new(790, 479)
            foreach ($scale in 1.0, 1.25, 1.5, 1.75, 2.0) {
                [System.Windows.Size]::new(1366 / $scale, (768 - 70) / $scale)
            }
            [System.Windows.Size]::new(1920, 1040)
        )) {
            $fit.Invoke($null, @($sample, $minimum, $preferred, $area))
            if ($sample.MinWidth -ne [Math]::Min($minimum.Width, $area.Width) -or
                $sample.MinHeight -ne [Math]::Min($minimum.Height, $area.Height) -or
                $sample.Width -ne [Math]::Min($preferred.Width, $area.Width) -or
                $sample.Height -ne [Math]::Min($preferred.Height, $area.Height)) {
                throw "Window not fitted to work area $area."
            }
            $transform = $sample.Content.LayoutTransform.Value
            $factor = $transform.M11
            if ($factor -le 0 -or $factor -gt 1 -or $factor -ne $transform.M22 -or
                ($area.Width -ge $minimum.Width -and $area.Height -ge $minimum.Height -and -not $transform.IsIdentity) -or
                ($sample.Width - $x) / $factor -lt ($minimum.Width - $x - 0.01) -or
                ($sample.Height - $y) / $factor -lt ($minimum.Height - $y - 0.01)) {
                throw "Unexpected content scale $factor for work area $area."
            }
        }
    } finally { $sample.Close() }
    Write-Host 'Window dimensions and content scale passed for standard and small work areas.'
}
