# Inspect the actual command line and IP helper table without starting SSH.
function Test-AiTunnel([Reflection.Assembly]$Assembly) {
    $type = $Assembly.GetType('Volna.AiTunnel', $true)
    $flags = [Reflection.BindingFlags]'Static, NonPublic'
    $valid = $type.GetMethod('Valid')
    $command = $type.GetMethod('Arguments', $flags)
    $listenerOwner = $type.GetMethod('ListenerOwner', $flags)
    $image = $type.GetProperty('Executable', $flags).GetValue($null, $null)
    if ($image -ine (Join-Path ([Environment]::SystemDirectory) 'OpenSSH\ssh.exe')) {
        throw 'OpenSSH must use the absolute Windows system path.'
    }
    $principal = [Security.Principal.WindowsPrincipal]::new([Security.Principal.WindowsIdentity]::GetCurrent())
    if (($principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator) -or
        -not [IO.File]::Exists($image)) -and $type.GetProperty('Available').GetValue($null, $null)) {
        throw 'SSH cannot start elevated or without Windows OpenSSH.'
    }

    $prefix = '-F none -N -T -a -x -o ExitOnForwardFailure=yes -o ServerAliveInterval=20 -o ServerAliveCountMax=3 ' +
        '-o StrictHostKeyChecking=ask -D 127.0.0.1:19087'
    foreach ($server in 'vps-1.example.com', '192.0.2.1', '2001:db8::1', 'localhost', '127.0.0.1', '::1') {
        foreach ($port in 1, 22, 65535) {
            $values = @($server, 'test.user_1-a', $port)
            if (-not $valid.Invoke($null, $values) -or
                $command.Invoke($null, $values) -cne "$prefix -p $port -l test.user_1-a $server") {
                throw 'Unexpected OpenSSH arguments.'
            }
        }
    }

    function Assert-Rejected([object[]]$Values) {
        if ($valid.Invoke($null, $Values)) { throw 'Invalid SSH parameters passed validation.' }
        try {
            $null = $command.Invoke($null, $Values)
        } catch {
            if ($_.Exception.GetBaseException() -is [ArgumentException]) { return }
            throw
        }
        throw 'Command builder accepted invalid SSH parameters.'
    }

    foreach ($bad in $null, '', '-', '-oProxyCommand=bad', 'user@host', 'host name', 'host:22', 'x*',
        'vps|bad', 'vps&bad', 'vps;bad', 'vps" -F test', "vps`n", "vps`t", "a`0b", 'vps/bad', 'vps\bad') {
        Assert-Rejected @($bad, 'user', 22)
        Assert-Rejected @('localhost', $bad, 22)
    }
    foreach ($bad in 'ssh://vps', '::', '[::1]', 'fe80::1%12', '127.1', '0x7f000001', '001.0.0.1',
        '999.999.999.999', '0.0.0.0', 'a..b', 'a-.b', '-a.b', 'a.b-', 'x.', ('a' * 64), ('x.' * 127 + 'x')) {
        Assert-Rejected @($bad, 'user', 22)
    }
    Assert-Rejected @('localhost', ('a' * 65), 22)
    foreach ($port in -1, 0, 65536) { Assert-Rejected @('localhost', 'user', $port) }

    $block = $type.GetMethod('ConsoleEnvironment', $flags).Invoke($null, $null)
    $vars = [Text.Encoding]::Unicode.GetString($block).Split([char]0)
    if ($vars -notcontains 'SSH_ASKPASS_REQUIRE=never' -or
        ($vars -match '^(SSH_ASKPASS|DISPLAY|WAYLAND_DISPLAY)=')) {
        throw 'Unexpected SSH password helper configuration.'
    }

    # Use an OS-assigned port to avoid taking any fixed port on the runner.
    $socket = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, 0)
    try {
        $socket.Start()
        $port = $socket.LocalEndpoint.Port
        if ($listenerOwner.Invoke($null, @($port)) -ne $PID) {
            throw 'The IPv4 loopback listener was attributed to the wrong process.'
        }
    } finally { $socket.Stop() }
    if ($listenerOwner.Invoke($null, @($port)) -eq $PID) {
        throw 'The closed loopback endpoint still appears ready.'
    }
    Write-Host 'OpenSSH validation, console settings and loopback listener ownership passed offline.'
}
