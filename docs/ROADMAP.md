# Волна 1.0.0

[English](#volna-100) · [История версий](../CHANGELOG.md) · [Проверки Windows](https://github.com/byShadow64/volna/actions/workflows/connectivity.yml)

Версия 1.0.0 включает изменения 0.3.0 и 0.3.1. Установить её можно сразу, без промежуточных выпусков. Ниже приведены результаты работы по направлениям из исследования 0.3.1.

| Направление | Что вошло в 1.0.0 | Как проверить |
|---|---|---|
| DNS для конкретного приложения | Автонастройка учитывает выбранные сайты и API при сравнении DNS. При ухудшении связи она расширяет поиск для затронутых категорий. | [Сценарии с выбором сервисов](../internal/catalog/services_test.go) |
| Реакция на замедление | Три последовательных замедления одного узла запускают контрольный замер. Фоновая смена профиля учитывает активность на ПК. Ручной профиль сохраняется. | [Тесты задержки](../internal/app/latency_test.go) и [проверка активности](../desktop/RepairActivity.cs) |
| Видео и звонки | Вкладка «Качество» показывает результаты по узлам. Отдельно проверяются десять секунд видео YouTube и ответы UDP от Cloudflare. Результат реального звонка Discord отмечает пользователь. | [Плеер](../scripts/test-playback.mjs), [UDP](../scripts/check-call.ps1) и [интерфейс](../scripts/check-quality.ps1) |
| Обновляемый каталог | К 17 встроенным сервисам добавлен список из 20 сайтов. В одном профиле можно выбрать до четырёх дополнительных доменов. Каталог проверяется до сохранения, предыдущую версию можно вернуть. | [Доставка и проверка подписи](../scripts/check-media.ps1) |
| Подлинность обновления | Начиная с 1.0.0 установщик проверяет хеш манифеста в подписанном GitHub коммите. Сборка публикует аттестацию для ZIP и SHA256SUMS.txt. Старые установщики используют свои проверки. | [Условия доверия](../SECURITY.md) и [сценарии подмены](../scripts/check-feed.ps1) |

[Пример проверки YouTube](quality.png) · [Пример отметки звонка](quality-discord.png)

### Что остаётся после 1.0.0

- **Подпись издателя Windows.** Для Authenticode нужен сертификат издателя или доступ к службе подписи. Исполняемые файлы Волны 1.0.0 распространяются без этой подписи.
- **Сравнение на разных сетях.** На одной и той же сети следует сравнить 0.3.1 и 1.0.0 по времени автонастройки, доле работающих сервисов и числу лишних переключений за час. Для видео и разговора нужны реальные сеансы. Результат одной машины GitHub Actions нельзя переносить на всех провайдеров.

## Volna 1.0.0

Version 1.0.0 includes the changes in 0.3.0 and 0.3.1. You can install it directly. The table above links to the implementation and regression tests.

- **App-aware DNS** includes selected service and API hosts in resolver comparisons. A slowdown expands the search in affected categories.
- **Connection recovery** requires three consecutive slow responses from the same endpoint and a fresh confirmation. It checks for activity on the PC and preserves manual profiles.
- **Media diagnostics** separate the YouTube playback test, UDP samples from Cloudflare and your rating of a real Discord call.
- **The site catalog** adds 20 suggestions alongside 17 built-in services. You can include up to four additional hosts and restore a previous catalog.
- **Update verification** binds the manifest digest to a GitHub-signed commit for the selected version. GitHub Actions provides build attestations for the ZIP and checksum file. Older installers retain their own checks.

[YouTube test example](quality-dark-en.png) · [Discord call rating example](quality-discord-dark-en.png)

### Remaining work

Volna 1.0.0 executables lack Authenticode signatures. Windows publisher signing requires a certificate or access to a signing service. Comparisons across providers still require matched 0.3.1 and 1.0.0 sessions measuring time to tune, service availability, unnecessary switches per hour and actual playback and calls.
