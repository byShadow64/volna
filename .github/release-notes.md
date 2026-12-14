[**Скачать Волну 1.1.1 для Windows x64**](https://github.com/byShadow64/volna/releases/download/v1.1.1/Volna-1.1.1-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v1.1.1/SHA256SUMS.txt) · [Руководство](https://github.com/byShadow64/volna/blob/v1.1.1/README.md)

### DNS и подключение

В [каталоге DNS](https://github.com/byShadow64/volna/blob/v1.1.1/docs/DNS.md) теперь 35 профилей. В автовыборе участвуют 14 из них. Ручной выбор DNS для браузера не переносится на всю Windows при смене режима. Варианты с пометкой «вручную» Волна не назначает автоматически даже в резерв. Фильтры могут блокировать сайты. Smart DNS может направлять трафик отдельных сайтов через серверы оператора. Выбирайте только доверенные сервисы.

**Пинг DNS** трижды запрашивает адреса `example.com` у каждого сервера, включая варианты для ручного выбора. Список отсортирован по числу успешных ответов, затем по задержке. Для проверки выбранных категорий без применения правил нажмите **Только проверить**.

В режиме **Браузер** при отмене досрочного обновления DNS или достижении лимита запросов Волна сохраняет действующую запись кеша до истечения её срока. Если настроенный прокси прислал промежуточный ответ HTTP, Волна ждёт итогового статуса.

### Читаемость в тёмной теме

На вкладках **Обзор** и **Диагностика** в раскрытых строках сервисов названия проверок и домены теперь отображаются светлым текстом. Например, в разделе **ИИ** видны и метка HTTPS, и адрес сайта. При смене темы список можно оставить открытым.

В Windows 11 заголовок окна повторяет цвета темы Волны. В поддерживаемых сборках Windows 10 для тёмной темы используется системный тёмный заголовок. При высокой контрастности цвета заголовка задаёт Windows.

### Системный режим после обновления

После установки Волна запускается с обычными правами. Для перехода в системный режим выберите **Профили → Система → Перезапустить** и подтвердите запрос Windows (UAC). Волна запрашивает права администратора через `runas`. Прежнее окно закрывается только после того, как новое окно и ядро подтвердят права администратора.

Если вы указали другую учётную запись администратора и выбор сервисов недоступен, Волна откроет режим **Система** без автонастройки и предложит выбрать сервисы заново.

**Обновление с 1.1.0 или 1.0.0.** Откройте **⚙ → Обновления · GitHub**. Если автоматическая проверка выключена, нажмите **Проверить**. После загрузки нажмите **Установить**. Профиль сохранится, но включить его после перезапуска нужно вручную.

При ручной установке сверьте SHA-256 и распакуйте весь архив в новую папку с правом записи. Исполняемые файлы Волны не имеют подписи Authenticode.

---

[**Download Volna 1.1.1 for Windows x64**](https://github.com/byShadow64/volna/releases/download/v1.1.1/Volna-1.1.1-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v1.1.1/SHA256SUMS.txt) · [English guide](https://github.com/byShadow64/volna/blob/v1.1.1/README.en.md)

### DNS and connections

The [DNS directory](https://github.com/byShadow64/volna/blob/v1.1.1/docs/DNS.md) now offers 35 profiles. Auto can choose from 14. Switching modes keeps browser-only DNS choices out of Windows. Servers marked as manual are excluded from automatic selection and backups. Filters may block sites. Smart DNS may route traffic for some sites through the operator’s servers. Choose only services you trust.

**Test DNS** looks up `example.com` three times on every server, including manual options. Results are sorted by the number of successful replies, then by latency. To test selected categories without applying the rules, click **Check only**.

In **Browser** mode, cancelling an early DNS refresh or hitting the lookup limit now preserves the existing cache entry with its original expiry time. If a configured proxy sends an interim HTTP response, Volna waits for the final status.

### Dark mode readability

On **Overview** and **Diagnostics**, expanded service rows now show check names and domains in light text. For example, the **AI** list shows both the HTTPS label and the site address. You can leave the list open when switching themes.

On Windows 11, the title bar matches Volna’s theme colors. In dark mode, supported Windows 10 builds use the system’s dark title bar. With high contrast enabled, Windows controls the title bar colors.

### System mode after updating

After installation, Volna starts with standard privileges. To switch to System mode, choose **Profiles → System → Restart** and approve the Windows User Account Control (UAC) prompt. Volna requests administrator privileges through `runas`. The original window closes only after the new window and core confirm administrator privileges.

If you use a different administrator account and your service selection is unavailable, Volna opens **System** mode without running Auto-tune and asks you to select the services again.

**Updating from 1.1.0 or 1.0.0.** Open **⚙ → Updates · GitHub**. If automatic checks are off, click **Check**. Once the download finishes, click **Install**. Volna keeps your profile selection. Turn it back on after the app restarts.

For manual installation, verify SHA-256 and extract the entire ZIP into a new writable folder. Volna executables have no Authenticode signature.
