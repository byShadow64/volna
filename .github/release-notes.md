[**Волна 0.2.3 · Windows x64**](https://github.com/byShadow64/volna/releases/download/v0.2.3/Volna-0.2.3-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v0.2.3/SHA256SUMS.txt) · [English guide](https://github.com/byShadow64/volna/blob/v0.2.3/README.en.md)

### DNS в Windows

- В разделе **DNS по категориям → Windows** нажмите **Авто для всех → Проверить и применить**. После автонастройки изменение одной категории сохраняет остальные активные категории.
- Если все четыре адреса IPv4 недоступны на порту 53, Волна пробует локальный адрес `::1`. При полном отказе она повторяет попытку. Кнопка **Порт 53** проверяет TCP и UDP без смены DNS и показывает этап, код ошибки и PID, если он доступен.
- При повторном подключении к провайдеру DNS в течение минуты Волна сначала пробует последний IP-адрес, прошедший проверку TLS.

### ИИ, Discord и YouTube

- На вкладке **Обзор** включите **ИИ** вместе с **Discord** и нажмите **Автонастройка**. Волна подберёт маршруты по сервисам. Для ИИ проверяются ChatGPT и Claude. Отдельный VPN не требуется. IP-адрес и регион аккаунта остаются прежними.
- Проверка сети различает запрос входа, проверку пользователя в браузере и ошибки соединения. Ответ по HTTPS не подтверждает доступ к конкретной модели, воспроизведение видео или качество звонка.
- При подборе с нуля Волна повторно использует подтверждённый замер после смены DNS. С тремя сервисами это сокращает проверку на 18 запросов HTTPS. Финальное подтверждение профиля сохраняется.
- Переключатель **? → Язык интерфейса** меняет язык приложения без остановки соединения.

Для обновления с версии 0.2.1 или 0.2.2 откройте Волну без повышения прав, нажмите **? → Обновления → Проверить**, дождитесь загрузки и полностью закройте программу. При ручной установке сверьте SHA-256 и распакуйте весь архив в новую папку. Исполняемые файлы не подписаны.

[Руководство](https://github.com/byShadow64/volna/blob/v0.2.3/README.md) · [История версий](https://github.com/byShadow64/volna/blob/v0.2.3/CHANGELOG.md)

## English

[**Download Volna 0.2.3 for Windows x64**](https://github.com/byShadow64/volna/releases/download/v0.2.3/Volna-0.2.3-windows-amd64.zip) · [Checksums](https://github.com/byShadow64/volna/releases/download/v0.2.3/SHA256SUMS.txt)

- Choose **DNS by category → Windows → Auto for all → Check and apply** to assign providers to all five categories. Editing one category after auto-tuning now preserves the other active categories.
- If all four IPv4 addresses are unavailable on port 53, Volna tries the local IPv6 address `::1`. It retries once if every address fails. **Port 53** checks TCP and UDP without changing DNS and reports the failing operation, error code and PID when available.
- When reconnecting to a DNS provider within a minute, Volna tries the last IP address that passed TLS verification first.
- Turn on **AI** and **Discord** in **Overview** and click **Auto-tune**. Volna tests each service separately. AI checks cover ChatGPT and Claude. Volna works without a VPN and keeps your public IP address and account region unchanged.
- Network checks distinguish sign-in requests and browser verification from connection failures. An HTTPS response cannot confirm access to a model, video playback or call quality.
- When no profile is active, Volna can reuse a successful post-DNS check. This saves 18 HTTPS requests with three services selected while keeping the final confirmation pass.
- Switch between English and Russian under **? → Language** without disconnecting.

To update from 0.2.1 or 0.2.2, open Volna with standard privileges, choose **? → Обновления → Проверить**, wait for the download and exit Volna completely. For a manual installation, verify the SHA-256 checksum and extract the entire ZIP into a new folder. The executables are unsigned.

[English guide](https://github.com/byShadow64/volna/blob/v0.2.3/README.en.md) · [Report an issue](https://github.com/byShadow64/volna/issues/new?template=troubleshooting-en.yml)
