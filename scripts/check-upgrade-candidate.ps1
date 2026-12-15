# Push-only Windows CI. Exercise the last stable installer against the exact
# release job input before publishing. Only the pinned old ZIP is fetched.
# GitHub metadata for the not-yet-published version is simulated locally.
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
if ($env:GITHUB_ACTIONS -cne 'true' -or $env:GITHUB_EVENT_NAME -cne 'push' -or
    $env:GITHUB_REPOSITORY -cne 'byShadow64/volna' -or
    $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or $env:RUNNER_OS -ne 'Windows' -or
    $PSVersionTable.PSEdition -ne 'Desktop' -or ![Environment]::Is64BitProcess -or
    $env:MANIFEST -cnotmatch '\A[a-f0-9]{64}\z') {
    throw 'This candidate check needs a hosted Windows build and its manifest digest.'
}

$version = '1.1.3'
$pin = '392ce75db58e9a9b69e41b960fb7a2a96b637b9da07a8559f8123107c491070b'
$dist = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..\dist')).Path
$manifest = Join-Path $dist 'SHA256SUMS.txt'
if ((Get-FileHash -LiteralPath $manifest).Hash -ne $env:MANIFEST) { throw 'Incorrect candidate manifest.' }
$lines = [IO.File]::ReadAllLines($manifest)
if ($lines.Length -ne 3 -or $lines[0] -cnotmatch '\A([a-f0-9]{64})  (Volna-([0-9]+\.[0-9]+\.[0-9]+)-windows-amd64\.zip)\z') {
    throw 'Expected the release builder archive.'
}
$digest = $Matches[1]
$name = $Matches[2]
$next = $Matches[3]
$archive = Join-Path $dist $name
if ([version]$next -le [version]$version -or (Get-FileHash -LiteralPath $archive).Hash -ne $digest) {
    throw 'Candidate must be newer than the pinned installer and match the build manifest.'
}

