# Exercise parsing, revision history and the real WPF site picker offline.
# No production registry writes and no external network requests.
function Test-DirectoryData([type]$DesktopType) {
    $static = [Reflection.BindingFlags]'Static,NonPublic'
    $flags = [Reflection.BindingFlags]'Instance,NonPublic'
    $index = $DesktopType.GetNestedType('DirectoryIndex',[Reflection.BindingFlags]::NonPublic)
    $store = $DesktopType.GetNestedType('DirectoryStore',[Reflection.BindingFlags]::NonPublic)
    $parse = $index.GetMethod('Parse',$static)
    $bundled = $index.GetMethod('Bundled',$static).Invoke($null,$null)
    $revision = $index.GetField('Revision',$flags)
    $base = $revision.GetValue($bundled)
    if ($base -lt 1 -or $index.GetField('Entries',$flags).GetValue($bundled).Length -lt 1) {
        throw 'Missing bundled catalog.'
    }

    # Fixture snapshots exercise the state machine before persistence. Their
    # deliberately invalid envelope must never survive reloading the registry.
    function Read-DirectoryFixture([string]$Contents) {
        $parameters = [object[]]::new(2)
        $parameters[0] = [Text.Encoding]::UTF8.GetBytes($Contents)
        $parameters[1] = [byte[]]@(1,2,3)
        $parse.Invoke($null,$parameters)
    }
    function Assert-DirectoryRejected([scriptblock]$Action) {
        try { $null = & $Action }
        catch {
            if ($_.Exception.GetBaseException() -is [IO.InvalidDataException]) { return }
            throw
        }
        throw 'Catalog accepted untrusted data or a stale revision.'
    }
    $header = "volna-directory-v1`t$($base+1)`n"
    $row = "Python`tdocs.python.org`tcpython`n"
    $a = Read-DirectoryFixture ($header+$row)
    $b = Read-DirectoryFixture ("volna-directory-v1`t$($base+2)`n"+$row)
    foreach ($hostName in '127.0.0.1','host.local','x.lan','*.org','a.net/path','a.net?x=1',
            'foo.-bad.net','https://foo.net','test@site.org','discord.com','cdn.discordapp.com') {
        Assert-DirectoryRejected { Read-DirectoryFixture ($header+"Python`t$hostName`tcpython`n") }
    }
    foreach ($bad in @($header,($header+$row+$row),($header+$row+"Other`twww.python.org`tcpython`n"),
            ($header+$row.Replace('cpython','discord desktop')),($header+$row.Replace('Python','Discord')),
            ($header+$row.Replace('cpython','name|')),($header+$row.TrimEnd()),($header+$row+"`n"),
            ("volna-directory-v1`t01`n"+$row),($header+$row*1000))) {
        Assert-DirectoryRejected { Read-DirectoryFixture $bad }
    }
    $path = "Software\Volna-Directory-Test-$([Guid]::NewGuid().ToString('N'))"
    try {
        $constructor = $store.GetConstructor($flags,$null,[type[]]@([string]),$null)
        $cache = $constructor.Invoke(@($path))
        $install = $store.GetMethod('Install',$flags)
        $current = $store.GetProperty('Current',$flags)
        if (!$install.Invoke($cache,@($a)) -or $install.Invoke($cache,@($a)) -or !$install.Invoke($cache,@($b))) {
            throw 'Unexpected revision ordering.'
        }
        Assert-DirectoryRejected { $install.Invoke($cache,@($a)) }
        $store.GetMethod('Undo',$flags).Invoke($cache,$null)
        if ($current.GetValue($cache,$null) -ne $a) { throw 'Undo did not select the previous version.' }
        $store.GetMethod('Reset',$flags).Invoke($cache,$null)
        if (!$store.GetProperty('IsBundled',$flags).GetValue($cache,$null)) { throw 'Restore failed.' }
        Assert-DirectoryRejected { $install.Invoke($cache,@($a)) }
        if (!$install.Invoke($cache,@($b))) { throw 'Re-applying the latest verified revision failed.' }
        $reopened = $constructor.Invoke(@($path))
        if (!$store.GetProperty('Recovered',$flags).GetValue($reopened,$null) -or
            $revision.GetValue($current.GetValue($reopened,$null)) -ne $base) {
            throw 'The catalog trusted an unverified registry entry.'
        }
    } finally { [Microsoft.Win32.Registry]::CurrentUser.DeleteSubKeyTree($path,$false) }
}

