# Exercise the real elevated WPF window and standard update worker. Only the
# updater contacts GitHub. No service, profile or DNS controls are activated.
param([ValidatePattern('\A[a-f0-9]{32}\z')][string]$UiRun)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
if ($env:GITHUB_ACTIONS -cne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or
    $env:GITHUB_REPOSITORY -ne 'byShadow64/volna' -or $env:GITHUB_REF -ne 'refs/heads/main' -or
    $env:GITHUB_EVENT_NAME -ne 'workflow_dispatch' -or $env:RUNNER_OS -ne 'Windows' -or
    $PSVersionTable.PSEdition -ne 'Desktop' -or ![Environment]::Is64BitProcess -or
    [Threading.Thread]::CurrentThread.GetApartmentState() -ne 'STA') {
    throw 'Only run this test manually on main in 64-bit Windows PowerShell on a GitHub-hosted runner.'
}
$user = [Security.Principal.WindowsPrincipal]::new([Security.Principal.WindowsIdentity]::GetCurrent())
if (!$user.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'Expected an elevated runner.' }

$id = if ($UiRun) { $UiRun } else { [Guid]::NewGuid().ToString('N') }
$root = Join-Path $env:LOCALAPPDATA "volna-auto-$id"
$exe = Join-Path $root 'Volna.exe'
$core = Join-Path $root 'app\Volna.Core.exe'
$setup = Join-Path $root 'app\Volna.Setup.exe'
$cache = Join-Path $root '.volna-update.cache'
$dist = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..\dist')).Path

function Get-TestProcesses {
    Get-Process -Name Volna, Volna.Core, Volna.Setup -ErrorAction SilentlyContinue | Where-Object { $_.Path -in $exe, $core, $setup }
}

function Assert-Unchanged {
    foreach ($file in $exe, $core) {
        $original = Join-Path $dist $file.Substring($root.Length + 1)
        if ((Get-FileHash -LiteralPath $file).Hash -ne (Get-FileHash -LiteralPath $original).Hash) {
            throw 'The worker changed an image before confirmed exit.'
        }
    }
}

