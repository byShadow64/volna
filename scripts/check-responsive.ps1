# Called on the initial Overview. Only switch language and page in the UI.
# The active profile, HTTPS reports and DNS replies below live in WPF alone.
function Test-ResponsiveUI {
    $flags = [Reflection.BindingFlags]'NonPublic, Instance'
    $render = $type.GetMethod('Render', $flags)
    $advice = $type.GetMethod('NextStep', [Reflection.BindingFlags]'NonPublic, Static')
    $timer = $type.GetField('timer', $flags).GetValue($desktop)
    $generation = $type.GetField('generation', $flags)
    $root = Get-UiElement 'Root'
    $scroll = Get-UiElement 'Scroll'
    $grid = Get-UiElement 'PingGrid'
    $width, $height, $offset = $window.Width, $window.Height, $scroll.VerticalOffset
    $stamp = (Get-UiElement 'PingTime').Text
    $tiles = @($grid.Children)
    $original = @{}
    foreach ($name in 'state','error','lastCheck','checkedAt','pingNetwork','pingCancelled','networkChanged',
                      'windowsDns','dnsEdited','dnsScopeEdited','syncingDns') {
        $original[$name] = $type.GetField($name, $flags).GetValue($desktop)
    }
    $checked = @{}
    foreach ($name in 'Youtube','Discord','Ai') { $checked[$name] = (Get-UiElement $name).IsChecked }
    $rows = $type.GetField('dnsRows', $flags).GetValue($desktop)
    $draft = @{}
    foreach ($id in $rows.Keys) { $draft[$id] = $rows[$id].Server.SelectedValue }

    function Get-NarrowBounds($element) {
        $element.TransformToVisual($root).TransformBounds([System.Windows.Rect]::new($element.RenderSize))
    }
    function Assert-NarrowView([string[]]$names) {
        foreach ($name in $names) {
            $item = Get-UiElement $name
            $rect = Get-NarrowBounds $item
            if (-not $item.IsVisible -or $rect.Width -le 0 -or $rect.Height -le 0 -or
                $rect.Left -lt -1 -or $rect.Right -gt $root.ActualWidth + 1 -or
                $rect.Top -lt -1 -or $rect.Bottom -gt $root.ActualHeight + 1) {
                throw "Clipped or missing $name in $lang, bounds $rect, window $($root.RenderSize)."
            }
        }
    }
    function Assert-CheckLabel([bool]$Compact) {
        $check = Get-UiElement 'Check'
        $full = Get-UiElement 'CheckLongLabel'
        if ($full.IsVisible -eq $Compact -or (Get-UiElement 'CheckShortLabel').IsVisible -ne $Compact -or
            [System.Windows.Automation.AutomationProperties]::GetName($check) -cne $full.Text) {
            throw "Incorrect network check button or accessible name in $lang, compact=$Compact."
        }
    }

    $answers = @(
        @{service='youtube'; host='www.youtube.com'; ok=$true; ms=1120; attempts=5; successes=5; tailMs=2178}
        @{service='youtube'; host='i.ytimg.com'; ok=$true; ms=900; attempts=5; successes=4; tailMs=2940}
        @{service='discord'; host='discord.com'; ok=$true; ms=1742; attempts=5; successes=5; tailMs=3687}
        @{service='discord'; host='cdn.discordapp.com'; ok=$true; ms=1240; attempts=5; successes=5; tailMs=2501}
        @{service='ai'; host='chatgpt.com'; problem='challenge'; attempts=5}
        @{service='ai'; host='claude.ai'; problem='login'; attempts=5}
        @{service='ai'; host='gemini.google.com'; problem='region'; attempts=5}
        @{service='ai'; host='aistudio.google.com'; problem='region'; attempts=5}
        @{service='ai'; host='www.perplexity.ai'; ok=$true; ms=1180; attempts=5; successes=5; tailMs=1480}
    )
    $pings = foreach ($provider in 'google','cloudflare','quad9','adguard','mullvad','controld','digiges','libredns','uncensored') {
        $passed = switch ($provider) { 'quad9' { 0 } 'uncensored' { 2 } default { 3 } }
        @{provider=$provider; passed=$passed; total=3; ms=1274}
    }
    $sample = @{
        active=@{profile='smart-browser'; services=@('youtube','discord','ai')
            routes=@{youtube='secure'; discord='local'; ai='secure'; 'ai-claude'='direct'
                'ai-gemini'='local'; 'ai-studio'='direct'; 'ai-perplexity'='local'}}
        tested=@('youtube','discord','ai')
        pings=$pings
        measurements=@(
            @{profile='verify-direct'; passed=5; total=9; medianMs=1180; results=$answers}
            @{profile='smart-browser'; passed=5; total=9; medianMs=1180; results=$answers}
        )
    } | ConvertTo-Json -Compress -Depth 8
    $json = [System.Web.Script.Serialization.JavaScriptSerializer]::new()
    try {
        $window.Width = $window.MinWidth
        $window.Height = 700
        foreach ($lang in 'ru','en') {
            Set-UiLanguage ($lang -eq 'en')
            # Ignore a snapshot poll already awaiting the local core.
            $timer.Stop()
            $generation.SetValue($desktop, [int]($generation.GetValue($desktop) + 1))
            $current = $type.GetField('state', $flags).GetValue($desktop)
            $trial = $json.Deserialize($sample, $current.GetType())
            foreach ($key in 'Native','System','Initial','categories','version','engine','supported','ready') {
                $trial.$key = $current.$key
            }
            $trial.error = $advice.Invoke($null, @('proxy_502')) + ' ' + $advice.Invoke($null, @('dns'))
            $type.GetField('state', $flags).SetValue($desktop, $trial)
            $type.GetField('error', $flags).SetValue($desktop, '')
            $type.GetField('networkChanged', $flags).SetValue($desktop, $false)
            $type.GetField('lastCheck', $flags).SetValue($desktop, $trial.measurements[1])
            $type.GetField('checkedAt', $flags).SetValue($desktop, '12:34:56')
            foreach ($name in $checked.Keys) { (Get-UiElement $name).IsChecked = $true }
            Invoke-UiButton 'OverviewTab'
            Save-UiView "narrow-$lang-overview"
            Assert-NarrowView 'OverviewTab','DnsTab','HelpTab','Message','CopyProblem','Subtitle','Power','Tune','Rates'
            Assert-CheckLabel $true
            Assert-UiAiRoutes $trial.active
            $message = Get-UiElement 'Message'
            $power = Get-NarrowBounds (Get-UiElement 'Power')
            $rates = Get-NarrowBounds (Get-UiElement 'Rates')
            if ($message.Text -cne $trial.error -or $message.ActualHeight -lt 1.7 * $message.FontSize -or
                $rates.Right -gt $power.Left + 1 -or (Get-UiElement 'Subtitle').Text -notmatch 'YouTube.+Discord') {
                throw "Error text did not wrap, routes are missing or traffic overlaps the switch in $lang."
            }

            $trial.error = ''
            $render.Invoke($desktop, $null)
            $results = Get-UiElement 'Results'
            $expander = $results.Children[0]
            $expander.IsExpanded = $true
            $window.UpdateLayout()
            $top = $results.TranslatePoint([System.Windows.Point]::new(0,0), $scroll).Y
            $scroll.ScrollToVerticalOffset($scroll.VerticalOffset + $top - 22)
            Save-UiView "narrow-$lang-results"
            Assert-NarrowView 'AiHealth','DiscordHealth','YoutubeHealth'
            if (-not $expander.IsExpanded -or $expander.Content.Children.Count -ne 9) {
                throw "Missing expanded HTTPS results in $lang."
            }
            # Nine expanded rows can be taller than the viewport. Check both
            # edges after scrolling rather than expecting them all at once.
            foreach ($index in 0,8) {
                $row = $expander.Content.Children[$index]
                $row.BringIntoView()
                Invoke-UiEvents
                $window.UpdateLayout()
                $rect = Get-NarrowBounds $row
                $visible = Get-NarrowBounds $scroll
                if (-not $row.IsVisible -or $rect.Width -le 0 -or $rect.Height -le 0 -or
                    $rect.Left -lt $visible.Left - 1 -or $rect.Right -gt $visible.Right + 1 -or
                    $rect.Top -lt $visible.Top - 1 -or $rect.Bottom -gt $visible.Bottom + 1) {
                    throw "Expanded result $index cannot be viewed in $lang, row $rect, scroll $visible."
                }
            }

            # With all services selected the network-change action should be
            # visible immediately at the default desktop size.
            $window.Width = 1068
            $window.Height = 815
            $type.GetField('networkChanged', $flags).SetValue($desktop, $true)
            $render.Invoke($desktop, $null)
            $scroll.ScrollToTop()
            Save-UiView "ai-change-$lang"
            Assert-NarrowView 'Notice','Message','Check'
            Assert-UiButton 'Check'
            Assert-CheckLabel $false
            if ($results.Children.Count -ne 9 -or (Get-UiElement 'AiHealth').Text -match 'HTTPS') {
                throw 'Stale addresses or AI counter after a network change.'
            }
            $type.GetField('networkChanged', $flags).SetValue($desktop, $false)
            $window.Width = $window.MinWidth
            $window.Height = 700

            $type.GetField('pingCancelled', $flags).SetValue($desktop, $false)
            $type.GetMethod('FinishPings', $flags).Invoke($desktop, $null)
            # Exercise the longest provider name and the unsaved draft notice.
            # Suppress the selection handler and never press Test or Apply.
            $type.GetField('syncingDns', $flags).SetValue($desktop, $true)
            $rows['ai'].Server.SelectedValue = 'uncensored'
            Invoke-UiButton 'DnsTab'
            $first = (Get-UiElement 'Zones').Children[0].Child.Children
            $detail = $first | Where-Object { $_ -is [System.Windows.Controls.StackPanel] }
            $detail.Children[0].IsExpanded = $true
            Save-UiView "narrow-$lang-dns"
            Assert-NarrowView 'DnsPing','AutoAll','DnsPrompt','DnsJump','PingGrid','PingTime'
            if ($grid.Children.Count -ne 9) { throw "Missing DNS latency tiles in $lang." }
            # A cancelled retry retains the last measurement. Changing
            # language redraws its tiles without resetting the timestamp.
            $type.GetField('pingCancelled', $flags).SetValue($desktop, $true)
            (Get-UiElement 'PingTime').Text = 'DNS 12:34:56'
            $grid.Children.Clear()
            $type.GetMethod('DrawPingTiles', $flags).Invoke($desktop, $null)
            if ($grid.Children.Count -ne 9 -or (Get-UiElement 'PingTime').Text -cne 'DNS 12:34:56' -or
                ($lang -eq 'en' -and $grid.Children[2].Child.Children[2].Children[1].Text -cne 'No response')) {
                throw "A cancelled ping prevented redisplay of existing measurements in $lang."
            }
            $detail.Children[0].IsExpanded = $false
            $rows['ai'].Server.SelectedValue = $draft['ai']
            $type.GetField('syncingDns', $flags).SetValue($desktop, $original.syncingDns)
            $type.GetField('state', $flags).SetValue($desktop, $current)
            $type.GetField('pingNetwork', $flags).SetValue($desktop, $original.pingNetwork)
            foreach ($name in $checked.Keys) { (Get-UiElement $name).IsChecked = $checked[$name] }
            Invoke-UiButton 'OverviewTab'
        }
    }
    finally {
        $type.GetField('state', $flags).SetValue($desktop, $original.state)
        Set-UiLanguage $false
        $timer.Stop()
        $window.Width = $width
        $window.Height = $height
        $grid.Children.Clear()
        foreach ($tile in $tiles) { $null = $grid.Children.Add($tile) }
        (Get-UiElement 'PingTime').Text = $stamp
        foreach ($name in $checked.Keys) { (Get-UiElement $name).IsChecked = $checked[$name] }
        $type.GetField('syncingDns', $flags).SetValue($desktop, $true)
        foreach ($id in $draft.Keys) { $rows[$id].Server.SelectedValue = $draft[$id] }
        foreach ($key in $original.Keys) { $type.GetField($key, $flags).SetValue($desktop, $original[$key]) }
        $type.GetField('reportKey', $flags).SetValue($desktop, $null)
        Invoke-UiButton 'OverviewTab'
        $scroll.ScrollToVerticalOffset($offset)
        Invoke-UiEvents
        $type.GetMethod('Schedule', $flags).Invoke($desktop, $null)
    }
    Write-Host 'Narrow Russian and English views passed with synthetic HTTPS and DNS results.'
}
