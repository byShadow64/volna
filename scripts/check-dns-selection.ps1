# Called from check-desktop.ps1 on the initial DNS page. Use local snapshots
# only. No DNS command is sent and no Windows policy is changed.
function Test-DnsSelection {
    $flags = [Reflection.BindingFlags]'NonPublic, Instance'
    $stateField = $type.GetField('state', $flags)
    $original = $stateField.GetValue($desktop)
    $rows = $type.GetField('dnsRows', $flags).GetValue($desktop)
    $renderDns = $type.GetMethod('RenderDns', $flags)
    $zones = $type.GetMethod('Zones', $flags)
    $fields = @{}
    foreach ($name in 'windowsDns', 'dnsEdited', 'dnsScopeEdited', 'observation', 'applyingDns',
        'previewChoices', 'previewWindows', 'previewNetwork') {
        $fields[$name] = $type.GetField($name, $flags).GetValue($desktop)
    }
    $saved = @{}
    foreach ($id in $rows.Keys) {
        $saved[$id] = $rows[$id].Server.SelectedValue
    }
    $json = [System.Web.Script.Serialization.JavaScriptSerializer]::new()
    $sample = '{"scope":"browser","busy":"tune","dns":{"ai":{"provider":"quad9","backup":"google","passed":10,"total":10},"video":{"provider":"cloudflare","passed":4,"total":4}}}'
    $trial = $json.Deserialize($sample, $original.GetType())
    try {
        # An elevated instance can tune Browser while the DNS page still
        # defaults to Windows. Do not copy a temporary rule to the selectors.
        $type.GetField('windowsDns', $flags).SetValue($desktop, $true)
        $stateField.SetValue($desktop, $trial)
        $renderDns.Invoke($desktop, $null)
        if ($zones.Invoke($desktop, $null).Count) { throw 'A tentative DNS plan changed the draft.' }

        $trial.busy = ''
        $renderDns.Invoke($desktop, $null)
        $draft = $zones.Invoke($desktop, $null)
        if ($draft.Count -ne 2 -or $draft['ai'] -ne 'auto' -or $draft['video'] -ne 'auto' -or
            $type.GetField('windowsDns', $flags).GetValue($desktop)) {
            throw 'Auto-tuned categories or browser scope missing from the next DNS application.'
        }
        if ($type.GetMethod('TuneZones', $flags).Invoke($desktop, $null).Count -ne 3) {
            throw 'Automatic sync counted as an edit and excluded the remaining categories.'
        }
        if ((Get-UiElement 'DnsDraft').IsVisible) { throw 'A committed DNS selection was marked as pending.' }
        $trial.preview = $trial.dns
        $type.GetField('previewWindows', $flags).SetValue($desktop, $false)
        $type.GetField('previewChoices', $flags).SetValue($desktop, $draft)
        $type.GetField('previewNetwork', $flags).SetValue($desktop, $type.GetField('networkVersion', $flags).GetValue($desktop))
        $renderDns.Invoke($desktop, $null)
        # WPF builds these labels from individual Runs. Read the actual
        # document range, including the separately styled health counter.
        function Assert-DnsCounter($Block, [int]$Passed, [int]$Total) {
            $text = [System.Windows.Documents.TextRange]::new($Block.ContentStart,$Block.ContentEnd).Text
            if ($Block.Visibility -ne [System.Windows.Visibility]::Visible -or
                $text -notmatch "(?<!\d)$Passed\D+$Total(?!\d)") {
                throw "Expected visible DNS counts $Passed/$Total. Rendered '$text' ($($Block.Visibility))."
            }
        }
        foreach ($line in 'Applied','Preview') {
            Assert-DnsCounter $rows['video'].$line 4 4
            Assert-DnsCounter $rows['ai'].$line 10 10
        }
        # A DNS-only preview can be stale even with no previous HTTPS check.
        $report = $type.GetMethod('ReportPayload', $flags)
        $version = $type.GetField('networkVersion', $flags).GetValue($desktop)
        $type.GetField('previewNetwork', $flags).SetValue($desktop, [int]($version - 1))
        $renderDns.Invoke($desktop, $null)
        $payload = $report.Invoke($desktop, $null)
        if ($rows['ai'].Preview.IsVisible -or -not $payload.previewOutdated -or $payload.pingsOutdated) {
            throw 'The report did not distinguish an old DNS preview from absent ping data.'
        }
        $type.GetField('previewNetwork', $flags).SetValue($desktop, $version)
        if ($report.Invoke($desktop, $null).previewOutdated) { throw 'A current DNS preview was flagged as old.' }

        # Pinning the automatic winner is an edit even without a backup.
        # A failed apply must leave the visible prompt in place.
        $rows['video'].Server.SelectedValue = 'cloudflare'
        $renderDns.Invoke($desktop, $null)
        if ($rows['video'].Preview.IsVisible -or -not $rows['ai'].Preview.IsVisible) {
            throw 'A DNS edit should invalidate only the edited preview.'
        }
        Assert-UiButton 'DnsJump'
        foreach ($failure in $true, $false) {
            $type.GetField('observation', $flags).SetValue($desktop, 'dns')
            $trial.busy = 'dns'
            $renderDns.Invoke($desktop, $null)
            $type.GetField('observation', $flags).SetValue($desktop, $null)
            $trial.busy = ''
            $trial.error = if ($failure) { 'sample failure' } else { '' }
            $renderDns.Invoke($desktop, $null)
            if ((Get-UiElement 'DnsDraft').IsVisible -ne $failure) { throw 'Incorrect DNS prompt after apply.' }
        }
        $type.GetMethod('AutoAll', $flags).Invoke($desktop, $null)
        $renderDns.Invoke($desktop, $null)
        Assert-UiButton 'DnsJump'
        if (-not (Get-UiElement 'DnsPrompt').Text.Contains((Get-UiElement 'DnsApply').Content) -or
            $trial.dns.Count -ne 2) { throw 'Auto for all should direct the user to apply without enabling DNS.' }
        foreach ($id in $rows.Keys) {
            if (-not $trial.dns.ContainsKey($id)) { $rows[$id].Server.SelectedValue = 'off' }
        }

        $rows['games'].Server.SelectedValue = 'google'
        $renderDns.Invoke($desktop, $null)
        $draft = $zones.Invoke($desktop, $null)
        if ($draft.Count -ne 3 -or $draft['games'] -ne 'google' -or
            $draft['ai'] -ne 'auto' -or $draft['video'] -ne 'auto') {
            throw 'Adding a category dropped an active DNS route or pinned the automatic provider.'
        }

        $rows['video'].Server.SelectedValue = 'off'
        $rows['ai'].Server.SelectedValue = 'quad9'
        $type.GetMethod('SetScope', $flags).Invoke($desktop, @($true))
        $renderDns.Invoke($desktop, $null)
        $draft = $zones.Invoke($desktop, $null)
        if ($draft.Count -ne 2 -or $draft.ContainsKey('video') -or $draft['ai'] -ne 'quad9' -or
            -not $type.GetField('windowsDns', $flags).GetValue($desktop)) {
            throw 'A refresh overwrote an intentional exclusion, manual provider or scope.'
        }
        # A manual preview is one round. The running Auto result stays intact.
        $manual = '{"preview":{"ai":{"provider":"quad9","passed":4,"total":5},"games":{"provider":"google","passed":2,"total":2}}}'
        $trial.preview = $json.Deserialize($manual, $original.GetType()).preview
        $type.GetField('previewWindows', $flags).SetValue($desktop, $true)
        $type.GetField('previewChoices', $flags).SetValue($desktop, $draft)
        $renderDns.Invoke($desktop, $null)
        Assert-DnsCounter $rows['ai'].Preview 4 5
        Assert-DnsCounter $rows['games'].Preview 2 2
        Assert-DnsCounter $rows['ai'].Applied 10 10
        $rows['ai'].Server.SelectedValue = 'auto'
        $renderDns.Invoke($desktop, $null)
        if ($zones.Invoke($desktop, $null)['ai'] -ne 'auto' -or $rows['ai'].Preview.IsVisible) {
            throw 'Explicit Auto retained the manual DNS provider or preview.'
        }
    }
    finally {
        $stateField.SetValue($desktop, $original)
        foreach ($id in $rows.Keys) {
            $rows[$id].Server.SelectedValue = $saved[$id]
        }
        foreach ($name in $fields.Keys) {
            $type.GetField($name, $flags).SetValue($desktop, $fields[$name])
        }
        $renderDns.Invoke($desktop, $null)
        Invoke-UiEvents
    }
    Write-Host 'DNS auto-tune, pending edits, scope and intentional exclusions passed.'
}
