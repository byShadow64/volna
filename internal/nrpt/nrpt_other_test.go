//go:build !windows

package nrpt

import (
	"os"
	"os/exec"
	"testing"
)

func powerShell(list, script string) (*exec.Cmd, error) {
	cmd := exec.Command("pwsh", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "VOLNA_NRPT_DOMAINS="+list)
	return cmd, nil
}

func TestUnsupportedPlatformLeavesDNSUntouched(t *testing.T) {
	if rollback, err := Apply([]string{"example.org"}, primary); err == nil || rollback != nil || IsCleanupError(err) {
		t.Fatal(err)
	}
	if err := Cleanup(); err != nil {
		t.Fatal(err)
	}
}