# Keep the WPF assembly mapped only in the child. The parent can still recover
# the preferences and test directory if a modal error blocks the dispatcher.
if ($UiRun) {
    Add-Type -AssemblyName WindowsBase, PresentationCore, PresentationFramework, System.Xaml, System.Web.Extensions
    $app = [Windows.Application]::new()
    $app.ShutdownMode = [Windows.ShutdownMode]::OnExplicitShutdown
    $dispatcher = $app.Dispatcher
    [Threading.SynchronizationContext]::SetSynchronizationContext(
        [Windows.Threading.DispatcherSynchronizationContext]::new($dispatcher))
    $build = [Reflection.Assembly]::LoadFile($exe)
    if ($build.GetName().Version.ToString(3) -ne '0.0.1') { throw 'Expected a test build.' }
    $type = $build.GetType('Volna.Desktop', $true)
    $flags = [Reflection.BindingFlags]'NonPublic, Instance'
    $desktop = [Activator]::CreateInstance($type, $true)
    $window = $type.GetProperty('Window').GetValue($desktop, $null)
    $app.MainWindow = $window

    function Read-Field([string]$Name) {
        return $type.GetField($Name, $flags).GetValue($desktop)
    }
    function Wait-Ui([scriptblock]$Ready, [string]$Step, [int]$Seconds = 30) {
        $clock = [Diagnostics.Stopwatch]::StartNew()
        $stop = [Windows.Threading.DispatcherOperationCallback]{
            param($frame)
            $frame.Continue = $false
            return $null
        }
        while (!(& $Ready)) {
            if ($clock.Elapsed.TotalSeconds -gt $Seconds) { throw "Timed out waiting for $Step." }
            $frame = [Windows.Threading.DispatcherFrame]::new()
            $null = $dispatcher.BeginInvoke([Windows.Threading.DispatcherPriority]::Background, $stop, $frame)
            [Windows.Threading.Dispatcher]::PushFrame($frame)
            Start-Sleep -Milliseconds 25
        }
    }
    function Invoke-Button([string]$Name) {
        $button = $window.FindName($Name)
        if (!$button.IsVisible -or !$button.IsEnabled) { throw "Unavailable WPF button $Name." }
        $click = [Windows.Controls.Primitives.ButtonBase]::ClickEvent
        $button.RaiseEvent([Windows.RoutedEventArgs]::new($click, $button))
    }
    function Wait-Prepared {
        Wait-Ui { $null -eq (Read-Field 'updateRequest') } 'release verification and preparation' 155
        $version = Read-Field 'manualOffer'
        if (!(Read-Field 'preparedLink') -or
            $version -notmatch '^[0-9]+\.[0-9]+\.[0-9]+$' -or !$status.IsVisible -or
            $status.Text -cne "Версия $version загружена" -or $check.Content -cne 'Позже') {
            throw "Unexpected prepared state. WPF status was '$($status.Text)'."
        }
        Assert-Unchanged
        $workers = @(Get-TestProcesses | Where-Object { $_.Path -eq $setup })
        if ($workers.Count -ne 1) { throw 'Expected one waiting installation worker.' }
        $null = $workers[0].Handle
        return $workers[0]
    }

    $window.Show()
    $task = $type.GetMethod('InitializeAsync').Invoke($desktop, $null)
    Wait-Ui { $task.IsCompleted } 'desktop initialization'
    $null = $task.GetAwaiter().GetResult()
    Invoke-Button 'HelpTab'
    $status = $window.FindName('UpdateStatus')
    $check = $window.FindName('CheckUpdate')
    foreach ($name in 'AutoUpdate') {
        $setting = $window.FindName($name)
        if (!$setting.IsVisible -or !$setting.IsChecked -or !$setting.IsEnabled) { throw "Inactive setting $name." }
    }
    # The first check must start on its own, without a click or timer override.
    Wait-Ui { (Read-Field 'updateRequest') -or (Read-Field 'preparedLink') -or
        $status.Text -cne 'Версия 0.0.1' } 'automatic release check' 20
    $first = Wait-Prepared
    $target = Read-Field 'manualOffer'
    Write-Host "Background preparation completed for v$target. Checking cancellation."
    if ($window.FindName('UpdatePrompt').IsVisible -or ![IO.File]::Exists($cache)) {
        throw 'Missing verified cache, or the prompt opened over settings.'
    }
    Invoke-Button 'CheckUpdate'
    Wait-Ui { $first.HasExited } 'deferred worker exit' 12
    if (!(Read-Field 'deferredOffer') -or (Read-Field 'preparedLink') -or $check.Content -cne 'Отменить') {
        throw 'Later did not defer installation in settings.'
    }
    Invoke-Button 'CheckUpdate'
    if ((Read-Field 'preparedLink') -or (Read-Field 'manualOffer') -or (Read-Field 'deferredOffer') -or
        $status.Text -cne 'Обновление отменено' -or $check.Content -cne 'Проверить') {
        throw 'Cancellation did not clear the pending installation.'
    }
    Assert-Unchanged
    Write-Host 'Cancellation released the worker and preserved both executables.'
    Invoke-Button 'CheckUpdate'
    $lost = Wait-Prepared
    # The worker is an isolated test copy, waiting for permission to commit.
    if (!$lost -or $lost.Path -ne $setup) { throw 'Unexpected staged test worker.' }
    $lost.Kill()
    Wait-Ui { $lost.HasExited -and !(Read-Field 'preparedLink') } 'detection of a lost update worker' 12
    if ((Read-Field 'manualOffer') -ne $target -or
        $status.Text -cne 'Нет связи с установщиком. Повторите попытку.' -or
        !$window.FindName('UpdateNow').IsVisible -or !$window.IsVisible) {
        throw 'A dead worker was still shown as ready or could not be retried.'
    }
    Assert-Unchanged
    Write-Host 'Loss of the prepared worker cleared the pending state and kept the retry option.'
    $type.GetMethod('CheckUpdates', $flags).Invoke($desktop, $null) | Out-Null
    $second = Wait-Prepared
    if ((Read-Field 'manualOffer') -ne $target -or (Read-Field 'restartAfterUpdate')) {
        throw 'The offer changed or a restart was requested.'
    }
    Invoke-Button 'OverviewTab'
    Wait-Ui { $window.FindName('UpdatePrompt').IsVisible } 'localized in-app update prompt'
    Invoke-Button 'LaterOffer'
    if (!(Read-Field 'deferredOffer') -or $window.FindName('UpdatePrompt').IsVisible -or
        ![IO.File]::Exists($cache)) { throw 'Later lost the verified update.' }
    Write-Host 'Final preparation completed. Closing the window after choosing Later.'
    $type.GetMethod('ExitAfterConfirmation', $flags).Invoke($desktop, $null)
    Wait-Ui { (Read-Field 'finished') -and !$window.IsVisible } 'desktop exit' 55
    if ([Environment]::ExitCode -ne 0 -or !$second.WaitForExit(10000)) { throw 'Unsuccessful desktop or worker exit.' }
    Assert-Unchanged
    $app.Shutdown()
    exit 0
}

