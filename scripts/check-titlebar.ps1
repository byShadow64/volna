# The policy is independent of WPF and can run against the packaged EXE in pwsh.
function Test-TitleBarPolicy([Reflection.Assembly]$Assembly) {
    $method = $Assembly.GetType('Volna.CaptionPalette', $true).GetMethod('Apply', [Reflection.BindingFlags]'Static, NonPublic')
    foreach ($dark in $false, $true) {
        foreach ($contrast in $false, $true) {
            foreach ($available in 0, 20, 36) {
                $values = @{}
                $write = [Func[int,int,bool]]{
                    param([int]$id, [int]$value)
                    $values[$id] = $value
                    return $id -le $available
                }
                $method.Invoke($null, @($dark, $contrast, 0x35190B, 0xFFF8F4, $write))
                $caption = if ($contrast) { -1 } else { 0x35190B }
                $text = if ($contrast -or $available -lt 35) { -1 } else { 0xFFF8F4 }
                if ($values[20] -ne [int]($dark -and -not $contrast) -or
                    $values[35] -ne $caption -or $values[36] -ne $text) {
                    throw "Incorrect DWM settings (dark=$dark, high contrast=$contrast, supported through $available)."
                }
            }
        }
    }
    Write-Host 'Caption color, dark mode, high contrast and unsupported DWM attributes passed.'
}

function Test-TitleBar($Window) {
    Test-TitleBarPolicy $desktop.GetType().Assembly
    if (-not ('VolnaFrameCheck' -as [type])) {
        Add-Type -AssemblyName System.Drawing
        Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public static class VolnaFrameCheck {
    [DllImport("dwmapi.dll")]
    public static extern int DwmGetWindowAttribute(IntPtr hwnd, int id, out int color, int size);
    [DllImport("user32.dll")]
    public static extern bool PrintWindow(IntPtr hwnd, IntPtr hdc, uint flags);
}
'@
    }
    $helper = [Windows.Interop.WindowInteropHelper]::new($Window)
    $handle = $helper.Handle
    if ($handle -eq [IntPtr]::Zero -or $Window.WindowStyle -ne 'SingleBorderWindow' -or
        $Window.ResizeMode -ne 'CanResize') { throw 'Expected a standard resizable WPF window.' }
    $dark = $desktop.GetType().GetField('dark', [Reflection.BindingFlags]'Instance, NonPublic')
    $initial = $dark.GetValue($desktop)
    try {
        foreach ($mode in $initial, (-not $initial)) {
            if ($mode -ne $initial) { Invoke-UiButton 'Theme' }
            if ($helper.Handle -ne $handle -or $dark.GetValue($desktop) -ne $mode) {
                throw 'Expected an in-place theme change.'
            }
            $name = if ($mode) { 'dark' } else { 'light' }
            # Read back both attributes wherever the compositor exposes them.
            foreach ($id in 35,36) {
                $key = if ($id -eq 35) { 'Surface' } else { 'Ink' }
                $color = $Window.Resources[$key].GetAnimationBaseValue([Windows.Media.SolidColorBrush]::ColorProperty)
                $expected = [int]$color.R + 256 * $color.G + 65536 * $color.B
                $actual = 0
                $hr = [VolnaFrameCheck]::DwmGetWindowAttribute($handle, $id, [ref]$actual, 4)
                if ($hr -ge 0 -and -not [Windows.SystemParameters]::HighContrast -and $actual -ne $expected) {
                    throw "Native caption $key in $name mode was $actual, expected $expected."
                }
                if ($hr -lt 0) { Write-Host "DWM attribute $id readback unavailable (HRESULT $hr)." }
            }
            # WPF RenderTargetBitmap omits the native caption. Ask only the
            # test HWND to draw its upper edge, never copy the desktop.
            # Process animation frames throughout the transition. A single
            # sleep blocks WPF and would capture a stale client area.
            $settle = [Diagnostics.Stopwatch]::StartNew()
            while ($settle.ElapsedMilliseconds -lt 460) {
                Invoke-UiEvents
                Start-Sleep -Milliseconds 20
            }
            Invoke-UiEvents
            $scale = [Windows.Media.VisualTreeHelper]::GetDpi($Window).DpiScaleX
            $bitmap = [Drawing.Bitmap]::new([int]($Window.ActualWidth * $scale), [int](100 * $scale))
            try {
                $graphics = [Drawing.Graphics]::FromImage($bitmap)
                try {
                    $hdc = $graphics.GetHdc()
                    try { $rendered = [VolnaFrameCheck]::PrintWindow($handle, $hdc, 2) }
                    finally { $graphics.ReleaseHdc($hdc) }
                } finally { $graphics.Dispose() }
                if ($rendered) {
                    $bitmap.Save((Join-Path $outputDir "caption-$name.png"), [Drawing.Imaging.ImageFormat]::Png)
                }
            } finally { $bitmap.Dispose() }
        }
    } finally {
        if ($dark.GetValue($desktop) -ne $initial) { Invoke-UiButton 'Theme' }
    }
}
