# Inspect only existing registrations for the runner user. Never acquire a
# package, accept an agreement, provision a service or sign in to a client.
param([switch]$Child)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$apps = @(
    # https://support.claude.com/en/articles/12622703-deploy-claude-desktop-for-windows
    @{ Label='Claude Desktop'; Family='Claude_pzs8sxrjxfjjc'
       Reason='The standalone MSIX requires the Cowork service and admin rights (0x80073D28).' }
    # https://learn.chatgpt.com/docs/enterprise/windows-deployment
    @{ Label='ChatGPT'; Family='OpenAI.Codex_2p2nqsd0c76g0'
       Reason='Offline deployment requires an administrator and a provisioned package with a license.' }
    # https://help.openai.com/en/articles/9982051-using-the-chatgpt-windows-app
    @{ Label='ChatGPT Classic'; Family='OpenAI.ChatGPT-Desktop_2p2nqsd0c76g0'
       Reason='Microsoft Store acquisition and license acceptance are outside this check.' }
)

function Test-RegisteredDesktop($App) {
    $label = $App.Label
    $name = $App.Family.Split('_')[0]
    try { $package = Get-AppxPackage -Name $name | Where-Object PackageFamilyName -eq $App.Family }
    catch { return "SKIP | $label | Windows package inventory unavailable to the current user." }
    if (!$package) { return "SKIP | $label | Not installed for this user. $($App.Reason)" }
    if ($package.Status -ne 'Ok' -or $package.IsDevelopmentMode -or
        ($package.SignatureKind -ne 'Store' -and !($name -eq 'Claude' -and
          $package.SignatureKind -eq 'Developer' -and $package.Publisher -match 'Anthropic'))) {
        return "SKIP | $label | Cannot verify the registered package signature."
    }
    $manifest = Get-AppxPackageManifest -Package $package.PackageFullName
    $entries = @($manifest.Package.Applications.Application | Where-Object {
        $_.GetAttribute('Executable') -match '(^|[\\/])(Claude|Codex|ChatGPT)\.exe$'
    })
    if ($entries.Count -ne 1) { return "SKIP | $label | No unambiguous desktop executable." }
    $dir = $package.InstallLocation.TrimEnd('\') + '\'
    $exe = [IO.Path]::GetFullPath([IO.Path]::Combine($dir, $entries[0].GetAttribute('Executable')))
    if (!$exe.StartsWith($dir, [StringComparison]::OrdinalIgnoreCase) -or ![IO.File]::Exists($exe)) {
        return "SKIP | $label | No accessible executable in the signed package."
    }
    # Do not delegate to an elevated shell. Track only the process we create.
    $start = [Diagnostics.ProcessStartInfo]::new($exe)
    $start.WorkingDirectory = [IO.Path]::GetDirectoryName($exe)
    $start.UseShellExecute = $false
    $process = [Diagnostics.Process]::Start($start)
    try {
        $timer = [Diagnostics.Stopwatch]::StartNew()
        do {
            Start-Sleep -Milliseconds 250
            $process.Refresh()
            if ($process.HasExited) { break }
            if ($process.MainWindowHandle -ne [IntPtr]::Zero -and $process.MainModule.FileName -eq $exe -and
                $process.WaitForInputIdle(2000)) {
                return "PASS | $label | Registered desktop process opened a window. No account or service test."
            }
        } while ($timer.Elapsed.TotalSeconds -lt 20)
        return "FAIL | $label | No identifiable window for the launched process."
    } finally {
        if (!$process.HasExited) {
            $null = $process.CloseMainWindow()
            if (!$process.WaitForExit(3000)) { $process.Kill(); $null = $process.WaitForExit(3000) }
        }
        $process.Dispose()
    }
}

if ($Child) {
    if ([IO.Path]::GetDirectoryName($PSScriptRoot) -ne $env:LOCALAPPDATA -or
        [IO.Path]::GetFileName($PSScriptRoot) -cnotmatch '\Avolna-apps-[a-f0-9]{32}\z') {
        throw 'Missing isolated runner directory.'
    }
    $user = [Security.Principal.WindowsPrincipal]::new([Security.Principal.WindowsIdentity]::GetCurrent())
    if ($user.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'Still elevated.' }
    $results = foreach ($app in $apps) {
        try { Test-RegisteredDesktop $app }
        catch { "FAIL | $($app.Label) | Package or GUI check failed ($($_.Exception.GetBaseException().HResult))." }
    }
    $file = Join-Path $PSScriptRoot 'result.txt'
    [IO.File]::WriteAllLines("$file.new", [string[]]$results)
    [IO.File]::Move("$file.new", $file)
    return
}

if ($env:GITHUB_ACTIONS -cne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or
    $env:RUNNER_OS -ne 'Windows' -or $env:GITHUB_EVENT_NAME -ne 'workflow_dispatch' -or
    $PSVersionTable.PSEdition -ne 'Desktop' -or ![Environment]::Is64BitProcess) {
    throw 'This manual check requires a GitHub-hosted Windows runner and Windows PowerShell.'
}
$root = Join-Path $env:LOCALAPPDATA ('volna-apps-' + [Guid]::NewGuid().ToString('N'))
$null = New-Item -ItemType Directory -Path $root
try {
    $test = Join-Path $root 'check.ps1'
    $file = Join-Path $root 'result.txt'
    Copy-Item -LiteralPath $PSCommandPath -Destination $test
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
        if ($timer.Elapsed.TotalSeconds -gt 110) { throw 'No standard user results.' }
        Start-Sleep -Milliseconds 100
    }
    $lines = [IO.File]::ReadAllLines($file)
    $lines | ForEach-Object { Write-Host $_ }
    if ($lines.Count -ne $apps.Count -or ($lines -notmatch '^(PASS|SKIP) \|')) { throw 'Desktop check failed.' }
} finally {
    [IO.Directory]::Delete($root, $true)
}
