# Run on the packaging runner with the signed fixture, then in a separate
# release step without GH_TOKEN on the history returned by publish_manifest.py.
param([switch]$Fixture)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

# Pin the verifier used by installed v1.0.0 clients. Compile only these bytes.
$source = [IO.File]::ReadAllBytes((Join-Path $PSScriptRoot '../desktop/GitHubSignature.cs'))
if ([Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($source)) -ne
    'a9cbfd0995e2f0c6fa5084193d248a64a5204e15289a4d32c32537c70f3713a1') {
    throw 'The v1.0.0 update verifier has changed. Check compatibility before release.'
}
$type = Add-Type -TypeDefinition ([Text.Encoding]::UTF8.GetString($source)) -PassThru |
    Where-Object { $_.FullName -eq 'Volna.GitHubSignature' }
$verify = $type.GetMethod('VerifyHistory', [Reflection.BindingFlags]'Static,NonPublic')
if ($Fixture) {
    $sample = Get-Content -Raw -LiteralPath (Join-Path $PSScriptRoot 'fixtures/manifest-v1.0.0.json') | ConvertFrom-Json
    $proof = [Text.Encoding]::UTF8.GetBytes((ConvertTo-Json -InputObject $sample.history -Depth 10 -Compress))
    $tag = 'v1.0.0'
    $digest = 'a4295ff91f3f7f0bcaa454aee5585a4e2b7e47c76193049b5780329cb9ee6b43'
} else {
    $proof = [IO.File]::ReadAllBytes((Join-Path $env:RUNNER_TEMP 'volna-update-history.json'))
    $tag = $env:GITHUB_REF_NAME
    $digest = $env:MANIFEST
}
if ($tag -cnotmatch '\Av[1-9][0-9]{0,4}(?:\.(?:0|[1-9][0-9]{0,4})){2}\z' -or
    $digest -cnotmatch '\A[0-9a-f]{64}\z') { throw 'Expected a release tag and manifest SHA-256.' }
$verify.Invoke($null, @($proof, "Volna byShadow64/volna update $tag SHA256 $digest"))
Write-Host "The v1.0.0 update verifier accepted the signature for $tag."
