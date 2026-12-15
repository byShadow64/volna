[**Скачать Волну 1.1.3 для Windows x64**](https://github.com/byShadow64/volna/releases/download/v1.1.3/Volna-1.1.3-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v1.1.3/SHA256SUMS.txt) · [Руководство](https://github.com/byShadow64/volna/blob/v1.1.3/README.md)

### Восстановление связи при перебоях

Если сайт снова ответил после сбоя, Волна проверит его ещё раз через 30 секунд. Если связь стабильна, следующая проверка пройдёт через пять минут.

Включите **Восстанавливать автопрофиль**, чтобы Волна замечала и сбои на сайтах, которые отвечают через раз. Перед подбором она подтверждает сбой на том же адресе. Ошибки на разных сайтах учитываются отдельно. Профили и DNS, выбранные вручную, сохраняются.

- Если выбраны все пять сайтов ИИ, Волна подбирает другой маршрут только для сайтов с подтверждённым сбоем или замедлением. DNS остаётся общим для категории.
- При выборе маршрута Волна учитывает, открывается ли главная страница сервиса, в том числе для каждого сайта ИИ.
- После смены сети предупреждения о нестабильности появляются по результатам новых проверок.
- Если DNS вернул новый IP-адрес, Волна учитывает его и для подключений в очереди.

**Обновление с 1.1.2.** В разделе **⚙ → Обновления · GitHub** нажмите **Проверить**, затем **Установить**. Для установки вручную сверьте SHA-256 и распакуйте архив целиком в новую папку. Исполняемые файлы Волны не имеют подписи Authenticode.

---

[**Download Volna 1.1.3 for Windows x64**](https://github.com/byShadow64/volna/releases/download/v1.1.3/Volna-1.1.3-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v1.1.3/SHA256SUMS.txt) · [English guide](https://github.com/byShadow64/volna/blob/v1.1.3/README.en.md)

### Recovering from intermittent failures

When a site responds again after a failure, Volna checks it once more in 30 seconds. If the connection stays stable, the next check runs in five minutes.

With **Repair the auto profile** enabled, Volna can also detect failures that alternate with replies. It confirms the problem at the same endpoint before trying another route. Isolated failures on different sites count separately. Manual profile and DNS choices stay intact.

- When all five AI sites are selected, Volna only tries another route for sites with a confirmed failure or slowdown. DNS remains shared across the category.
- Volna considers whether a route can reach the service’s home page, including each AI site.
- After a network change, stability warnings reflect fresh checks on the new network.
- When DNS returns a new IP address, Volna also considers it for queued connection attempts.

**Updating from 1.1.2.** Open **⚙ → Updates · GitHub**, click **Check**, then **Install**. For a manual installation, verify the SHA-256 checksum and extract the entire ZIP into a new folder. Volna executables have no Authenticode signature.
