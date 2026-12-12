# The smoke test delegates to the same switch as the settings page but does
# not store a preference in the Windows account running these tests.
function Set-UiLanguage([bool]$English) {
    $method = $type.GetMethod('SetLanguage', [Reflection.BindingFlags]'NonPublic, Instance')
    $task = $method.Invoke($desktop, @($English, $false))
    Wait-UiCondition { $task.IsCompleted } 'a language switch'
    $null = $task.GetAwaiter().GetResult()
    Invoke-UiEvents
    $window.UpdateLayout()
    if (-not (Get-UiElement 'Pages').IsEnabled -or ($window.Title -eq 'Volna') -ne $English) {
        throw "Language switch failed. $((Get-UiElement 'Message').Text)"
    }
}

function Save-ServiceViews([string]$Suffix) {
    Invoke-UiButton 'ProfilesTab'
    foreach ($name in 'BrowserMode','SystemMode','EditServices','TuneDns','AutoCheck','Compare') {
        Assert-UiButton $name
    }
    if ((Get-UiElement 'Hero').IsVisible -or (Get-UiElement 'DiagnosticsHead').IsVisible) {
        throw 'Overlapping content on the profiles page.'
    }
    Save-UiView "profiles$Suffix"
    Invoke-UiButton 'DiagnosticsTab'
    foreach ($name in 'Check','DiagCompare') { Assert-UiButton $name }
    if (-not (Get-UiElement 'ResultsPanel').IsVisible -or (Get-UiElement 'ProfilesPanel').IsVisible -or
        -not (Get-UiElement 'TrafficChart').IsVisible -or (Get-UiElement 'Hero').IsVisible) {
        throw 'Incorrect diagnostics page.'
    }
    Save-UiView "diagnostics$Suffix"
    Invoke-UiButton 'OverviewTab'
}

function Test-EnglishLayout {
    Save-ServiceViews ''
    # Copy feedback replaces the dynamic resource with a local value.
    # Exercise language refresh without touching the user's clipboard.
    $copy = Get-UiElement 'CopyPac'
    $originalCopy = $copy.Content
    $copy.Content = 'temporary copy feedback'
    Set-UiLanguage $true
    if ($copy.Content -cne 'Copy PAC' -or (Get-UiElement 'PowerLabel').Text -cne 'Enable' -or
        (Get-UiElement 'Profile').SelectedItem.name -cne 'Standard' -or
        (Get-UiElement 'TuneDnsHint').Text -notmatch 'Browser') {
        throw 'Missing localized overview or profile names.'
    }
    Wait-UiCondition { (Get-UiElement 'DownloadRate').Text -match '[0-9]' } 'English network counters'
    Save-UiView 'panel-en'
    Save-ServiceViews '-en'
    Invoke-UiButton 'DnsTab'
    Save-UiView 'dns-en'
    Invoke-UiButton 'HelpTab'
    Assert-UiButton 'EnglishUI'
    Assert-UiButton 'Russian'
    Save-UiView 'settings-en'
    Invoke-UiButton 'OverviewTab'
    Invoke-UiButton 'Theme'
    Wait-UiCondition { (Get-UiElement 'UploadRate').Text -match '[0-9]' } 'English upload counter'
    Save-UiView 'dark-en'
    Save-ServiceViews '-dark-en'
    Invoke-UiButton 'Theme'
    Set-UiLanguage $false
    if ($copy.Content -cne $originalCopy) { throw 'The PAC button did not return to Russian.' }
    Write-Host 'English and Russian interface switching and profile names passed.'
}

function Assert-UiAiRoutes($Selection, [switch]$Preview, [switch]$Stopped) {
    $nameOf = $type.GetMethod('NameOf', [Reflection.BindingFlags]'NonPublic, Instance')
    $routes = $Selection.routes
    $sites = [ordered]@{
        ai = 'ChatGPT'; 'ai-claude' = 'Claude'; 'ai-gemini' = 'Gemini'
        'ai-studio' = 'Google AI Studio'; 'ai-perplexity' = 'Perplexity'
    }
    # The subtitle follows the active selection. Only a selected smart plan
    # should show the same details in the profile editor.
    $live = [string](Get-UiElement 'Subtitle').ToolTip
    $text = if ($Stopped) { (Get-UiElement 'AiRouteDetails').Text } else { $live }
    if ((Get-UiElement 'AiRoutes').IsVisible -ne [bool]$Preview -or
        ($Stopped -and $live) -or ($Preview -and ((Get-UiElement 'AiRouteDetails').Text -cne $text -or
            (Get-UiElement 'Ai').ToolTip -cne $text))) {
        throw 'Incorrect active or preview AI route information.'
    }
    $details = ($text -split '\r?\n\r?\n', 2)[0] -split '\r?\n'
    if ($details.Count -ne $sites.Count) { throw 'Expected a separate entry for each AI site.' }
    $i = 0
    foreach ($id in $sites.Keys) {
        $route = if ($routes.ContainsKey($id)) { $routes[$id] } else { $routes['ai'] }
        $profile = $nameOf.Invoke($desktop, @($route))
        $line = $details[$i++] -replace '\s+', ' '
        if (-not $line.Contains($sites[$id]) -or -not $line.Contains($profile)) {
            throw "Incorrect AI route for $id. Expected $profile, got $line."
        }
    }
}

