# The v1.0.0 metadata and commit 63c05ec4f43dddc4596c91bd3e87c8f26d95ebb7
# are reduced to fields read by ReleaseFeed. The signed payload is unmodified.
# Run this offline against both the candidate and the pinned old installer.
param([Type]$Feed, [object]$Candidate)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$flags = [Reflection.BindingFlags]'Static,NonPublic'
$check = $Feed.GetMethod('CheckPublication', $flags)
$parse = $Feed.GetMethod('ParseRelease', $flags)
$fixture = Get-Content -Raw -LiteralPath (Join-Path $PSScriptRoot 'fixtures/manifest-v1.0.0.json') | ConvertFrom-Json
function Get-JsonBytes($Value) {
    return ,([Text.Encoding]::UTF8.GetBytes((ConvertTo-Json -InputObject $Value -Depth 10 -Compress)))
}
function Assert-ProofRejected([byte[]]$Log, $Offer, [string]$Case) {
    try { $check.Invoke($null, @($Log, $Offer)) }
    catch {
        if ($_.Exception.GetBaseException() -is [IO.InvalidDataException]) { return }
        throw
    }
    throw "Accepted an invalid signed update ($Case)."
}
$release = $parse.Invoke($null, (,(Get-JsonBytes $fixture.release)))
$history = Get-JsonBytes $fixture.history
$check.Invoke($null, @($history, $release))
Assert-ProofRejected $history $Candidate 'old proof for this build'
Assert-ProofRejected ([Text.Encoding]::UTF8.GetBytes('[]')) $release 'missing proof'
$release.tag_name = $Candidate.tag_name
Assert-ProofRejected $history $release 'retagged release'
$release.tag_name = $fixture.release.tag_name
$originalHash = $release.Hashes.digest.Substring(7)
$release.Hashes.digest = $Candidate.Hashes.digest
Assert-ProofRejected $history $release 'changed manifest digest'
# A forged API response might claim to be verified and contain the right
# version and digest. Require the embedded checker to verify the signature.
$proof = $fixture.history[0].commit.verification
$proof.payload = $proof.payload.Replace($release.tag_name, $Candidate.tag_name)
$proof.payload = $proof.payload.Replace($originalHash, $Candidate.Hashes.digest.Substring(7))
Assert-ProofRejected (Get-JsonBytes $fixture.history) $Candidate 'forged signed payload'
Write-Host 'Verified the signed v1.0.0 manifest and rejected replay, missing proof, changed tag, digest and forged payload.'
