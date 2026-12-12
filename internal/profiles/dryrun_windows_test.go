package profiles

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/byShadow64/volna/internal/bundle"
)

// Dry-run parses every argument but never starts packet interception.
func TestWindowsEngine(t *testing.T) {
	dir := os.Getenv("VOLNA_WINDOWS_ENGINE")
	if dir == "" {
		t.Skip("set VOLNA_WINDOWS_ENGINE to the verified winws2 directory")
	}
	if err := bundle.Verify(dir); err != nil {
		t.Fatal(err)
	}
	selections(t, SmartSystem, func(t *testing.T, s Selection) {
		args, err := s.Args()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(filepath.Join(dir, "winws2.exe"), append([]string{"--dry-run"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	})
}
