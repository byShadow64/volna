# Windows PowerShell 5.1. Test the packaged launch path from the elevated
# runner, then check the WPF helper and OpenSSH directly as a Basic User.
param([switch]$Child)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
if ($PSVersionTable.PSEdition -ne 'Desktop' -or ![Environment]::Is64BitProcess) {
    throw 'Use 64-bit Windows PowerShell.'
}

function Read-AiSignal([IO.Pipes.NamedPipeClientStream]$Pipe, [byte]$Expected) {
    $buffer = [byte[]]::new(1)
    $read = $Pipe.ReadAsync($buffer, 0, 1)
    if (!$read.Wait(12000) -or $read.Result -ne 1 -or $buffer[0] -ne $Expected) {
        throw 'Missing or unexpected AI window signal.'
    }
}

function Test-AiShutdown([Reflection.Assembly]$Assembly) {
    Add-Type -AssemblyName WindowsBase, PresentationCore, PresentationFramework, System.Xaml, System.Web.Extensions
    $flags = [Reflection.BindingFlags]'Instance, NonPublic'
    $type = $Assembly.GetType('Volna.Desktop', $true)
    # Exercise the shutdown handshake without loading settings or starting the main core.
    $desktop = [Runtime.Serialization.FormatterServices]::GetUninitializedObject($type)
    $session = $type.GetField('aiSession', $flags)
    $stop = $type.GetMethod('StopAiWindow', $flags)
    $wait = $type.GetMethod('WaitForAiShutdown', $flags)
    foreach ($ok in @($true, $false)) {
        $ack = [Threading.Tasks.TaskCompletionSource[bool]]::new()
        $session.SetValue($desktop, $ack.Task)
        $stop.Invoke($desktop, $null)
        $joined = $wait.Invoke($desktop, $null)
        if ($joined.IsCompleted) { throw 'Shutdown ignored a pending AI launch.' }
        $ack.SetResult($ok)
        try {
            if (!$joined.Wait(3000)) { throw 'AI shutdown did not finish.' }
            if (!$ok) { throw 'Shutdown accepted a missing AI acknowledgement.' }
        } catch {
            if ($ok -or $_.Exception.GetBaseException() -isnot [InvalidOperationException]) { throw }
        }
        # A helper already closed before exit must not block a later update.
        $stop.Invoke($desktop, $null)
        if ($null -ne $session.GetValue($desktop) -or !$wait.Invoke($desktop, $null).Wait(1000)) {
            throw 'An ended AI session blocked shutdown.'
        }
    }

    $type = $Assembly.GetType('Volna.AiWindow', $true)
    $panel = [Activator]::CreateInstance($type, [object[]]@($false))
    try {
        $type.GetField('mode', $flags).SetValue($panel, 'Ssh')
        if ($type.GetMethod('TunnelReady', $flags).Invoke($panel, $null)) {
            throw 'A missing SSH process was treated as ready.'
        }
        # Simulate closing while the core constructor is still running.
        $client = $Assembly.GetType('Volna.CoreClient', $true)
        $generic = [Threading.Tasks.TaskCompletionSource[int]].GetGenericTypeDefinition()
        $pending = [Activator]::CreateInstance($generic.MakeGenericType([Type[]]@($client)))
        $type.GetField('starting', $flags).SetValue($panel, $pending.Task)
        $type.GetMethod('Stop', $flags).Invoke($panel, $null)
        $stopped = $type.GetProperty('Stopped', $flags).GetValue($panel)
        if ($stopped.IsCompleted) { throw 'The AI window abandoned a starting core.' }
        $pending.SetException([InvalidOperationException]::new('Simulated launch failure.'))
        if (!$stopped.Wait(3000)) { throw 'AI shutdown hung after a launch failure.' }
    } finally { $panel.Window.Close() }
}

