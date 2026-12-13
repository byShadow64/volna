package bundle

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// These tests are serial. Replace the transport for this test process only,
// so even a failed test cannot contact a remote release server.
func intercept(t *testing.T, f roundTrip) {
	t.Helper()
	prev := http.DefaultTransport
	http.DefaultTransport = f
	t.Cleanup(func() { http.DefaultTransport = prev })
}

func TestDownloadRefusesInvalidResponse(t *testing.T) {
	for _, tc := range []struct {
		name     string
		code     int
		redirect string
		calls    int
		want     string
	}{
		{"missing", 404, "", 1, "HTTP 404"},
		{"downgrade", 302, "http://assets.invalid/engine?sig=private", 1, "перенаправление"},
		{"loop", 302, "https://assets.invalid/engine?sig=private", 6, "перенаправление"},
		{"network error", 302, "https://assets.invalid/engine?sig=private", 2, "network failed"},
		{"invalid archive", 200, "", 1, "SHA-256"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := 0
			intercept(t, func(req *http.Request) (*http.Response, error) {
				n++
				if n == 1 && (req.URL.String() != ArchiveURL || req.Method != http.MethodGet) {
					t.Fatalf("unexpected release request: %s %s", req.Method, req.URL)
				}
				if tc.name == "network error" && n > 1 {
					return nil, errors.New("network failed")
				}
				header := make(http.Header)
				if tc.redirect != "" {
					header.Set("Location", tc.redirect)
				}
				return &http.Response{StatusCode: tc.code, Header: header, Body: io.NopCloser(strings.NewReader("incomplete"))}, nil
			})
			dir := filepath.Join(t.TempDir(), "engine")
			var err error
			if Embedded {
				_, err = download(t.Context())
			} else {
				err = Fetch(t.Context(), dir, nil)
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private") || n != tc.calls {
				t.Fatalf("calls=%d, error=%v", n, err)
			}
			if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
				t.Fatal("invalid download touched installation")
			}
		})
	}
}

func TestFetchVerifiedAndCancelled(t *testing.T) {
	path := os.Getenv("VOLNA_TEST_ARCHIVE")
	if !Embedded && path == "" {
		t.Skip("set VOLNA_TEST_ARCHIVE to the original zapret2 ZIP")
	}
	for _, cancelOnInstall := range []bool{false, true} {
		dir := filepath.Join(t.TempDir(), "engine")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		requests := 0
		intercept(t, func(req *http.Request) (*http.Response, error) {
			requests++
			if Embedded || req.URL.String() != ArchiveURL || requests > 1 {
				t.Fatal("unexpected download")
			}
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			return &http.Response{StatusCode: http.StatusOK, Body: f}, nil
		})
		var updates []string
		err := Fetch(ctx, dir, func(msg string) {
			updates = append(updates, msg)
			if cancelOnInstall && strings.Contains(msg, "установка") {
				cancel()
			}
		})
		if len(updates) != requests+1 || (!Embedded && requests != 1) {
			t.Fatalf("bad progress %v, %d downloads", updates, requests)
		}
		if cancelOnInstall {
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("installation ignored cancellation: %v", err)
			}
			if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
				t.Fatal("cancelled installation touched disk")
			}
		} else {
			if err != nil {
				t.Fatal(err)
			}
			if err := Verify(dir); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestInvalidPathsAndReadFailure(t *testing.T) {
	tmp := t.TempDir()
	data, manifest := fixture(t)
	notDir := filepath.Join(tmp, "file")
	if err := os.WriteFile(notDir, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := Import(filepath.Join(tmp, "missing.zip"), tmp); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing archive: %v", err)
	}
	if err := Import(tmp, tmp); err == nil {
		t.Fatal("directory accepted as archive")
	}
	for _, path := range []string{"", notDir} {
		if err := Verify(path); err == nil || repairable(err) {
			t.Fatalf("unsafe directory %q: %v", path, err)
		}
	}
	if err := install(nil, tmp, manifest); err == nil {
		t.Fatal("invalid ZIP accepted")
	}
	if err := install(data, filepath.Join(notDir, "engine"), manifest); err == nil {
		t.Fatal("installed below file")
	}
	if _, err := manifest[0].read(iotest.ErrReader(io.ErrUnexpectedEOF)); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("lost read error: %v", err)
	}
}
