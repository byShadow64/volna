# Open the prompt through the actual button. Always dismiss it before any
# download, shutdown or installation can be approved.
function Test-UpdateDismissal([string]$Version, [string]$Source) {
    Add-Type -AssemblyName UIAutomationProvider
    $probe = @{ Sent = $false; Timeout = $false; Error = $null; Image = $null }
    $dismiss = [Action]{
        $dialog = $window.OwnedWindows | Where-Object { $_.IsVisible } | Select-Object -First 1
        try {
            if ($null -eq $dialog -or -not $dialog.FindName('Question').Text.Contains($Version)) {
                throw "No update prompt for version $Version from $Source."
            }
            $dialog.UpdateLayout()
            $button = $dialog.FindName('Dismiss')
            if (-not $button.IsCancel -or -not $dialog.FindName('StopAndExit').IsVisible -or
                -not $dialog.FindName('SendToTray').IsVisible) { throw 'Unexpected update dialog controls.' }
            $root = $dialog.FindName('DialogRoot')
            $probe.Image = [System.Windows.Media.Imaging.RenderTargetBitmap]::new(
                [Math]::Ceiling($root.ActualWidth), [Math]::Ceiling($root.ActualHeight),
                96, 96, [System.Windows.Media.PixelFormats]::Pbgra32)
            $probe.Image.Render($root)
            # RaiseEvent(Click) alone would skip Button.OnClick's IsCancel logic.
            $peer = [System.Windows.Automation.Peers.UIElementAutomationPeer]::CreatePeerForElement($button)
            [System.Windows.Automation.Provider.IInvokeProvider].GetMethod('Invoke').Invoke($peer, $null)
            $probe.Sent = $true
        } catch {
            $probe.Error = $_
            if ($null -ne $dialog) { $dialog.Close() }
        }
    }
    $watchdog = [System.Windows.Threading.DispatcherTimer]::new()
    $watchdog.Interval = [TimeSpan]::FromSeconds(5)
    $watchdog.add_Tick({
        $watchdog.Stop()
        $probe.Timeout = $true
        foreach ($child in @($window.OwnedWindows)) { $child.Close() }
    })
    $null = $window.Dispatcher.BeginInvoke([System.Windows.Threading.DispatcherPriority]::Background, $dismiss)
    $watchdog.Start()
    try { Invoke-UiButton $Source } finally { $watchdog.Stop() }
    if ($probe.Error) { throw $probe.Error }
    if (-not $probe.Sent -or $probe.Timeout -or -not $window.IsVisible) { throw 'Could not dismiss the update prompt.' }
    $file = if ($Source -eq 'HeaderUpdate') { 'update-dialog-dark.png' } else { 'update-dialog.png' }
    Save-IntroPng $probe.Image (Join-Path $outputDir $file)
}

