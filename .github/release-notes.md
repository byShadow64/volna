[**Скачать Волну 0.3.0 для Windows x64**](https://github.com/byShadow64/volna/releases/download/v0.3.0/Volna-0.3.0-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v0.3.0/SHA256SUMS.txt) · [Руководство](https://github.com/byShadow64/volna/blob/v0.3.0/README.md)

### Автонастройка для вашей сети

- Нажмите **Автонастройка** и выберите, что не работает. В [каталоге](https://github.com/byShadow64/volna/blob/v0.3.0/docs/survey-ru.png) 17 сервисов. Можно указать симптомы и добавить до четырёх доменов. Волна запоминает выбор.
- У каждой сети своя история замеров. Прежде чем применить сохранённую конфигурацию, Волна проверяет её заново. Если после смены сети или выхода из сна один адрес несколько раз не отвечает, Волна проверяет проблемные маршруты. Автоматическое восстановление не меняет ручной профиль.
- [Обзор](https://github.com/byShadow64/volna/blob/v0.3.0/docs/dark.png) показывает маршрут, DNS, загрузку, отдачу и задержку. Раскройте строку сервиса, чтобы увидеть результаты. В **Диагностике** можно сравнить профили и посмотреть график за 1, 5 или 15 минут.
- Движок для режима **Система** включён в архив. Первая настройка работает без загрузки с GitHub. [Исходники WinDivert и Cygwin](https://github.com/byShadow64/volna/tree/v0.3.0/licenses/source) · [Версии, лицензии и исходники zapret2](https://github.com/byShadow64/volna/blob/v0.3.0/THIRD_PARTY.md).

### Установка и обновления

Из 0.2.9 нажмите **Обновить**. Для установки вручную сверьте SHA-256 и распакуйте весь ZIP в новую папку с правом записи. Файлы без цифровой подписи. Требуются Windows 10 версии 1903 или новее и .NET Framework 4.8.

Начиная с 0.3.0 Волна загружает проверенное обновление в фоне и предлагает **Установить** или **Позже**. При установке она останавливает соединение и снимает свои правила DNS. Установщик проверяет запуск новой версии. При выборе **Позже** установка начнётся при следующем запуске, включая автозапуск в трей. Профиль останется выключенным.

Проверки сайтов, плеера и шлюза Discord не подтверждают вход в аккаунт, воспроизведение видео или качество звонка. Профили и DNS не меняют внешний IP. Ограничения сервиса по региону могут сохраниться.

---

[**Download Volna 0.3.0 for Windows x64**](https://github.com/byShadow64/volna/releases/download/v0.3.0/Volna-0.3.0-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v0.3.0/SHA256SUMS.txt) · [English guide](https://github.com/byShadow64/volna/blob/v0.3.0/README.en.md)

### Auto-tune for your network

- Click **Auto-tune** and select what isn't working. The [catalog](https://github.com/byShadow64/volna/blob/v0.3.0/docs/survey-en.png) includes 17 services. Add up to four domains and specify symptoms. Volna remembers the selection.
- Volna retests saved settings before applying them. Repeated failures at the same address trigger checks of affected routes, including after waking or switching networks. Automatic repair leaves manual profiles intact.
- [Overview](https://github.com/byShadow64/volna/blob/v0.3.0/docs/dark-en.png) shows routes, DNS, download and upload rates, and latency. Expand a service for results. Use **Diagnostics** to compare profiles or inspect traffic over 1, 5 or 15 minutes.
- The system engine is bundled for offline installation. [WinDivert and Cygwin sources](https://github.com/byShadow64/volna/tree/v0.3.0/licenses/source) · [Component versions, licenses and zapret2 sources](https://github.com/byShadow64/volna/blob/v0.3.0/THIRD_PARTY.md).

### Installation and updates

Click **Update** in 0.2.9. For a manual installation, verify SHA-256 and extract the full ZIP to a new writable folder. The binaries are unsigned. Requires Windows 10 version 1903 or later and .NET Framework 4.8.

Starting with 0.3.0, Volna downloads and verifies updates in the background. **Install** stops the connection and removes Volna’s DNS rules before a separate installer replaces the files and confirms startup. **Later** installs on the next launch, including sign-in to the tray. The profile stays off after an update.

Website, player and Discord gateway checks cannot confirm account access, playback or call quality. Profiles and DNS keep the same public IP. Regional restrictions may still apply.
