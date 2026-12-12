# Manual GUI smoke check for disposable Windows x64 runners only. Never open
# the checkout, enumerate windows, collect titles, or read the editors' logs.
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
if ($PSVersionTable.PSEdition -ne 'Desktop' -or ![Environment]::Is64BitProcess -or
    $env:GITHUB_ACTIONS -cne 'true' -or $env:GITHUB_EVENT_NAME -cne 'workflow_dispatch' -or
    $env:RUNNER_ENVIRONMENT -cne 'github-hosted' -or $env:RUNNER_OS -cne 'Windows' -or
    $env:RUNNER_ARCH -cne 'X64') {
    throw 'This manual check requires Windows PowerShell on a GitHub-hosted Windows x64 runner.'
}

# Only this function body is staged for runas. Neither editor runs as the
# privileged runner, and no editor command accepts a path from the workflow.
function Invoke-EditorCheck {
    $ErrorActionPreference = 'Stop'
    Set-StrictMode -Version Latest

    function Find-Editor([string]$Relative) {
        foreach ($base in @($env:ProgramFiles, (Join-Path $env:LOCALAPPDATA 'Programs'))) {
            $image = Join-Path $base $Relative
            if ([IO.File]::Exists($image)) { return $image }
        }
    }

    function Get-CodeArchive {
        $zip = Join-Path $PSScriptRoot 'code.zip'
        $dir = Join-Path $PSScriptRoot 'code'
        $url = 'https://update.code.visualstudio.com/latest/win32-x64-archive/stable'
        $curl = Join-Path ([Environment]::SystemDirectory) 'curl.exe'
        & $curl -q --proto '=https' --proto-redir '=https' --fail --silent --location --max-redirs 3 `
            --connect-timeout 15 --max-time 100 --max-filesize 536870912 --output $zip $url
        if ($LASTEXITCODE -ne 0) { throw 'Download failed.' }
        Add-Type -AssemblyName System.IO.Compression.FileSystem
        [IO.Compression.ZipFile]::ExtractToDirectory($zip, $dir)
        return Join-Path $dir 'Code.exe'
    }

    function Test-EditorWindow([string]$Image, [string]$Name, [string]$Publisher, [string[]]$Products) {
        $script:stage = "$Name signature"
        # A portable data directory would silently override the isolated CLI paths.
        if (Test-Path -LiteralPath (Join-Path (Split-Path -Parent $Image) 'data')) {
            throw 'Unexpected portable data directory.'
        }
        $lock = [IO.File]::OpenRead($Image)
        $app = $null
        try {
            $sig = Get-AuthenticodeSignature -LiteralPath $Image
            if ($sig.Status -ne 'Valid' -or !$sig.SignerCertificate -or
                $sig.SignerCertificate.GetNameInfo('SimpleName', $false) -cne $Publisher -or
                [Diagnostics.FileVersionInfo]::GetVersionInfo($Image).ProductName -cnotin $Products) {
                throw 'Untrusted image.'
            }
            $script:stage = "$Name profile"
            $homeDir = Join-Path $PSScriptRoot $Name
            foreach ($folder in 'profile\User','extensions','temp','roaming','local') {
                $null = [IO.Directory]::CreateDirectory((Join-Path $homeDir $folder))
            }
            $settings = '{"telemetry.telemetryLevel":"off","update.mode":"none","extensions.autoCheckUpdates":false,"extensions.autoUpdate":false,"workbench.enableExperiments":false,"workbench.startupEditor":"none","window.restoreWindows":"none"}'
            [IO.File]::WriteAllText((Join-Path $homeDir 'profile\User\settings.json'), $settings)
            $start = [Diagnostics.ProcessStartInfo]::new()
            $start.FileName = $Image
            $start.UseShellExecute = $false
            $start.WorkingDirectory = $homeDir
            $start.Arguments = ('--user-data-dir="{0}\profile" --extensions-dir="{0}\extensions" ' +
                '--new-window --disable-extensions --disable-telemetry --disable-updates ' +
                '--disable-crash-reporter --disable-gpu --skip-welcome --skip-release-notes') -f $homeDir
            $vars = $start.EnvironmentVariables
            $vars.Clear()
            foreach ($key in 'SystemRoot','SystemDrive','WINDIR','ProgramData','ProgramFiles','ComSpec') {
                $vars[$key] = [Environment]::GetEnvironmentVariable($key)
            }
            $vars['PATH'] = [Environment]::SystemDirectory
            $vars['USERPROFILE'] = $vars['HOME'] = $homeDir
            $vars['APPDATA'] = Join-Path $homeDir 'roaming'
            $vars['LOCALAPPDATA'] = Join-Path $homeDir 'local'
            $vars['TEMP'] = $vars['TMP'] = Join-Path $homeDir 'temp'

            $script:stage = "$Name window"
            $app = [Diagnostics.Process]::Start($start)
            $timer = [Diagnostics.Stopwatch]::StartNew()
            do {
                if ($app.HasExited -or $timer.Elapsed.TotalSeconds -gt 40) { throw 'Missing window.' }
                Start-Sleep -Milliseconds 200
                $app.Refresh()
            } until ($app.MainWindowHandle -ne [IntPtr]::Zero)
            Start-Sleep -Seconds 2
            $app.Refresh()
            if ($app.HasExited -or $app.MainWindowHandle -eq [IntPtr]::Zero) { throw 'Window closed.' }
            $script:stage = "$Name shutdown"
            if (!$app.CloseMainWindow() -or !$app.WaitForExit(15000)) { throw 'Shutdown failed.' }
        } finally {
            $lock.Dispose()
            if ($app) {
                if (!$app.HasExited) { $app.Kill(); $null = $app.WaitForExit(5000) }
                $app.Dispose()
            }
        }
    }

    $stage = 'standard token'
    try {
        $who = [Security.Principal.WindowsIdentity]::GetCurrent()
        $principal = [Security.Principal.WindowsPrincipal]::new($who)
        if ($who.IsSystem -or $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
            throw 'Still elevated.'
        }
        $stage = 'VSCode archive'
        $code = Find-Editor 'Microsoft VS Code\Code.exe'
        if (!$code) { $code = Get-CodeArchive }
        Test-EditorWindow $code 'VSCode' 'Microsoft Corporation' @('Visual Studio Code','Microsoft Visual Studio Code')

        # https://cursor.com/download lists Windows installers only. Do not
        # run an installer, repack it, or fetch a third-party portable build.
        $stage = 'Cursor lookup'
        $cursor = Find-Editor 'Cursor\Cursor.exe'
        if ($cursor) {
            Test-EditorWindow $cursor 'Cursor' 'Anysphere, Inc.' @('Cursor')
            $result = 'BOTH'
        } else {
            $result = 'CODE'
        }
    } catch {
        $result = "FAIL $stage"
    }
    $file = Join-Path $PSScriptRoot 'result.txt'
    [IO.File]::WriteAllText("$file.new", $result)
    [IO.File]::Move("$file.new", $file)
}

$root = Join-Path $env:LOCALAPPDATA ('volna-editors-' + [Guid]::NewGuid().ToString('N'))
$null = New-Item -ItemType Directory -Path $root
try {
    $test = Join-Path $root 'check.ps1'
    $file = Join-Path $root 'result.txt'
    [IO.File]::WriteAllText($test, ${function:Invoke-EditorCheck}.ToString())
    $info = [Diagnostics.ProcessStartInfo]::new()
    $info.FileName = Join-Path ([Environment]::SystemDirectory) 'runas.exe'
    $info.Arguments = '/trustlevel:0x20000 "\"{0}\powershell.exe\" -NoLogo -NoProfile -NonInteractive -File \"{1}\""' -f $PSHOME,$test
    $info.WorkingDirectory = $root
    $info.UseShellExecute = $false
    $info.CreateNoWindow = $true
    $broker = [Diagnostics.Process]::Start($info)
    try {
        if (!$broker.WaitForExit(10000) -or $broker.ExitCode -ne 0) { throw 'Basic User launch failed.' }
    } finally { $broker.Dispose() }
    $timer = [Diagnostics.Stopwatch]::StartNew()
    while (![IO.File]::Exists($file)) {
        if ($timer.Elapsed.TotalSeconds -gt 270) { throw 'Timed out waiting for the editor GUI check.' }
        Start-Sleep -Milliseconds 250
    }
    $status = [IO.File]::ReadAllText($file)
    if ($status -cmatch '^FAIL (standard token|(VSCode|Cursor) (archive|lookup|signature|profile|window|shutdown))$') {
        throw "Editor check failed at $($Matches[1])."
    }
    if ($status -cnotin 'BOTH','CODE') { throw 'Invalid editor check result.' }
    Write-Host 'PASS | Signed VS Code opened and closed a standard-user window with an empty profile.'
    if ($status -ceq 'BOTH') {
        Write-Host 'PASS | Signed Cursor opened and closed a standard-user window with an empty profile.'
    } else {
        Write-Host 'SKIP | Cursor not installed. No official Windows portable build is listed.'
    }
} finally {
    # Give Electron subprocesses and the restricted PowerShell time to release the profile.
    for ($i = 0; $i -lt 12; $i++) {
        try { [IO.Directory]::Delete($root, $true); break }
        catch {
            if ($i -eq 11) { throw 'Could not remove the temporary editor profiles.' }
            Start-Sleep -Milliseconds 500
        }
    }
}
