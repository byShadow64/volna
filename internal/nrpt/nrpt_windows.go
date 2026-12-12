package nrpt

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

// Cleanup removes only stale Volna rules, never those of an active guard.
func Cleanup() error { return cleanup(command) }

func command(list string) (*exec.Cmd, error) {
	const load = `Import-Module ($PSHOME + '\Modules\DnsClient\DnsClient.psd1') -ErrorAction Stop`
	return powerShell(list, load+"\n"+guardScript)
}

func powerShell(list, script string) (*exec.Cmd, error) {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, errGuard
	}
	home := filepath.Join(dir, "WindowsPowerShell", "v1.0")
	cmd := exec.Command(filepath.Join(home, "powershell.exe"), "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Dir = home
	cmd.Env = append(os.Environ(), "PSModulePath="+filepath.Join(home, "Modules"), "VOLNA_NRPT_DOMAINS="+list)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd, nil
}
