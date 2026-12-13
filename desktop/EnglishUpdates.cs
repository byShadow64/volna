namespace Volna
{
    internal static partial class English
    {
        private static void AddUpdates(System.Collections.Generic.Dictionary<string, string> map)
        {
            // Update controls and status messages
            map["Обновление отменено"] = "Update canceled";
            map["Версия "] = "Version ";
            map["Настройка действует до закрытия окна"] = "This setting applies until you close the window";
            map["Не удалось запустить установщик с обычными правами. Проверьте параметр «Запуск от имени администратора» в свойствах Volna.exe."] = "Could not start the installer with standard privileges. Check “Run as administrator” in the properties of Volna.exe.";
            map["Отменить"] = "Cancel";
            map["Проверить"] = "Check";
            map["Обновить"] = "Update";
            map["Позже"] = "Later";
            map["Скопировать сообщение"] = "Copy message";
            map["Доступна версия "] = "Version available · ";
            map["Проверять GitHub при запуске и каждые 12 часов. Скачивать новые версии и спрашивать об установке."] = "Check GitHub at startup and every 12 hours. Download new versions and ask before installing.";
            map["Не удалось сохранить выбор. Повторите попытку."] = "Could not save your choice. Try again.";
            map[" установится при следующем запуске"] = " will install at next launch";
            map[" загружена"] = " downloaded";
            map["Загрузить"] = "Download";
            map["Обновление загружено, установить?"] = "Update downloaded. Install now?";
            map["Волна отключит профиль и восстановит сетевые настройки. Если выбрать «Позже», обновление установится при следующем запуске."] = "Volna will stop the profile and restore your network settings. Choose Later to install the update the next time Volna starts.";
            map["Устанавливаем обновление…"] = "Installing update…";
            map["Запускаем новую версию…"] = "Starting the new version…";
            map["Подготовка версии "] = "Preparing version ";
            map["Проверяем файлы и доступ к папке приложения. Профиль и DNS пока останутся без изменений."] = "Checking the files and access to the app folder. Your profile and DNS stay unchanged during these checks.";
            map["Обновлено до "] = "Updated to ";
            map["После обновления запущена другая версия. Проверьте папку Волны и ярлык."] = "A different version started after the update. Check your Volna folder and shortcut.";
            map["Нет доступа к файлам обновления. Распакуйте весь архив в новую локальную папку и запустите Volna.exe без прав администратора."] = "Cannot access the update files. Extract the entire archive to a new local folder and open Volna.exe without administrator rights.";
            map["Нет связи с установщиком. Повторите попытку."] = "Could not reach the installer. Try again.";
            map["Обновление установлено. Откройте Волну вручную."] = "Update installed. Open Volna manually.";
            map["Проверка выпуска…"] = "Checking for updates…";
            map["Установлена последняя версия · "] = "Up to date · ";
            map["Загрузка "] = "Downloading ";
            map["GitHub не ответил вовремя"] = "GitHub timed out";
            map["Не удалось проверить обновление"] = "Could not check for updates";
            map["Волна · Установка "] = "Volna · Installing ";
            map["Не удалось установить обновление. Закройте другие копии Волны и проверьте доступ к папке приложения. При необходимости распакуйте последний выпуск целиком."] = "Could not install the update. Close other copies of Volna and check write access to the app folder. If needed, extract all files from the latest release.";
            map["Не удалось запустить новую версию. Проверьте восстановление предыдущей версии."] = "Could not start the new version. Check that the previous version was restored.";
            map["Обновление Волны"] = "Volna update";
            map["Не удалось отменить установку при следующем запуске. Повторите попытку."] = "Could not cancel installation on the next launch. Try again.";

            // Release checks and file replacement
            map["Выпуск изменился. Проверьте обновления заново."] = "The release changed. Check for updates again.";
            map["GitHub не ответил вовремя. Повторите попытку позже."] = "GitHub timed out. Try again later.";
            map["Не удалось получить обновление с GitHub. Повторите попытку позже."] = "Could not get the update from GitHub. Try again later.";
            map["Не удалось подтвердить версию или целостность выпуска. Проверьте обновления заново."] = "Could not verify the release version or integrity. Check for updates again.";
            map["GitHub ограничил число запросов"] = "GitHub rate limit reached";
            map["Проверьте обновления позже."] = "Check for updates later.";
            map["Ошибка ответа GitHub"] = "GitHub returned an error";
            map["Повторите попытку позже."] = "Try again later.";
            map["Проверка выпуска не пройдена."] = "Release verification failed.";
            map["Не удалось подтвердить путь или целостность файлов Волны."] = "Could not verify the location or integrity of Volna files.";
            map["Windows не удалось открыть файл обновления."] = "Windows could not open the update file.";
            map["Не удалось вернуть предыдущую версию. Сохраните файлы .bak и распакуйте выпуск в новую папку."] = "Could not restore the previous version. Keep the .bak files and extract the release to a new folder.";

            // Core startup and shutdown
            map["Нет связи с ядром Волны. Перезапустите приложение."] = "Lost contact with the Volna core. Restart the app.";
            map["Ядро Волны не ответило вовремя. Проверьте состояние DNS после перезапуска."] = "The Volna core timed out. Check DNS after restarting.";
            map["Не удалось проверить app\\Volna.Core.exe. Распакуйте все файлы одного выпуска Волны в новую папку."] = "Could not verify app\\Volna.Core.exe. Extract all files from the same Volna release to a new folder.";
            map["Windows не удалось запустить ядро Волны. Код "] = "Windows could not start the Volna core. Error code ";
            map["Ожидалась одна команда JSON длиной до 16384 байт."] = "Expected one JSON command of up to 16384 bytes.";
            map["Не удалось проверить завершение работы Волны."] = "Could not confirm that Volna shut down.";
            map["Ядро не подтвердило завершение работы Волны."] = "The core did not confirm that Volna shut down.";
            map["Windows не подтвердила остановку ядра Волны."] = "Windows did not confirm that the Volna core stopped.";

            // DNS test tiles
            map["Нет ответа"] = "No response";
            map[" мс"] = " ms";
            map[" · потери"] = " · loss";
            map["Медиана успешных запросов DNS через HTTPS к example.com"] = "Median time for successful DNS over HTTPS queries for example.com";
            map["Сеть изменилась. Повторите пинг."] = "Network changed. Test DNS again.";
        }
    }
}
