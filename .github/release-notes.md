[**Волна 0.2.6 · Windows x64**](https://github.com/byShadow64/volna/releases/download/v0.2.6/Volna-0.2.6-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v0.2.6/SHA256SUMS.txt) · [English guide](https://github.com/byShadow64/volna/blob/v0.2.6/README.en.md)

### Если после «Обновить» осталась версия 0.2.4 или 0.2.5

Установите 0.2.6 вручную один раз. В старой версии ещё работает прежний установщик.

1. Если включён автозапуск, выключите его в старой копии. Закройте все экземпляры Волны через **Остановить и закрыть**, включая окно в трее.
2. Скачайте ZIP по ссылке выше, [сверьте SHA-256](https://github.com/byShadow64/volna/blob/v0.2.6/SECURITY.md#установка-и-права) и распакуйте весь архив в новую локальную папку. Исполняемые файлы без цифровой подписи.
3. Откройте **Volna.exe** из новой папки. Убедитесь, что рядом с названием указано **v0.2.6**. Обновите ярлык и при необходимости снова включите автозапуск.

### Что изменилось

- При обновлении из окна администратора установщик загружает и проверяет выпуск с обычными правами, пока работают профиль и DNS. Второе окно старой версии больше не открывается.
- До отключения проверяются права на запись и целостность загрузки. Если проверка не удалась, приложение остаётся открытым. Результат виден в разделе **? → Обновления**.
- Исправлена ошибка доступа к Program Files при запуске с ограниченными правами Windows.
- Установщик сверяет номер версии перед заменой файлов. После перезапуска Волна подтверждает запуск новой версии и её ядра.

[Руководство](https://github.com/byShadow64/volna/blob/v0.2.6/README.md) · [История версий](https://github.com/byShadow64/volna/blob/v0.2.6/CHANGELOG.md)

---

[**Download Volna 0.2.6 for Windows x64**](https://github.com/byShadow64/volna/releases/download/v0.2.6/Volna-0.2.6-windows-amd64.zip) · [Checksums](https://github.com/byShadow64/volna/releases/download/v0.2.6/SHA256SUMS.txt)

### If Update reopened 0.2.4 or 0.2.5

Use a one-time manual installation. Older versions still use the previous updater.

1. Disable launch at sign-in if enabled. Choose **Stop and exit** in every copy of Volna, including tray instances.
2. Download the ZIP above, [verify SHA-256](https://github.com/byShadow64/volna/blob/v0.2.6/SECURITY.md#установка-и-права) and extract the entire archive into a new local folder. The executables are unsigned.
3. Start **Volna.exe** from that folder and check for **v0.2.6** next to the app name. Update your shortcut and restore launch at sign-in if needed.

### Changes

- Updates initiated from an administrator window now download and verify the release with standard privileges while the profile and DNS are still active. The old desktop no longer opens a second time.
- Volna checks write access and download integrity before disconnecting. If verification fails, the app stays open. Check **? → Updates** for details.
- Fixed a Program Files access error when starting with a restricted Windows token.
- The installer checks the version before replacing either file. After restarting, Volna confirms that the updated app and core have started.

[English guide](https://github.com/byShadow64/volna/blob/v0.2.6/README.en.md) · [Report an issue](https://github.com/byShadow64/volna/issues/new?template=troubleshooting-en.yml)
