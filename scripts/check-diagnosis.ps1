# Offline tests against the same Result type the WPF window deserializes.
function Test-Diagnosis([Reflection.Assembly]$Assembly) {
    $resultType = $Assembly.GetType('Volna.Result', $true)
    $diagnosis = $Assembly.GetType('Volna.Diagnosis', $true)
    $explain = $diagnosis.GetMethod('Explain', [Reflection.BindingFlags]'Static,NonPublic')

    function New-DiagnosisRows([string]$Spec) {
        $parts = @($Spec -split ' ' | Where-Object { $_ })
        $rows = [Array]::CreateInstance($resultType, $parts.Length)
        for ($i=0; $i -lt $parts.Length; $i++) {
            $kind, $outcome = $parts[$i] -split '/'
            $r = [Activator]::CreateInstance($resultType, $true)
            $r.kind = $kind
            $r.host = 'private.example'
            $r.detail = 'secret-detail'
            $r.attempts = 3
            switch ($outcome) {
                'ok'      { $r.ok = $true; $r.successes = 3 }
                'partial' { $r.ok = $true; $r.successes = 2 }
                'one'     { $r.problem = 'timeout'; $r.successes = 1 }
                default   { $r.problem = $outcome }
            }
            $rows[$i] = $r
        }
        return ,$rows
    }

    function Assert-Diagnosis([string]$Service,[string]$Spec,[string]$Expected,
        [string]$Other='', [bool]$CallIssues=$false) {
        $rows = New-DiagnosisRows $Spec
        $others = New-DiagnosisRows $Other
        foreach ($english in $true,$false) {
            $text = $explain.Invoke($null, @($Service,$rows,$others,$CallIssues,$english))
            if ($Expected -eq '^$') {
                if ($text) { throw "Unexpected advice for $Spec." }
                continue
            }
            if (!$text -or $text.Length -gt 145 -or $text -match 'private|secret-detail' -or
                ($english -and ($text -notmatch $Expected -or $text -match '[\u0400-\u04ff]')) -or
                (!$english -and $text -notmatch '[\u0400-\u04ff]')) {
                throw "Incorrect advice for $Service ($Spec, other=$Other, en=$english): $text"
            }
        }
    }

    # The origin can describe its policy even when other requests fail.
    Assert-Diagnosis claude 'tls/timeout https/region' 'region.*IP' 'https/portal'
    Assert-Diagnosis claude 'https/region tls/timeout' 'region.*IP'
    Assert-Diagnosis youtube 'https/ok image/partial player/challenge' 'browser'
    Assert-Diagnosis discord 'https/ok gateway/tls' 'TLS certificate'
    Assert-Diagnosis chatgpt 'https/ok tls/login' 'sign-in'
    Assert-Diagnosis chatgpt 'https/http_403' 'HTTP 403'
    Assert-Diagnosis chatgpt 'https/http_429' '429.*wait'
    Assert-Diagnosis claude 'https/http_503' '5xx'
    Assert-Diagnosis claude 'https/blocked' 'restriction'
    Assert-Diagnosis claude 'https/proxy_502' 'proxy'
    Assert-Diagnosis claude 'https/proxyAuth' 'HTTPS_PROXY'
    Assert-Diagnosis claude 'https/empty' 'page check'
    Assert-Diagnosis claude 'https/portal' 'Windows'
    Assert-Diagnosis claude 'https/timeout' 'Windows' 'https/portal'

    # Keep an isolated timeout distinct from a network-wide test failure.
    Assert-Diagnosis chatgpt 'https/network' 'another service for comparison'
    Assert-Diagnosis chatgpt 'https/network' 'none of the tested' 'https/timeout'
    Assert-Diagnosis chatgpt 'https/network' 'another service responded' 'https/ok'
    Assert-Diagnosis chatgpt 'https/dns' 'every tested' 'https/dns'
    Assert-Diagnosis chatgpt 'https/dns' 'Test DNS'
    Assert-Diagnosis chatgpt 'https/dns' 'Check only' 'https/ok'
    Assert-Diagnosis chatgpt 'https/ok tls/dns' 'Check only'
    Assert-Diagnosis discord 'https/one' 'some requests' 'https/network'
    Assert-Diagnosis discord 'https/partial' 'recent checks'

    # Gateway, image, player and app TLS evidence are not interchangeable.
    Assert-Diagnosis discord 'https/ok gateway/gateway' 'gateway.*messages'
    Assert-Diagnosis discord 'https/ok image/timeout' 'avatars'
    Assert-Diagnosis youtube 'https/ok image/content' 'thumbnail'
    Assert-Diagnosis youtube 'https/ok player/timeout' 'player.*Play video'
    Assert-Diagnosis chatgpt 'https/ok tls/network' 'app endpoint failed'
    Assert-Diagnosis chatgpt 'https/network tls/ok' 'website check failed'
    Assert-Diagnosis chatgpt 'tls/ok' 'TLS.*sign-in'
    Assert-Diagnosis discord 'https/ok gateway/ok' '^$'
    Assert-Diagnosis discord 'https/ok gateway/ok' 'reported call.*UDP' '' $true
    Assert-Diagnosis youtube 'https/ok player/ok' '^$' '' $true
    Assert-Diagnosis github 'https/ok' 'sign-in'
    Assert-Diagnosis github '' '^$'
    Write-Host 'Bilingual service diagnosis, network context, partial results and call feedback passed.'
}
