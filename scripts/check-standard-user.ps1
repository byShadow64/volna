# A filtered token can have TokenElevation set while the Administrators SID
# is disabled. Start only the packaged core, without applying a profile.
$ErrorActionPreference = 'Stop'
if ($env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or $env:RUNNER_OS -ne 'Windows') {
    throw 'This check requires a disposable GitHub Windows runner.'
}
$root = Join-Path $env:LOCALAPPDATA ('Volna-check-' + [Guid]::NewGuid().ToString('N'))
$null = [IO.Directory]::CreateDirectory($root)
$test = Join-Path $root 'check.ps1'
$result = Join-Path $root 'result.txt'
try {
    Copy-Item dist/app/Volna.Core.exe -Destination $root
    [IO.File]::WriteAllText($test, @'
$ErrorActionPreference = 'Stop'
$message = 'Identity check failed'
try {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    if ([Security.Principal.WindowsPrincipal]::new($id).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
        throw 'Expected standard rights.'
    }
    $message = 'Core launch failed'
    $start = [Diagnostics.ProcessStartInfo]::new()
    $start.FileName = Join-Path $PSScriptRoot 'Volna.Core.exe'
    $start.WorkingDirectory = $PSScriptRoot
    $start.UseShellExecute = $false
    $start.CreateNoWindow = $true
    $start.RedirectStandardInput = $true
    $start.RedirectStandardOutput = $true
    $start.RedirectStandardError = $true
    $start.StandardOutputEncoding = [Text.Encoding]::UTF8
    $start.EnvironmentVariables['APPDATA'] = $PSScriptRoot
    $process = [Diagnostics.Process]::Start($start)
    try {
        $message = 'Core did not confirm standard user mode'
        $output = $process.StandardOutput.ReadToEndAsync()
        $process.StandardInput.WriteLine('{"action":"state"}')
        $process.StandardInput.WriteLine('{"action":"quit"}')
        $process.StandardInput.Close()
        if (!$process.WaitForExit(10000) -or $process.ExitCode -ne 0) { throw 'Core exit' }
        $lines = $output.GetAwaiter().GetResult().Trim() -split "\r?\n"
        if ($lines.Count -ne 2 -or ($lines[0] | ConvertFrom-Json).state.supported -ne $false -or
            ($lines[1] | ConvertFrom-Json).quit -ne $true) { throw 'Bad response' }
        $message = 'OK'
    } finally {
        if (!$process.HasExited) { $process.Kill(); $null = $process.WaitForExit(5000) }
        $process.Dispose()
    }
} finally { [IO.File]::WriteAllText((Join-Path $PSScriptRoot 'result.txt'),$message) }
'@)
    $info = [Diagnostics.ProcessStartInfo]::new()
    $info.FileName = Join-Path $env:SystemRoot 'System32\runas.exe'
    $info.Arguments = '/trustlevel:0x20000 "\"{0}\powershell.exe\" -NoLogo -NoProfile -NonInteractive -File \"{1}\""' -f $PSHOME,$test
    $info.UseShellExecute = $false
    $info.CreateNoWindow = $true
    $broker = [Diagnostics.Process]::Start($info)
    try {
        if (!$broker.WaitForExit(10000) -or $broker.ExitCode -ne 0) { throw 'Basic User launch failed' }
    } finally { $broker.Dispose() }
    $timer = [Diagnostics.Stopwatch]::StartNew()
    do {
        if ($timer.Elapsed.TotalSeconds -gt 30) { throw 'Missing standard-user test result' }
        Start-Sleep -Milliseconds 100
        $status = if ([IO.File]::Exists($result)) { [IO.File]::ReadAllText($result) }
    } until ($status)
    if ($status -ne 'OK') { throw $status }
    Write-Host 'Restricted Windows token: the core started with standard rights and confirmed shutdown.'
} finally { [IO.Directory]::Delete($root, $true) }
