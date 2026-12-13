[**Скачать Волну 0.3.1 для Windows x64**](https://github.com/byShadow64/volna/releases/download/v0.3.1/Volna-0.3.1-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v0.3.1/SHA256SUMS.txt) · [Руководство](https://github.com/byShadow64/volna/blob/v0.3.1/README.md)

### Восстановление соединения и DNS

- Если Windows не смогла применить DNS, но успешно сняла временные правила, Волна освобождает порт. При отмене во время смены правил восстанавливаются прежние настройки.
- Пока очистка DNS не завершена, программа не запускает фоновый подбор. Восстановление одного сервиса сохраняет рабочие маршруты остальных.
- Проверка своего сайта распознаёт текстовые страницы блокировки и входа в сеть даже при HTTP 200. Тайм-аут после явного отказа по региону больше не скрывает причину.
- Исправлена обработка успешных ответов HTTPS-прокси на CONNECT. Волна проверяет всю установку движка перед восстановлением повреждённых файлов и не следует ссылке вместо папки настроек.

### Как обновиться

В 0.3.0 дождитесь загрузки и нажмите **Установить**. Кнопка **Позже** отложит установку до следующего запуска. В 0.2.9 нажмите **Обновить**. После перезапуска профиль останется выключенным.

Для ручной установки сверьте SHA-256 и распакуйте весь ZIP в новую папку с правом записи. Файлы Волны не имеют цифровой подписи. Требуются Windows 10 версии 1903 или новее и .NET Framework 4.8.

---

[**Download Volna 0.3.1 for Windows x64**](https://github.com/byShadow64/volna/releases/download/v0.3.1/Volna-0.3.1-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v0.3.1/SHA256SUMS.txt) · [English guide](https://github.com/byShadow64/volna/blob/v0.3.1/README.en.md)

### Connection recovery and DNS

- Volna releases the DNS port when Windows fails to apply DNS but successfully rolls back temporary rules. Cancelling during a rule change restores the previous settings.
- Background tuning waits for DNS cleanup. Repairing one service preserves working routes for the others.
- Custom site checks recognize plain-text block and network sign-in pages even with HTTP 200. A later timeout no longer hides a regional denial.
- The proxy accepts successful CONNECT responses across the 2xx range. Volna checks the entire engine installation before repairing damaged files and rejects links in place of its settings folder.

### How to update

In 0.3.0, wait for the background download and choose **Install**. **Later** schedules installation for the next launch. In 0.2.9, choose **Update**. The profile stays off after the restart.

For manual installation, verify SHA-256 and extract the entire ZIP into a new writable folder. Volna executables are unsigned. Requires Windows 10 version 1903 or later and .NET Framework 4.8.
