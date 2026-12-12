# ASCII source so the checks also run under Windows PowerShell 5.1.
function Test-Traffic([Reflection.Assembly]$Assembly) {
    $method = $Assembly.GetType('Volna.Desktop', $true).GetMethod('TrafficRate',
        [Reflection.BindingFlags]'Static, NonPublic')
    if ($null -eq $method) { throw 'TrafficRate was not found.' }

    function Assert-Traffic([uint64]$OldLink, [uint64]$Link, [uint64]$Before,
        [uint64]$After, [double]$Seconds, [string]$Expected) {
        $actual = $method.Invoke($null, @($OldLink, $Link, $Before, $After, $Seconds))
        if ($actual -cne $Expected) {
            throw "Traffic delta $Before -> $After in $Seconds s on $OldLink -> $Link yielded '$actual', expected '$Expected'."
        }
    }

    $empty = [string][char]0x2014
    $bytes = "$([char]0x411)/$([char]0x441)"
    Assert-Traffic 0 1 0 8192 1 $empty       # First sample
    Assert-Traffic 1 2 0 8192 1 $empty       # Route changed
    Assert-Traffic 0 0 0 0 1 $empty          # No default interface
    Assert-Traffic 1 1 2048 100 1 $empty     # Counter reset
    Assert-Traffic 1 1 0 100 0 $empty
    Assert-Traffic 1 1 0 100 12 $empty       # Sleep or suspension
    Assert-Traffic 1 1 9 9 1 "0 $bytes"
    Assert-Traffic 1 1 20 24 0.5 "8 $bytes"
    Assert-Traffic 1 1 1024 4096 2 "1,5 $([char]0x41A)$bytes"
    Assert-Traffic 1 1 0 1048576 1 "1 $([char]0x41C)$bytes"
    Assert-Traffic 1 1 0 1073741824 1 "1 $([char]0x413)$bytes"
    # Subtract unsigned counters before converting to floating point.
    Assert-Traffic 1 1 9007199254740992 9007199254740993 1 "1 $bytes"
}
