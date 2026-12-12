# Dot-source from check-desktop.ps1 after loading the packaged Volna.exe.
# All executable writes and process launches are confined to the test folder.
function Test-UpdateFiles([Reflection.Assembly]$Assembly) {
    $ErrorActionPreference = 'Stop'
    $type = $Assembly.GetType('Volna.UpdateFiles', $true)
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

    function Assert-UpdateBlocked([string]$Folder) {
        $blocked = $false
        try { $null = $install.Invoke($null, @($Folder.PSObject.BaseObject, $payload.PSObject.BaseObject)) }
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
        $null = [IO.Directory]::CreateDirectory($appDir)
        # findstr waits on redirected stdin without a window or network access.
        [IO.File]::Copy((Join-Path ([Environment]::SystemDirectory) 'findstr.exe'), $exe)
        [IO.File]::Copy((Join-Path ([Environment]::SystemDirectory) 'where.exe'), $core)
        [IO.File]::WriteAllText($keep, 'unrelated backup')
        $oldDesktop = Get-ImageDigest $exe
        $oldCore = Get-ImageDigest $core

        $junction = Join-Path $sandbox 'alias'
        $null = New-Item -ItemType Junction -Path $junction -Target $root
        try { Assert-UpdateBlocked $junction }
        finally { [IO.Directory]::Delete($junction) }

        $link = Join-Path $sandbox 'linked.exe'
        $null = New-Item -ItemType HardLink -Path $link -Target $core
        try { Assert-UpdateBlocked $root }
        finally { [IO.File]::Delete($link) }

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

        # This allows inspecting the old core, but denies ReplaceFile after
        # the running executable has already been moved to its backup.
        $lock = [IO.File]::Open($core, 'Open', 'Read', 'Read')
        try { Assert-UpdateBlocked $root }
        finally { $lock.Dispose() }
        if ([IO.Directory]::GetFiles($root).Length -ne 2 -or [IO.Directory]::GetFiles($appDir).Length -ne 1) {
            throw 'Rollback left unexpected files.'
        }

        $null = $install.Invoke($null, @($root.PSObject.BaseObject, $payload.PSObject.BaseObject))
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
        Write-Host 'Running executable update, rollback, link rejection and scoped cleanup passed.'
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
