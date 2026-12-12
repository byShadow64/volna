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

function Find-Owned([string]$lease) {
    foreach ($r in Get-DnsClientNrptRule) {
        if ($r.DisplayName -cne $display -or ($lease -and $r.Comment -cne $lease)) { continue }
        # A v1 lease was only ever valid for .1. New fallback leases record
        # their exact address so a changed rule is never mistaken for ours.
        if ($r.Comment -cmatch '^github[.]com/byShadow64/volna/nrpt/v1/[0-9a-f]{32}\z') {
            $expected = '127.0.0.1'
        } elseif ($r.Comment -cmatch '^github[.]com/byShadow64/volna/nrpt/v2/(127[.]0[.]0[.][234])/[0-9a-f]{32}\z') {
            $expected = $Matches[1]
        } elseif ($r.Comment -cmatch '^github[.]com/byShadow64/volna/nrpt/v3/::1/[0-9a-f]{32}\z') {
            $expected = '::1'
        } else { continue }
        # Do not delete a rule which someone has since repurposed.
        if ($r.Name -notmatch '^[{]?[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}[}]?$' -or
            (Get-Server $r.NameServers) -ne $expected -or
            $r.DirectAccessEnabled -eq $true -or $r.DnsSecEnabled -eq $true) { throw 'Changed rule' }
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
        $tag = if ($loopback -eq '127.0.0.1') { 'v1/' }
               elseif ($loopback -eq '::1') { 'v3/::1/' }
               else { 'v2/' + $loopback + '/' }
        $lease = $prefix + $tag + [Guid]::NewGuid().ToString('N')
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
