package panel

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/byShadow64/volna/internal/dnsroute"
)

// English translates one display string at the desktop protocol boundary.
// Match complete messages so a filename, host, ID or third-party diagnostic
// containing a Russian word is not rewritten as a side effect.
func English(s string) string {
	if !strings.Contains(s, "\n") {
		return englishLine(s, 0)
	}
	lines := strings.Split(s, "\n") // errors.Join
	for i, line := range lines {
		lines[i] = englishLine(line, 0)
	}
	return strings.Join(lines, "\n")
}

func englishLine(s string, depth int) string {
	if text, ok := englishText[s]; ok {
		return text
	}
	if depth >= 10 || !strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Cyrillic, r) }) {
		return s
	}

	// Socket diagnostics use the same technical tokens in both languages.
	if label, detail, ok := strings.Cut(s, " ("); ok {
		switch label {
		case "DNS Windows не запущен. Порт 53 недоступен. Выберите «Браузер».",
			"Windows запретила открыть порт 53 для DNS. Выберите «Браузер».":
			return englishText[label] + " (" + detail
		}
	}
	// Preserve untrusted filenames verbatim, even when they match a label.
	if path, ok := strings.CutPrefix(s, "посторонний файл или ссылка в папке движка: "); ok {
		return "Unexpected file or link in the engine folder: " + path
	}
	// Profile and operation names wrap lower-level errors. File integrity
	// errors start with an artifact name instead of a translatable label.
	if label, detail, ok := strings.Cut(s, ": "); ok {
		if text, known := englishText[label]; known {
			return text + ": " + englishLine(detail, depth+1)
		}
		if detail == "неверный размер или SHA-256" {
			return label + ": " + englishText[detail]
		}
	}
	for _, pattern := range englishFormats {
		if match := pattern.source.FindStringSubmatch(s); match != nil {
			args := make([]any, len(match)-1)
			for i, value := range match[1:] {
				args[i] = englishLine(value, depth+1)
			}
			if strings.HasPrefix(s, "DNS-сервер ") {
				if name, ok := providerNames[match[1]]; ok {
					args[0] = name
				}
			}
			return fmt.Sprintf(pattern.target, args...)
		}
	}
	// Automatic setup can join a DNS notice and a separate profile result.
	for ru, en := range profileResults {
		if s == ru {
			return en
		}
		if prefix, ok := strings.CutSuffix(s, " "+ru); ok {
			return englishLine(prefix, depth+1) + " " + en
		}
	}
	for _, prefix := range []string{"Не удалось проверить временные правила DNS Windows.", "DNS без изменений."} {
		if detail, ok := strings.CutPrefix(s, prefix+" "); ok {
			return englishText[prefix] + " " + englishLine(detail, depth+1)
		}
	}
	return s
}

// Only format a provider ID inside a human-readable diagnostic. The same
// IDs also travel through the protocol as machine-readable route choices.
var providerNames = func() map[string]string {
	names := make(map[string]string)
	for _, p := range dnsroute.Directory() {
		names[p.ID] = p.Name
	}
	return names
}()

// Numeric values, category names and nested diagnostics are arguments, never
// format strings. All patterns describe the complete rendered Go message.
var englishFormats = []struct {
	source *regexp.Regexp
	target string
}{
	{regexp.MustCompile(`^([0-9]+) из ([0-9]+) · (.+)$`), "%s of %s · %s"},
	{regexp.MustCompile(`^Успешно ([0-9]+) из ([0-9]+) · (.+)$`), "%s of %s succeeded · %s"},
	{regexp.MustCompile(`^Ошибка прокси \(CONNECT ([0-9]+)\)$`), "Proxy error (CONNECT %s)"},
	{regexp.MustCompile(`^Получены ответы от ([0-9]+) из ([0-9]+) DNS-серверов$`), "%s of %s DNS servers responded"},
	{regexp.MustCompile(`^DNS обновлён для ([0-9]+) из ([0-9]+) категорий\. (.+)$`), "DNS updated for %s of %s categories. %s"},
	{regexp.MustCompile(`^Для категории «([^»]+)» ни один DNS-сервер не вернул адреса\. Настройки не изменены$`), "No DNS server returned addresses for “%s”. Settings are unchanged."},
	{regexp.MustCompile(`^DNS-сервер (\S+) не вернул адреса для категории «([^»]+)»\. Попробуйте автоматический подбор$`), "%s returned no addresses for “%s”. Try automatic selection."},
	{regexp.MustCompile(`^Загрузка zapret2 (\S+) с GitHub \(9,5 МиБ\)$`), "Downloading zapret2 %s from GitHub (9.5 MiB)"},
	{regexp.MustCompile(`^(.+) \(код Windows ([0-9]+)\)$`), "%s (Windows error %s)"},
	{regexp.MustCompile(`^Движок завершился с кодом ([0-9]+)\. Проверьте права администратора и наличие других запущенных копий$`), "The engine exited with code %s. Check administrator privileges and whether another instance is running."},
}

