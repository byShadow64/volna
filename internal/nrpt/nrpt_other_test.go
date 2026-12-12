//go:build !windows

package nrpt

import (
	"os"
	"os/exec"
)

func powerShell(list, script string) (*exec.Cmd, error) {
	cmd := exec.Command("pwsh", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "VOLNA_NRPT_DOMAINS="+list)
	return cmd, nil
}
