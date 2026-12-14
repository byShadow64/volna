# Hosted Windows only. The runner supplies the elevated token. No UAC prompt
# is accepted by this test, and no profile, DNS change or tune is requested.
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
if ($env:GITHUB_ACTIONS -cne 'true' -or $env:GITHUB_EVENT_NAME -cne 'push' -or
    $env:GITHUB_REPOSITORY -cne 'byShadow64/volna' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or
    $env:RUNNER_OS -ne 'Windows' -or $PSVersionTable.PSEdition -ne 'Desktop' -or ![Environment]::Is64BitProcess) {
    throw 'This check requires a hosted Windows build.'
}
. (Join-Path $PSScriptRoot 'check-tray.ps1')

# Run once as the administrator without a waiting parent, then under a
# restricted token with an existing event. Neither may open a normal window.
function Test-ResumeRefusal {
    param([string]$Folder, [string]$Token, [switch]$Restricted)
    $ErrorActionPreference = 'Stop'
    $principal = [Security.Principal.WindowsPrincipal]::new([Security.Principal.WindowsIdentity]::GetCurrent())
    if ($principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator) -eq $Restricted.IsPresent) {
        throw 'Unexpected Windows token.'
    }
    $ready = $limited = $failed = $settings = $null
    if ($Restricted) {
        # Create the production ACL while actually restricted, not from the
        # elevated runner. Also keep a standard core open throughout handoff.
        Add-Type -AssemblyName WindowsBase, PresentationCore, PresentationFramework, System.Web.Extensions, System.Security
        $asm = [Reflection.Assembly]::LoadFrom((Join-Path $Folder 'Volna.exe'))
        $owner = $asm.GetType('Volna.Desktop', $true)
        $flags = [Reflection.BindingFlags]'Static,NonPublic'
        $create = $owner.GetMethod('CreateElevationEvent', $flags)
        $ready = $create.Invoke($null, @($Token))
        $limited = $create.Invoke($null, @($Token + '.restricted'))
        $failed = $create.Invoke($null, @($Token + '.failed'))
    }
    try {
        $start = [Diagnostics.ProcessStartInfo]::new((Join-Path $Folder 'Volna.exe'), "--resume $Token")
        $start.UseShellExecute = $false
        $start.WorkingDirectory = $Folder
        $child = [Diagnostics.Process]::Start($start)
        try {
            $clock = [Diagnostics.Stopwatch]::StartNew()
            while (!$child.WaitForExit(50)) {
                $child.Refresh()
                # The child can finish between WaitForExit and the window lookup.
                try { $handle = $child.MainWindowHandle }
                catch [InvalidOperationException] { if ($child.HasExited) { break }; throw }
                # Windows PowerShell can turn a throwing property getter into
                # $null. Accept that race only if the process really exited.
                # A nonzero handle always fails, even for a short-lived window.
                if ($null -eq $handle) {
                    if ($child.HasExited) { break }
                    throw 'Could not read the window handle of a running restart.'
                }
                if ($handle -ne [IntPtr]::Zero) { throw "Rejected restart opened a window ($handle)." }
                if ($clock.ElapsedMilliseconds -gt 10000) { throw 'Rejected restart did not exit within 10 seconds.' }
            }
            if ($Restricted) {
                if ($child.ExitCode -ne 740 -or $ready.WaitOne(0) -or !$limited.WaitOne(0) -or $failed.WaitOne(0)) { throw 'Expected ERROR_ELEVATION_REQUIRED.' }
            } elseif ($child.ExitCode -notin 1, 1223) { throw 'An orphan restart was not rejected.' }
        } finally {
            if (!$child.HasExited) { $child.Kill(); $null = $child.WaitForExit(5000) }
            $child.Dispose()
        }
        if ($Restricted) {
            $null = $limited.Reset()
            $name = $owner.GetMethod('RestartKey',$flags).Invoke($null, @($asm.GetName().Version.ToString(3) + '|' + $Token))
            $json = '{"choice":{"profile":"split","services":["youtube"]},"time":' + [DateTime]::UtcNow.Ticks + '}'
            $data = [Security.Cryptography.ProtectedData]::Protect([Text.Encoding]::UTF8.GetBytes($json),
                [Text.Encoding]::ASCII.GetBytes($name),[Security.Cryptography.DataProtectionScope]::CurrentUser)
            $settings = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Software\byShadow64\Volna\Updates')
            $settings.SetValue($name,$data,[Microsoft.Win32.RegistryValueKind]::Binary)
            $standard = [Activator]::CreateInstance($asm.GetType('Volna.CoreClient', $true))
            try {
                $reply = $standard.RequestAsync('{"action":"state"}').GetAwaiter().GetResult() | ConvertFrom-Json
                if (!$reply.state -or $reply.state.supported) { throw 'Expected a standard core before handoff.' }
                [IO.File]::WriteAllText((Join-Path $Folder 'waiting'), 'ready')
                $code = $owner.GetMethod('WaitForElevation',$flags).Invoke($null,@($null,$ready,$limited,$failed,30000))
                if ($code -ne 0) { throw "Restart failed with code $code." }
                if ($settings.GetValue($name)) { throw 'The System selection was not consumed.' }
                if (!$standard.CloseAsync().GetAwaiter().GetResult()) { throw 'Standard core did not stop.' }
            } finally { $standard.Dispose() }
            [IO.File]::WriteAllText((Join-Path $Folder 'confirmed'), 'ready')
        }
    } finally {
        if ($settings) { $settings.DeleteValue($name,$false); $settings.Dispose() }
        foreach ($ev in $ready,$limited,$failed) { if ($ev) { $ev.Dispose() } }
    }
}

