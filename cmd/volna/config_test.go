package main

import (
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/byShadow64/volna/internal/profiles"
	"github.com/byShadow64/volna/internal/strictjson"
)

func expectSelection(t *testing.T, path string, admin bool, profile string, services ...string) {
	t.Helper()
	got := load(path, admin)
	if got.Profile != profile || !slices.Equal(got.Services, services) {
		t.Fatalf("admin=%v: got %+v, want %s %v", admin, got, profile, services)
	}
}

func TestDefaultsAndInvalidConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "selection.json")
	expectSelection(t, path, false, "local", "youtube", "discord")
	expectSelection(t, path, true, "split", "youtube", "discord")
	for name, data := range map[string]string{
		"empty":             "",
		"truncated":         `{"profile":"secure","services":[`,
		"wrong type":        `{"profile":"secure","services":"youtube"}`,
		"invalid profile":   `{"profile":"missing","services":["youtube"]}`,
		"unknown service":   `{"profile":"secure","services":["example.invalid"]}`,
		"duplicate profile": `{"profile":"missing","profile":"secure","services":["discord"]}`,
		"merged fields":     `{"services":["discord"],"Profile":"local","pro\u0066ile":"secure"}`,
		"duplicate service": `{"profile":"secure","services":["discord","discord"]}`,
		"unknown field":     `{"profile":"secure","services":["discord"],"other":true}`,
		"second object":     `{"profile":"secure","services":["discord"]}{}`,
		"trailing garbage":  `{"profile":"secure","services":["discord"]}x`,
		"too large":         `{"profile":"secure","services":["discord"]}` + strings.Repeat(" ", strictjson.MaxBytes),
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			expectSelection(t, path, false, "local", "youtube", "discord")
			expectSelection(t, path, true, "split", "youtube", "discord")
		})
	}
}

func TestSaveAndReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Настройки Волны", "selection.json")
	selection := profiles.Selection{Profile: "secure", Services: []string{"discord"}}
	if err := save(path, selection); err != nil {
		t.Fatal(err)
	}
	expectSelection(t, path, false, "secure", "discord")
	expectSelection(t, path, true, "secure", "discord")

	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("expected regular file: %v", err)
	} else if runtime.GOOS != "windows" && fi.Mode().Perm()&0077 != 0 {
		t.Fatalf("selection is accessible to other users: %s", fi.Mode())
	}

	selection.Profile = "combined"
	if err := save(path, selection); err != nil {
		t.Fatal(err)
	}
	expectSelection(t, path, true, "combined", "discord")
	expectSelection(t, path, false, "local", "youtube", "discord")

	selection.Services = []string{"invalid"}
	if err := save(path, selection); err == nil {
		t.Fatal("saved invalid selection")
	}
	expectSelection(t, path, true, "combined", "discord")
	if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 1 {
		t.Fatalf("unexpected files: %v (%v)", entries, err)
	}
}

func TestSaveFailureCleansTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "selection.json")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	expectSelection(t, path, false, "local", "youtube", "discord")
	sel := profiles.Selection{Profile: "local", Services: []string{"youtube"}}
	if err := save(path, sel); err == nil {
		t.Fatal("replaced directory with a file")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || !entries[0].IsDir() || entries[0].Name() != "selection.json" {
		t.Fatalf("lost original or leaked temporary file: %v (%v)", entries, err)
	}
}

func TestSaveThreeServices(t *testing.T) {
	for _, tc := range []struct{ profile, video, ai string }{
		{profiles.SmartBrowser, "local", "secure"},
		{profiles.SmartSystem, "split", "combined"},
	} {
		t.Run(tc.profile, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "selection.json")
			want := profiles.Selection{Profile: tc.profile, Services: []string{"ai", "youtube", "discord"},
				Routes: map[string]string{"youtube": tc.video, "discord": "direct", "ai": tc.ai}}
			if err := save(path, want); err != nil {
				t.Fatal(err)
			}
			incomplete := want
			incomplete.Routes = maps.Clone(want.Routes)
			delete(incomplete.Routes, "ai")
			if err := save(path, incomplete); err == nil {
				t.Fatal("saved incomplete AI route")
			}
			got := load(path, tc.profile == profiles.SmartSystem)
			if got.Profile != want.Profile || !slices.Equal(got.Services, want.Services) || !maps.Equal(got.Routes, want.Routes) {
				t.Fatalf("after restart got %+v, want %+v", got, want)
			}
		})
	}
}

func TestLinkedSelectionIsIgnored(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "other.json")
	if err := os.WriteFile(target, []byte(`{"profile":"secure","services":["ai"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "selection.json")
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	expectSelection(t, path, false, "local", "youtube", "discord")
	expectSelection(t, path, true, "split", "youtube", "discord")
}

func TestExtendedSelectionRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "selection.json")
	sel := profiles.Selection{Profile: profiles.SmartBrowser, Routes: map[string]string{}}
	for _, prefix := range []string{"a", "b", "c", "d"} {
		site := "site:" + prefix + "." + strings.Repeat(strings.Repeat("x", 50)+".", 4) + "example.org"
		sel.Services = append(sel.Services, site)
		sel.Routes[site] = "local"
	}
	if err := save(path, sel); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Size() <= 1024 {
		t.Fatalf("expected a profile above the legacy limit: %v, %v", fi, err)
	}
	if got := load(path, false); got.Profile != sel.Profile || !maps.Equal(got.Routes, sel.Routes) || !slices.Equal(got.Services, sel.Services) {
		t.Fatalf("incomplete profile: %+v", got)
	}
}

func TestSelectionDoesNotFollowLinkedConfigDirectory(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "other")
	selected := profiles.Selection{Profile: "secure", Services: []string{"discord"}}
	if err := save(filepath.Join(real, "selection.json"), selected); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "Volna")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	path := filepath.Join(link, "selection.json")
	expectSelection(t, path, false, "local", "youtube", "discord")
	if err := save(path, profiles.Selection{Profile: "local", Services: []string{"youtube"}}); err == nil {
		t.Fatal("overwrote a profile outside the app folder")
	}
	expectSelection(t, filepath.Join(real, "selection.json"), false, "secure", "discord")
}

func TestSaveRejectsLinkedFileAndInvalidFolder(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "plain")
	if err := os.WriteFile(target, []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	sel := profiles.Selection{Profile: "local", Services: []string{"discord"}}
	if err := save(filepath.Join(target, "selection.json"), sel); err == nil {
		t.Fatal("selection directory is a file")
	}
	link := filepath.Join(dir, "selection.json")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := save(link, sel); err == nil {
		t.Fatal("linked file replaced")
	}
	if raw, err := os.ReadFile(link); err != nil || string(raw) != "unchanged" {
		t.Fatal("modified linked file")
	}
}

func TestProtectedSelectionPreserved(t *testing.T) {
	if runtime.GOOS != "linux" || os.Geteuid() == 0 {
		return // POSIX permissions must be enforced for this scenario.
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "selection.json")
	first := profiles.Selection{Profile: "secure", Services: []string{"discord"}}
	if err := save(path, first); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0000); err != nil {
		t.Fatal(err)
	}
	expectSelection(t, path, false, "local", "youtube", "discord")
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0700) })
	if err := save(path, profiles.Selection{Profile: "local", Services: []string{"ai"}}); !os.IsPermission(err) {
		t.Fatalf("read-only folder returned %v", err)
	}
	expectSelection(t, path, false, first.Profile, first.Services...)
}
