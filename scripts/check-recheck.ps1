# Run after Test-Cards on the WPF dispatcher. Drive observation and rendering
# directly, never the buttons that send requests to the core.
function Test-QuickCheck {
    $flags = [Reflection.BindingFlags]'NonPublic, Instance'
    $timer = $type.GetField('timer', $flags).GetValue($desktop)
    $generation = $type.GetField('generation', $flags)
    $begin = $type.GetMethod('BeginObservation', $flags)
    $finish = $type.GetMethod('CompleteObservation', $flags)
    $render = $type.GetMethod('Render', $flags)
    $choose = $type.GetMethod('Choose', $flags)
    $savedProfile = (Get-UiElement 'Profile').SelectedItem.id
    $json = [System.Web.Script.Serialization.JavaScriptSerializer]::new()
    $saved = @{}
    foreach ($name in 'state','error','lastCheck','checkedAt','observation','observationVersion',
                      'observationCancelled','completedCheckMessage','dnsFeedback','networkChanged','outdatedReference',
                      'interruptedComparison','plan','browser') {
        $saved[$name] = $type.GetField($name, $flags).GetValue($desktop)
    }
    $checked = @{}
    foreach ($key in 'Youtube','Discord','Ai') { $checked[$key] = (Get-UiElement $key).IsChecked }
    $offset = (Get-UiElement 'Scroll').VerticalOffset
    $running = $timer.IsEnabled
    $data = @'
{
  "quickCheck": true, "tested": ["youtube", "discord", "ai"],
  "active": {"profile":"local", "services":["youtube","discord","ai"]},
  "message": "Все адреса ответили без потерь. Профиль и DNS оставлены без изменений.",
  "measurements": [{"profile":"local","passed":9,"total":9,"medianMs":85,"results":[
    {"service":"youtube","host":"www.youtube.com","ok":true,"attempts":3,"successes":3,"ms":80,"tailMs":91},
    {"service":"youtube","host":"i.ytimg.com","ok":true,"attempts":3,"successes":3,"ms":90,"tailMs":98},
    {"service":"discord","host":"discord.com","ok":true,"attempts":3,"successes":3,"ms":95,"tailMs":119},
    {"service":"discord","host":"cdn.discordapp.com","ok":true,"attempts":3,"successes":3,"ms":71,"tailMs":83},
    {"service":"ai","host":"chatgpt.com","ok":true,"attempts":3,"successes":3,"ms":82,"tailMs":91},
    {"service":"ai","host":"claude.ai","ok":true,"attempts":3,"successes":3,"ms":88,"tailMs":98},
    {"service":"ai","host":"gemini.google.com","ok":true,"attempts":3,"successes":3,"ms":77,"tailMs":80},
    {"service":"ai","host":"aistudio.google.com","ok":true,"attempts":3,"successes":3,"ms":96,"tailMs":102},
    {"service":"ai","host":"www.perplexity.ai","ok":true,"attempts":3,"successes":3,"ms":85,"tailMs":112}
  ]}]
}
'@
    try {
        $timer.Stop()
        # Ignore a poll that was already in flight.
        $generation.SetValue($desktop, [int]($generation.GetValue($desktop) + 1))
        foreach ($key in $checked.Keys) { (Get-UiElement $key).IsChecked = ($key -ne 'Ai') }
        $type.GetField('error', $flags).SetValue($desktop, '')
        (Get-UiElement 'Scroll').ScrollToTop()
        if ((Get-UiElement 'Tune').ToolTip -notmatch 'Shift') { throw 'Missing full comparison shortcut.' }
        foreach ($case in 'direct','active','all','cancel','partial','duplicate','missing','legacy') {
            $sample = $json.Deserialize($data, $saved.state.GetType())
            foreach ($key in 'Native','System','Initial','categories','version','engine','supported','ready') {
                $sample.$key = $saved.state.$key
            }
            $message = $sample.message
            $report = $sample.measurements[0]
            $withAi = $case -notin 'direct','active'
            (Get-UiElement 'Ai').IsChecked = $withAi
            if (-not $withAi) {
                $sample.tested = @('youtube','discord')
                $sample.active.services = $sample.tested
                $report.results = @($report.results[0..3])
                $report.total = 4
                $report.passed = 4
            }
            $begin.Invoke($desktop, @('tune'))
            $type.GetField('checkedAt', $flags).SetValue($desktop, $null)
            switch ($case) {
                'direct' { $sample.active = $null; $report.profile = 'direct' }
                'cancel' { $begin.Invoke($desktop, @('cancel')) }
                'partial' { $report.results[6].successes = 2 }
                'duplicate' { $report.results[7] = $report.results[4] }
                'missing' { $report.results = @($report.results[0..7]); $report.total = 8; $report.passed = 8 }
                'legacy' { $report.results = @($report.results[0..5]); $report.total = 6; $report.passed = 6 }
            }
            $type.GetField('state', $flags).SetValue($desktop, $sample)
            if ($finish.Invoke($desktop, $null)) { throw "Unexpected follow-up probe for $case." }
            $render.Invoke($desktop, $null)
            Invoke-UiEvents
            $window.UpdateLayout()
            $stamp = $type.GetField('checkedAt', $flags).GetValue($desktop)
            $last = $type.GetField('lastCheck', $flags).GetValue($desktop)
            $success = (Get-UiElement 'Notice').IsVisible -and (Get-UiElement 'Message').Text -ceq $message
            $valid = $case -in 'direct','active','all'
            if ($case -eq 'active') { Save-UiView 'quick-check' }
            if ($case -eq 'all') { Save-UiView 'quick-check-ai' }
            $homeLatency = (Get-UiElement 'Latency').Text
            Invoke-UiButton 'DiagnosticsTab'
            $caption = Get-UiElement 'Caption'
            if ($valid) {
                $status = if ($case -eq 'direct') { 'Отключено' } else { 'Подключено' }
                $total = if ($withAi) { 9 } else { 4 }
                if (-not $success -or (Get-UiElement 'Status').Text -cne $status -or
                    -not [object]::ReferenceEquals($last, $report) -or $stamp -notmatch '^\d{2}:\d{2}:\d{2}$' -or
                    -not $caption.IsVisible -or -not $caption.Text.Contains($stamp) -or
                    $homeLatency -notmatch '^85\s' -or
                    (Get-UiElement 'Passed').Text -cne "$total из $total" -or (Get-UiElement 'Results').Children.Count -ne $total) {
                    throw "Missing or inconsistent quick check result for $case."
                }
            } elseif ($success -or $null -ne $last -or $stamp -or $caption.IsVisible -or
                      $homeLatency -match '\d' -or (Get-UiElement 'Passed').Text -match '^\d') {
                throw "A $case quick check was shown as successful."
            }
            foreach ($key in 'YoutubeHealth','DiscordHealth','AiHealth') {
                $field = Get-UiElement $key
                $expected = if ($key -eq 'AiHealth') { '5/5 HTTPS' } else { '2/2 HTTPS' }
                $displayed = $valid -and ($key -ne 'AiHealth' -or $withAi)
                if ($displayed -and ($field.Text -cne $expected -or -not ([string]$field.ToolTip).Contains($stamp))) {
                    throw "Missing $key counter or time for $case."
                }
                if (-not $displayed -and ($field.Text -match 'HTTPS' -or $null -ne $field.ToolTip)) {
                    throw "Stale $key after $case."
                }
            }
            Invoke-UiButton 'OverviewTab'
        }

        # A stopped comparison may leave only its three-attempt direct
        # baseline. This must not turn into a live check after restoration.
        Invoke-UiButton 'DiagnosticsTab'
        foreach ($action in 'compare','tune') {
            $sample = $json.Deserialize($data, $saved.state.GetType())
            foreach ($key in 'Native','System','Initial','categories','version','engine','supported','ready') {
                $sample.$key = $saved.state.$key
            }
            $sample.quickCheck = $false
            $sample.measurements[0].profile = 'direct'
            $sample.message = ''
            $begin.Invoke($desktop, @($action))
            if ($action -eq 'compare') { $begin.Invoke($desktop, @('cancel')) }
            else { $sample.error = 'trial failed' }
            $type.GetField('state', $flags).SetValue($desktop, $sample)
            $null = $finish.Invoke($desktop, $null)
            $render.Invoke($desktop, $null)
            $payload = $type.GetMethod('ReportPayload', $flags).Invoke($desktop, $null)
            if ((Get-UiElement 'Caption').IsVisible -or (Get-UiElement 'Passed').Text -match '^\d' -or
                (Get-UiElement 'Recommend').IsVisible -or -not $payload.interruptedComparison) {
                throw "Interrupted $action exposed a baseline as a live check."
            }
        }

        $sample.error = ''
        $sample.measurements[0].profile = 'local'
        $begin.Invoke($desktop, @('check'))
        $null = $finish.Invoke($desktop, $null)
        $render.Invoke($desktop, $null)
        if ((Get-UiElement 'AiHealth').Text -cne '5/5 HTTPS') { throw 'A fresh check stayed hidden after cancellation.' }

        # A cancel request cannot roll back a decision the core already
        # committed. Keep the selector in sync without starting anything.
        Invoke-UiButton 'ProfilesTab'
        $begin.Invoke($desktop, @('tune'))
        $begin.Invoke($desktop, @('cancel'))
        $selection = '{"profile":"smart-browser","services":["youtube","discord","ai"],"routes":{"youtube":"local","discord":"local","ai":"direct"}}'
        $sample.plan = $json.Deserialize($selection, $sample.active.GetType())
        $sample.active = $sample.plan
        $sample.best = $sample.plan.profile
        $sample.measurements[0].profile = $sample.best
        if ($finish.Invoke($desktop, $null)) { throw 'Late cancellation requested another check.' }
        $render.Invoke($desktop, $null)
        if ((Get-UiElement 'Profile').SelectedItem.id -ne $sample.best -or (Get-UiElement 'ApplyProfile').IsVisible) {
            throw 'Late cancellation left the editor on a different profile from the running connection.'
        }
    } finally {
        foreach ($name in $saved.Keys) { $type.GetField($name, $flags).SetValue($desktop, $saved[$name]) }
        foreach ($key in $checked.Keys) { (Get-UiElement $key).IsChecked = $checked[$key] }
        $type.GetField('reportKey', $flags).SetValue($desktop, $null)
        $choose.Invoke($desktop, @($saved.browser, $savedProfile))
        Invoke-UiButton 'OverviewTab'
        (Get-UiElement 'Scroll').ScrollToVerticalOffset($offset)
        Invoke-UiEvents
        if ($running) { $timer.Start() }
    }
    Write-Host 'Quick check status, counters, timestamps, cancellation and incomplete results passed.'
}
