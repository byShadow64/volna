package runner

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

const sentinel = `тест "&" путь с пробелами\`

// A copy of the test binary stands in for winws2. No driver or elevation needed.
func TestEngineHelper(t *testing.T) {
	if filepath.Base(os.Args[0]) != "winws2.exe" {
		t.Skip("helper only")
	}
	if os.Args[len(os.Args)-1] == "clean-exit" {
		os.Exit(0)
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

func helperDir(t *testing.T) string {
	t.Helper()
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
	return dir
}

func checkWindowsStart(t *testing.T, wantAttempts int) {
	dir := helperDir(t)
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
	err := WithInitRetry(t.Context(), func() error {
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

func TestWindowsPrivilegeCheck(t *testing.T) {
	administrators, err := windows.StringToSid("S-1-5-32-544")
	if err != nil {
		t.Fatal(err)
	}
	member, err := windows.Token(0).IsMember(administrators)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := IsAdmin(), member && windows.GetCurrentProcessToken().IsElevated(); got != want {
		t.Fatalf("administrator status %t, want %t", got, want)
	}
}

func TestWindowsLaunchDiagnostics(t *testing.T) {
	const secret = "PRIVATE-ARGUMENT"
	for _, input := range []struct {
		dir  string
		args []string
	}{
		{t.TempDir() + "\x00" + secret, nil},
		{t.TempDir(), []string{"invalid\x00" + secret}},
	} {
		c, err := launch(input.dir, input.args)
		if c != nil || err == nil || strings.Contains(err.Error(), secret) {
			t.Fatalf("invalid input accepted or exposed: %v", err)
		}
	}
	for _, tc := range []struct {
		err  error
		want string
	}{
		{errors.New(secret), "task"},
		{&os.PathError{Path: secret, Err: windows.ERROR_ACCESS_DENIED}, "task (код Windows 5)"},
	} {
		if got := windowsError("task", tc.err).Error(); got != tc.want {
			t.Fatalf("diagnostic %q, want %q", got, tc.want)
		}
	}
}

func TestWindowsWaitWithoutQueryAccess(t *testing.T) {
	// Use a real child with only SYNCHRONIZE on the duplicate. Windows
	// permits the wait but GetExitCodeProcess requires process query access.
	c, err := launch(helperDir(t), []string{"-test.run=^TestEngineHelper$", "--", "clean-exit"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.closeJob()
	child := c.(winChild)
	defer windows.CloseHandle(child.process)
	self := windows.CurrentProcess()
	var restricted windows.Handle
	if err := windows.DuplicateHandle(self, child.process, self, &restricted, windows.SYNCHRONIZE, false, 0); err != nil {
		t.Fatal(err)
	}
	if status, err := windows.WaitForSingleObject(child.process, 10000); err != nil || status != windows.WAIT_OBJECT_0 {
		windows.CloseHandle(restricted)
		t.Fatalf("helper did not exit: %v %v", status, err)
	}
	err = (winChild{process: restricted}).wait() // owns the duplicate
	if err == nil || !strings.Contains(err.Error(), "код выхода") {
		t.Fatalf("missing process status reported as %v", err)
	}
}

func TestWindowsChildExitCodes(t *testing.T) {
	dir := helperDir(t)
	for _, arg := range []string{"clean-exit", "invalid-sentinel"} {
		c, err := launch(dir, []string{"-test.run=^TestEngineHelper$", "--", arg})
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- c.wait() }()
		select {
		case err = <-done:
			if closeErr := c.closeJob(); closeErr != nil {
				t.Fatal(closeErr)
			}
		case <-time.After(10 * time.Second):
			_ = c.closeJob()
			t.Fatal("test child did not exit")
		}
		if arg == "clean-exit" && err != nil {
			t.Fatalf("zero exit: %v", err)
		}
		if arg == "invalid-sentinel" && (err == nil || !strings.Contains(err.Error(), "23") || errors.Is(err, ErrDLLInit)) {
			t.Fatalf("unexpected handling of exit 23: %v", err)
		}
	}
}

func TestWindowsWaitDenied(t *testing.T) {
	// Give wait a valid private handle without the SYNCHRONIZE right. Its
	// deferred close owns only the restricted duplicate.
	h, err := windows.CreateEvent(nil, 1, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	self := windows.CurrentProcess()
	var restricted windows.Handle
	if err := windows.DuplicateHandle(self, h, self, &restricted, windows.EVENT_MODIFY_STATE, false, 0); err != nil {
		t.Fatal(err)
	}
	err = (winChild{process: restricted}).wait()
	if err == nil || !strings.Contains(err.Error(), "дождаться") {
		t.Fatalf("failed wait returned %v", err)
	}
}
