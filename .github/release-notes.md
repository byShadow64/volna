[**Скачать Волну 1.1.0 для Windows x64**](https://github.com/byShadow64/volna/releases/download/v1.1.0/Volna-1.1.0-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v1.1.0/SHA256SUMS.txt) · [Руководство](https://github.com/byShadow64/volna/blob/v1.1.0/README.md)

### Автонастройка → Выбрать всё

- **Большие списки.** Кнопка выбирает 17 встроенных сервисов и добавленные вами сайты. На главном экране пять сервисов ИИ теперь считаются отдельно. В зависимости от числа проверяемых адресов Волна отводит на подбор от трёх до шести минут. Лимит фонового восстановления остаётся прежним — три минуты.
- **Проверка всех сервисов вместе.** Если один маршрут помог, а другой ухудшил связь, Волна может вернуть прежний маршрут для проблемного сервиса или попробовать резерв. Затем она ещё раз проверит весь список. Если смена DNS помогла одним сервисам и помешала другим, Волна может повторить проверку всего списка, оставив новый DNS только в категориях с улучшением без потерь. Ручные настройки DNS сохраняются.
- **YouTube.** По умолчанию Волна проверяет главную страницу, миниатюру и страницу плеера. Для YouTube и Discord приоритет получают профили, которые открывают главную страницу. Если она отвечала при подборе, одной загрузки миниатюры для подтверждения профиля недостаточно. Чтобы проверить воспроизведение, откройте **Диагностика → Качество → YouTube** и нажмите **Запустить видео**.
- **Ошибки при HTTP 200.** Волна распознаёт явные требования входа, CAPTCHA и сообщения о недоступности в регионе независимо от выбранного симптома. Такие ответы не засчитываются как успешные, в том числе на YouTube и в Discord.

### Что изменилось после автонастройки

Нажмите **Итоги** на главном экране или откройте **Диагностика → Результаты автонастройки**. Карточка показывает, сколько узлов стали доступны, сколько перестали отвечать и сколько времени занял подбор настроек. При сравнении медианы задержки Волна учитывает только узлы, ответившие без ограничений в обоих замерах.

Волна хранит в оперативной памяти до восьми последних сравнений для текущей сети. В историю попадают только изменения DNS или маршрутов, для которых есть оба замера. Смена сети, выход из приложения и очистка памяти сетей удаляют историю сравнений.

### Восстановление соединения

- **Ранняя проверка.** При включённом восстановлении автопрофиля Волна проверяет связь повторно через 30 секунд, если задержка на одном адресе заметно выросла дважды подряд или среди пяти последних проверок повторялись сетевые ошибки. Предупреждение само по себе не меняет профиль.
- **Резервный маршрут.** После сравнения профилей Волна может сохранить в памяти рабочую альтернативу для каждого сервиса на срок до часа. При подтверждённом сбое в той же сети с теми же сервисами и DNS Волна сначала проверит резерв для затронутого сервиса. Для переключения нужно подтвердить улучшение и убедиться, что остальные сервисы работают не хуже. Ручной выбор сохраняется.
- **Память сетей.** Теперь можно чередовать звонки в Discord и просмотр YouTube в одной сети, сохраняя настройки для каждой задачи. Волна хранит до четырёх вариантов для каждой из 20 сетей и проверяет их перед применением. Записи действуют 30 дней. Очистить историю можно в разделе **Настройки → Память сетей**.

### Диагностика → Качество

- Волна подсказывает следующий шаг по результатам проверки каждого сервиса. Например, если сайт Discord открылся, а шлюз не ответил, проверьте, обновляются ли сообщения в приложении.
- Повторите ручной тест UDP в течение 30 минут. Волна сравнит до пяти замеров на одном адресе Cloudflare и отметит повторные пропуски ответов, рост задержки и колебания времени ответа. Этот тест запускается только по вашему запросу и не оценивает качество звонка в Discord.

### Как обновиться

В версиях 1.0.0, 0.3.1 и 0.3.0 дождитесь загрузки и нажмите **Установить**. Кнопка **Позже** отложит установку до следующего запуска, в том числе в трее. В версии 0.2.9 нажмите **Обновить**. После перезапуска выбранный профиль останется выключенным.

Для ручной установки сверьте SHA-256 и распакуйте весь ZIP в новую папку с правом записи. Волна работает в Windows 10 (начиная с версии 1903) и Windows 11. Требуются 64-разрядная система и .NET Framework 4.8. Исполняемые файлы Волны не имеют подписи Authenticode.

---

[**Download Volna 1.1.0 for Windows x64**](https://github.com/byShadow64/volna/releases/download/v1.1.0/Volna-1.1.0-windows-amd64.zip) · [SHA-256](https://github.com/byShadow64/volna/releases/download/v1.1.0/SHA256SUMS.txt) · [English guide](https://github.com/byShadow64/volna/blob/v1.1.0/README.en.md)

### Auto-tune → Select all

- **Large selections.** This button selects the 17 built-in services and any sites you have added. Overview now counts the five AI services individually. The Auto-tune time limit ranges from three to six minutes depending on the number of endpoints. Background repair keeps its three-minute limit.
- **Checking services together.** If one route helps but another makes a connection worse, Volna can restore the affected service’s previous route or try a standby, then retest the entire selection. If DNS changes produce mixed results, Volna can retest all services with only the automatic changes that helped their category without causing setbacks. Manual DNS choices stay intact.
- **YouTube.** By default, Volna checks the homepage, a thumbnail and the player page. For YouTube and Discord, Volna prioritizes profiles that open the homepage. If the homepage responded during selection, a thumbnail alone cannot confirm the final profile. To test playback, open **Diagnostics → Quality → YouTube** and choose **Play video**.
- **Errors despite HTTP 200.** Volna recognizes explicit sign-in requirements, CAPTCHA challenges and region restrictions regardless of the selected symptom. These responses no longer count as successful checks, including on YouTube and Discord.

### What changed after Auto-tune

Choose **Results** on Overview or open **Diagnostics → Auto-tune results**. The card shows how many endpoints became reachable, how many stopped responding and how long tuning took. Volna compares median response times only for endpoints that responded without restrictions in both tests.

Volna keeps up to eight recent comparisons in memory for the current network. History includes only DNS or route changes with both a before and an after measurement. Switching networks, exiting Volna or clearing saved networks removes the comparisons.

### Connection recovery

- **Early checks.** With **Repair the auto profile** enabled, Volna checks again after 30 seconds if response times at the same endpoint rise substantially twice in a row or network errors recur in the last five checks. A warning alone leaves the profile unchanged.
- **Standby routes.** After comparing profiles, Volna can keep a working alternative for each service in memory for up to an hour. If a failure is confirmed on the same network with the same services and DNS settings, Volna tries the affected service’s standby first. It verifies the improvement and checks that other services have not regressed before switching. Manual choices stay intact.
- **Saved networks.** You can now keep separate settings for Discord calls and YouTube playback on the same network. Volna stores up to four configurations for each of 20 networks and checks each match again before using it. Entries expire after 30 days. Clear them in **Settings → Saved networks**.

### Diagnostics → Quality

- Volna suggests a next step based on each service’s results. For example, if the Discord website responds but its gateway does not, check whether new messages appear in the app.
- Repeat the manual UDP test within 30 minutes. Volna compares up to five runs against the same Cloudflare address and flags recurring missed replies, rising latency and increased variation in response times. This test runs only on request and cannot determine the quality of a Discord call.

### How to update

In versions 1.0.0, 0.3.1 and 0.3.0, wait for the download and choose **Install**. **Later** schedules installation for the next launch, including startup in the system tray. In 0.2.9, choose **Update**. The selected profile stays off after restart.

For manual installation, verify SHA-256 and extract the entire ZIP into a new writable folder. Volna runs on Windows 10 (version 1903 and later) and Windows 11. It requires a 64-bit system and .NET Framework 4.8. Volna executables have no Authenticode signature.
