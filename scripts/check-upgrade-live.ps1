# Exercise the old WPF entry point and its real in-place update on a disposable
# GitHub Windows runner. Run with Windows PowerShell 5.1, without a GitHub token.
param([ValidateSet('0.2.4', '0.2.5', '0.2.6', '0.2.7', '0.2.8', '0.2.9', '0.3.0', '0.3.1', '1.0.0', '1.1.0', '1.1.1', '1.1.2', '1.1.3')][string]$FromVersion = '1.1.3', [switch]$Worker)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
if ($env:GITHUB_ACTIONS -cne 'true' -or $env:GITHUB_EVENT_NAME -cne 'workflow_dispatch' -or
    $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or
    $env:RUNNER_OS -ne 'Windows' -or $PSVersionTable.PSEdition -ne 'Desktop' -or
    -not [Environment]::Is64BitProcess) {
    throw 'This live test requires a GitHub-hosted runner and 64-bit Windows PowerShell.'
}

$pins = @{
    '0.2.4' = '18e6a1ee1fe1cdc495e734e160ef9b3fb5ae11d21eb9884e62e05b9ce1e8e05b'
    '0.2.5' = 'a1b43a8c83adda0ae2e2d5dff989868a0073b7995c7da9887438a06c82110b51'
    '0.2.6' = '86f9a305fb838607feec9900521c4a023ee751be99f5f627f02afbec0a30fead'
    '0.2.7' = '919f02699aa82673f717092e329c620b29270b715a603e5f3cba48832dd3cf20'
    '0.2.8' = 'd312cd9367c7359bad0067d4b250b2d7fa06c80977ad769604ff3a7d04bfcb06'
    '0.2.9' = '6614a0c70627fe361080f0700cb60864793cc6c56753638b730f9bede11937e6'
    '0.3.0' = 'b710fcdc9ec3cc15a4e80de7bd83a4fedabf093ee7f24266a5bdc2c248d47b75'
    '0.3.1' = '2446c1cfa6b9ab67593c1e8464f260fb633dd25722cdadcfd5aeb42a3ec82201'
    '1.0.0' = '55fcac2bdf3e72504cbdcc8feac6ef9c293b0c5a7506436f52eef03983c0fb99'
    '1.1.0' = 'c224a787d8478c4eaa2071bd8618ff4a74a253e40bd681993d3e726abd5850f6'
    '1.1.1' = '98e86ae6aac291515d2c0d0c62220644e088fc72bfd43276b2ed23a436fad995'
    '1.1.2' = '39ad4e2551586978df1b79f34e742cc7f34b3d096aa11deeb03ac66037008fc0'
    '1.1.3' = '392ce75db58e9a9b69e41b960fb7a2a96b637b9da07a8559f8123107c491070b'
}
# 0.2.6 shipped --prepare. Only earlier releases need a local test build
# when explicitly exercising the worker instead of their --update entry point.
$publishedWorker = [version]$FromVersion -ge [version]'0.2.6'
$useWorker = $publishedWorker -or $Worker
$testElevatedShell = $Worker -and $FromVersion -eq '0.2.4'
$installOnExit = $Worker -and $FromVersion -eq '0.2.5'
$account = $null
$password = $null
$created = $false
$root = if ($useWorker) {
    Join-Path $env:LOCALAPPDATA ('volna-upgrade-' + [Guid]::NewGuid().ToString('N'))
} else {
    Join-Path "$env:SystemDrive\" ('Volna-temporary-' + [Guid]::NewGuid().ToString('N'))
}
$folder = Join-Path $root 'install'
$exe = Join-Path $folder 'Volna.exe'
$core = Join-Path $folder 'app\Volna.Core.exe'
$setup = Join-Path $folder 'app\Volna.Setup.exe'
$launcher = Join-Path $root 'launch.ps1'
$diagnosis = Join-Path $root 'preflight.txt'
$ack = Join-Path $root 'started.txt'
$archive = Join-Path $root 'old.zip'
$old = $null
$broker = $null

