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
            map["HTTPS в "] = "HTTPS at ";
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
            map["В течение 10 минут после полного подбора Волна может сначала проверить текущее подключение, если сеть, режим, сервисы и выбор DNS не изменились. Если каждый адрес ответит три раза из трёх без заметного замедления, настройки останутся прежними. Чтобы сразу запустить полный подбор, удерживайте Shift и нажмите «Автонастройка»."] = "For 10 minutes after a full comparison, Volna can check your current connection first if the network, mode, services and DNS choices are unchanged. If all three attempts succeed for every address without a significant slowdown, Volna keeps your settings. Hold Shift and click “Auto-tune” to start a full comparison immediately.";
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
            map["На вкладке «Обзор» выберите нужные сервисы. Нажмите «Автонастройка» или выберите профиль вручную и нажмите «Включить». Кнопка «Остановить» и выход из программы отключают профиль и правила DNS Волны. В трее подключение остаётся активным."] = "On the Overview tab, select the services you need. Click “Auto-tune” or choose a profile and click “Enable”. Clicking “Stop” or exiting Volna turns off the profile and its DNS rules. Minimizing to the tray keeps the connection active.";
            map["В браузере"] = "In the browser";
            map["При открытии Волны удерживайте Shift или отклоните запрос прав администратора. После включения нажмите «Открыть сайты». Сайты откроются в отдельном окне Edge или Chrome. При смене сервисов, категорий DNS или перезапуске Волны закройте все такие окна и откройте их заново. Для ручной настройки можно скопировать адрес PAC."] = "Hold Shift when opening Volna or decline the administrator prompt. After enabling a profile, click “Open sites” to open a separate Edge or Chrome window. Close and reopen all such windows after changing services or DNS categories, or after restarting Volna. For manual setup, copy the PAC URL.";
            map["В приложениях Windows"] = "In Windows apps";
            map["Для настольных приложений и голосовой связи Discord выберите «Система». При необходимости перезапустите Волну от имени администратора и установите zapret2. Если загрузка недоступна, заранее положите официальный ZIP рядом с Volna.exe. Волна проверяет контрольные суммы."] = "Select System for desktop apps and Discord voice chat. If needed, restart Volna as administrator and install zapret2. If you cannot download it in the app, place the official ZIP next to Volna.exe first. Volna verifies the checksums.";
            map["Сначала Волна сравнивает DNS системы и провайдеров для пяти категорий. На вкладке DNS можно выбрать отдельные категории и операторов. Действующие правила сохраняются. Чтобы проверить только профили, отключите «DNS при автонастройке». Затем Волна подбирает профиль для каждого выбранного сервиса, а для ИИ — отдельно для каждого сайта. Если новая серия из пяти попыток подтверждает выигрыш без ухудшения стабильности, стратегия включается и сохраняется. Во время подбора возможны краткие разрывы соединений."] = "Volna first compares system DNS with DNS providers across five categories. Choose specific categories and providers on the DNS tab. Active rules stay in place. To test connection profiles only, turn off “Tune DNS”. Volna then picks a profile for each selected service and each AI site. It applies and saves the settings if five more attempts confirm an improvement without reducing stability. Connections may drop briefly during testing.";
            map["Проверить TCP и UDP без изменения DNS"] = "Test TCP and UDP without changing DNS";
            map["Порт 53"] = "Port 53";
            map["Для DNS в Windows нужны свободные TCP и UDP на одном локальном адресе. Если порт недоступен, найдите указанный PID на вкладке «Подробности» в диспетчере задач. Для отдельного окна выберите «DNS по категориям» → «Браузер» → «Авто для всех» → «Проверить и применить»."] = "Windows DNS needs both TCP and UDP on the same local address. If the port is unavailable, look up the reported PID in Task Manager under Details. For a separate window, choose DNS by category → Browser → Auto for all → Check and apply.";
            map["DNS по категориям"] = "DNS by category";
            map["Выберите браузер или Windows и укажите нужные категории. В режиме «Авто» Волна сравнивает девять провайдеров. На вкладке DNS проверка идёт в один раунд — на каждом сервере Волна проверяет 5 имён для ИИ и по 2 для остальных выбранных категорий. При полной автонастройке Волна также сравнивает их с системным DNS и проводит два раунда — 10 проверок для ИИ и по 4 для других категорий на каждом сервере. Волна выбирает основной DNS и, если возможно, резервный. При сбое запрос может получить резервный сервер. Смена DNS не меняет ваш IP-адрес. При выборе вручную запросы получает только один оператор. Для AdGuard, Mullvad и Control D используются варианты без фильтрации. Для Windows нужны права администратора. Чтобы отключить только DNS, нажмите «Отключить DNS Волны»."] = "Choose Browser or Windows and select your categories. In Auto mode, Volna compares nine providers. The DNS tab runs one round of checks per server, testing 5 names for AI and 2 for each other selected category. A full Auto-tune also compares the providers with system DNS and runs two rounds, for a total of 10 checks for AI and 4 for each other category per server. Volna picks a primary DNS server and, when possible, a backup. If the primary fails, the backup may receive the query. Changing DNS does not change your IP address. If you choose a provider manually, only that provider receives queries. Volna uses unfiltered DNS for AdGuard, Mullvad and Control D. Windows mode requires administrator rights. To disable DNS only, click “Turn off Volna DNS”.";
            map["Пинг DNS"] = "Test DNS";
            map["В разделе DNS нажмите «Пинг DNS». Волна отправит каждому серверу три запроса для example.com и покажет число успешных ответов и медиану задержки. Профиль и правила DNS не изменятся."] = "Click “Test DNS” on the DNS tab. Volna looks up example.com three times on each server and shows the number of successful responses and median latency. Your profile and DNS rules stay unchanged.";
            map["Проверка соединения"] = "Connection check";
            map["«Профиль активен» означает, что движок запущен. Нажмите «Проверить сейчас». Если выбраны все сервисы, Волна проверит девять адресов по HTTPS — по два у YouTube и Discord и пять у ИИ. Счётчик рядом с сервисом показывает число доступных адресов по HTTPS на момент замера. Чтобы запускать проверку после каждого ручного включения или смены профиля, включите «Автопроверку». Выбор действует до закрытия окна. При смене сети Волна предложит повторить замер."] = "“Profile active” means the engine is running. Click “Check now”. With all services selected, Volna checks nine addresses over HTTPS, two each for YouTube and Discord and five for AI. The counter next to each service shows how many addresses were reachable over HTTPS during the check. Turn on “Auto-check” to run a check whenever you manually enable or change profiles. This setting lasts until you close the window. If your network changes, Volna will suggest checking again.";
            map["Обновления"] = "Updates";
            map["Для немедленной установки нажмите «Обновить» и подтвердите перезапуск. Чтобы обновляться автоматически, включите «Автообновление», а при запуске от администратора — «Автопроверка» и «При выходе». Волна проверит файлы и установит их с обычными правами при полном выходе. В трее установка отложена. Кнопка «Отменить» снимает запланированную установку."] = "To install now, click “Update” and confirm the restart. For automatic updates, enable “Auto-update” or, when running as administrator, both “Auto-check” and “On exit”. Volna verifies the files and installs them with standard privileges on full exit. Minimizing to the tray postpones installation. Click “Cancel” to cancel a scheduled update.";
            map["Сравнение и отчёты"] = "Comparisons and reports";
            map["Отключите профиль и DNS Волны. Выполните контрольный замер с другой программой, остановите её и нажмите «Сравнить профили». Строки результатов раскрываются по нажатию. Значок загрузки в разделе проверки сохраняет отчёт JSON. Тест HTTPS не оценивает качество видео и голосовой связи."] = "Turn off the profile and Volna DNS. Run a baseline check with another app active, stop that app, then click “Compare profiles”. Click a row to expand it. The download icon in the connection check section saves a JSON report. The HTTPS check does not measure video or voice quality.";

            // Reports
            map["Контрольный замер выполнен до смены сети"] = "Baseline recorded before the network changed";
            map["Контрольный замер   ·   "] = "Baseline   ·   ";
            map["Контрольный замер выполнен для других сервисов"] = "Baseline recorded for different services";
            map["Доступность по HTTPS. Видео и голосовая связь проверяются отдельно."] = "HTTPS availability. Check video and voice separately.";
            map[" из "] = " of ";
            map[" мс"] = " ms";
            map["— мс"] = "— ms";
            map["Последняя проверка HTTPS   ·   "] = "Last HTTPS check   ·   ";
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
            map["Правила останутся без изменений"] = "Rules will stay unchanged";
            map["Только профили подключения"] = "Connection profiles only";
            map["Все категории"] = "All categories";
            map["Категории · "] = "Categories · ";
            map["В режиме «Авто» Волна сравнит системный DNS и девять провайдеров. Для ИИ проверяются пять имён в два раунда (10 проверок на сервер), для остальных выбранных категорий — по два имени. "] = "In Auto mode, Volna compares system DNS with nine providers. It tests five names for AI over two rounds (10 checks per server) and two names per other selected category. ";
            map["Изменить выбор можно на вкладке «DNS по категориям». Действующие правила сохранятся."] = "Change your selection on the DNS by category tab. Active rules stay in place.";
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
