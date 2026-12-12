# Windows PowerShell 5.1. The host only stages files and requests a Basic
# User token. Both the WPF helper and the OpenSSH client run under that token.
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
