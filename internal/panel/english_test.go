package panel

import (
	"fmt"
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/byShadow64/volna/internal/bundle"
	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/dnsroute"
	"github.com/byShadow64/volna/internal/profiles"
)

func TestEnglishDisplayStrings(t *testing.T) {
	for _, tc := range []struct{ ru, en string }{
		{"Подготовка…", "Preparing…"},
		{"Выберите от одного до трёх разных сервисов", "Select one to three different services."},
		{"Стандартный", "Standard"},
		{"Защищённый DNS", "Secure DNS"},
		{"1 из 4 · Без профиля", "1 of 4 · No profile"},
		{"3 из 4 · Обратный", "3 of 4 · Reverse"},
		{"Успешно 2 из 3 · HTTP 200", "2 of 3 succeeded · HTTP 200"},
		{"Успешно 0 из 3 · Ошибка прокси (CONNECT 504)", "0 of 3 succeeded · Proxy error (CONNECT 504)"},
		{"Успешно 1 из 5 · Прокси требует авторизации (CONNECT 407)", "1 of 5 succeeded · Proxy authentication required (CONNECT 407)"},
		{"Успешно 0 из 5 · Требуется проверка в браузере", "0 of 5 succeeded · Browser verification required"},
		{"Требуется вход в аккаунт", "Account sign-in required"},
		{"Получены ответы от 7 из 9 DNS-серверов", "7 of 9 DNS servers responded"},
		{"DNS обновлён для 2 из 5 категорий. Профиль без изменений.", "DNS updated for 2 of 5 categories. Profile unchanged."},
		{"DNS-сервер quad9 не вернул адреса для категории «Общение». Попробуйте автоматический подбор", "Quad9 returned no addresses for “Messaging”. Try automatic selection."},
		{"Для категории «Искусственный интеллект» ни один DNS-сервер не вернул адреса. Настройки не изменены", "No DNS server returned addresses for “AI”. Settings are unchanged."},
		{"Не удалось проверить временные правила DNS Windows. Windows не ответила вовремя при настройке DNS", "Could not check temporary Windows DNS rules. Windows timed out while configuring DNS."},
		{"DNS Windows не запущен. Порт 53 недоступен. Выберите «Браузер». (TCP4 bind 10048 PID 2345, UDP6 wsaioctl 10022)", "Could not start Windows DNS. Port 53 is unavailable. Select Browser. (TCP4 bind 10048 PID 2345, UDP6 wsaioctl 10022)"},
		{"Windows запретила открыть порт 53 для DNS. Выберите «Браузер». (UDP4 setsockopt 10013, TCP6 listen 10013)", "Windows denied access to port 53 for DNS. Select Browser. (UDP4 setsockopt 10013, TCP6 listen 10013)"},
		{"DNS без изменений. DNS недоступен Профиль без изменений.", "DNS unchanged. DNS is unavailable. Profile unchanged."},
		{"Загрузка zapret2 v1.2.3 с GitHub (9,5 МиБ)", "Downloading zapret2 v1.2.3 from GitHub (9.5 MiB)"},
		{"загрузка zapret2: HTTP 503", "Downloading zapret2: HTTP 503"},
		{"winws2.exe: неверный размер или SHA-256", "winws2.exe: File size or SHA-256 mismatch"},
		{"Лёгкий: Не удалось запустить winws2.exe (код Windows 5)\nне удалось вернуть предыдущий профиль: Не удалось остановить движок", "Light: Could not start winws2.exe (Windows error 5)\nCould not restore the previous profile: Could not stop the engine"},
		{"Движок завершился с кодом 3221225794. Проверьте права администратора и наличие других запущенных копий", "The engine exited with code 3221225794. Check administrator privileges and whether another instance is running."},
		{"посторонний файл или ссылка в папке движка: Видео", "Unexpected file or link in the engine folder: Видео"},
	} {
		if got := English(tc.ru); got != tc.en || English(got) != got {
			t.Errorf("English(%q) = %q, want %q", tc.ru, got, tc.en)
		}
	}
	for _, raw := range []string{"", "dev", "google", "youtube", "smart-browser", "xn--e1afmkfd.xn--p1ai", "HTTP 451",
		`C:\Пользователи\Видео\Игры\Volna.exe`, "open Видео/Общение.dll: access denied", "Произвольный внешний текст"} {
		if got := English(raw); got != raw {
			t.Errorf("modified non-message %q to %q", raw, got)
		}
	}
}

