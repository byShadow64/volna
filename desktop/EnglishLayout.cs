namespace Volna
{
    internal static partial class English
    {
        private static void AddLayout(System.Collections.Generic.Dictionary<string, string> map)
        {
            // Window, navigation and accessibility
            map["Волна"] = "Volna";
            map["Волна запущена от имени администратора. Доступны режим «Система» и DNS Windows."] = "Volna is running as administrator. System mode and Windows DNS are available.";
            map["Запущено от администратора"] = "Running as administrator";
            map["Обзор"] = "Overview";
            map["DNS по категориям"] = "DNS by category";
            map["Сменить тему"] = "Switch theme";
            map["Доступно обновление"] = "Update available";
            map["Настройки и справка"] = "Settings & help";
            map["Справка"] = "Help";
            map["Отменить"] = "Cancel";
            map["Включить"] = "Enable";
            map["Запуск…"] = "Starting…";
            map["Автонастройка"] = "Auto-tune";
            map["Удерживайте Shift при нажатии, чтобы запустить полный подбор."] = "Hold Shift and click to run a full comparison.";
            map["Основной сетевой интерфейс Windows"] = "Primary Windows network adapter";
            map["Загрузка"] = "Download";
            map["Отдача"] = "Upload";

            // Connection and DNS
            map["Браузер"] = "Browser";
            map["Система"] = "System";
            map["Авто для всех"] = "Auto for all";
            map["Выбрать «Авто» для всех категорий. Затем нажмите «Проверить и применить»."] = "Select Auto for all categories. Then click Check and apply.";
            map["Три запроса DNS через HTTPS к каждому серверу"] = "Send three DNS over HTTPS queries to each server";
            map["Пинг DNS"] = "Test DNS";
            map["Категории"] = "Categories";
            map["Отключить DNS Волны"] = "Turn off Volna DNS";
            map["Проверить и применить"] = "Check and apply";
            map["Только проверить"] = "Check only";
            map["Копировать PAC"] = "Copy PAC";
            map["Для ручной настройки прокси в браузере"] = "Use this address to set up the browser proxy manually";
            map["Адрес PAC для ручной настройки"] = "PAC URL for manual setup";
            map["Скопировано"] = "Copied";
            map["Адрес выделен. Нажмите Ctrl+C для копирования."] = "Address selected. Press Ctrl+C to copy.";
            map["Подключение"] = "Connection";
            map["Подбирать DNS при автонастройке"] = "Include DNS in Auto-tune";
            map["DNS при автонастройке"] = "Tune DNS";
            map["Подбирать DNS"] = "Tune DNS";
            map["Профиль"] = "Profile";

            // Network checks
            map["Сравнить профили"] = "Compare profiles";
            map["Контрольный замер"] = "Baseline";
            map["Автопроверка"] = "Auto-check";
            map["Проверять доступность выбранных сайтов после ручного включения профиля"] = "Check the selected sites after enabling a profile manually";
            map["Проверить сейчас"] = "Check now";
            map["Сохранить отчёт в JSON"] = "Save report as JSON";
            map["Сохранить отчёт"] = "Save report";
            map["Проверка сети"] = "Network check";
            map["Доступно"] = "Reachable";
            map["Медиана"] = "Median";
            map["Применить рекомендацию"] = "Apply recommendation";

            // Settings, startup and motion
            map["Автообновление"] = "Auto-update";
            map["Загружать стабильные выпуски с GitHub и устанавливать при выходе"] = "Download stable releases from GitHub and install them on exit";
            map["Проверить"] = "Check";
            map["Обновления · GitHub"] = "Updates · GitHub";
            map["Автозапуск при старте Windows"] = "Start with Windows";
            map["После входа в Windows Волна откроется в трее."] = "Volna starts in the system tray when you sign in to Windows.";
            map["Запрашивать права администратора при запуске"] = "Request administrator rights on startup";
            map["Для обычного запуска удерживайте Shift при открытии Волны."] = "Hold Shift when opening Volna to start without administrator rights.";
            map["Запросить права можно вручную в режиме «Система»."] = "You can request administrator rights in System mode.";
            map["Не удалось прочитать параметры автозапуска Windows."] = "Could not read Windows startup settings.";
            map["Для автозапуска перенесите Волну в папку с более коротким путём."] = "To start with Windows, move Volna to a folder with a shorter path.";
            map["Запись автозапуска занята другой копией Волны."] = "Another copy of Volna already uses this startup entry.";
            map["Windows не разрешила изменить автозапуск."] = "Windows blocked the change to startup settings.";
            map["Анимации"] = "Animations";
            map["Анимации интерфейса"] = "Interface animations";
            map["Эффекты интерфейса"] = "Visual effects";
            map["Заставка"] = "Intro";
            map["Заставка при запуске"] = "Show intro on startup";
            map["При запуске"] = "On startup";
            map["Пропустить заставку можно щелчком мыши или клавишей Esc."] = "Click or press Esc to skip the intro.";
            map["Не удалось сохранить настройку."] = "Could not save this setting.";
            map["Настройка действует до закрытия окна."] = "This setting lasts until you exit Volna.";
            map["Эффекты отключены в параметрах Windows."] = "Visual effects are off in Windows settings.";
            map["Переходы, движение волны и эффекты при запуске."] = "Transitions, wave motion and startup effects.";
            map["Для заставки нужны анимации."] = "Enable animations to show the intro.";

            // Close dialog and system tray
            map["Отмена"] = "Cancel";
            map["Отмена (Esc)"] = "Cancel (Esc)";
            map["Остановить и закрыть или свернуть в трей?"] = "Stop and exit or minimize to tray?";
            map["При выходе Волна отключит профиль и свои правила DNS. В трее приложение продолжит работу."] = "Exiting disables the profile and Volna’s DNS rules. Minimizing keeps Volna running in the system tray.";
            map["Остановить и закрыть"] = "Stop and exit";
            map["Свернуть в трей"] = "Minimize to tray";
            map["Открыть Волну"] = "Open Volna";
            map["Область уведомлений Windows недоступна. Окно останется открытым."] = "The Windows system tray is unavailable. The window will stay open.";

            // Startup, shutdown and core errors
            map["Волна · Запуск"] = "Volna · Starting";
            map["Не удалось запустить Волну"] = "Could not start Volna";
            map["Проверьте версию файлов приложения и распакуйте архив целиком."] = "Make sure the app files are from the same release and extract the entire archive.";
            map["Не удалось прочитать ответ ядра."] = "Could not read the response from the core.";
            map["Нет связи"] = "Offline";
            map["Перезапустите Волну"] = "Restart Volna";
            map["Волна · Завершение работы…"] = "Volna · Shutting down…";
            map["Ядро не подтвердило завершение работы Волны. Проверьте состояние DNS после перезапуска."] = "The core did not confirm shutdown. Check the DNS status after restarting Volna.";
            map["Завершение работы Волны"] = "Shutting down Volna";
            map["Перезапуск отменён."] = "Restart canceled.";
        }
    }
}