# This function runs in a separate non-administrator process. It loads only
# the pinned launcher and setup assembly. The old setup validates the candidate
# ZIP, swaps both images and requires the new app to confirm a healthy startup.
function Install-Candidate {
    param([string]$Previous, [string]$Next)
    $ErrorActionPreference = 'Stop'
    Set-StrictMode -Version Latest
    $result = Join-Path $PSScriptRoot 'result'
    $phase = 'permissions'
    try {
        $user = [Security.Principal.WindowsPrincipal]::new([Security.Principal.WindowsIdentity]::GetCurrent())
        if ($user.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'Elevated.' }
        Add-Type -AssemblyName WindowsBase, PresentationCore, PresentationFramework, System.IO.Compression
        $phase = 'previous installer'
        $hidden = [Reflection.BindingFlags]'Static,NonPublic'
        $source = [Reflection.Assembly]::LoadFile((Join-Path $PSScriptRoot 'Volna.exe'))
        if ($source.GetName().Version.ToString(3) -ne $Previous) { throw 'Wrong launcher.' }
        $desktop = $source.GetType('Volna.Desktop', $true)
        $embedded = $desktop.GetMethod('EmbeddedSetup', $hidden).Invoke($null, $null)
        $files = $source.GetType('Volna.UpdateFiles', $true)
        $files.GetMethod('EnsureSetup', $hidden).Invoke($null, @($PSScriptRoot, $embedded, $null))
        $worker = [Reflection.Assembly]::LoadFile((Join-Path $PSScriptRoot 'app\Volna.Setup.exe'))
        if ($worker.GetName().Version.ToString(3) -ne $Previous) { throw 'Wrong installer.' }

        $phase = 'candidate verification'
        $name = "Volna-$Next-windows-amd64.zip"
        $data = [IO.File]::ReadAllBytes((Join-Path $PSScriptRoot $name))
        $sums = [IO.File]::ReadAllBytes((Join-Path $PSScriptRoot 'SHA256SUMS.txt'))
        $api = 'https://api.github.com/repos/byShadow64/volna/releases'
        $web = 'https://github.com/byShadow64/volna/releases'
        $bot = @{ login = 'github-actions[bot]'; id = 41898282; type = 'Bot' }
        function New-Asset([string]$FileName, [int]$Number) {
            $item = [IO.FileInfo]::new((Join-Path $PSScriptRoot $FileName))
            $hash = (Get-FileHash -LiteralPath $item.FullName).Hash.ToLowerInvariant()
            return @{
                id = $Number; name = $FileName; uploader = $bot; state = 'uploaded'; url = "$api/assets/$Number"
                browser_download_url = "$web/download/v$Next/$FileName"; size = $item.Length; digest = "sha256:$hash"
            }
        }
        $metadata = @{
            id = 7; url = "$api/7"; html_url = "$web/tag/v$Next"; tag_name = "v$Next"
            author = $bot; draft = $false; prerelease = $false
            assets = @((New-Asset $name 8), (New-Asset 'SHA256SUMS.txt' 9))
        }
        $raw = [Text.Encoding]::UTF8.GetBytes((ConvertTo-Json -InputObject $metadata -Compress -Depth 8))
        $feed = $worker.GetType('Volna.ReleaseFeed', $true)
        $parse = $feed.GetMethod('ParseRelease', $hidden)
        $first = $parse.Invoke($null, (,$raw))
        $second = $parse.Invoke($null, (,$raw))
        $feed.GetMethod('CheckOffer', $hidden).Invoke($null, @($first, $second, $Previous, $Next))
        # The new signature is issued only after all tests pass. Verify the
        # previous signature and reject its replay, then check the candidate
        # ZIP against the hashes from the isolated package job.
        $phase = 'signed manifest verification'
        & "$PSScriptRoot/check-publication.ps1" -Feed $feed -Candidate $second
        $phase = 'candidate package verification'
        $payload = $feed.GetMethod('Verify', $hidden).Invoke($null,
            @($second, $sums, $data, [Threading.CancellationToken]::None))

        $phase = 'swap and startup acknowledgement'
        $setup = $worker.GetType('Volna.Desktop', $true)
        $tray = $setup.GetField('ConfirmTray', $hidden).GetRawConstantValue()
        $status = $setup.GetMethod('ApplyPackage', $hidden).Invoke($null, @($payload, $tray, $null))
        if ($status -ne $setup.GetField('Restarted', $hidden).GetRawConstantValue()) { throw 'Restart failed.' }
        $message = 'ready'
    } catch {
        $message = "Failed during $phase ($($_.Exception.GetBaseException().GetType().Name))."
    }
    [IO.File]::WriteAllText("$result.tmp", $message)
    [IO.File]::Move("$result.tmp", $result)
}

$dir = Join-Path $env:LOCALAPPDATA ('Volna candidate ' + [Guid]::NewGuid().ToString('N'))
$app = Join-Path $dir 'app'
$exe = Join-Path $dir 'Volna.exe'
$core = Join-Path $app 'Volna.Core.exe'
$setup = Join-Path $app 'Volna.Setup.exe'
$pilot = Join-Path $dir 'candidate.ps1'
$result = Join-Path $dir 'result'
$old = Join-Path $dir 'previous.zip'
function Get-CandidateProcesses {
    foreach ($process in Get-Process Volna, Volna.Core -ErrorAction SilentlyContinue) {
        try {
            if ($process.Path -in $exe, $core) { $process }
        } catch [InvalidOperationException] { }
    }
}

