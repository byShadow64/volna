# The probe serves only a fixed document. Exercise the real loopback socket
# without opening a browser, consuming a user session or reaching YouTube.
function Test-PlaybackPrefix([Reflection.Assembly]$Assembly) {
    $method = $Assembly.GetType('Volna.AiBrowser',$true).GetMethod('PlaybackPrefix',[Reflection.BindingFlags]'Static, NonPublic')
    $token = 'abcd' * 8
    $url = "http://127.0.0.1:49152/$token/"
    $pac = "http://127.0.0.1:19088/volna.pac"
    if ($method.Invoke($null,@($url,$null)) -cne "--playback $token 49152 0 " -or
        $method.Invoke($null,@($url,$pac)) -cne "--playback $token 49152 19088 ") {
        throw 'Playback helper did not preserve the requested local route.'
    }
    foreach ($invalid in $url.Replace('49152','65536'),$url.Replace('49152','1000'),
             $url.Replace('127.0.0.1','localhost'),$url.Replace('abcd','ABCD'),($url + [char]10),($url + ' --extra')) {
        if ($method.Invoke($null,@($invalid,$pac))) { throw 'Unexpected playback source accepted.' }
    }
    foreach ($invalid in $pac.Replace('19088','65536'),$pac.Replace('19088','49152'),
             $pac.Replace('127.0.0.1','localhost'),($pac + [char]10),($pac + ' --extra')) {
        if ($method.Invoke($null,@($url,$invalid))) { throw 'Unexpected playback route accepted.' }
    }
}

function Test-Playback([Reflection.Assembly]$Assembly) {
    Test-PlaybackPrefix $Assembly
    $flags = [Reflection.BindingFlags]'Instance,NonPublic'
    $type = $Assembly.GetType('Volna.PlaybackCheck', $true)
    $probe = [Activator]::CreateInstance($type,$flags,$null,@($true),$null)
    $source = [Threading.CancellationTokenSource]::new()
    $source.CancelAfter(15000)
    try {
        $url = [Uri]$type.GetProperty('Url',$flags).GetValue($probe)
        if ($url.Host -ne '127.0.0.1' -or $url.AbsolutePath -cnotmatch '^/[0-9a-f]{32}/$') { throw 'Invalid sample URL.' }
        $authority = $url.Authority
        $origin = "http://$authority"
        $prefix = $url.AbsolutePath
        $task = $type.GetMethod('RunAsync',$flags).Invoke($probe,@($source.Token))
        function Request-Sample([string]$Method,[string]$Path,[string]$Site,[string]$SenderOrigin) {
            $client = [Net.Sockets.TcpClient]::new('127.0.0.1',$url.Port)
            try {
                $client.ReceiveTimeout = 4000
                $stream = $client.GetStream()
                $bytes = [Text.Encoding]::ASCII.GetBytes("$Method $Path HTTP/1.1`r`nHost: $Site`r`nOrigin: $SenderOrigin`r`n`r`n")
                $stream.Write($bytes,0,$bytes.Length)
                return [IO.StreamReader]::new($stream).ReadToEnd()
            } finally { $client.Dispose() }
        }
        foreach ($request in @(
            @('GET','/', $authority,$origin),
            @('GET',$prefix, 'example.org',$origin),
            @('POST',($prefix+'ok'),$authority,'https://other.invalid'),
            @('POST',($prefix+'anything'),$authority,$origin))) {
            if ((Request-Sample @request) -notmatch '^HTTP/1.1 404' -or $task.IsCompleted) { throw 'Unexpected media request accepted.' }
        }
        $page = Request-Sample GET $prefix $authority $origin
        foreach ($required in '200 OK','no-store','Content-Security-Policy:',"frame-ancestors 'none'",'YouTube playback','youtube-nocookie.com') {
            if (!$page.Contains($required)) { throw "Missing $required in sample." }
        }
        if ($page.Contains('__TITLE__') -or $page.Contains('__LANG__')) { throw 'Incomplete localization.' }
        $response = Request-Sample POST ($prefix+'interrupted') $authority $origin
        if (!$response.Contains('204 No Content') -or !$task.Wait(4000) -or $task.Result -cne 'interrupted') {
            throw 'Playback completion was not reported.'
        }
    } finally { $source.Cancel(); $probe.Dispose(); $source.Dispose() }
    $probe = [Activator]::CreateInstance($type,$flags,$null,@($false),$null)
    $source = [Threading.CancellationTokenSource]::new()
    try {
        $task = $type.GetMethod('RunAsync',$flags).Invoke($probe,@($source.Token))
        $source.Cancel()
        $null = [Threading.Tasks.Task]::WaitAny([Threading.Tasks.Task[]]@($task),4000)
        if (!$task.IsCanceled) { throw 'Pending sample did not cancel.' }
    } finally { $probe.Dispose(); $source.Dispose() }
    Write-Host 'Playback loopback isolation, page delivery, result and cancellation passed.'
}

