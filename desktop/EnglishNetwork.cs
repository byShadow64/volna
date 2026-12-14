namespace Volna
{
    internal static partial class English
    {
        private static void AddNetwork(System.Collections.Generic.Dictionary<string, string> map)
        {
            // Connectivity
            map["Нет замера"] = "Not tested";
            map["Последняя проверка в "] = "Last checked at ";
            map[" и "] = " and ";
            map["Прокси "] = "Proxy ";
            map["Ошибка ответа"] = "Invalid response";
            map["Ошибка TLS"] = "TLS error";
            map["Вход в сеть"] = "Sign-in needed";
            map["Ограничение"] = "Restricted";
            map["Нет ответа"] = "No response";
            map["Нет связи"] = "Offline";
            map["Ошибка"] = "Error";
            map["Уберите учётные данные из адреса HTTPS_PROXY. Прокси с авторизацией не поддерживается."] = "Remove credentials from the HTTPS_PROXY address. Volna does not support proxy authentication.";
            map["Проверьте адрес прокси в HTTPS_PROXY."] = "Check the proxy address in HTTPS_PROXY.";
            map["Прокси отклонил запрос. Уточните политику доступа у администратора сети."] = "The proxy denied the request. Ask your network administrator about access.";
            map["Прокси требует входа. Волна не отправляет логины и пароли прокси."] = "The proxy requires sign-in. Volna does not send proxy usernames or passwords.";
            map["Прокси не смог подключиться к сайту. Проверьте DNS и повторите замер."] = "The proxy could not reach the site. Check DNS and try again.";
            map["Имя сайта не разрешилось. В разделе DNS выберите нужную категорию и нажмите «Только проверить»."] = "DNS could not resolve the site name. Under DNS by category, select the category and click “Check only”.";
            map["Сертификат не прошёл проверку. Сверьте дату и время Windows."] = "Certificate verification failed. Check the date and time in Windows.";
            map["Возможно, требуется вход в сеть. Пройдите его в браузере и повторите замер."] = "This network may require sign-in. Sign in through your browser and check again.";
            map["Страница похожа на уведомление об ограничении доступа. Проверьте сайт в браузере."] = "The page appears to be an access restriction notice. Check the site in your browser.";
            map["Сервер отклонил запрос. Проверьте, открывается ли сайт в браузере."] = "The server denied the request. Try opening the site in your browser.";
            map["Слишком много запросов. Повторите проверку позже."] = "Too many requests. Try again later.";
            map["Сайт вернул неожиданные данные. Откройте его в браузере для проверки."] = "The site returned unexpected data. Open it in your browser to check.";
            map["Истекло время ожидания. Повторите замер и сравните профили."] = "The request timed out. Check again and compare profiles.";
            map["Проверьте доступ к сайту и повторите замер. Если ошибка сохраняется, сравните профили."] = "Check that you can open the site and try again. If the problem persists, compare profiles.";

            // Overview
            map["Без профиля"] = "No profile";
            map["Повтор без профиля"] = "Retest without a profile";
            map["Прежний профиль"] = "Previous profile";
            map["Автонастройка"] = "Auto-tune";
            map["Повторная автонастройка"] = "Running Auto-tune again";
            map["Волна проверяет сохранённый результат перед применением. Для полного подбора нажмите «Автонастройка» с зажатой клавишей Shift. Если включено восстановление автопрофиля, Волна проверяет связь каждые пять минут, после сна и при смене сети. Повторный сбой одного адреса запускает проверку проблемных сервисов. Ручной профиль не меняется."] = "Volna checks saved results before using them. Hold Shift and click Auto-tune for a full comparison. With automatic repair enabled, Volna checks the connection every five minutes, on wake and after network changes. Repeated failures at the same address trigger tests for affected services. Manual profiles are preserved.";
            map["Регион"] = "Region";
            map["Сервис сообщает о недоступности в регионе. DNS и обычный профиль подключения не меняют внешний IP-адрес."] = "The service is unavailable in your region. DNS and a regular connection profile do not change your public IP address.";
            map["по сайтам"] = "per site";
            map["Профили сайтов ИИ"] = "AI site profiles";
            map["«Без профиля» означает обычное подключение. Правила DNS по категориям действуют отдельно."] = "“No profile” uses your regular connection. DNS rules by category apply separately.";
            map["DNS браузера"] = "Browser DNS";
            map["DNS Windows"] = "Windows DNS";
            map["Браузер"] = "Browser";
            map["Система"] = "System";
            map["Сравнение"] = "Comparing";
            map["Профиль активен"] = "Profile active";
            map["DNS активен"] = "DNS active";
            map["Отключено"] = "Disconnected";
            map["Установить"] = "Install";
            map["Применить"] = "Apply";
            map["Включить"] = "Enable";
            map["Остановить профиль и отключить DNS Волны"] = "Stop the profile and turn off Volna DNS";
            map["Отключить DNS Волны"] = "Turn off Volna DNS";
            map["Остановить"] = "Stop";
            map["Перезапустить"] = "Restart";
            map["Отключите профиль и DNS Волны перед перезапуском от администратора."] = "Turn off the profile and Volna DNS before restarting as administrator.";
            map["Нажмите «Перезапустить», чтобы открыть Волну от имени администратора."] = "Click “Restart” to run Volna as administrator.";
            map["Остановите профиль перед установкой zapret2."] = "Stop the profile before installing zapret2.";
            map["Установите zapret2 "] = "Install zapret2 ";
            map[" с GitHub или из ZIP рядом с Volna.exe."] = " from GitHub or from a ZIP next to Volna.exe.";
            map["Используется HTTPS_PROXY. Профиль «Защищённый DNS» недоступен."] = "HTTPS_PROXY is in use. The Secure DNS profile is unavailable.";
            map["Сначала отключите профиль и DNS Волны"] = "Turn off the profile and Volna DNS first";
            map["Измерить доступность и время отклика без Волны"] = "Measure availability and response time without Volna";
            map["Открыть сайты"] = "Open sites";
            map["Открыть браузер"] = "Open browser";
            map["Адрес PAC"] = "PAC URL";
            map["Edge или Chrome"] = "Edge or Chrome";
            map["Выберите хотя бы один сервис."] = "Select at least one service.";
            map["Нажмите «Применить» в разделе «Подключение», чтобы сменить настройки."] = "Click “Apply” under Connection to change your settings.";
            map["Изменилось сетевое подключение. Нажмите «Проверить сейчас», чтобы обновить результаты."] = "Your network connection changed. Click “Check now” to refresh the results.";
            map["Подготовка…"] = "Preparing…";
            map["Быстрый старт"] = "Quick start";
            map["Нажмите «Автонастройка» и отметьте, что не работает. Можно выбрать сервисы, добавить сайт или найти приложение по названию. Для ручной настройки откройте «Профили». Кнопка питания на главном экране отключает профиль и DNS Волны. В трее подключение остаётся активным."] = "Click Auto-tune and select what is not working. Choose services, add a site or search for an app by name. Open Profiles for manual setup. The power button on Overview stops the profile and Volna DNS. Minimizing to the tray keeps the connection active.";
            map["В браузере"] = "In the browser";
            map["При открытии Волны удерживайте Shift или отклоните запрос прав администратора. После включения нажмите «Открыть сайты». Сайты откроются в отдельном окне Edge или Chrome. При смене сервисов, категорий DNS или перезапуске Волны закройте все такие окна и откройте их заново. Для ручной настройки можно скопировать адрес PAC."] = "Hold Shift when opening Volna or decline the administrator prompt. After enabling a profile, click “Open sites” to open a separate Edge or Chrome window. Close and reopen all such windows after changing services or DNS categories, or after restarting Volna. For manual setup, copy the PAC URL.";
            map["В приложениях Windows"] = "In Windows apps";
            map["Выберите «Профили» → «Система». Подтвердите запрос Windows на повышение прав. Движок zapret2 входит в комплект. При первом запуске автонастройка проверит и установит его. Перед этим закройте другие копии winws и winws2."] = "Go to Profiles → System and approve the Windows administrator prompt. Auto-tune verifies and installs the included zapret2 engine on first use. Close any other copies of winws and winws2 first.";
            map["Волна сравнивает DNS и профили с прямым подключением. У каждого сервиса может быть свой маршрут. После отбора Волна проверяет сочетание маршрутов ещё раз. Во время сравнения возможны короткие перерывы связи. Сохранённые вручную правила DNS остаются в силе."] = "Volna compares DNS servers and profiles against a direct connection. Each service can have its own route. Volna tests the combined routes again before applying them. A comparison can briefly interrupt connections. Manual DNS rules stay in place.";
            map["Проверить TCP и UDP без изменения DNS"] = "Test TCP and UDP without changing DNS";
            map["Порт 53"] = "Port 53";
            map["Для DNS в Windows нужны свободные TCP и UDP на одном локальном адресе. Если порт недоступен, найдите указанный PID на вкладке «Подробности» в диспетчере задач. Для отдельного окна выберите «DNS по категориям» → «Браузер» → «Авто для всех» → «Проверить и применить»."] = "Windows DNS needs both TCP and UDP on the same local address. If the port is unavailable, look up the reported PID in Task Manager under Details. For a separate window, choose DNS by category → Browser → Auto for all → Check and apply.";
            map["DNS по категориям"] = "DNS by category";
            map["Выберите браузер или Windows и укажите категории. В режиме «Авто» Волна проверяет адреса каждой категории, выбирает основной DNS и по возможности резервный. Автонастройка дополнительно проверяет выбранные сервисы, сравнивает результаты с системным DNS и повторяет замер. Серверы с пометкой «вручную» в автовыборе не участвуют. DNS с фильтром может ограничить доступ к сайтам. Smart DNS может направлять трафик отдельных сайтов через серверы оператора. Выбирайте только доверенные сервисы. Для изменения DNS в Windows нужны права администратора."] = "Choose Browser or Windows and select categories. In Auto mode, Volna checks domains in each category and selects a primary DNS server and a backup when available. Auto-tune also checks selected services, compares results with system DNS and runs a second round. Servers marked as manual are excluded from automatic selection. Filtered DNS may restrict access to sites. Smart DNS can route traffic for some sites through the operator’s servers. Choose only services you trust. Changing Windows DNS requires administrator rights.";
            map["Пинг DNS"] = "Test DNS";
            map["В разделе DNS нажмите «Пинг DNS». Волна отправит каждому серверу три запроса для example.com и покажет число успешных ответов и медиану задержки. Профиль и правила DNS не изменятся."] = "Click “Test DNS” on the DNS tab. Volna looks up example.com three times on each server and shows the number of successful responses and median latency. Your profile and DNS rules stay unchanged.";
            map["Проверка соединения"] = "Connection check";
            map["Откройте строку сервиса на главном экране, чтобы увидеть результаты по адресам. «Диагностика» показывает историю трафика и сравнение профилей. Для проверки звонка или видео откройте сам сервис. Ограничение по региону может зависеть от внешнего IP или аккаунта. Смена DNS не изменит их."] = "Expand a service on Overview to see results for individual addresses. Diagnostics shows transfer history and profile comparisons. Test calls or video in the service itself. Regional restrictions can depend on your public IP or account. DNS changes neither.";
            map["Обновления"] = "Updates";
            map["Волна проверяет GitHub при запуске и каждые 12 часов. «Установить» отключит профиль и запустит установщик. «Позже» отложит установку до следующего запуска, в том числе в трее. Выбор можно отменить в настройках. После обновления включите профиль вручную."] = "Volna checks GitHub at startup and every 12 hours. Install stops the profile and opens the installer. Later schedules installation at the next launch, including startup in the tray. You can cancel in settings. Turn the profile back on manually after the update.";
            map["Сравнение и отчёты"] = "Comparisons and reports";
            map["Отключите профиль и DNS Волны. Выполните контрольный замер с другой программой, остановите её и нажмите «Сравнить профили». Строки результатов раскрываются по нажатию. Значок загрузки в разделе проверки сохраняет отчёт JSON. Тест HTTPS не оценивает качество видео и голосовой связи."] = "Turn off the profile and Volna DNS. Run a baseline check with another app active, stop that app, then click “Compare profiles”. Click a row to expand it. The download icon in the connection check section saves a JSON report. The HTTPS check does not measure video or voice quality.";

            // Reports
            map["Контрольный замер выполнен до смены сети"] = "Baseline recorded before the network changed";
            map["Контрольный замер   ·   "] = "Baseline   ·   ";
            map["Контрольный замер выполнен для других сервисов"] = "Baseline recorded for different services";
            map["Доступность узлов. Видео и голосовая связь проверяются отдельно."] = "Endpoint availability. Check video and voice separately.";
            map[" из "] = " of ";
            map[" мс"] = " ms";
            map["— мс"] = "— ms";
            map["Последняя проверка   ·   "] = "Last check   ·   ";
            map["Раскройте строку для просмотра ответов и времени каждого адреса."] = "Expand a row to see each address’s response and timing.";
            map["Нет стабильного ответа. Проверьте подключение и DNS."] = "No consistent response. Check your connection and DNS.";
            map["Профили не дали устойчивого преимущества."] = "No profile showed a consistent improvement.";
            map["Рекомендуем профиль «"] = "We recommend the profile “";
            map["»."] = "”.";
            map[" успешно"] = " successful";
            map[" · до "] = " · up to ";
            map["Сохранить отчёт"] = "Save report";
            map["Не удалось сохранить отчёт"] = "Could not save report";

            // Dns
            map["Не менять"] = "No change";
            map["Авто"] = "Auto";
            map["DNS определяет внешний прокси"] = "External proxy handles DNS";
            map["В разделе DNS выбран другой режим"] = "DNS is set to a different mode";
            map["Правила останутся без изменений"] = "Rules will stay unchanged";
            map["Только профили подключения"] = "Connection profiles only";
            map["Все категории"] = "All categories";
            map["Категории · "] = "Categories · ";
            map["В режиме «Авто» Волна сравнит системный DNS и провайдеров на адресах выбранных сервисов и контрольных сайтах каждой категории. Победитель должен пройти два раунда. "] = "In Auto mode, Volna compares system DNS and providers using the selected services and reference sites in each category. A provider must pass both rounds. ";
            map["Изменить выбор можно на вкладке «DNS по категориям». Действующие правила сохранятся."] = "Change your selection on the DNS by category tab. Active rules stay in place.";
            map["Smart DNS · вручную"] = "Smart DNS · manual";
            map["С фильтром · вручную"] = "Filtered · manual";
            map["Только вручную"] = "Manual only";
            map["Smart DNS может направлять трафик отдельных сайтов через серверы оператора. Выбирайте только доверенные сервисы."] = "Smart DNS can route traffic for some sites through the operator’s servers. Choose only services you trust.";
            map["Провайдер может блокировать некоторые сайты. В автовыборе не участвует."] = "This provider may block some sites. It is excluded from automatic selection.";
            map["Этот DNS можно выбрать вручную. В автовыборе он не участвует."] = "This DNS server is available for manual selection only.";
            map["Серверов DNS · {0}     В автовыборе · {1}     Только вручную · {2}"] = "DNS servers · {0}     Auto · {1}     Manual only · {2}";
            map["Ответили {0} из {1}   ·   Без потерь {2}"] = "{0} of {1} responded   ·   {2} without loss";
            map["Автовыбор DNS   ·   "] = "Automatic DNS selection   ·   ";
            map["Показать домены"] = "Show domains";
            map["Неизвестный DNS"] = "Unknown DNS";
            map[" мс"] = " ms";
            map["Частично · "] = "Partial · ";
            map["  ·  Резерв "] = "  ·  Backup ";
            map["Для Windows нужны права администратора."] = "Windows mode requires administrator rights.";
            map["После смены категорий откройте браузер Волны заново."] = "Reopen the Volna browser window after changing categories.";
            map["В Windows"] = "In Windows";
            map["Проверка"] = "Test";

            // Traffic
            map["Загрузка и отдача всех приложений Windows через основной интерфейс.\n"] = "Download and upload rates for all Windows apps on the primary network interface.\n";
            map["Показана текущая активность. Тест пропускной способности не запускается."] = "Shows current traffic without running a speed test.";
            map[" Б/с"] = " B/s";
            map[" КБ/с"] = " KB/s";
            map[" МБ/с"] = " MB/s";
            map[" ГБ/с"] = " GB/s";
        }
    }
}
