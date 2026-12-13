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

        # Verified caches are bound to one exact offer and Windows account.
        $hidden = [Reflection.BindingFlags]'Static,NonPublic'
        $writeCache = $type.GetMethod('PutCache', $hidden)
        $readCache = $type.GetMethod('ReadCache', $hidden)
        $cache = Join-Path $root '.volna-update.cache'
        $binding = 'a' * 64
        $data = [Text.Encoding]::ASCII.GetBytes('verified package placeholder')
        $writeCache.Invoke($null, @($root.PSObject.BaseObject, $binding, $data))
        $hit = $readCache.Invoke($null, @($root.PSObject.BaseObject, $binding))
        if ([Convert]::ToBase64String($hit) -ne [Convert]::ToBase64String($data) -or
            $readCache.Invoke($null, @($root.PSObject.BaseObject, ('b' * 64)))) {
            throw 'An update cache was not bound to the exact offer.'
        }
        $writeCache.Invoke($null, @($root.PSObject.BaseObject, ('b' * 64), $null))
        if (![IO.File]::Exists($cache)) { throw 'Another offer removed this cache.' }
        $writeCache.Invoke($null, @($root.PSObject.BaseObject, $binding, $null))
        if ([IO.File]::Exists($cache)) { throw 'Cache cleanup failed.' }

        [IO.File]::WriteAllText($cache, 'foreign cache')
        try {
            $writeCache.Invoke($null, @($root.PSObject.BaseObject, $binding, $data))
            $writeCache.Invoke($null, @($root.PSObject.BaseObject, $binding, $null))
            if ($readCache.Invoke($null, @($root.PSObject.BaseObject, $binding)) -or
                [IO.File]::ReadAllText($cache) -ne 'foreign cache') { throw 'A foreign cache was trusted or replaced.' }
        } finally { [IO.File]::Delete($cache) }

        # A foreign or locked cache is never a reason to discard a verified
        # in-memory package. Retain the file and retry from GitHub next time.
        $cacheType = $Assembly.GetType('Volna.UpdateCache', $true)
        $saveCache = $cacheType.GetMethod('Save', $hidden)
        $lockedCache = [IO.File]::Open($cache, 'CreateNew', 'ReadWrite', 'None')
        try {
            $saveCache.Invoke($null, @($root.PSObject.BaseObject, $binding, $data, $data))
        } finally { $lockedCache.Dispose() }
        try {
            $saveCache.Invoke($null, @($root.PSObject.BaseObject, $binding, $data, $data))
            if ([IO.FileInfo]::new($cache).Length -ne 0) { throw 'A truncated cache was replaced.' }
        } finally { [IO.File]::Delete($cache) }

        # A separate randomly named install must be able to cancel or
        # supersede Later while another process checks the release.
        $defer = $cacheType.GetMethod('Defer')
        $pending = $cacheType.GetMethod('Deferred')
        $consume = $cacheType.GetMethod('ConsumeDeferred')
        $testRoot = $root.PSObject.BaseObject
        $second = 'b' * 64
        try {
            if (!$defer.Invoke($null, @($testRoot, $binding)) -or
                $pending.Invoke($null, @($testRoot)) -cne $binding -or
                !$defer.Invoke($null, @($testRoot, $null)) -or
                $consume.Invoke($null, @($testRoot, $binding))) {
                throw 'A cancelled deferred installation could still proceed.'
            }
            if (!$defer.Invoke($null, @($testRoot, $binding)) -or
                !$defer.Invoke($null, @($testRoot, $second)) -or
                $consume.Invoke($null, @($testRoot, $binding)) -or
                $pending.Invoke($null, @($testRoot)) -cne $second -or
                !$consume.Invoke($null, @($testRoot, $second)) -or
                $consume.Invoke($null, @($testRoot, $second)) -or
                $null -ne $pending.Invoke($null, @($testRoot))) {
                throw 'Deferred consent was not bound to a single use of the exact offer.'
            }
        } finally { $null = $defer.Invoke($null, @($testRoot, $null)) }
        Write-Host 'Cancelled, superseded and already-consumed deferred installs rejected.'

        $setup = Join-Path $appDir 'Volna.Setup.exe'
        $journal = Join-Path $root '.volna-update.transaction'
        $ensure = $type.GetMethod('EnsureSetup', $hidden)
        $finishSetup = $type.GetMethod('CompleteSetup', $hidden)
        $commit = $type.GetMethod('InstallAndConfirm', $hidden)
        $recover = $type.GetMethod('Recover', $hidden)
        $previousSetup = [Text.Encoding]::ASCII.GetBytes('old-setup')
        $stream = $Assembly.GetManifestResourceStream('Volna.Setup.exe')
        $buffer = [IO.MemoryStream]::new()
        try {
            $stream.CopyTo($buffer)
            $nextSetup = $buffer.ToArray()
        } finally { $stream.Dispose(); $buffer.Dispose() }
        $ensure.Invoke($null, @($root.PSObject.BaseObject, $previousSetup, $null))
        $refused = $false
        try { $ensure.Invoke($null, @($root.PSObject.BaseObject, $nextSetup, $null)) }
        catch { $refused = $_.Exception.GetBaseException() -is [IO.IOException] }
        if (!$refused -or [IO.File]::ReadAllText($setup) -ne 'old-setup') {
            throw 'An existing unrelated installer could be replaced.'
        }

        # Simulate a child failing before or after provisioning its installer.
        # The locked case leaves a journal for a subsequent ordinary launch.
        $scenario = @{ Step = ''; Entered = $false; Lock = $null; CoreBackup = $null }
        $confirm = [Func[string,bool]]{
            param([string]$nonce)
            $scenario.Entered = $true
            if ($scenario.Step -eq 'before') { return $false }
            $null = $finishSetup.Invoke($null, @($root.PSObject.BaseObject, $nonce, $nextSetup))
            if ($scenario.Step -eq 'locked') { $scenario.Lock = [IO.File]::OpenRead($setup) }
            if ($scenario.Step -eq 'locked-core') {
                $scenario.CoreBackup = "$core.$nonce.bak"
                $scenario.Lock = [IO.File]::OpenRead($scenario.CoreBackup)
            }
            return ($scenario.Step -in 'healthy','locked-core')
        }
        foreach ($step in 'before','after','locked','healthy','locked-core') {
            $scenario.Step = $step
            $scenario.Entered = $false
            $shouldInstall = $step -in 'healthy','locked-core'
            $installed = $false
            try {
                $commit.Invoke($null, @($root.PSObject.BaseObject, $payload.PSObject.BaseObject,
                    $Assembly.GetName().Version.ToString(), (Get-ImageDigest $core), $confirm, $true))
                $installed = $true
                if ($shouldInstall) {
                    $token = [IO.File]::ReadAllBytes($marker)
                    $record = $type.GetMethod('Unprotect', $hidden).Invoke($null, @($marker.PSObject.BaseObject, $token))
                    $count = [Text.Encoding]::ASCII.GetString($record).Split('|').Length
                    $expectedFields = if ($step -eq 'healthy') { 5 } else { 6 }
                    if ($count -ne $expectedFields) { throw "Incompatible cleanup receipt for $step." }
                }
                if ($step -eq 'locked-core') {
                    $cleanup.Invoke($null, @($root.PSObject.BaseObject))
                    if (![IO.File]::Exists($marker) -or ![IO.File]::Exists($scenario.CoreBackup)) {
                        throw 'Cleanup lost the receipt for a temporarily locked old core.'
                    }
                }
            } catch {
                if ($shouldInstall -or !$scenario.Entered) { throw }
            } finally {
                if ($scenario.Lock) { $scenario.Lock.Dispose(); $scenario.Lock = $null }
            }
            if ($installed -ne $shouldInstall) { throw "Incorrect commit result for $step." }
            if ($step -eq 'locked') {
                if (![IO.File]::Exists($journal)) { throw 'A partial rollback did not leave a recovery journal.' }
                $null = $recover.Invoke($null, @($root.PSObject.BaseObject))
            }
            $cleanup.Invoke($null, @($root.PSObject.BaseObject))
            if ([IO.File]::Exists($journal) -or [IO.File]::Exists($marker) -or
                [IO.Directory]::GetFiles($appDir).Length -ne 2 -or
                [IO.Directory]::GetFiles($root).Length -ne 2 -or
                (Get-ImageDigest $exe) -ne (Get-ImageDigest $source) -or
                (Get-ImageDigest $core) -ne (Get-ImageDigest $sourceCore)) {
                throw "Unexpected desktop, core or backup files after $step."
            }
            $expected = if ($installed) { [Convert]::ToBase64String($nextSetup) } else { [Convert]::ToBase64String($previousSetup) }
            if ([Convert]::ToBase64String([IO.File]::ReadAllBytes($setup)) -ne $expected) {
                throw "Unexpected installer after $step."
            }
        }
        Write-Host 'Read-only cache, 0.3.x receipt compatibility and locked core cleanup retry passed.'
        if ([Diagnostics.FileVersionInfo]::GetVersionInfo($setup).FileVersion -ne $Assembly.GetName().Version.ToString()) {
            throw 'Embedded installer has the wrong version.'
        }
        Write-Host 'Cache, installer identity, startup acknowledgement, rollback and journal recovery passed.'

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
