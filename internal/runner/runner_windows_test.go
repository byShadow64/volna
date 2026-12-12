package runner

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

const sentinel = `тест "&" путь с пробелами\`

// A copy of the test binary stands in for winws2. No driver or elevation needed.
func TestEngineHelper(t *testing.T) {
	if filepath.Base(os.Args[0]) != "winws2.exe" {
		t.Skip("helper only")
	}
	if os.Args[len(os.Args)-1] != sentinel {
		os.Exit(23)
	}
	if os.Getenv("VOLNA_TEST_PRIVATE") != "" || os.Getenv("LUA_PATH") != "" ||
		os.Getenv("HTTPS_PROXY") != "" || os.Getenv("SystemRoot") == "" || os.Getenv("PATH") == "" {
		os.Exit(26)
	}
	if _, err := os.Stat("retry"); err == nil {
		if _, err := os.Stat("failed"); os.IsNotExist(err) {
			if err := os.WriteFile("failed", nil, 0600); err != nil {
				os.Exit(25)
			}
			code := DLLInitFailed
			os.Exit(int(code))
		}
	}
	if err := os.WriteFile("ready", nil, 0600); err != nil {
		os.Exit(24)
	}
	time.Sleep(20 * time.Second)
}

func TestWindowsProcess(t *testing.T) {
	t.Run("normal", func(t *testing.T) { checkWindowsStart(t, 1) })
	t.Run("retry", func(t *testing.T) { checkWindowsStart(t, 2) })
}

func checkWindowsStart(t *testing.T, wantAttempts int) {
	src, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "Папка с пробелами")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "winws2.exe"), bin, 0700); err != nil {
		t.Fatal(err)
	}
	if wantAttempts == 2 {
		if err := os.WriteFile(filepath.Join(dir, "retry"), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("VOLNA_TEST_PRIVATE", "must-not-inherit")
	t.Setenv("LUA_PATH", "must-not-inherit")
	t.Setenv("HTTPS_PROXY", "must-not-inherit")
	var p *Process
	calls := 0
	err = WithInitRetry(t.Context(), func() error {
		calls++
		var launchErr error
		p, launchErr = Start(t.Context(), dir, []string{"-test.run=^TestEngineHelper$", "--", sentinel})
		return launchErr
	})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Stop()
	if calls != wantAttempts {
		t.Fatalf("got %d launches, want %d", calls, wantAttempts)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no marker from child, err=%v", p.Err())
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := p.Stop(); err != nil {
		t.Fatal(err)
	}
	if err := p.Err(); err != nil {
		t.Fatal(err)
	}
}