func checkEnglish(t *testing.T, source, ru string) {
	t.Helper()
	en := English(ru)
	if en == "" || strings.Contains(en, "%!") || strings.IndexFunc(en, func(r rune) bool { return unicode.Is(unicode.Cyrillic, r) }) >= 0 {
		t.Errorf("%s: incomplete English translation of %q: %q", source, ru, en)
	}
}

func TestEnglishCatalogAndComposedMessages(t *testing.T) {
	for _, options := range [][]profiles.Option{profiles.BrowserOptions, profiles.Options} {
		for _, option := range options {
			checkEnglish(t, option.ID, fmt.Sprintf("2 из 4 · %s", option.Name))
			checkEnglish(t, option.ID, option.Name+": Движок завершил работу")
		}
	}
	for _, id := range dnsroute.Providers() {
		msg := fmt.Sprintf("DNS-сервер %s не вернул адреса для категории «Видео». Попробуйте автоматический подбор", id)
		if providerNames[id] == "" || English(id) != id || !strings.HasPrefix(English(msg), providerNames[id]+" ") {
			t.Errorf("provider %s: %q", id, English(msg))
		}
	}
	for _, category := range catalog.Categories {
		checkEnglish(t, category.ID, fmt.Sprintf("Для категории «%s» ни один DNS-сервер не вернул адреса. Настройки не изменены", category.Name))
	}
	for outcome := range profileResults {
		for _, note := range []string{
			"DNS обновлён для 3 из 5 категорий.",
			"Сохранены действующие правила DNS.",
			"Не удалось проверить DNS. Сохранены прежние правила.",
			"DNS без изменений. Устойчивого преимущества нет.",
			"DNS без изменений. DNS Windows не запущен. Порт 53 недоступен. Выберите «Браузер». (UDP4 PID 4321, TCP6 PID 1234)",
			"DNS без изменений. Windows запретила открыть порт 53 для DNS. Выберите «Браузер». (TCP4 bind 10013, UDP6 wsaioctl 10013)",
			"Проверка HTTPS показала ухудшение. Восстановлен прежний DNS.",
		} {
			checkEnglish(t, "automatic setup", note+" "+outcome)
		}
	}
}

// Include Windows-only diagnostics even when running tests on Linux. Scan
// literals, not comments. New user-facing messages must have a translation.
func TestEnglishCoreCoverage(t *testing.T) {
	args := strings.NewReplacer("%s", "test", "%w", "test", "%d", "3")
	for _, pattern := range []string{"../*/*.go", "../../cmd/volna/*.go"} {
		files, err := filepath.Glob(pattern)
		if err != nil || len(files) == 0 {
			t.Fatalf("reading %s: %v", pattern, err)
		}
		for _, name := range files {
			if strings.HasSuffix(name, "_test.go") || filepath.Base(name) == "english.go" {
				continue
			}
			src, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			fs := token.NewFileSet()
			var scan scanner.Scanner
			scan.Init(fs.AddFile(name, -1, len(src)), src, nil, 0)
			for {
				pos, kind, literal := scan.Scan()
				if kind == token.EOF {
					break
				}
				if kind != token.STRING {
					continue
				}
				s, err := strconv.Unquote(literal)
				if err != nil {
					t.Fatal(err)
				}
				if strings.IndexFunc(s, func(r rune) bool { return unicode.Is(unicode.Cyrillic, r) }) < 0 {
					continue
				}
				// These are case-folded detection markers in remote HTML.
				if filepath.Base(name) == "page.go" && strings.ToLower(s) == s {
					continue
				}
				switch s {
				case "Загрузка zapret2 ":
					s += bundle.Version + " с GitHub (9,5 МиБ)"
				case " с GitHub (9,5 МиБ)":
					s = "Загрузка zapret2 " + bundle.Version + s
				}
				checkEnglish(t, fs.Position(pos).String(), args.Replace(s))
			}
		}
	}
}
