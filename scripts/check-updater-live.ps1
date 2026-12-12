# The live job uses the normal updater without installing or launching a download.
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$exe = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..\dist\Volna.exe')).Path
$assembly = [Reflection.Assembly]::LoadFrom($exe)
$type = $assembly.GetType('Volna.ReleaseFeed', $true)
$ct = [Threading.CancellationToken]::None
$latest = $type.GetMethod('LatestAsync')
Write-Host 'Checking the latest public GitHub release.'
$task = $latest.Invoke($null, @('0.0.0', $ct))
$next = $task.GetAwaiter().GetResult()
if (-not $next) { throw 'No stable release' }
Write-Host "Rechecking v$next and verifying both release assets."
$transfer = $type.GetMethod('DownloadAsync').Invoke($null, @('0.0.0', $next, $ct))
$package = $transfer.GetAwaiter().GetResult()
if ($package.Version -ne $next -or $package.Core.Length -lt 1024 -or $package.Desktop.Length -lt 1024) {
    throw 'Missing verified executable images.'
}
Write-Host 'Checking for an unnecessary reinstall.'
$repeat = $latest.Invoke($null, @($next, $ct))
if ($null -ne $repeat.GetAwaiter().GetResult()) { throw 'Unexpected repeat update.' }
Write-Host "Release feed verified both images for v$next and rejected reinstallation."