# PowerShell wraps .NET task failures in MethodInvocationException.
# Keep the original exception type, never its message or request URL.
function Get-UpgradeFailure([System.Exception]$Failure) {
    $category = $Failure.GetBaseException().GetType().Name
    if ($category -cnotmatch '\A[A-Za-z][A-Za-z0-9]{0,80}\z') { return 'UnknownFailure' }
    return $category
}

function Get-ImageDigest([byte[]]$Bytes) {
    $sha = [Security.Cryptography.SHA256]::Create()
    try { return [BitConverter]::ToString($sha.ComputeHash($Bytes)).Replace('-', '') }
    finally { $sha.Dispose() }
}

# Run in a separate PowerShell so LoadFile preserves the launcher's real
# location and releases the mapped image before the test directory is removed.
function Test-ElevatedShellRecovery {
    param([string]$OfferKey)
    $ErrorActionPreference = 'Stop'
    $phase = 'check runner privileges'
    $link = $null
    $cancel = [Threading.CancellationTokenSource]::new()
    try {
        $who = [Security.Principal.WindowsPrincipal]::new([Security.Principal.WindowsIdentity]::GetCurrent())
        if (!$who.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'Expected admin.' }
        $phase = 'initialize the read-only worker identity check'
        Add-Type -TypeDefinition @'
using System;
using System.Diagnostics;
using System.Runtime.InteropServices;
using System.Security.Principal;
using Microsoft.Win32.SafeHandles;

public static class VolnaWorkerCheck {
    [DllImport("kernel32.dll")]
    private static extern bool GetNamedPipeServerProcessId(SafePipeHandle pipe, out int id);
    [DllImport("advapi32.dll")]
    private static extern bool OpenProcessToken(IntPtr process, uint access, out SafeAccessTokenHandle token);

    public static int StandardWorker(SafePipeHandle pipe) {
        int id;
        if (!GetNamedPipeServerProcessId(pipe, out id)) throw new InvalidOperationException();
        using (var worker = Process.GetProcessById(id)) {
            SafeAccessTokenHandle token;
            const uint Query = 8;
            if (!OpenProcessToken(worker.Handle, Query, out token)) throw new InvalidOperationException();
            using (token)
            using (var user = new WindowsIdentity(token.DangerousGetHandle()))
            using (var runner = WindowsIdentity.GetCurrent()) {
                // Groups contains enabled SIDs, excluding deny-only membership.
                var admins = new SecurityIdentifier(WellKnownSidType.BuiltinAdministratorsSid, null);
                if (!user.User.Equals(runner.User) || user.Groups.Contains(admins))
                    throw new UnauthorizedAccessException();
            }
        }
        return id;
    }
}
'@
        $phase = 'prepare after the elevated shell returns NeedStandardUser'
        $image = Join-Path $PSScriptRoot 'install\Volna.exe'
        $build = [Reflection.Assembly]::LoadFile($image)
        $desktop = $build.GetType('Volna.Desktop', $true)
        $prepare = $desktop.GetMethod('PrepareAsUser', [Reflection.BindingFlags]'Static, NonPublic')
        # This branch must actually receive NeedStandardUser from its first
        # launch. The production method consumes ReadyToInstall on the retry.
        $cancel.CancelAfter(130000)
        $task = $prepare.Invoke($null, @($OfferKey, $cancel.Token, $true))
        $link = $task.GetAwaiter().GetResult()
        $phase = 'verify the privileges of the worker serving the pipe'
        $pipe = $link.GetType().GetField('pipe', [Reflection.BindingFlags]'Instance, NonPublic').GetValue($link)
        $workerId = [VolnaWorkerCheck]::StandardWorker($pipe.SafePipeHandle)
        $ack = Join-Path $PSScriptRoot 'started.txt'
        [IO.File]::WriteAllText("$ack.new", [string]$workerId)
        [IO.File]::Move("$ack.new", $ack)
        $phase = 'confirm installation by the verified standard worker'
        if ([Console]::ReadLine() -cne 'confirm') { throw 'Missing approval.' }
        $link.Send([byte]2)
        if ($link.Receive(30000) -ne 3) { throw 'Restart failed.' }
    } catch {
        Write-Host "Failed to $phase ($($_.Exception.GetBaseException().GetType().Name))."
        exit 1
    } finally {
        if ($link) { $link.Dispose() }
        $cancel.Dispose()
    }
}