var profileResults = map[string]string{
	"Восстановлено прямое подключение. Профиль отключён.":                        "Direct access restored. The profile is off.",
	"Профиль без изменений.":                                                     "Profile unchanged.",
	"Не удалось подтвердить доступ к сайтам. Настройки сохранены без изменений.": "Site access could not be confirmed. Settings are unchanged.",
	"Профили не дали устойчивого выигрыша. Оставили прежние настройки.":          "No profile showed a consistent improvement. Previous settings are unchanged.",
	"Повторный тест не подтвердил улучшение. Вернули прежние настройки.":         "The follow-up test did not confirm an improvement. Previous settings restored.",
	"Стратегия включена, но записать настройки на диск не удалось.":              "The strategy is active, but the settings could not be saved.",
	"Автонастройка завершена. Проверенная стратегия включена и сохранена.":       "Auto-tune complete. The verified strategy is active and saved.",
}

var englishText = map[string]string{
	"Сетевой сбой не подтвердился. Подключение оставлено без изменений.":                     "The network issue could not be reproduced. Connection settings are unchanged.",
	"Неверный идентификатор сети":                                                            "Invalid network identifier.",
	"Автоматическое восстановление для этого профиля отключено":                              "Automatic recovery is off for this profile.",
	"Проверьте выбранные симптомы":                                                           "Check your selected symptoms.",
	"Подготавливаем системный движок…":                                                       "Preparing the system engine…",
	"Не удалось очистить историю сетей":                                                      "Could not clear network history.",
	"История сетей очищена":                                                                  "Network history cleared.",
	"Укажите отдельный общедоступный сайт вне встроенного каталога":                          "Enter a public site that is not already in the catalog.",
	"Проверяем сохранённые настройки сети…":                                                  "Checking saved network settings…",
	"Проверка выбранных сервисов заняла слишком много времени. Повторите с меньшим набором.": "Testing the selected services took too long. Try a smaller set.",
	"Сеть не удалось проверить за три минуты. Повторите попытку.":                            "Could not verify the connection within three minutes. Try again.",
	"Не удалось сохранить историю сети":                                                      "Could not save network history.",

	// Profile and category labels, descriptions and validation.
	"Лёгкий":          "Light",
	"Обратный":        "Reverse",
	"Комбинированный": "Combined",
	"Стандартный":     "Standard",
	"Защищённый DNS":  "Secure DNS",
	"Без профиля":     "No profile",
	"Разделение TLS на части. Минимум дополнительных пакетов.": "Splits TLS data with minimal extra packets.",
	"Другой порядок отправки частей TLS.":                      "Sends TLS fragments in a different order.",
	"Дополнительные пакеты и разделение TLS.":                  "Combines extra packets with TLS splitting.",
	"Системный DNS и разделение записи TLS.":                   "Uses system DNS and splits the TLS record.",
	"Запросы к Google по HTTPS и разделение записи TLS.":       "Uses Google DNS over HTTPS and splits the TLS record.",
	"Искусственный интеллект":                                  "AI",
	"Видео":      "Video",
	"Общение":    "Messaging",
	"Разработка": "Development",
	"Игры":       "Gaming",
	"Выберите разные сервисы из списка":                           "Select distinct services from the list.",
	"Укажите до четырёх разных общедоступных сайтов вне каталога": "Enter up to four distinct public websites not listed in the catalog.",
	"Нет приветствия Discord Gateway":                             "No Discord Gateway greeting",
	"Выберите от одного до трёх разных сервисов":                  "Select one to three different services.",
	"Неизвестный сервис":                                          "Unknown service",
	"Неизвестный профиль":                                         "Unknown profile",
	"Обычный профиль не принимает отдельные маршруты":             "Individual routes are unavailable for a regular profile.",
	"Укажите по одному маршруту для каждого выбранного сервиса":   "Specify one route for each selected service.",
	"Маршрут не соответствует выбранному режиму":                  "The route does not match the selected mode.",
	"Для прямого подключения ко всем сервисам отключите Волну":    "Turn off Volna to connect directly to all services.",
	"Встроенный профиль работает без winws2":                      "Built-in profiles run without winws2.",
	"Выберите хотя бы одну категорию для DNS":                     "Select at least one DNS category.",
	"Неизвестная категория DNS":                                   "Unknown DNS category",
	"Результат проверки DNS не соответствует вашему выбору.":      "The DNS results did not match your selection.",
	"Выберите автоматический подбор или DNS из списка":            "Choose automatic selection or a DNS server from the list.",
	"Проверьте категорию и выбор серверов DNS":                    "Check the category and selected DNS servers.",
	"Проверяем только ответы DNS. Смена DNS не меняет ваш IP-адрес и не снимает региональные ограничения по IP.": "Only DNS responses are checked. Changing DNS does not change your IP address or remove regional IP restrictions.",

	// Desktop commands and profile lifecycle.
	"Неверный формат команды":                                                "Invalid command format",
	"Неизвестная команда":                                                    "Unknown command",
	"Приложение завершает работу":                                            "Volna is shutting down.",
	"Дождитесь окончания операции":                                           "Wait for the current operation to finish.",
	"Подготовка…":                                                            "Preparing…",
	"Отмена операции…":                                                       "Canceling…",
	"Операция отменена":                                                      "Operation canceled",
	"Перезапускаем профиль после сбоя…":                                      "Restarting the profile after a crash…",
	"Профиль перезапущен после сбоя":                                         "Profile restarted after a crash",
	"Останавливаем профиль и DNS Волны…":                                     "Stopping the profile and Volna DNS…",
	"Профиль и DNS Волны отключены":                                          "Profile and Volna DNS turned off",
	"Сначала остановите профиль на Windows":                                  "Stop the Windows profile first.",
	"Сначала установите движок":                                              "Install the engine first.",
	"Запуск профиля…":                                                        "Starting the profile…",
	"Профиль запущен, но сохранить выбор не удалось":                         "The profile is running, but your selection could not be saved.",
	"Для контрольного замера отключите профиль и DNS Волны":                  "Turn off the profile and Volna DNS before taking a baseline measurement.",
	"Контрольный замер без Волны…":                                           "Measuring the baseline without Volna…",
	"Контрольный замер сохранён до выхода из Волны":                          "Baseline saved until you exit Volna.",
	"Проверяем доступ по HTTPS…":                                             "Checking HTTPS access…",
	"Проверка завершена":                                                     "Check complete",
	"Сравнение завершено. Исходный режим восстановлен.":                      "Comparison complete. Original mode restored.",
	"Возвращаем предыдущий профиль…":                                         "Restoring the previous profile…",
	"не удалось вернуть предыдущий профиль":                                  "Could not restore the previous profile",
	"Получены неполные данные проверки. Повторите замер":                     "The results are incomplete. Run the check again.",
	"Движок остановился во время проверки":                                   "The engine stopped during the check.",
	"Повторная проверка без профиля · 5 попыток":                             "Retesting without a profile · 5 attempts",
	"Проверяем исходный профиль · 5 попыток":                                 "Testing the original profile · 5 attempts",
	"Проверяем текущее подключение · 3 попытки":                              "Checking the current connection · 3 attempts",
	"Все адреса ответили без потерь. Профиль и DNS оставлены без изменений.": "All requests succeeded. Profile and DNS settings are unchanged.",
	"Проверяем общую стратегию · 5 попыток":                                  "Testing the combined strategy · 5 attempts",
	"Стратегия остановилась во время проверки":                               "The strategy stopped during the check.",

	// DNS measurements, changes and automatic setup.
	"Порт 53 доступен для TCP и UDP":                                              "Port 53 is available for TCP and UDP",
	"На другом порту TCP и UDP доступны.":                                         "TCP and UDP are available on a different port.",
	"На свободном порту TCP и UDP тоже недоступны.":                               "TCP and UDP also failed on an OS-assigned port.",
	"Порт 53 уже используется DNS Волны.":                                         "Volna DNS is already using port 53.",
	"Сначала завершите очистку DNS. Перезапустите Волну от имени администратора.": "DNS cleanup is pending. Restart Volna as administrator.",
	"Пинг DNS недоступен":                                                         "DNS latency testing is unavailable.",
	"DNS недоступен":                                                              "DNS is unavailable.",
	"Подбор DNS недоступен":                                                       "Automatic DNS selection is unavailable.",
	"Область DNS должна совпадать с режимом подключения":                          "DNS scope must match the connection mode.",
	"Для системного DNS запустите Волну от имени администратора":                  "Run Volna as administrator to use system-wide DNS.",
	"Измеряем время ответа DNS…":                                                  "Measuring DNS response times…",
	"Ни один DNS-сервер не ответил":                                               "No DNS servers responded.",
	"Проверяем DNS без изменения настроек…":                                       "Testing DNS without changing settings…",
	"Проверка DNS завершена. Настройки не изменены.":                              "DNS check complete. Settings are unchanged.",
	"Проверяем временные правила DNS Windows…":                                    "Checking temporary Windows DNS rules…",
	"Не удалось проверить временные правила DNS Windows.":                         "Could not check temporary Windows DNS rules.",
	"DNS по категориям включён":                                                   "DNS enabled for selected categories",
	"Правила DNS Волны отключены":                                                 "Volna DNS rules turned off",
	"Проверяем DNS на адресах выбранных категорий…":                               "Testing DNS for domains in the selected categories…",
	"Применяем правила DNS…":                                                      "Applying DNS rules…",
	"не удалось восстановить DNS":                                                 "Could not restore DNS",
	"не удалось восстановить исходный DNS":                                        "Could not restore the original DNS settings",
	"Сохранены действующие правила DNS.":                                          "Current DNS rules are unchanged.",
	"DNS определяет внешний прокси.":                                              "The external proxy handles DNS.",
	"DNS · сравниваем ответы системы и провайдеров по категориям…":                "DNS · Comparing system and provider responses by category…",
	"Не удалось проверить DNS. Сохранены прежние правила.":                        "Could not test DNS. Previous rules are unchanged.",
	"DNS без изменений.":                                                          "DNS unchanged.",
	"DNS без изменений. Устойчивого преимущества нет.":                            "DNS unchanged. No consistent improvement found.",
	"DNS · проверяем HTTPS с исходными настройками…":                              "DNS · Checking HTTPS with the original settings…",
	"DNS · проверяем выбранные правила…":                                          "DNS · Checking the selected rules…",
	"DNS · проверяем HTTPS после смены серверов…":                                 "DNS · Checking HTTPS after switching servers…",
	"Проверка HTTPS показала ухудшение. Восстановлен прежний DNS.":                "HTTPS performance declined. Previous DNS settings restored.",

	// Browser, local services and proxy settings.
	"Неверный локальный адрес PAC":                                                                               "Invalid local PAC address",
	"Настройте адрес PAC в отдельном профиле браузера вручную":                                                   "Set the PAC address manually in a separate browser profile.",
	"Для отдельного окна перезапустите Волну без прав администратора":                                            "To open a separate window, restart Volna without administrator privileges.",
	"Не удалось найти папку данных пользователя":                                                                 "Could not locate the user data folder.",
	"Недопустимая папка настроек Волны":                                                                          "Invalid Volna settings folder.",
	"Недопустимый файл настроек Волны":                                                                           "Invalid Volna settings file.",
	"Не удалось создать отдельный профиль браузера":                                                              "Could not create a separate browser profile.",
	"Не удалось открыть отдельное окно браузера":                                                                 "Could not open a separate browser window.",
	"Edge или Chrome не найдены в Program Files. Настройте PAC вручную":                                          "Neither Edge nor Chrome was found in Program Files. Set up PAC manually.",
	"Сначала запустите встроенный профиль или включите DNS в браузере":                                           "Start a built-in profile or enable browser DNS first.",
	"Выберите встроенный профиль":                                                                                "Select a built-in profile.",
	"Локальная служба завершена":                                                                                 "The local service has stopped.",
	"Встроенный профиль уже запущен":                                                                             "A built-in profile is already running.",
	"Локальное подключение закрыто":                                                                              "The local connection is closed.",
	"Переменная HTTPS_PROXY передаёт разрешение имён другому прокси. DNS в браузере для этих доменов недоступен": "The proxy set in HTTPS_PROXY handles name resolution. Browser DNS is unavailable for these domains.",
	"Защищённый DNS несовместим с прокси из переменной HTTPS_PROXY. Выберите стандартный профиль":                "Secure DNS is incompatible with the proxy set in HTTPS_PROXY. Select the Standard profile.",
	"не удалось открыть HTTPS-соединение через настроенный прокси":                                               "Could not establish an HTTPS connection through the configured proxy.",
	"защищённый DNS несовместим с настроенным прокси. Выберите стандартный профиль":                              "Secure DNS is incompatible with the configured proxy. Select the Standard profile.",
	"не удалось получить публичный адрес сервиса":                                                                "Could not resolve a public address for the service.",
	"не удалось подключиться к сервису по HTTPS":                                                                 "Could not connect to the service over HTTPS.",

	// Windows DNS and rule ownership.
	"не удалось получить корректный ответ DNS":                                                                             "Could not get a valid DNS response.",
	"недопустимый запрос DNS":                                                                                              "Invalid DNS request",
	"неизвестный провайдер DNS":                                                                                            "Unknown DNS provider",
	"DNS Windows не запущен. Порт 53 недоступен. Выберите «Браузер».":                                                      "Could not start Windows DNS. Port 53 is unavailable. Select Browser.",
	"Windows запретила открыть порт 53 для DNS. Выберите «Браузер».":                                                       "Windows denied access to port 53 for DNS. Select Browser.",
	"Обнаружен конфликт с действующими правилами DNS или запущена другая копия Волны":                                      "Existing DNS rules conflict with Volna, or another instance of Volna is running.",
	"Windows не применила локальные правила DNS. Проверьте групповые политики":                                             "Windows did not apply the local DNS rules. Check Group Policy.",
	"Не удалось подтвердить удаление временных правил DNS. Повторно запустите Волну от имени администратора":               "Could not confirm removal of temporary DNS rules. Restart Volna as administrator.",
	"Windows не ответила вовремя при настройке DNS":                                                                        "Windows timed out while configuring DNS.",
	"Не удалось настроить правила DNS. Проверьте права администратора и доступность модуля DnsClient в Windows PowerShell": "Could not configure DNS rules. Check administrator privileges and the DnsClient module in Windows PowerShell.",
	"Выберите от 1 до 256 доменов для DNS":                                                                                 "Select 1 to 256 domains for DNS.",
	"Недопустимый домен для правила DNS":                                                                                   "Invalid domain in a DNS rule",
	"Список доменов для DNS слишком длинный":                                                                               "The DNS domain list is too long.",
	"Системные правила DNS доступны только в Windows":                                                                      "System-wide DNS rules are only available on Windows.",

	// Per-host diagnostics.
	"Требуется вход в аккаунт":                     "Account sign-in required",
	"Требуется проверка в браузере":                "Browser verification required",
	"Прокси с авторизацией не поддерживается":      "Proxies requiring authentication are unsupported.",
	"Ошибка настройки прокси":                      "Proxy configuration error",
	"Прокси запретил подключение (CONNECT 403)":    "Proxy denied the connection (CONNECT 403)",
	"Прокси требует авторизации (CONNECT 407)":     "Proxy authentication required (CONNECT 407)",
	"Прокси не установил соединение (CONNECT 502)": "Proxy could not connect (CONNECT 502)",
	"Проверка отменена":                            "Check canceled",
	"Время ожидания истекло":                       "Request timed out",
	"Ошибка DNS":                      "DNS error",
	"Ошибка сертификата TLS":          "TLS certificate error",
	"Ошибка соединения":               "Connection error",
	"Возможно, требуется вход в сеть": "Network sign-in may be required",
	"Для прямого подключения к ИИ нужна отдельная локальная служба": "A dedicated local service is required for direct AI access.",
	"Проверьте адрес сервиса ИИ и версию IP":                        "Check the AI site address and IP version.",
	"Не выбраны сервисы ИИ":                                         "No AI sites selected.",
	"Для сайта задан прокси. Прямая проверка пропущена.":            "A proxy is configured for this site. Skipped the direct check.",
	"Сервис недоступен в вашем регионе":                             "This service is unavailable in your region.",
	"Возможно, доступ к сайту ограничен":                            "Access to the site may be restricted",
	"Неожиданный формат страницы":                                   "Unexpected page format",
	"Ошибка адреса":                  "Invalid address",
	"Неожиданный тип ответа":         "Unexpected response type",
	"Пустой ответ":                   "Empty response",
	"Неожиданный формат изображения": "Unexpected image format",

	// Installation, system permissions and the engine lifecycle.
	"Откройте Волну через Volna.exe":                              "Open Volna using Volna.exe.",
	"Требуется Windows":                                           "Windows is required.",
	"Требуются права администратора":                              "Administrator privileges are required.",
	"Требуются права администратора Windows":                      "Windows administrator privileges are required.",
	"Папка Волны в Program Files недоступна или является ссылкой": "The Volna folder in Program Files is inaccessible or is a link.",
	"Уже работает другая копия zapret. Остановите её перед запуском системного профиля":                          "Another instance of zapret is running. Stop it before starting a system profile.",
	"Не удалось запустить системный режим. Проверьте, не открыта ли другая копия Волны с правами администратора": "Could not start system mode. Check whether another instance of Volna is running as administrator.",
	"Ожидается файл ZIP без ссылок":                     "Select a ZIP file directly, without using a link.",
	"Проверяем локальный архив zapret2…":                "Checking the local zapret2 archive…",
	"Файлы движка изменены. Повторите установку":        "The engine files have changed. Reinstall the engine.",
	"Файлы движка проверены":                            "Engine files verified",
	"неверный размер или SHA-256":                       "File size or SHA-256 mismatch",
	"недопустимое перенаправление при загрузке zapret2": "Invalid redirect while downloading zapret2",
	"загрузка zapret2":                                  "Downloading zapret2",
	"Проверка файлов zapret2 и установка":               "Verifying and installing zapret2 files…",
	"не указана папка движка":                           "No engine folder specified",
	"требуется отдельная папка движка без ссылок":       "A dedicated engine folder without links is required.",
	"Windows не удалось инициализировать библиотеку движка (0xc0000142). Проверьте установку zapret2": "Windows could not initialize an engine library (0xc0000142). Check the zapret2 installation.",
	"Движок завершил работу":                              "The engine has stopped.",
	"Движок неожиданно завершил работу":                   "The engine stopped unexpectedly.",
	"Windows не подтвердила остановку движка за 5 секунд": "Windows did not confirm that the engine stopped within 5 seconds.",
	"Запуск движка доступен только в Windows 10 и 11":     "The engine can only run on Windows 10 and 11.",
	"Неверная папка движка":                               "Invalid engine folder",
	"Неверный путь к движку":                              "Invalid engine path",
	"Недопустимый символ в параметрах движка":             "Invalid character in engine arguments",
	"Не удалось создать группу процессов":                 "Could not create the process group",
	"Не удалось включить автоматическую остановку":        "Could not enable automatic shutdown",
	"Не удалось подготовить запуск":                       "Could not prepare to start the engine",
	"Не удалось назначить группу процессов":               "Could not assign the process group",
	"Не удалось запустить winws2.exe":                     "Could not start winws2.exe",
	"Не удалось дождаться завершения движка":              "Could not wait for the engine to exit",
	"Не удалось узнать код выхода движка":                 "Could not read the engine exit code",
	"Не удалось остановить движок":                        "Could not stop the engine",
}