function Get-Digest([byte[]]$Bytes) {
    $sha = [Security.Cryptography.SHA256]::Create()
    try { return [BitConverter]::ToString($sha.ComputeHash($Bytes)).Replace('-', '') }
    finally { $sha.Dispose() }
}

function Assert-Release {
    $version = [Reflection.AssemblyName]::GetAssemblyName($exe).Version.ToString(3)
    if ($version -eq '0.2.7') {
        # Published v0.2.7 SHA256SUMS.txt. No additional GitHub requests.
        $guiHash = 'b881ed60fc7e0dd0c3e9d0c132a35d346fa9e5a52d4f1cfbdf30074a56e63255'
        $coreHash = '7688db1f4cf40ebd5646832fbed0bd467a27fa1d0fb7414aca37775369ac5576'
    } else {
        # Always verify with the original build, never execute a downloaded image.
        $source = [Reflection.Assembly]::Load([IO.File]::ReadAllBytes((Join-Path $dist 'Volna.exe')))
        $feed = $source.GetType('Volna.ReleaseFeed', $true)
        $ct = [Threading.CancellationToken]::None
        $task = $feed.GetMethod('LatestAsync').Invoke($null, @('0.0.1', $ct))
        if ($task.GetAwaiter().GetResult() -ne $version) { throw 'The public release changed.' }
        $task = $feed.GetMethod('DownloadAsync').Invoke($null, @('0.0.1', $version, $ct))
        $images = $task.GetAwaiter().GetResult()
        $guiHash = Get-Digest $images.Desktop
        $coreHash = Get-Digest $images.Core
    }
    if ((Get-FileHash -LiteralPath $exe).Hash -ne $guiHash -or (Get-FileHash -LiteralPath $core).Hash -ne $coreHash) {
        throw 'Installed files do not match the public release.'
    }
    Write-Host "Verified both SHA256 digests for v$version and verified restart."
}

