# Dot-source from check-desktop.ps1 after loading the packaged Volna.exe.
# All executable writes and process launches are confined to the test folder.
function Test-UpdateFiles([Reflection.Assembly]$Assembly) {
    $ErrorActionPreference = 'Stop'
    $type = $Assembly.GetType('Volna.UpdateFiles', $true)
    $check = $type.GetMethod('CheckDestination')
    $install = $type.GetMethod('Install')
    $cleanup = $type.GetMethod('Cleanup')
    $model = $Assembly.GetType('Volna.UpdatePayload', $true)
    $payload = [Activator]::CreateInstance($model, $true)
    $source = $Assembly.Location
    $sourceCore = Join-Path ([IO.Path]::GetDirectoryName($source)) 'app\Volna.Core.exe'
    $model.GetField('Version').SetValue($payload, $Assembly.GetName().Version.ToString(3))
    $model.GetField('Desktop').SetValue($payload, [IO.File]::ReadAllBytes($source))
    $model.GetField('Core').SetValue($payload, [IO.File]::ReadAllBytes($sourceCore))

    $sandbox = Join-Path ([IO.Path]::GetTempPath()) ('Volna test ' + [Guid]::NewGuid().ToString('N'))
    $root = [IO.Path]::Combine($sandbox, 'install')
    $appDir = Join-Path $root 'app'
    $exe = Join-Path $root 'Volna.exe'
    $core = Join-Path $appDir 'Volna.Core.exe'
    $keep = Join-Path $root 'Volna.exe.00000000000000000000000000000000.bak'
    $marker = Join-Path $root '.volna-update.receipt'
    $child = $null

    function Get-ImageDigest([string]$Path) {
        return (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash
    }

    function Assert-Destination([string]$Path, [switch]$Blocked) {
        try { $null = $check.Invoke($null, @($Path.PSObject.BaseObject)) }
        catch {
            $cause = $_.Exception.GetBaseException()
            if (-not $Blocked -or ($cause -isnot [IO.IOException] -and
                $cause -isnot [UnauthorizedAccessException] -and
                $cause -isnot [ComponentModel.Win32Exception])) { throw }
            return
        }
        if ($Blocked) { throw "Preflight accepted an unsafe destination: $Path" }
    }

    function Assert-UpdateBlocked([string]$Folder) {
        $blocked = $false
        try { $null = $install.Invoke($null, @($Folder.PSObject.BaseObject, $payload.PSObject.BaseObject, $expectedVersion, $expectedCore)) }
        catch {
            $cause = $_.Exception.GetBaseException()
            if ($cause -isnot [IO.IOException] -and $cause -isnot [UnauthorizedAccessException] -and
                $cause -isnot [ComponentModel.Win32Exception]) { throw }
            $blocked = $true
        }
        if (-not $blocked) { throw 'Unsafe update was accepted.' }
        if ((Get-ImageDigest $exe) -ne $oldDesktop -or (Get-ImageDigest $core) -ne $oldCore) {
            throw 'The original executable pair was not restored.'
        }
    }

    try {
        # The WPF assembly is loaded and its actual core is running.
        Assert-Destination $source
        $null = [IO.Directory]::CreateDirectory($appDir)
        # findstr waits on redirected stdin without a window or network access.
        [IO.File]::Copy((Join-Path ([Environment]::SystemDirectory) 'findstr.exe'), $exe)
        [IO.File]::Copy((Join-Path ([Environment]::SystemDirectory) 'where.exe'), $core)
        [IO.File]::WriteAllText($keep, 'unrelated backup')
        $oldDesktop = Get-ImageDigest $exe
        $oldCore = Get-ImageDigest $core
        $expectedVersion = [Diagnostics.FileVersionInfo]::GetVersionInfo($exe).FileVersion
        $expectedCore = $oldCore
        # Simulate another updater still committing or a pair which was
        # replaced since this worker prepared its update.
        $gate = Join-Path $root '.volna-update.lock'
        [IO.File]::WriteAllText($gate, 'other installer')
        try {
            Assert-UpdateBlocked $root
            if ([IO.File]::ReadAllText($gate) -ne 'other installer') { throw 'Another install lock was modified.' }
        } finally { [IO.File]::Delete($gate) }
        $expectedVersion = '0.0.0.0'
        try { Assert-UpdateBlocked $root }
        finally { $expectedVersion = [Diagnostics.FileVersionInfo]::GetVersionInfo($exe).FileVersion }
        $expectedCore = '0' * 64
        try { Assert-UpdateBlocked $root }
        finally { $expectedCore = $oldCore }
        Write-Host 'Concurrent commit, stale version and stale core rejected without changing either file.'
        Assert-Destination (Join-Path $root 'VOLNA.EXE')
        $other = Join-Path $root 'Other.exe'
        [IO.File]::Copy($exe, $other)
        try { Assert-Destination $other -Blocked }
        finally { [IO.File]::Delete($other) }
        [IO.File]::Move($core, $other)
        try { Assert-Destination $exe -Blocked }
        finally { [IO.File]::Move($other, $core) }

        $model.GetField('Version').SetValue($payload, '0.0.0')
        try { Assert-UpdateBlocked $root }
        finally { $model.GetField('Version').SetValue($payload, $Assembly.GetName().Version.ToString(3)) }
        $junction = Join-Path $sandbox 'alias'
        $null = New-Item -ItemType Junction -Path $junction -Target $root
        try {
            Assert-Destination (Join-Path $junction 'Volna.exe') -Blocked
            Assert-UpdateBlocked $junction
        }
        finally { [IO.Directory]::Delete($junction) }

        $link = Join-Path $sandbox 'linked.exe'
        foreach ($target in $exe, $core) {
            $null = New-Item -ItemType HardLink -Path $link -Target $target
            try {
                Assert-Destination $exe -Blocked
                Assert-UpdateBlocked $root
            }
            finally { [IO.File]::Delete($link) }
            $attrs = [IO.File]::GetAttributes($target)
            [IO.File]::SetAttributes($target, $attrs -bor [IO.FileAttributes]::ReadOnly)
            try { Assert-Destination $exe -Blocked }
            finally { [IO.File]::SetAttributes($target, $attrs) }
        }

        # Restrict only this temporary directory, never its children. The
        # images are still readable and deletable, but staging must fail.
        $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
        try {
            $deny = [Security.AccessControl.FileSystemAccessRule]::new($identity.User,
                [Security.AccessControl.FileSystemRights]::CreateFiles,
                [Security.AccessControl.AccessControlType]::Deny)
        }
        finally { $identity.Dispose() }
        foreach ($folder in $root, $appDir) {
            $acl = [IO.Directory]::GetAccessControl($folder)
            $acl.AddAccessRule($deny)
            [IO.Directory]::SetAccessControl($folder, $acl)
            try { Assert-Destination $exe -Blocked }
            finally {
                $acl.RemoveAccessRuleSpecific($deny)
                [IO.Directory]::SetAccessControl($folder, $acl)
            }
        }

        $info = [Diagnostics.ProcessStartInfo]::new()
        $info.FileName = $exe
        $info.WorkingDirectory = $root
        $info.Arguments = 'volna-test'
        $info.UseShellExecute = $false
        $info.CreateNoWindow = $true
        $info.RedirectStandardInput = $true
        $info.RedirectStandardOutput = $true
        $info.RedirectStandardError = $true
        $child = [Diagnostics.Process]::Start($info)
        if ($child.WaitForExit(350)) { throw 'The test executable exited before updating.' }

        # Preflight tolerates live readers denying shared deletes. Install
        # must still roll back if the core stays locked after shutdown.
        $lock = [IO.File]::Open($core, 'Open', 'Read', 'Read')
        try {
            $reader = [IO.File]::Open($exe, 'Open', 'Read', 'Read')
            try { Assert-Destination $exe }
            finally { $reader.Dispose() }
            if ($child.HasExited -or (Get-ImageDigest $exe) -ne $oldDesktop -or
                (Get-ImageDigest $core) -ne $oldCore -or [IO.Directory]::GetFiles($root).Length -ne 2 -or
                [IO.Directory]::GetFiles($appDir).Length -ne 1) {
                throw 'Preflight disturbed the running images or left staging files.'
            }
            Assert-UpdateBlocked $root
        }
        finally { $lock.Dispose() }
        if ([IO.Directory]::GetFiles($root).Length -ne 2 -or [IO.Directory]::GetFiles($appDir).Length -ne 1) {
            throw 'Rollback left unexpected files.'
        }

        $null = $install.Invoke($null, @($root.PSObject.BaseObject, $payload.PSObject.BaseObject, $expectedVersion, $expectedCore))
        if ($child.HasExited) { throw 'Installer terminated the original process.' }
        if ((Get-ImageDigest $exe) -ne (Get-ImageDigest $source) -or
            (Get-ImageDigest $core) -ne (Get-ImageDigest $sourceCore)) {
            throw 'Updated files differ from the packaged images.'
        }
        $child.StandardInput.Close()
        if (-not $child.WaitForExit(10000)) { throw 'The original process did not exit.' }

        $null = $cleanup.Invoke($null, @($root.PSObject.BaseObject))
        if ([IO.File]::ReadAllText($keep) -ne 'unrelated backup' -or
            [IO.Directory]::GetFiles($root).Length -ne 2 -or [IO.Directory]::GetFiles($appDir).Length -ne 1) {
            throw 'Cleanup did not preserve exactly the expected files.'
        }

        # A foreign receipt must not trigger deletion or be overwritten.
        [IO.File]::WriteAllText($marker, 'not a Volna receipt')
        $null = $cleanup.Invoke($null, @($root.PSObject.BaseObject))
        if ([IO.File]::ReadAllText($keep) -ne 'unrelated backup' -or
            [IO.File]::ReadAllText($marker) -ne 'not a Volna receipt') {
            throw 'Unowned files were changed during cleanup.'
        }
        Write-Host 'Live preflight, running executable update, rollback, link rejection and scoped cleanup passed.'
    } finally {
        if ($null -ne $child) {
            if (-not $child.HasExited) {
                $child.Kill()
                $null = $child.WaitForExit(5000)
            }
            $child.Dispose()
        }
        if ([IO.Directory]::Exists($sandbox)) { [IO.Directory]::Delete($sandbox, $true) }
    }
}
