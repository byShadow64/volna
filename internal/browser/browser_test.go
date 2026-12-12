package browser

import (
	"slices"
	"strings"
	"testing"
)

const pac = "http://127.0.0.1:51312/volna.pac"

func TestBrowserArgs(t *testing.T) {
	for _, tt := range []struct {
		services []string
		want     []string
	}{
		{[]string{"youtube"}, []string{"https://www.youtube.com/"}},
		{[]string{"discord"}, []string{"https://discord.com/app"}},
		{[]string{"discord", "youtube"}, []string{"https://discord.com/app", "https://www.youtube.com/"}},
	} {
		got, err := browserArgs(pac, tt.services)
		if err != nil {
			t.Fatal(err)
		}
		for _, flag := range []string{"--proxy-pac-url=" + pac, "--disable-quic", "--no-first-run", "--new-window"} {
			if !slices.Contains(got, flag) {
				t.Errorf("missing %s", flag)
			}
		}
		var urls []string
		for _, arg := range got {
			if !strings.HasPrefix(arg, "--") {
				urls = append(urls, arg)
			}
		}
		if !slices.Equal(urls, tt.want) {
			t.Errorf("got %v, want %v", urls, tt.want)
		}
	}
}

func TestRejectInvalidInputs(t *testing.T) {
	for _, raw := range []string{
		"https://127.0.0.1:123/volna.pac",
		"http://localhost:123/volna.pac",
		"http://127.0.0.1:123@other.example/volna.pac",
		"http://127.0.0.1:65536/volna.pac",
		"http://127.0.0.1:/volna.pac",
		"http://127.0.0.1:0/volna.pac",
		"http://127.0.0.1:0123/volna.pac",
		"http://127.0.0.1:123/%76olna.pac",
		pac + "?x=1",
		pac + " --bad",
		pac + "\x00",
	} {
		if _, err := browserArgs(raw, []string{"youtube"}); err == nil {
			t.Errorf("accepted PAC %q", raw)
		}
	}
	for _, services := range [][]string{nil, {"unknown"}, {"--foo"}, {"youtube", "youtube"}, {"discord", "discord", "youtube"}} {
		if _, err := browserArgs(pac, services); err == nil {
			t.Errorf("accepted services %v", services)
		}
	}
}

func TestLocalPanelPath(t *testing.T) {
	token := strings.Repeat("12ab", 16)
	raw := "http://127.0.0.1:65535/#" + token
	if !validPanelURL(raw) {
		t.Fatal("panel path not recognized")
	}
	for _, bad := range []string{pac, raw + "1", raw[:len(raw)-1], raw[:len(raw)-1] + "Z", "file:///#" + token, raw + " --other"} {
		if validPanelURL(bad) {
			t.Errorf("accepted %q", bad)
		}
	}
}
