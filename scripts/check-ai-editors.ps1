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

# When Python starts 5.1 from a PowerShell 7 environment, inherited module
# directories may point to incompatible editions of the security cmdlets.
$env:PSModulePath = Join-Path $PSHOME 'Modules'
Import-Module Microsoft.PowerShell.Security -ErrorAction Stop

function Find-Editor([string]$Relative) {
    foreach ($base in @($env:ProgramFiles, (Join-Path $env:LOCALAPPDATA 'Programs'))) {
        $image = Join-Path $base $Relative
        if ([IO.File]::Exists($image)) { return $image }
    }
}

function Get-CodeArchive([string]$Root) {
    $zip = Join-Path $Root 'code.zip'
    $dir = Join-Path $Root 'code'
    $url = 'https://update.code.visualstudio.com/latest/win32-x64-archive/stable'
    $curl = Join-Path ([Environment]::SystemDirectory) 'curl.exe'
    & $curl -q --proto '=https' --proto-redir '=https' --fail --silent --location --max-redirs 3 `
        --connect-timeout 15 --max-time 100 --max-filesize 536870912 --output $zip $url
    if ($LASTEXITCODE -ne 0) { throw 'Download failed.' }
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    [IO.Compression.ZipFile]::ExtractToDirectory($zip, $dir)
    return Join-Path $dir 'Code.exe'
}

# Verify in the host's normal trust context. Keep the executable open against
# writes/replacement while checking it and deriving the launch digest.
function Get-EditorDigest([string]$Image, [string]$Name, [string]$Publisher, [string[]]$Products) {
    $stage = 'open'
    $status = -1
    $lock = $null
    try {
        $lock = [IO.File]::OpenRead($Image)
        $stage = 'Authenticode'
        # Windows PowerShell 5.1 supports -FilePath across all runner images.
        if ([Management.Automation.WildcardPattern]::ContainsWildcardCharacters($Image)) { throw 'Unexpected wildcard.' }
        $sig = Get-AuthenticodeSignature -FilePath $Image -ErrorAction Stop
        $status = [int]$sig.Status
        if ($sig.Status -ne 'Valid' -or !$sig.SignerCertificate) { throw 'Invalid signature.' }
        $stage = 'publisher'
        $signer = $sig.SignerCertificate.GetNameInfo('SimpleName', $false)
        if ($signer -cne $Publisher) { throw 'Unexpected signer.' }
        $stage = 'product'
        $meta = [Diagnostics.FileVersionInfo]::GetVersionInfo($Image)
        if ($meta.ProductName -notin $Products -and $meta.FileDescription -notin $Products) {
            throw 'Unexpected product.'
        }
        $stage = 'SHA256'
        return (Get-FileHash -InputStream $lock -Algorithm SHA256).Hash
    } catch {
        # Only the fixed check name, signature status and numeric system
        # error are public. Do not copy exception text, paths or names.
        $hr = $_.Exception.GetBaseException().HResult.ToString('X8')
        $reason = $_.Exception.GetBaseException().GetType().Name
        $code = ($_.FullyQualifiedErrorId -split ',')[0]
        if ($code -cnotmatch '\A[A-Za-z0-9._]{1,90}\z') { $code = 'unknown' }
        throw "Editor verification failed at $Name $stage (signature=$status, HRESULT=0x$hr, $reason, $code)."
    } finally {
        if ($lock) { $lock.Dispose() }
    }
}

# Only this function body is staged for runas. The host passes verified
# executable hashes and paths as data, never as command-line fragments.
function Invoke-EditorCheck {
    $ErrorActionPreference = 'Stop'
    Set-StrictMode -Version Latest

    function Test-EditorWindow([string]$Image, [string]$Name, [string]$Digest) {
        $script:stage = "$Name portable"
        # A portable data directory would silently override the isolated CLI paths.
        if (Test-Path -LiteralPath (Join-Path (Split-Path -Parent $Image) 'data')) {
            throw 'Unexpected portable data directory.'
        }
        $script:stage = "$Name open"
        $lock = [IO.File]::OpenRead($Image)
        $app = $null
        try {
            $script:stage = "$Name digest"
            if ($Digest -cnotmatch '\A[A-F0-9]{64}\z' -or
                (Get-FileHash -InputStream $lock -Algorithm SHA256).Hash -cne $Digest) {
                throw 'Image changed.'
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
        $stage = 'verified input'
        $inputFile = [IO.File]::Open((Join-Path $PSScriptRoot 'images.txt'), 'Open', 'Read', 'ReadWrite')
        try {
            $reader = [IO.StreamReader]::new($inputFile)
            try { $images = $reader.ReadToEnd().Split("`n") } finally { $reader.Dispose() }
        } finally { $inputFile.Dispose() }
        if ($images.Length -notin 2,4) { throw 'Missing verified image.' }
        Test-EditorWindow $images[0] 'VSCode' $images[1]
        if ($images.Length -eq 4) {
            Test-EditorWindow $images[2] 'Cursor' $images[3]
            $result = 'BOTH'
        } else {
            $result = 'CODE'
        }
    } catch {
        $hr = $_.Exception.GetBaseException().HResult.ToString('X8')
        $result = "FAIL $stage $hr"
    }
    $file = Join-Path $PSScriptRoot 'result.txt'
    [IO.File]::WriteAllText("$file.new", $result)
    [IO.File]::Move("$file.new", $file)
}

