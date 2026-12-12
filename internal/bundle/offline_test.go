package bundle

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func subsetZIP(t *testing.T, entries [][2]string) []byte {
	t.Helper()
	var data bytes.Buffer
	z := zip.NewWriter(&data)
	for _, entry := range entries {
		w, err := z.Create(entry[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, entry[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestEmbeddedSubset(t *testing.T) {
	_, manifest := fixture(t)
	dir := filepath.Join(t.TempDir(), "system")
	valid := [][2]string{{"lua/zapret-lib.lua", "lua"}, {"winws2.exe", "test"}}
	for _, entries := range [][][2]string{
		valid[:1],
		{valid[0], valid[0]},
		{valid[0], {"bin/winws2.exe", "test"}},
		{valid[0], {"winws2.exe", "tEst"}},
		{valid[0], valid[1], {"extra.dll", "test"}},
	} {
		if installFiles(subsetZIP(t, entries), dir, manifest, true) == nil {
			t.Fatal("incomplete or modified embedded archive accepted")
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("engine directory modified before verification")
		}
	}
	if err := installFiles(subsetZIP(t, valid), dir, manifest, true); err != nil {
		t.Fatal(err)
	}
	if err := verify(dir, manifest); err != nil {
		t.Fatal(err)
	}
}

// Exercise the exact packaged path when a developer supplies the pinned
// upstream archive. No network request or executable launch takes place.
func TestEmbeddedEngineMatchesOfficialArchive(t *testing.T) {
	path := os.Getenv("VOLNA_TEST_ARCHIVE")
	if path == "" {
		t.Skip("set VOLNA_TEST_ARCHIVE to the original zapret2 ZIP")
	}
	source := t.TempDir()
	if err := Import(path, source); err != nil {
		t.Fatal(err)
	}
	var entries [][2]string
	for _, a := range files {
		b, err := os.ReadFile(filepath.Join(source, a.name))
		if err != nil {
			t.Fatal(err)
		}
		entries = append(entries, [2]string{a.name, string(b)})
	}
	data := subsetZIP(t, entries)
	dir := t.TempDir()
	if err := installFiles(data, dir, files, true); err != nil {
		t.Fatal(err)
	}
	for _, a := range files {
		b, err := os.ReadFile(filepath.Join(dir, a.name))
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != a.digest {
			t.Fatalf("installed %s is not the pinned image", a.name)
		}
	}
}
