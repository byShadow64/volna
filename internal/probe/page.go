package probe

import (
	"bytes"
	"strings"

	"golang.org/x/net/html"
)

// A successful HTTPS exchange can still lead to an interstitial. Look only
// for explicit notices in visible text within the bounded response prefix.
// The legitimate pages can vary by locale, template and experiment.
func checkPage(prefix []byte) issue {
	z := html.NewTokenizer(bytes.NewReader(prefix))
	var visible strings.Builder
	var markup, hidden bool
	for kind := z.Next(); kind != html.ErrorToken; kind = z.Next() {
		switch kind {
		case html.DoctypeToken:
			markup = markup || bytes.EqualFold(bytes.TrimSpace(z.Text()), []byte("html"))
		case html.StartTagToken, html.SelfClosingTagToken:
			markup = true
			name, _ := z.TagName()
			hidden = string(name) == "script" || string(name) == "style"
		case html.EndTagToken:
			hidden = false
		case html.TextToken:
			if !hidden {
				visible.Write(z.Text())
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
	return issue{}
}
