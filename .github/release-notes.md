[**Волна 0.2.7 · Windows x64**](https://github.com/byShadow64/volna/releases/download/v0.2.7/Volna-0.2.7-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v0.2.7/SHA256SUMS.txt) · [English guide](https://github.com/byShadow64/volna/blob/v0.2.7/README.en.md)

### Доступ к ИИ

Откройте **Обзор → Доступ к ИИ → Авто → Проверить сайты**. Волна сравнит IPv4 и IPv6 для ChatGPT, Claude, Gemini, Google AI Studio и Perplexity. Нажмите **Открыть** рядом с сайтом и оставьте окно проверки открытым. Для этого режима нужен Edge или Chrome. Свой сервер не требуется.

- Варианты **SOCKS5** и **SSH** позволяют подключить отдельное окно браузера к доверенному локальному клиенту или своему серверу. Подключение касается всех вкладок этого окна.
- Автонастройка обычного профиля учитывает каждый из пяти сайтов отдельно. Правила DNS для категории ИИ проверяются по всем пяти именам.
- Вход в аккаунт, проверка в браузере и явный отказ по региону отображаются раздельно. Кнопка проверки сети перенесена в заголовок.

Проверяется публичная страница. Вход и отправка сообщений зависят от правил сервиса. Если сайт отклоняет регион на обоих адресах, автоматический выбор IPv4 или IPv6 не решит это ограничение. [Подробнее о режимах](https://github.com/byShadow64/volna/blob/v0.2.7/README.md#доступ-к-ии).

### Установка

В 0.2.6 нажмите **Обновить**. Если в 0.2.4 или 0.2.5 вновь открывается прежняя версия, закройте все экземпляры Волны, сверьте SHA-256 и распакуйте весь архив в новую папку. Запустите **Volna.exe** и проверьте номер версии. Исполняемые файлы без цифровой подписи.

---

[**Download Volna 0.2.7 for Windows x64**](https://github.com/byShadow64/volna/releases/download/v0.2.7/Volna-0.2.7-windows-amd64.zip) · [Checksums](https://github.com/byShadow64/volna/releases/download/v0.2.7/SHA256SUMS.txt)

### AI access

Choose **Overview → AI access → Auto → Check sites**. Volna compares IPv4 and IPv6 for ChatGPT, Claude, Gemini, Google AI Studio and Perplexity. Click **Open** next to a site and keep the AI access window open. Auto requires Edge or Chrome and works without a VPS.

- **SOCKS5** and **SSH** let you use a trusted local client or your own server. All tabs in the separate browser window use that connection.
- Auto-tune now selects a profile for each AI site separately. DNS tests cover all five names in the AI category.
- Sign-in prompts, browser challenges and explicit regional restrictions have distinct results. The network check button is now in the header.

The check covers public pages. Sign-in and messaging depend on each service's policies. If the site rejects your region on both addresses, automatic IP selection cannot resolve that restriction. [Read about AI access](https://github.com/byShadow64/volna/blob/v0.2.7/README.en.md#ai-access).

### Installation

Choose **Update** in 0.2.6. If 0.2.4 or 0.2.5 keeps reopening the same version, close every instance, verify SHA-256 and extract the entire archive into a new folder. Start **Volna.exe** and check the version. The executables are unsigned.
