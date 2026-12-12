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
    $offered = $feed.GetField('offered', $flags)
    $savedOffer = $offered.GetValue($null)
    try {
        $offered.SetValue($null, $release)
        $key = $feed.GetMethod('OfferKey').Invoke($null, @($version))
        $argument = $Assembly.GetType('Volna.Desktop').GetMethod('ValidWorkerArguments', $flags)
        $nonce = [Guid]::NewGuid().ToString('N')
        if ($key -cnotmatch '^[a-f0-9]{64}$' -or
            !$argument.Invoke($null, (,[string[]]@('--prepare',$key,$nonce))) -or
            $argument.Invoke($null, (,[string[]]@('--prepare',"$key ",$nonce))) -or
            $argument.Invoke($null, (,[string[]]@('--prepare',$key,'extra'))) -or
            $argument.Invoke($null, (,[string[]]@('--update',$key,$nonce))) -or
            $argument.Invoke($null, (,[string[]]@('--prepare',$key,$nonce,'extra'))) -or
            $feed.GetMethod('OfferKey').Invoke($null, @('0.0.0'))) { throw 'Invalid update handoff.' }
        $meta.id = 42
        $meta.url = "$api/42"
        $offered.SetValue($null, (Read-Fixture $meta))
        if ($feed.GetMethod('OfferKey').Invoke($null, @($version)) -ceq $key) {
            throw 'The handoff accepted a different release.'
        }
        $meta.id = $release.id
        $meta.url = $release.url
    } finally { $offered.SetValue($null, $savedOffer) }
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
    # A second click must still refer to the first offer, even when the
    # publisher reuses a tag and identical bytes in a different upload.
    $meta.assets[1].id = 10
    $meta.assets[1].url = "$api/assets/10"
    Assert-FeedRejected 'replaced checksums asset' { $check.Invoke($null, @($release,(Read-Fixture $meta),'0.0.0',$version)) }
    $meta.assets[1].id = 9
    $meta.assets[1].url = "$api/assets/9"
    $meta.id = 11
    $meta.url = "$api/11"
    Assert-FeedRejected 'recreated release' { $check.Invoke($null, @($release,(Read-Fixture $meta),'0.0.0',$version)) }
    $meta.id = 7
    $meta.url = "$api/7"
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
    # A request already in flight can fail after Closing has started.
    # Such an exit must never authorize installing the pending package.
    $confirmed = $Assembly.GetType('Volna.CoreClient', $true).GetMethod('ConfirmedQuit', $flags)
    $reply = [Activator]::CreateInstance($Assembly.GetType('Volna.Reply', $true), $true)
    $reply.quit = $true
    if (!$confirmed.Invoke($null, @($null,$reply,$null)) -or
        $confirmed.Invoke($null, @('lost connection',$null,$null))) {
        throw 'Incorrect shutdown confirmation'
    }
    function Assert-QuitRejected($Problem) {
        try { $null = $confirmed.Invoke($null, @($null,$reply,$Problem)) }
        catch {
            if ($_.Exception.GetBaseException() -is [InvalidOperationException]) { return }
            throw
        }
        throw 'Unconfirmed exit allowed an update'
    }
    Assert-QuitRejected 'exit code 1'
    $reply.error = 'cleanup failed'
    Assert-QuitRejected $null
    $reply.error = $null
    $reply.quit = $false
    Assert-QuitRejected $null
    Write-Host "Release feed and shutdown confirmation verified offline against $name"
}
