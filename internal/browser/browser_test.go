package browser

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestPlainBrowserDirectories(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "Volna", "Browser", "Edge")
	if plainDirectory(path, false) || !plainDirectory(path, true) || !plainDirectory(path, false) {
		t.Fatal("expected to create and reuse only the dedicated profile")
	}
	if plainDirectory("relative", true) || plainDirectory(path+string(filepath.Separator)+"..", true) {
		t.Fatal("accepted a noncanonical browser folder")
	}
	other := t.TempDir()
	link := filepath.Join(root, "alias")
	if err := os.Symlink(other, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("symlink creation unavailable", err)
		}
		t.Fatal(err)
	}
	if plainDirectory(link, false) || plainDirectory(link, true) || plainDirectory(filepath.Join(link, "Chrome"), true) {
		t.Fatal("followed a directory link")
	}
	if entries, err := os.ReadDir(other); err != nil || len(entries) != 0 {
		t.Fatal("modified an unrelated profile", entries, err)
	}
}

const pac = "http://127.0.0.1:51312/volna.pac"

func TestBrowserArgs(t *testing.T) {
	for _, tt := range []struct {
		services []string
		want     []string
	}{
		{[]string{"youtube"}, []string{"https://www.youtube.com/"}},
		{[]string{"telegram", "claude", "site:example.org"}, []string{"https://web.telegram.org/", "https://claude.ai/", "https://example.org/"}},
		{[]string{"discord"}, []string{"https://discord.com/app"}},
		{[]string{"ai"}, []string{"https://chatgpt.com/"}},
		{[]string{"ai", "discord", "youtube"}, []string{"https://chatgpt.com/", "https://discord.com/app", "https://www.youtube.com/"}},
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
	for _, services := range [][]string{nil, {"unknown"}, {"--foo"}, {"site:example.org/--new"}, {"site:localhost"}, {"ai", "chatgpt"}, {"youtube", "youtube"}, {"discord", "discord", "youtube"},
		{"ai", "discord", "ai"}, {"youtube", "ai", "other"}, {"ai", "ai"}, {"ai", "discord", "youtube", "ai"}} {
		if _, err := browserArgs(pac, services); err == nil {
			t.Errorf("accepted services %v", services)
		}
	}
}

func TestBlankWindowDoesNotOpenServiceTabs(t *testing.T) {
	args, err := windowArgs(pac, "about:blank")
	if err != nil || !slices.Contains(args, "--proxy-pac-url="+pac) || args[len(args)-1] != "about:blank" {
		t.Fatal(args, err)
	}
	for _, arg := range args[:len(args)-1] {
		if !strings.HasPrefix(arg, "--") {
			t.Fatalf("unexpected tab %q", arg)
		}
	}
	for _, tab := range []string{"", "--new-window", "http://example.org/", "file:///example"} {
		if args, err := windowArgs(pac, tab); err == nil || args != nil {
			t.Fatal("invalid destination", args, err)
		}
	}
}
