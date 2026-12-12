package probe

import (
	"bytes"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

var (
	login     = issue{"login", "Требуется вход в аккаунт"}
	challenge = issue{"challenge", "Требуется проверка в браузере"}
)

// Inspect the redirect locally. Never follow it or include its query in a report.
func loginRedirect(origin *url.URL, resp *http.Response) bool {
	switch resp.StatusCode {
	case 301, 302, 303, 307, 308:
	default:
		return false
	}
	to, err := origin.Parse(resp.Header.Get("Location"))
	if err != nil || to.Scheme != "https" || to.User != nil || (to.Port() != "" && to.Port() != "443") {
		return false
	}
	host := strings.ToLower(to.Hostname())
	if host != origin.Hostname() && !(origin.Hostname() == "chatgpt.com" && host == "auth.openai.com") {
		return false
	}
	switch strings.Trim(strings.ToLower(to.Path), "/") {
	case "login", "log-in", "signin", "sign-in", "auth/login", "auth/signin", "u/login":
		return true
	}
	return false
}

// A successful HTTPS exchange can still lead to an interstitial. Look only
// for explicit notices in visible text within the bounded response prefix.
// The legitimate pages can vary by locale, template and experiment.
func checkPage(prefix []byte, ai bool) issue {
	z := html.NewTokenizer(bytes.NewReader(prefix))
	var visible, title strings.Builder
	var markup, hidden, inTitle bool
	for kind := z.Next(); kind != html.ErrorToken; kind = z.Next() {
		switch kind {
		case html.DoctypeToken:
			markup = markup || bytes.EqualFold(bytes.TrimSpace(z.Text()), []byte("html"))
		case html.StartTagToken, html.SelfClosingTagToken:
			markup = true
			name, _ := z.TagName()
			hidden = string(name) == "script" || string(name) == "style"
			inTitle = string(name) == "title"
		case html.EndTagToken:
			hidden, inTitle = false, false
		case html.TextToken:
			if !hidden {
				value := z.Text()
				if inTitle {
					title.Write(value)
				}
				visible.Write(value)
				visible.WriteByte(' ')
			}
		}
	}
	text := strings.Join(strings.Fields(strings.ToLower(visible.String())), " ")
	text = strings.ReplaceAll(text, "ё", "е")
	for _, notice := range []string{
		"captive portal", "network login", "network authentication required",
		"sign in to the network", "sign in to wi-fi", "wi-fi login", "wifi login",
		"вход в сеть", "авторизация в сети", "подключитесь к сети wi-fi",
	} {
		if strings.Contains(text, notice) {
			return issue{"portal", "Возможно, требуется вход в сеть"}
		}
	}
	for _, notice := range []string{
		"access denied", "access blocked", "request blocked", "website blocked",
		"site is blocked", "page has been blocked", "blocked by policy", "403 forbidden", "доступ ограничен", "доступ запрещен",
		"доступ к сайту ограничен", "доступ к ресурсу ограничен",
		"сайт заблокирован", "ресурс заблокирован",
	} {
		if strings.Contains(text, notice) {
			return issue{"blocked", "Возможно, доступ к сайту ограничен"}
		}
	}
	if !markup {
		return issue{"content", "Неожиданный формат страницы"}
	}
	if ai {
		return checkAccess(text, strings.Join(strings.Fields(strings.ToLower(title.String())), " "))
	}
	return issue{}
}

func checkAccess(text, title string) issue {
	for _, notice := range []string{
		"verify you are human", "verify you are a human", "verify that you are human",
		"checking your browser", "подтвердите, что вы человек", "подтвердите, что вы не робот",
	} {
		if strings.Contains(text, notice) {
			return challenge
		}
	}
	if strings.TrimRight(title, ".…") == "just a moment" {
		return challenge
	}
	for _, notice := range []string{
		"not available in your country", "not available in your region", "unsupported country",
		"недоступен в вашей стране", "недоступен в вашем регионе",
	} {
		if strings.Contains(text, notice) {
			return issue{"blocked", "Возможно, доступ к сайту ограничен"}
		}
	}
	// A sign-in button on a public page is normal. Require a dedicated
	// login title or an explicit prompt to continue.
	for _, notice := range []string{"sign in to continue", "log in to continue", "войдите, чтобы продолжить"} {
		if strings.Contains(text, notice) {
			return login
		}
	}
	for _, part := range strings.FieldsFunc(title, func(r rune) bool { return strings.ContainsRune("|—–-", r) }) {
		switch strings.TrimSpace(part) {
		case "sign in", "log in", "login", "sign in to claude", "log in to claude",
			"sign in to chatgpt", "log in to chatgpt", "вход", "войти":
			return login
		}
	}
	return issue{}
}