$dist = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..\dist')).Path
$dir = Join-Path $env:LOCALAPPDATA ('Volna elevation ' + [Guid]::NewGuid().ToString('N'))
$exe = Join-Path $dir 'Volna.exe'
$core = Join-Path $dir 'app\Volna.Core.exe'
$pilot = Join-Path $dir 'limited.ps1'
$token = [Guid]::NewGuid().ToString('N')
$settings = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Software\byShadow64\Volna')
$checks = $settings.GetValue('AdminUpdateChecks')
$gui = $null
$engine = $null
$null = [IO.Directory]::CreateDirectory((Join-Path $dir 'app'))
try {
    $settings.SetValue('AdminUpdateChecks', 0)
    [IO.File]::Copy((Join-Path $dist 'Volna.exe'), $exe)
    [IO.File]::Copy((Join-Path $dist 'app\Volna.Core.exe'), $core)
    Test-ResumeRefusal $dir $token

    [IO.File]::WriteAllText($pilot, ${function:Test-ResumeRefusal}.ToString())
    $start = [Diagnostics.ProcessStartInfo]::new((Join-Path $env:SystemRoot 'System32\runas.exe'))
    $start.Arguments = '/trustlevel:0x20000 "\"{0}\powershell.exe\" -NoLogo -NoProfile -NonInteractive -File \"{1}\" \"{2}\" {3} -Restricted"' -f $PSHOME,$pilot,$dir,$token
    $start.UseShellExecute = $false
    $start.CreateNoWindow = $true
    $broker = [Diagnostics.Process]::Start($start)
    try {
        if (!$broker.WaitForExit(10000) -or $broker.ExitCode -ne 0) { throw 'Basic User launch failed.' }
    } finally { $broker.Dispose() }
    $waiting = Join-Path $dir 'waiting'
    for ($i = 0; $i -lt 200 -and ![IO.File]::Exists($waiting); $i++) { Start-Sleep -Milliseconds 100 }
    if (![IO.File]::Exists($waiting)) { throw 'Restricted restart failed to exit cleanly with code 740.' }
    if (Get-Process Volna -ErrorAction SilentlyContinue | Where-Object { $_.Path -in $exe, $core }) {
        throw 'A rejected restart left a duplicate process.'
    }

    # Use the same Windows shell verb as the app from an already-elevated
    # test host. Do not approve any interactive consent dialog in CI.
    $shell = [Diagnostics.ProcessStartInfo]::new($exe, "--resume $token")
    $shell.WorkingDirectory = $dir
    $shell.UseShellExecute = $true
    $shell.Verb = 'runas'
    $gui = [Diagnostics.Process]::Start($shell)
    $confirmed = Join-Path $dir 'confirmed'
    for ($i = 0; $i -lt 300 -and ![IO.File]::Exists($confirmed); $i++) {
        if ($gui.HasExited) { throw "Elevated restart exited with code $($gui.ExitCode)." }
        Start-Sleep -Milliseconds 100
    }
    $gui.Refresh()
    if (![IO.File]::Exists($confirmed) -or $gui.MainWindowHandle -eq [IntPtr]::Zero -or !$gui.WaitForInputIdle(5000)) {
        throw 'The elevated main window did not acknowledge a ready System session.'
    }
    $filter = "Name = 'Volna.Core.exe' AND ParentProcessId = $($gui.Id)"
    $workers = @(Get-CimInstance -ClassName Win32_Process -Filter $filter | Where-Object { $_.ExecutablePath -eq $core })
    if ($workers.Count -ne 1) { throw 'Expected one packaged core in the elevated session.' }
    $engine = [Diagnostics.Process]::GetProcessById($workers[0].ProcessId)
    $null = $engine.Handle
    if ($engine.HasExited -or !$gui.CloseMainWindow()) { throw 'Could not close the elevated session.' }
    Confirm-TrayExit $gui
    foreach ($process in $gui, $engine) {
        if (!$process.WaitForExit(15000) -or $process.ExitCode -ne 0) { throw 'Elevated session did not shut down cleanly.' }
    }
    Write-Host 'PASS | Orphan and restricted restarts rejected, restricted parent confirmed System startup with saved selection and concurrent standard core.'
} finally {
    if ($null -eq $checks) { $settings.DeleteValue('AdminUpdateChecks', $false) }
    else { $settings.SetValue('AdminUpdateChecks', $checks) }
    $settings.Dispose()
    foreach ($process in $gui, $engine) {
        if ($null -eq $process) { continue }
        if (!$process.HasExited) { $process.Kill(); $null = $process.WaitForExit(5000) }
        $process.Dispose()
    }
    [IO.Directory]::Delete($dir, $true)
}
