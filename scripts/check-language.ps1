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

function Test-EnglishLayout {
    Set-UiLanguage $true
    if ((Get-UiElement 'PowerLabel').Text -cne 'Enable' -or
        (Get-UiElement 'Profile').SelectedItem.name -cne 'Standard' -or
        (Get-UiElement 'TuneDnsHint').Text -notmatch 'Browser') {
        throw 'Missing localized overview or profile names.'
    }
    Wait-UiCondition { (Get-UiElement 'DownloadRate').Text -match '[0-9]' } 'English network counters'
    Save-UiView 'panel-en'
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
    Invoke-UiButton 'Theme'
    Set-UiLanguage $false
    Write-Host 'English and Russian interface switching and profile names passed.'
}

function Test-AIProfile {
    (Get-UiElement 'Ai').IsChecked = $true
    Invoke-UiButton 'Ai'
    Invoke-UiButton 'ApplyProfile'
    Wait-UiCondition { (Get-UiElement 'Power').IsEnabled } 'AI and Discord activation'
    $activePac = (Get-UiElement 'Pac').Text
    if (-not $activePac -or $pac -ne $activePac) { throw 'Changing AI lost the running browser profile.' }
    $scriptText = $http.GetStringAsync($activePac).GetAwaiter().GetResult()
    foreach ($domain in 'chatgpt.com','claude.ai','discord.com','youtube.com') {
        if (-not $scriptText.Contains($domain)) { throw "Missing $domain from combined profile." }
    }
    Set-UiLanguage $true
    if ((Get-UiElement 'Pac').Text -ne $activePac -or (Get-UiElement 'PowerLabel').Text -cne 'Stop' -or
        (Get-UiElement 'Subtitle').Text -notmatch 'AI' -or -not (Get-UiElement 'Ai').IsChecked) {
        throw 'Changing language disrupted the combined profile.'
    }
    Set-UiLanguage $false
    (Get-UiElement 'Ai').IsChecked = $false
    Invoke-UiButton 'Ai'
    Invoke-UiButton 'ApplyProfile'
    Wait-UiCondition { (Get-UiElement 'Power').IsEnabled } 'AI deselection'
    if ($http.GetStringAsync($activePac).GetAwaiter().GetResult().Contains('chatgpt.com')) {
        throw 'AI remained routed after deselection.'
    }
    Write-Host 'Combined AI, YouTube and Discord profile and live language switch passed.'
}
