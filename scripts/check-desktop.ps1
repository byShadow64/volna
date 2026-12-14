# Run from the repository root in 64-bit Windows PowerShell 5.1 (STA)
# after go run ./scripts/build.go -stage. Hosted CI also starts and stops
# a local browser profile. No engine install or system DNS changes.
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
if ([Threading.Thread]::CurrentThread.GetApartmentState() -ne 'STA' -or -not [Environment]::Is64BitProcess) {
    throw 'Run this test in 64-bit Windows PowerShell with -STA.'
}
$dist = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..\dist')).Path
$exePath = (Resolve-Path -LiteralPath (Join-Path $dist 'Volna.exe')).Path
$corePath = (Resolve-Path -LiteralPath (Join-Path $dist 'app\Volna.Core.exe')).Path
$outputDir = Join-Path $dist 'ui-smoke'
$null = New-Item -ItemType Directory -Force -Path $outputDir

function Find-VolnaCore([int]$ParentId) {
    $filter = "Name = 'Volna.Core.exe' AND ParentProcessId = $ParentId"
    foreach ($row in Get-CimInstance -ClassName Win32_Process -Filter $filter) {
        if ($row.ExecutablePath -eq $corePath) {
            $process = [Diagnostics.Process]::GetProcessById($row.ProcessId)
            # Retain the handle so we can inspect the exit code after shutdown.
            $null = $process.Handle
            return $process
        }
    }
}

function Assert-CleanExit([Diagnostics.Process]$Process) {
    if (-not $Process.WaitForExit(15000)) { throw "Process $($Process.Id) did not exit." }
    if ($Process.ExitCode -ne 0) { throw "Process $($Process.Id) exited with code $($Process.ExitCode)." }
}

function Clear-SmokeProcess([Diagnostics.Process]$Process) {
    if ($null -ne $Process) {
        if (-not $Process.HasExited) { $Process.Kill() }
        $Process.Dispose()
    }
}

# Render WPF directly. This works even when no interactive screen is attached
# to the runner. Pump the STA dispatcher while awaiting asynchronous UI events.
Add-Type -AssemblyName WindowsBase, PresentationCore, PresentationFramework, System.Xaml, System.Web.Extensions
$app = [System.Windows.Application]::new()
$app.ShutdownMode = [System.Windows.ShutdownMode]::OnExplicitShutdown
$dispatcher = $app.Dispatcher
$oldContext = [Threading.SynchronizationContext]::Current
$uiContext = [System.Windows.Threading.DispatcherSynchronizationContext]::new($dispatcher)
[Threading.SynchronizationContext]::SetSynchronizationContext($uiContext)

function Invoke-UiEvents {
    if ($dispatcher.HasShutdownStarted) { return }
    $frame = [System.Windows.Threading.DispatcherFrame]::new()
    $finish = [System.Windows.Threading.DispatcherOperationCallback]{
        param($currentFrame)
        $currentFrame.Continue = $false
        return $null
    }
    $null = $dispatcher.BeginInvoke([System.Windows.Threading.DispatcherPriority]::Background, $finish, $frame)
    [System.Windows.Threading.Dispatcher]::PushFrame($frame)
}

function Wait-UiCondition([scriptblock]$Condition, [string]$Description) {
    $timer = [Diagnostics.Stopwatch]::StartNew()
    while (-not (& $Condition)) {
        if ($timer.Elapsed.TotalSeconds -gt 30) { throw "Timed out waiting for $Description." }
        Invoke-UiEvents
        Start-Sleep -Milliseconds 20
    }
}

function Get-UiElement([string]$Name) {
    $element = $window.FindName($Name)
    if ($null -eq $element) { throw "Missing WPF element $Name." }
    return $element
}

function Assert-UiButton([string]$Name) {
    $button = Get-UiElement $Name
    if (-not $button.IsVisible -or -not $button.IsEnabled) { throw "Button $Name is unavailable." }
}

function Invoke-UiButton([string]$Name) {
    Assert-UiButton $Name
    $button = Get-UiElement $Name
    $eventId = [System.Windows.Controls.Primitives.ButtonBase]::ClickEvent
    $button.RaiseEvent([System.Windows.RoutedEventArgs]::new($eventId, $button))
    Invoke-UiEvents
    $window.UpdateLayout()
}

function Save-UiView([string]$Name, [System.Windows.FrameworkElement]$Element = $null) {
    # Give WPF time to settle transitions before taking the static preview.
    $settle = [Diagnostics.Stopwatch]::StartNew()
    while ($settle.ElapsedMilliseconds -lt 420) {
        Invoke-UiEvents
        Start-Sleep -Milliseconds 20
    }
    Invoke-UiEvents
    $window.UpdateLayout()
    # Include in-window update prompts. Standalone AI dialogs use Root.
    $root = $Element
    if ($null -eq $root) { $root = $window.FindName('Shell') }
    if ($null -eq $root) { $root = Get-UiElement 'Root' }
    $width = [int][Math]::Ceiling($root.ActualWidth)
    $height = [int][Math]::Ceiling($root.ActualHeight)
    if (($null -eq $Element -and (($width -lt 700 -and $Name -notlike "ai-access-*") -or $height -lt 400)) -or $width -lt 440 -or $height -lt 1) { throw "Unexpected layout for $Name ($width x $height)." }
    $bitmap = [System.Windows.Media.Imaging.RenderTargetBitmap]::new(
        $width, $height, 96, 96, [System.Windows.Media.PixelFormats]::Pbgra32)
    $bitmap.Render($root)
    $encoder = [System.Windows.Media.Imaging.PngBitmapEncoder]::new()
    $encoder.Frames.Add([System.Windows.Media.Imaging.BitmapFrame]::Create($bitmap))
    $stream = [IO.File]::Create((Join-Path $outputDir "$Name.png"))
    try { $encoder.Save($stream) } finally { $stream.Dispose() }
    Write-Host "Rendered $Name.png ($width x $height)."
}

