using System;
using System.Linq;

namespace Volna
{
    // Explain only the current check. Do not infer a provider outage from
    // one failed host, or read the translated detail text as protocol data.
    internal static class Diagnosis
    {
        private static bool Answered(Result row) => row.ok || row.successes > 0;
        private static bool ConnectionFailed(Result row) =>
            !Answered(row) && (row.problem == "network" || row.problem == "timeout" || row.problem == "dns");

        internal static string Explain(string id, Result[] rows, Result[] others, bool callIssues, bool english)
        {
            string Say(string ru, string en) => english ? en : ru;
            var failures = rows.Where(r => !r.ok).ToArray();
            if (rows.Length == 0) return "";
            if (failures.Length == 0) return Successful(id, rows, callIssues, english);
            var reason = ResponseAdvice(rows, failures, others, english);
            if (reason != null) return reason;

            bool otherWorks = others.Any(Answered);
            if (failures.Any(r => r.problem == "dns"))
            {
                if (rows.All(r => !Answered(r) && r.problem == "dns") && others.Length > 0 &&
                    others.All(r => !Answered(r) && r.problem == "dns"))
                    return Say("DNS не вернул адреса ни для одного сервиса. Проверьте подключение к сети, затем нажмите «Пинг DNS».",
                        "DNS lookups failed for every tested service. Check your connection, then run Test DNS.");
                if (rows.Any(Answered) || otherWorks)
                    return Say("Есть успешные ответы, но часть запросов завершилась ошибкой DNS. В разделе DNS выберите категорию и нажмите «Только проверить».",
                        "Some requests succeeded, but DNS lookups failed for others. In DNS, choose the category and select Check only.");
                return Say("Не удалось получить адрес через DNS. Проверьте имя сайта и нажмите «Пинг DNS».",
                    "DNS could not resolve the address. Check the site name, then run Test DNS.");
            }
            if (rows.All(ConnectionFailed) && others.Length > 0 && others.All(ConnectionFailed))
                return Say("Ни один из проверенных сервисов не ответил. Проверьте подключение Windows и откройте другой сайт в браузере.",
                    "None of the tested services responded. Check the Windows connection and open a different site in your browser.");

            // A home page and the application's other endpoints can fail
            // independently. Describe the affected function, not the domain.
            if (rows.Any(r => r.ok && r.kind == "https"))
            {
                if (failures.Any(r => r.kind == "gateway"))
                    return Say("Сайт Discord доступен, но шлюз чата не подтвердил соединение. Проверьте получение новых сообщений в Discord.",
                        "The Discord site responded, but the chat gateway did not confirm the connection. Check for new messages in Discord.");
                if (failures.Any(r => r.kind == "player"))
                    return Say("YouTube открывается, но проверка страницы плеера не прошла. Нажмите «Запустить видео» и проверьте воспроизведение.",
                        "YouTube responded, but the player page check failed. Select Play video to test playback.");
                if (failures.Any(r => r.kind == "tls"))
                    return Say("Сайт отвечает, но соединение с узлом приложения по TLS не установлено. Проверьте доступ в самом приложении.",
                        "The site responded, but a separate app endpoint failed its TLS connection check. Try the app itself.");
                if ((id == "youtube" || id == "discord") && failures.Any(r => r.kind == "image"))
                    return id == "youtube"
                        ? Say("Сайт YouTube отвечает, но миниатюра не загрузилась. Проверьте обложки роликов и отдельно запустите видео.",
                            "The YouTube site responded, but a thumbnail failed to load. Check thumbnails and test playback separately.")
                        : Say("Сайт Discord доступен, но изображение не загрузилось. Проверьте аватары и вложения в чате.",
                            "The Discord site responded, but the image check failed. Check avatars and attachments in chat.");
            }
            if (failures.Any(r => r.kind == "https") && rows.Any(r => r.ok && r.kind == "tls"))
                return Say("TLS на узле приложения работает, но сайт не прошёл проверку. Откройте сайт в браузере и проверьте ответ.",
                    "The app endpoint passed its TLS check, but the website check failed. Open the site in a browser to review the response.");
            if (failures.Any(r => r.problem == "empty" || r.problem == "content" ||
                r.problem?.StartsWith("http_", StringComparison.Ordinal) == true))
                return Say("Сервер ответил, но проверка страницы не прошла. Откройте сайт в браузере и проверьте ответ.",
                    "The server responded, but the page check failed. Open the site in a browser to review the response.");
            if (rows.Any(Answered))
                return Say("Удалась только часть запросов. Повторите проверку и сравните результаты по каждому адресу.",
                    "Only some requests succeeded. Repeat the test and compare the results for each endpoint.");
            if (otherWorks)
                return Say("Другой сервис отвечает. Проверьте статус этого сервиса и сравните профили, если сбой повторится.",
                    "Another service responded. Check this service’s status and compare profiles if the issue persists.");
            return Say("Проверка соединения не прошла. Добавьте ещё один сервис для сравнения и повторите проверку.",
                "The connection check failed. Add another service for comparison and test again.");
        }

