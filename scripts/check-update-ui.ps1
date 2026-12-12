function Test-UpdateUI {
    # Resolve the desktop broker without calling ShellExecute or starting anything.
    $static = [Reflection.BindingFlags]'Static,NonPublic'
    if (Get-Process explorer -ErrorAction SilentlyContinue) {
        $shell = $type.GetMethod('DesktopShell', $static).Invoke($null, $null)
        if ($null -eq $shell) { throw 'Explorer did not provide a desktop shell.' }
        Write-Host 'Explorer desktop shell available for standard-user updates.'
    }
    $fields = @{}
    foreach ($name in 'updateRestricted', 'manualOffer', 'preparedLink', 'updateRequest', 'deferredOffer') {
        $fields[$name] = $type.GetField($name, $flags)
    }
    $refresh = $type.GetMethod('RefreshUpdateLabel', $flags)
    $updateTimer = $type.GetField('updateTimer', $flags).GetValue($desktop)
    # A previous request owns its cancellation source until its callback runs.
    Wait-UiCondition { $null -eq $fields.updateRequest.GetValue($desktop) } 'an existing update request'
    $saved = @{}
    foreach ($name in $fields.Keys) { $saved[$name] = $fields[$name].GetValue($desktop) }
    $timerEnabled = $updateTimer.IsEnabled
    $interval = $updateTimer.Interval
    $automatic = Get-UiElement 'AutoUpdate'
    $originalAuto = $automatic.IsChecked
    $schedule = $type.GetMethod('ScheduleUpdateCheck', $flags)
    $status = Get-UiElement 'UpdateStatus'
    $originalText = $status.Text
    $rights = Get-UiElement 'Rights'
    $rightsVisibility = $rights.Visibility
    $tab = Get-UiElement 'HelpTab'
    $dot = Get-UiElement 'UpdateDot'
    $header = Get-UiElement 'HeaderUpdate'
    $badge = Get-UiElement 'VersionBadge'
    $check = Get-UiElement 'CheckUpdate'
    $now = Get-UiElement 'UpdateNow'
    $updateRu = [Regex]::Unescape('\u041e\u0431\u043d\u043e\u0432\u0438\u0442\u044c')
    $cancelRu = [Regex]::Unescape('\u041e\u0442\u043c\u0435\u043d\u0438\u0442\u044c')
    $checkRu = [Regex]::Unescape('\u041f\u0440\u043e\u0432\u0435\u0440\u0438\u0442\u044c')
    $installRu = [Regex]::Unescape('\u0423\u0441\u0442\u0430\u043d\u043e\u0432\u0438\u0442\u044c')
    $laterRu = [Regex]::Unescape('\u041f\u043e\u0437\u0436\u0435')
    $downloadRu = [Regex]::Unescape('\u0417\u0430\u0433\u0440\u0443\u0437\u0438\u0442\u044c')
    $autoUpdateRu = [Regex]::Unescape('\u0410\u0432\u0442\u043e\u043e\u0431\u043d\u043e\u0432\u043b\u0435\u043d\u0438\u0435')
    $running = $assembly.GetName().Version
    $version = '{0}.{1}.{2}' -f $running.Major, $running.Minor, ($running.Build + 1)
    $prompt = Get-UiElement 'UpdatePrompt'
    # This non-connected stand-in changes presentation only. Never invoke
    # installation, dismissal or deferral with a simulated worker.
    $mock = [Runtime.Serialization.FormatterServices]::GetUninitializedObject($assembly.GetType('Volna.UpdateLink',$true))
    function Set-UpdatePreview([bool]$Restricted, $Offer, [bool]$Ready) {
        $fields.updateRestricted.SetValue($desktop, $Restricted)
        $fields.manualOffer.SetValue($desktop, $Offer)
        $fields.preparedLink.SetValue($desktop, $null)
        if ($Ready) { $fields.preparedLink.SetValue($desktop, $mock) }
        $fields.updateRequest.SetValue($desktop, $null)
        $rights.Visibility = if ($Restricted) { 'Visible' } else { 'Collapsed' }
        $refresh.Invoke($desktop, $null)
        Invoke-UiEvents
        $window.UpdateLayout()
    }

    function Assert-UpdateOptions([bool]$English) {
        $updateText = if ($English) { 'Auto-update' } else { $autoUpdateRu }
        foreach ($restricted in $false, $true) {
            Set-UpdatePreview $restricted $null $false
            if ($automatic.Content -cne $updateText -or !$automatic.IsEnabled) {
                throw "Incorrect update options or translation (English=$English, restricted=$restricted)."
            }
            foreach ($checks in $false, $true) {
                $automatic.IsChecked = $checks
                $refresh.Invoke($desktop, $null)
                if ($updateTimer.IsEnabled -or $null -ne $fields.updateRequest.GetValue($desktop)) {
                    throw 'Refreshing update preferences triggered a background check.'
                }
                $schedule.Invoke($desktop, @([double]3600))
                if ($updateTimer.IsEnabled -ne $checks) { throw 'Incorrect release check schedule.' }
                $updateTimer.Stop()
            }
        }
    }

    function Assert-UpdateMarker {
        $icon = Get-UiElement 'HelpIcon'
        $ring = $dot.TransformToVisual($tab).TransformBounds([System.Windows.Rect]::new($dot.RenderSize))
        $glyph = $icon.TransformToVisual($tab).TransformBounds([System.Windows.Rect]::new($icon.RenderSize))
        if (-not $dot.IsVisible -or -not $icon.IsVisible -or
            $ring.Width -lt 10.5 -or $ring.Width -gt 12.5 -or [Math]::Abs($ring.Width - $ring.Height) -gt 0.5 -or
            -not ([System.Windows.Rect]::new($tab.RenderSize)).Contains($ring) -or
            ($ring.Left + $ring.Right) -le ($glyph.Left + $glyph.Right) -or
            ($ring.Top + $ring.Bottom) -ge ($glyph.Top + $glyph.Bottom)) {
            throw "Update marker is missing or misaligned. Button=$($tab.RenderSize), marker=$ring, icon=$glyph."
        }
    }

    $updateTimer.Stop()
    try {
        Invoke-UiButton 'HelpTab'
        Assert-UpdateOptions $false
        Set-UiLanguage $true
        Assert-UpdateOptions $true
        Set-UiLanguage $false
        if ($automatic.Content -cne $autoUpdateRu) { throw 'Auto-update was not translated back.' }
        Invoke-UiButton 'OverviewTab'
        if ($dot.IsVisible -or $header.IsVisible -or -not $badge.IsVisible) { throw 'Unexpected idle update notice.' }
        $origin = $tab.TranslatePoint([System.Windows.Point]::new(0,0), $window)
        Set-UpdatePreview $true $version $false
        Assert-UiButton 'HeaderUpdate'
        Assert-UpdateMarker
        $position = $tab.TranslatePoint([System.Windows.Point]::new(0,0), $window)
        if ([Math]::Abs($origin.X - $position.X) -gt 0.5 -or [Math]::Abs($origin.Y - $position.Y) -gt 0.5) {
            throw "The update marker moved HelpTab from $origin to $position."
        }
        $label = $header.Content.Children | Where-Object { $_ -is [System.Windows.Controls.TextBlock] }
        if ($badge.IsVisible -or $label.Text -cne $updateRu) { throw 'Missing Russian header update button.' }
        Invoke-UiButton 'HelpTab'
        Assert-UiButton 'UpdateNow'
        if ($header.IsVisible -or $now.Content -cne $downloadRu -or -not $status.Text.Contains($version)) {
            throw 'The offered release is missing from Russian settings.'
        }
        Set-UpdatePreview $true $version $true
        if ($prompt.IsVisible -or $now.Content -cne $installRu -or $check.Content -cne $laterRu) {
            throw 'Settings must show both update choices without a popup.'
        }
        Save-UiView 'update'
        Set-UpdatePreview $true $version $false
        Assert-UpdateMarker
        Invoke-UiButton 'OverviewTab'
        Invoke-UiButton 'Theme'
        Wait-UiCondition { (Get-UiElement 'DownloadRate').Text -match '[0-9]' } 'traffic under update header'
        Save-UiView 'update-header'
        $progress = $type.GetMethod('CreateProgressDialog', $flags).Invoke($desktop, @($version))
        try {
            $progress.Show()
            Set-UpdatePreview $true $version $true
            if ($prompt.IsVisible) { throw 'Prompt overlapped an owned dialog.' }
            $progress.UpdateLayout()
            $root = $progress.FindName('DialogRoot')
            if (!$progress.FindName('Question').Text.Contains($version) -or
                $progress.FindName('SendToTray').IsVisible -or !$progress.FindName('StopAndExit').IsVisible) {
                throw 'Expected a cancellable progress dialog with the selected version.'
            }
            $frame = [System.Windows.Media.Imaging.RenderTargetBitmap]::new(
                [Math]::Ceiling($root.ActualWidth), [Math]::Ceiling($root.ActualHeight),
                96, 96, [System.Windows.Media.PixelFormats]::Pbgra32)
            $frame.Render($root)
            Save-IntroPng $frame (Join-Path $outputDir 'update-progress.png')
        } finally { $progress.Close() }
        $refresh.Invoke($desktop, $null)
        Wait-UiCondition { $prompt.IsVisible } 'update prompt after another dialog'
        Assert-UiButton 'InstallOffer'
        Assert-UiButton 'LaterOffer'
        if ((Get-UiElement 'InstallOffer').Content -cne $installRu -or
            (Get-UiElement 'LaterOffer').Content -cne $laterRu -or (Get-UiElement 'Root').IsHitTestVisible) {
            throw 'Unlocalized update choices or unblocked background.'
        }
        Save-UiView 'update-dialog-dark'
        $window.Hide()
        if ($prompt.IsVisible -or $prompt.Visibility -ne 'Collapsed') { throw 'Update prompt remained open in the tray.' }
        $window.Show()
        Wait-UiCondition { $prompt.IsVisible } 'update prompt after restore'
        Set-UpdatePreview $false $version $false
        if (!(Get-UiElement 'Root').IsHitTestVisible) { throw 'Lost worker left desktop blocked.' }
        Invoke-UiButton 'Theme'
        Set-UiLanguage $true
        if ($label.Text -cne 'Update' -or -not $header.IsVisible -or $badge.IsVisible) {
            throw 'Missing English header update button.'
        }
        Invoke-UiButton 'HelpTab'
        Set-UpdatePreview $false $version $true
        Assert-UiButton 'UpdateNow'
        if ($header.IsVisible -or $now.Content -cne 'Install' -or $check.Content -cne 'Later' -or
            -not $status.Text.Contains($version)) { throw 'Incorrect pending update in English settings.' }
        Save-UiView 'update-en'
        Assert-UpdateMarker
        Invoke-UiButton 'OverviewTab'
        if (!$prompt.IsVisible -or (Get-UiElement 'InstallOffer').Content -cne 'Install' -or
            (Get-UiElement 'LaterOffer').Content -cne 'Later') { throw 'Missing localized in-window prompt.' }
        Save-UiView 'update-dialog'
        Set-UpdatePreview $false $version $false
        Invoke-UiButton 'HelpTab'
        $fields.deferredOffer.SetValue($desktop, $true)
        $refresh.Invoke($desktop, $null)
        $schedule.Invoke($desktop, @([double]3600))
        if ($updateTimer.IsEnabled -or $check.Content -cne 'Cancel' -or $now.IsVisible -or
            !$status.Text.Contains('next launch')) { throw 'Incorrect deferral state.' }
        $fields.deferredOffer.SetValue($desktop, $false)
        Set-UiLanguage $false
        Set-UpdatePreview $false $null $false
        $cancel = [Threading.CancellationTokenSource]::new()
        $fields.updateRequest.SetValue($desktop, $cancel)
        $refresh.Invoke($desktop, $null)
        if ($check.Content -cne $cancelRu) { throw 'Missing cancel button.' }
        Invoke-UiButton 'CheckUpdate'
        if (!$cancel.IsCancellationRequested -or $dot.IsVisible -or
            $now.IsVisible -or $check.Content -cne $checkRu) { throw 'Cancellation left an update available.' }
        Invoke-UiButton 'OverviewTab'
        if ($dot.IsVisible -or $header.IsVisible -or -not $badge.IsVisible) { throw 'Version badge not restored.' }
    } finally {
        $updateTimer.Stop()
        foreach ($name in $fields.Keys) { $fields[$name].SetValue($desktop, $saved[$name]) }
        try {
            $automatic.IsChecked = $originalAuto
            $rights.Visibility = $rightsVisibility
            if ($window.Title -eq 'Volna') { Set-UiLanguage $false }
            if ($type.GetField('dark', $flags).GetValue($desktop)) { Invoke-UiButton 'Theme' }
            if ((Get-UiElement 'OverviewTab').Tag -ne 'selected') { Invoke-UiButton 'OverviewTab' }
            $refresh.Invoke($desktop, $null)
            $status.Text = $originalText
            $window.UpdateLayout()
        } finally {
            $updateTimer.Interval = $interval
            if ($timerEnabled) { $updateTimer.Start() }
        }
    }
    Write-Host 'Update preferences, localized prompts, marker, tray, deferral and cancellation passed offline.'
}