function Test-DirectorySurvey([object]$Desktop) {
    $type = $Desktop.GetType()
    Test-DirectoryData $type
    $flags = [Reflection.BindingFlags]'NonPublic, Instance'
    $draftType = $type.GetNestedType('SurveyDraft',[Reflection.BindingFlags]::NonPublic)
    $read = $draftType.GetMethod('Decode',[Reflection.BindingFlags]'NonPublic, Static')
    $selected = $draftType.GetMethod('Services',$flags)
    $create = $type.GetMethod('CreateSurvey',$flags)
    $language = $type.Assembly.GetType('Volna.English',$true).GetProperty('Enabled')
    $oldLanguage = $language.GetValue($null,$null)
    $dark = $type.GetField('dark',$flags)
    $oldDark = $dark.GetValue($Desktop)
    $timer = $type.GetField('timer',$flags).GetValue($Desktop)
    $polling = $timer.IsEnabled
    $motion = $type.GetField('motion',$flags)
    $oldMotion = $motion.GetValue($Desktop)

    function Click-DirectoryControl($Item) {
        if (!$Item.IsVisible -or !$Item.IsEnabled) { throw "Unavailable catalog control $($Item.Name)." }
        $Item.RaiseEvent([System.Windows.RoutedEventArgs]::new(
            [System.Windows.Controls.Primitives.ButtonBase]::ClickEvent,$Item))
        Invoke-UiEvents
        $dialog.UpdateLayout()
    }

    try {
        $timer.Stop()
        $motion.SetValue($Desktop,$false)
        foreach ($lang in 'ru','en') {
            $language.SetValue($null,($lang -eq 'en'),$null)
            $dark.SetValue($Desktop,($lang -eq 'ru'))
            $draft = $read.Invoke($null,@("youtube`tauto`nsite:example.org`tauto`nsite:example.net`tauto`nsite:example.com`tauto"))
            $dialog = $create.Invoke($Desktop,@($draft))
            $capture = @{ Error = $null }
            $action = [Action]{
                try {
                    $button = $dialog.FindName('DirectoryToggle')
                    if (($button.Content -ceq 'Catalog') -ne ($lang -eq 'en')) { throw 'Wrong catalog language.' }
                    Click-DirectoryControl $button
                    $list = $dialog.FindName('DirectorySites')
                    if ($list.Children.Count -lt 1 -or !$dialog.FindName('DirectoryUpdate').IsVisible -or
                        $dialog.FindName('SurveyAll').IsVisible) { throw 'Directory is missing or auto-selectable.' }
                    $root = $dialog.FindName('SurveyRoot')
                    $image = [System.Windows.Media.Imaging.RenderTargetBitmap]::new(
                        [Math]::Ceiling($root.ActualWidth),[Math]::Ceiling($root.ActualHeight),
                        96,96,[System.Windows.Media.PixelFormats]::Pbgra32)
                    $image.Render($root)
                    Save-IntroPng $image (Join-Path $outputDir "directory-$lang.png")
                    $dialog.Width = 505
                    $dialog.Height = 520
                    Invoke-UiEvents
                    $dialog.UpdateLayout()
                    if ($list.Columns -ne 1 -or $dialog.FindName('SurveyScroll').ScrollableHeight -le 0) {
                        throw 'Small catalog lost the one-column list or scrollbar.'
                    }
                    $search = $dialog.FindName('SurveySearch')
                    foreach ($term in 'Hugging Face','huggingface.co','huggingface.exe') {
                        $search.Text = $term
                        if ($list.Children.Count -ne 1 -or $list.Children[0].Tag -cne 'site:huggingface.co' -or
                            $dialog.FindName('SurveyStart').IsEnabled) { throw 'Unexpected or unconfirmed directory selection.' }
                    }
                    Click-DirectoryControl $list.Children[0]
                    Wait-UiCondition { $dialog.FindName('SearchBar').IsEnabled } 'catalog site validation'
                    if ($selected.Invoke($draft,$null) -notcontains 'site:huggingface.co') {
                        throw 'The verified exact host was not added.'
                    }
                    $search.Text = 'Figma'
                    Click-DirectoryControl ($dialog.FindName('SurveyAdd'))
                    if ($selected.Invoke($draft,$null).Count -ne 5 -or !$dialog.FindName('SurveyMessage').IsVisible) {
                        throw 'The four-site limit was lost.'
                    }
                } catch { $capture.Error = $_ }
                finally { if ($dialog.IsVisible) { $dialog.Close() } }
            }
            $null = $dialog.Dispatcher.BeginInvoke([System.Windows.Threading.DispatcherPriority]::Background,$action)
            $null = $dialog.ShowDialog()
            if ($null -ne $capture.Error) { throw $capture.Error }
        }
    } finally {
        $language.SetValue($null,$oldLanguage,$null)
        $dark.SetValue($Desktop,$oldDark)
        $motion.SetValue($Desktop,$oldMotion)
        if ($polling) { $timer.Start() }
    }
    Write-Host 'Catalog input validation, rollback, exact site selection, desktop cap, languages and compact layout passed.'
}
