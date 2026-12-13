package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/bundle"
	"github.com/byShadow64/volna/internal/runner"
)

func TestOfflineArchiveBesideDesktopApp(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Папка Волны")
	exe := filepath.Join(root, "app", "Volna.Core.exe")
	if path := offlineArchive(exe); path != filepath.Join(root, "zapret2-"+bundle.Version+".zip") {
		t.Fatal(path)
	}
}

// Use the current test executable as a subprocess to exercise main, including
// startup, pipe redirection and process termination. No network probes run.
func TestCoreProcess(t *testing.T) {
	if runtime.GOOS == "windows" && runner.IsAdmin() {
		t.Skip("avoid administrative installation and NRPT maintenance in a unit test")
	}
	if os.Getenv("VOLNA_TEST_CHILD") == "yes" {
		os.Args = os.Args[:1] // strip the test harness flag
		if os.Getenv("VOLNA_TEST_BAD_MODE") == "yes" {
			os.Args = append(os.Args, "--ai-windw")
		}
		main()
		os.Exit(0)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, finish := range []string{"eof", "quit", "invalid-mode"} {
		t.Run(finish, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", root)
			t.Setenv("APPDATA", root)
			t.Setenv("VOLNA_TEST_CHILD", "yes")
			if finish == "invalid-mode" {
				t.Setenv("VOLNA_TEST_BAD_MODE", "yes")
				t.Setenv("VOLNA_LANGUAGE", "en")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, exe, "-test.run=^TestCoreProcess$")
			in := `{"action":"state"}` + "\r\n" + `{"action":"start","profile":"local","services":["discord","ai","youtube"]}` + "\r\n"
			if finish == "quit" {
				in += `{"action":"quit"}` + "\r\n" + `{"action":"state"}` + "\r\n"
			}
			var out, diagnostics bytes.Buffer
			cmd.Stdin = strings.NewReader(in)
			cmd.Stdout = &out
			cmd.Stderr = &diagnostics
			err := cmd.Run()
			if finish == "invalid-mode" {
				if err == nil || out.Len() != 0 || strings.TrimSpace(diagnostics.String()) != "invalid" {
					t.Fatalf("unknown helper entered normal core: %v %q %q", err, out.String(), diagnostics.String())
				}
				return
			}
			if err != nil {
				t.Fatalf("core did not shut down: %v, stderr %s", err, diagnostics.String())
			}
			lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
			if finish == "quit" {
				if len(lines) != 3 || lines[2] != `{"quit":true}` {
					t.Fatalf("missing final quit: %q", lines)
				}
				lines = lines[:2]
			}
			if len(lines) != 2 {
				t.Fatalf("unexpected stdout %q", lines)
			}
			for _, line := range lines {
				var reply struct {
					State *struct {
						Version   string `json:"version"`
						Supported bool   `json:"supported"`
					} `json:"state"`
					Error string `json:"error"`
				}
				if json.Unmarshal([]byte(line), &reply) != nil || reply.State == nil || reply.State.Version != version || reply.State.Supported || reply.Error != "" {
					t.Fatalf("unexpected response %q", line)
				}
			}
		})
	}
}