$keyPath = 'Software\byShadow64\Volna'
$registry = [Microsoft.Win32.Registry]::CurrentUser
$saved = @{}
$child = $null
$key = $null
$null = New-Item -ItemType Directory -Path $root
try {
    $null = New-Item -ItemType Directory -Path (Join-Path $root 'app')
    Copy-Item -LiteralPath (Join-Path $dist 'Volna.exe') -Destination $exe
    Copy-Item -LiteralPath (Join-Path $dist 'app\Volna.Core.exe') -Destination $core
    $key = $registry.OpenSubKey($keyPath, $true)
    $created = $null -eq $key
    if ($created) { $key = $registry.CreateSubKey($keyPath) }
    foreach ($name in 'AdminUpdateChecks', 'AdminInstallOnExit', 'AutoUpdate') {
        if ($key.GetValueNames() -contains $name) {
            $saved[$name] = @{
                Kind = $key.GetValueKind($name)
                Value = $key.GetValue($name, $null, [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
            }
        } else { $saved[$name] = $null }
        $value = if ($name -eq 'AutoUpdate') { 0 } else { 1 }
        $key.SetValue($name, $value, [Microsoft.Win32.RegistryValueKind]::DWord)
    }
    $info = [Diagnostics.ProcessStartInfo]::new("$PSHOME\powershell.exe")
    $info.Arguments = '-NoLogo -NoProfile -NonInteractive -STA -File "{0}" -UiRun {1}' -f $PSCommandPath, $id
    $info.WorkingDirectory = $root
    $info.UseShellExecute = $false
    $child = [Diagnostics.Process]::Start($info)
    if (!$child.WaitForExit(390000)) { throw 'WPF test timed out.' }
    if ($child.ExitCode -ne 0) { throw 'WPF test failed.' }
    for ($i = 0; $i -lt 40 -and (Get-TestProcesses); $i++) { Start-Sleep -Milliseconds 200 }
    if (Get-TestProcesses) { throw 'An application process remained or restarted after Later.' }
    Assert-Unchanged
    if (![IO.File]::Exists($cache)) { throw 'Cache missing after deferred exit.' }
    $info = [Diagnostics.ProcessStartInfo]::new((Join-Path $env:SystemRoot 'System32\runas.exe'))
    $info.Arguments = '/trustlevel:0x20000 "\"{0}\" --startup"' -f $exe
    $info.WorkingDirectory = $root
    $info.UseShellExecute = $false
    $info.CreateNoWindow = $true
    $launcher = [Diagnostics.Process]::Start($info)
    if (!$launcher.WaitForExit(10000) -or $launcher.ExitCode -ne 0) { throw 'Basic User startup failed.' }
    $timer = [Diagnostics.Stopwatch]::StartNew()
    do {
        if ($timer.Elapsed.TotalSeconds -gt 75) { throw 'Deferred startup did not complete.' }
        Start-Sleep -Milliseconds 250
        $running = @(Get-TestProcesses)
        $gui = @($running | Where-Object { $_.Path -eq $exe })
        $backend = @($running | Where-Object { $_.Path -eq $core })
    } until ($gui.Count -eq 1 -and $backend.Count -eq 1 -and $running.Count -eq 2 -and
        $gui[0].MainModule.FileVersionInfo.FileVersion -ne '0.0.1.0' -and ![IO.File]::Exists($cache) -and
        ![IO.File]::Exists((Join-Path $root '.volna-update.transaction')))
    $version = [Version]$gui[0].MainModule.FileVersionInfo.FileVersion
    if ($version -ge [Version]'0.3.0.0') {
        $appDir = Join-Path $root 'app'
        for ($i = 0; $i -lt 40 -and (![IO.File]::Exists($setup) -or
            [IO.File]::Exists((Join-Path $root '.volna-update.receipt'))); $i++) {
            Start-Sleep -Milliseconds 300
        }
        if ([Diagnostics.FileVersionInfo]::GetVersionInfo($setup).FileVersion -ne $version.ToString() -or
            [IO.Directory]::GetFiles($appDir, 'Volna.Setup.exe*').Count -ne 1 -or
            [IO.File]::Exists((Join-Path $root '.volna-update.receipt'))) { throw 'Installer cleanup did not complete.' }
        $row = Get-CimInstance Win32_Process -Filter "ProcessId=$($gui[0].Id)"
        if ($row.CommandLine -notmatch '--updated [0-9.]+ [a-f0-9]{32} tray$') { throw 'Tray restart not requested.' }
        Write-Host 'Verified deferred startup, tray restart arguments and replacement of the physical installer.'
    }
    Assert-Release
} finally {
    try {
        if ($child -and !$child.HasExited) { $child.Kill(); $null = $child.WaitForExit(5000) }
        foreach ($process in Get-TestProcesses) {
            if (!$process.HasExited) { $process.Kill(); $null = $process.WaitForExit(5000) }
        }
    } finally {
        if ($key) {
            foreach ($name in $saved.Keys) {
                $old = $saved[$name]
                if ($null -eq $old) { $key.DeleteValue($name, $false) }
                else { $key.SetValue($name, $old.Value, $old.Kind) }
            }
            $remove = $created -and $key.ValueCount -eq 0 -and $key.SubKeyCount -eq 0
            $key.Dispose()
            if ($remove) { $registry.DeleteSubKey($keyPath, $false) }
        }
        Remove-Item -LiteralPath $root -Recurse -Force
    }
}