$window = $null
$core = $null
try {
    $assembly = [Reflection.Assembly]::LoadFrom($exePath)
    . "$PSScriptRoot/check-intro.ps1"
    Test-Intro $assembly
    if ($assembly.GetName().Version.Major -ge 1) {
        . "$PSScriptRoot/check-media.ps1"
        Test-CatalogSignature $assembly
        Test-Playback $assembly
        . "$PSScriptRoot/check-call.ps1"
        Test-CallCheck $assembly
        if ($assembly.GetName().Version -ge [Version]'1.1.0.0') {
            . "$PSScriptRoot/check-diagnosis.ps1"
            Test-Diagnosis $assembly
        }
    }
    $type = $assembly.GetType('Volna.Desktop', $true)
    $desktop = [Activator]::CreateInstance($type, $true)
    $window = $type.GetProperty('Window').GetValue($desktop, $null)
    $app.MainWindow = $window
    $mainTitle = $window.Title
    $window.Width = 1080
    $window.Height = 820
    # Exercise the real startup path even on a headless runner that has
    # reduced motion enabled. Override only this window's in-memory settings.
    $flags = [Reflection.BindingFlags]'NonPublic, Instance'
    $type.GetField('wantsMotion', $flags).SetValue($desktop, $true)
    $type.GetMethod('ConfigureMotion', $flags).Invoke($desktop, @($true))
    (Get-UiElement 'ShowIntro').IsChecked = $true
    $task = $type.GetMethod('LaunchAsync', $flags).Invoke($desktop, $null)
    if ($window.IsVisible -or @($app.Windows | Where-Object { $_.GetType().Name -eq 'Intro' -and $_.IsVisible }).Count -ne 1) {
        throw 'Expected only the intro during startup.'
    }
    Wait-UiCondition { $task.IsCompleted } 'desktop initialization'
    $null = $task.GetAwaiter().GetResult()
    # Exercise the updater independently using fixtures, never a live
    # release download in the middle of other UI tests.
    $type.GetField('updateTimer', $flags).GetValue($desktop).Stop()
    if (-not $window.IsVisible -or $app.Windows.Count -ne 1) { throw 'Intro did not hand off to the main window.' }
    Write-Host 'Startup handed off from the animated intro to the main window.'
    if ($assembly.GetName().Version -ge [Version]'1.1.1.0') {
        . "$PSScriptRoot/check-titlebar.ps1"
        Test-TitleBar $window
    }
    $core = Find-VolnaCore $PID
    if ($null -eq $core) { throw 'Cannot find the WPF test backend.' }

    Invoke-UiButton 'ProfilesTab'
    Invoke-UiButton 'BrowserMode'
    Assert-UiButton 'EditServices'
    Assert-UiButton 'TuneDns'
    $tuneZones = $type.GetMethod('TuneZones', $flags)
    $allZones = $tuneZones.Invoke($desktop, $null)
    if (-not (Get-UiElement 'TuneDns').IsChecked -or $allZones.Count -ne 5 -or
        @($allZones.Values | Where-Object { $_ -ne 'auto' }).Count) {
        throw 'Initial one-click tuning did not include all five categories.'
    }
    if ((Get-UiElement 'Hint').IsVisible) { throw 'Idle browser profile has unexpected instructions.' }
    Invoke-UiButton 'OverviewTab'
    foreach ($control in 'Power','Tune','HomeCheck','ChooseServices') { Assert-UiButton $control }
    if ((Get-UiElement 'Subtitle').IsVisible) {
        throw 'Idle overview should not show instructions.'
    }
    Wait-UiCondition {
        (Get-UiElement 'DownloadRate').Text -match '[0-9]' -and (Get-UiElement 'UploadRate').Text -match '[0-9]'
    } 'live network counters'
    Write-Host 'Windows supplied download and upload counters.'
    Save-UiView 'panel'
    . "$PSScriptRoot/check-chart.ps1"
    Test-TrafficChart $assembly
    . "$PSScriptRoot/check-survey.ps1"
    Test-Survey $desktop
    . "$PSScriptRoot/check-directory.ps1"
    Test-DirectorySurvey $desktop
    if ($env:VOLNA_TEST_LOCAL_PROFILE -eq '1') {
        . "$PSScriptRoot/check-health.ps1"
        Test-Health $desktop
    }
    . "$PSScriptRoot/check-switch.ps1"
    Test-SwitchLayout
    . "$PSScriptRoot/check-tray.ps1"
    . "$PSScriptRoot/check-waves.ps1"
    Test-Tray $desktop
    . "$PSScriptRoot/check-language.ps1"
    . "$PSScriptRoot/check-responsive.ps1"
    . "$PSScriptRoot/check-bounds.ps1"
    Test-WindowBounds $assembly
    Test-ResponsiveUI
    Test-EnglishLayout
    . "$PSScriptRoot/check-update-ui.ps1"
    Test-UpdateUI
    . "$PSScriptRoot/check-cards.ps1"
    Test-Cards
    . "$PSScriptRoot/check-quality.ps1"
    Test-Quality
    if ($assembly.GetName().Version -ge [Version]'1.1.0.0') {
        . "$PSScriptRoot/check-impact.ps1"
        Test-Impact
    }
    . "$PSScriptRoot/check-recheck.ps1"
    Test-QuickCheck
    Invoke-UiButton 'DnsTab'
    Assert-UiButton 'DnsPing'
    Save-UiView 'dns'
    . "$PSScriptRoot/check-dns-selection.ps1"
    Test-DnsSelection
    if ((Get-UiElement 'DnsPort').IsVisible) {
        Invoke-UiButton 'DnsPort'
        Wait-UiCondition { (Get-UiElement 'DnsPort').IsEnabled } 'the local TCP and UDP port test'
        if ((Get-UiElement 'Message').Text -notmatch 'TCP.*UDP.*127[.]0[.]0[.]1' -or
            (Get-UiElement 'DnsOff').IsEnabled) { throw 'Incorrect port check output or accidental DNS activation.' }
        Invoke-UiButton 'OverviewTab'
        if ((Get-UiElement 'Message').Text -match 'TCP.*UDP.*127[.]0[.]0[.]1') {
            throw 'Port diagnostics leaked into the overview.'
        }
        Invoke-UiButton 'DnsTab'
        if ((Get-UiElement 'Message').Text -notmatch 'TCP.*UDP.*127[.]0[.]0[.]1') {
            throw 'Lost the latest DNS port test on navigation.'
        }
        Write-Host 'Port test opened TCP and UDP without changing Windows DNS.'
    }
    if ($env:VOLNA_TEST_DNS_PING -eq '1') {
        Invoke-UiButton 'DnsPing'
        Wait-UiCondition { (Get-UiElement 'DnsPing').IsEnabled } 'DNS latency probes'
        $dnsOptions = $type.GetField('dnsRows', $flags).GetValue($desktop)['ai'].Server.Items
        $expectedPings = @($dnsOptions | Where-Object { $_.Key -notin 'off','auto' }).Count
        if ($expectedPings -le 0 -or (Get-UiElement 'PingGrid').Children.Count -ne $expectedPings -or (Get-UiElement 'DnsOff').IsEnabled) {
            throw 'Invalid DNS latency results or unexpected DNS change.'
        }
        Save-UiView 'dns-ping'
        Write-Host "WPF DNS latency button returned $expectedPings results without applying DNS."
        # Live, opt-in runner only. Exercise DNS-only stop, manual profile
        # activation without dropping DNS, then a single click to remove both.
        Invoke-UiButton 'DnsBrowser'
        $row = (Get-UiElement 'Zones').Children[0]
        $selector = $row.Child.Children | Where-Object { $_ -is [System.Windows.Controls.ComboBox] }
        $selector.SelectedValue = 'auto'
        Wait-UiCondition { (Get-UiElement 'DnsApply').IsEnabled } 'the selected DNS category to reach WPF'
        foreach ($withProfile in $false, $true) {
            Invoke-UiButton 'DnsApply'
            Wait-UiCondition { (Get-UiElement 'DnsApply').IsEnabled } 'browser DNS'
            Assert-UiButton 'DnsOff'
            Invoke-UiButton 'OverviewTab'
            if ($type.GetField('powerAction', $flags).GetValue($desktop) -ne 'stop') {
                throw 'No full stop button in DNS-only mode.'
            }
            Invoke-UiButton 'ProfilesTab'
            Assert-UiButton 'ApplyProfile'
            if ($withProfile) {
                Invoke-UiButton 'ApplyProfile'
                Wait-UiCondition { (Get-UiElement 'Power').IsEnabled } 'profile with DNS'
                Invoke-UiButton 'OverviewTab'
                if (-not (Get-UiElement 'Subtitle').IsVisible -or -not (Get-UiElement 'DnsOff').IsEnabled) {
                    throw 'Starting a profile did not preserve DNS.'
                }
            }
            if (-not (Get-UiElement 'Power').IsVisible) { Invoke-UiButton 'OverviewTab' }
            Invoke-UiButton 'Power'
            Wait-UiCondition { (Get-UiElement 'Power').IsEnabled } 'full stop'
            if ((Get-UiElement 'Running').IsVisible -or (Get-UiElement 'Subtitle').IsVisible -or
                (Get-UiElement 'Flow').Children.Count -or (Get-UiElement 'DnsOff').IsEnabled) {
                throw 'Full stop left an active profile or browser DNS.'
            }
            Invoke-UiButton 'DnsTab'
        }
        Write-Host 'DNS only, profile with DNS and complete stop via the desktop passed.'
    }
    Invoke-UiButton 'AutoAll'
    Assert-UiButton 'DnsApply'
    Invoke-UiButton 'OverviewTab'
    # Interrupt the first transition to catch reuse of a frozen resource.
    Invoke-UiButton 'Theme'
    Invoke-UiButton 'Theme'
    Invoke-UiButton 'Theme'
    Wait-UiCondition { (Get-UiElement 'DownloadRate').Text -match '[0-9]' } 'traffic after navigation'
    Save-UiView 'dark'
    if ($window.Resources['Paper'].Color.ToString() -ne '#FF061127') { throw 'Dark theme did not settle.' }
    Save-ServiceViews '-dark'
    Invoke-UiButton 'HelpTab'
    if (-not (Get-UiElement 'Guide').IsVisible) { throw 'Help page is not visible.' }
    Assert-UiButton 'CheckUpdate'
    Assert-UiButton 'Startup'
    Assert-UiButton 'AskAdmin'
    Test-Startup $desktop
    $decide = $type.GetMethod('ShouldRequestAdmin', [Reflection.BindingFlags]'NonPublic, Static')
    foreach ($bits in 0..15) {
        $inputs = @(foreach ($mask in 1,2,4,8) { [bool]($bits -band $mask) })
        if ($decide.Invoke($null, $inputs) -ne ($bits -eq 5)) {
            throw "Unexpected UAC prompt decision ($bits)."
        }
    }
    Write-Host 'Manual launch, sign-in, admin, Shift and elevation preferences passed.'
    Save-UiView 'settings'
    Test-VerticalScroll
    if ($env:VOLNA_TEST_LOCAL_PROFILE -eq '1') {
        . "$PSScriptRoot/check-ai-browser.ps1"
        . "$PSScriptRoot/check-ai-tunnel.ps1"
        Test-AiBrowser $assembly
        Test-AiTunnel $assembly
        . "$PSScriptRoot/check-ai-window.ps1"
        Test-AiAccess $assembly
        . "$PSScriptRoot/check-traffic.ps1"
        Test-Traffic $assembly
        . "$PSScriptRoot/check-feed.ps1"
        Test-ReleaseFeed $assembly
        . "$PSScriptRoot/check-update-files.ps1"
        Test-UpdateFiles $assembly
        . "$PSScriptRoot/check-update-link.ps1"
        Test-UpdateLink $assembly
    }
    # Exercise both presentation modes even if the CI desktop defaults to
    # reduced motion. This changes only the test window, never Windows.
    $configure = $type.GetMethod('ConfigureMotion', [Reflection.BindingFlags]'NonPublic, Instance')
    $null = $configure.Invoke($desktop, @($false))
    if ((Get-UiElement 'Motion').IsEnabled -or (Get-UiElement 'Motion').IsChecked) {
        throw 'Reduced motion not respected.'
    }
    if ((Get-UiElement 'ShowIntro').IsEnabled) { throw 'Intro must respect reduced motion.' }
    $type.GetField('wantsMotion', [Reflection.BindingFlags]'NonPublic, Instance').SetValue($desktop, $true)
    $null = $configure.Invoke($desktop, @($true))
    if (-not (Get-UiElement 'ShowIntro').IsEnabled) { throw 'Intro setting is unavailable.' }
    Invoke-UiButton 'OverviewTab'
    if ((Get-UiElement 'Pages').RenderTransform -isnot [System.Windows.Media.TranslateTransform]) {
        throw 'Missing page transition.'
    }
    Write-Host 'Reduced motion and animated navigation passed.'
    if ($env:VOLNA_TEST_LOCAL_PROFILE -eq '1') {
        # Inspect the controls without applying DNS or sending test queries.
        Invoke-UiButton 'DnsTab'
        Invoke-UiButton 'DnsBrowser'
        $rows = (Get-UiElement 'Zones').Children
        $boxes = @(foreach ($row in $rows) {
            foreach ($control in $row.Child.Children) {
                if ($control -is [System.Windows.Controls.ComboBox]) { $control }
            }
        })
        if ($boxes.Count -eq 0 -or $boxes.Count -ne $rows.Count) { throw 'Missing DNS selectors.' }
        foreach ($box in $boxes) {
            if ($box.SelectedValue -ne 'auto') { throw 'AutoAll missed a category.' }
            $box.SelectedValue = 'off'
        }
        Invoke-UiEvents
        if ((Get-UiElement 'DnsApply').IsEnabled -or (Get-UiElement 'DnsTest').IsEnabled) {
            $options = @($boxes | ForEach-Object { $_.SelectedValue }) -join ','
            throw "An empty DNS selection must disable both actions. Current choices: $options"
        }
        if ($tuneZones.Invoke($desktop, $null).Count) { throw 'Explicit exclusions were lost.' }
        $offered = @($boxes[0].Items | Where-Object { $_.Key -notin 'off','auto' } | ForEach-Object { $_.Key })
        foreach ($provider in $offered) {
            $boxes[0].SelectedValue = $provider
            Invoke-UiEvents
            if ($boxes[0].SelectedValue -ne $provider) { throw "Cannot select $provider." }
            Assert-UiButton 'DnsApply'
            Assert-UiButton 'DnsTest'
        }
        $boxes[0].SelectedValue = 'quad9'
        Invoke-UiEvents
        $manual = $tuneZones.Invoke($desktop, $null)
        if ($manual.Count -ne 1 -or $manual.Values -notcontains 'quad9') {
            throw 'The one-click tuner ignored the explicit DNS choice.'
        }
        if ($assembly.GetName().Version -ge [Version]'1.1.1.0') {
            # No real DNS queries. A browser-only Smart DNS draft cannot
            # follow a profile switch to Windows, or vice versa.
            $boxes[0].SelectedValue = 'geohide-eu'
            Invoke-UiEvents
            $chooseMode = $type.GetMethod('ChangeMode', $flags)
            $null = $chooseMode.Invoke($desktop, @($false))
            if ($tuneZones.Invoke($desktop, $null).Count) { throw 'Browser DNS reached System.' }
            $boxes[1].SelectedValue = 'auto'
            Invoke-UiEvents
            $mixed = $tuneZones.Invoke($desktop, $null)
            if ($mixed.Count -ne 1 -or $mixed.Values -notcontains 'auto') { throw 'Scope change lost an automatic category.' }
            $boxes[1].SelectedValue = 'off'
            Invoke-UiEvents
            Invoke-UiButton 'DnsWindows'
            if ($tuneZones.Invoke($desktop, $null).Values -notcontains 'geohide-eu') { throw 'Lost explicit Windows choice.' }
            $null = $chooseMode.Invoke($desktop, @($true))
            if ($tuneZones.Invoke($desktop, $null).Count) { throw 'Windows DNS reached Browser.' }
            Invoke-UiButton 'DnsBrowser'
            $boxes[0].SelectedValue = 'quad9'
            Invoke-UiEvents
        }
        Invoke-UiButton 'HelpTab'
        $guide = Get-UiElement 'Guide'
        if (-not $guide.IsVisible -or $guide.Children.Count -eq 0 -or (Get-UiElement 'DnsPage').IsVisible) {
            throw 'Help did not replace the DNS view.'
        }
        Invoke-UiButton 'DnsTab'
        if ($guide.IsVisible -or $boxes[0].SelectedValue -ne 'quad9') { throw 'Lost DNS choice on navigation.' }
        Invoke-UiButton 'AutoAll'
        foreach ($box in $boxes) {
            if ($box.SelectedValue -ne 'auto') { throw 'AutoAll did not replace manual choices.' }
        }
        if ((Get-UiElement 'DnsOff').IsEnabled) { throw 'Editing a choice must not apply DNS.' }
        Invoke-UiButton 'OverviewTab'
        Write-Host 'DNS selectors and help navigation passed without applying settings.'

        # The PAC URL is stable across profile changes. Read fresh rules at the
        # actual loopback endpoint, without following redirects or using a proxy.
        Add-Type -AssemblyName System.Net.Http
        $handler = [Net.Http.HttpClientHandler]::new()
        $handler.UseProxy = $false
        $handler.AllowAutoRedirect = $false
        $http = [Net.Http.HttpClient]::new($handler)
        $http.Timeout = [TimeSpan]::FromSeconds(5)
        $http.MaxResponseContentBufferSize = 65536

        function Assert-LocalPac([string]$Address, [bool]$Discord, [switch]$Inactive) {
            if ($Address -notmatch '^http://127[.]0[.]0[.]1:[0-9]{1,5}/volna[.]pac\z') {
                throw 'Unexpected PAC address.'
            }
            $reply = $http.GetAsync($Address).GetAwaiter().GetResult()
            try {
                if ($Inactive) {
                    if ([int]$reply.StatusCode -ne 503) { throw 'PAC still served after stop.' }
                    return
                }
                $null = $reply.EnsureSuccessStatusCode()
                $body = $reply.Content.ReadAsStringAsync().GetAwaiter().GetResult()
                if (-not $body.Contains('FindProxyForURL') -or -not $body.Contains("PROXY $(([uri]$Address).Authority)")) {
                    throw 'PAC does not point at the local proxy.'
                }
                # Check the proxy list specifically, not mentions in the bypass list.
                $domains = [regex]::Match($body, '\bdomains\s*=\s*(\[[^\]]*\])')
                if (-not $domains.Success) { throw 'Missing PAC domain list.' }
                $routed = ConvertFrom-Json -InputObject $domains.Groups[1].Value
                if ($routed -notcontains 'youtube.com' -or ($routed -contains 'discord.com') -ne $Discord) {
                    throw "PAC does not match the applied selection (Discord=$Discord)."
                }
            } finally { $reply.Dispose() }
        }

        function Invoke-LocalPower {
            if ((Get-UiElement 'BrowserMode').Tag -ne 'selected' -or (Get-UiElement 'Profile').SelectedIndex -ne 0) {
                throw 'Expected the standard browser profile.'
            }
            Invoke-UiButton 'OverviewTab'
            Invoke-UiButton 'Power'
            Wait-UiCondition { (Get-UiElement 'Power').IsEnabled } 'local profile change'
        }

        # A failed assertion with an active profile would normally prompt the
        # user on close. Only in that case, leave teardown to the outer finally.
        $closing = $type.GetMethod('Closing', [Reflection.BindingFlags]'NonPublic, Instance')
        $onClose = [Delegate]::CreateDelegate([ComponentModel.CancelEventHandler], $desktop, $closing)
        try {
            Invoke-UiButton 'ProfilesTab'
            foreach ($name in 'Youtube', 'Discord') {
                $service = Get-UiElement $name
                if (-not $service.IsChecked) {
                    $service.IsChecked = $true
                    Invoke-UiButton $name
                }
            }
            (Get-UiElement 'Profile').SelectedIndex = 0
            Invoke-LocalPower
            if (-not (Get-UiElement 'Running').IsVisible -or (Get-UiElement 'Reference').IsEnabled) {
                throw 'Profile did not reach the running state.'
            }
            $pac = (Get-UiElement 'Pac').Text
            Assert-LocalPac $pac $true
            Test-ConnectedWaves
            Test-ActiveTray $desktop
            Invoke-UiButton 'ProfilesTab'
            Test-AIProfile
            Assert-LocalPac $pac $true

            # Raising Click alone does not toggle a CheckBox. Change its value
            # first, then raise the same routed event the desktop handles.
            foreach ($selected in $false, $true) {
                (Get-UiElement 'Discord').IsChecked = $selected
                Invoke-UiButton 'Discord'
                Assert-LocalPac $pac (-not $selected)
                Invoke-UiButton 'OverviewTab'
                Assert-UiButton 'Power'
                if ($type.GetField('powerAction', $flags).GetValue($desktop) -ne 'stop') {
                    throw 'A pending change must not prevent a full stop.'
                }
                Invoke-UiButton 'ProfilesTab'
                Invoke-UiButton 'ApplyProfile'
                Wait-UiCondition { (Get-UiElement 'Power').IsEnabled } 'profile change'
                if ((Get-UiElement 'Pac').Text -ne $pac) { throw 'PAC URL lost on profile switch.' }
                Assert-LocalPac $pac $selected
            }
            # Leave a mixed plan saved for the next desktop. Stopping must
            # leave that choice intact without starting it on the next launch.
            Test-MixedAiProfile $pac
            Invoke-LocalPower
            if ((Get-UiElement 'Running').IsVisible -or (Get-UiElement 'Pac').Text.Length -ne 0) {
                throw 'Profile controls still active after stop.'
            }
            Invoke-UiButton 'ProfilesTab'
            Assert-UiButton 'Reference'
            Invoke-UiButton 'OverviewTab'
            Assert-UiButton 'Tune'
            if ((Get-UiElement 'Flow').Children.Count) { throw 'Wave still running after stop.' }
            Assert-LocalPac $pac $false -Inactive
            Write-Host 'Local activation, service changes, PAC refresh and stop passed.'
        } catch {
            $window.remove_Closing($onClose)
            throw
        } finally { $http.Dispose() }
    }
    $window.Width = 800
    $window.Height = 540
    Invoke-UiEvents
    Assert-UiButton 'Tune'
    Save-UiView 'compact'
    Test-VerticalScroll
    $null = $type.GetMethod('ExitFromTray', $flags).Invoke($desktop, $null)
    Wait-UiCondition { -not $window.IsVisible } 'the WPF window to close'
    Assert-CleanExit $core
    Write-Host 'WPF controls, rendering and graceful shutdown passed.'
    if ($env:VOLNA_TEST_LOCAL_PROFILE -eq '1') {
        # A second desktop with a loopback-only fake upstream. Exercise the
        # actual automatic check from the UI through all nine CONNECT calls.
        $core.Dispose()
        $core = $null
        $prevProxy = $env:HTTPS_PROXY
        $prevNoProxy = $env:NO_PROXY
        $server = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, 0)
        $server.Start()
        try {
            $env:HTTPS_PROXY = "http://127.0.0.1:$($server.LocalEndpoint.Port)"
            $env:NO_PROXY = 'localhost,127.0.0.1'
            $desktop = [Activator]::CreateInstance($type, $true)
            $window = $type.GetProperty('Window').GetValue($desktop, $null)
            $app.MainWindow = $window
            $window.Width = 1080
            $window.Height = 930
            $type.GetMethod('ConfigureMotion', $flags).Invoke($desktop, @($false))
            (Get-UiElement 'ShowIntro').IsChecked = $true
            $task = $type.GetMethod('LaunchAsync', $flags).Invoke($desktop, $null)
            if (-not $window.IsVisible -or $app.Windows.Count -ne 1) { throw 'Reduced motion started the intro.' }
            Wait-UiCondition { $task.IsCompleted } 'diagnostic initialization'
            $null = $task.GetAwaiter().GetResult()
            $type.GetField('updateTimer', $flags).GetValue($desktop).Stop()
        } finally {
            $env:HTTPS_PROXY = $prevProxy
            $env:NO_PROXY = $prevNoProxy
        }
        $core = Find-VolnaCore $PID
        if ($null -eq $core) { throw 'Diagnostic core is missing.' }
        $onClose = [Delegate]::CreateDelegate([ComponentModel.CancelEventHandler], $desktop, $closing)
        try {
            Invoke-UiButton 'ProfilesTab'
            Invoke-UiButton 'BrowserMode'
            $initial = $type.GetField('state', $flags).GetValue($desktop).Initial
            if ($initial.profile -ne 'smart-browser' -or $initial.routes.Count -ne 5 -or
                $initial.routes['ai'] -ne 'local' -or $initial.routes['ai-claude'] -ne 'direct' -or
                $initial.routes['ai-studio'] -ne 'direct' -or -not (Get-UiElement 'Ai').IsChecked -or
                (Get-UiElement 'Profile').SelectedItem.id -ne $initial.profile -or (Get-UiElement 'Running').IsVisible) {
                throw 'Restart lost a saved per-site AI plan or started a profile without consent.'
            }
            Assert-UiAiRoutes $initial -Preview -Stopped
            Write-Host 'Mixed AI routes, PAC overrides, language switching and restart persistence passed.'
            (Get-UiElement 'Profile').SelectedIndex = 0
            if ((Get-UiElement 'AutoCheck').IsChecked) { throw 'Diagnostic requests must be opt-in.' }
            (Get-UiElement 'AutoCheck').IsChecked = $true
            $targets = 'www.youtube.com','i.ytimg.com','discord.com','cdn.discordapp.com',
                'chatgpt.com','claude.ai','gemini.google.com','aistudio.google.com','www.perplexity.ai'
            $requests = @{}
            $serveChecks = {
                while ($server.Pending()) {
                    $peer = $server.AcceptTcpClient()
                    try {
                        $peer.ReceiveTimeout = 1500
                        $wire = $peer.GetStream()
                        $reader = [IO.StreamReader]::new($wire)
                        $first = $reader.ReadLine()
                        if ($first -notmatch '^CONNECT ([a-z0-9.-]+):443 ' -or $targets -cnotcontains $Matches[1]) {
                            throw 'Unexpected probe target.'
                        }
                        $requests[$Matches[1]] = 1
                        while ($reader.ReadLine()) {}
                        $reply = [Text.Encoding]::ASCII.GetBytes("HTTP/1.1 403 Forbidden`r`nContent-Length: 0`r`nConnection: close`r`n`r`n")
                        $wire.Write($reply, 0, $reply.Length)
                    } finally { $peer.Close() }
                }
                (Get-UiElement 'Power').IsEnabled
            }
            Invoke-UiButton 'OverviewTab'
            Invoke-UiButton 'Power'
            Wait-UiCondition $serveChecks 'automatic HTTPS checks'
            if ($requests.Count -ne $targets.Count -or -not (Get-UiElement 'AdviceBox').IsVisible) {
                throw 'Expected a clear diagnosis for all nine blocked requests.'
            }
            foreach ($badge in 'YoutubeHealth', 'DiscordHealth', 'AiHealth') {
                $expected = if ($badge -eq 'AiHealth') { '0/5 HTTPS' } else { '0/2 HTTPS' }
                if ((Get-UiElement $badge).Text -ne $expected) { throw "Expected a failed result in $badge." }
            }
            $rows = (Get-UiElement 'Results').Children
            if ($rows.Count -ne $targets.Count) { throw 'The core lost HTTPS results.' }
            for ($i = 0; $i -lt $targets.Count; $i++) {
                $row = $rows[$i].Child
                if ($row.ToolTip -notmatch 'CONNECT 403' -or
                    $row.Children[$row.Children.Count - 1].Text -cne $targets[$i]) {
                    throw "Wrong host order or missing proxy diagnosis for $($targets[$i])."
                }
            }
            $changed = $type.GetMethod('OnAddressChanged', [Reflection.BindingFlags]'NonPublic, Instance')
            $null = $changed.Invoke($desktop, @($null, [EventArgs]::Empty))
            Invoke-UiEvents
            $warning = (Get-UiElement 'Message').Text
            function Assert-StaleCheck {
                if (-not (Get-UiElement 'Notice').IsVisible -or -not $warning -or
                    (Get-UiElement 'Message').Text -ne $warning -or (Get-UiElement 'AdviceBox').IsVisible -or
                    (Get-UiElement 'YoutubeHealth').Text -eq '0/2 HTTPS' -or
                    (Get-UiElement 'AiHealth').Text -match 'HTTPS' -or
                    $null -ne (Get-UiElement 'Results').Children[0].Child.ToolTip) {
                    throw 'A stale or cancelled check was presented as current.'
                }
            }
            Assert-StaleCheck

            # Stop a real check before replying to any CONNECT request.
            Invoke-UiButton 'HomeCheck'
            Wait-UiCondition { $server.Pending() -and (Get-UiElement 'Cancel').IsEnabled -and
                (Get-UiElement 'Cancel').IsVisible } 'pending requests before cancellation'
            Invoke-UiButton 'Cancel'
            Wait-UiCondition { (Get-UiElement 'Check').IsEnabled } 'cancelled check'
            while ($server.Pending()) { $server.AcceptTcpClient().Close() }
            Assert-StaleCheck

            # A change after the probe has started invalidates even a complete report.
            $requests.Clear()
            Invoke-UiButton 'HomeCheck'
            Wait-UiCondition { $server.Pending() } 'in-flight check'
            $null = $changed.Invoke($desktop, @($null, [EventArgs]::Empty))
            Wait-UiCondition $serveChecks 'check spanning a network change'
            if ($requests.Count -ne $targets.Count) { throw 'Missing requests during network change.' }
            Assert-StaleCheck

            # An event that arrived before the click may still be queued on the
            # dispatcher. A fresh, complete report clears the warning even at 0/9.
            $requests.Clear()
            $null = $changed.Invoke($desktop, @($null, [EventArgs]::Empty))
            Invoke-UiButton 'HomeCheck'
            Wait-UiCondition $serveChecks 'fresh manual check'
            foreach ($tab in 'HelpTab', 'OverviewTab') { Invoke-UiButton $tab }
            if ($requests.Count -ne $targets.Count -or (Get-UiElement 'Notice').IsVisible -or
                (Get-UiElement 'Message').Text -or -not (Get-UiElement 'AdviceBox').IsVisible -or
                (Get-UiElement 'YoutubeHealth').Text -ne '0/2 HTTPS' -or
                (Get-UiElement 'AiHealth').Text -ne '0/5 HTTPS' -or
                (Get-UiElement 'Results').Children[0].Child.ToolTip -notmatch 'CONNECT 403') {
                throw 'A completed check did not refresh diagnostics and dismiss the warning.'
            }
            Invoke-UiButton 'ProfilesTab'
            (Get-UiElement 'AutoCheck').IsChecked = $false
            (Get-UiElement 'Ai').IsChecked = $false
            Invoke-UiButton 'Ai'
            Invoke-UiButton 'ApplyProfile'
            Wait-UiCondition { (Get-UiElement 'Power').IsEnabled } 'restored diagnostic profile'
            Invoke-LocalPower
            $null = $type.GetMethod('ExitFromTray', $flags).Invoke($desktop, $null)
            Wait-UiCondition { -not $window.IsVisible } 'the diagnostic window to close'
            Assert-CleanExit $core
            Write-Host 'Auto-check, upstream 403, cancellation, stale data and manual refresh passed.'
        } catch {
            $window.remove_Closing($onClose)
            throw
        } finally { $server.Stop() }

        # Sign-in is silent: exercise the window that has never been shown,
        # including a direct exit from its tray menu.
        $core.Dispose()
        $core = $null
        $desktop = [Activator]::CreateInstance($type, $true)
        $window = $type.GetProperty('Window').GetValue($desktop, $null)
        $app.MainWindow = $window
        $type.GetField('startInTray', $flags).SetValue($desktop, $true)
        $type.GetMethod('ConfigureMotion', $flags).Invoke($desktop, @($true))
        (Get-UiElement 'ShowIntro').IsChecked = $true
        $task = $type.GetMethod('LaunchAsync', $flags).Invoke($desktop, $null)
        if ($window.IsVisible -or $app.Windows.Count -ne 1) { throw 'Sign-in displayed an intro or main window.' }
        Wait-UiCondition { $task.IsCompleted } 'background launch'
        $null = $task.GetAwaiter().GetResult()
        $type.GetField('updateTimer', $flags).GetValue($desktop).Stop()
        $core = Find-VolnaCore $PID
        if ($null -eq $core) { throw 'Sign-in core is missing.' }
        $icon = $type.GetField('tray', $flags).GetValue($desktop)
        if ($window.IsVisible -eq ($null -ne $icon) -or (Get-UiElement 'Flow').Children.Count) {
            throw 'Unexpected background state after sign-in.'
        }
        $null = $type.GetMethod('ExitFromTray', $flags).Invoke($desktop, $null)
        Wait-UiCondition { $type.GetField('finished', $flags).GetValue($desktop) } 'background exit'
        Assert-CleanExit $core
        Write-Host "Sign-in without animation, background launch and tray exit passed (tray: $($null -ne $icon))."
    }
} catch {
    # Preserve the nested exception, including any XAML line and position.
    Write-Host $_.ScriptStackTrace
    throw $_.Exception.ToString()
} finally {
    try {
        if ($null -ne $window -and $window.IsVisible) {
            $null = $type.GetMethod('ExitFromTray', $flags).Invoke($desktop, $null)
            Wait-UiCondition { -not $window.IsVisible } 'cleanup'
        }
    } finally {
        Clear-SmokeProcess $core
        if (-not $dispatcher.HasShutdownStarted) { $app.Shutdown() }
        [Threading.SynchronizationContext]::SetSynchronizationContext($oldContext)
    }
}

