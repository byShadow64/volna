# WPF owns the modal dispatcher. Queue a response so no keyboard, mouse or
# interactive desktop is needed, including on runners without Explorer.
function Test-Tray($Desktop) {
    $flags = [Reflection.BindingFlags]'NonPublic, Instance'
    $type = $Desktop.GetType()
    $create = $type.GetMethod('CreateCloseDialog', $flags)
    foreach ($dark in $false, $true) {
        if ($dark) { Invoke-UiButton 'Theme' }
        try {
            $surface = $window.Resources['Surface']
            $color = $surface.GetAnimationBaseValue([System.Windows.Media.SolidColorBrush]::ColorProperty)
            Wait-UiCondition { $surface.Color -eq $color } 'the dialog theme'
            $dialog = $create.Invoke($Desktop, $null)
            $capture = @{ Error = $null; Bitmap = $null }
            $answer = [Action]{
                try {
                    $dialog.UpdateLayout()
                    $root = $dialog.FindName('DialogRoot')
                    $stop = $dialog.FindName('StopAndExit')
                    $hide = $dialog.FindName('SendToTray')
                    if (-not $stop.IsVisible -or -not $hide.IsVisible -or -not $hide.IsDefault -or
                        -not $dialog.FindName('Dismiss').IsCancel -or -not $dialog.FindName('Question').Text.EndsWith('?') -or
                        [System.Windows.Automation.AutomationProperties]::GetAutomationId($stop) -ne 'StopAndExit' -or
                        [System.Windows.Automation.AutomationProperties]::GetAutomationId($dialog) -ne 'CloseDialog') {
                        throw 'Unexpected close dialog controls.'
                    }
                    $bitmap = [System.Windows.Media.Imaging.RenderTargetBitmap]::new(
                        [Math]::Ceiling($root.ActualWidth), [Math]::Ceiling($root.ActualHeight),
                        96, 96, [System.Windows.Media.PixelFormats]::Pbgra32)
                    $bitmap.Render($root)
                    $capture.Bitmap = $bitmap
                    if ($dark) {
                        $click = [System.Windows.Controls.Primitives.ButtonBase]::ClickEvent
                        $stop.RaiseEvent([System.Windows.RoutedEventArgs]::new($click, $stop))
                    }
                } catch { $capture.Error = $_ }
                finally { if ($dialog.IsVisible) { $dialog.Close() } }
            }
            $null = $dialog.Dispatcher.BeginInvoke([System.Windows.Threading.DispatcherPriority]::Background, $answer)
            $result = $dialog.ShowDialog()
            if ($null -ne $capture.Error) { throw $capture.Error }
            if (($result -eq $true) -ne $dark -or -not $window.IsVisible) { throw 'Incorrect close decision.' }
            $name = if ($dark) { 'close-dark.png' } else { 'close.png' }
            Save-IntroPng $capture.Bitmap (Join-Path $outputDir $name)
        } finally {
            if ($dark) { Invoke-UiButton 'Theme' }
        }
    }

    $tray = $type.GetField('tray', $flags)
    $hidden = $type.GetMethod('HideToTray', $flags).Invoke($Desktop, $null)
    try {
        if ($hidden -eq $window.IsVisible -or $hidden -ne ($null -ne $tray.GetValue($Desktop))) {
            throw 'The visibility of the main window does not match the tray registration.'
        }
        if (-not $hidden) {
            # The failed registration must leave the window visible. Exercise
            # the restore path separately when the shell is unavailable.
            $window.Hide()
        }
        if ($window.IsVisible) { throw 'The main window is still visible.' }
    } finally {
        $type.GetMethod('RestoreFromTray', $flags).Invoke($Desktop, $null)
    }
    Invoke-UiEvents
    if (-not $window.IsVisible -or $null -ne $tray.GetValue($Desktop)) { throw 'Tray restore failed.' }
    Write-Host "Close dialog, cancellation and window restore passed (shell icon registered: $hidden)."
}

function Test-Startup($Desktop) {
    $flags = [Reflection.BindingFlags]'NonPublic, Static'
    $type = $Desktop.GetType()
    $register = $type.GetMethod('Register', $flags)
    $read = $type.GetMethod('IsRegistered', $flags)
    $name = 'byShadow64.Volna'
    $expected = '"' + $type.Assembly.Location + '" --startup'
    $path = 'Software\Volna-test-' + [Guid]::NewGuid().ToString('N')
    $root = [Microsoft.Win32.Registry]::CurrentUser
    $key = $root.CreateSubKey($path, $true, [Microsoft.Win32.RegistryOptions]::Volatile)
    try {
        $key.SetValue('OtherApp', 'unchanged')
        if ($read.Invoke($null, @($key))) { throw 'Unexpected startup entry in a new key.' }
        $register.Invoke($null, @($key, $true))
        if (-not $read.Invoke($null, @($key)) -or $key.GetValue($name) -cne $expected -or
            $key.GetValueKind($name) -ne [Microsoft.Win32.RegistryValueKind]::String) {
            throw 'The startup command must contain the quoted executable path and --startup only.'
        }
        $register.Invoke($null, @($key, $false))
        if ($read.Invoke($null, @($key)) -or $null -ne $key.GetValue($name)) {
            throw 'The startup entry survived removal.'
        }
        foreach ($other in '"C:\Other\Volna.exe" --startup', ($expected + ' --extra')) {
            $key.SetValue($name, $other)
            if ($read.Invoke($null, @($key))) { throw 'Accepted a foreign startup entry.' }
            $register.Invoke($null, @($key, $false))
            if ($key.GetValue($name) -cne $other) { throw 'Removed a foreign startup entry.' }
            $rejected = $false
            try { $register.Invoke($null, @($key, $true)) }
            catch {
                if ($_.Exception.GetBaseException() -isnot [InvalidOperationException]) { throw }
                $rejected = $true
            }
            if (-not $rejected -or $key.GetValue($name) -cne $other) { throw 'Startup conflict was not preserved.' }
        }
        if ($key.GetValue('OtherApp') -cne 'unchanged') { throw 'Modified another startup value.' }
    } finally {
        $key.Dispose()
        $root.DeleteSubKey($path, $false)
    }
    Write-Host 'Startup registration and conflict checks passed in a temporary HKCU key.'
}

