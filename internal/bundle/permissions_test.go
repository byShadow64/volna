//go:build unix

package bundle

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestEnginePermissionErrors(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission checks require an unprivileged user")
	}
	data, manifest := fixture(t)
	restrict := func(t *testing.T, path string, mode fs.FileMode) {
		t.Helper()
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Chmod(path, 0700); err != nil {
				t.Error(err)
			}
		})
	}
	denied := func(t *testing.T, err error) {
		t.Helper()
		if !errors.Is(err, fs.ErrPermission) || repairable(err) {
			t.Fatalf("expected a non-repairable permission error, got %v", err)
		}
	}
	t.Run("archive", func(t *testing.T) {
		tmp := t.TempDir()
		path := filepath.Join(tmp, "engine.zip")
		if err := os.WriteFile(path, data, 0000); err != nil {
			t.Fatal(err)
		}
		denied(t, Import(path, filepath.Join(tmp, "engine")))
	})
	t.Run("unreadable root", func(t *testing.T) {
		dir := t.TempDir()
		restrict(t, dir, 0000)
		denied(t, Verify(dir))
	})
	t.Run("cannot create lua directory", func(t *testing.T) {
		dir := t.TempDir()
		restrict(t, dir, 0500)
		denied(t, install(data, dir, manifest))
	})
	for _, scenario := range []string{"unreadable directory", "cannot remove", "cannot write"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			if err := install(data, dir, manifest); err != nil {
				t.Fatal(err)
			}
			lua := filepath.Join(dir, "lua")
			path := filepath.Join(lua, "zapret-lib.lua")
			switch scenario {
			case "unreadable directory":
				restrict(t, lua, 0000)
			case "cannot remove":
				if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
					t.Fatal(err)
				}
				restrict(t, lua, 0500)
			case "cannot write":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				restrict(t, lua, 0500)
			}
			denied(t, install(data, dir, manifest))
			if scenario == "cannot remove" {
				if b, err := os.ReadFile(path); err != nil || string(b) != "old" {
					t.Fatalf("failed repair modified the original file: %q, %v", b, err)
				}
			}
		})
	}
}
