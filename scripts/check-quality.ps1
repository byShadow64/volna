# The two explicit media buttons are inspected here, never invoked on
# customer endpoints. All measurements in this test are local fixtures.
function Test-Quality {
    $flags = [Reflection.BindingFlags]'NonPublic, Instance'
    $timer = $type.GetField('timer', $flags).GetValue($desktop)
    $generation = $type.GetField('generation', $flags)
    $render = $type.GetMethod('Render', $flags)
    $record = $type.GetMethod('RecordQuality', $flags)
    $history = $type.GetField('qualityHistory', $flags).GetValue($desktop)
    $dark = $type.GetField('dark', $flags)
    $wasDark = $dark.GetValue($desktop)
    $ai = Get-UiElement 'Ai'
    $oldAI = $ai.IsChecked
    $width, $height = $window.Width, $window.Height
    $json = [System.Web.Script.Serialization.JavaScriptSerializer]::new()
    $fixture = @'
{"tested":["youtube","discord","ai"],"measurements":[{"profile":"direct","total":10,"passed":7,"medianMs":94,"results":[
  {"service":"youtube","host":"www.youtube.com","kind":"https","ok":true,"attempts":3,"successes":3,"ms":88,"tailMs":102},
  {"service":"youtube","host":"i.ytimg.com","kind":"image","ok":true,"attempts":3,"successes":2,"ms":100,"tailMs":110},
  {"service":"youtube","host":"www.youtube-nocookie.com","kind":"player","ok":false,"attempts":3,"successes":1,"ms":3998,"tailMs":388,"problem":"challenge"},
  {"service":"discord","host":"discord.com","kind":"https","ok":true,"attempts":3,"successes":3,"ms":90,"tailMs":142},
  {"service":"discord","host":"gateway.discord.gg","kind":"gateway","ok":true,"attempts":3,"successes":3,"ms":154,"tailMs":256},
  {"service":"discord","host":"cdn.discordapp.com","kind":"image","ok":true,"attempts":3,"successes":3,"ms":66,"tailMs":71},
  {"service":"ai","host":"chatgpt.com","kind":"https","ok":true,"attempts":3,"successes":3,"ms":89,"tailMs":109},
  {"service":"ai","host":"api.openai.com","kind":"tls","ok":true,"attempts":3,"successes":3,"ms":105,"tailMs":155},
  {"service":"ai","host":"claude.ai","kind":"https","ok":false,"attempts":3,"successes":0,"ms":301,"problem":"region"},
  {"service":"ai","host":"api.anthropic.com","kind":"tls","ok":false,"attempts":3,"successes":0,"ms":3999,"problem":"timeout"}
]}]}
'@
    foreach ($english in $true, $false) {
        Set-UiLanguage $english
        $timer.Stop()
        $generation.SetValue($desktop, [int]($generation.GetValue($desktop) + 1))
        $old = @{}
        foreach ($name in 'state','lastCheck','checkedAt','networkChanged','interruptedComparison') {
            $old[$name] = $type.GetField($name, $flags).GetValue($desktop)
        }
        try {
            $window.Width = if ($english) { 790 } else { 1080 }
            $window.Height = 800
            if ($dark.GetValue($desktop) -ne $english) { Invoke-UiButton 'Theme' }
            $ai.IsChecked = $true
            $sample = $json.Deserialize($fixture, $old.state.GetType())
            foreach ($key in 'Native','System','Initial','categories','version','engine','supported','ready') {
                $sample.$key = $old.state.$key
            }
            $type.GetField('state', $flags).SetValue($desktop, $sample)
            $type.GetField('networkChanged', $flags).SetValue($desktop, $false)
            $type.GetField('interruptedComparison', $flags).SetValue($desktop, $false)
            $type.GetField('lastCheck', $flags).SetValue($desktop, $sample.measurements[0])
            $history.Clear()
            foreach ($i in 0..9) {
                $type.GetField('checkedAt', $flags).SetValue($desktop, "12:04:0$i")
                $record.Invoke($desktop, $null)
            }
            Invoke-UiButton 'DiagnosticsTab'
            Invoke-UiButton 'ServiceQuality'
            $selector = Get-UiElement 'QualityService'
            $strip = Get-UiElement 'QualityStrip'
            $stages = Get-UiElement 'QualityStages'
            $selector.SelectedIndex = 0
            $window.UpdateLayout()
            foreach ($name in 'DetailedCheck','PlaybackCheck','CallCheck') { Assert-UiButton $name }
            if ($selector.Items.Count -ne 7 -or $selector.SelectedItem.id -ne 'youtube' -or
                (Get-UiElement 'DetailServices').IsVisible -or (Get-UiElement 'CancelMedia').IsVisible -or
                (Get-UiElement 'QualityCount').Text -cne '6 / 9' -or
                (Get-UiElement 'QualityMedian').Text -notmatch '^94 ' -or
                (Get-UiElement 'QualityMax').Text -notmatch '^388 ' -or $stages.Children.Count -ne 3 -or
                $strip.Children.Count -ne 8 -or $strip.Children[0].ToolTip -notmatch '12:04:02' -or
                $strip.Children[7].ToolTip -notmatch '12:04:09') {
                throw 'Quality combined stale, missing or failed response times, or mixed service results.'
            }
            if ($english -and ($stages.Children[2].Child.Children[0].Text -ne 'Player page' -or
                (Get-UiElement 'QualityVideoResult').Text -notmatch 'untested' -or
                (Get-UiElement 'QualityNotice').Text -notmatch 'browser')) {
                throw 'A player page was labeled as playback, or user action was omitted.'
            }
            (Get-UiElement 'QualityPanel').BringIntoView()
            Invoke-UiEvents
            $window.UpdateLayout()
            if ((Get-UiElement 'Scroll').ScrollableWidth -gt 1 -or $selector.ActualWidth -lt 100) {
                throw 'The quality panel overflows the compact layout.'
            }
            if ($english) { Save-UiView 'quality-dark-en' } else { Save-UiView 'quality' }
            $selector.SelectedIndex = 1
            if ((Get-UiElement 'PlaybackCheck').IsVisible -or (Get-UiElement 'QualityCount').Text -ne '9 / 9' -or
                (Get-UiElement 'QualityCallResult').Text -notmatch 'Discord' -or
                (Get-UiElement 'QualityCallResult').Text -notmatch 'Cloudflare') {
                throw 'Discord gateway and actual voice evidence must remain separate.'
            }
            $selector.SelectedIndex = 2
            if ((Get-UiElement 'QualityCount').Text -ne '6 / 6' -or $stages.Children.Count -ne 2 -or
                (Get-UiElement 'QualityNotice').Text -notmatch 'TLS') { throw 'AI website and TLS evidence were not grouped by provider.' }
            $selector.SelectedIndex = 3
            if ((Get-UiElement 'QualityCount').Text -ne '0 / 6' -or (Get-UiElement 'QualityMedian').Text -match '[0-9]' -or
                (Get-UiElement 'QualityMax').Text -match '[0-9]' -or (Get-UiElement 'QualityNotice').Text -notmatch 'IP') {
                throw 'Failed response times leaked into successful measurements or masked a regional refusal.'
            }
            $sample.busy = 'check'
            $render.Invoke($desktop, $null)
            if ((Get-UiElement 'CallCheck').IsEnabled -or (Get-UiElement 'DetailedCheck').IsEnabled) {
                throw 'Overlapping quality checks are enabled.'
            }
            $sample.busy = ''
            $type.GetField('networkChanged', $flags).SetValue($desktop, $true)
            $render.Invoke($desktop, $null)
            if ((Get-UiElement 'QualityStats').IsVisible -or $stages.Children.Count -or
                (Get-UiElement 'QualityWhen').Text -or $strip.Children[7].ToolTip) {
                throw 'Quality presented measurements from the previous network.'
            }
            Invoke-UiButton 'ServiceList'
            if (!(Get-UiElement 'DetailServices').IsVisible -or (Get-UiElement 'QualityPanel').IsVisible) {
                throw 'The service list did not return after viewing quality.'
            }
        }
        finally {
            $history.Clear()
            $ai.IsChecked = $oldAI
            foreach ($name in $old.Keys) { $type.GetField($name, $flags).SetValue($desktop, $old[$name]) }
            $window.Width, $window.Height = $width, $height
            if ($dark.GetValue($desktop) -ne $wasDark) { Invoke-UiButton 'Theme' }
            Invoke-UiButton 'OverviewTab'
            $timer.Start()
        }
    }
    Write-Host 'Per-service diagnostics, history, aggregate AI, media evidence and stale results passed.'
}
