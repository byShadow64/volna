# This fixture uses no network, disk history or user data.
function Test-Impact {
    $flags = [Reflection.BindingFlags]'NonPublic, Instance'
    $interval = $type.GetMethod('HealthInterval',[Reflection.BindingFlags]'NonPublic, Static')
    if ($interval.Invoke($null,@($false,0,$false)) -ne 300 -or $interval.Invoke($null,@($false,0,$true)) -ne 30 -or
        $interval.Invoke($null,@($true,0,$true)) -ne 15 -or $interval.Invoke($null,@($false,2,$false)) -ne 15) {
        throw 'A risk hint overrode a failure or did not accelerate the next check.'
    }
    $timer = $type.GetField('timer', $flags).GetValue($desktop)
    $generation = $type.GetField('generation', $flags)
    $render = $type.GetMethod('Render', $flags)
    $finish = $type.GetMethod('FinishInsight', $flags)
    $clear = $type.GetMethod('ClearInsights', $flags)
    $dark = $type.GetField('dark', $flags)
    $wasDark = $dark.GetValue($desktop)
    $width, $height = $window.Width, $window.Height
    $json = [System.Web.Script.Serialization.JavaScriptSerializer]::new()
    $fixture = @'
{"autoManaged":true,"memoryNetworks":3,"memoryChoices":5,"reserves":{"youtube":"reverse","ai-claude":"direct"},
"risk":{"kind":"latency","service":"youtube","baselineMs":91,"recentMs":189,"samples":3},
"impact":{"total":19,"before":14,"after":17,"matched":14,"beforeMs":152,"afterMs":91,"restored":3,"lost":0,"dnsChanged":true,"routesChanged":true,"elapsedMs":32543}}
'@
    foreach ($english in $true, $false) {
        Set-UiLanguage $english
        $timer.Stop()
        $generation.SetValue($desktop, [int]($generation.GetValue($desktop) + 1))
        $old = @{}
        foreach ($name in 'state','lastCheck','checkedAt','networkChanged','observationVersion','observationCancelled','error','managedChoice','checkingHealth','repairing') {
            $old[$name] = $type.GetField($name, $flags).GetValue($desktop)
        }
        try {
            $window.Width = if ($english) { 790 } else { 1080 }
            $window.Height = 800
            if ($dark.GetValue($desktop) -ne $english) { Invoke-UiButton 'Theme' }
            $sample = $json.Deserialize($fixture, $old.state.GetType())
            foreach ($key in 'Native','System','Initial','categories','version','engine','supported','ready') {
                $sample.$key = $old.state.$key
            }
            $sample.autoServices = $type.GetMethod('Selected',$flags).Invoke($desktop,$null)
            $sample.autoScope = if ($type.GetField('browser',$flags).GetValue($desktop)) { 'browser' } else { 'windows' }
            $type.GetField('managedChoice',$flags).SetValue($desktop,(Get-UiElement 'Profile').SelectedItem.id)
            $type.GetField('state',$flags).SetValue($desktop,$sample)
            $type.GetField('lastCheck',$flags).SetValue($desktop,$null)
            $type.GetField('error',$flags).SetValue($desktop,$null)
            $type.GetField('networkChanged',$flags).SetValue($desktop,$false)
            $type.GetField('observationVersion',$flags).SetValue($desktop,$type.GetField('addressVersion',$flags).GetValue($desktop))
            $type.GetField('observationCancelled',$flags).SetValue($desktop,$true)
            $finish.Invoke($desktop,@('tune'))
            $type.GetField('observationCancelled',$flags).SetValue($desktop,$false)
            $sample.quickCheck = $true
            $finish.Invoke($desktop,@('tune'))
            $render.Invoke($desktop,$null)
            $picker = Get-UiElement 'ImpactHistory'
            if ($picker.Items.Count) { throw 'A cancelled or quick check was credited as an improvement.' }
            if ($type.GetField('firstFailureAt',$flags)) {
                # Only a complete, paired DNS repair may enter history through
                # a quick result. A plain keep-alive or missing report may not.
                $repairing = $type.GetField('repairing',$flags)
                $repairing.SetValue($desktop,$true)
                $sample.impact.repair = $true
                $sample.impact.routesChanged = $false
                $finish.Invoke($desktop,@('tune'))
                $renderInsights = $type.GetMethod('RenderInsights',$flags)
                $renderInsights.Invoke($desktop,$null)
                if ($picker.Items.Count) { throw 'Missing DNS confirmation was credited.' }
                $report = '{"profile":"direct","total":1,"passed":1,"results":[{"service":"youtube","host":"www.youtube.com","ok":true,"attempts":3,"successes":3}]}'
                $type.GetField('lastCheck',$flags).SetValue($desktop,$json.Deserialize($report,$type.Assembly.GetType('Volna.Report',$true)))
                $finish.Invoke($desktop,@('tune'))
                $renderInsights.Invoke($desktop,$null)
                if ($picker.Items.Count -ne 1 -or (Get-UiElement 'ImpactDetails').Text -notmatch '^DNS ' -or
                    (Get-UiElement 'ImpactRecovered').Text -ne '3') { throw 'Confirmed DNS-only repair is missing.' }
                $repairing.SetValue($desktop,$false)
                $type.GetField('lastCheck',$flags).SetValue($desktop,$null)
                $clear.Invoke($desktop,$null)
                $sample.impact.repair = $false
                $sample.impact.routesChanged = $true
            }
            $sample.quickCheck = $false
            $firstImpact = $sample.impact
            $firstImpact.matched = 0
            1..8 | ForEach-Object { $finish.Invoke($desktop,@('tune')) }
            $sample.impact = ($json.Deserialize($fixture, $old.state.GetType())).impact
            $finish.Invoke($desktop,@('tune'))
            $finish.Invoke($desktop,@('check'))
            $render.Invoke($desktop,$null)
            Invoke-UiButton 'OverviewTab'
            if ((Get-UiElement 'AutoRepair').IsChecked -and (Get-UiElement 'HomeRisk').Text -notmatch 'YouTube.*91.*189') {
                throw 'Active connection does not show the latency trend.'
            }
            Invoke-UiButton 'HomeResults'
            if ($picker.Items.Count -ne 8 -or !$picker.IsVisible -or (Get-UiElement 'ImpactPassed').Text -notmatch '14.*17 / 19' -or
                (Get-UiElement 'ImpactLatency').Text -notmatch '152.*91' -or (Get-UiElement 'ImpactRecovered').Text -ne '3' -or
                (Get-UiElement 'MemorySummary').Text -notmatch '3.*5' -or (Get-UiElement 'InsightStandby').Text -notmatch 'Claude.*YouTube' -or
                (Get-UiElement 'Scroll').ScrollableWidth -gt 1) { throw 'Incomplete or overflowing auto-tune results.' }
            $details = (Get-UiElement 'ImpactDetails').Text
            if (($english -and $details -notmatch 'Still unavailable  2') -or (!$english -and $details -notmatch '[\u0400-\u04ff]  2')) {
                throw 'Wrong language or count in results.'
            }
            if ($english) { Save-UiView 'impact-en' } else { Save-UiView 'impact' }
            $picker.SelectedIndex = 7
            if ((Get-UiElement 'ImpactLatency').Text -match '[0-9]') { throw 'Unmatched endpoints inferred a latency difference.' }
            $sample.risk.kind = 'misses'
            $sample.risk.misses = 2
            $sample.risk.samples = 5
            $render.Invoke($desktop,$null)
            if ((Get-UiElement 'AutoRepair').IsChecked -and (Get-UiElement 'InsightRisk').Text -notmatch '2.*5') {
                throw 'Intermittent failures are missing.'
            }
            if ($type.GetField('riskVersion',$flags)) {
                # Simulate the invalidation done by SyncNetwork. A new health
                # observation may restore the risk banner only, never the old
                # standby, comparison history or network memory confirmation.
                $clear.Invoke($desktop,$null)
                $sample.memoryHit = $true
                $checking = $type.GetField('checkingHealth',$flags)
                $renderInsights = $type.GetMethod('RenderInsights',$flags)
                $checking.SetValue($desktop,$true)
                $finish.Invoke($desktop,@('check'))
                $renderInsights.Invoke($desktop,$null)
                if ((Get-UiElement 'HomeRisk').Text) { throw 'A missing report revived a stale risk.' }
                $report = '{"profile":"direct","total":1,"passed":0,"results":[{"service":"youtube","host":"www.youtube.com","problem":"timeout"}]}'
                $type.GetField('lastCheck',$flags).SetValue($desktop,$json.Deserialize($report,$type.Assembly.GetType('Volna.Report',$true)))
                $checking.SetValue($desktop,$false)
                $finish.Invoke($desktop,@('check'))
                $renderInsights.Invoke($desktop,$null)
                if ((Get-UiElement 'HomeRisk').Text) { throw 'A manual check revived a stale risk.' }
                $checking.SetValue($desktop,$true)
                $finish.Invoke($desktop,@('check'))
                $checking.SetValue($desktop,$false)
                $renderInsights.Invoke($desktop,$null)
                if ((Get-UiElement 'AutoRepair').IsChecked -and ((Get-UiElement 'InsightRisk').Text -notmatch '2.*5' -or
                    (Get-UiElement 'HomeRisk').Text -notmatch '2.*5')) { throw 'Fresh health risk hidden after handover.' }
                if ($picker.Items.Count -or (Get-UiElement 'InsightStandby').Text -or (Get-UiElement 'InsightMemory').Text) {
                    throw 'A health check revived previous network results.'
                }
                $type.GetField('lastCheck',$flags).SetValue($desktop,$null)
            }
            $finish.Invoke($desktop,@('forget-networks'))
            $render.Invoke($desktop,$null)
            if ($picker.Items.Count -or (Get-UiElement 'InsightCard').IsVisible) { throw 'Stale comparisons survived Clear.' }
        }
        finally {
            $clear.Invoke($desktop,$null)
            foreach ($name in $old.Keys) { $type.GetField($name,$flags).SetValue($desktop,$old[$name]) }
            $window.Width, $window.Height = $width, $height
            if ($dark.GetValue($desktop) -ne $wasDark) { Invoke-UiButton 'Theme' }
            Invoke-UiButton 'OverviewTab'
            $timer.Start()
        }
    }
    Write-Host 'Auto-tune results, scheduling, standby, bounded history, localization and reset passed.'
}
