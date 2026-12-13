# The probe serves only a fixed document. Exercise the real loopback socket
# without opening a browser, consuming a user session or reaching YouTube.
function Test-Playback([Reflection.Assembly]$Assembly) {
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
    foreach ($index in 0,1,2) {
        $saved = $fields[$index][44]
        $fields[$index][44] = $saved -bxor 1
        $accepted = $true
        try { $check.Invoke($null,$fields) } catch { $accepted = $false }
        $fields[$index][44] = $saved
        if ($accepted) { throw 'Modified directory accepted.' }
    }
    if ($env:OS -eq 'Windows_NT') {
        $verify = $type.GetMethod('Verify',$flags)
        $envelope = $type.GetMethod('Pack',$flags).Invoke($null,$fields)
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