function Confirm-TrayExit([Diagnostics.Process]$Gui) {
    # UI Automation runs on an MTA worker. Bound the wait even if a provider
    # stops responding, and search only this process's windows and controls.
    Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes, WindowsBase
    if (-not ('VolnaCloseCheck' -as [type])) {
        $references = @('System.dll', 'System.Core.dll', [System.Windows.Rect].Assembly.Location,
            [System.Windows.Automation.AutomationElement].Assembly.Location,
            [System.Windows.Automation.AutomationProperty].Assembly.Location)
        Add-Type -ReferencedAssemblies $references -TypeDefinition @'
using System;
using System.Diagnostics;
using System.Threading;
using System.Threading.Tasks;
using System.Windows.Automation;

public static class VolnaCloseCheck
{
    public static Task Confirm(Process app)
    {
        return Task.Run(() => {
            var process = new PropertyCondition(AutomationElement.ProcessIdProperty, app.Id);
            var dialogId = new PropertyCondition(AutomationElement.AutomationIdProperty, "CloseDialog");
            var stopId = new PropertyCondition(AutomationElement.AutomationIdProperty, "StopAndExit");
            var clock = Stopwatch.StartNew();
            while (clock.ElapsedMilliseconds < 15000 && !app.HasExited)
            {
                try
                {
                    var windows = AutomationElement.RootElement.FindAll(TreeScope.Children, process);
                    foreach (AutomationElement window in windows)
                    {
                        var dialog = window.Current.AutomationId == "CloseDialog" ? window :
                            window.FindFirst(TreeScope.Descendants, dialogId);
                        if (dialog == null || dialog.Current.ProcessId != app.Id) continue;
                        var button = dialog.FindFirst(TreeScope.Descendants, stopId);
                        object pattern;
                        if (button == null || button.Current.ProcessId != app.Id || !button.Current.IsEnabled ||
                            !button.TryGetCurrentPattern(InvokePattern.Pattern, out pattern)) continue;
                        ((InvokePattern)pattern).Invoke();
                        return;
                    }
                }
                catch (ElementNotAvailableException) { }
                Thread.Sleep(100);
            }
            throw new InvalidOperationException("The Volna process did not expose its StopAndExit button.");
        });
    }
}
'@
    }
    $task = [VolnaCloseCheck]::Confirm($Gui)
    if (-not $task.Wait(20000)) { throw 'UI Automation timed out while confirming the exit.' }
    Write-Host 'Confirmed the external close dialog via UI Automation.'
}

function Test-ActiveTray($Desktop) {
    $flags = [Reflection.BindingFlags]'NonPublic, Instance'
    $type = $Desktop.GetType()
    # Do not request a real hide on a machine without Explorer: that path
    # correctly opens an informational message box and needs a human.
    if (-not $type.GetMethod('HideToTray', $flags).Invoke($Desktop, $null)) { return }
    $type.GetMethod('RestoreFromTray', $flags).Invoke($Desktop, $null)
    Invoke-UiEvents
    $answer = [Action]{
        $dialog = $window.OwnedWindows[0]
        $button = $dialog.FindName('SendToTray')
        $click = [System.Windows.Controls.Primitives.ButtonBase]::ClickEvent
        $button.RaiseEvent([System.Windows.RoutedEventArgs]::new($click, $button))
    }
    $null = $window.Dispatcher.BeginInvoke([System.Windows.Threading.DispatcherPriority]::Background, $answer)
    $window.Close()
    Wait-UiCondition { -not $window.IsVisible } 'close to tray'
    if ((Get-UiElement 'Flow').Children.Count -or $type.GetField('trafficTimer', $flags).GetValue($Desktop).IsEnabled) {
        throw 'Animation or traffic sampling still running in the tray.'
    }
    $type.GetMethod('RestoreFromTray', $flags).Invoke($Desktop, $null)
    Wait-UiCondition { (Get-UiElement 'Flow').IsVisible } 'active wave after tray restore'
    Write-Host 'Closing to tray with an active profile, pause and restore passed.'
}
