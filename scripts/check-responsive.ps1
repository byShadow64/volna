# Called on the initial Overview. Exercise the live page layout and navigation.
# The active profile, HTTPS reports and DNS replies below live in WPF alone.
function Test-ResponsiveUI {
    $flags = [Reflection.BindingFlags]'NonPublic, Instance'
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
    # Newer packages carry the catalog in the core snapshot. Older packages
    # only expose their choices through the WPF selectors.
    $dynamicCatalog = $null -ne $original.state.GetType().GetProperty('dnsProviders')
    $providers = @($rows['ai'].Server.Items | Where-Object { $_.Key -notin 'off','auto' } | ForEach-Object { $_.Key })
    $pingTarget = if ($dynamicCatalog) { 'PingSummary' } else { 'PingGrid' }
    if ($dynamicCatalog) {
        $catalog = $original.state.dnsProviders
        if (-not $catalog -or $providers.Count -ne $catalog.Length -or
            (Compare-Object $catalog.id $providers)) { throw 'The selector differs from the core DNS catalog.' }
    }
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
    function Assert-Reachable([string[]]$names) {
        foreach ($name in $names) {
            $item = Get-UiElement $name
            $item.BringIntoView()
            Invoke-UiEvents
            $window.UpdateLayout()
            Assert-NarrowView $name
            $rect = Get-NarrowBounds $item
            $viewport = Get-NarrowBounds $scroll
            if ($rect.Top -lt $viewport.Top - 1 -or $rect.Bottom -gt $viewport.Bottom + 1 -or
                $scroll.ScrollableWidth -gt 1) {
                throw "Cannot scroll to $name in $lang, bounds $rect, viewport $viewport."
            }
        }
    }
    function Test-CompactPages {
        $fit = $type.GetMethod('FitToArea', [Reflection.BindingFlags]'NonPublic, Static')
        $minimum = [System.Windows.Size]::new(790,480)
        $originalMin = [System.Windows.Size]::new($window.MinWidth,$window.MinHeight)
        $size = [System.Windows.Size]::new($window.Width,$window.Height)
        $canAnimate = $type.GetField('motionAvailable', $flags).GetValue($desktop)
        $motion = $type.GetMethod('ConfigureMotion', $flags)
        $dark = $type.GetField('dark', $flags)
        $initialDark = $dark.GetValue($desktop)
        try {
            # Test final geometry without sampling a transition halfway through.
            $motion.Invoke($desktop, @($false))
            foreach ($useDark in $false,$true) {
                if ($dark.GetValue($desktop) -ne $useDark) { Invoke-UiButton 'Theme' }
                foreach ($area in @(
                    [System.Windows.Size]::new(660,700)
                    [System.Windows.Size]::new(790,480)
                    [System.Windows.Size]::new(899,719)
                    [System.Windows.Size]::new(900,720)
                )) {
                    $fit.Invoke($null, @($window, $minimum, $area, $area))
                    Invoke-UiButton 'OverviewTab'
                    Assert-NarrowView 'OverviewTab','ProfilesTab','DiagnosticsTab','DnsTab','Theme','HelpTab'
                    $stage = (Get-UiElement 'DialStage').ActualHeight
                    if (($stage -lt 200) -ne ($window.ActualHeight -lt 720) -or
                        $stage -ne (Get-UiElement 'WaveStage').ActualHeight) {
                        throw "Power dial and wave are misaligned at $area."
                    }
                    $previous = 0
                    foreach ($tab in 'Overview','Profiles','Dns','Diagnostics') {
                        $button = Get-UiElement ($tab + 'Tab')
                        $label = Get-UiElement ($tab + 'MenuLabel')
                        $bounds = Get-NarrowBounds $button
                        if ($label.IsVisible -ne ($window.ActualWidth -ge 900) -or
                            $bounds.Left -lt $previous - 1 -or
                            -not [System.Windows.Automation.AutomationProperties]::GetName($button)) {
                            throw "Menu layout failed for $tab in $lang at $area."
                        }
                        $previous = $bounds.Right
                    }
                    if ($previous -gt (Get-NarrowBounds (Get-UiElement 'Theme')).Left + 1) {
                        throw "Menu overlaps the theme control in $lang at $area."
                    }
                    if ($area.Width -ge 899) { continue }
                    Assert-Reachable 'Power','Tune','Rates','HomeCheck'
                    Invoke-UiButton 'ProfilesTab'
                    Assert-Reachable 'Youtube','Discord','Ai','TuneDns','Profile','AutoCheck','Compare'
                    Invoke-UiButton 'DiagnosticsTab'
                    Assert-Reachable 'TrafficChart','DiagCompare','Check'
                    Assert-CheckLabel $false
                    Invoke-UiButton 'DnsTab'
                    Assert-Reachable 'DnsPing','AutoAll',$pingTarget
                    Invoke-UiButton 'HelpTab'
                    Assert-Reachable 'Motion','Startup','Russian','EnglishUI'
                }
            }
        } finally {
            $window.MinWidth = $originalMin.Width
            $window.MinHeight = $originalMin.Height
            $window.Width = $size.Width
            $window.Height = $size.Height
            if ($dark.GetValue($desktop) -ne $initialDark) { Invoke-UiButton 'Theme' }
            Invoke-UiButton 'OverviewTab'
            $motion.Invoke($desktop, @($canAnimate))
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
    $pings = foreach ($provider in $providers) {
        $passed = switch ($provider) { 'quad9' { 0 } 'uncensored' { 2 } default { 3 } }
        # A partial response is faster than every full response. Verify
        # reliability is ranked ahead of latency, then latency breaks ties.
        $latency = switch ($provider) { 'uncensored' { 1 } 'google' { 8 } default { 1274 } }
        @{provider=$provider; passed=$passed; total=3; ms=$latency}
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
        $window.Width = 790
        $window.Height = 700
        foreach ($lang in 'ru','en') {
            Set-UiLanguage ($lang -eq 'en')
            # Ignore a snapshot poll already awaiting the local core.
            $timer.Stop()
            $generation.SetValue($desktop, [int]($generation.GetValue($desktop) + 1))
            $current = $type.GetField('state', $flags).GetValue($desktop)
            $trial = $json.Deserialize($sample, $current.GetType())
            if ($dynamicCatalog) { $trial.dnsProviders = $current.dnsProviders }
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
            Assert-NarrowView 'OverviewTab','ProfilesTab','DiagnosticsTab','DnsTab','HelpTab','Message','CopyProblem','Subtitle','Power','Tune','Rates'
            $message = Get-UiElement 'Message'
            $hero = Get-NarrowBounds (Get-UiElement 'Hero')
            $power = Get-NarrowBounds (Get-UiElement 'Power')
            $rates = Get-NarrowBounds (Get-UiElement 'Rates')
            if ($message.Text -cne $trial.error -or $message.ActualHeight -lt 1.7 * $message.FontSize -or
                [Math]::Abs($hero.Left + $hero.Right - $power.Left - $power.Right) -gt 2 -or
                $rates.Top -lt $power.Bottom - 1 -or (Get-UiElement 'HomeRows').Children.Count -lt 3) {
                throw "Error text, service list or centered switch layout failed in $lang."
            }

            $trial.error = ''
            Invoke-UiButton 'ProfilesTab'
            Save-UiView "narrow-$lang-profiles"
            Assert-NarrowView 'AiHealth','DiscordHealth','YoutubeHealth'
            Assert-UiAiRoutes $trial.active
            Invoke-UiButton 'DiagnosticsTab'
            Save-UiView "narrow-$lang-diagnostics"
            Assert-NarrowView 'TrafficChart','DiagCompare'
            if ((Get-UiElement 'DetailServices').Children.Count -lt 3) { throw "Missing service details in $lang." }
            Assert-Reachable 'Check'
            Assert-CheckLabel $false
            $header = Get-UiElement 'CheckHeader'
            try {
                foreach ($limit in 389,390) {
                    $header.MaxWidth = $limit
                    $window.UpdateLayout()
                    Assert-CheckLabel ($limit -lt 390)
                }
            } finally {
                $header.ClearValue([System.Windows.FrameworkElement]::MaxWidthProperty)
                $window.UpdateLayout()
            }
            $results = Get-UiElement 'Results'
            $expander = $results.Children[0]
            $expander.IsExpanded = $true
            $window.UpdateLayout()
            $top = $results.TranslatePoint([System.Windows.Point]::new(0,0), $scroll).Y
            $scroll.ScrollToVerticalOffset($scroll.VerticalOffset + $top - 22)
            Save-UiView "narrow-$lang-results"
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
            Invoke-UiButton 'OverviewTab'
            Save-UiView "ai-change-$lang"
            Assert-NarrowView 'Notice','Message','HomeCheck'
            Assert-UiButton 'HomeCheck'
            Invoke-UiButton 'DiagnosticsTab'
            Assert-UiButton 'Check'
            Save-UiView "ai-change-$lang-diagnostics"
            if ($results.Children.Count -ne 9 -or (Get-UiElement 'AiHealth').Text -match 'HTTPS') {
                throw 'Stale addresses or AI counter after a network change.'
            }
            $type.GetField('networkChanged', $flags).SetValue($desktop, $false)
            $window.Width = 790
            $window.Height = 700

            $type.GetField('pingCancelled', $flags).SetValue($desktop, $false)
            $type.GetMethod('FinishPings', $flags).Invoke($desktop, $null)
            Test-CompactPages
            # Exercise the longest provider name and the unsaved draft notice.
            # Suppress the selection handler and never press Test or Apply.
            $type.GetField('syncingDns', $flags).SetValue($desktop, $true)
            $rows['ai'].Server.SelectedValue = 'uncensored'
            Invoke-UiButton 'DnsTab'
            $first = (Get-UiElement 'Zones').Children[0].Child.Children
            $detail = $first | Where-Object { $_ -is [System.Windows.Controls.StackPanel] }
            $detail.Children[0].IsExpanded = $true
            Save-UiView "narrow-$lang-dns"
            Assert-NarrowView 'DnsPing','AutoAll','DnsPrompt','DnsJump',$pingTarget,'PingTime'
            if ($grid.Children.Count -ne $providers.Count) { throw "Missing DNS latency tiles in $lang." }
            if ($dynamicCatalog) {
                if ($grid.Children[0].Tag -ne 'google' -or
                    $grid.Children[$providers.Count - 2].Tag -ne 'uncensored' -or
                    $grid.Children[$providers.Count - 1].Tag -ne 'quad9') {
                    throw "DNS tiles are out of order in $lang."
                }
                # Capture all measured rows, including those below the fold.
                Save-UiView "dns-catalog-$lang" -Element $grid
                $details = Get-UiElement 'PingDetails'
                $details.IsExpanded = $false
                Invoke-UiEvents
                if ($grid.IsVisible) { throw 'The result list did not collapse.' }
                $smart = $catalog | Where-Object { $_.kind -eq 'smart' } | Select-Object -First 1
                if ($smart) {
                    $rows['ai'].Server.SelectedValue = $smart.id
                    $type.GetMethod('RenderDns', $flags).Invoke($desktop, $null)
                    Save-UiView "dns-smart-$lang"
                    Assert-NarrowView 'SmartDnsHint'
                    if ($rows['ai'].Server.SelectedItem.Badge -notmatch 'Smart DNS' -or
                        $rows['ai'].Server.ToolTip -notmatch 'Smart DNS') { throw 'Smart DNS is missing its manual label or disclosure.' }
                    $rows['ai'].Server.SelectedValue = 'auto'
                    $type.GetMethod('RenderDns', $flags).Invoke($desktop, $null)
                    if ((Get-UiElement 'SmartDnsHint').IsVisible) { throw 'Stale Smart DNS notice.' }
                }
                $details.IsExpanded = $true
            }
            # A cancelled retry retains the last measurement. Changing
            # language redraws its tiles without resetting the timestamp.
            $type.GetField('pingCancelled', $flags).SetValue($desktop, $true)
            (Get-UiElement 'PingTime').Text = 'DNS 12:34:56'
            $grid.Children.Clear()
            $type.GetMethod('DrawPingTiles', $flags).Invoke($desktop, $null)
            $offline = if ($dynamicCatalog) {
                [System.Windows.Automation.AutomationProperties]::GetName($grid.Children[$providers.Count - 1])
            } else {
                $grid.Children[2].Child.Children[2].Children[1].Text
            }
            if ($grid.Children.Count -ne $providers.Count -or (Get-UiElement 'PingTime').Text -cne 'DNS 12:34:56' -or
                ($lang -eq 'en' -and $offline -cnotmatch 'No response')) {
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
    Write-Host 'Both themes and languages passed at 660x700, 790x480 and menu breakpoints with synthetic HTTPS and DNS results.'
}