function Test-CatalogSignature([Reflection.Assembly]$Assembly) {
    $type = $Assembly.GetType('Volna.CatalogFeed', $true)
    $flags = [Reflection.BindingFlags]'Static,NonPublic'
    $check = $type.GetMethod('Check',$flags)
    # First published revision (bbfa083102d914fc13bfcd5adbde34981a082807).
    $fields = [object[]]::new(3)
    $fields[0] = [Convert]::FromBase64String('dHJlZSA4NDQzZDdhZTI4NWQ1YTI4YmQxZmFkOTNlMmRiMjY3Zjk3YTcyNDlmCnBhcmVudCBjZGEyNDc5Y2IyZTIyZjVlNjhlZWZjNzc0NGMzZWRlYWRhZTNjMmNkCmF1dGhvciBnaXRodWItYWN0aW9uc1tib3RdIDw0MTg5ODI4MitnaXRodWItYWN0aW9uc1tib3RdQHVzZXJzLm5vcmVwbHkuZ2l0aHViLmNvbT4gMTc5NzE1Njc1NSArMDAwMApjb21taXR0ZXIgR2l0SHViIDxub3JlcGx5QGdpdGh1Yi5jb20+IDE3OTcxNTY3NTUgKzAwMDAKClZvbG5hIGJ5U2hhZG93NjQvdm9sbmEgZGlyZWN0b3J5IHYxIFNIQTI1NiBjZTljOGJhNzNjODE2Y2EwYjUxZDY5MzQzNTgyMDdlYTFmNGI5ZWJmMWNkZjgyN2U4ODI2MDk1Y2Y0MGIwYjRm')
    $fields[1] = [Convert]::FromBase64String('wsFcBAABCAAQBQJrHm+TCRC1aQ7uu5UhlAAAOlQQAD2rPFPv/pazJze0C5Ynmg1hIFoCEeiB6JpiJPhq616B8HlN2ySTYpQ9vcnQFPTNJZvNmezr8UJK+1GiiivN2Kf4sk1E2udIy6Mg6R30HPBDc7+uRGztj7J8LPibbm5Ax6t/qtxa7em0vrL19ObD/Ng9b88C4EvFnh5pnrODF9UOYvI9nNYpUcL6K4phQWHMl/Ejv0mT0qC87O0N4NJ3SUqGcJlPKg45gGwvzwcBJALJxS7b/1aK7/KvNs6MLgL1OORPbEOB6Vq3Dj/NXjcA0lQhDmIXOPLEvIyRSTTyIC2wFqF4xU4Fh4gc+xavc2CBZOOl72D7Ko8SAUNKA0+myV5tpmEiXIqpsZsDAbvuJvUX5OGbiaCnJeRS5s/QFTctMbswKfWLwkHXAZzftIzcaJjk8XzYacCGqYjTa5/SERkUs0KIH6ubb+XPgtlKlJcnEPbtfuQhTspqT22/1R0+y5B+3HauHEtrN8LOaac07tGgTxtwcXiWnu+aUnPbNXjQUeB5dfd1spPOMkP7pP6VBS5ur9yjbASGwwhakRX90kb3WOnCE4Tt3HhL8t8CchEt6Btbd1dZve+Of4vesUutCcsDb6eaSJv7n8M+j983qzNT7plgyRoe9NlsIcp+njpqM3VXRT3QLjlPNvnnuSk0hU+BFextZMk5Y7/x4fdWxNly')
    $fields[2] = [Convert]::FromBase64String('dm9sbmEtZGlyZWN0b3J5LXYxCTEKQmVoYW5jZQl3d3cuYmVoYW5jZS5uZXQJ0LHQuNGF0LDQvdGBCkNhbnZhCXd3dy5jYW52YS5jb20J0LrQsNC90LLQsApEZWVwU2VlawljaGF0LmRlZXBzZWVrLmNvbQlkZWVwIHNlZWt80LTQuNC/0YHQuNC6CkRyb3Bib3gJd3d3LmRyb3Bib3guY29tCdC00YDQvtC/0LHQvtC60YEKRmlnbWEJd3d3LmZpZ21hLmNvbQnRhNC40LPQvNCwCkh1Z2dpbmcgRmFjZQlodWdnaW5nZmFjZS5jbwlodWdnaW5nZmFjZXzRhdCw0LPQs9C40L3QsyDRhNC10LnRgQpLYWdnbGUJd3d3LmthZ2dsZS5jb20J0LrQsNCz0LPQuwpMZSBDaGF0CWNoYXQubWlzdHJhbC5haQltaXN0cmFsfG1pc3RyYWwgYWl80LzQuNGB0YLRgNCw0LvRjApNZWRpdW0JbWVkaXVtLmNvbQnQvNC10LTQuNGD0LwKTm90aW9uCXd3dy5ub3Rpb24uY29tCdC90L7Rg9GI0LXQvQpQYXRyZW9uCXd3dy5wYXRyZW9uLmNvbQnQv9Cw0YLRgNC10L7QvQpQaW50ZXJlc3QJd3d3LnBpbnRlcmVzdC5jb20J0L/QuNC90YLQtdGA0LXRgdGCClF3ZW4JY2hhdC5xd2VuLmFpCdC60LLQtdC9ClJlZGRpdAl3d3cucmVkZGl0LmNvbQnRgNC10LTQtNC40YIKU2xhY2sJYXBwLnNsYWNrLmNvbQnRgdC70LDQugpTcG90aWZ5CW9wZW4uc3BvdGlmeS5jb20J0YHQv9C+0YLQuNGE0LDQuQpTdGFjayBPdmVyZmxvdwlzdGFja292ZXJmbG93LmNvbQlzdGFja292ZXJmbG93fNGB0YLQtdC6INC+0LLQtdGA0YTQu9C+0YMKVHdpdGNoCXd3dy50d2l0Y2gudHYJ0YLQstC40YcKVmltZW8JdmltZW8uY29tCdCy0LjQvNC10L4KV2lraXBlZGlhCXd3dy53aWtpcGVkaWEub3JnCdCy0LjQutC40L/QtdC00LjRjwo=')
    $check.Invoke($null,$fields)
    # Exercise the actual commits API schema with a known signed fixture.
    # A valid catalog signature cannot authorize an executable update.
    $history = $Assembly.GetType('Volna.GitHubSignature',$true).GetMethod('VerifyHistory',$flags)
    $message = 'Volna byShadow64/volna directory v1 SHA256 ce9c8ba73c816ca0b51d6934358207ea1f4b9ebf1cdf827e8826095cf40b0b4f'
    $armor = [Convert]::ToBase64String($fields[1])
    $proof = @{ verified=$true; reason='valid'; payload=[Text.Encoding]::UTF8.GetString($fields[0])
        signature="-----BEGIN PGP SIGNATURE-----`n`n$armor`n=MJKq`n-----END PGP SIGNATURE-----`n" }
    $entry = @{ author=@{id=41898282}; commit=@{verification=$proof} }
    function Convert-History {
        return ,([Text.Encoding]::UTF8.GetBytes((ConvertTo-Json -InputObject @($entry) -Depth 6 -Compress)))
    }
    $valid = Convert-History
    $history.Invoke($null,@($valid,$message))
    foreach ($case in 'purpose','author','trust','signed text','packet') {
        $expected = $message
        $log = $valid
        switch ($case) {
            'purpose' { $expected = $message.Replace('directory v1','update v1.0.0') }
            'author' { $entry.author.id=1; $log=Convert-History; $entry.author.id=41898282 }
            'trust' { $proof.verified=$false; $log=Convert-History; $proof.verified=$true }
            'signed text' {
                $expected = $message.Replace('directory v1','update v1.0.0')
                $old=$proof.payload; $proof.payload=$old.Replace($message,$expected)
                $log=Convert-History; $proof.payload=$old
            }
            'packet' {
                $old=$proof.signature; $proof.signature=$old.Replace($armor,'A'+$armor.Substring(1))
                $log=Convert-History; $proof.signature=$old
            }
        }
        $accepted=$true
        try { $history.Invoke($null,@($log,$expected)) } catch {
            if ($_.Exception.GetBaseException() -isnot [IO.InvalidDataException]) { throw }
            $accepted=$false
        }
        if ($accepted) { throw "Invalid release authorization accepted ($case)." }
    }
    Write-Host 'Signed commit history, actor, purpose and digest isolation passed.'
    foreach ($index in 0,1,2) {
        $saved = $fields[$index][44]
        $fields[$index][44] = $saved -bxor 1
        $accepted = $true
        try { $check.Invoke($null,$fields) } catch { $accepted = $false }
        $fields[$index][44] = $saved
        if ($accepted) { throw 'Modified directory accepted.' }
    }
    $record = $type.GetMethod('Pack',$flags).Invoke($null,$fields)
    Test-CatalogTransport $type $record $fields
    if ($env:OS -eq 'Windows_NT') {
        $verify = $type.GetMethod('Verify',$flags)
        $envelope = $type.GetMethod('Protect',$flags).Invoke($null,(,$record))
        $restored = $verify.Invoke($null,(,$envelope))
        if ([Convert]::ToBase64String($restored) -cne [Convert]::ToBase64String($fields[2])) { throw 'Invalid cache round trip.' }
        $envelope[30] = $envelope[30] -bxor 1
        $accepted = $true
        try { $verify.Invoke($null,(,$envelope)) } catch { $accepted=$false }
        if ($accepted) { throw 'Modified cache accepted.' }
        if ($env:VOLNA_TEST_DNS_PING -eq '1') {
            $operation = $type.GetMethod('DownloadAsync',$flags).Invoke($null,@([Threading.CancellationToken]::None))
            $downloaded = $operation.GetAwaiter().GetResult()
            $current = $verify.Invoke($null,(,$downloaded))
            if (![Text.Encoding]::UTF8.GetString($current).StartsWith("volna-directory-v1`t")) { throw 'Invalid data from directory workflow.' }
            Write-Host 'Verified the online directory from the official GitHub repository.'
        }
    }
    Write-Host 'Signed directory integrity and tamper rejection passed.'
}

