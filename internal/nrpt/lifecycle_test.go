package nrpt

import (
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Run this test binary in place of PowerShell. No privileges or DNS policy
// changes are needed to exercise partial startup and loss of the guard.
func TestGuardHelper(t *testing.T) {
	switch os.Getenv("VOLNA_TEST_GUARD_ACTION") {
	case "ready":
		fmt.Println("VOLNA_READY")
		io.Copy(io.Discard, os.Stdin)
		os.Exit(4)
	case "failed":
		os.Exit(4)
	case "unresponsive":
		time.Sleep(time.Minute)
	case "silent":
		os.Exit(0)
	}
}

func guardHelper(action string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^TestGuardHelper$")
	cmd.Env = append(os.Environ(), "VOLNA_TEST_GUARD_ACTION="+action, "GORACE=atexit_sleep_ms=0")
	return cmd
}

func TestGuardCleanupAfterFailedStartup(t *testing.T) {
	for _, fail := range []bool{false, true} {
		calls := 0
		stop, err := apply("example.org", primary, func(list string) (*exec.Cmd, error) {
			calls++
			if list != "" {
				return guardHelper("failed"), nil
			}
			if fail {
				return nil, errTimeout
			}
			return guardHelper("silent"), nil
		})
		if stop != nil || !errors.Is(err, errGuard) || calls != 2 || IsCleanupError(err) != fail || strings.Count(err.Error(), errCleanup.Error()) > 1 {
			t.Fatalf("cleanup failed %v, guard calls %d, error %v", fail, calls, err)
		}
	}
}

func TestGuardRollbackAfterLostHelper(t *testing.T) {
	calls := 0
	stop, err := apply("example.org", primary, func(list string) (*exec.Cmd, error) {
		if list != "" {
			return guardHelper("ready"), nil
		}
		calls++
		if calls == 1 {
			return nil, errTimeout
		}
		return guardHelper("silent"), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := stop(); !IsCleanupError(err) {
		t.Fatal(err)
	}
	for range 2 {
		if err := stop(); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
}

func TestGuardPreparationFailures(t *testing.T) {
	var domains []string
	for i := range 160 {
		domains = append(domains, fmt.Sprintf("%d.%s.test", i, strings.Repeat("x", 50)))
	}
	if stop, err := Apply(domains, primary); err == nil || stop != nil {
		t.Fatal("accepted oversized domain list")
	}
	if stop, err := Apply([]string{"example.org"}, netip.AddrPort{}); !errors.Is(err, errGuard) || stop != nil {
		t.Fatal(err)
	}
	if _, err := apply("example.org", primary, func(string) (*exec.Cmd, error) { return nil, errTimeout }); !errors.Is(err, errTimeout) {
		t.Fatal(err)
	}
	badInput, badOutput := guardHelper("silent"), guardHelper("silent")
	badInput.Stdin = strings.NewReader("")
	badOutput.Stdout = io.Discard
	for _, cmd := range []*exec.Cmd{badInput, badOutput, exec.Command(filepath.Join(t.TempDir(), "missing")), guardHelper("silent")} {
		if stop, err := run(cmd, true); stop != nil || !errors.Is(err, errGuard) {
			t.Fatal(err)
		}
	}
}

func TestGuardTimeouts(t *testing.T) {
	for _, install := range []bool{false, true} {
		stop, err := runWithTimeouts(guardHelper("unresponsive"), install, 50*time.Millisecond, 50*time.Millisecond)
		if stop != nil || !errors.Is(err, errTimeout) {
			t.Fatal(install, err)
		}
	}
}