$null = New-Item -ItemType Directory -Path $dir
try {
    $ProgressPreference = 'SilentlyContinue'
    $url = "https://github.com/byShadow64/volna/releases/download/v$version/Volna-$version-windows-amd64.zip"
    try { Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $old -TimeoutSec 60 }
    catch { throw 'Could not download the previous release.' }
    if ((Get-FileHash -LiteralPath $old).Hash -ne $pin) { throw 'Previous release hash mismatch.' }
    Add-Type -AssemblyName System.IO.Compression.FileSystem, System.IO.Compression
    $null = [IO.Directory]::CreateDirectory($app)
    $sourceZip = [IO.Compression.ZipFile]::OpenRead($old)
    try {
        [IO.Compression.ZipFileExtensions]::ExtractToFile($sourceZip.GetEntry('Volna.exe'), $exe)
        [IO.Compression.ZipFileExtensions]::ExtractToFile($sourceZip.GetEntry('app/Volna.Core.exe'), $core)
    } finally { $sourceZip.Dispose() }
    [IO.File]::Copy($archive, (Join-Path $dir $name))
    [IO.File]::Copy($manifest, (Join-Path $dir 'SHA256SUMS.txt'))
    $null = [IO.Directory]::CreateDirectory((Join-Path $dir 'fixtures'))
    foreach ($item in 'check-publication.ps1', 'fixtures/manifest-v1.0.0.json') {
        [IO.File]::Copy((Join-Path $PSScriptRoot $item), (Join-Path $dir $item))
    }
    [IO.File]::WriteAllText($pilot, ${function:Install-Candidate}.ToString())

    $info = [Diagnostics.ProcessStartInfo]::new((Join-Path $env:SystemRoot 'System32\runas.exe'))
    $info.Arguments = '/trustlevel:0x20000 "\"{0}\powershell.exe\" -NoLogo -NoProfile -NonInteractive -STA -File \"{1}\" {2} {3}"' -f $PSHOME, $pilot, $version, $next
    $info.WorkingDirectory = $dir
    $info.UseShellExecute = $false
    $info.CreateNoWindow = $true
    $launcher = [Diagnostics.Process]::Start($info)
    if (!$launcher.WaitForExit(10000) -or $launcher.ExitCode -ne 0) { throw 'Could not start the standard-user installer.' }
    for ($i = 0; $i -lt 250 -and ![IO.File]::Exists($result); $i++) { Start-Sleep -Milliseconds 200 }
    if (![IO.File]::Exists($result)) { throw 'Candidate installation timed out.' }
    $message = [IO.File]::ReadAllText($result)
    if ($message -ne 'ready') { throw $message }

    # The standard-user test process initially has the old desktop and setup
    # mapped. The candidate must retry cleanup after both handles are released.
    $receipt = Join-Path $dir '.volna-update.receipt'
    for ($i = 0; $i -lt 90 -and [IO.File]::Exists($receipt); $i++) { Start-Sleep -Milliseconds 250 }
    $running = @(Get-CandidateProcesses)
    if (@($running | Where-Object { $_.Path -eq $exe }).Count -ne 1 -or
        @($running | Where-Object { $_.Path -eq $core }).Count -ne 1 -or
        [IO.File]::Exists($receipt) -or [IO.File]::Exists((Join-Path $dir '.volna-update.transaction')) -or
        [IO.Directory]::GetFiles($app, 'Volna.Setup.exe*').Count -ne 1 -or
        [IO.Directory]::GetFiles($dir, '*.bak', 'AllDirectories').Count -ne 0 -or
        [Diagnostics.FileVersionInfo]::GetVersionInfo($setup).FileVersion -ne "$next.0") {
        throw 'Candidate restart or cleanup incomplete.'
    }
    foreach ($file in 'Volna.exe', 'app\Volna.Core.exe') {
        if ((Get-FileHash -LiteralPath (Join-Path $dir $file)).Hash -ne
            (Get-FileHash -LiteralPath (Join-Path $dist $file)).Hash) { throw 'Candidate image mismatch.' }
    }
    Write-Host "PASS | v$version installed candidate v$next with a standard token, offline metadata, both hashes, restart and cleanup."
} finally {
    foreach ($process in Get-CandidateProcesses) {
        if (!$process.HasExited) { $process.Kill(); $null = $process.WaitForExit(5000) }
    }
    [IO.Directory]::Delete($dir, $true)
}
