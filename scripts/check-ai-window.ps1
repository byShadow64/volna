# Render the standard-user dialog with synthetic site results. No SSH
# login, browser launch, port connection or public requests.
function Test-AiAccess([Reflection.Assembly]$Assembly) {
    $type = $Assembly.GetType('Volna.AiWindow', $true)
    $language = $Assembly.GetType('Volna.English', $true).GetProperty('Enabled')
    $oldLanguage = $language.GetValue($null)
    $flags = [Reflection.BindingFlags]'NonPublic, Instance'
    $serializer = [Web.Script.Serialization.JavaScriptSerializer]::new()
    $fixture = @'
{"ai":{"total":5,"passed":1,"results":[
  {"host":"chatgpt.com","ok":true,"ms":76,"ipv4":{"attempts":2,"problem":"region"},"ipv6":{"attempts":2,"successes":2,"ms":76}},
  {"host":"claude.ai","problem":"region"},
  {"host":"gemini.google.com","problem":"login"},
  {"host":"aistudio.google.com","problem":"challenge"},
  {"host":"www.perplexity.ai","problem":"timeout"}]},
  "pac":"http://127.0.0.1:19088/volna.pac",
  "families":{"chatgpt.com":"tcp6","gemini.google.com":"tcp4","aistudio.google.com":"tcp6"}}
'@
    $reply = $serializer.Deserialize($fixture, $Assembly.GetType('Volna.Reply', $true))
    try {
        foreach ($english in $false,$true) {
            $language.SetValue($null, $english)
            $panel = [Activator]::CreateInstance($type,[object[]]@([bool](!$english)))
            $window = $type.GetProperty('Window').GetValue($panel)
            $suffix = if ($english) { 'en' } else { 'ru' }
            try {
                $window.Show()
                Invoke-UiEvents
                Assert-UiButton 'Test'
                if ((Get-UiElement 'Auto').Tag -ne 'selected' -or
                    (Get-UiElement 'Server').IsVisible -or (Get-UiElement 'Proxy').IsVisible) {
                    throw 'AI access should default to direct mode.'
                }
                $null = $type.GetMethod('Render', $flags).Invoke($panel, @($reply))
                $rows = $type.GetField('rows',$flags).GetValue($panel)
                if ($rows['chatgpt.com'].Text.ToolTip -notmatch 'IPv4.+0/2' -or
                    $rows['chatgpt.com'].Text.ToolTip -notmatch 'IPv6.+2/2.+76' -or
                    $rows.Count -ne 5 -or $rows['chatgpt.com'].Text.Text -notmatch 'IPv6' -or
                    $rows['gemini.google.com'].Text.Text -notmatch 'IPv4' -or !$rows['gemini.google.com'].Open.IsEnabled -or
                    !$rows['aistudio.google.com'].Open.IsEnabled -or $rows['claude.ai'].Open.IsEnabled -or
                    $rows['www.perplexity.ai'].Open.IsEnabled -or
                    ($english -ne ((Get-UiElement 'Message').Text -match 'restricted by region'))) {
                    throw 'Incorrect AI route, access controls or regional notice.'
                }
                Save-UiView "ai-access-auto-$suffix"
                Invoke-UiButton 'Local'
                if (!(Get-UiElement 'Proxy').IsVisible -or $rows['chatgpt.com'].Open.IsEnabled) { throw 'Stale AI route.' }
                (Get-UiElement 'LocalPort').Text = '999'
                Invoke-UiButton 'Test'
                if ((Get-UiElement 'Message').Text -notmatch '65535') { throw 'Invalid SOCKS port accepted.' }
                (Get-UiElement 'LocalPort').Text = '1080'
                Invoke-UiButton 'Ssh'
                if (!(Get-UiElement 'Server').IsVisible -or (Get-UiElement 'Port').Text -ne '22' -or
                    (Get-UiElement 'Proxy').IsVisible) { throw 'Unexpected SSH input form.' }
                $window.Width = 490
                Save-UiView "ai-access-ssh-$suffix"
            } finally { $window.Close(); Invoke-UiEvents }
        }
        Write-Host 'AI dialog, IP family and access results, local port validation and SSH controls passed.'
    } finally { $language.SetValue($null, $oldLanguage) }
}