        private static string ResponseAdvice(Result[] rows, Result[] failures, Result[] others, bool english)
        {
            string Say(string ru, string en) => english ? en : ru;
            bool Has(string code) => failures.Any(r => r.problem == code);
            // A transport error at a second endpoint does not invalidate
            // an explicit response from the site. Keep these before retries.
            if (Has("region"))
                return Say("Сервис сообщил об ограничении по региону. Проверьте список поддерживаемых стран. DNS и профиль не меняют внешний IP.",
                    "The service reports a region restriction. Check its supported countries. DNS and profiles leave your public IP unchanged.");
            if (Has("portal") || (rows.All(ConnectionFailed) && others.Any(r => r.problem == "portal")))
                return Say("Возможно, сеть требует входа. Откройте страницу входа через настройки сети Windows и повторите проверку.",
                    "This network may require sign-in. Open the sign-in page from Windows network settings and test again.");
            if (Has("tls"))
                return Say("Сертификат TLS не прошёл проверку. Сверьте дату и время Windows. Если ошибка осталась, проверьте сертификат в браузере.",
                    "TLS certificate verification failed. Check the Windows clock. If the error persists, inspect the certificate in a browser.");
            if (Has("challenge"))
                return Say("Сайт запросил подтверждение. Откройте его в браузере и пройдите проверку. Волна не использует ваш сеанс входа.",
                    "The site requested verification. Complete the check in your browser. Volna runs its tests outside your signed-in session.");
            if (Has("login") || Has("http_401"))
                return Say("Сервер требует входа. Откройте сайт в браузере и проверьте доступ в своём аккаунте.",
                    "The server requires sign-in. Open the site in your browser and check access from your account.");
            if (Has("blocked"))
                return Say("Ответ похож на страницу ограничения доступа. Откройте сайт в браузере и проверьте, кто выдал уведомление.",
                    "The reply resembles a restriction notice. Open the site in a browser to see who issued it.");
            if (Has("http_403"))
                return Say("Сервер отклонил запрос (HTTP 403). Причина неизвестна. Проверьте сообщение сервиса в браузере.",
                    "The server refused the request (HTTP 403). Check the message in your browser for the reason.");
            if (Has("http_429"))
                return Say("Сервер ограничил частоту запросов (HTTP 429). Подождите несколько минут и повторите проверку.",
                    "The server limited the request rate (HTTP 429). Wait a few minutes before testing again.");
            if (failures.Any(r => r.problem?.StartsWith("http_5", StringComparison.Ordinal) == true))
                return Say("Сервер вернул ошибку HTTP 5xx. Проверьте страницу статуса сервиса и повторите замер позже.",
                    "The server returned an HTTP 5xx error. Check the service status page and try again later.");
            if (Has("proxyAuth") || Has("proxyConfig"))
                return Say("Проверьте адрес HTTPS_PROXY. Волна не поддерживает авторизацию на этом прокси.",
                    "Check the HTTPS_PROXY address. Volna does not support authentication on this proxy.");
            if (failures.Any(r => r.problem?.StartsWith("proxy", StringComparison.Ordinal) == true))
                return Say("Не удалось проверить сайт через прокси. Уточните адрес прокси и разрешения у администратора сети.",
                    "The proxy prevented the check. Confirm the proxy address and permissions with your network administrator.");
            return null;
        }

        private static string Successful(string id, Result[] rows, bool callIssues, bool english)
        {
            string Say(string ru, string en) => english ? en : ru;
            if (rows.Any(r => r.successes < r.attempts))
                return Say("Часть запросов завершилась с ошибкой. Повторите проверку и сравните последние замеры в истории.",
                    "Some requests failed. Repeat the test and compare the latest results in Recent checks.");
            if (id == "discord" && callIssues)
                return Say("Вы отметили сбои звонка. Проверьте настройки звука в Discord. Тест UDP оценивает связь с Cloudflare.",
                    "You reported call issues. Check the audio settings in Discord. The UDP test measures the connection to Cloudflare.");
            if (rows.Any(r => r.kind == "tls"))
                return Say("Соединение по TLS установлено. Вход и доступ к функциям проверьте в самом приложении.",
                    "The TLS connection succeeded. Test sign-in and features in the app itself.");
            if (id == "youtube" || id == "discord") return "";
            return Say("Запросы прошли. Вход и доступ к функциям проверьте в самом сервисе.",
                "Requests succeeded. Test sign-in and features in the service itself.");
        }
    }
}