function Test-BasicUserLaunch {
    $principal = [Security.Principal.WindowsPrincipal]::new([Security.Principal.WindowsIdentity]::GetCurrent())
    if (!$principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
        throw 'Expected an elevated runner for the Basic User launcher test.'
    }
    # LoadFrom preserves Assembly.Location, which the launcher uses to find itself.
    $image = (Resolve-Path -LiteralPath 'dist\Volna.exe').Path
    $assembly = [Reflection.Assembly]::LoadFrom($image)
    Test-AiShutdown $assembly
    $flags = [Reflection.BindingFlags]'Static, NonPublic'
    $start = $assembly.GetType('Volna.Desktop', $true).GetMethod('StartBasicUser', $flags)
    $connect = $assembly.GetType('Volna.UpdateLink', $true).GetMethod('ConnectAI', $flags)
    if (!$start -or !$connect) { throw 'Missing packaged launcher or AI pipe client.' }

    # Check both permitted command shapes without invoking the update worker.
    $sample = 'a' * 32
    $key = 'b' * 64
    $invalid = @(
        $null, '', '--elevated', '--ai-window', '--prepare', "--update $key",
        "--ai-window $($sample.Substring(1))", "--ai-window $($sample)0",
        "--ai-window $($sample.ToUpperInvariant())", "--ai-window  $sample",
        "--ai-window $sample --extra", ("--ai-window $sample" + [char]10),
        "--prepare $key", "--prepare $($key.Substring(1)) $sample",
        "--prepare $($key.ToUpperInvariant()) $sample", "--prepare $key $($sample.Substring(1))g",
        "--prepare $key $sample --extra"
    )
    $arguments = [object[]]::new(1)
    foreach ($value in $invalid) {
        $arguments[0] = $value
        try { $start.Invoke($null, $arguments) }
        catch {
            if ($_.Exception.GetBaseException() -is [ArgumentException]) { continue }
            throw 'Invalid launcher arguments did not produce ArgumentException.'
        }
        throw 'The packaged launcher accepted an invalid command.'
    }

    # The helper reports its ready signal only with standard privileges.
    $nonce = [Guid]::NewGuid().ToString('N')
    $start.Invoke($null, @("--ai-window $nonce"))
    $link = $connect.Invoke($null, @($nonce))
    try {
        if ($link.Receive(12000) -ne 1) { throw 'The Basic User window did not finish loading.' }
        $link.Send([byte]1)
        $link.Send([byte]2)
        if ($link.Receive(12000) -ne 2) { throw 'The Basic User window did not confirm shutdown.' }
    } finally { $link.Dispose() }
    Write-Host 'PASS | Elevated launcher rejected invalid commands and opened and closed the standard-user AI window.'
}

function Test-AiWindow([string]$Image) {
    $script:stage = 'launch the AI window'
    $nonce = [Guid]::NewGuid().ToString('N')
    $pipe = [IO.Pipes.NamedPipeClientStream]::new('.', "Volna.AI.$nonce",
        [IO.Pipes.PipeDirection]::InOut, [IO.Pipes.PipeOptions]::Asynchronous,
        [Security.Principal.TokenImpersonationLevel]::Anonymous)
    $app = $null
    try {
        $start = [Diagnostics.ProcessStartInfo]::new($Image, "--ai-window $nonce")
        $start.WorkingDirectory = $PSScriptRoot
        $start.UseShellExecute = $false
        $app = [Diagnostics.Process]::Start($start)
        $script:stage = 'connect to the local AI window pipe'
        $pipe.Connect(12000)
        $script:stage = 'verify the loaded AI window'
        Read-AiSignal $pipe 1
        $pipe.WriteByte(1) # Activate.
        $timer = [Diagnostics.Stopwatch]::StartNew()
        do {
            if ($app.HasExited -or $timer.Elapsed.TotalSeconds -gt 5) { throw 'No window.' }
            Start-Sleep -Milliseconds 50
            $app.Refresh()
        } until ($app.MainWindowHandle -ne [IntPtr]::Zero)
        if ($app.MainModule.FileName -ne $Image) { throw 'Unexpected application image.' }

        $script:stage = 'close the AI window and verify process exit'
        $pipe.WriteByte(2)
        Read-AiSignal $pipe 2
        if (!$app.WaitForExit(8000) -or $app.ExitCode -ne 0) { throw 'Window exit failed.' }
    } finally {
        $pipe.Dispose()
        if ($app) {
            if (!$app.WaitForExit(2000)) { $app.Kill(); $null = $app.WaitForExit(5000) }
            $app.Dispose()
        }
    }
}