function Test-UpdateUI {
    # Resolve the desktop broker without calling ShellExecute or starting anything.
    $static = [Reflection.BindingFlags]'Static,NonPublic'
    if (Get-Process explorer -ErrorAction SilentlyContinue) {
        $shell = $type.GetMethod('DesktopShell', $static).Invoke($null, $null)
        if ($null -eq $shell) { throw 'Explorer did not provide a desktop shell.' }
        Write-Host 'Explorer desktop shell available for standard-user updates.'
    }
    $fields = @{}
    foreach ($name in 'updateRestricted', 'manualOffer', 'pendingUpdate', 'updateRequest') {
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
    $onExit = Get-UiElement 'AutoInstall'
    $originalInstall = $onExit.IsChecked
    $canDownload = $type.GetMethod('CanDownloadUpdate', $flags)
    $canPrepare = $type.GetMethod('CanPrepareInBackground', $flags)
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
    $onExitRu = [Regex]::Unescape('\u041f\u0440\u0438 \u0432\u044b\u0445\u043e\u0434\u0435')
    $autoCheckRu = [Regex]::Unescape('\u0410\u0432\u0442\u043e\u043f\u0440\u043e\u0432\u0435\u0440\u043a\u0430')
    $autoUpdateRu = [Regex]::Unescape('\u0410\u0432\u0442\u043e\u043e\u0431\u043d\u043e\u0432\u043b\u0435\u043d\u0438\u0435')
    $running = $assembly.GetName().Version
    $version = '{0}.{1}.{2}' -f $running.Major, $running.Minor, ($running.Build + 1)
    $package = [Activator]::CreateInstance($assembly.GetType('Volna.UpdatePayload', $true), $true)
    $package.Version = $version

    function Set-UpdatePreview([bool]$Restricted, $Offer, $Payload) {
        $fields.updateRestricted.SetValue($desktop, $Restricted)
        $fields.manualOffer.SetValue($desktop, $Offer)
        $fields.pendingUpdate.SetValue($desktop, $Payload)
        $fields.updateRequest.SetValue($desktop, $null)
        # The rights icon normally receives its value only at startup.
        $rights.Visibility = if ($Restricted) { 'Visible' } else { 'Collapsed' }
        $refresh.Invoke($desktop, $null)
        Invoke-UiEvents
        $window.UpdateLayout()
    }

    function Set-UpdateChecks([bool]$Checks, [bool]$Install) {
        # Click handlers persist preferences and can schedule network access.
        $automatic.IsChecked = $Checks
        $onExit.IsChecked = $Install
        $refresh.Invoke($desktop, $null)
    }

    function Assert-UpdateOptions([bool]$English) {
        $exitText = if ($English) { 'On exit' } else { $onExitRu }
        $checkText = if ($English) { 'Auto-check' } else { $autoCheckRu }
        $updateText = if ($English) { 'Auto-update' } else { $autoUpdateRu }
        foreach ($restricted in $false, $true) {
            Set-UpdatePreview $restricted $null $null
            $expectedText = if ($restricted) { $checkText } else { $updateText }
            if ($automatic.Content -cne $expectedText -or $onExit.IsVisible -ne $restricted -or
                ($restricted -and $onExit.Content -cne $exitText)) {
                throw "Incorrect update options or translation (English=$English, restricted=$restricted)."
            }
            foreach ($checks in $false, $true) {
                foreach ($install in $false, $true) {
                    Set-UpdateChecks $checks $install
                    $prepare = $restricted -and $checks -and $install
                    if (($restricted -and $onExit.IsEnabled -ne $checks) -or
                        $canPrepare.Invoke($desktop, $null) -ne $prepare -or
                        $canDownload.Invoke($desktop, @($false)) -ne (-not $restricted -and $checks) -or
                        $canDownload.Invoke($desktop, @($true)) -ne (-not $restricted)) {
                        throw "Incorrect update policy (restricted=$restricted, checks=$checks, on exit=$install)."
                    }
                    if ($updateTimer.IsEnabled -or $null -ne $fields.updateRequest.GetValue($desktop)) {
                        throw 'Refreshing update preferences triggered a background check.'
                    }
                }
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
        if ($onExit.Content -cne $onExitRu -or $automatic.Content -cne $autoCheckRu) {
            throw 'Switching back to Russian left English update options.'
        }
        Invoke-UiButton 'OverviewTab'
        Set-UpdateChecks $true $false
        $schedule.Invoke($desktop, @([double]3600))
        if (-not $automatic.IsEnabled -or -not $updateTimer.IsEnabled -or
            $canDownload.Invoke($desktop, @($false)) -or $canDownload.Invoke($desktop, @($true))) {
            throw 'An elevated user must be able to schedule release checks but never download packages.'
        }
        $updateTimer.Stop()
        Set-UpdateChecks $false $false
        $schedule.Invoke($desktop, @([double]3600))
        if ($updateTimer.IsEnabled) { throw 'Disabled release checks were scheduled.' }
        Set-UpdateChecks $true $false
        if ($dot.IsVisible -or $header.IsVisible -or -not $badge.IsVisible) { throw 'Unexpected idle update notice.' }
        $origin = $tab.TranslatePoint([System.Windows.Point]::new(0,0), $window)
        Set-UpdatePreview $true $version $null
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
        if ($header.IsVisible -or $now.Content -cne $updateRu -or -not $status.Text.Contains($version)) {
            throw 'The offered release is missing from Russian settings.'
        }
        Save-UiView 'update'
        Assert-UpdateMarker
        Invoke-UiButton 'OverviewTab'
        Invoke-UiButton 'Theme'
        Wait-UiCondition { (Get-UiElement 'DownloadRate').Text -match '[0-9]' } 'traffic under update header'
        Save-UiView 'update-header'
        $progress = $type.GetMethod('CreateProgressDialog', $flags).Invoke($desktop, @($version))
        try {
            $progress.Show()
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
        Test-UpdateDismissal $version 'HeaderUpdate'
        Assert-UiButton 'HeaderUpdate'
        Assert-UpdateMarker
        Invoke-UiButton 'Theme'

        Set-UpdatePreview $false $null $package
        if (-not $canDownload.Invoke($desktop, @($false))) { throw 'Ordinary auto-update was blocked.' }
        Set-UpdateChecks $false $false
        if ($canDownload.Invoke($desktop, @($false)) -or -not $canDownload.Invoke($desktop, @($true))) {
            throw 'Incorrect manual download policy.'
        }
        Set-UiLanguage $true
        if ($label.Text -cne 'Update' -or -not $header.IsVisible -or $badge.IsVisible) {
            throw 'Missing English header update button.'
        }
        Invoke-UiButton 'HelpTab'
        Assert-UiButton 'UpdateNow'
        if ($header.IsVisible -or $now.Content -cne 'Update' -or $check.Content -cne 'Cancel' -or
            -not $status.Text.Contains($version)) { throw 'Incorrect pending update in English settings.' }
        Save-UiView 'update-en'
        Assert-UpdateMarker
        Set-UiLanguage $false
        Test-UpdateDismissal $version 'UpdateNow'
        # Never click CheckUpdate unless it is bound to the mock cancellation.
        if ($check.Content -cne $cancelRu -or $null -ne $fields.updateRequest.GetValue($desktop) -or
            -not [object]::ReferenceEquals($fields.pendingUpdate.GetValue($desktop), $package)) {
            throw 'The pending update did not survive dismissal and language switching.'
        }
        Invoke-UiButton 'CheckUpdate'
        if ($null -ne $fields.pendingUpdate.GetValue($desktop) -or $dot.IsVisible -or
            $now.IsVisible -or $check.Content -cne $checkRu) { throw 'Cancellation left an update available.' }
        Invoke-UiButton 'OverviewTab'
        if ($dot.IsVisible -or $header.IsVisible -or -not $badge.IsVisible) { throw 'Version badge not restored.' }
    } finally {
        $updateTimer.Stop()
        foreach ($name in $fields.Keys) { $fields[$name].SetValue($desktop, $saved[$name]) }
        try {
            $automatic.IsChecked = $originalAuto
            $onExit.IsChecked = $originalInstall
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
    Write-Host 'Update permissions, localized on-exit options, marker, confirmation and cancellation passed offline.'
}
