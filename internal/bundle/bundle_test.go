package bundle

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T) ([]byte, []artifact) {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	prefix := "zapret2-" + Version + "/"
	for name, content := range map[string]string{
		"binaries/windows-x86_64/winws2.exe": "test",
		"binaries/windows-x86_64/extra.dll":  "skip",
		"lua/zapret-lib.lua":                 "lua",
	} {
		f, err := z.Create(prefix + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(f, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), []artifact{
		{"lua/zapret-lib.lua", 3, fmt.Sprintf("%x", sha256.Sum256([]byte("lua")))},
		{"winws2.exe", 4, fmt.Sprintf("%x", sha256.Sum256([]byte("test")))},
	}
}

func TestInstallRepairAndRejectUnexpectedFiles(t *testing.T) {
	data, manifest := fixture(t)
	dir := filepath.Join(t.TempDir(), "Волна 1")
	if err := install(data, dir, manifest); err != nil {
		t.Fatal(err)
	}
	if err := verify(dir, manifest); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "winws2.exe"), []byte("fake"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verify(dir, manifest); !errors.Is(err, errIntegrity) {
		t.Fatalf("tampering went undetected: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, "lua", "zapret-lib.lua")); err != nil {
		t.Fatal(err)
	}
	if err := install(data, dir, manifest); err != nil {
		t.Fatal(err)
	}
	if err := verify(dir, manifest); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "extra.dll"), []byte("unknown"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verify(dir, manifest); err == nil {
		t.Fatal("unexpected DLL accepted")
	}
	if err := Fetch(t.Context(), dir, func(string) { t.Fatal("unexpected download") }); err == nil {
		t.Fatal("unsafe engine directory accepted")
	}
}

func TestArchiveRejectedBeforeWriting(t *testing.T) {
	data, manifest := fixture(t)
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "engine")
	path := filepath.Join(tmp, "fake.zip")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := Import(path, dir); !errors.Is(err, errIntegrity) {
		t.Fatalf("expected archive checksum failure, got %v", err)
	}
	manifest[1].digest = strings.Repeat("0", 64)
	if err := install(data, dir, manifest); !errors.Is(err, errIntegrity) {
		t.Fatalf("expected entry checksum failure, got %v", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("wrote to destination before verifying all files")
	}
}

func TestRejectLinks(t *testing.T) {
	data, manifest := fixture(t)
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "engine")
	if err := install(data, dir, manifest); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(tmp, "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := verify(link, manifest); err == nil {
		t.Fatal("engine directory symlink accepted")
	}
	if err := os.Rename(filepath.Join(dir, "lua"), filepath.Join(tmp, "lua")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(tmp, "lua"), filepath.Join(dir, "lua")); err != nil {
		t.Fatal(err)
	}
	if err := install(data, dir, manifest); err == nil {
		t.Fatal("Lua directory symlink accepted")
	}
}

func TestBoundedReadAndCancellation(t *testing.T) {
	a := artifact{"content", 3, fmt.Sprintf("%x", sha256.Sum256([]byte("abc")))}
	r := strings.NewReader("abc123456789")
	if _, err := a.read(r); !errors.Is(err, errIntegrity) || r.Len() != 8 {
		t.Fatal("failed to reject input after first excess byte")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Fetch(ctx, t.TempDir(), nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

// Optional local integration check, never initiates a network request.
func TestOfficialArchive(t *testing.T) {
	path := os.Getenv("VOLNA_TEST_ARCHIVE")
	if path == "" {
		t.Skip("set VOLNA_TEST_ARCHIVE to the original zapret2 ZIP")
	}
	dir := t.TempDir()
	if err := Import(path, dir); err != nil {
		t.Fatal(err)
	}
	if err := Verify(dir); err != nil {
		t.Fatal(err)
	}
	if err := Fetch(t.Context(), dir, func(string) { t.Fatal("unexpected download") }); err != nil {
		t.Fatal(err)
	}
}

func TestRejectHardlinkedEngineFiles(t *testing.T) {
	data, manifest := fixture(t)
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "engine")
	if err := install(data, dir, manifest); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(tmp, "elsewhere")
	if err := os.Link(filepath.Join(dir, "winws2.exe"), outside); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	if err := verify(dir, manifest); err == nil || repairable(err) {
		t.Fatalf("accepted shared engine file: %v", err)
	}
	if err := install(data, dir, manifest); err == nil {
		t.Fatal("repair accepted an externally writable file")
	}
	if b, err := os.ReadFile(outside); err != nil || string(b) != "test" {
		t.Fatalf("modified another hard link: %q, %v", b, err)
	}
}

func TestImportRejectsSymlinkBeforeReading(t *testing.T) {
	tmp := t.TempDir()
	target := filepath.Join(tmp, "target.zip")
	if err := os.WriteFile(target, []byte("not an archive"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(tmp, "linked.zip")
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := Import(path, filepath.Join(tmp, "engine")); err == nil || errors.Is(err, errIntegrity) {
		t.Fatalf("read a linked archive: %v", err)
	}
}

// Discovering a shared DLL or executable must block the whole repair,
// including earlier files in the manifest which are missing or damaged.
func TestUnsafeInstallationRejectedBeforeAnyRepair(t *testing.T) {
	data, manifest := fixture(t)
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "engine")
	if err := install(data, dir, manifest); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(dir, "winws2.exe"), filepath.Join(tmp, "external")); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	lua := filepath.Join(dir, "lua", "zapret-lib.lua")
	if err := os.Remove(lua); err != nil {
		t.Fatal(err)
	}
	if err := verify(dir, manifest); err == nil || repairable(err) {
		t.Errorf("shared executable masked by missing Lua file: %v", err)
	}
	if err := install(data, dir, manifest); err == nil || repairable(err) {
		t.Fatalf("unsafe destination accepted: %v", err)
	}
	if _, err := os.Lstat(lua); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("partially repaired a rejected installation: %v", err)
	}
}

func TestReadSourceChecksIdentityAndHandle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "archive.zip")
	_, manifest := fixture(t)
	// Identical content should not hide that the file itself changed.
	if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	// Windows defers looking up the Lstat file ID until SameFile, so
	// keep both identities present while comparing them.
	path = filepath.Join(dir, "replacement.zip")
	if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_, problem := manifest[1].readSource(f, before)
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if problem == nil || errors.Is(problem, errIntegrity) {
		t.Fatalf("replaced source should be rejected before hashing: %v", problem)
	}
	var pathErr *os.PathError
	if _, err := manifest[1].readSource(f, before); !errors.As(err, &pathErr) {
		t.Fatalf("lost source handle error: %v", err)
	}
}