# Exercise the packaged downloader without public network calls. The handler
# permits only the three fixed paths and returns the signed fixture above.
function Test-CatalogTransport([Type]$Type, [byte[]]$Response, [object[]]$Fields) {
    if (!('VolnaCatalogTransport' -as [Type])) {
        $refs = @{}
        if ($PSVersionTable.PSEdition -eq 'Desktop') {
            $refs.ReferencedAssemblies = @('System.dll','System.Net.Http.dll')
        }
        Add-Type @refs -TypeDefinition @'
using System;
using System.Net;
using System.Net.Http;
using System.Threading;
using System.Threading.Tasks;
public sealed class VolnaCatalogTransport : HttpMessageHandler {
    public byte[] Raw, Metadata, Data;
    public int Calls, Status, ApiStatus;
    protected override Task<HttpResponseMessage> SendAsync(HttpRequestMessage req, CancellationToken token) {
        const string api = "https://api.github.com/repos/byShadow64/volna/";
        string url = req.RequestUri.AbsoluteUri;
        int code = 200;
        byte[] body;
        ++Calls;
        if (req.Method != HttpMethod.Get) throw new InvalidOperationException();
        if (Calls == 1 && url == "https://raw.githubusercontent.com/byShadow64/volna/refs/heads/catalog-feed-v1/catalog/response.bin") {
            if (Status == 0) throw new HttpRequestException("private details");
            code = Status;
            body = Raw;
        } else if (Calls == 2 && url == api + "commits/catalog-v1") {
            code = ApiStatus;
            body = Metadata;
        } else if (Calls == 3 && url == api + "contents/catalog/verified.tsv?ref=bbfa083102d914fc13bfcd5adbde34981a082807") {
            body = Data;
        } else throw new InvalidOperationException("Unexpected catalog request.");
        var response = new HttpResponseMessage((HttpStatusCode)code);
        response.Content = new ByteArrayContent(body);
        response.Headers.TryAddWithoutValidation("X-RateLimit-Remaining", "0");
        response.Headers.TryAddWithoutValidation("Retry-After", "private details");
        return Task.FromResult(response);
    }
}
'@
    }
    $fetch = $Type.GetMethod('FetchAsync',[Reflection.BindingFlags]'Static,NonPublic')
    $proof = @{
        verified = $true; reason = 'valid'; payload = [Text.Encoding]::UTF8.GetString($Fields[0])
        signature = @('-----BEGIN PGP SIGNATURE-----','',[Convert]::ToBase64String($Fields[1]),'=MJKq','-----END PGP SIGNATURE-----') -join [char]10
    }
    $record = @{ sha = 'bbfa083102d914fc13bfcd5adbde34981a082807'; author = @{ id = 41898282 }; commit = @{ verification = $proof } }
    $sha = [Security.Cryptography.SHA256]::Create()
    try { $digest = [BitConverter]::ToString($sha.ComputeHash($Response)).Replace('-','') }
    finally { $sha.Dispose() }
    if ($digest -ne '4FDC1550987B67E65E241BC3B165C407529D4DD94942B3724363FB0A97C40C52') { throw 'Unexpected directory encoding.' }
    foreach ($case in 'direct','network','missing','redirect','long','short','corrupt','api-tamper','unauthorized','rate','cancel') {
        $handler = [VolnaCatalogTransport]::new()
        $handler.Raw = $Response.Clone()
        $handler.Data = $Fields[2].Clone()
        $handler.Status = 200
        $handler.ApiStatus = 200
        $record.author.id = 41898282
        $expected = 1
        switch ($case) {
            'network' { $handler.Status = 0; $expected = 3 }
            'missing' { $handler.Status = 404; $expected = 3 }
            'redirect' { $handler.Status = 302 }
            'long' { $handler.Raw = [byte[]]::new(13860) }
            'short' { $handler.Raw = [byte[]]::new(3) }
            'corrupt' { $handler.Raw[505] = $handler.Raw[505] -bxor 1 }
            'api-tamper' { $handler.Status = 503; $handler.Data[43] = 0; $expected = 3 }
            'unauthorized' { $handler.Status = 404; $record.author.id = 42; $expected = 2 }
            'rate' { $handler.Status = 502; $handler.ApiStatus = 403; $expected = 2 }
            'cancel' { $expected = 0 }
        }
        $handler.Metadata = [Text.Encoding]::UTF8.GetBytes((ConvertTo-Json $record -Compress -Depth 8))
        $client = [Net.Http.HttpClient]::new($handler)
        $failure = $null
        try {
            $token = [Threading.CancellationToken]::new($case -eq 'cancel')
            $task = $fetch.Invoke($null,@($client,$token))
            $actual = $task.GetAwaiter().GetResult()
        } catch { $failure = $_.Exception.GetBaseException() }
        finally { $client.Dispose() }
        if ($handler.Calls -ne $expected) { throw "Catalog $case called $($handler.Calls) endpoints instead of $expected." }
        if ($case -in 'direct','network','missing') {
            if ($failure) { throw $failure }
            if ([Convert]::ToBase64String($actual) -cne [Convert]::ToBase64String($Response)) { throw "Invalid response for $case." }
        } elseif (!$failure) { throw "Unsafe catalog response accepted for $case." }
        elseif ($case -eq 'rate' -and $failure.Message -cne 'Catalog feed HTTP 502 X-RateLimit-Remaining=0, Catalog commit HTTP 403 X-RateLimit-Remaining=0') {
            throw "Incorrect HTTP diagnostics for $case."
        }
    }
    Write-Host 'Catalog delivery, authenticated API fallback, cancellation and invalid response rejection passed.'
}
