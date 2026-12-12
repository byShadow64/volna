# Run from the repository root in 64-bit Windows PowerShell 5.1 (STA)
# after go run ./scripts/build.go -stage. Hosted CI also starts and stops
# a local browser profile. No engine install or system DNS changes.
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
if ([Threading.Thread]::CurrentThread.GetApartmentState() -ne 'STA' -or -not [Environment]::Is64BitProcess) {
    throw 'Run this test in 64-bit Windows PowerShell with -STA.'
}
$dist = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..\dist')).Path
$exePath = (Resolve-Path -LiteralPath (Join-Path $dist 'Volna.exe')).Path
$corePath = (Resolve-Path -LiteralPath (Join-Path $dist 'app\Volna.Core.exe')).Path
$outputDir = Join-Path $dist 'ui-smoke'
$null = New-Item -ItemType Directory -Force -Path $outputDir

function Find-VolnaCore([int]$ParentId) {
    $filter = "Name = 'Volna.Core.exe' AND ParentProcessId = $ParentId"
    foreach ($row in Get-CimInstance -ClassName Win32_Process -Filter $filter) {
        if ($row.ExecutablePath -eq $corePath) {
            $process = [Diagnostics.Process]::GetProcessById($row.ProcessId)
            # Retain the handle so we can inspect the exit code after shutdown.
            $null = $process.Handle
            return $process
        }
    }
}

function Assert-CleanExit([Diagnostics.Process]$Process) {
    if (-not $Process.WaitForExit(15000)) { throw "Process $($Process.Id) did not exit." }
    if ($Process.ExitCode -ne 0) { throw "Process $($Process.Id) exited with code $($Process.ExitCode)." }
}

function Clear-SmokeProcess([Diagnostics.Process]$Process) {
    if ($null -ne $Process) {
        if (-not $Process.HasExited) { $Process.Kill() }
        $Process.Dispose()
    }
}

# Render WPF directly. This works even when no interactive screen is attached
# to the runner. Pump the STA dispatcher while awaiting asynchronous UI events.
Add-Type -AssemblyName WindowsBase, PresentationCore, PresentationFramework, System.Xaml, System.Web.Extensions
$app = [System.Windows.Application]::new()
$app.ShutdownMode = [System.Windows.ShutdownMode]::OnExplicitShutdown
$dispatcher = $app.Dispatcher
$oldContext = [Threading.SynchronizationContext]::Current
$uiContext = [System.Windows.Threading.DispatcherSynchronizationContext]::new($dispatcher)
[Threading.SynchronizationContext]::SetSynchronizationContext($uiContext)

function Invoke-UiEvents {
    if ($dispatcher.HasShutdownStarted) { return }
    $frame = [System.Windows.Threading.DispatcherFrame]::new()
    $finish = [System.Windows.Threading.DispatcherOperationCallback]{
        param($currentFrame)
        $currentFrame.Continue = $false
        return $null
    }
    $null = $dispatcher.BeginInvoke([System.Windows.Threading.DispatcherPriority]::Background, $finish, $frame)
    [System.Windows.Threading.Dispatcher]::PushFrame($frame)
}

function Wait-UiCondition([scriptblock]$Condition, [string]$Description) {
    $timer = [Diagnostics.Stopwatch]::StartNew()
    while (-not (& $Condition)) {
        if ($timer.Elapsed.TotalSeconds -gt 30) { throw "Timed out waiting for $Description." }
        Invoke-UiEvents
        Start-Sleep -Milliseconds 20
    }
}

function Get-UiElement([string]$Name) {
    $element = $window.FindName($Name)
    if ($null -eq $element) { throw "Missing WPF element $Name." }
    return $element
}

function Assert-UiButton([string]$Name) {
    $button = Get-UiElement $Name
    if (-not $button.IsVisible -or -not $button.IsEnabled) { throw "Button $Name is unavailable." }
}

function Invoke-UiButton([string]$Name) {
    Assert-UiButton $Name
    $button = Get-UiElement $Name
    $eventId = [System.Windows.Controls.Primitives.ButtonBase]::ClickEvent
    $button.RaiseEvent([System.Windows.RoutedEventArgs]::new($eventId, $button))
    Invoke-UiEvents
    $window.UpdateLayout()
}

function Save-UiView([string]$Name) {
    Invoke-UiEvents
    $window.UpdateLayout()
    $root = Get-UiElement 'Root'
    $width = [int][Math]::Ceiling($root.ActualWidth)
    $height = [int][Math]::Ceiling($root.ActualHeight)
    if ($width -lt 700 -or $height -lt 400) { throw "Unexpected layout for $Name ($width x $height)." }
    $bitmap = [System.Windows.Media.Imaging.RenderTargetBitmap]::new(
        $width, $height, 96, 96, [System.Windows.Media.PixelFormats]::Pbgra32)
    $bitmap.Render($root)
    $encoder = [System.Windows.Media.Imaging.PngBitmapEncoder]::new()
    $encoder.Frames.Add([System.Windows.Media.Imaging.BitmapFrame]::Create($bitmap))
    $stream = [IO.File]::Create((Join-Path $outputDir "$Name.png"))
    try { $encoder.Save($stream) } finally { $stream.Dispose() }
    Write-Host "Rendered $Name.png ($width x $height)."
}

