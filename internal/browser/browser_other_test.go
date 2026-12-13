//go:build !windows

package browser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManualBrowserFallback(t *testing.T) {
	for _, launch := range []func(string) error{
		OpenWindow,
		func(raw string) error { return OpenServices(raw, []string{"site:example.org"}) },
	} {
		if err := launch(pac); err == nil || !strings.Contains(err.Error(), "вручную") {
			t.Fatal("expected manual configuration on unsupported platform", err)
		}
		if err := launch(pac + "?invalid"); err == nil || strings.Contains(err.Error(), "вручную") {
			t.Fatal("invalid PAC reached the launcher", err)
		}
	}
}

func TestRefuseUnwritableProfileParent(t *testing.T) {
	if os.Geteuid() == 0 {
		return // root can still create directories under a read-only parent.
	}
	parent := t.TempDir()
	if err := os.Chmod(parent, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(parent, 0700) })
	if plainDirectory(filepath.Join(parent, "Volna", "Browser"), true) {
		t.Fatal("accepted unwritable browser profile")
	}
}
