package main

import (
	"bytes"
	"errors"
	"flag"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/byShadow64/volna/internal/bundle"
)

func TestExplicitArchiveDoesNotFallBackToNetwork(t *testing.T) {
	for _, args := range [][]string{
		{"-archive=", "engine"}, {"-archive", "", "engine"}, {"-archive", "  ", "engine"},
		{"-archive", "a.zip", "-archive", "b.zip", "engine"}, {"-archive", "a.zip"},
		{"-archive", "a.zip", ""}, {"", "engine"},
	} {
		if _, _, err := parse(args, io.Discard); err == nil {
			t.Fatalf("accepted invalid request %q", args)
		}
	}
	for _, archive := range []string{"", "folder with spaces/a.zip"} {
		args := []string{"engine"}
		if archive != "" {
			args = []string{"-archive", archive, "engine"}
		}
		dir, src, err := parse(args, io.Discard)
		if err != nil || dir != "engine" || src != archive {
			t.Fatalf("%q: dir=%q archive=%q err=%v", args, dir, src, err)
		}
	}
	if _, _, err := parse([]string{"-h"}, io.Discard); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("help: %v", err)
	}
}

type offline struct{}

func (offline) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("network offline")
}

func TestCommandExitStatus(t *testing.T) {
	old := http.DefaultTransport
	http.DefaultTransport = offline{}
	t.Cleanup(func() { http.DefaultTransport = old })
	dir := filepath.Join(t.TempDir(), "engine")
	for _, test := range []struct {
		args    []string
		code    int
		message string
	}{
		{[]string{"-help"}, 0, "fetch-engine"},
		{nil, 2, "fetch-engine"},
		{[]string{"-archive", filepath.Join(dir, "missing.zip"), dir}, 1, "missing.zip"},
		{[]string{dir}, 1, "network offline"},
	} {
		var out, diag bytes.Buffer
		if code := run(test.args, &out, &diag); code != test.code || out.Len() != 0 || !strings.Contains(diag.String(), test.message) {
			t.Fatalf("%v => status %d, stdout=%q, stderr=%q", test.args, code, out.String(), diag.String())
		}
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("left a partial installation: %v", err)
	}
}

func TestVerifiedOfflineInstall(t *testing.T) {
	archive := os.Getenv("VOLNA_TEST_ARCHIVE")
	if archive == "" {
		t.Skip("set VOLNA_TEST_ARCHIVE to the original zapret2 ZIP")
	}
	dir := filepath.Join(t.TempDir(), "folder with spaces")
	var out, diag bytes.Buffer
	if code := run([]string{"-archive", archive, dir}, &out, &diag); code != 0 || diag.Len() != 0 || !strings.Contains(out.String(), bundle.Version) || !strings.Contains(out.String(), dir) {
		t.Fatalf("status %d, stdout=%q, stderr=%q", code, out.String(), diag.String())
	}
	if err := bundle.Verify(dir); err != nil {
		t.Fatal(err)
	}
}
