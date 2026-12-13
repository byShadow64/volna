# Dot-source in the desktop checks. All fixtures are offline. Only the opt-in
# hosted connectivity job asks the public Cloudflare STUN endpoint for a sample.
function Test-CallCheck([Reflection.Assembly]$Assembly) {
    $type = $Assembly.GetType('Volna.CallCheck', $true)
    $flags = [Reflection.BindingFlags]'Static, NonPublic'
    $public = $type.GetMethod('PublicAddress', $flags)
    $parse = $type.GetMethod('ValidReply', $flags)
    $summary = $type.GetMethod('Summary', $flags)
    $measure = $type.GetMethod('MeasureAsync', $flags)

    foreach ($address in '1.1.1.1','8.8.8.8','2606:4700:4700::1111','2001:4860:4860::8888') {
        if (!$public.Invoke($null,@([Net.IPAddress]::Parse($address)))) { throw 'Public address rejected.' }
    }
    foreach ($address in '0.0.0.0','10.0.0.1','100.64.1.1','127.0.0.1','169.254.1.1','172.31.0.1',
        '192.0.0.1','192.0.2.1','192.31.196.1','192.52.193.1','192.88.99.1','192.168.1.1',
        '192.175.48.1','198.19.1.1','198.51.100.1','203.0.113.1','224.0.0.1','255.255.255.255',
        '::','::1','::ffff:127.0.0.1','::ffff:1.1.1.1','64:ff9b::1','2001:1ff::1','2001:db8::1',
        '2002::1','2620:4f:8000::1','3fff:fff::1','fe80::1','fc00::1','ff00::1','2606:4700::1%12') {
        if ($public.Invoke($null,@([Net.IPAddress]::Parse($address)))) { throw 'Special-use address accepted.' }
    }

    $request = [byte[]](0,1,0,0,33,18,164,66,1,2,3,4,5,6,7,8,9,10,11,12)
    foreach ($family in 1,2) {
        $size = if ($family -eq 1) { 8 } else { 20 }
        # A non-aligned SOFTWARE attribute followed by XOR-MAPPED-ADDRESS.
        $reply = [byte[]]($request + @(128,34,0,1,97,0,0,0,0,32,0,$size,0,$family) + [byte[]]::new($size-2))
        $reply[0] = 1
        $reply[3] = $reply.Length-20
        if (!$parse.Invoke($null, @($request,$reply,$reply.Length))) { throw 'Valid STUN reply rejected.' }
        foreach ($index in 0,1,2,3,4,7,8,19,23,29,30,31,33) {
            $bad = $reply.Clone()
            $bad[$index] = $bad[$index] -bxor 8
            if ($parse.Invoke($null, @($request,$bad,$bad.Length))) { throw "Invalid STUN reply accepted at byte $index." }
        }
        foreach ($count in 0,19,20,21,28,($reply.Length-1),($reply.Length+1)) {
            if ($parse.Invoke($null, @($request,$reply,$count))) { throw 'Truncated STUN reply accepted.' }
        }
        foreach ($count in 20,21,24,28,31,32,33,($reply.Length-1)) {
            $bad = $reply.Clone()
            $bad[3] = $count-20
            if ($parse.Invoke($null, @($request,$bad,$count))) { throw 'Invalid STUN attributes accepted.' }
        }
    }

    # Real ephemeral loopback sockets exercise send/receive, including an
    # unrelated reply that arrived late. No public traffic in this check.
    $peer = [Net.Sockets.UdpClient]::new([Net.IPEndPoint]::new([Net.IPAddress]::Loopback,0))
    $socket = [Net.Sockets.Socket]::new([Net.Sockets.AddressFamily]::InterNetwork,
        [Net.Sockets.SocketType]::Dgram,[Net.Sockets.ProtocolType]::Udp)
    $random = [Security.Cryptography.RandomNumberGenerator]::Create()
    try {
        $peer.Client.ReceiveTimeout = 1500
        $socket.Connect($peer.Client.LocalEndPoint)
        $make = $type.GetMethod('Request',$flags)
        $query = $make.Invoke($null,@($random))
        $other = $make.Invoke($null,@($random))
        if ($query.Length -ne 20 -or ($query[0..7] -join ',') -ne '0,1,0,0,33,18,164,66' -or
            ($query -join ',') -eq ($other -join ',')) { throw 'Incorrect STUN request or repeated ID.' }
        foreach ($packet in $other,$query) {
            $answer = [byte[]]($packet + @(0,32,0,8,0,1,0,1,1,1,1,1))
            $answer[0] = 1
            $answer[3] = 12
            $null = $peer.Send($answer,$answer.Length,$socket.LocalEndPoint)
        }
        $ms = $type.GetMethod('Probe',$flags).Invoke($null,@($socket,$query,[Threading.CancellationToken]::None))
        $received = [byte[]]::new(32)
        if ($ms -lt 1 -or $ms -gt 500 -or $peer.Client.Receive($received) -ne 20 -or
            ($received[0..19] -join ',') -ne ($query -join ',') -or $socket.Available -ne 0) {
            throw 'Unexpected loopback STUN exchange.'
        }
    } finally { $random.Dispose(); $socket.Dispose(); $peer.Dispose() }

    $samples = [int[]](41,0,30,59,25,11,19,20,0,34)
    $en = $summary.Invoke($null, @($samples,$true,$true))
    $ru = $summary.Invoke($null, @($samples,$false,$false))
    if ($en -cne "UDP $([char]183) IPv6 $([char]183) Median 28 ms`nRTT range 48 ms $([char]183) Unanswered 20%" -or
        $ru -cnotmatch 'IPv4.+28 .*\n.+48 .+20%' -or $ru -match 'Median|range|Unanswered') {
        throw 'Incorrect UDP median, range, response rate or locale.'
    }
    $one = $summary.Invoke($null, @([int[]](0,21,0,0,0),$false,$true))
    $none = $summary.Invoke($null, @([int[]]::new(10),$true,$true))
    if ($one -notmatch "Median 21 ms\nRTT range $([char]8212) .+80%" -or $none -notmatch 'inconclusive') {
        throw 'UDP sample size was overstated.'
    }
    $canceled = $measure.Invoke($null,@([Threading.CancellationToken]::new($true),$false))
    if (!$canceled.IsCanceled) { throw 'Already canceled probe did not exit immediately.' }
    Write-Host 'STUN address policy, response validation, UDP statistics and cancellation passed offline.'

    if ($env:VOLNA_TEST_DNS_PING -eq '1') {
        $task = $measure.Invoke($null,@([Threading.CancellationToken]::None,$true))
        if (!$task.Wait(15000)) { throw 'UDP check exceeded its time budget.' }
        $result = $task.GetAwaiter().GetResult()
        if ($result -match '^UDP .+ Median [0-9]+ ms\nRTT range .+ Unanswered [0-9]+%$') {
            Write-Host ('UDP test / Cloudflare OK ' + $result.Replace("`n",' '))
        } elseif ($result -match 'inconclusive|UDP was not tested') {
            Write-Host 'UDP test / Cloudflare UNAVAILABLE No public answer. No Discord call was attempted.'
        } else {
            throw 'Unexpected UDP result.'
        }
    }
}