# Restrict process checks and cleanup to the two images in this test directory.
function Get-UpgradeProcesses {
    foreach ($process in Get-Process -Name 'Volna', 'Volna.Core', 'Volna.Setup' -ErrorAction SilentlyContinue) {
        try {
            if ($process.MainModule.FileName -in @($exe, $core, $setup)) { $process }
        } catch [InvalidOperationException] { } # Process exited during enumeration.
    }
}

function Show-UpgradeState($process) {
    Add-Type -AssemblyName UIAutomationClient,UIAutomationTypes
    $process.Refresh()
    Write-Host "On disk $([Diagnostics.FileVersionInfo]::GetVersionInfo($exe).FileVersion)."
    Write-Host "Running images: $((Get-UpgradeProcesses | ForEach-Object {$_.ProcessName}) -join ', ')."
    $match = [System.Windows.Automation.PropertyCondition]::new(
        [System.Windows.Automation.AutomationElement]::ProcessIdProperty, $process.Id)
    $windows = [System.Windows.Automation.AutomationElement]::RootElement.FindAll(
        [System.Windows.Automation.TreeScope]::Children, $match)
    $versionSeen = $false
    $starting = $false
    $dialog = $false
    foreach ($w in $windows) {
        $controls = $w.FindAll([System.Windows.Automation.TreeScope]::Descendants, [System.Windows.Automation.Condition]::TrueCondition)
        foreach ($c in $controls) {
            $id = $c.Current.AutomationId
            $label = $c.Current.Name
            if ($id -eq 'Version' -and $label.EndsWith($next)) { $versionSeen = $true }
            if ($id -eq 'Status' -and $label -like 'Starting*') { $starting = $true }
            if ($c.Current.ClassName -eq '#32770') { $dialog = $true }
            if ($id -in @('Version','UpdateStatus','CheckUpdate','UpdateNow','Message','Status') -or
                $c.Current.ClassName -in @('Static','#32770') -or $c.Current.FrameworkId -eq 'Win32') {
                if ($label -and $label.Length -lt 400 -and $label -notmatch 'https?://') {
                    $safe = $label -replace '[a-zA-Z]:[\\/][^''"]+','(path)' -replace '[0-9a-f]{24,}', '(hash)'
                    Write-Host "Control $id | $safe"
                }
            }
        }
    }
    return $versionSeen -and !$starting -and !$dialog
}

