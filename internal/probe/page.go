package probe

import (
	"bytes"
	"strings"

	"golang.org/x/net/html"
)

// A successful HTTPS exchange can still lead to an interstitial. Look only
// for explicit notices in visible text within the bounded response prefix.
// The legitimate pages can vary by locale, template and experiment.
func checkPage(prefix []byte, mediaType string) issue {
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
	// A generic "Access denied" heading can precede a precise reason.
	if denied := checkAccess(text, strings.Join(strings.Fields(strings.ToLower(title.String())), " ")); denied.code != "" {
		return denied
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
	if !markup && mediaType == "text/html" {
		return issue{"content", "Неожиданный формат страницы"}
	}
	return issue{}
}

func checkAccess(text, title string) issue {
	text = strings.ReplaceAll(text, "’", "'")
	for _, notice := range []string{
		"verify you are human", "verify you are a human", "verify that you are human",
		"checking your browser", "complete the captcha", "confirm you are not a robot",
		"sign in to confirm you're not a bot", "sign in to confirm you are not a bot",
		"подтвердите, что вы человек", "подтвердите, что вы не робот", "пройдите проверку captcha",
	} {
		if strings.Contains(text, notice) {
			return challenge
		}
	}
	switch strings.TrimRight(title, ".…") {
	case "just a moment", "captcha", "security verification", "проверка безопасности":
		return challenge
	case "unsupported country", "unsupported region":
		return region
	}
	text = strings.ReplaceAll(text, "isn't", "is not")
	text = strings.ReplaceAll(text, "not currently", "not")
	if regionCode(text) || text == "unsupported country" || text == "unsupported region" {
		return region
	}
	for _, notice := range []string{
		"not available in your country", "not available in your region", "not available in your location",
		"unavailable in your country", "unavailable in your region", "unavailable in your location",
		"not supported in your country", "not supported in your region", "not supported in your location",
		"your country is not supported", "your region is not supported", "user location is not supported",
		"country, region, or territory not supported", "unsupported country, region, or territory", "unsupported country or region",
		"недоступен в вашей стране", "недоступен в вашем регионе", "недоступна в вашей стране", "недоступна в вашем регионе",
		"недоступно в вашей стране", "недоступно в вашем регионе", "ваш регион не поддерживается", "ваша страна не поддерживается",
		"не поддерживается в вашей стране", "не поддерживается в вашем регионе",
	} {
		if strings.Contains(text, notice) {
			return region
		}
	}
	// A sign-in button on a public page is normal. Require a dedicated
	// login title or an explicit prompt to continue.
	for _, notice := range []string{"sign in to continue", "log in to continue", "войдите, чтобы продолжить", "чтобы продолжить, войдите"} {
		if strings.Contains(text, notice) {
			return login
		}
	}
	for _, part := range strings.FieldsFunc(title, func(r rune) bool { return strings.ContainsRune("|—–-", r) }) {
		switch strings.TrimSpace(part) {
		case "sign in", "log in", "login", "sign in to claude", "log in to claude",
			"sign in to chatgpt", "log in to chatgpt", "sign in to gemini", "sign in to google ai studio",
			"sign in to perplexity", "log in to perplexity", "вход", "войти":
			return login
		}
	}
	return issue{}
}
