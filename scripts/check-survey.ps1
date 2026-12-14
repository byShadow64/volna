# Runs on the STA dispatcher in check-desktop.ps1. Keep the actual user
# preference untouched. Exercise the same modal and serializer with a draft.
function Test-Survey([object]$Desktop) {
    $flags = [Reflection.BindingFlags]'NonPublic, Instance'
    $static = [Reflection.BindingFlags]'NonPublic, Static'
    $type = $Desktop.GetType()
    $draftType = $type.GetNestedType('SurveyDraft', [Reflection.BindingFlags]::NonPublic)
    $read = $draftType.GetMethod('Decode', $static)
    $write = $draftType.GetMethod('Encode', $flags)
    $selected = $draftType.GetMethod('Services', $flags)
    $parse = $type.GetMethod('SurveyInput', $static)
    $create = $type.GetMethod('CreateSurvey', $flags)
    $englishClass = $type.Assembly.GetType('Volna.English', $true)
    $language = $englishClass.GetProperty('Enabled')
    $dark = $type.GetField('dark', $flags)
    $oldLanguage = $language.GetValue($null, $null)
    $oldDark = $dark.GetValue($Desktop)
    $record = "youtube`tauto`ndiscord`tvoice`nchatgpt`tapp`nsite:example.com`toff"
    foreach ($bad in "youtube`tapp`nyoutube`tapp", "youtube`tunknown", "site:127.0.0.1`tauto", "site:chatgpt.com`tauto", "hacked`tvoice") {
        if ($null -ne $read.Invoke($null, @($bad))) { throw 'Malformed survey was retained.' }
    }
    foreach ($bad in 'https://user:password@example.com', '192.168.1.1', 'host.local', 'localhost', 'data:text/plain', 'unknown.exe', 'https://example.com:1234') {
        if ($null -ne $parse.Invoke($null, @($bad))) { throw 'A local, non-web or credentialed target was accepted.' }
    }
    foreach ($test in @(@('ChatGPT.exe','chatgpt'), @('https://cdn.discordapp.com/img.jpg','discord'),
                       @('https://EXAMPLE.com/path?secret=1#data','site:example.com'), @('YouTube Music','youtube'))) {
        if ($parse.Invoke($null, @($test[0])) -cne $test[1]) { throw 'Incorrect alias or URL normalization.' }
    }
    $validate = $type.GetMethod('IsPublicSite', $flags)
    foreach ($id in 'site:example.org','site:co.uk','site:example.invalid') {
        $task = $validate.Invoke($Desktop, @($id))
        Wait-UiCondition { $task.IsCompleted } 'local site validation'
        if ($task.GetAwaiter().GetResult() -ne ($id -eq 'site:example.org')) { throw 'Unexpected public site validation.' }
    }

    function Invoke-SurveyAction([string]$Name) {
        $item = $dialog.FindName($Name)
        if (!$item.IsVisible -or !$item.IsEnabled) { throw "Unavailable survey control $Name." }
        $item.RaiseEvent([System.Windows.RoutedEventArgs]::new(
            [System.Windows.Controls.Primitives.ButtonBase]::ClickEvent, $item))
        Invoke-UiEvents
        $dialog.UpdateLayout()
    }

    function Save-SurveyView([string]$FileName) {
        $dialog.UpdateLayout()
        $root = $dialog.FindName('SurveyRoot')
        foreach ($name in 'SurveyTitle','SurveyCount','SurveyDismiss','IssueToggle','SurveyStart') {
            $item = $dialog.FindName($name)
            $origin = $item.TranslatePoint([System.Windows.Point]::new(0,0),$root)
            if (!$item.IsVisible -or $origin.X -lt 0 -or $origin.Y -lt 0 -or
                $item.ActualWidth + $origin.X -gt $root.ActualWidth + 1 -or
                $item.ActualHeight + $origin.Y -gt $root.ActualHeight + 1) {
                throw "Clipped control $name in $FileName."
            }
        }
        $image = [System.Windows.Media.Imaging.RenderTargetBitmap]::new(
            [Math]::Ceiling($root.ActualWidth), [Math]::Ceiling($root.ActualHeight),
            96, 96, [System.Windows.Media.PixelFormats]::Pbgra32)
        $image.Render($root)
        Save-IntroPng $image (Join-Path $outputDir "$FileName.png")
    }

    $motion = $type.GetField('motion', $flags)
    $oldMotion = $motion.GetValue($Desktop)
    $timer = $type.GetField('timer', $flags).GetValue($Desktop)
    $polling = $timer.IsEnabled
    $palette = $type.GetMethod('ApplyPalette', $static)
    $previous = $type.GetField('lastSurvey', $flags)
    $savedDraft = $previous.GetValue($Desktop)
    try {
        $timer.Stop()
        $motion.SetValue($Desktop, $false)
        foreach ($lang in 'ru','en') {
            $language.SetValue($null, ($lang -eq 'en'), $null)
            $dark.SetValue($Desktop, ($lang -eq 'ru'))
            $draft = $read.Invoke($null, @($record))
            if ($write.Invoke($draft, $null) -cne $record) { throw 'Survey did not round-trip.' }
            $dialog = $create.Invoke($Desktop, @($draft))
            $capture = @{ Error = $null }
            $answer = [Action]{
                try {
                    $dialog.UpdateLayout()
                    if (!$dialog.FindName('SurveyDismiss').IsCancel -or
                        ($dialog.Title -match '^What') -ne ($lang -eq 'en')) { throw 'Wrong survey language or Escape action.' }
                    $search = $dialog.FindName('SurveySearch')
                    $search.Text = 'unlisted app'
                    if (!$dialog.FindName('SurveyMessage').IsVisible -or $dialog.FindName('SurveyAdd').IsEnabled) {
                        throw 'Unrecognized application did not request a website.'
                    }
                    $search.Text = 'https://example.org/a?b=c'
                    if ($dialog.FindName('SurveyStart').IsEnabled) { throw 'Tuning could silently discard a new website.' }
                    Invoke-SurveyAction 'SurveyAdd'
                    Wait-UiCondition { $dialog.FindName('SearchBar').IsEnabled } 'custom website addition'
                    if ($selected.Invoke($draft, $null) -notcontains 'site:example.org') { throw 'Lost custom site selection.' }
                    $search.Text = 'GitHub Desktop'
                    Invoke-SurveyAction 'SurveyAdd'
                    if ($selected.Invoke($draft, $null) -notcontains 'github') { throw 'Missing app alias.' }
                    Invoke-SurveyAction 'SurveyAll'
                    if ($selected.Invoke($draft, $null).Count -ne 19) { throw 'Unexpected all-services selection.' }
                    Invoke-SurveyAction 'SurveyNone'
                    if ($dialog.FindName('SurveyStart').IsEnabled) { throw 'Empty survey could start tuning.' }
                    foreach ($appName in 'youtube','discord','chatgpt') {
                        $search.Text = $appName
                        Invoke-SurveyAction 'SurveyAdd'
                    }
                    # Delete both fixture sites from the list as a user would.
                    # The group is rebuilt after each removal.
                    foreach ($domain in 'example.com','example.org') {
                        $group = $dialog.FindName('SurveyTiles').Children[1]
                        $remove = $group.Children[0].Children[0]
                        if ([System.Windows.Automation.AutomationProperties]::GetAutomationId($remove) -cne "Remove-site:$domain") {
                            throw 'Unexpected custom site removal control.'
                        }
                        $remove.RaiseEvent([System.Windows.RoutedEventArgs]::new(
                            [System.Windows.Controls.Primitives.ButtonBase]::ClickEvent, $remove))
                        Invoke-UiEvents
                    }
                    if ($write.Invoke($draft, $null) -match 'site:') { throw 'Removed site was retained in the draft.' }
                    $dialog.FindName('SurveyScroll').ScrollToTop()
                    Invoke-UiEvents
                    Save-SurveyView "survey-$lang"
                    $otherTheme = if ($lang -eq 'ru') { 'light' } else { 'dark' }
                    $palette.Invoke($null, @($dialog, ($otherTheme -eq 'dark'), $false))
                    Invoke-UiEvents
                    Save-SurveyView "survey-$otherTheme-$lang"
                    $palette.Invoke($null, @($dialog, ($lang -eq 'ru'), $false))
                    Invoke-SurveyAction 'IssueToggle'
                    $rows = $dialog.FindName('SurveyIssues').Children
                    if ($rows.Count -ne 3 -or $rows[1].Child.Children[0].SelectedIndex -ne 4) {
                        throw 'Lost voice symptom after changing selection.'
                    }
                    $rows[0].Child.Children[0].SelectedIndex = 3
                    $dialog.Width = 525
                    $dialog.Height = 538
                    Invoke-UiEvents
                    Save-SurveyView "survey-issues-$lang"
                    $dialog.Height = 435
                    Invoke-UiEvents
                    $dialog.UpdateLayout()
                    if ($dialog.FindName('SurveyScroll').ScrollableHeight -le 0) { throw 'Small window lost the symptom scrollbar.' }
                    if (!$write.Invoke($draft, $null).Contains("youtube`tvideo")) { throw 'Symptom was not persisted.' }
                    if ($lang -eq 'en') { Invoke-SurveyAction 'SurveyStart' }
                } catch { $capture.Error = $_ }
                finally { if ($dialog.IsVisible) { $dialog.Close() } }
            }
            $null = $dialog.Dispatcher.BeginInvoke([System.Windows.Threading.DispatcherPriority]::Background, $answer)
            $answer = $dialog.ShowDialog()
            if ($null -ne $capture.Error) { throw $capture.Error }
            if (($answer -eq $true) -ne ($lang -eq 'en')) { throw 'Survey confirmation or cancellation failed.' }
        }

        # Exercise the actual launch buttons and repeated tuning. Cancel edits to a saved
        # in-memory example without writing preferences or starting any probes.
        $previous.SetValue($Desktop, $read.Invoke($null, @($record)))
        $choices = [object[]]::new(1)
        $choices[0] = [string[]]@('youtube','discord','chatgpt','ai')
        $issues = $type.GetMethod('SurveySymptoms', $flags).Invoke($Desktop, $choices)
        # 1.1 passes the default YouTube symptom explicitly to include the player.
        $player = $type.Assembly.GetName().Version -ge [Version]'1.1.0.0'
        if ($issues.Count -ne (2 + [int]$player) -or ($player -and $issues['youtube'] -ne 'auto') -or
            $issues['discord'] -ne 'voice' -or $issues['chatgpt'] -ne 'app') {
            throw 'Lost or incorrectly propagated a service symptom.'
        }
        $newDraft = $type.GetMethod('NewSurvey', $flags)
        $manual = $newDraft.Invoke($Desktop, @([string[]]@('discord','ai','site:example.net'), $false))
        if (($selected.Invoke($manual, $null) -join ',') -cne 'discord,ai,site:example.net' -or
            !$write.Invoke($manual, $null).Contains("discord`tvoice")) {
            throw 'Manual service editing lost a checkbox or reused a different AI symptom.'
        }
        $current = $type.GetMethod('Selected', $flags).Invoke($Desktop, $null)
        $manualCount = $current.Count
        if ($current -contains 'ai') { $manualCount += 4 }
        $language.SetValue($null, $true, $null)
        foreach ($entryPoint in 'Tune','ChooseServices','Tune') {
            $capture = @{ Error = $null; Shown = $false }
            $dismiss = [Action]{
                $dialog = $window.OwnedWindows[0]
                try {
                    $expected = if ($entryPoint -eq 'ChooseServices') { $manualCount } else { 3 }
                    if ($dialog.FindName('SurveyCount').Text -notmatch "\s$expected$") { throw 'Incorrect initial choices.' }
                    if ($entryPoint -eq 'ChooseServices' -and $dialog.FindName('SurveyStart').Content -cne 'Save') {
                        throw 'Manual service editing was presented as an automatic tune.'
                    }
                    Invoke-SurveyAction 'SurveyNone'
                    $capture.Shown = $true
                } catch { $capture.Error = $_ }
                finally { if ($dialog.IsVisible) { $dialog.Close() } }
            }
            $null = $dispatcher.BeginInvoke([System.Windows.Threading.DispatcherPriority]::Background, $dismiss)
            Invoke-UiButton $entryPoint
            if ($null -ne $capture.Error) { throw $capture.Error }
            if (!$capture.Shown -or $write.Invoke($previous.GetValue($Desktop), $null) -cne $record) {
                throw 'Missing survey or unexpected change after dismissal.'
            }
        }
    } finally {
        $previous.SetValue($Desktop, $savedDraft)
        $language.SetValue($null, $oldLanguage, $null)
        $dark.SetValue($Desktop, $oldDark)
        $motion.SetValue($Desktop, $oldMotion)
        if ($polling) { $timer.Start() }
    }
    Write-Host 'Survey selection, symptoms, aliases, URL privacy, public suffixes, both themes and languages passed.'
}
