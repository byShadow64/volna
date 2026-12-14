[**Скачать Волну 1.1.1 для Windows x64**](https://github.com/byShadow64/volna/releases/download/v1.1.1/Volna-1.1.1-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v1.1.1/SHA256SUMS.txt) · [Руководство](https://github.com/byShadow64/volna/blob/v1.1.1/README.md)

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

### Dark mode readability

On **Overview** and **Diagnostics**, expanded service rows now show check names and domains in light text. For example, the **AI** list shows both the HTTPS label and the site address. You can leave the list open when switching themes.

On Windows 11, the title bar matches Volna’s theme colors. In dark mode, supported Windows 10 builds use the system’s dark title bar. With high contrast enabled, Windows controls the title bar colors.

### System mode after updating

After installation, Volna starts with standard privileges. To switch to System mode, choose **Profiles → System → Restart** and approve the Windows User Account Control (UAC) prompt. Volna requests administrator privileges through `runas`. The original window closes only after the new window and core confirm administrator privileges.

If you use a different administrator account and your service selection is unavailable, Volna opens **System** mode without running Auto-tune and asks you to select the services again.

**Updating from 1.1.0 or 1.0.0.** Open **⚙ → Updates · GitHub**. If automatic checks are off, click **Check**. Once the download finishes, click **Install**. Volna keeps your profile selection. Turn it back on after the app restarts.

For manual installation, verify SHA-256 and extract the entire ZIP into a new writable folder. Volna executables have no Authenticode signature.
