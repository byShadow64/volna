# Inspect the actual launch description without opening a browser, creating
# a user profile or connecting to a SOCKS or PAC listener.
function Test-AiBrowser([Reflection.Assembly]$Assembly) {
    $type = $Assembly.GetType('Volna.AiBrowser', $true)
    $flags = [Reflection.BindingFlags]'Static, NonPublic'
    $command = $type.GetMethod('Command', $flags)
    $localRoute = $type.GetMethod('LocalRoute', $flags)
    $directRoute = $type.GetMethod('DirectRoute', $flags)
    $pac = 'http://127.0.0.1:19088/volna.pac'
    if ($type.GetField('Port').GetRawConstantValue() -ne 19087 -or
        $type.GetField('DirectPac').GetRawConstantValue() -cne $pac -or
        $type.GetMethod('Open', [type[]]@([string])).ReturnType -ne [bool] -or
        $type.GetMethod('OpenLocal', [type[]]@([string], [int])).ReturnType -ne [bool] -or
        $type.GetMethod('OpenDirect', [type[]]@([string], [string])).ReturnType -ne [bool]) {
        throw 'Missing AI browser entry point or unexpected endpoint.'
    }
    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    try {
        $principal = [Security.Principal.WindowsPrincipal]::new($identity)
        $standard = $identity.ImpersonationLevel -eq [Security.Principal.TokenImpersonationLevel]::None -and
            !$identity.IsSystem -and !$identity.IsAnonymous -and
            !$principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
        if ($type.GetMethod('StandardUser', $flags).Invoke($null, $null) -ne $standard) {
            throw 'Unexpected effective privileges for an AI browser launch.'
        }
    } finally { $identity.Dispose() }

    $local = 'C:\Users\Test User\AppData\Local'
    $roots = @('C:\Program Files', 'C:\Program Files (x86)')
    $sites = @('chatgpt.com', 'claude.ai', 'gemini.google.com', 'aistudio.google.com', 'www.perplexity.ai')
    $resolver = ' --host-resolver-rules="MAP * ~NOTFOUND , EXCLUDE 127.0.0.1"'
    $cases = @(
        @{ Route = $type.GetField('SshRoute', $flags).GetValue($null); Folder = ''
           Options = '--proxy-server=socks5://127.0.0.1:19087' + $resolver }
        @{ Route = $directRoute.Invoke($null, @($pac)); Folder = 'Direct\'
           Options = '--proxy-pac-url=' + $pac }
    )
    # Even if the port equals a built-in endpoint, never reuse that profile.
    foreach ($port in 1024, 19087, 19088, 65535) {
        $cases += @{ Route = $localRoute.Invoke($null, @($port)); Folder = "Local\$port\"
                     Options = "--proxy-server=socks5://127.0.0.1:$port" + $resolver }
    }
    foreach ($case in $cases) {
        foreach ($edge in $true, $false) {
            $profileName = if ($edge) { 'Edge' } else { 'Chrome' }
            $relative = if ($edge) { 'Microsoft\Edge\Application\msedge.exe' } else { 'Google\Chrome\Application\chrome.exe' }
            foreach ($root in $roots) {
                $image = Join-Path $root $relative
                foreach ($site in $sites) {
                    if ($null -ne $command.Invoke($null, @($site, $false, $root, $local, $edge, $case.Route))) {
                        throw 'Browser launch was allowed with elevated or unknown privileges.'
                    }
                    $start = $command.Invoke($null, @($site, $true, $root, $local, $edge, $case.Route))
                    $expected = '--user-data-dir="' + $local + '\Volna\AI\' + $case.Folder + $profileName + '" ' +
                        $case.Options + ' --disable-quic --force-webrtc-ip-handling-policy=disable_non_proxied_udp' +
                        ' --disable-background-mode --disable-background-networking' +
                        ' --no-first-run --no-default-browser-check --new-window https://' + $site + '/'
                    if (!$start -or $start.UseShellExecute -or $start.FileName -cne $image -or
                        $start.WorkingDirectory -cne [IO.Path]::GetDirectoryName($image) -or $start.Arguments -cne $expected) {
                        throw 'Unexpected AI browser path, working directory or arguments.'
                    }
                }
            }
        }
        foreach ($bad in $null, '', 'CHATGPT.COM', 'chatgpt.com.', 'claude.ai:443', 'https://gemini.google.com/',
            'aistudio.google.com/path', 'perplexity.ai', 'www.perplexity.ai.evil.invalid', 'x@chatgpt.com',
            'chatgpt.com" --proxy-server=direct://', "claude.ai`n") {
            if ($null -ne $command.Invoke($null, @($bad, $true, $roots[0], $local, $true, $case.Route))) {
                throw 'Unexpected host accepted by the AI browser.'
            }
        }
        foreach ($bad in '', '.', '..\Volna', '\\server\share', 'C:\User" --another-switch') {
            if ($null -ne $command.Invoke($null, @($sites[0], $true, $bad, $local, $true, $case.Route)) -or
                $null -ne $command.Invoke($null, @($sites[0], $true, $roots[0], $bad, $true, $case.Route))) {
                throw 'Unsafe browser or profile path accepted.'
            }
        }
    }
    foreach ($bad in -1, 0, 1, 1023, 65536, [int]::MaxValue) {
        if ($null -ne $localRoute.Invoke($null, @($bad))) { throw 'Invalid local SOCKS port accepted.' }
    }
    foreach ($bad in $null, '', 'https://127.0.0.1:19088/volna.pac', 'http://localhost:19088/volna.pac',
        'http://127.0.0.1:19087/volna.pac', 'http://127.0.0.1:19088/Volna.pac',
        'http://127.0.0.1:19088@elsewhere.invalid/volna.pac', "${pac}?query", "${pac}#fragment",
        "$pac --proxy-server=direct://", "$pac`n") {
        if ($null -ne $directRoute.Invoke($null, (,$bad))) { throw 'Unexpected PAC address accepted.' }
    }
    Write-Host 'AI browser commands, isolated SSH, local SOCKS and direct PAC profiles, and privilege checks passed offline.'
}