function Test-MixedAiProfile([string]$Address) {
    # Feed the chooser a generated plan. Use the actual Apply button, local
    # core and PAC but never contact an external site or a DNS provider.
    $flags = [Reflection.BindingFlags]'NonPublic, Instance'
    $field = $type.GetField('plan', $flags)
    $saved = $field.GetValue($desktop)
    $choose = $type.GetMethod('Choose', $flags)
    $json = [System.Web.Script.Serialization.JavaScriptSerializer]::new()
    $data = '{"profile":"smart-browser","services":["youtube","discord","ai"],"routes":{"youtube":"local","discord":"local","ai":"local","ai-claude":"direct","ai-studio":"direct"}}'
    $plan = $json.Deserialize($data, $field.FieldType)
    try {
        (Get-UiElement 'Ai').IsChecked = $true
        Invoke-UiButton 'Ai'
        $field.SetValue($desktop, $plan)
        $choose.Invoke($desktop, @($true, 'smart-browser'))
        Invoke-UiButton 'ApplyProfile'
        Wait-UiCondition { (Get-UiElement 'Power').IsEnabled } 'per-site AI profile'
        foreach ($english in $true, $false) {
            Set-UiLanguage $english
            $current = $type.GetField('state', $flags).GetValue($desktop).active
            if ($current.profile -ne 'smart-browser' -or $current.routes.Count -ne $plan.routes.Count -or
                (Get-UiElement 'Profile').SelectedItem.id -ne $current.profile -or
                (Get-UiElement 'Pac').Text -ne $Address -or (Get-UiElement 'ApplyProfile').IsVisible) {
                throw 'Changing language lost the applied mixed AI profile.'
            }
            foreach ($id in $plan.routes.Keys) {
                if ($current.routes[$id] -ne $plan.routes[$id]) { throw "Lost route $id in the active profile." }
            }
            Assert-UiAiRoutes $current -Preview
            $expander = Get-UiElement 'AiRoutes'
            $expander.IsExpanded = $true
            $window.UpdateLayout()
            (Get-UiElement 'AiRouteDetails').BringIntoView()
            $suffix = if ($english) { 'en' } else { 'ru' }
            Save-UiView "ai-routes-$suffix"
            $expander.IsExpanded = $false
        }
        $body = $http.GetStringAsync($Address).GetAwaiter().GetResult()
        $routed = ConvertFrom-Json -InputObject ([regex]::Match($body, '\bdomains\s*=\s*(\[[^\]]*\])').Groups[1].Value)
        $direct = ConvertFrom-Json -InputObject ([regex]::Match($body, '\bdirect\s*=\s*(\[[^\]]*\])').Groups[1].Value)
        foreach ($hostName in 'chatgpt.com','gemini.google.com','perplexity.ai','youtube.com','discord.com') {
            if ($routed -notcontains $hostName -or $direct -contains $hostName) { throw "Lost PAC route for $hostName." }
        }
        foreach ($hostName in 'claude.ai','anthropic.com','aistudio.google.com','generativelanguage.googleapis.com') {
            if ($direct -notcontains $hostName -or $routed -contains $hostName) { throw "Lost PAC exclusion for $hostName." }
        }
    }
    finally {
        $field.SetValue($desktop, $saved)
        $choose.Invoke($desktop, @($true, 'local'))
        (Get-UiElement 'Scroll').ScrollToTop()
    }
}

function Test-AIProfile {
    (Get-UiElement 'Ai').IsChecked = $true
    Invoke-UiButton 'Ai'
    Invoke-UiButton 'ApplyProfile'
    Wait-UiCondition { (Get-UiElement 'Power').IsEnabled } 'AI and Discord activation'
    $activePac = (Get-UiElement 'Pac').Text
    if (-not $activePac -or $pac -ne $activePac) { throw 'Changing AI lost the running browser profile.' }
    $scriptText = $http.GetStringAsync($activePac).GetAwaiter().GetResult()
    $aiDomains = 'chatgpt.com','claude.ai','gemini.google.com','aistudio.google.com','perplexity.ai'
    foreach ($domain in $aiDomains + @('discord.com','youtube.com')) {
        if (-not $scriptText.Contains($domain)) { throw "Missing $domain from combined profile." }
    }
    if ((Get-UiElement 'AiRoutes').IsVisible) { throw 'Standard profile has spurious per-site routes.' }
    Set-UiLanguage $true
    Invoke-UiButton 'OverviewTab'
    $aiRow = @((Get-UiElement 'HomeRows').Children | Where-Object { $_.Tag -eq 'ai' })
    if ((Get-UiElement 'Pac').Text -ne $activePac -or (Get-UiElement 'PowerLabel').Text -cne 'Stop' -or
        -not (Get-UiElement 'Subtitle').IsVisible -or -not (Get-UiElement 'Ai').IsChecked -or
        $aiRow.Count -ne 1 -or [Windows.Automation.AutomationProperties]::GetName($aiRow[0]) -notmatch '^AI') {
        throw 'Changing language disrupted the combined profile.'
    }
    Set-UiLanguage $false
    Invoke-UiButton 'ProfilesTab'
    (Get-UiElement 'Ai').IsChecked = $false
    Invoke-UiButton 'Ai'
    Invoke-UiButton 'ApplyProfile'
    Wait-UiCondition { (Get-UiElement 'Power').IsEnabled } 'AI deselection'
    $scriptText = $http.GetStringAsync($activePac).GetAwaiter().GetResult()
    foreach ($domain in $aiDomains) {
        if ($scriptText.Contains($domain)) { throw "AI route remained after deselection: $domain." }
    }
    if ((Get-UiElement 'AiRoutes').IsVisible) { throw 'The inactive AI route list stayed visible.' }
    Write-Host 'Combined AI profile, live PAC, service edits and language switching passed.'
}
