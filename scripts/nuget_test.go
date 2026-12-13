package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (r roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return r(req) }

// Never access a user's cache or the network, including during failure tests.
func fakeNuGet(t *testing.T, data []byte) (string, *int) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("LocalAppData", dir)
	t.Setenv("XDG_CACHE_HOME", dir)
	cache, err := os.UserCacheDir()
	if err != nil || !strings.HasPrefix(cache, dir) {
		t.Fatalf("unisolated cache %q (%v)", cache, err)
	}
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	calls := 0
	http.DefaultTransport = roundTrip(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.String() != "https://api.nuget.org/v3-flatcontainer/test/1/test.1.nupkg" || req.Method != "GET" {
			return nil, fmt.Errorf("unexpected NuGet request %s %s", req.Method, req.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data))}, nil
	})
	return filepath.Join(cache, "volna-build", "test.1.nupkg"), &calls
}

func testPackage(t *testing.T) ([]byte, string) {
	t.Helper()
	var b bytes.Buffer
	writer := zip.NewWriter(&b)
	for _, name := range []string{"dir/first.dll", "second.dll", "dir/another.dll"} {
		f, err := writer.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(f, "payload for "+name); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes(), fmt.Sprintf("%x", sha256.Sum256(b.Bytes()))
}

func TestRefreshCacheDoesNotModifyLinkedFile(t *testing.T) {
	data, want := testPackage(t)
	path, calls := fakeNuGet(t, data)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(filepath.Dir(path), "other")
	if err := os.WriteFile(original, []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(original, path); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		out := t.TempDir()
		if err := unpack(out, "test", "1", want, "dir/", []string{"first.dll"}); err != nil {
			t.Fatal(err)
		}
		entries, err := os.ReadDir(out)
		if err != nil || len(entries) != 1 || entries[0].Name() != "first.dll" {
			t.Fatalf("unexpected contents: %v, %v", entries, err)
		}
		content, err := os.ReadFile(filepath.Join(out, "first.dll"))
		if err != nil || string(content) != "payload for dir/first.dll" {
			t.Fatalf("extracted %q (%v)", content, err)
		}
		saved, err := os.ReadFile(original)
		if err != nil || string(saved) != "unchanged" {
			t.Fatalf("cache refresh overwrote another file: %d bytes, %v", len(saved), err)
		}
	}
	if *calls != 1 {
		t.Fatalf("cache missed, %d downloads", *calls)
	}
}

func TestUnavailableNuGet(t *testing.T) {
	fakeNuGet(t, nil)
	failure := errors.New("offline")
	http.DefaultTransport = roundTrip(func(*http.Request) (*http.Response, error) { return nil, failure })
	if err := unpack(t.TempDir(), "test", "1", "", "", nil); !errors.Is(err, failure) {
		t.Fatalf("download error: %v", err)
	}
}

func TestNuGetFailurePaths(t *testing.T) {
	data, want := testPackage(t)
	t.Run("request", func(t *testing.T) {
		fakeNuGet(t, nil)
		for _, status := range []int{404, 200} {
			http.DefaultTransport = roundTrip(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: status, Status: http.StatusText(status), Body: io.NopCloser(iotest.ErrReader(io.ErrUnexpectedEOF))}, nil
			})
			err := unpack(t.TempDir(), "test", "1", want, "dir/", nil)
			if err == nil || status == 200 && !errors.Is(err, io.ErrUnexpectedEOF) || status == 404 && !strings.Contains(err.Error(), "Not Found") {
				t.Fatalf("bad response %d: %v", status, err)
			}
		}
	})
	t.Run("checksum", func(t *testing.T) {
		path, _ := fakeNuGet(t, data)
		if err := unpack(t.TempDir(), "test", "1", "wrong", "", nil); err == nil || !strings.Contains(err.Error(), "SHA-256") {
			t.Fatalf("wrong digest: %v", err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("cached an untrusted package")
		}
	})
	t.Run("missing user cache", func(t *testing.T) {
		fakeNuGet(t, data)
		for _, key := range []string{"HOME", "LocalAppData", "XDG_CACHE_HOME"} {
			t.Setenv(key, "")
		}
		if err := unpack(t.TempDir(), "test", "1", want, "dir/", nil); err == nil {
			t.Fatal("missing user cache accepted")
		}
	})
	t.Run("cache unavailable", func(t *testing.T) {
		path, _ := fakeNuGet(t, data)
		writeFixture(t, filepath.Dir(path), "other file")
		if err := unpack(t.TempDir(), "test", "1", want, "dir/", []string{"first.dll"}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("extra byte", func(t *testing.T) {
		if got, err := readPackage(bytes.NewReader(data), int64(len(data))); err != nil || !bytes.Equal(got, data) {
			t.Fatalf("boundary read: %v", err)
		}
		if _, err := readPackage(bytes.NewReader(data), int64(len(data)-1)); err == nil {
			t.Fatal("accepted oversized package")
		}
		// Reject oversized cached files before allocating memory for them.
		path := filepath.Join(t.TempDir(), "unexpected")
		writeFixture(t, path, "")
		if err := os.Truncate(path, maxPackageBytes+1); err != nil {
			t.Fatal(err)
		}
		if cachedPackage(path) != nil {
			t.Fatal("oversized cache retained")
		}
	})
	broken := bytes.Replace(data, []byte("payload"), []byte("damaged"), 1)
	for _, tc := range []struct {
		name string
		data []byte
		file string
	}{
		{"zip signature", []byte("corrupt"), "first.dll"},
		{"wrong prefix", data, "second.dll"},
		{"member CRC", broken, "first.dll"},
		{"destination", data, "first.dll"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fakeNuGet(t, tc.data)
			dir := t.TempDir()
			if tc.name == "destination" {
				dir = filepath.Join(dir, "missing folder")
			}
			digest := fmt.Sprintf("%x", sha256.Sum256(tc.data))
			if err := unpack(dir, "test", "1", digest, "dir/", []string{tc.file}); err == nil {
				t.Fatal("expected extraction failure")
			}
			if _, err := os.Stat(filepath.Join(dir, tc.file)); !os.IsNotExist(err) {
				t.Fatal("failed package left an executable")
			}
		})
	}
}
