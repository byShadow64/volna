# Run after Test-EnglishLayout. Feed the two cards local measurements only,
# without opening a connection, applying a recommendation or saving a report.
function Test-Cards {
    $flags = [Reflection.BindingFlags]'NonPublic, Instance'
    $state = $type.GetField('state', $flags)
    $last = $type.GetField('lastCheck', $flags)
    $stamp = $type.GetField('checkedAt', $flags)
    $timer = $type.GetField('timer', $flags).GetValue($desktop)
    $generation = $type.GetField('generation', $flags)
    $render = $type.GetMethod('Render', $flags)
    $json = [System.Web.Script.Serialization.JavaScriptSerializer]::new()
    $initialWidth = $window.Width
    $ai = Get-UiElement 'Ai'
    $wasChecked = $ai.IsChecked
    $results = @'
[
  {"service":"youtube","host":"www.youtube.com","ok":true,"attempts":5,"successes":5,"ms":104,"tailMs":154},
  {"service":"youtube","host":"i.ytimg.com","ok":true,"attempts":5,"successes":4,"ms":96,"tailMs":113},
  {"service":"discord","host":"discord.com","ok":false,"attempts":5,"successes":0,"problem":"content"},
  {"service":"discord","host":"cdn.discordapp.com","ok":false,"attempts":5,"successes":2,"tailMs":3999,"problem":"proxyConfig"},
  {"service":"ai","host":"chatgpt.com","ok":false,"attempts":5,"successes":1,"tailMs":3998,"problem":"challenge"},
  {"service":"ai","host":"claude.ai","ok":false,"attempts":5,"successes":0,"problem":"empty"}
]
'@
    $report = '{"profile":"direct","passed":2,"total":6,"medianMs":100,"results":' + $results + '}'
    $candidate = $report.Replace('"direct"', '"local"')
    $data = '{"tested":["youtube","discord","ai"],"best":"local","measurements":[' + $report + ',' + $candidate + ']}'
    foreach ($english in $true, $false) {
        Set-UiLanguage $english
        $timer.Stop()
        $generation.SetValue($desktop, [int]($generation.GetValue($desktop) + 1))
        $original = $state.GetValue($desktop)
        $previous = $last.GetValue($desktop)
        $checkedAt = $stamp.GetValue($desktop)
        try {
            $window.Width = $window.MinWidth
            $ai.IsChecked = $true
            $sample = $json.Deserialize($data, $original.GetType())
            foreach ($key in 'Native','System','Initial','categories','version','engine','supported','ready') {
                $sample.$key = $original.$key
            }
            $state.SetValue($desktop, $sample)
            $render.Invoke($desktop, $null)
            Invoke-UiEvents
            $window.UpdateLayout()
            Assert-UiButton 'Recommend'
            $cards = Get-UiElement 'Cards'
            $compare = Get-UiElement 'Compare'
            $y = $compare.TranslatePoint([System.Windows.Point]::new(0,0), $cards).Y
            $rows = (Get-UiElement 'Results').Children
            $rows[0].IsExpanded = $true
            $rows[1].IsExpanded = $true
            Invoke-UiEvents
            $window.UpdateLayout()
            $detail = $rows[0].Content.Children[3].Child.Children[0]
            if ($detail.Text -notmatch '3999' -or $detail.TextWrapping -ne 'Wrap' -or $detail.ActualWidth -lt 200 -or
                [Math]::Abs($compare.TranslatePoint([System.Windows.Point]::new(0,0), $cards).Y - $y) -gt 1) {
                throw 'Compact comparison clipped a measurement or moved the Compare button.'
            }
            $sample.best = 'direct'
            $render.Invoke($desktop, $null)
            if (-not $rows[0].IsExpanded) { throw 'An updated result closed the open details.' }
            $sample.best = 'local'
            $ai.IsChecked = $false
            $render.Invoke($desktop, $null)
            if ((Get-UiElement 'Recommend').IsVisible -or $rows.Count -ne 4) {
                throw 'A recommendation for a different service selection is still actionable.'
            }
            $ai.IsChecked = $true
            $sample.best = ''
            $sample.measurements = @($sample.measurements[0])
            $last.SetValue($desktop, $sample.measurements[0])
            $stamp.SetValue($desktop, '12:00:00')
            $render.Invoke($desktop, $null)
            Invoke-UiEvents
            $window.UpdateLayout()
            $advice = Get-UiElement 'AdviceBox'
            if ($rows.Count -ne 6 -or -not $advice.IsVisible -or $advice.ActualWidth -lt $cards.ActualWidth - 1 -or
                ((Get-UiElement 'Advice').Text -split "`n").Count -ne 3) {
                throw 'Missing results, repeated guidance or clipped advice for three services.'
            }
            (Get-UiElement 'Scroll').ScrollToBottom()
            if ($english) { Save-UiView 'checks-compact-en' } else { Save-UiView 'checks-compact' }
        }
        finally {
            $ai.IsChecked = $wasChecked
            $window.Width = $initialWidth
            $state.SetValue($desktop, $original)
            $last.SetValue($desktop, $previous)
            $stamp.SetValue($desktop, $checkedAt)
            $render.Invoke($desktop, $null)
            (Get-UiElement 'Scroll').ScrollToTop()
            Invoke-UiEvents
            $timer.Start()
        }
    }
    Write-Host 'Compact cards, six addresses, expanded timing, advice and service edits passed.'
}
