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
    foreach ($name in 'windowsDns', 'dnsEdited', 'dnsScopeEdited') {
        $fields[$name] = $type.GetField($name, $flags).GetValue($desktop)
    }
    $saved = @{}
    foreach ($id in $rows.Keys) {
        $saved[$id] = @($rows[$id].Server.SelectedValue, $rows[$id].Stale)
    }
    $json = [System.Web.Script.Serialization.JavaScriptSerializer]::new()
    $sample = '{"scope":"browser","busy":"tune","dns":{"ai":{"provider":"quad9","backup":"google","passed":4,"total":4},"video":{"provider":"cloudflare","passed":4,"total":4}}}'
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
        $rows['ai'].Server.SelectedValue = 'auto'
        $renderDns.Invoke($desktop, $null)
        if ($zones.Invoke($desktop, $null)['ai'] -ne 'auto') { throw 'Explicit Auto became a fixed provider.' }
    }
    finally {
        $stateField.SetValue($desktop, $original)
        foreach ($id in $rows.Keys) {
            $rows[$id].Server.SelectedValue = $saved[$id][0]
            $rows[$id].Stale = $saved[$id][1]
        }
        foreach ($name in $fields.Keys) {
            $type.GetField($name, $flags).SetValue($desktop, $fields[$name])
        }
        $renderDns.Invoke($desktop, $null)
        Invoke-UiEvents
    }
    Write-Host 'DNS auto-tune, pending edits, scope and intentional exclusions passed.'
}