$window = $null
$core = $null
try {
    $assembly = [Reflection.Assembly]::LoadFrom($exePath)
    $type = $assembly.GetType('Volna.Desktop', $true)
    $desktop = [Activator]::CreateInstance($type, $true)
    $window = $type.GetProperty('Window').GetValue($desktop, $null)
    $app.MainWindow = $window
    $window.Width = 1080
    $window.Height = 820
    $window.Show()
    $task = $type.GetMethod('InitializeAsync').Invoke($desktop, $null)
    Wait-UiCondition { $task.IsCompleted } 'desktop initialization'
    $null = $task.GetAwaiter().GetResult()
    $core = Find-VolnaCore $PID
    if ($null -eq $core) { throw 'Cannot find the WPF test backend.' }

    Invoke-UiButton 'BrowserMode'
    Assert-UiButton 'Power'
    Assert-UiButton 'Tune'
    Save-UiView 'panel'
    Invoke-UiButton 'DnsTab'
    Save-UiView 'dns'
    Invoke-UiButton 'AutoAll'
    Assert-UiButton 'DnsApply'
    Invoke-UiButton 'OverviewTab'
    Invoke-UiButton 'Theme'
    Save-UiView 'dark'
    Invoke-UiButton 'HelpTab'
    if (-not (Get-UiElement 'Guide').IsVisible) { throw 'Help page is not visible.' }
    Invoke-UiButton 'OverviewTab'
    if ($env:VOLNA_TEST_LOCAL_PROFILE -eq '1') {
        # No browser window or external connection is needed to validate PAC.
        $profile = Get-UiElement 'Profile'
        $profile.SelectedIndex = 0
        Invoke-UiButton 'Power'
        Wait-UiCondition { (Get-UiElement 'Power').IsEnabled -and (Get-UiElement 'Running').IsVisible } 'local profile activation'
        $pac = (Get-UiElement 'Pac').Text
        if ($pac -notmatch '^http://127[.]0[.]0[.]1:[0-9]+/volna[.]pac$') { throw 'Unexpected PAC address.' }
        $web = [Net.WebClient]::new()
        try {
            $web.Proxy = $null
            $script = $web.DownloadString($pac)
            if (-not ($script.Contains('FindProxyForURL') -and $script.Contains('youtube.com') -and $script.Contains('discord.com'))) {
                throw 'Expected both service rules in PAC.'
            }
        } finally { $web.Dispose() }
        Invoke-UiButton 'Power'
        Wait-UiCondition { (Get-UiElement 'Power').IsEnabled -and -not (Get-UiElement 'Running').IsVisible } 'local profile stop'
        if ((Get-UiElement 'Pac').Text.Length -ne 0) { throw 'PAC still active after stop.' }
        Write-Host 'Local browser profile and PAC checks passed.'
    }
    $window.Width = 800
    $window.Height = 540
    Invoke-UiEvents
    Assert-UiButton 'Tune'
    Save-UiView 'compact'
    $window.Close()
    Wait-UiCondition { -not $window.IsVisible } 'the WPF window to close'
    Assert-CleanExit $core
    Write-Host 'WPF controls, rendering and graceful shutdown passed.'
} catch {
    # Preserve the nested exception, including any XAML line and position.
    throw $_.Exception.ToString()
} finally {
    try {
        if ($null -ne $window -and $window.IsVisible) {
            $window.Close()
            Wait-UiCondition { -not $window.IsVisible } 'cleanup'
        }
    } finally {
        Clear-SmokeProcess $core
        if (-not $dispatcher.HasShutdownStarted) { $app.Shutdown() }
        [Threading.SynchronizationContext]::SetSynchronizationContext($oldContext)
    }
}

# Check the real entry point, process path, redirected pipes and WM_CLOSE.
$gui = Start-Process -FilePath $exePath -WorkingDirectory $dist -PassThru
$core = $null
try {
    $null = $gui.Handle
    $timer = [Diagnostics.Stopwatch]::StartNew()
    do {
        if ($gui.HasExited) { throw "Volna.exe exited during startup with code $($gui.ExitCode)." }
        if ($timer.Elapsed.TotalSeconds -gt 30) { throw 'Timed out waiting for the window and Volna.Core.exe.' }
        Start-Sleep -Milliseconds 150
        $gui.Refresh()
        if ($null -eq $core) { $core = Find-VolnaCore $gui.Id }
    } until ($null -ne $core -and $gui.MainWindowHandle -ne [IntPtr]::Zero)
    $null = $gui.WaitForInputIdle(5000)
    Start-Sleep -Milliseconds 700
    if ($core.HasExited) { throw 'Volna.Core.exe exited before the window closed.' }
    if (-not $gui.CloseMainWindow()) { throw 'The main window refused WM_CLOSE.' }
    Assert-CleanExit $gui
    Assert-CleanExit $core
    Write-Host 'Desktop and backend exited successfully.'
} finally {
    Clear-SmokeProcess $gui
    Clear-SmokeProcess $core
}
