package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// The helper route never enters elevated setup, including when the Windows
// test runner itself is elevated. Exercise real redirected handles without
// replacing the parent's standard streams or starting a network check.
func TestWindowsHelperPipes(t *testing.T) {
	if os.Getenv("VOLNA_HELPER_PIPE_TEST") == "child" {
		os.Args = []string{os.Args[0], "--ai-window"}
		main()
		os.Exit(0)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"pipes", "non-pipe input"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, exe, "-test.run=^TestWindowsHelperPipes$")
			cmd.Env = append(os.Environ(), "VOLNA_HELPER_PIPE_TEST=child", "VOLNA_LANGUAGE=en")
			var out, diag bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &diag
			if mode == "pipes" {
				cmd.Stdin = strings.NewReader("{\"action\":\"quit\"}\r\n")
			} // A nil Stdin connects to NUL, a character device.
			err := cmd.Run()
			if mode == "pipes" {
				if err != nil || strings.TrimSpace(out.String()) != `{"quit":true}` || diag.Len() != 0 {
					t.Fatalf("helper quit failed: %v, %q, %q", err, out.String(), diag.String())
				}
			} else if err == nil || out.Len() != 0 || strings.TrimSpace(diag.String()) != "Open Volna using Volna.exe." {
				t.Fatalf("non-pipe launch: %v, %q, %q", err, out.String(), diag.String())
			}
		})
	}
}

func TestWindowsReadOnlyPreflight(t *testing.T) {
	// Only read the process snapshot. A developer might already have an
	// engine running, which must be left alone and reported as a conflict.
	if err := checkConflict(); err != nil && !strings.Contains(err.Error(), "другая копия zapret") {
		t.Fatal(err)
	}
}

func TestWindowsUserDirectory(t *testing.T) {
	// No platform callbacks are supplied. Standard mode must never enter
	// Windows DNS cleanup, acquire the global lock or touch Program Files.
	t.Setenv("APPDATA", "")
	host := systemHost{}
	if err := host.serve(strings.NewReader(""), io.Discard, false); err == nil {
		t.Fatal("started without a user config directory")
	}
	t.Setenv("APPDATA", t.TempDir())
	var out bytes.Buffer
	err := host.serve(strings.NewReader("{\"action\":\"state\"}\r\n{\"action\":\"quit\"}\r\n"), &out, false)
	if err != nil || !strings.Contains(out.String(), `"supported":false`) || !strings.HasSuffix(out.String(), "{\"quit\":true}\n") {
		t.Fatalf("user session failed: %v, %q", err, out.String())
	}
}