$root = Join-Path $env:LOCALAPPDATA ('volna-editors-' + [Guid]::NewGuid().ToString('N'))
$null = New-Item -ItemType Directory -Path $root
$manifest = $null
try {
    $code = Find-Editor 'Microsoft VS Code\Code.exe'
    if (!$code) {
        try { $code = Get-CodeArchive $root }
        catch {
            $hr = $_.Exception.GetBaseException().HResult.ToString('X8')
            throw "VS Code archive unavailable (HRESULT=0x$hr)."
        }
    }
    $digest = Get-EditorDigest $code 'VSCode' 'Microsoft Corporation' @('Visual Studio Code','Microsoft Visual Studio Code')
    $images = @($code, $digest)

    # https://cursor.com/download lists Windows installers only. Do not
    # run an installer, repack it, or fetch a third-party portable build.
    $cursor = Find-Editor 'Cursor\Cursor.exe'
    if ($cursor) {
        $digest = Get-EditorDigest $cursor 'Cursor' 'Anysphere, Inc.' @('Cursor')
        $images += @($cursor, $digest)
    }
    # Allow the restricted process to read the manifest, never to rewrite it.
    $manifest = [IO.File]::Open((Join-Path $root 'images.txt'), 'CreateNew', 'Write', 'Read')
    $bytes = [Text.Encoding]::UTF8.GetBytes(($images -join "`n"))
    $manifest.Write($bytes, 0, $bytes.Length)
    $manifest.Flush()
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
    if ($status -cmatch '\AFAIL (standard token|verified input|(?:VSCode|Cursor) (?:portable|open|digest|profile|window|shutdown)) ([A-F0-9]{8})\z') {
        throw "Editor check failed at $($Matches[1]) (HRESULT=0x$($Matches[2]))."
    }
    if ($status -cnotin 'BOTH','CODE') { throw 'Invalid editor check result.' }
    Write-Host 'PASS | Signed VS Code opened and closed a standard-user window with an empty profile.'
    if ($status -ceq 'BOTH') {
        Write-Host 'PASS | Signed Cursor opened and closed a standard-user window with an empty profile.'
    } else {
        Write-Host 'SKIP | Cursor not installed. No official Windows portable build is listed.'
    }
} finally {
    if ($manifest) { $manifest.Dispose() }
    # Give Electron subprocesses and the restricted PowerShell time to release the profile.
    for ($i = 0; $i -lt 12; $i++) {
        try { [IO.Directory]::Delete($root, $true); break }
        catch {
            if ($i -eq 11) { throw 'Could not remove the temporary editor profiles.' }
            Start-Sleep -Milliseconds 500
        }
    }
}
