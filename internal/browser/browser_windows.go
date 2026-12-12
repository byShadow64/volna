package browser

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"

	"golang.org/x/sys/windows"
)

// Treat an unreadable token as elevated. Token.IsElevated alone returns false
// on query failure, which would let us launch a browser at unknown privilege.
func unelevated(token windows.Token) bool {
	var buf [4]byte
	var n uint32
	err := windows.GetTokenInformation(token, windows.TokenElevation, &buf[0], 4, &n)
	return err == nil && n == 4 && buf == [4]byte{}
}

func normalDesktop() bool {
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(windows.GetShellWindow(), &pid); err != nil || pid == 0 {
		return false
	}
	proc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(proc)
	var token windows.Token
	if windows.OpenProcessToken(proc, windows.TOKEN_QUERY, &token) != nil {
		return false
	}
	defer token.Close()
	return unelevated(token)
}

func openPanel(localURL string) error {
	manual := errors.New("Откройте адрес панели вручную в обычном браузере")
	if !unelevated(windows.GetCurrentProcessToken()) {
		// Delegate to the existing non-elevated desktop. Never directly invoke
		// a user-defined HTTP handler with administrator privileges.
		win, err := windows.GetSystemWindowsDirectory()
		if err != nil || !normalDesktop() || !launch(filepath.Join(win, "explorer.exe"), localURL) {
			return manual
		}
		return nil
	}

	// Some default browser handlers use a COM shell extension.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE)
	if err != nil && err != syscall.Errno(windows.S_FALSE) {
		return manual
	}
	defer windows.CoUninitialize()
	target, err := windows.UTF16PtrFromString(localURL)
	if err != nil || windows.ShellExecute(0, nil, target, nil, nil, windows.SW_SHOWNORMAL) != nil {
		return manual
	}
	return nil
}

func openServices(args []string) error {
	if !unelevated(windows.GetCurrentProcessToken()) {
		return errors.New("Для отдельного окна перезапустите Волну без прав администратора")
	}
	local, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return errors.New("Не удалось найти папку данных пользователя")
	}
	// Reuse a single dedicated profile per browser. Close Volna's browser
	// windows before relaunching with another PAC port, since Chromium uses
	// the command-line options of the first process for each profile.
	for _, b := range []struct{ folder, path string }{
		{"Edge", `Microsoft\Edge\Application\msedge.exe`},
		{"Chrome", `Google\Chrome\Application\chrome.exe`},
	} {
		for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_ProgramFiles, windows.FOLDERID_ProgramFilesX86} {
			root, err := windows.KnownFolderPath(id, 0)
			if err != nil {
				continue
			}
			exe := filepath.Join(root, b.path)
			if info, err := os.Stat(exe); err != nil || !info.Mode().IsRegular() {
				continue
			}
			profile := filepath.Join(local, "Volna", "Browser", b.folder)
			if os.MkdirAll(profile, 0700) != nil {
				return errors.New("Не удалось создать отдельный профиль браузера")
			}
			if launch(exe, append([]string{"--user-data-dir=" + profile}, args...)...) {
				return nil
			}
			return errors.New("Не удалось открыть отдельное окно браузера")
		}
	}
	return errors.New("Edge или Chrome не найдены в Program Files. Настройте PAC вручную")
}

func launch(exe string, args ...string) bool {
	cmd := exec.Command(exe, args...)
	cmd.Dir = filepath.Dir(exe)
	if err := cmd.Start(); err != nil {
		return false
	}
	// The browser and its windows are owned by the user.
	_ = cmd.Process.Release()
	return true
}
