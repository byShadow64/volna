# Fixed PowerShell 5.1 script, embedded in Volna. Input is validated DNS names,
# passed as data. The parent holds the write end of a private stdin pipe.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$display = 'Volna temporary DNS'
$prefix = 'github.com/byShadow64/volna/nrpt/'

# Windows can expand ::1 when returning a rule or its effective policy.
# Never collapse a list, a scoped address or an IPv4-mapped address to ::1.
function Get-Server($values) {
    $servers = @($values)
    if ($servers.Count -ne 1) { return '' }
    $address = [string]$servers[0]
    # PowerShell's culture-aware string comparison can ignore invisible characters.
    if ($address -cmatch '^(127[.]0[.]0[.][1234]|::1)\z') { return $address }
    if ($address -cmatch '^(?:0{1,4}:){7}0{0,3}1\z') { return '::1' }
    return ''
}

$loopback = Get-Server $env:VOLNA_NRPT_SERVER

function Test-OwnedNames($values) {
    # All lease versions create both an exact name and its suffix rule.
    # A root, wildcard or unpaired namespace indicates an edited policy.
    $names = @($values)
    if ($names.Count -lt 2 -or $names.Count -gt 512) { return $false }
    $seen = @{}
    foreach ($ns in $names) {
        if ($ns -cnotmatch '^[.]?([a-zA-Z0-9-]+[.])+[a-zA-Z0-9-]+\z' -or
            $seen.ContainsKey($ns)) { return $false }
        $seen[$ns] = $true
    }
    foreach ($ns in $names) {
        $other = if ($ns[0] -eq '.') { $ns.Substring(1) } else { '.' + $ns }
        if (!$seen.ContainsKey($other)) { return $false }
    }
    return $true
}

# v4 binds the lease to its original address and complete set of namespaces.
# Both delimiters are excluded by validation. Case and order are immaterial.
function Get-ZoneHash([string]$server, $values) {
    [string[]]$sorted = @(foreach ($ns in $values) { $ns.ToLowerInvariant() })
    [Array]::Sort($sorted, [StringComparer]::Ordinal)
    $bytes = [Text.Encoding]::ASCII.GetBytes($server + '|' + ($sorted -join ','))
    $sha = [Security.Cryptography.SHA256]::Create()
    try { return [BitConverter]::ToString($sha.ComputeHash($bytes), 0, 8).Replace('-', '').ToLowerInvariant() }
    finally { $sha.Dispose() }
}

function Find-Owned([string]$lease) {
    foreach ($r in Get-DnsClientNrptRule) {
        if ($lease -and ![string]::Equals($r.Comment, $lease, [StringComparison]::Ordinal)) { continue }
        # A v1 lease was only ever valid for .1. New fallback leases record
        # their exact address so a changed rule is never mistaken for ours.
        $digest = ''
        if ($r.Comment -cmatch '^github[.]com/byShadow64/volna/nrpt/v1/[0-9a-f]{32}\z') {
            $expected = '127.0.0.1'
        } elseif ($r.Comment -cmatch '^github[.]com/byShadow64/volna/nrpt/v2/(127[.]0[.]0[.][234])/[0-9a-f]{32}\z') {
            $expected = $Matches[1]
        } elseif ($r.Comment -cmatch '^github[.]com/byShadow64/volna/nrpt/v3/::1/[0-9a-f]{32}\z') {
            $expected = '::1'
        } elseif ($r.Comment -cmatch '^github[.]com/byShadow64/volna/nrpt/v4/(127[.]0[.]0[.][1234]|::1)/[0-9a-f]{16}([0-9a-f]{16})\z') {
            $expected = $Matches[1]
            $digest = $Matches[2]
        } else { continue }
        # A recognized lease with changed metadata is neither safe to
        # delete nor proof that cleanup succeeded. Keep the listener.
        $id = [string]$r.Name
        if ($id.StartsWith('{') -and $id.EndsWith('}')) { $id = $id.Substring(1, $id.Length - 2) }
        if (![string]::Equals($r.DisplayName, $display, [StringComparison]::Ordinal) -or
            $id -cnotmatch '^[a-fA-F0-9]{8}(-[a-fA-F0-9]{4}){3}-[a-fA-F0-9]{12}\z' -or
            !(Test-OwnedNames $r.Namespace) -or
            (Get-Server $r.NameServers) -ne $expected -or
            $r.DirectAccessEnabled -eq $true -or $r.DnsSecEnabled -eq $true) { throw 'Changed rule' }
        if ($digest -and $digest -cne (Get-ZoneHash $expected $r.Namespace)) { throw 'Changed rule' }
        $r
    }
}

