package profiles

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/bundle"
	"github.com/byShadow64/volna/internal/runner"
)

// Dry-run parses every argument but never starts packet interception.
func TestWindowsEngine(t *testing.T) {
	dir := os.Getenv("VOLNA_WINDOWS_ENGINE")
	if dir == "" {
		t.Skip("set VOLNA_WINDOWS_ENGINE to the verified winws2 directory")
	}
	if err := bundle.Verify(dir); err != nil {
		t.Fatal(err)
	}
	check := func(t *testing.T, s Selection) {
		args, err := s.Args()
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		var out []byte
		err = runner.WithInitRetry(ctx, func() error {
			if err := bundle.Verify(dir); err != nil {
				return err
			}
			cmd := exec.CommandContext(ctx, filepath.Join(dir, "winws2.exe"), append([]string{"--dry-run"}, args...)...)
			cmd.Dir = dir
			var problem error
			out, problem = cmd.CombinedOutput()
			var exit *exec.ExitError
			if errors.As(problem, &exit) && uint32(exit.ExitCode()) == runner.DLLInitFailed {
				t.Log("Windows reported 0xc0000142 during engine initialization")
				return runner.ErrDLLInit
			}
			return problem
		})
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	selections(t, SmartSystem, check)
	t.Run("expanded", func(t *testing.T) { check(t, expandedSelection()) })
	t.Run("longest", func(t *testing.T) { check(t, longestSystemSelection()) })
	// Exercise per-provider overrides with and without a direct default.
	t.Run("mixed-ai", func(t *testing.T) {
		check(t, Selection{Profile: SmartSystem, Services: []string{"youtube", "discord", "ai"}, Routes: map[string]string{
			"youtube": "combined", "discord": "reverse", "ai": "split", "ai-claude": "combined",
			"ai-gemini": "reverse", "ai-studio": "split", "ai-perplexity": "combined",
		}})
	})
	t.Run("single-ai-override", func(t *testing.T) {
		check(t, Selection{Profile: SmartSystem, Services: []string{"ai"}, Routes: map[string]string{"ai": "direct", "ai-claude": "reverse"}})
	})
}
