# Keep the same controls open across a palette change. Rebuilding the list
# would hide a brush that was captured once instead of a dynamic resource.
function Test-AddressTheme([string]$List, [bool]$Measured) {
    $groups = (Get-UiElement $List).Children
    $expanded = @($groups | ForEach-Object { $_.IsExpanded })
    $initialDark = $type.GetField('dark', $flags).GetValue($desktop)
    try {
        $labels = foreach ($group in $groups) {
            $group.IsExpanded = $true
            foreach ($row in $group.Content.Children) {
                if ($row -is [Windows.Controls.Border]) {
                    $cells = $row.Child.Children
                    $cells[$cells.Count - 1]
                }
            }
        }
        if ($labels.Count -ne 9 -or !($labels.Text -match 'chatgpt\.com') -or
            ($Measured -and !($labels.Text -match 'HTTPS.*chatgpt\.com'))) {
            throw "Missing service addresses on $List."
        }
        Invoke-UiEvents
        $window.UpdateLayout()
        ($groups | Where-Object { $_.Tag -eq 'ai' }).BringIntoView()
        foreach ($darkTheme in $true, $false) {
            if ($type.GetField('dark', $flags).GetValue($desktop) -ne $darkTheme) { Invoke-UiButton 'Theme' }
            if ($Measured -and $List -eq 'HomeRows' -and !$english) {
                $themeName = if ($darkTheme) { 'dark' } else { 'light' }
                Save-UiView "expanded-services-$themeName"
            }
            $ink = $window.Resources['Ink']
            foreach ($label in $labels) {
                if (!$label.IsVisible -or !$label.Foreground.Color.Equals($ink.Color) -or $label.TextWrapping -ne 'Wrap') {
                    throw "Wrong address color, visibility or wrapping on $List for $($label.Text)."
                }
            }
        }
    }
    finally {
        if ($type.GetField('dark', $flags).GetValue($desktop) -ne $initialDark) { Invoke-UiButton 'Theme' }
        for ($i = 0; $i -lt $groups.Count; $i++) { $groups[$i].IsExpanded = $expanded[$i] }
    }
}

# Run after Test-EnglishLayout. Feed Diagnostics local measurements only,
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
  {"service":"ai","host":"claude.ai","ok":false,"attempts":5,"successes":0,"problem":"empty"},
  {"service":"ai","host":"gemini.google.com","ok":false,"attempts":5,"successes":0,"problem":"region"},
  {"service":"ai","host":"aistudio.google.com","ok":false,"attempts":5,"successes":0,"problem":"region"},
  {"service":"ai","host":"www.perplexity.ai","ok":true,"attempts":5,"successes":5,"ms":100,"tailMs":158}
]
'@
    $report = '{"profile":"direct","passed":3,"total":9,"medianMs":100,"results":' + $results + '}'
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
            $window.Width = 790
            $ai.IsChecked = $true
            $sample = $json.Deserialize($data, $original.GetType())
            foreach ($key in 'Native','System','Initial','categories','version','engine','supported','ready') {
                $sample.$key = $original.$key
            }
            $state.SetValue($desktop, $sample)
            Invoke-UiButton 'DiagnosticsTab'
            Assert-UiButton 'Recommend'
            $cards = Get-UiElement 'Cards'
            $head = Get-UiElement 'DiagnosticsHead'
            $compare = Get-UiElement 'DiagCompare'
            Assert-UiButton 'DiagCompare'
            $origin = [System.Windows.Point]::new(0,0)
            $y = $compare.TranslatePoint($origin, $head).Y
            $rows = (Get-UiElement 'Results').Children
            $rows[0].IsExpanded = $true
            $rows[1].IsExpanded = $true
            Invoke-UiEvents
            $window.UpdateLayout()
            $detail = $rows[0].Content.Children[3].Child.Children[0]
            if ($detail.Text -notmatch '3999' -or $detail.TextWrapping -ne 'Wrap' -or $detail.ActualWidth -lt 200 -or
                [Math]::Abs($compare.TranslatePoint($origin, $head).Y - $y) -gt 1) {
                throw 'Compact comparison clipped a measurement or moved the Compare button.'
            }
            # A refusal from one route alone is insufficient if an alternate
            # route succeeds for the same site.
            $alternate = $sample.measurements[1].results[7]
            $alternate.ok = $true
            $alternate.successes = 5
            $alternate.problem = ''
            $alternate.ms = 116
            $sample.measurements[1].passed = 4
            $render.Invoke($desktop, $null)
            if ((Get-UiElement 'Advice').Text -notmatch 'Gemini' -or
                (Get-UiElement 'Advice').Text -match 'Google AI Studio') {
                throw 'A single regional response overrode a working route.'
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
            $lines = (Get-UiElement 'Advice').Text -split "`n"
            if ($rows.Count -ne 9 -or (Get-UiElement 'AiHealth').Text -cne '1/5 HTTPS' -or
                -not $advice.IsVisible -or $advice.ActualWidth -lt $cards.ActualWidth - 1 -or $lines.Count -ne 4) {
                throw 'Missing results, repeated guidance or clipped advice for three services.'
            }
            $region = if ($english) { 'region' } else { '\u0440\u0435\u0433\u0438\u043e\u043d' }
            $group = @($lines | Where-Object { $_ -match $region })
            if ($group.Count -ne 1 -or $group[0] -notmatch 'Gemini.+Google AI Studio' -or
                $group[0] -notmatch 'DNS' -or $group[0] -notmatch 'IP' -or
                $rows[6].Child.Children[2].Text -notmatch $region -or $rows[7].Child.Children[2].Text -notmatch $region) {
                throw 'Regional responses need one localized explanation naming both affected AI sites.'
            }
            $panel = Get-UiElement 'ResultsPanel'
            if ($advice.TranslatePoint($origin, $cards).Y + $advice.ActualHeight -gt $panel.TranslatePoint($origin, $cards).Y + 1) {
                throw 'Regional guidance must appear above the network check results without overlapping them.'
            }
            $advice.BringIntoView()
            if ($english) { Save-UiView 'checks-compact-en' } else { Save-UiView 'checks-compact' }
            # Only regional guidance takes priority over results. Ordinary
            # connectivity advice returns below the last result.
            foreach ($index in 6,7) { $sample.measurements[0].results[$index].problem = 'timeout' }
            $render.Invoke($desktop, $null)
            Invoke-UiEvents
            $window.UpdateLayout()
            if (-not $advice.IsVisible -or
                $advice.TranslatePoint($origin, $cards).Y -lt $panel.TranslatePoint($origin, $cards).Y + $panel.ActualHeight - 1) {
                throw 'Ordinary advice must appear below the network check results.'
            }
            if ($type.Assembly.GetName().Version -ge [Version]'1.1.1.0') {
                Test-AddressTheme 'DetailServices' $true
                Invoke-UiButton 'OverviewTab'
                Test-AddressTheme 'HomeRows' $true
                $last.SetValue($desktop, $null)
                $render.Invoke($desktop, $null)
                Test-AddressTheme 'HomeRows' $false
                Invoke-UiButton 'DiagnosticsTab'
                Test-AddressTheme 'DetailServices' $false
            }
        }
        finally {
            $ai.IsChecked = $wasChecked
            $window.Width = $initialWidth
            $state.SetValue($desktop, $original)
            $last.SetValue($desktop, $previous)
            $stamp.SetValue($desktop, $checkedAt)
            Invoke-UiButton 'OverviewTab'
            $timer.Start()
        }
    }
    Write-Host 'Compact cards, nine addresses, expanded timing, regional responses and service edits passed.'
}
