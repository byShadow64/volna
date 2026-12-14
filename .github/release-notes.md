[**Скачать Волну 1.1.2 для Windows x64**](https://github.com/byShadow64/volna/releases/download/v1.1.2/Volna-1.1.2-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v1.1.2/SHA256SUMS.txt) · [Руководство](https://github.com/byShadow64/volna/blob/v1.1.2/README.md)

### Переход в «Систему» после обновления

После установки Волна открывается с обычными правами и отключённым профилем. Выберите **Профили → Система → Перезапустить** и подтвердите запрос Windows.

Если новая копия запустилась без прав администратора (код 740), Волна один раз повторит запрос `runas` через Проводник Windows. При отмене UAC или отказе Windows повторного запроса нет. Исходное окно закроется только после подтверждения прав новым окном и ядром.

**Обновление с 1.1.1.** В разделе **⚙ → Обновления · GitHub** нажмите **Проверить**, затем **Установить**. Для установки вручную сверьте SHA-256 и распакуйте архив целиком в новую папку. Исполняемые файлы Волны не имеют подписи Authenticode.

---

[**Download Volna 1.1.2 for Windows x64**](https://github.com/byShadow64/volna/releases/download/v1.1.2/Volna-1.1.2-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v1.1.2/SHA256SUMS.txt) · [English guide](https://github.com/byShadow64/volna/blob/v1.1.2/README.en.md)

### Switching to System mode after an update

Volna starts with standard privileges and the profile off after installation. Choose **Profiles → System → Restart** and approve the Windows prompt.

If the new process starts without administrator privileges (code 740), Volna retries `runas` once through Windows Explorer. If you cancel the UAC prompt or Windows denies the request, Volna does not retry. The original window closes only after the new window and core confirm administrator privileges.

**Updating from 1.1.1.** Open **⚙ → Updates · GitHub**, click **Check**, then **Install**. For a manual installation, verify the SHA-256 checksum and extract the entire ZIP into a new folder. Volna executables have no Authenticode signature.
