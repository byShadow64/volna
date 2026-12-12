# Dot-source this script after unpacking a release beside the ZIP and SHA256SUMS.txt.
# All metadata is synthetic. No network requests or executable launches are made.
function Test-ReleaseFeed([Reflection.Assembly]$Assembly) {
    $root = [IO.Path]::GetDirectoryName($Assembly.Location)
    $version = $Assembly.GetType('Volna.BuildInfo', $true).GetField('Version').GetRawConstantValue()
    $feed = $Assembly.GetType('Volna.ReleaseFeed', $true)
    $flags = [Reflection.BindingFlags]'Static,NonPublic'
    $newer = $feed.GetMethod('Newer', $flags)
    $parse = $feed.GetMethod('ParseRelease', $flags)
    $check = $feed.GetMethod('CheckOffer', $flags)
    $verify = $feed.GetMethod('Verify', $flags)
    $redirect = $feed.GetMethod('IsAssetRedirect', $flags)
    $token = [Threading.CancellationToken]::None

    function Assert-FeedRejected([string]$Case, [scriptblock]$Action) {
        try { $null = & $Action }
        catch {
            if ($_.Exception.GetBaseException() -is [IO.InvalidDataException]) { return }
            throw
        }
        throw "Updater accepted invalid $Case"
    }
    function Get-BytesHash([byte[]]$Bytes) {
        $sha = [Security.Cryptography.SHA256]::Create()
        try { return [BitConverter]::ToString($sha.ComputeHash($Bytes)).Replace('-', '').ToLowerInvariant() }
        finally { $sha.Dispose() }
    }
    function Read-Fixture([hashtable]$Metadata) {
        $json = ConvertTo-Json -InputObject $Metadata -Compress -Depth 8
        $data = [Text.Encoding]::UTF8.GetBytes($json)
        return $parse.Invoke($null, (,$data))
    }

    if (!$newer.Invoke($null, @('0.2.9','0.2.10')) -or $newer.Invoke($null, @('1.0.0','0.9.9')) -or
        $newer.Invoke($null, @($version,$version))) { throw 'Incorrect release ordering' }
    foreach ($bad in '1.0.0-rc','10.00.1','2.1','1.2.3.4','v1.2.3') {
        Assert-FeedRejected "version $bad" { $newer.Invoke($null, @('0.0.1',$bad)) }
    }
    $cdn = 'release-assets.githubusercontent.com'
    $path = '/github-production-release-asset/1/asset'
    if (!$redirect.Invoke($null, @([uri]"https://$cdn$path")) -or
        $redirect.Invoke($null, @([uri]"http://$cdn$path")) -or
        $redirect.Invoke($null, @([uri]"https://$cdn.example.org$path")) -or
        $redirect.Invoke($null, @([uri]"https://user@$cdn$path"))) { throw 'Incorrect CDN policy' }

    $name = "Volna-$version-windows-amd64.zip"
    $archive = [IO.File]::ReadAllBytes((Join-Path $root $name))
    $sums = [IO.File]::ReadAllBytes((Join-Path $root 'SHA256SUMS.txt'))
    $api = 'https://api.github.com/repos/byShadow64/volna/releases'
    $web = 'https://github.com/byShadow64/volna/releases'
    $bot = @{ login = 'github-actions[bot]'; id = 41898282; type = 'Bot' }
    $meta = @{
        id = 7; url = "$api/7"; html_url = "$web/tag/v$version"; tag_name = "v$version"
        author = $bot; draft = $false; prerelease = $false
        assets = @(
            @{ id = 8; name = $name; uploader = $bot; state = 'uploaded'; url = "$api/assets/8"
               browser_download_url = "$web/download/v$version/$name"
               size = $archive.Length; digest = 'sha256:' + (Get-BytesHash $archive) }
            @{ id = 9; name = 'SHA256SUMS.txt'; uploader = $bot; state = 'uploaded'; url = "$api/assets/9"
               browser_download_url = "$web/download/v$version/SHA256SUMS.txt"
               size = $sums.Length; digest = 'sha256:' + (Get-BytesHash $sums) }
        )
    }

    $release = Read-Fixture $meta
    $check.Invoke($null, @($release,(Read-Fixture $meta),'0.0.0',$version))
    $payload = $verify.Invoke($null, @($release,$sums,$archive,$token))
    $desktopHash = (Get-FileHash -LiteralPath (Join-Path $root 'Volna.exe') -Algorithm SHA256).Hash
    $coreHash = (Get-FileHash -LiteralPath (Join-Path $root 'app/Volna.Core.exe') -Algorithm SHA256).Hash
    if ($payload.Version -ne $version -or (Get-BytesHash $payload.Desktop) -ne $desktopHash -or
        (Get-BytesHash $payload.Core) -ne $coreHash) { throw 'Incorrect extracted update' }

    foreach ($field in 'draft','prerelease') {
        $meta[$field] = $true
        Assert-FeedRejected $field { Read-Fixture $meta }
        $meta[$field] = $false
    }
    $meta.author = @{ login = 'other'; id = 1; type = 'User' }
    Assert-FeedRejected 'author' { Read-Fixture $meta }
    $meta.author = $bot
    $meta.assets[0].browser_download_url = "https://example.org/$name"
    Assert-FeedRejected 'download URL' { Read-Fixture $meta }
    $meta.assets[0].browser_download_url = "$web/download/v$version/$name"
    $meta.assets[0].digest = 'sha256:' + ('0' * 64)
    Assert-FeedRejected 'replaced release' { $check.Invoke($null, @($release,(Read-Fixture $meta),'0.0.0',$version)) }
    $meta.assets[0].digest = 'sha256:' + (Get-BytesHash $archive)
    Assert-FeedRejected 'different version' { $check.Invoke($null, @($release,$release,'0.0.0','0.0.0')) }

    $archive[0] = $archive[0] -bxor 1
    Assert-FeedRejected 'archive digest' { $verify.Invoke($null, @($release,$sums,$archive,$token)) }
    $archive[0] = $archive[0] -bxor 1
    foreach ($hash in $desktopHash,$coreHash,(Get-BytesHash $archive)) {
        $badText = [Text.Encoding]::UTF8.GetString($sums).Replace($hash.ToLowerInvariant(), ('0' * 64))
        $badSums = [Text.Encoding]::UTF8.GetBytes($badText)
        Assert-FeedRejected 'checksums digest' { $verify.Invoke($null, @($release,$badSums,$archive,$token)) }
        # Even with matching API digests the individual file hashes must match.
        $meta.assets[1].digest = 'sha256:' + (Get-BytesHash $badSums)
        $altered = Read-Fixture $meta
        Assert-FeedRejected 'manifest hash' { $verify.Invoke($null, @($altered,$badSums,$archive,$token)) }
    }
    Write-Host "Release feed verified offline against $name"
}
