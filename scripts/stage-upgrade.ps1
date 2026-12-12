# A private, deliberately old build for the manual updater tests. Always
# compile into dist with -stage. The release builder and its tag guard stay intact.
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_EVENT_NAME -ne 'workflow_dispatch') { throw 'Expected a manual test run.' }
$build = Join-Path $env:RUNNER_TEMP ("build-{0}.go" -f [Guid]::NewGuid().ToString('N'))
$code = Get-Content -Raw -LiteralPath (Join-Path $PSScriptRoot 'build.go')
$pattern = '(?m)^([ \t]*version[ \t]*=[ \t]*)"[0-9]+\.[0-9]+\.[0-9]+"[ \t]*\r?$'
if ([regex]::Matches($code, $pattern).Count -ne 1) { throw 'Could not identify the version constant.' }
try {
    ($code -replace $pattern, '$1"0.0.1"') | Set-Content -LiteralPath $build -Encoding utf8NoBOM
    $info = [Diagnostics.ProcessStartInfo]::new('go')
    $info.UseShellExecute = $false
    $info.WorkingDirectory = (Get-Location).Path
    foreach ($arg in 'run', $build, '-stage') { $info.ArgumentList.Add($arg) }
    # A dispatch from a version tag is still a test. Only this child builds
    # a synthetic version unrelated to the selected revision's release tag.
    $null = $info.Environment.Remove('GITHUB_REF_TYPE')
    $job = [Diagnostics.Process]::Start($info)
    $job.WaitForExit()
    if ($job.ExitCode -ne 0) { throw 'Could not stage the test build.' }
    $version = [Diagnostics.FileVersionInfo]::GetVersionInfo((Resolve-Path dist/Volna.exe).Path).FileVersion
    if ($version -ne '0.0.1.0') { throw 'Expected test version 0.0.1.' }
} finally {
    Remove-Item -LiteralPath $build -Force -ErrorAction SilentlyContinue
}
