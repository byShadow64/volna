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
        foreach ($name in 'state','lastCheck','checkedAt','networkChanged','interruptedComparison',
                          'discordCallWorked','discordCallConnection','observation') {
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
            $type.GetField('observation', $flags).SetValue($desktop, $null)
            $type.GetField('discordCallWorked', $flags).SetValue($desktop, $null)
            $type.GetField('discordCallConnection', $flags).SetValue($desktop, $null)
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
                (Get-UiElement 'DiscordFeedback').IsVisible -or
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
            Invoke-UiEvents
            $window.UpdateLayout()
            if ((Get-UiElement 'Scroll').ScrollableWidth -gt 1 -or $selector.ActualWidth -lt 100) {
                throw 'The quality panel overflows the compact layout.'
            }
            $scroll = Get-UiElement 'Scroll'
            $card = Get-UiElement 'DiagnosticServices'
            $offset = $card.TranslatePoint([System.Windows.Point]::new(0,0),$scroll).Y
            if ($offset -lt -1 -or ($offset + $card.ActualHeight -gt $scroll.ViewportHeight + 1 -and
                    $card.ActualHeight + 20 -le $scroll.ViewportHeight)) {
                throw 'Quality tab or controls were scrolled outside the viewport.'
            }
            if ($english) { Save-UiView 'quality-dark-en' } else { Save-UiView 'quality' }
            $selector.SelectedIndex = 1
            $window.UpdateLayout()
            $mark = Get-UiElement 'DiscordCallMark'
            $works = Get-UiElement 'DiscordWorks'
            $issues = Get-UiElement 'DiscordIssues'
            $reset = Get-UiElement 'DiscordReset'
            $blank = $mark.Text
            $udp = (Get-UiElement 'QualityCallResult').Text
            $measurements = $json.Serialize($sample.measurements)
            if ((Get-UiElement 'PlaybackCheck').IsVisible -or (Get-UiElement 'QualityCount').Text -ne '9 / 9' -or
                !(Get-UiElement 'DiscordFeedback').IsVisible -or $udp -notmatch 'Cloudflare' -or
                (Get-UiElement 'DiscordCallTitle').Text -notmatch 'Discord' -or
                $reset.IsEnabled -or $works.Tag -or $issues.Tag -or !$blank) {
                throw 'Discord gateway and actual voice evidence must remain separate.'
            }
            Invoke-UiButton 'DiscordWorks'
            if ($works.Tag -ne 'selected' -or $issues.Tag -or !$reset.IsEnabled -or
                $mark.Text -eq $blank -or !$mark.Text.Contains([string]$works.Content) -or
                ($english -and $mark.Text -notmatch '^Your rating \u00b7 Works$') -or
                (!$english -and $mark.Text -notmatch '^\u0412\u0430\u0448\u0430 ')) {
                throw 'Missing user attribution or wrong language for a successful Discord call.'
            }
            Invoke-UiButton 'DiscordIssues'
            if ($issues.Tag -ne 'selected' -or $works.Tag -or !$mark.Text.Contains([string]$issues.Content) -or
                (Get-UiElement 'QualityCount').Text -ne '9 / 9' -or (Get-UiElement 'QualityCallResult').Text -cne $udp -or
                $json.Serialize($sample.measurements) -cne $measurements -or $sample.active -or $sample.dns -or
                (Get-UiElement 'Scroll').ScrollableWidth -gt 1 -or $mark.ActualWidth -lt 100) {
                throw 'Manual Discord feedback changed diagnostics or routes, or overflowed the available width.'
            }
            (Get-UiElement 'DiscordFeedback').BringIntoView()
            if ($english) { Save-UiView 'quality-discord-dark-en' } else { Save-UiView 'quality-discord' }
            Invoke-UiButton 'DiscordReset'
            if ($works.Tag -or $issues.Tag -or $reset.IsEnabled -or $mark.Text -cne $blank) {
                throw 'The manual call rating could not be reset.'
            }
            Invoke-UiButton 'DiscordWorks'
            $selector.SelectedIndex = 2
            if ((Get-UiElement 'DiscordFeedback').IsVisible -or (Get-UiElement 'QualityCount').Text -ne '6 / 6' -or $stages.Children.Count -ne 2 -or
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
            $selector.SelectedIndex = 1
            if ($works.Tag -ne 'selected') { throw 'Changing the viewed service erased the call rating.' }
            Invoke-UiButton 'ServiceList'
            $sample.scope = 'windows'
            $type.GetField('checkedAt', $flags).SetValue($desktop, '12:04:12')
            $record.Invoke($desktop, $null)
            $render.Invoke($desktop, $null)
            Invoke-UiButton 'ServiceQuality'
            if ($reset.IsEnabled -or $mark.Text -cne $blank) { throw 'DNS change retained an earlier call rating.' }
            Invoke-UiButton 'DiscordIssues'
            if ($strip.Children[6].ToolTip -or $strip.Children[7].ToolTip -notmatch '12:04:12') {
                throw 'Changing DNS scope did not start a fresh measurement history.'
            }
            $type.GetField('networkChanged', $flags).SetValue($desktop, $true)
            $render.Invoke($desktop, $null)
            if ((Get-UiElement 'QualityStats').IsVisible -or $stages.Children.Count -or
                (Get-UiElement 'QualityWhen').Text -or $strip.Children[7].ToolTip -or
                $mark.Text -cne $blank -or $issues.IsEnabled -or $reset.IsEnabled) {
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
    Write-Host 'Per-service diagnostics, history, aggregate AI, manual Discord ratings, media evidence and stale results passed.'
}