# Check the real entry point, process path, redirected pipes and WM_CLOSE.
$gui = Start-Process -FilePath $exePath -WorkingDirectory $dist -PassThru
$core = $null
try {
    $null = $gui.Handle
    $timer = [Diagnostics.Stopwatch]::StartNew()
    do {
        if ($gui.HasExited) { throw "Volna.exe exited during startup with code $($gui.ExitCode)." }
        if ($timer.Elapsed.TotalSeconds -gt 30) { throw 'Timed out waiting for the window and Volna.Core.exe.' }
        Start-Sleep -Milliseconds 150
        $gui.Refresh()
        if ($null -eq $core) { $core = Find-VolnaCore $gui.Id }
    } until ($null -ne $core -and $gui.MainWindowHandle -ne [IntPtr]::Zero -and $gui.MainWindowTitle -in @($mainTitle, 'Volna'))
    $null = $gui.WaitForInputIdle(5000)
    Start-Sleep -Milliseconds 700
    if ($core.HasExited) { throw 'Volna.Core.exe exited before the window closed.' }
    if (-not $gui.CloseMainWindow()) { throw 'The main window refused WM_CLOSE.' }
    Confirm-TrayExit $gui
    Assert-CleanExit $gui
    Assert-CleanExit $core
    Write-Host 'Desktop and backend exited successfully.'
} finally {
    Clear-SmokeProcess $gui
    Clear-SmokeProcess $core
}
