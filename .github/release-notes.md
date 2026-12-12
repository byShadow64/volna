[**Волна 0.2.5 · Windows x64**](https://github.com/byShadow64/volna/releases/download/v0.2.5/Volna-0.2.5-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v0.2.5/SHA256SUMS.txt) · [English guide](https://github.com/byShadow64/volna/blob/v0.2.5/README.en.md)

### Повторная автонастройка

В течение 10 минут после успешного полного подбора нажмите **Автонастройка** ещё раз. Волна проверит каждый адрес трижды. Если все ответы получены и задержки стабильны, подключение продолжит работать без перезапуска. Для трёх выбранных сервисов это 18 HTTPS-запросов.

При потере ответа, заметном замедлении или смене сети Волна выполнит полный подбор. Для принудительного полного подбора удерживайте **Shift** и нажмите **Автонастройка**. Во время полного подбора возможны краткие разрывы.

### Стабильность

- При выборе профиля Волна учитывает исходное качество связи, потери на самом нестабильном адресе и худшее время отклика. Повторный запуск того же профиля сохраняет открытые соединения.
- Если DNS в двух раундах заметно замедляет один из сайтов категории, автоматический подбор исключает такой сервер из основного и резервного вариантов.
- В Windows одновременные повторы одного DNS-запроса могут получить уже ожидаемый ответ. В браузере при смене IP-адреса сайта Волна может сразу использовать свежий адрес из параллельного запроса.

**Для обновления с 0.2.4** откройте **? → Обновления → Проверить**. Нажмите **Обновить** и подтвердите перезапуск. При ручной установке сверьте SHA-256 и распакуйте весь архив в новую папку. Исполняемые файлы без цифровой подписи.

[Руководство](https://github.com/byShadow64/volna/blob/v0.2.5/README.md) · [Критерии подбора и тесты](https://github.com/byShadow64/volna/blob/v0.2.5/docs/ARCHITECTURE.md) · [История версий](https://github.com/byShadow64/volna/blob/v0.2.5/CHANGELOG.md)

---

[**Download Volna 0.2.5 for Windows x64**](https://github.com/byShadow64/volna/releases/download/v0.2.5/Volna-0.2.5-windows-amd64.zip) · [Checksums](https://github.com/byShadow64/volna/releases/download/v0.2.5/SHA256SUMS.txt)

### Repeat auto-tune

Click **Auto-tune** again within 10 minutes of a successful full evaluation. Volna checks each URL three times. If all requests succeed with stable latency, the connection stays active without restarting. With all three services selected, this takes 18 HTTPS requests.

A missed response, a significant slowdown or a network change triggers a full evaluation. Hold **Shift** and click **Auto-tune** to force a full evaluation. Connections may drop briefly during a full evaluation.

### Reliability

- Profile selection considers initial connection quality, losses on the least reliable endpoint and worst response time. Starting the same profile again preserves open connections.
- If a DNS provider slows down either test hostname in both rounds, auto-tune excludes it from both primary and backup choices.
- In Windows, concurrent retries for the same DNS query can share a pending response. In browser mode, pending connections can use a fresh address from another lookup when the site's IP address changes.

**From 0.2.4**, open **? → Updates → Check**, click **Update** and confirm the restart. To install manually, verify the SHA-256 checksum and extract the entire archive into a new folder. The executables are unsigned.

[English guide](https://github.com/byShadow64/volna/blob/v0.2.5/README.en.md) · [Report an issue](https://github.com/byShadow64/volna/issues/new?template=troubleshooting-en.yml)
