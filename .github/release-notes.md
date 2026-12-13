[**Скачать Волну 1.0.0 для Windows x64**](https://github.com/byShadow64/volna/releases/download/v1.0.0/Volna-1.0.0-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v1.0.0/SHA256SUMS.txt) · [Руководство](https://github.com/byShadow64/volna/blob/v1.0.0/README.md)

### Диагностика → Качество

- Нажмите **Проверить сервисы** и выберите сервис. Карточка показывает, какие узлы ответили, сколько запросов прошло успешно, медиану задержки и самый долгий успешный ответ. В истории видны до восьми последних замеров за сеанс.
- Для YouTube нажмите **Запустить видео** и включите ролик в браузере. Волна проверит 10 секунд воспроизведения и отметит остановки на буферизацию.
- Для Discord отдельно показаны ответ шлюза, проверка UDP до Cloudflare по вашему запросу и ваша оценка реального звонка. После звонка выберите **Работает** или **Есть сбои**. Отметка хранится только для текущего подключения и не влияет на автонастройку.

### Автонастройка и каталог

- Автопрофиль перепроверяет устойчивый рост задержки. Волна откладывает смену профиля при активном микрофоне, полноэкранном режиме или высокой нагрузке на сеть. Ручные настройки сохраняются.
- При выборе DNS Волна учитывает адреса выбранных сервисов и их API. Повторный поиск при замедлении затрагивает только нужные категории. При коротком тайм-ауте Волна раньше пробует следующий IP-адрес.
- В окне **Что не работает? → Каталог** появились 20 дополнительных сайтов. Выберите до четырёх доменов с учётом введённых вручную. Список обновляется отдельно с проверкой подписи коммита GitHub и контрольной суммы. Можно вернуть предыдущую или встроенную версию.

### Как обновиться

В 0.3.0 и 0.3.1 дождитесь загрузки и нажмите **Установить**. Кнопка **Позже** отложит установку до следующего запуска. В 0.2.9 нажмите **Обновить**. После перезапуска профиль останется выключенным.

Начиная с 1.0.0 установщик проверяет подпись GitHub на коммите бота GitHub Actions и сверяет указанный в нём хеш файла `SHA256SUMS.txt`. До остановки профиля Волна проверяет совместимость приложения и ядра.

Для ручной установки сверьте SHA-256 и распакуйте весь ZIP в новую папку с правом записи. Для архива и файла контрольных сумм доступна аттестация GitHub Actions. Исполняемые файлы Волны не имеют подписи Authenticode. Требуются Windows 10 версии 1903 или новее и .NET Framework 4.8.

---

[**Download Volna 1.0.0 for Windows x64**](https://github.com/byShadow64/volna/releases/download/v1.0.0/Volna-1.0.0-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v1.0.0/SHA256SUMS.txt) · [English guide](https://github.com/byShadow64/volna/blob/v1.0.0/README.en.md)

### Diagnostics → Quality

- Click **Test services** and choose a service. See which endpoints responded, how many requests succeeded, median latency and the slowest successful response. History keeps up to eight checks per session.
- For YouTube, click **Play video** and start the sample in your browser. Volna checks for ten seconds of playback and reports buffering interruptions.
- For Discord, Volna separates the gateway response, an optional UDP test to Cloudflare and your assessment of a real call. After a call, choose **Works** or **Has issues**. Your rating stays local to the current connection and does not affect Auto-tune.

### Auto-tune and site catalog

- Automatic repair rechecks sustained increases in latency. Volna defers profile changes while the microphone is in use, an app is full-screen or network traffic is high. Manual settings stay intact.
- DNS selection now includes endpoints for your chosen services and their APIs. A slowdown triggers a new search only in affected categories. With a short timeout, Volna tries the next IP address sooner.
- **What isn’t working? → Catalog** adds 20 site suggestions. Choose up to four domains, including any you entered manually. Catalog updates run separately and verify the GitHub commit signature and checksum. You can restore the previous or built-in version.

### How to update

In 0.3.0 and 0.3.1, wait for the background download and choose **Install**. **Later** schedules installation for the next launch. In 0.2.9, choose **Update**. The profile stays off after restart.

Starting with 1.0.0, the installer verifies the digest of `SHA256SUMS.txt` against a GitHub-signed commit from the GitHub Actions bot. Volna checks that the desktop app and core belong to the same build before stopping the profile.

For manual installation, verify SHA-256 and extract the entire ZIP into a new writable folder. GitHub Actions attestations cover the ZIP and checksum file. Volna executables have no Authenticode signature. Requires Windows 10 version 1903 or later and .NET Framework 4.8.