function Remove-Owned([string]$lease) {
    $old = @(Find-Owned $lease)
    if ($old.Count -eq 0) { return }
    foreach ($r in $old) { Remove-DnsClientNrptRule -Name $r.Name -Force }
    if (@(Find-Owned $lease).Count -ne 0) { throw 'Rule still present' }
}

function Test-Overlap($rules, $domains) {
    foreach ($r in $rules) {
        foreach ($ns in @($r.Namespace)) {
            # Root, prefix, wildcard and unfamiliar policies are not safe to override.
            if ($ns -notmatch '^[.]?[a-z0-9_-]+([.][a-z0-9_-]+)*$') { return $true }
            $name = $ns.TrimStart('.').ToLowerInvariant()
            foreach ($d in $domains) {
                if ($d -eq $name -or $name.EndsWith('.' + $d) -or $d.EndsWith('.' + $name)) {
                    return $true
                }
            }
        }
    }
    return $false
}

function Test-Effective($names) {
    $seen = @{}
    foreach ($p in Get-DnsClientNrptPolicy -Effective) {
        foreach ($ns in @($p.Namespace)) {
            if ($names -contains $ns) {
                if ((Get-Server $p.NameServers) -ne $loopback) { return $false }
                $seen[$ns] = $true
            }
        }
    }
    return $seen.Count -eq $names.Count
}

$code = 1
$held = $false
$lease = $null
try {
    # This mutex also covers the interval between a parent crash and EOF cleanup.
    $mutex = [Threading.Mutex]::new($false, 'Global\Volna-NRPT-v1')
    try { $held = $mutex.WaitOne(4000) }
    catch [Threading.AbandonedMutexException] { $held = $true }
    if (!$held) { $code = 2; throw 'Busy' }

    if (!$env:VOLNA_NRPT_DOMAINS) {
        Remove-Owned ''
    } else {
        if (!$loopback) { throw 'Invalid DNS endpoint' }
        $domains = $env:VOLNA_NRPT_DOMAINS.Split(',')
        if ((Test-Overlap @(Get-DnsClientNrptRule) $domains) -or
            (Test-Overlap @(Get-DnsClientNrptPolicy -Effective) $domains)) {
            $code = 2
            throw 'Conflicting policy'
        }
        $names = @(foreach ($d in $domains) { $d; '.' + $d })
        # Match the proven v2 comment length (at most 78 ASCII characters).
        # Random lease ID plus a 64-bit checksum against accidental edits.
        $nonce = [Guid]::NewGuid().ToString('N').Substring(16)
        $lease = $prefix + 'v4/' + $loopback + '/' + $nonce + (Get-ZoneHash $loopback $names)
        $null = Add-DnsClientNrptRule -Namespace $names -NameServers $loopback -DisplayName $display -Comment $lease
        if (@(Find-Owned $lease).Count -ne 1) { throw 'Unexpected local rule' }
        # A domain policy can silently supersede locally created rules.
        for ($i = 0; $i -lt 10; $i++) {
            if (Test-Effective $names) { break }
            [Threading.Thread]::Sleep(200)
        }
        if ($i -eq 10) { $code = 3; throw 'Policy not applied' }
        [Console]::Out.WriteLine('VOLNA_READY')
        [Console]::Out.Flush()
        [void][Console]::OpenStandardInput().ReadByte()
    }
    $code = 0
} catch {
    # The caller shows only a fixed diagnostic for the numeric exit code.
} finally {
    if ($lease) {
        try { Remove-Owned $lease } catch { $code = 4 }
    }
    if ($held) { $mutex.ReleaseMutex() }
    if ($mutex) { $mutex.Dispose() }
}
exit $code
