package browser

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsBrowserRejectsUnsafeLaunch(t *testing.T) {
	if unelevated(0) {
		t.Fatal("invalid token treated as standard user")
	}
	if OpenWindow("invalid") == nil || OpenServices(pac, nil) == nil {
		t.Fatal("invalid launch parameters accepted")
	}
	if launch(filepath.Join(t.TempDir(), "missing.exe")) {
		t.Fatal("missing executable started")
	}
}

// All folders and executables are synthetic. Record launch arguments instead
// of opening a browser, even when running under a standard Windows account.
func TestWindowsBrowserDiscovery(t *testing.T) {
	const edge = `Microsoft\Edge\Application\msedge.exe`
	const chrome = `Google\Chrome\Application\chrome.exe`
	for _, tc := range []struct {
		name, browser, wantErr string
	}{
		{"missing-data", "", "данных пользователя"},
		{"missing-folders", "", "не найдены"},
		{"missing-exe", "", "не найдены"},
		{"directory-exe", "", "не найдены"},
		{"profile-file", "", "создать"},
		{"launch-failed", "Edge", "открыть"},
		{"edge-first", "Edge", ""},
		{"chrome-fallback", "Chrome", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			local, x86, x64 := filepath.Join(root, "Local Data"), filepath.Join(root, "Program Files (x86)"), filepath.Join(root, "Program Files")
			folders := map[*windows.KNOWNFOLDERID]string{
				windows.FOLDERID_LocalAppData:    local,
				windows.FOLDERID_ProgramFiles:    x64,
				windows.FOLDERID_ProgramFilesX86: x86,
			}
			lookup := func(id *windows.KNOWNFOLDERID, flags uint32) (string, error) {
				path := folders[id]
				if path == "" || flags != 0 {
					t.Fatal("unexpected folder lookup")
				}
				if tc.name == "missing-data" || tc.name == "missing-folders" && path != local {
					return "", os.ErrNotExist
				}
				return path, nil
			}
			edgePath, chromePath := filepath.Join(x86, edge), filepath.Join(x64, chrome)
			install := func(path string) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			switch tc.name {
			case "missing-exe":
				if err := os.MkdirAll(filepath.Dir(edgePath), 0700); err != nil {
					t.Fatal(err)
				}
			case "directory-exe":
				if err := os.MkdirAll(edgePath, 0700); err != nil {
					t.Fatal(err)
				}
			case "profile-file":
				install(edgePath)
				install(filepath.Join(local, "Volna", "Browser", "Edge"))
			case "edge-first", "launch-failed":
				install(edgePath)
				install(chromePath)
			case "chrome-fallback":
				install(chromePath)
			}
			args, err := browserArgs(pac, []string{"discord"})
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			err = openInstalled(args, lookup, func(exe string, actual ...string) bool {
				calls++
				want := edgePath
				if tc.browser == "Chrome" {
					want = chromePath
				}
				profile := filepath.Join(local, "Volna", "Browser", tc.browser)
				if tc.browser == "" || exe != want || !plainDirectory(profile, false) || !slices.Equal(actual, append([]string{"--user-data-dir=" + profile}, args...)) {
					t.Fatal("unexpected executable or profile", exe, actual)
				}
				return tc.name != "launch-failed"
			})
			if (err == nil) != (tc.wantErr == "") || err != nil && !strings.Contains(err.Error(), tc.wantErr) || calls > 1 || (calls == 1) != (tc.browser != "") {
				t.Fatal(err, calls)
			}
		})
	}
}
