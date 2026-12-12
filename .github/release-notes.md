[**Волна 0.2.9 · Windows x64**](https://github.com/byShadow64/volna/releases/download/v0.2.9/Volna-0.2.9-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v0.2.9/SHA256SUMS.txt) · [Аудит](https://github.com/byShadow64/volna/blob/v0.2.9/docs/AUDIT-0.2.8.md)

### Восстановление DNS и установка обновлений

- Если во время работы кто-то изменил адрес или домены нового правила DNS Волны, программа оставит это правило в Windows и предупредит об этом. Исправлен возврат к исходному профилю после прерванной проверки.
- Если фоновый установщик закрылся, сообщение о готовности исчезнет. Можно снова нажать **Обновить**. Две копии Волны больше не могут одновременно заменять файлы одной установки.
- В сравнении профилей одиночный быстрый ответ больше не даёт преимущества перед полной серией. Для выбора DNS учитываются точные задержки до округления.
- При отказе TCP в окне **Доступ к ИИ → Авто** Волна может проверить ещё два адреса в пределах прежнего времени ожидания. Сообщение об ограничении региона сохраняется даже при следующем ответе с запросом входа.

Для установки из 0.2.8 нажмите **Обновить** и подтвердите перезапуск. Если включена фоновая установка, дождитесь готовности и выберите **× → Остановить и закрыть**. При сворачивании в трей установка откладывается.

Если старая версия просит открыть приложение с Shift или номер не меняется, полностью закройте Волну, сверьте SHA-256 и распакуйте весь архив в новую папку с правом записи. Запустите оттуда **Volna.exe**. Если используете автозапуск, перед переносом отключите его в прежней копии и включите в новой. Исполняемые файлы без цифровой подписи.

---

[**Download Volna 0.2.9 for Windows x64**](https://github.com/byShadow64/volna/releases/download/v0.2.9/Volna-0.2.9-windows-amd64.zip) · [Checksums](https://github.com/byShadow64/volna/releases/download/v0.2.9/SHA256SUMS.txt) · [English guide](https://github.com/byShadow64/volna/blob/v0.2.9/README.en.md)

### DNS recovery and update installation

- Volna leaves new Windows DNS rules in place and warns you if their address or domain list changed after creation. Interrupted checks now restore the original profile more reliably.
- If the background installer exits unexpectedly, the ready message clears and you can click **Update** again. Two copies of Volna can no longer replace files in the same folder at once.
- A single fast response no longer beats a full series in profile comparisons. DNS selection uses latency before rounding.
- On a TCP failure, **AI access → Auto** can try up to two additional addresses within the same timeout. A later sign-in prompt no longer hides a regional restriction.

From 0.2.8, click **Update** and confirm the restart. If automatic installation is enabled, wait for the update to be ready and choose **× → Stop and exit**. Minimizing to the tray postpones installation.

If an earlier version asks you to hold Shift or the version stays the same, quit Volna completely, verify the SHA-256 checksum and extract the entire ZIP into a new writable folder. Open **Volna.exe** there. If Volna starts at sign-in, disable that setting in the old copy before moving and enable it in the new one. The executables are unsigned.
