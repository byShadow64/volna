[**Волна 0.2.8 · Windows x64**](https://github.com/byShadow64/volna/releases/download/v0.2.8/Volna-0.2.8-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v0.2.8/SHA256SUMS.txt) · [English guide](https://github.com/byShadow64/volna/blob/v0.2.8/README.en.md)

### Обновления при запуске от администратора

Если Windows передала установщику права администратора, Волна сама повторит запуск с обычными правами. Такой же повторный запуск доступен для окна «Доступ к ИИ».

- Для автоматической установки откройте **? → Обновления · GitHub** и включите **Автопроверка** и **При выходе**. Когда выпуск будет готов, выберите **× → Остановить и закрыть**. При следующем запуске откроется новая версия. Сворачивание в трей откладывает установку.
- Для немедленной установки нажмите **Обновить** и подтвердите перезапуск. До завершения проверки файлов профиль и DNS продолжат работать.
- Если включена только **Автопроверка**, Волна по-прежнему спросит о каждой установке.

При ошибке загрузки библиотеки движка `0xc0000142` Волна повторит запуск до двух раз с увеличением паузы.

**Если прежняя версия просит открыть Волну с Shift**, закройте её полностью, сверьте SHA-256 и распакуйте весь архив 0.2.8 в новую папку с правом записи. Запустите оттуда **Volna.exe**. Если используете автозапуск, перед переносом отключите его в прежней копии и включите в новой. Исполняемые файлы без цифровой подписи.

---

[**Download Volna 0.2.8 for Windows x64**](https://github.com/byShadow64/volna/releases/download/v0.2.8/Volna-0.2.8-windows-amd64.zip) · [Checksums](https://github.com/byShadow64/volna/releases/download/v0.2.8/SHA256SUMS.txt)

### Updates when running as administrator

If Windows starts the installer with administrator privileges, Volna automatically retries with standard privileges. The AI access window uses the same fallback.

- For automatic installation, open **? → Updates · GitHub** and enable **Auto-check** and **On exit**. Once the update is ready, choose **× → Stop and exit**. The new version opens on the next launch. Minimizing to the tray postpones installation.
- To install immediately, click **Update** and confirm the restart. The profile and DNS stay active while Volna verifies the files.
- With only **Auto-check** enabled, each installation still requires your approval.

If Windows reports a library initialization failure (`0xc0000142`), Volna retries the engine launch up to twice with increasing delays.

**If an earlier version asks you to hold Shift**, quit it completely, verify the SHA-256 checksum and extract the entire 0.2.8 archive into a new writable folder. Open **Volna.exe** from that folder. If Volna starts at sign-in, disable that setting in the old copy before moving and enable it in the new one. The executables are unsigned.