function Test-LocalOpenSsh([Reflection.Assembly]$Assembly) {
    $script:stage = 'find the Windows OpenSSH client with standard rights'
    $type = $Assembly.GetType('Volna.AiTunnel', $true)
    if (!$type.GetProperty('Available').GetValue($null)) { throw 'Windows OpenSSH unavailable.' }
    $listener = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, 0)
    $peer = $tunnel = $ssh = $null
    try {
        $script:stage = 'start OpenSSH against an ephemeral loopback port'
        $listener.Start(1)
        $incoming = $listener.AcceptTcpClientAsync()
        $port = [int]$listener.LocalEndpoint.Port
        $tunnel = $type.GetMethod('Start').Invoke($null, @('127.0.0.1', 'volna_test', $port))
        $childId = $type.GetField('pid', [Reflection.BindingFlags]'NonPublic, Instance').GetValue($tunnel)
        $ssh = [Diagnostics.Process]::GetProcessById($childId)
        $null = $ssh.Handle # Hold the original child across disposal and PID reuse.
        if ($ssh.MainModule.FileName -ne (Join-Path ([Environment]::SystemDirectory) 'OpenSSH\ssh.exe')) {
            throw 'Unexpected SSH image.'
        }

        # Never send a server banner, request a key or reach authentication.
        # A client identification line is at most 255 bytes including CRLF.
        $script:stage = 'observe the OpenSSH identification line on loopback'
        if (!$incoming.Wait(8000)) { throw 'Missing loopback connection.' }
        $peer = $incoming.Result
        $stream = $peer.GetStream()
        $stream.ReadTimeout = 2000
        $line = [Text.StringBuilder]::new()
        $timer = [Diagnostics.Stopwatch]::StartNew()
        do {
            if ($line.Length -ge 255 -or $timer.Elapsed.TotalSeconds -gt 5) { throw 'Invalid identification.' }
            $value = $stream.ReadByte()
            if ($value -lt 0) { throw 'Unexpected disconnect.' }
            $null = $line.Append([char]$value)
        } until ($value -eq 10)
        if ($line.ToString() -cnotmatch '\ASSH-2\.0-OpenSSH[ -~]+\r\n\z') { throw 'Wrong SSH identification.' }

        $script:stage = 'check readiness before authentication'
        if ($tunnel.Ready -or $tunnel.Exited -or $ssh.HasExited) { throw 'Incorrect pending state.' }
        $script:stage = 'verify job disposal terminates the waiting OpenSSH client'
        $tunnel.Dispose()
        if (!$ssh.WaitForExit(5000) -or !$tunnel.Exited -or $tunnel.Ready) { throw 'SSH did not stop.' }
    } finally {
        if ($tunnel) { $tunnel.Dispose() }
        if ($ssh) { $ssh.Dispose() }
        if ($peer) { $peer.Dispose() }
        $listener.Stop()
    }
}

if ($Child) {
    $stage = 'verify the standard user token'
    try {
        $principal = [Security.Principal.WindowsPrincipal]::new([Security.Principal.WindowsIdentity]::GetCurrent())
        if ($principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'Still elevated.' }
        $image = Join-Path $PSScriptRoot 'Volna.exe'
        $assembly = [Reflection.Assembly]::Load([IO.File]::ReadAllBytes($image))
        Test-AiWindow $image
        Test-LocalOpenSsh $assembly
        $result = 'OK'
    } catch {
        # Return only a fixed stage and numeric diagnostic, never arguments or paths.
        $base = $_.Exception.GetBaseException()
        $code = if ($base -is [ComponentModel.Win32Exception]) { $base.NativeErrorCode } else { $base.HResult }
        $result = "Failed to $stage (code $code)."
    }
    $file = Join-Path $PSScriptRoot 'result.txt'
    [IO.File]::WriteAllText("$file.new", $result)
    [IO.File]::Move("$file.new", $file)
    return
}

if ($env:GITHUB_ACTIONS -cne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or
    $env:RUNNER_OS -ne 'Windows' -or $env:GITHUB_EVENT_NAME -ne 'workflow_dispatch') {
    throw 'This manual check requires a GitHub-hosted Windows runner.'
}
Test-BasicUserLaunch
$root = Join-Path $env:LOCALAPPDATA ('volna-ai-' + [Guid]::NewGuid().ToString('N'))
$null = New-Item -ItemType Directory -Path $root
try {
    $test = Join-Path $root 'check.ps1'
    $file = Join-Path $root 'result.txt'
    Copy-Item -LiteralPath $PSCommandPath -Destination $test
    Copy-Item -LiteralPath 'dist\Volna.exe' -Destination $root
    $info = [Diagnostics.ProcessStartInfo]::new()
    $info.FileName = Join-Path $env:SystemRoot 'System32\runas.exe'
    $info.Arguments = '/trustlevel:0x20000 "\"{0}\powershell.exe\" -NoLogo -NoProfile -NonInteractive -File \"{1}\" -Child"' -f $PSHOME, $test
    $info.UseShellExecute = $false
    $info.CreateNoWindow = $true
    $broker = [Diagnostics.Process]::Start($info)
    try {
        if (!$broker.WaitForExit(10000) -or $broker.ExitCode -ne 0) { throw 'Basic User launch failed.' }
    } finally { $broker.Dispose() }
    $timer = [Diagnostics.Stopwatch]::StartNew()
    while (![IO.File]::Exists($file)) {
        if ($timer.Elapsed.TotalSeconds -gt 90) { throw 'Missing standard user test result.' }
        Start-Sleep -Milliseconds 100
    }
    $status = [IO.File]::ReadAllText($file)
    if ($status -cne 'OK') { throw $status }
    Write-Host 'PASS | Standard user AI window loaded and closed over IPC. Windows OpenSSH sent its banner, stayed unready and exited on disposal.'
} finally {
    [IO.Directory]::Delete($root, $true)
}
