# Exercise the local Windows network identity without printing the key, salt,
# network names, or adapter identifiers. Leave the user's registry as found.
function Test-NetworkKey([type]$Owner) {
    $static = [Reflection.BindingFlags]'NonPublic, Static'
    $read = $Owner.GetMethod('NetworkFingerprint', $static)
    $path = $Owner.GetField('UpdateSettings', $static).GetRawConstantValue()
    $key = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey($path)
    try {
        $old = $key.GetValue('NetworkSalt', $null, [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
        if ($null -ne $old) { $kind = $key.GetValueKind('NetworkSalt') }
        $first = $read.Invoke($null, $null)
        $again = $read.Invoke($null, $null)
        if (!$first -and !$again -and ![Net.NetworkInformation.NetworkInterface]::GetIsNetworkAvailable()) {
            Write-Host 'No connected adapter. Network key fallback passed.'
            return
        }
        if ($first -cnotmatch '^[a-f0-9]{64}$' -or $again -cne $first -or
            $key.GetValue('NetworkSalt').Length -ne 32) {
            throw 'Windows did not return a stable, salted network identity.'
        }
        Write-Host 'Stable local Windows network key passed.'
    } finally {
        if ($null -eq $old) { $key.DeleteValue('NetworkSalt', $false) }
        elseif ($old -isnot [byte[]] -or $old.Length -ne 32) { $key.SetValue('NetworkSalt', $old, $kind) }
        $key.Dispose()
    }
}

# Exercise the exact one-shot DPAPI record used across an installer restart.
# Validate both a generated system choice and its rejection by the live core
# when one of the selected routes belongs to browser mode.
function Test-RestartChoice([object]$Desktop) {
    $type = $Desktop.GetType()
    $flags = [Reflection.BindingFlags]'NonPublic, Instance'
    $static = [Reflection.BindingFlags]'NonPublic, Static'
    $save = $type.GetMethod('SaveRestartChoice', $flags)
    $read = $type.GetMethod('ReadRestartChoice', $flags)
    $version = $type.GetField('state',$flags).GetValue($Desktop).version
    $keyFor = $type.GetMethod('RestartKey',$static)
    $name = $keyFor.Invoke($null, @($version))
    $token = $version + '|' + [Guid]::NewGuid().ToString('N')
    $handoff = $keyFor.Invoke($null, @($token))
    $old = @{}
    foreach ($field in 'error','resumeDraft','elevationKey','dnsEdited','syncingDns','lastSurvey') {
        $old[$field] = $type.GetField($field,$flags).GetValue($Desktop)
    }
    $resume = $type.GetField('resumeDraft',$flags)
    $elevation = $type.GetField('elevationKey',$flags)
    $rows = $type.GetField('dnsRows',$flags).GetValue($Desktop)
    $defaults = @{}
    foreach ($id in $rows.Keys) { $defaults[$id] = $rows[$id].Server.SelectedValue }
    $tune = Get-UiElement 'TuneDns'
    $wasChecked = $tune.IsChecked
    $path = $type.GetField('UpdateSettings',$static).GetRawConstantValue() + '\Updates'
    $plan = $type.GetField('plan', $flags)
    $original = $plan.GetValue($Desktop)
    $selected = $type.GetMethod('Selected', $flags).Invoke($Desktop, $null)
    $browser = $type.GetField('browser',$flags).GetValue($Desktop)
    $profile = (Get-UiElement 'Profile').SelectedItem.id
    $choose = $type.GetMethod('Choose', $flags)
    $select = $type.GetMethod('SelectServices', $flags)
    $timer = $type.GetField('timer', $flags).GetValue($Desktop)
    $generation = $type.GetField('generation', $flags)
    $json = [System.Web.Script.Serialization.JavaScriptSerializer]::new()
    $record = '{"profile":"smart-system","services":["youtube","discord","site:example.org"],"routes":{"youtube":"split","discord":"direct","site:example.org":"reverse"}}'
    $choice = $json.Deserialize($record, $plan.FieldType)
    $settings = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey($path, $true)
    $created = $null -eq $settings
    if ($created) { $settings = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey($path) }
    $previous = $settings.GetValue($name, $null, [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
    if ($null -ne $previous) { $kind = $settings.GetValueKind($name) }
    try {
        $timer.Stop()
        $generation.SetValue($Desktop, [int]($generation.GetValue($Desktop) + 1))
        $elevation.SetValue($Desktop,$null)
        $plan.SetValue($Desktop, $choice)
        $select.Invoke($Desktop, (,$choice.services))
        $choose.Invoke($Desktop, @($false, $choice.profile))
        foreach ($valid in $true, $false) {
            $resume.SetValue($Desktop,$null)
            if (!$valid) { $choice.routes['site:example.org'] = 'local' }
            $save.Invoke($Desktop, @($version))
            $data = $settings.GetValue($name)
            if ($data -isnot [byte[]] -or [Text.Encoding]::UTF8.GetString($data).Contains('example.org')) {
                throw 'Missing or unprotected restart choice.'
            }
            $task = $read.Invoke($Desktop, $null)
            Wait-UiCondition { $task.IsCompleted } 'restart choice validation'
            $result = $task.GetAwaiter().GetResult()
            if ($null -ne $settings.GetValue($name) -or ($null -ne $result) -ne $valid) {
                throw 'Restart choice was retained or validation returned the wrong outcome.'
            }
            $draft = $resume.GetValue($Desktop)
            if (($null -ne $draft) -ne $valid -or ($valid -and ($draft.tune -or $draft.full))) {
                throw 'An update must never authorize a background tune.'
            }
            if ($valid -and ($result.profile -ne $choice.profile -or (Compare-Object $result.services $choice.services) -or
                $result.routes.Count -ne 3 -or $result.routes['site:example.org'] -ne 'reverse' -or
                $result.routes['youtube'] -ne 'split' -or $result.routes['discord'] -ne 'direct')) {
                throw 'Updated app lost a saved system choice, custom domain or per-service routes.'
            }
        }
        # A separate, explicit privilege handoff can resume a survey. Exercise
        # its token and draft only, without invoking UAC or starting a tune.
        $choice.routes['site:example.org'] = 'reverse'
        $resume.SetValue($Desktop,$null)
        $record = "youtube`tauto`ndiscord`tvoice`nsite:example.org`tauto"
        $draftType = $type.GetNestedType('SurveyDraft', [Reflection.BindingFlags]::NonPublic)
        $survey = $draftType.GetMethod('Decode',$static).Invoke($null,@($record))
        $type.GetField('lastSurvey',$flags).SetValue($Desktop,$survey)
        $type.GetField('syncingDns',$flags).SetValue($Desktop,$true)
        foreach ($id in $rows.Keys) { $rows[$id].Server.SelectedValue = 'off' }
        $rows['ai'].Server.SelectedValue = 'google'
        $type.GetField('dnsEdited',$flags).SetValue($Desktop,$true)
        $tune.IsChecked = $false
        if (!$type.GetMethod('StoreDraft',$flags).Invoke($Desktop,@($token,$true,$true))) {
            throw 'Cannot prepare a protected restart draft.'
        }
        $elevation.SetValue($Desktop, ($version + '|' + [Guid]::NewGuid().ToString('N')))
        $wrong = $read.Invoke($Desktop,$null)
        Wait-UiCondition { $wrong.IsCompleted } 'unrelated restart token rejection'
        if ($wrong.GetAwaiter().GetResult() -or !$settings.GetValue($handoff)) {
            throw 'An unrelated restart token consumed a pending choice.'
        }
        $elevation.SetValue($Desktop,$token)
        $task = $read.Invoke($Desktop,$null)
        Wait-UiCondition { $task.IsCompleted } 'privilege handoff validation'
        $result = $task.GetAwaiter().GetResult()
        $draft = $resume.GetValue($Desktop)
        if (!$result -or !$draft -or $draft.tune -cne $record -or !$draft.full -or $draft.tuneDns -or
            $draft.dns.Count -ne 1 -or $draft.dns['ai'] -ne 'google' -or $settings.GetValue($handoff)) {
            throw 'Privilege handoff lost symptoms, DNS exclusions, or the interactive choice.'
        }
        if ($type.Assembly.GetName().Version -ge [Version]'1.1.1.0') {
            $expectedScope = if ($type.GetField('windowsDns',$flags).GetValue($Desktop)) { 'windows' } else { 'browser' }
            if ($draft.dnsScope -ne $expectedScope) { throw 'DNS scope was lost during UAC.' }
            $pick = $type.GetMethod('SystemSelection', $flags)
            if ($pick.Invoke($Desktop, @($result)).profile -ne 'smart-system') { throw 'Lost System routes.' }
            $snapshot = $type.GetField('state',$flags).GetValue($Desktop)
            $wrongMode = $json.Deserialize('{"profile":"smart-browser","services":["youtube"]}', $plan.FieldType)
            foreach ($candidate in $wrongMode,$null) {
                $fallback = $pick.Invoke($Desktop, (,$candidate))
                if ($fallback.profile -ne $snapshot.System[0].id -or $fallback.services.Length -ne 0 -or $resume.GetValue($Desktop) -or
                    !$type.GetField('error',$flags).GetValue($Desktop)) { throw 'Unsafe System fallback.' }
            }
            $select.Invoke($Desktop, (,[string[]]@()))
            $choose.Invoke($Desktop, @($false, $snapshot.System[0].id))
            if (!$type.GetMethod('StoreDraft',$flags).Invoke($Desktop,@($token,$false,$false))) {
                throw 'No manual draft when all services were unchecked.'
            }
            $manual = $read.Invoke($Desktop,$null)
            Wait-UiCondition { $manual.IsCompleted } 'manual restart validation'
            if ($manual.GetAwaiter().GetResult().profile -ne $snapshot.System[0].id -or
                $resume.GetValue($Desktop).tune) { throw 'Manual restart lost System mode or requested a tune.' }

            $nonce = [Guid]::NewGuid().ToString('N')
            $signal = $type.GetMethod('ElevationEvent',$static)
            $event = $type.GetMethod('CreateElevationEvent',$static).Invoke($null, @($nonce))
            $hostProcess = [Diagnostics.Process]::GetCurrentProcess()
            try {
                if (!$signal.Invoke($null,@($nonce,$false)) -or $event.WaitOne(0) -or
                    !$signal.Invoke($null,@($nonce,$true))) { throw 'System ready signal failed.' }
                $wait = $type.GetMethod('WaitForElevation',$static)
                if ($type.Assembly.GetName().Version -ge [Version]'1.1.2.0') {
                    $limited = [Threading.ManualResetEvent]::new($false)
                    $failed = [Threading.ManualResetEvent]::new($false)
                    try {
                        foreach ($proc in $null,$hostProcess) {
                            if ($wait.Invoke($null,@($proc,$event,$limited,$failed,100)) -ne 0) {
                                throw 'A confirmed System session must not require a process handle.'
                            }
                        }
                        $null = $event.Reset()
                        $expired = $nonce + '.expired'
                        $timeout = $type.GetMethod('CreateElevationEvent',$static).Invoke($null, @($expired))
                        try {
                            if ($wait.Invoke($null,@($null,$timeout,$limited,$failed,5)) -ne 1460 -or
                                $signal.Invoke($null,@($expired,$true))) {
                                throw 'An unconfirmed or late shell launch was accepted.'
                            }
                        } finally { $timeout.Dispose() }
                        $null = $limited.Set()
                        if ($wait.Invoke($null,@($null,$event,$limited,$failed,100)) -ne 740) {
                            throw 'An unelevated child did not report its token.'
                        }
                        $null = $limited.Reset()
                        $null = $failed.Set()
                        if ($wait.Invoke($null,@($null,$event,$limited,$failed,100)) -ne 1) {
                            throw 'Failed startup was accepted without a ready core.'
                        }
                    } finally { $limited.Dispose(); $failed.Dispose() }
                    Test-ElevationRetry $type
                } elseif (!$wait.Invoke($null,@($hostProcess,$event))) {
                    throw 'System restart confirmation failed.'
                }
            } finally { $event.Dispose(); $hostProcess.Dispose() }
            if ($signal.Invoke($null,@($nonce,$true))) { throw 'A late restart was accepted.' }
        }
        $query = $type.GetMethod('Send',$flags).Invoke($Desktop, @('state', $false))
        Wait-UiCondition { $query.IsCompleted } 'idle state after restart validation'
        $idle = $query.GetAwaiter().GetResult().state
        if (!$idle -or $idle.active -or $idle.busy -or $idle.dns -or $idle.pac -or $idle.autoManaged) {
            throw 'Restoring a choice changed the running profile or DNS.'
        }
    } finally {
        $settings.DeleteValue($handoff, $false)
        if ($null -eq $previous) { $settings.DeleteValue($name, $false) }
        else { $settings.SetValue($name, $previous, $kind) }
        $remove = $created -and !$settings.ValueCount -and !$settings.SubKeyCount
        $settings.Dispose()
        if ($remove) { [Microsoft.Win32.Registry]::CurrentUser.DeleteSubKey($path, $false) }
        $type.GetField('syncingDns',$flags).SetValue($Desktop,$true)
        foreach ($id in $defaults.Keys) { $rows[$id].Server.SelectedValue = $defaults[$id] }
        $tune.IsChecked = $wasChecked
        foreach ($field in $old.Keys) { $type.GetField($field,$flags).SetValue($Desktop,$old[$field]) }
        $plan.SetValue($Desktop, $original)
        $select.Invoke($Desktop, (,$selected))
        $choose.Invoke($Desktop, @($browser, $profile))
        $type.GetMethod('Schedule',$flags).Invoke($Desktop,$null)
    }
    Write-Host 'One-shot restart choice, token-bound DNS and survey draft, custom domain and live core validation passed.'
}

# Run on an idle Overview. The only live profile is a loopback browser PAC
# with automatic checks off. No website, DNS service or Windows route is used.
# Exercise the packaged retry decision without presenting an actual UAC
# prompt to the runner. The cross-process test uses real Windows tokens.
function Test-ElevationRetry([Type]$Owner) {
    $static = [Reflection.BindingFlags]'NonPublic, Static'
    $launch = $Owner.GetMethod('LaunchSystem',$static)
    $signal = $Owner.GetMethod('ElevationEvent',$static)
    foreach ($case in 'ready','restricted','twice','failed','cancel') {
        $nonce = [Guid]::NewGuid().ToString('N')
        $calls = [Collections.Generic.List[string]]::new()
        $progress = [Action[string]]{ param($text) }
        $first = [Func[string,Diagnostics.Process]]{
            param($arguments)
            $calls.Add($arguments)
            if ($case -eq 'cancel') { throw 'UAC-cancel-1223' }
            $target = switch ($case) {
                'ready' { $nonce }
                'failed' { $nonce + '.failed' }
                default { $nonce + '.restricted' }
            }
            if (!$signal.Invoke($null,@($target,$true))) { throw 'No primary signal.' }
            return $null
        }
        $retry = [Action[string]]{
            param($arguments)
            $calls.Add($arguments)
            $target = if ($case -eq 'twice') { $nonce + '.restricted' } else { $nonce }
            if (!$signal.Invoke($null,@($target,$true))) { throw 'No retry signal.' }
        }
        $task = $launch.Invoke($null,@($nonce,$progress,$first,$retry))
        Wait-UiCondition { $task.IsCompleted } "System restart $case"
        if ($case -eq 'cancel') {
            if (!$task.IsFaulted -or $task.Exception.ToString() -notmatch 'UAC-cancel-1223') {
                throw 'Expected a cancelled UAC request.'
            }
        } else {
            $expected = switch ($case) { 'twice' { 740 } 'failed' { 1 } default { 0 } }
            if ($task.GetAwaiter().GetResult() -ne $expected) { throw "Restart failed for $case." }
        }
        $count = if ($case -in 'twice','restricted') { 2 } else { 1 }
        if ($calls.Count -ne $count -or @($calls | Where-Object { $_ -cne "--resume $nonce" }).Count -or
            $signal.Invoke($null,@($nonce,$true))) { throw "Unexpected restart count or token for $case." }
    }
    Write-Host 'System handoff confirmed once, retry limited to a restricted child, cancellation and failure preserved.'
}

function Test-Health([object]$Desktop) {
    $type = $Desktop.GetType()
    $flags = [Reflection.BindingFlags]'NonPublic, Instance'
    $static = [Reflection.BindingFlags]'NonPublic, Static'
    $state = $type.GetField('state', $flags)
    $health = $type.GetField('health', $flags).GetValue($Desktop)
    $attempts = $type.GetField('attempts', $flags).GetValue($Desktop)
    $timer = $type.GetField('timer', $flags).GetValue($Desktop)
    $generation = $type.GetField('generation', $flags)
    $canRepair = $type.GetMethod('CanRepair', $flags)
    $choose = $type.GetMethod('Choose', $flags)
    $select = $type.GetMethod('SelectServices', $flags)
    $selected = $type.GetMethod('Selected', $flags).Invoke($Desktop, $null)
    $profile = (Get-UiElement 'Profile').SelectedItem.id
    $watch = Get-UiElement 'AutoRepair'
    $auto = Get-UiElement 'AutoCheck'
    $oldWatch, $oldAuto = $watch.IsChecked, $auto.IsChecked
    $saved = @{}
    foreach ($name in 'state','error','lastCheck','checkedAt','observation','observationVersion','observationCancelled',
        'completedCheckMessage','dnsFeedback','pingCancelled','networkChanged','outdatedReference','interruptedComparison','browser',
        'addressVersion','networkVersion','managedChoice','repairing','checkingHealth','firstFailures','forceTune') {
        $saved[$name] = $type.GetField($name, $flags).GetValue($Desktop)
    }
    if ($type.GetField('newTuneChoice',$flags)) {
        foreach ($name in 'newTuneChoice','plan') { $saved[$name] = $type.GetField($name,$flags).GetValue($Desktop) }
    }
    $failureAt = $type.GetField('firstFailureAt',$flags)
    if ($failureAt) { $saved.firstFailureAt = $failureAt.GetValue($Desktop) }
    if ($saved.state.active -or $saved.state.dns -or $saved.state.busy -or $saved.state.autoManaged -or
        $attempts.Count -or $health.IsEnabled) { throw 'Health test requires an idle desktop.' }

    Test-NetworkKey $type
    Test-RestartChoice $Desktop
    $gate = $type.GetMethod('SafeToInterrupt', $static)
    if (!$gate.Invoke($null, @(5,$false,523000.0,130000.0))) {
        throw 'A quiet connection was treated as busy.'
    }
    foreach ($data in @(
        @(2,$false,0.0,0.0), @(3,$false,0.0,0.0), @(4,$false,0.0,0.0),
        @(5,$true,0.0,0.0), @(5,$false,524288.0,0.0), @(5,$false,0.0,131072.0),
        @(5,$false,[double]::NaN,0.0), @(5,$false,0.0,[double]::NaN)
    )) {
        if ($gate.Invoke($null,$data)) { throw 'Activity guard allowed a disruptive comparison.' }
    }
    $started = $false
    try {
        $watch.IsChecked = $true
        $auto.IsChecked = $false
        $ids = $type.GetField('SurveyIds', $static).GetValue($null)
        $draftType = $type.GetNestedType('SurveyDraft', [Reflection.BindingFlags]::NonPublic)
        # A specific symptom keeps AI sites separate on the wire.
        $record = ($ids | ForEach-Object { if ($_ -eq 'chatgpt') { "$_`tapp" } else { "$_`tauto" } }) -join "`n"
        $draft = $draftType.GetMethod('Decode', $static).Invoke($null, @($record))
        $all = $draftType.GetMethod('Services', $flags).Invoke($draft, $null)
        if ($all.Count -ne 17 -or (Compare-Object $all $ids)) { throw 'The survey dropped a service.' }
        $select.Invoke($Desktop, (,$all))
        $choose.Invoke($Desktop, @($true,'local'))
        Invoke-UiButton 'OverviewTab'
        if ((Get-UiElement 'Profile').SelectedItem.id -ne 'local' -or
            $type.GetField('powerAction',$flags).GetValue($Desktop) -ne 'start') {
            throw 'Expected the standard browser mode for service IPC.'
        }
        $started = $true
        Invoke-UiButton 'Power'
        Wait-UiCondition { (Get-UiElement 'Power').IsEnabled } 'the local 17-service profile'
        $live = $state.GetValue($Desktop)
        if (!$live.active -or $live.active.profile -ne 'local' -or !$live.pac -or $live.busy -or
            $live.active.services.Count -ne 17 -or (Compare-Object $all $live.active.services) -or
            $live.autoManaged -or $health.IsEnabled -or $canRepair.Invoke($Desktop,$null)) {
            throw 'Manual service selection was lost or taken over by automatic repair.'
        }
        foreach ($panel in 'HomeRows','DetailServices') {
            $rows = (Get-UiElement $panel).Children
            if ($rows.Count -ne 17 -or (Compare-Object $all @($rows | ForEach-Object { $_.Tag }))) {
                throw "Service rows in $panel disagree with the running profile."
            }
        }
        $last = (Get-UiElement 'HomeRows').Children[16]
        $last.IsExpanded = $true
        $last.BringIntoView()
        Invoke-UiEvents
        $window.UpdateLayout()
        if (-not $last.IsVisible -or $last.Content.Children.Count -lt 2 -or $last.ActualWidth -le 0) {
            throw 'The last selected service has no accessible detail rows.'
        }
        if ($type.GetField('powerAction',$flags).GetValue($Desktop) -ne 'stop') { throw 'Missing profile stop.' }
        Invoke-UiButton 'Power'
        Wait-UiCondition { (Get-UiElement 'Power').IsEnabled } 'release of the local profile'
        $idle = $state.GetValue($Desktop)
        if ($idle.active -or $idle.dns -or $idle.pac -or $idle.autoManaged) { throw 'Local profile did not stop.' }
        $started = $false

        # The remaining observations are WPF-only. Stop polling, invalidate
        # any in-flight snapshot, and never send a real check or tune.
        $timer.Stop()
        $generation.SetValue($Desktop, [int]($generation.GetValue($Desktop) + 1))
        $serializer = [System.Web.Script.Serialization.JavaScriptSerializer]::new()
        $sample = $serializer.Deserialize($serializer.Serialize($idle), $idle.GetType())
        $sample.autoManaged = $true
        $sample.autoScope = 'browser'
        $sample.autoServices = $all
        $sample.error = ''
        $state.SetValue($Desktop, $sample)
        $first = $type.GetField('firstFailures', $flags)
        $first.SetValue($Desktop, [Activator]::CreateInstance($first.FieldType))
        $begin = $type.GetMethod('BeginObservation', $flags)
        $finish = $type.GetMethod('CompleteObservation', $flags)
        $after = $type.GetMethod('AfterOperation', $flags)
        $checking = $type.GetField('checkingHealth', $flags)
        $choice = $type.GetField('managedChoice', $flags)
        $reportType = $type.Assembly.GetType('Volna.Report', $true)
        function Assert-HealthDelay([int]$Seconds) {
            $enabled = $health.IsEnabled
            $health.Stop()
            if (!$enabled -or $health.Interval.TotalSeconds -ne $Seconds) {
                throw "Unexpected health schedule. Expected $Seconds seconds."
            }
        }
        function Invoke-Observation([string]$Problem, [string]$Name = 'discord.com', [switch]$Manual, [int]$SlowChecks = 0, [switch]$Healthy, [switch]$Intermittent) {
            $begin.Invoke($Desktop, @('check'))
            $checking.SetValue($Desktop, !$Manual)
            $data = @{profile='direct'; total=1; results=@(@{service='discord'; host=$Name; problem=$Problem})}
            $sample.slowChecks = $SlowChecks
            $sample.intermittent = [bool]$Intermittent
            if ($Healthy -or $SlowChecks) {
                $data.passed = 1
                $data.results[0] = @{service='discord'; host=$Name; ok=$true; attempts=1; successes=1; ms=500; tailMs=500}
            }
            $sample.measurements = @($serializer.Deserialize(($data | ConvertTo-Json -Compress -Depth 5), $reportType))
            $null = $finish.Invoke($Desktop, $null)
            $after.Invoke($Desktop, @('check'))
        }
        if ($saved.ContainsKey('newTuneChoice')) {
            # A network event arrives after the core confirms a direct route,
            # but before WPF receives that result. Keep the watch, not the sample.
            $choice.SetValue($Desktop,$null)
            $sample.autoManaged = $false
            $begin.Invoke($Desktop,@('tune'))
            $sample.autoManaged = $true
            $address = $type.GetField('addressVersion',$flags)
            $address.SetValue($Desktop,[int]($address.GetValue($Desktop)+1))
            $null = $finish.Invoke($Desktop,$null)
            $after.Invoke($Desktop,@('tune'))
            if (!$canRepair.Invoke($Desktop,$null) -or $type.GetField('lastCheck',$flags).GetValue($Desktop) -or
                !$type.GetField('networkChanged',$flags).GetValue($Desktop)) { throw 'New direct session lost its watch on handover.' }
            $health.Stop()
            $type.GetField('networkChanged',$flags).SetValue($Desktop,$false)

            # An interrupted retry can leave the old session active while the
            # user previews a manual choice. Do not bind the watch to that edit.
            $choice.SetValue($Desktop,'old-choice')
            $begin.Invoke($Desktop,@('tune'))
            $begin.Invoke($Desktop,@('cancel'))
            $null = $finish.Invoke($Desktop,$null)
            $after.Invoke($Desktop,@('tune'))
            if ($canRepair.Invoke($Desktop,$null) -or $choice.GetValue($Desktop) -ne 'old-choice') {
                throw 'An uncommitted retry took ownership of a manual edit.'
            }
            $health.Stop()

            # Conversely, a committed plan must retain its watch even if
            # cancellation reached the core too late to stop the switch.
            $begin.Invoke($Desktop,@('tune'))
            $begin.Invoke($Desktop,@('cancel'))
            $route = '{"profile":"smart-browser","services":["youtube"],"routes":{"youtube":"local"}}'
            $sample.plan = $serializer.Deserialize($route,$type.Assembly.GetType('Volna.Selection',$true))
            $sample.active = $sample.plan
            $sample.autoServices = $sample.plan.services
            $sample.best = 'smart-browser'
            $null = $finish.Invoke($Desktop,$null)
            $after.Invoke($Desktop,@('tune'))
            if (!$canRepair.Invoke($Desktop,$null) -or $choice.GetValue($Desktop) -ne 'smart-browser') {
                throw 'Late cancellation orphaned the active smart plan.'
            }
            $health.Stop()
            $begin.Invoke($Desktop,@('tune'))
            $begin.Invoke($Desktop,@('cancel'))
            $sample.active = $null
            $sample.plan = $null
            $sample.best = 'direct'
            $choice.SetValue($Desktop,$null)
            $null = $finish.Invoke($Desktop,$null)
            $after.Invoke($Desktop,@('tune'))
            if (!$canRepair.Invoke($Desktop,$null)) { throw 'Late cancellation orphaned a confirmed switch to direct.' }
            $health.Stop()
            $sample.best = $null
            $sample.autoServices = $all
            $type.GetField('plan',$flags).SetValue($Desktop,$saved.plan)
            $select.Invoke($Desktop,(,$all))
            $choose.Invoke($Desktop,@($true,'local'))
        }
        $begin.Invoke($Desktop, @('tune'))
        $null = $finish.Invoke($Desktop, $null)
        $after.Invoke($Desktop, @('tune'))
        Assert-HealthDelay 300
        if (!$canRepair.Invoke($Desktop, $null)) { throw 'Managed browser profile cannot be checked.' }
        $watch.IsChecked = $false
        if ($canRepair.Invoke($Desktop, $null)) { throw 'Disabled repair can still run.' }
        $watch.IsChecked = $true
        $sample.autoScope = 'windows'
        if ($canRepair.Invoke($Desktop, $null)) { throw 'Repair crossed the user-selected scope.' }
        $sample.autoScope = 'browser'
        $sample.autoServices = @('discord')
        if ($canRepair.Invoke($Desktop, $null)) { throw 'Repair can overwrite service edits.' }
        $sample.autoServices = $all
        if ($failureAt) {
            # A common interruption needs one more check before any activity
            # scan or repair. No reconfiguration budget is spent while waiting.
            Invoke-Observation 'timeout'
            Assert-HealthDelay 15
            $sample.networkSettling = $true
            Invoke-Observation 'network'
            $sample.networkSettling = $false
            Assert-HealthDelay 30
            if ($first.GetValue($Desktop).Count -ne 1 -or $attempts.Count) {
                throw 'Network handover lost evidence or spent the repair budget.'
            }
            Invoke-Observation '' -Healthy
            Assert-HealthDelay 30

            # DNS tools do not change the live connection. Preserve the active
            # countdown and the first health failure until it actually expires.
            Invoke-Observation 'dns'
            foreach ($action in 'dns-port','dns-ping','dns-test') {
                $begin.Invoke($Desktop,@($action))
                if ($action -eq 'dns-port') { $sample.error = 'unavailable' }
                if ($action -eq 'dns-ping') { $begin.Invoke($Desktop,@('cancel')) }
                $null = $finish.Invoke($Desktop,$null)
                $after.Invoke($Desktop,@($action))
                $sample.error = ''
                if (!$health.IsEnabled -or $health.Interval.TotalSeconds -ne 15 -or $first.GetValue($Desktop).Count -ne 1) {
                    throw "$action delayed a pending health check."
                }
            }
            $begin.Invoke($Desktop,@('dns-test'))
            $sample.busy = 'dns-test'
            if ($canRepair.Invoke($Desktop,$null)) { throw 'A DNS test was not busy.' }
            $type.GetMethod('RunHealth',$flags).Invoke($Desktop,$null)
            $sample.busy = $null
            $null = $finish.Invoke($Desktop,$null)
            $after.Invoke($Desktop,@('dns-test'))
            if ($first.GetValue($Desktop).Count -ne 1) { throw 'Busy DNS test lost an unexpired failure.' }
            Assert-HealthDelay 30
            $failureAt.SetValue($Desktop,[DateTime]::UtcNow.AddSeconds(-91))
            Invoke-Observation 'timeout'
            Assert-HealthDelay 15
            $failureAt.SetValue($Desktop,[DateTime]::UtcNow.AddMinutes(2))
            Invoke-Observation 'timeout'
            Assert-HealthDelay 15
            Invoke-Observation '' -Healthy
            Assert-HealthDelay 30

            # A control series can legitimately have two successes out of
            # three after an intermittent failure. Keep the report but never
            # count that series as a new independent observation.
            $pair = [string[]]@('youtube','discord')
            $select.Invoke($Desktop,(,$pair))
            $sample.autoServices = $pair
            $sample.quickCheck = $true
            $repairing = $type.GetField('repairing',$flags)
            foreach ($case in 'network','partial','inconsistent','policy','healthy') {
                $rows = foreach ($hostName in 'www.youtube.com','i.ytimg.com','discord.com','cdn.discordapp.com') {
                    $service = if ($hostName -like '*discord*') { 'discord' } else { 'youtube' }
                    $row = @{host=$hostName; service=$service; attempts=3; ok=$true; successes=3; ms=100; tailMs=120}
                    if ($case -eq 'network' -or $case -eq 'policy') {
                        $row.problem = if ($case -eq 'policy') { 'region' } else { 'timeout' }
                        $row.ok = $false
                        $row.successes = 0
                    } elseif ($case -in 'partial','inconsistent' -and $hostName -eq 'discord.com') {
                        $row.successes = 2
                        $row.ok = $case -eq 'partial'
                    }
                    $row
                }
                $data = @{profile='direct'; total=4; passed=@($rows | Where-Object { $_.ok }).Count; results=$rows}
                $begin.Invoke($Desktop,@('tune'))
                $repairing.SetValue($Desktop,$true)
                $sample.measurements = @($serializer.Deserialize(($data | ConvertTo-Json -Compress -Depth 5),$reportType))
                $null = $finish.Invoke($Desktop,$null)
                $after.Invoke($Desktop,@('tune'))
                $last = $type.GetField('lastCheck',$flags).GetValue($Desktop)
                if ([bool]$last -ne ($case -ne 'inconsistent') -or $first.GetValue($Desktop).Count -or
                    $attempts.Count -or $repairing.GetValue($Desktop)) { throw "Invalid recovery series for $case." }
                if ($case -in 'network','partial') { Assert-HealthDelay 30 } else { Assert-HealthDelay 300 }
            }
            $sample.quickCheck = $false
            $sample.autoServices = $all
            $select.Invoke($Desktop,(,$all))
        }
        Invoke-Observation '' -SlowChecks 1 -Manual
        Assert-HealthDelay 300
        foreach ($count in 1,2) {
            Invoke-Observation '' -SlowChecks $count
            Assert-HealthDelay 15
            if ($first.GetValue($Desktop).Count) { throw 'A slow success counted as a failed connection.' }
        }
        # A previous guard that is still busy must defer background changes,
        # without touching the timer budget or starting a second scan.
        $scanField = $type.GetField('activityScan',$flags)
        $blocked = [Threading.Tasks.TaskCompletionSource[bool]]::new()
        $scanField.SetValue($Desktop,$blocked.Task)
        try {
            if ($failureAt) {
                Invoke-Observation 'network'
                Assert-HealthDelay 15
                $sample.networkSettling = $true
                Invoke-Observation 'timeout'
                $sample.networkSettling = $false
                Assert-HealthDelay 30
                Invoke-Observation 'timeout'
                Invoke-UiEvents
                Assert-HealthDelay 120

                # A queued guard must not replace the earlier check scheduled
                # for a newly connected adapter with a two-minute deferral.
                Invoke-Observation 'network'
                Assert-HealthDelay 15
                Invoke-Observation 'network'
                $address.SetValue($Desktop,[int]($address.GetValue($Desktop)+1))
                $null = $type.GetMethod('SyncNetwork',$flags).Invoke($Desktop,$null)
                Invoke-UiEvents
                Assert-HealthDelay 12
                if ($first.GetValue($Desktop).Count -or $attempts.Count) { throw 'Queued repair crossed a handover.' }
            }
            Invoke-Observation 'timeout' -Intermittent
            Invoke-UiEvents
            Assert-HealthDelay 120
            Invoke-Observation '' -SlowChecks 3
            Invoke-UiEvents
            Assert-HealthDelay 120
            if ($attempts.Count -or $type.GetField('repairing',$flags).GetValue($Desktop) -or
                $scanField.GetValue($Desktop) -ne $blocked.Task) { throw 'Overlapping activity guard.' }
        } finally {
            $blocked.SetResult($false)
            $scanField.SetValue($Desktop,$null)
        }
        foreach ($problem in 'region','challenge','login','certificate','content') {
            Invoke-Observation $problem
            Assert-HealthDelay 300
            if ($first.GetValue($Desktop).Count) { throw "Non-network response $problem caused repair." }
        }
        Invoke-Observation 'timeout'
        Assert-HealthDelay 15
        Invoke-Observation '' -Healthy
        Assert-HealthDelay 30
        Invoke-Observation '' -Healthy
        Assert-HealthDelay 300
        Invoke-Observation 'timeout' -Manual
        Assert-HealthDelay 300
        Invoke-Observation 'dns'
        Assert-HealthDelay 15
        Invoke-Observation 'network' 'cdn.discordapp.com'
        Assert-HealthDelay 15
        # The same adapter event that invalidates stale reports must also
        # clear the previous observation before trying again on the new link.
        $type.GetMethod('OnAddressChanged',$flags).Invoke($Desktop, @($null,[EventArgs]::Empty))
        if (!$type.GetMethod('SyncNetwork',$flags).Invoke($Desktop,$null) -or $first.GetValue($Desktop).Count -or
            $type.GetField('lastCheck',$flags).GetValue($Desktop)) { throw 'Network change retained old failures.' }
        Assert-HealthDelay 12
        Invoke-UiEvents
        $attempts.Enqueue([DateTime]::UtcNow)
        $attempts.Enqueue([DateTime]::UtcNow)
        Invoke-Observation 'blocked'
        Assert-HealthDelay 15
        Invoke-Observation 'timeout'
        Assert-HealthDelay 300
        if ($attempts.Count -ne 2) { throw 'Repair limit did not hold.' }
        $attempts.Clear()
        $attempts.Enqueue([DateTime]::UtcNow.AddMinutes(-16))
        Invoke-Observation 'network'
        Assert-HealthDelay 15
        # Two failures now qualify. Simulate a user edit before allowing
        # the queued dispatcher callback to run. No repair may actually start.
        Invoke-Observation 'timeout'
        $generation.SetValue($Desktop, [int]($generation.GetValue($Desktop) + 1))
        $choice.SetValue($Desktop, 'changed')
        Invoke-UiEvents
        Assert-HealthDelay 30
        if ($attempts.Count -or $type.GetField('repairing',$flags).GetValue($Desktop) -or
            $canRepair.Invoke($Desktop,$null)) { throw 'A stale repair overwrote a profile edit.' }
    } finally {
        $health.Stop()
        $attempts.Clear()
        if ($started) {
            $stopTask = $type.GetMethod('Exchange', $flags).Invoke($Desktop, @('stop'))
            Wait-UiCondition { $stopTask.IsCompleted -and !$state.GetValue($Desktop).busy } 'local profile cleanup'
        }
        $timer.Stop()
        $generation.SetValue($Desktop, [int]($generation.GetValue($Desktop) + 1))
        foreach ($name in $saved.Keys) { $type.GetField($name,$flags).SetValue($Desktop, $saved[$name]) }
        $auto.IsChecked = $oldAuto
        $watch.IsChecked = $oldWatch
        $select.Invoke($Desktop, (,$selected))
        $choose.Invoke($Desktop, @($saved.browser, $profile))
        Invoke-UiButton 'OverviewTab'
        $type.GetMethod('Schedule',$flags).Invoke($Desktop,$null)
    }
    Write-Host '17-service IPC, manual profile protection, network events, health triage and repair cooldown passed.'
    Write-Host 'Sustained slowdown schedule, capture, presentation, traffic and busy guard checks passed.'
    if ($failureAt) { Write-Host 'Common outages, partial responses, DNS deadlines and stale callbacks passed.' }
}