try {
    $stage = 'create the isolated test directory'
    if ($useWorker) {
        $null = New-Item -ItemType Directory -Path $root
    } else {
        # The old core checks token elevation separately from group membership.
        # Use a real standard account for it, with no administrator membership.
        $stage = 'create a temporary standard local account'
        $name = 'volna' + [Guid]::NewGuid().ToString('N').Substring(0, 12)
        $password = [Security.SecureString]::new()
        $random = [byte[]]::new(32)
        $rng = [Security.Cryptography.RandomNumberGenerator]::Create()
        try {
            $rng.GetBytes($random)
            $alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789!_'
            foreach ($value in $random) { $password.AppendChar($alphabet[$value -band 63]) }
            foreach ($char in 'aB3!'.ToCharArray()) { $password.AppendChar($char) }
            $password.MakeReadOnly()
        } finally {
            [Array]::Clear($random, 0, $random.Length)
            $rng.Dispose()
        }
        $account = New-LocalUser -Name $name -Password $password -AccountExpires (Get-Date).AddHours(1)
        $users = [Security.Principal.SecurityIdentifier]::new('S-1-5-32-545')
        if (!(Get-LocalGroupMember -SID $users | Where-Object { $_.SID -eq $account.SID })) {
            Add-LocalGroupMember -SID $users -Member $account
        }
        $credential = [Management.Automation.PSCredential]::new("$env:COMPUTERNAME\$name", $password)

        # Create with a protected ACL from the outset. Neither the user nor
        # its children need access to the runner's own profile or checkout.
        $stage = 'create the private installation directory'
        $acl = [Security.AccessControl.DirectorySecurity]::new()
        $acl.SetAccessRuleProtection($true, $false)
        foreach ($sid in 'S-1-5-18', 'S-1-5-32-544', $account.SID.Value) {
            $rights = if ($sid -eq $account.SID.Value) { 'Modify' } else { 'FullControl' }
            $acl.AddAccessRule([Security.AccessControl.FileSystemAccessRule]::new(
                [Security.Principal.SecurityIdentifier]::new($sid), $rights,
                'ContainerInherit, ObjectInherit', 'None', 'Allow'))
        }
        if (Test-Path -LiteralPath $root) { throw 'Test directory already exists.' }
        $null = [IO.Directory]::CreateDirectory($root, $acl)
    }
    $created = $true
    $stage = 'download the pinned source ZIP'
    $url = "https://github.com/byShadow64/volna/releases/download/v$FromVersion/Volna-$FromVersion-windows-amd64.zip"
    $ProgressPreference = 'SilentlyContinue'
    Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $archive -TimeoutSec 90
    $stage = 'verify the pinned source ZIP'
    if ((Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash -ne $pins[$FromVersion]) {
        throw 'Unexpected source digest.'
    }
    Add-Type -AssemblyName System.IO.Compression.FileSystem, System.IO.Compression
    [IO.Compression.ZipFile]::ExtractToDirectory($archive, $folder)

    # Read the pinned assembly into memory. LoadFrom would lock the very file
    # the test is trying to replace. The reference download is never executed.
    $stage = 'load the pinned updater assembly'
    $assembly = [Reflection.Assembly]::Load([IO.File]::ReadAllBytes($exe))
    if ($assembly.GetName().Version.ToString(3) -ne $FromVersion) { throw 'Wrong source version.' }
    $feed = $assembly.GetType('Volna.ReleaseFeed', $true)
    $ct = [Threading.CancellationToken]::None
    $stage = 'fetch and verify the latest release metadata'
    $task = $feed.GetMethod('LatestAsync').Invoke($null, @($FromVersion, $ct))
    $next = $task.GetAwaiter().GetResult()
    if (!$next) { throw 'No newer stable release.' }
    $stage = 'derive the release offer key'
    $key = $feed.GetMethod('OfferKey').Invoke($null, @($next))
    if ($key -cnotmatch '\A[a-f0-9]{64}\z') { throw 'Missing offer key.' }
    $stage = 'download and verify the release payload'
    $task = $feed.GetMethod('DownloadAsync').Invoke($null, @($FromVersion, $next, $ct))
    $payload = $task.GetAwaiter().GetResult()
    if ($payload.Version -ne $next) { throw 'Unexpected reference version.' }
    $stage = 'compare the verified image digests'
    $expectedExe = Get-ImageDigest $payload.Desktop
    $expectedCore = Get-ImageDigest $payload.Core
    Write-Host "Verified v$FromVersion and both reference images for v$next."

    $installed = $FromVersion
    $nonce = 'legacy'
    $build = $assembly
    if ($useWorker -and !$publishedWorker) {
        $stage = 'stage a test copy of the current updater'
        $installed = '0.0.1'
        Copy-Item -LiteralPath 'dist/Volna.exe' -Destination $exe -Force
        Copy-Item -LiteralPath 'dist/app/Volna.Core.exe' -Destination $core -Force
        $build = [Reflection.Assembly]::Load([IO.File]::ReadAllBytes($exe))
        if ($build.GetName().Version.ToString(3) -ne $installed) { throw 'Unexpected test build.' }
    }
    if ($useWorker) {
        $stage = 'record the original executable pair before preparation'
        $originalExe = (Get-FileHash -LiteralPath $exe -Algorithm SHA256).Hash
        $originalCore = (Get-FileHash -LiteralPath $core -Algorithm SHA256).Hash
        $nonce = [Guid]::NewGuid().ToString('N')
    }

    if ($testElevatedShell) {
        $stage = 'exercise automatic recovery from an elevated shell'
        [IO.File]::WriteAllText($launcher, ${function:Test-ElevatedShellRecovery}.ToString())
        $info = [Diagnostics.ProcessStartInfo]::new("$PSHOME\powershell.exe")
        $info.Arguments = '-NoLogo -NoProfile -NonInteractive -STA -File "{0}" {1}' -f $launcher, $key
        $info.UseShellExecute = $false
        $info.RedirectStandardInput = $true
        $broker = [Diagnostics.Process]::Start($info)
    } else {
        $stage = 'start a non-administrator Windows PowerShell process'
        [IO.File]::WriteAllText($launcher, @'
param([string]$OfferKey, [string]$Nonce)
$ErrorActionPreference = 'Stop'
$ack = Join-Path $PSScriptRoot 'started.txt'
try {
    $user = [Security.Principal.WindowsPrincipal]::new([Security.Principal.WindowsIdentity]::GetCurrent())
    if ($user.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'Still elevated.' }
    if ($OfferKey -cnotmatch '\A[a-f0-9]{64}\z') { throw 'Invalid key.' }
    $folder = Join-Path $PSScriptRoot 'install'
    $diagnosis = Join-Path $PSScriptRoot 'preflight.txt'
    $images = @('Volna.exe','app\Volna.Core.exe')
    foreach ($name in $images) {
        try {
            $item = Join-Path $folder $name
            $reader = [IO.File]::OpenRead($item)
            $reader.Dispose()
            $probe = "$item.test"
            $file = [IO.File]::Open($probe,'CreateNew','Write','None')
            $file.Dispose()
            [IO.File]::Delete($probe)
            [IO.File]::AppendAllText($diagnosis, "Read and stage $name OK. ")
        } catch { [IO.File]::AppendAllText($diagnosis, "Cannot stage $name. ") }
    }
    if ($Nonce -ne 'legacy') {
        $build = [Reflection.Assembly]::Load([IO.File]::ReadAllBytes((Join-Path $folder 'Volna.exe')))
        try {
            $build.GetType('Volna.UpdateFiles',$true).GetMethod('CheckDestination').Invoke($null,@([IO.Path]::Combine($folder,'Volna.exe')))
            [IO.File]::AppendAllText($diagnosis, 'Destination verified before startup.')
        } catch {
            $ex = $_.Exception.GetBaseException()
            $frames = [Regex]::Matches([string]$_.Exception.ToString(), 'Volna.UpdateFiles[.+a-zA-Z0-9_]+') | ForEach-Object {$_.Value}
            [IO.File]::AppendAllText($diagnosis, "Destination: $($ex.GetType().Name) $($ex.HResult) $frames.")
        }
    }
    $start = [Diagnostics.ProcessStartInfo]::new()
    $start.FileName = Join-Path $folder 'Volna.exe'
    $start.WorkingDirectory = $folder
    $start.UseShellExecute = $false
    $start.Arguments = "--update $OfferKey"
    if ($Nonce -cmatch '^[a-f0-9]{32}$') { $start.Arguments = "--prepare $OfferKey $Nonce" }
    $app = [Diagnostics.Process]::Start($start)
    [IO.File]::WriteAllText("$ack.new", [string]$app.Id)
    [IO.File]::Move("$ack.new", $ack)
    # Keep the new user's profile loaded through the second WPF launch.
    if ($Nonce -eq 'legacy') { Start-Sleep -Seconds 180 }
} catch { [IO.File]::WriteAllText($ack, 'refused') }
'@)
        if ($useWorker) {
            $info = [Diagnostics.ProcessStartInfo]::new()
            $info.FileName = Join-Path $env:SystemRoot 'System32\runas.exe'
            $info.Arguments = '/trustlevel:0x20000 "\"{0}\powershell.exe\" -NoLogo -NoProfile -NonInteractive -File \"{1}\" {2} {3}"' -f $PSHOME, $launcher, $key, $nonce
            $info.UseShellExecute = $false
            $info.CreateNoWindow = $true
            $info.RedirectStandardOutput = $true
            $info.RedirectStandardError = $true
            $broker = [Diagnostics.Process]::Start($info)
        } else {
            $stage = 'launch the old updater with a standard local profile'
            $broker = Start-Process -FilePath "$PSHOME\powershell.exe" -Credential $credential -LoadUserProfile `
                -WorkingDirectory $root -ArgumentList '-NoLogo', '-NoProfile', '-NonInteractive', '-File', $launcher, $key, $nonce -PassThru
        }
    }
    $timeout = if ($testElevatedShell) { 145 } else { 25 }
    $timer = [Diagnostics.Stopwatch]::StartNew()
    do {
        if ($broker.HasExited -and $broker.ExitCode -ne 0) { throw 'Basic User launch failed.' }
        if ($timer.Elapsed.TotalSeconds -gt $timeout) { throw 'No Basic User acknowledgement.' }
        Start-Sleep -Milliseconds 50
        $result = if ([IO.File]::Exists($ack)) { [IO.File]::ReadAllText($ack) }
    } until ($result)
    if ($result -notmatch '^[1-9][0-9]*$') { throw 'Ordinary launch refused.' }
    if (Test-Path -LiteralPath $diagnosis) { Write-Host ([IO.File]::ReadAllText($diagnosis)) }
    $stage = 'observe the original WPF process'
    $old = [Diagnostics.Process]::GetProcessById([int]$result)
    $null = $old.Handle
    $expectedProcess = if ($testElevatedShell) { $setup } else { $exe }
    if ($old.MainModule.FileName -ne $expectedProcess) { throw 'Unexpected source process.' }
    Write-Host "Started the v$installed WPF updater without administrator rights."

    if ($useWorker) {
        $link = $null
        try {
            if (!$testElevatedShell) {
                $stage = 'connect to the unprivileged update worker'
                $type = $build.GetType('Volna.UpdateLink', $true)
                $link = $type.GetMethod('Connect').Invoke($null, @($nonce))
                $status = $link.Receive(100000)
                Write-Host "Preparation status $status."
                if ($status -ne 1) { throw 'Worker failed to prepare.' }
            }
            $stage = 'verify preparation with the current installation still in place'
            if ($old.MainWindowHandle -ne [IntPtr]::Zero -or
                (Get-FileHash -LiteralPath $exe -Algorithm SHA256).Hash -ne $originalExe -or
                (Get-FileHash -LiteralPath $core -Algorithm SHA256).Hash -ne $originalCore) {
                throw 'Preflight changed the installed copy.'
            }
            $stage = 'approve verified package and check worker result'
            if ($testElevatedShell) {
                Write-Host 'Elevated launch refused, automatic retry prepared by a verified standard user.'
                $broker.StandardInput.WriteLine('confirm')
                $broker.StandardInput.Close()
                if (!$broker.WaitForExit(35000) -or $broker.ExitCode -ne 0) { throw 'Recovery failed.' }
            } else {
                $decision = if ($installOnExit) { 11 } else { 2 }
                $link.Send([byte]$decision)
                $status = $link.Receive(30000)
                Write-Host "Installation status $status."
                if ($status -ne 3) { throw 'Worker failed to install or restart.' }
            }
        } finally { if ($link) { $link.Dispose() } }
    }

    $stage = 'wait for installation and successful exit of the old WPF process'
    if (-not $old.WaitForExit(12000)) { $null = Show-UpgradeState $old; if ((Get-UpgradeProcesses | Measure-Object).Count -lt 2) { throw "No core is running." } }
    if (-not $old.WaitForExit(100000) -or $old.ExitCode -ne 0) { $null = Show-UpgradeState $old; throw 'Update did not finish.' }
    $stage = 'verify the installed executable pair'
    if ((Get-FileHash -LiteralPath $exe -Algorithm SHA256).Hash -ne $expectedExe -or
        (Get-FileHash -LiteralPath $core -Algorithm SHA256).Hash -ne $expectedCore) {
        throw 'Installed images differ from the approved release.'
    }
    if ($installOnExit) {
        $stage = 'verify installation on exit without an automatic restart'
        $timer.Restart()
        do {
            if (Get-UpgradeProcesses) { throw 'Unexpected restart after ConfirmExit.' }
            Start-Sleep -Milliseconds 200
        } while ($timer.Elapsed.TotalSeconds -lt 3)
        Write-Host "PASS | v$installed to v$next | ConfirmExit, both installed hashes, worker exited, no restart."
        return
    }
    $stage = 'verify the restarted window, process version and child core'
    $title = [Regex]::Unescape('\u0412\u043e\u043b\u043d\u0430')
    $timer.Restart()
    $backend = $null
    do {
        if ($timer.Elapsed.TotalSeconds -gt 35) { throw 'Updated window did not appear.' }
        Start-Sleep -Milliseconds 200
        $gui = Get-UpgradeProcesses | Where-Object {
            $_.Id -ne $old.Id -and $_.MainModule.FileName -eq $exe -and
            $_.MainWindowHandle -ne [IntPtr]::Zero -and $_.MainWindowTitle -in @($title, 'Volna')
        } | Select-Object -First 1
        if (!$gui) { continue }
        $filter = "Name = 'Volna.Core.exe' AND ParentProcessId = $($gui.Id)"
        $backend = Get-CimInstance Win32_Process -Filter $filter | Where-Object { $_.ExecutablePath -eq $core }
    } until ($gui -and $backend)
    # Wait until the intro has yielded to the main desktop and its core.
    Start-Sleep -Seconds 4
    $gui.Refresh()
    $stage = 'check the main window after the intro'
    Write-Host "Window exists: $($gui.MainWindowHandle -ne [IntPtr]::Zero). Version $($gui.MainModule.FileVersionInfo.FileVersion). Expected $next.0."
    if (!(Show-UpgradeState $gui)) { throw 'New window did not finish starting.' }
    $stage = 'verify file version, title and child PID after the intro'
    if ($gui.HasExited -or $gui.MainModule.FileVersionInfo.FileVersion -ne "$next.0" -or
        $gui.MainWindowTitle -notin @($title, 'Volna') -or
        !(Get-Process -Id $backend.ProcessId -ErrorAction SilentlyContinue)) {
        throw 'Unexpected version or early process exit.'
    }
    if ([version]$installed -ge [version]'0.3.0') {
        $stage = 'check the installer after the confirmed desktop restart'
        $timer.Restart()
        do {
            if ($timer.Elapsed.TotalSeconds -gt 25) { throw 'Installer cleanup did not complete.' }
            Start-Sleep -Milliseconds 250
        } until ([IO.File]::Exists($setup) -and
            [Diagnostics.FileVersionInfo]::GetVersionInfo($setup).FileVersion -eq "$next.0" -and
            [IO.Directory]::GetFiles((Split-Path $setup), 'Volna.Setup.exe*').Count -eq 1 -and
            ![IO.File]::Exists((Join-Path $folder '.volna-update.receipt')) -and
            ![IO.File]::Exists((Join-Path $folder '.volna-update.transaction')))
        Write-Host "Verified a single v$next installer and clean recovery state."
    }
    Write-Host "PASS | v$installed to v$next | old process exited, both hashes, restarted WPF window and core verified."
} catch {
    # Never print network exceptions, signed CDN URLs, user paths or command lines.
    throw "Failed to $stage ($(Get-UpgradeFailure $_.Exception))."
} finally {
    try {
        if ($old) { $old.Dispose() }
        foreach ($process in Get-UpgradeProcesses) {
            try {
                if (!$process.HasExited) { $process.Kill(); $null = $process.WaitForExit(5000) }
            } catch [InvalidOperationException] { }
            finally { $process.Dispose() }
        }
    } finally {
        try {
            if ($broker) {
                if (!$broker.HasExited) { $broker.Kill(); $null = $broker.WaitForExit(5000) }
                $broker.Dispose()
            }
            if ($created) { [IO.Directory]::Delete($root, $true) }
        } finally {
            if ($password) { $password.Dispose() }
            if ($account) { Remove-LocalUser -SID $account.SID }
        }
    }
}
