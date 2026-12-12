package main

import (
	"errors"
	"flag"
	"io"
	"testing"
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
