package browser

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"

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

func openServices(args []string) error {
	if !unelevated(windows.GetCurrentProcessToken()) {
		return errors.New("Для отдельного окна перезапустите Волну без прав администратора")
	}
	return openInstalled(args, windows.KnownFolderPath, launch)
}

func openInstalled(args []string, folder func(*windows.KNOWNFOLDERID, uint32) (string, error), start func(string, ...string) bool) error {
	local, err := folder(windows.FOLDERID_LocalAppData, 0)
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
			root, err := folder(id, 0)
			if err != nil {
				continue
			}
			exe := filepath.Join(root, b.path)
			if !plainDirectory(filepath.Dir(exe), false) {
				continue
			}
			if info, err := os.Lstat(exe); err != nil || !info.Mode().IsRegular() {
				continue
			}
			profile := filepath.Join(local, "Volna", "Browser", b.folder)
			if !plainDirectory(profile, true) {
				return errors.New("Не удалось создать отдельный профиль браузера")
			}
			if start(exe, append([]string{"--user-data-dir=" + profile}, args...)...) {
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
