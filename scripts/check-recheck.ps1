# Run after Test-Cards on the WPF dispatcher. Drive observation and rendering
# directly, never the buttons that send requests to the core.
function Test-QuickCheck {
    $flags = [Reflection.BindingFlags]'NonPublic, Instance'
    $timer = $type.GetField('timer', $flags).GetValue($desktop)
    $generation = $type.GetField('generation', $flags)
    $begin = $type.GetMethod('BeginObservation', $flags)
    $finish = $type.GetMethod('CompleteObservation', $flags)
    $render = $type.GetMethod('Render', $flags)
    $json = [System.Web.Script.Serialization.JavaScriptSerializer]::new()
    $saved = @{}
    foreach ($name in 'state','error','lastCheck','checkedAt','observation','observationVersion',
                      'observationCancelled','completedCheckMessage','dnsFeedback','networkChanged','outdatedReference') {
        $saved[$name] = $type.GetField($name, $flags).GetValue($desktop)
    }
    $checked = @{}
    foreach ($key in 'Youtube','Discord','Ai') { $checked[$key] = (Get-UiElement $key).IsChecked }
    $offset = (Get-UiElement 'Scroll').VerticalOffset
    $running = $timer.IsEnabled
    $data = @'
{
  "quickCheck": true, "tested": ["youtube", "discord"],
  "active": {"profile":"local", "services":["youtube","discord"]},
  "message": "Все адреса ответили без потерь. Профиль и DNS оставлены без изменений.",
  "measurements": [{"profile":"local","passed":4,"total":4,"medianMs":85,"results":[
    {"service":"youtube","host":"www.youtube.com","ok":true,"attempts":3,"successes":3,"ms":80,"tailMs":91},
    {"service":"youtube","host":"i.ytimg.com","ok":true,"attempts":3,"successes":3,"ms":90,"tailMs":98},
    {"service":"discord","host":"discord.com","ok":true,"attempts":3,"successes":3,"ms":95,"tailMs":119},
    {"service":"discord","host":"cdn.discordapp.com","ok":true,"attempts":3,"successes":3,"ms":71,"tailMs":83}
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
        foreach ($case in 'direct','active','cancel','partial','duplicate','missing') {
            $sample = $json.Deserialize($data, $saved.state.GetType())
            foreach ($key in 'Native','System','Initial','categories','version','engine','supported','ready') {
                $sample.$key = $saved.state.$key
            }
            $message = $sample.message
            $report = $sample.measurements[0]
            $begin.Invoke($desktop, @('tune'))
            $type.GetField('checkedAt', $flags).SetValue($desktop, $null)
            switch ($case) {
                'direct' { $sample.active = $null; $report.profile = 'direct' }
                'cancel' { $begin.Invoke($desktop, @('cancel')) }
                'partial' { $report.results[1].successes = 2 }
                'duplicate' { $report.results[1] = $report.results[0] }
                'missing' { $report.results = @($report.results[0..2]); $report.total = 3; $report.passed = 3 }
            }
            $type.GetField('state', $flags).SetValue($desktop, $sample)
            if ($finish.Invoke($desktop, $null)) { throw "Unexpected follow-up probe for $case." }
            $render.Invoke($desktop, $null)
            Invoke-UiEvents
            $window.UpdateLayout()
            $stamp = $type.GetField('checkedAt', $flags).GetValue($desktop)
            $last = $type.GetField('lastCheck', $flags).GetValue($desktop)
            $caption = Get-UiElement 'Caption'
            $success = (Get-UiElement 'Notice').IsVisible -and (Get-UiElement 'Message').Text -ceq $message
            $valid = $case -in 'direct','active'
            if ($valid) {
                $status = if ($case -eq 'active') { 'Профиль активен' } else { 'Отключено' }
                if (-not $success -or (Get-UiElement 'Status').Text -cne $status -or
                    -not [object]::ReferenceEquals($last, $report) -or $stamp -notmatch '^\d{2}:\d{2}:\d{2}$' -or
                    -not $caption.IsVisible -or -not $caption.Text.Contains($stamp) -or
                    (Get-UiElement 'Passed').Text -cne '4 из 4' -or (Get-UiElement 'Results').Children.Count -ne 4) {
                    throw "Missing or inconsistent quick check result for $case."
                }
            } elseif ($success -or $null -ne $last -or $stamp -or $caption.IsVisible -or
                      (Get-UiElement 'Passed').Text -match '^\d') {
                throw "A $case quick check was shown as successful."
            }
            foreach ($key in 'YoutubeHealth','DiscordHealth') {
                $field = Get-UiElement $key
                if ($valid -and ($field.Text -cne '2/2 HTTPS' -or -not ([string]$field.ToolTip).Contains($stamp))) {
                    throw "Missing $key counter or time for $case."
                }
                if (-not $valid -and ($field.Text -match 'HTTPS' -or $null -ne $field.ToolTip)) {
                    throw "Stale $key after $case."
                }
            }
            if ($case -eq 'active') { Save-UiView 'quick-check' }
        }
    } finally {
        foreach ($name in $saved.Keys) { $type.GetField($name, $flags).SetValue($desktop, $saved[$name]) }
        foreach ($key in $checked.Keys) { (Get-UiElement $key).IsChecked = $checked[$key] }
        $type.GetField('reportKey', $flags).SetValue($desktop, $null)
        $render.Invoke($desktop, $null)
        (Get-UiElement 'Scroll').ScrollToVerticalOffset($offset)
        Invoke-UiEvents
        if ($running) { $timer.Start() }
    }
    Write-Host 'Quick check status, counters, timestamps, cancellation and incomplete results passed.'
}
