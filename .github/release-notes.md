[**Скачать Волну 1.1.4 для Windows x64**](https://github.com/byShadow64/volna/releases/download/v1.1.4/Volna-1.1.4-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v1.1.4/SHA256SUMS.txt) · [Руководство](https://github.com/byShadow64/volna/blob/v1.1.4/README.md)

### Восстановление без лишних перезапусков

Если при автоматическом восстановлении смены DNS достаточно, Волна оставит работающий профиль включённым. Когда часть сайтов уже доступна, подбор продолжится только для маршрутов, где сбой подтвердился повторно.

- Если после сна или смены сети все выбранные сервисы одновременно перестали отвечать, Волна даёт соединению время восстановиться.
- При выборе DNS учитывается задержка именно тех сайтов, для которых системный DNS не нашёл адрес. Поздний ответ основного сервера может помочь, если резервный тоже не отвечает.
- При проверке большого списка сайтов Волна раньше начинает проверять адреса, которые дольше отвечали на предыдущем этапе.
- Окно показывает результат, даже если успешны две из трёх попыток. Кнопка «Пинг DNS» сохраняет расписание фоновых проверок.

Для фонового восстановления включите **Восстанавливать автопрофиль**. Профили и DNS, выбранные вручную, сохраняются.

**Обновление с 1.1.3.** В разделе **⚙ → Обновления · GitHub** нажмите **Проверить**, затем **Установить**. Для установки вручную сверьте SHA-256 и распакуйте архив целиком в новую папку. Исполняемые файлы Волны не имеют подписи Authenticode.

---

[**Download Volna 1.1.4 for Windows x64**](https://github.com/byShadow64/volna/releases/download/v1.1.4/Volna-1.1.4-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v1.1.4/SHA256SUMS.txt) · [English guide](https://github.com/byShadow64/volna/blob/v1.1.4/README.en.md)

### Fewer restarts during recovery

If a DNS change restores access, Volna keeps the current profile running. When only some sites recover, it continues testing alternatives for routes where the problem was confirmed again.

- After sleep or a network change, Volna gives the connection time to recover if all selected services stop responding together.
- DNS selection now accounts for delays on the specific sites that system DNS could not resolve. A late reply from the primary can still help if the backup is also slow.
- In large tests, Volna starts checking slower sites earlier on subsequent passes.
- The app shows results when two of three attempts succeed. Running a DNS ping preserves the background check schedule.

Enable **Repair the auto profile** for background recovery. Volna preserves manual profile and DNS choices.

**Updating from 1.1.3.** Open **⚙ → Updates · GitHub**, click **Check**, then **Install**. For a manual installation, verify the SHA-256 checksum and extract the entire ZIP into a new folder. Volna executables have no Authenticode signature.
