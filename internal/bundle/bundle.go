// Package bundle installs only the pinned Windows x64 subset of zapret2.
// The caller owns a dedicated engine directory under a trusted parent and
// serializes installation with launching winws2.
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
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	Version       = "v1.0.8"
	ArchiveURL    = "https://github.com/bol-van/zapret2/releases/download/" + Version + "/zapret2-" + Version + ".zip"
	ArchiveSHA256 = "f2b84934a72536ec0ab4fdf71881a7d596ba67aef3f241dc8c9bc6260e534dd2"
)

type artifact struct {
	name   string
	size   int64
	digest string
}

// Both the archive and each installed file are pinned at build time. Never
// trust checksums downloaded alongside the archive at runtime.
var archive = artifact{"zapret2-" + Version + ".zip", 9956238, ArchiveSHA256}

var errIntegrity = errors.New("неверный размер или SHA-256")

func repairable(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, errIntegrity)
}

var files = []artifact{
	{"cygwin1.dll", 2954293, "103104a52e5293ce418944725df19e2bf81ad9269b9a120d71d39028e821499b"},
	{"WinDivert.dll", 47616, "16abd6a029e65557c6a309bea7b13bf81fff4e193567582e1cddbf6719f323e0"},
	{"WinDivert64.sys", 94144, "8da085332782708d8767bcace5327a6ec7283c17cfb85e40b03cd2323a90ddc2"},
	{"lua/zapret-lib.lua", 95823, "79046853613128d8fcba19921a90ec91187f877ead6b893b155c1d7f7804e74e"},
	{"lua/zapret-antidpi.lua", 51859, "ff6165a12d37915a98caef6462fe5bdd0138e567e447d1f65e33b5bb4e398424"},
	{"winws2.exe", 657920, "9118b6b67c9f666f22c86f79323937b8f0d79f4358f1eec96f6c00cbdd61bed6"},
}

// Verify rejects incomplete installations, tampering, links and unrelated
// files (including extra DLLs). Run this immediately before every launch.
func Verify(dir string) error {
	return verify(dir, files)
}

func verify(dir string, manifest []artifact) error {
	root, err := openDir(dir, manifest)
	if err != nil {
		return err
	}
	defer root.Close()
	_, err = inspect(root, manifest)
	return err
}

// Scan the entire installation before deciding whether to repair it. A
// missing file must not hide a later hard link or an unreadable component.
func inspect(root *os.Root, manifest []artifact) ([]int, error) {
	var damaged []int
	var first error
	for i, a := range manifest {
		if err := a.check(root); err != nil {
			if !repairable(err) {
				return nil, err
			}
			if first == nil {
				first = err
			}
			damaged = append(damaged, i)
		}
	}
	return damaged, first
}

// Fetch installs missing or corrupt components. Packaged cores use only
// their embedded subset. A corrupt payload must never trigger a download.
// A nil progress callback is allowed.
func Fetch(ctx context.Context, dir string, progress func(string)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := Verify(dir); !repairable(err) {
		return err
	}
	data := embedded
	if !Embedded {
		if progress != nil {
			progress("Загрузка zapret2 " + Version + " с GitHub (9,5 МиБ)")
		}
		var err error
		data, err = download(ctx)
		if err != nil {
			return err
		}
	}
	if progress != nil {
		progress("Проверка файлов zapret2 и установка")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return installFiles(data, dir, files, Embedded)
}

func download(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ArchiveURL, nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) > 5 {
			return errors.New("недопустимое перенаправление при загрузке zapret2")
		}
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		// Avoid echoing signed release asset URLs in diagnostics.
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err
		}
		return nil, fmt.Errorf("загрузка zapret2: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("загрузка zapret2: HTTP %d", resp.StatusCode)
	}
	return archive.read(resp.Body)
}

// Import installs from an unmodified official ZIP without any network calls.
func Import(path, dir string) error {
	entry, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !entry.Mode().IsRegular() {
		return errors.New("Ожидается файл ZIP без ссылок")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := archive.readSource(f, entry)
	if err != nil {
		return err
	}
	return install(data, dir, files)
}

// Verify the opened file still identifies the entry inspected before open.
// Hash only the bytes read through that same handle.
func (a artifact) readSource(f *os.File, entry fs.FileInfo) ([]byte, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || !os.SameFile(entry, info) {
		return nil, errors.New("Ожидается файл ZIP без ссылок")
	}
	return a.read(f)
}

func (a artifact) read(r io.Reader) ([]byte, error) {
	var buf bytes.Buffer
	buf.Grow(int(a.size) + 1)
	if err := a.copy(&buf, r); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (a artifact) copy(w io.Writer, r io.Reader) error {
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(w, hash), io.LimitReader(r, a.size+1))
	if err != nil {
		return fmt.Errorf("%s: %w", a.name, err)
	}
	if n != a.size || fmt.Sprintf("%x", hash.Sum(nil)) != a.digest {
		return fmt.Errorf("%s: %w", a.name, errIntegrity)
	}
	return nil
}

func (a artifact) check(root *os.Root) error {
	f, err := root.Open(a.name)
	if err != nil {
		return err
	}
	defer f.Close()
	// A second name outside the engine tree could be used to replace
	// verified content. Check the actual open handle before hashing.
	if !singleLink(f) {
		return fmt.Errorf("посторонний файл или ссылка в папке движка: %s", a.name)
	}
	return a.copy(io.Discard, f)
}

func openDir(dir string, manifest []artifact) (*os.Root, error) {
	if dir == "" {
		return nil, errors.New("не указана папка движка")
	}
	dir = filepath.Clean(dir)
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if info.Mode().Type() != fs.ModeDir {
		return nil, errors.New("требуется отдельная папка движка без ссылок")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	allowed := map[string]fs.FileMode{".": fs.ModeDir, "lua": fs.ModeDir}
	for _, a := range manifest {
		allowed[a.name] = 0 // regular file
	}
	err = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if want, ok := allowed[path]; !ok || d.Type() != want {
			return fmt.Errorf("посторонний файл или ссылка в папке движка: %s", path)
		}
		return nil
	})
	if err != nil {
		root.Close()
		return nil, err
	}
	return root, nil
}

func install(data []byte, dir string, manifest []artifact) error {
	return installFiles(data, dir, manifest, false)
}

func installFiles(data []byte, dir string, manifest []artifact, subset bool) error {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	if subset && len(z.File) != len(manifest) {
		return errIntegrity
	}
	// Only read exact paths from the manifest. Validate everything before
	// touching disk, even when some files are already installed.
	payload := make([][]byte, len(manifest))
	for i, a := range manifest {
		src := a.name
		if !subset {
			if !strings.HasPrefix(src, "lua/") {
				src = "binaries/windows-x86_64/" + src
			}
			src = "zapret2-" + Version + "/" + src
		}
		f, err := z.Open(src)
		if err != nil {
			return err
		}
		payload[i], err = a.read(f)
		f.Close()
		if err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	root, err := openDir(dir, manifest)
	if err != nil {
		return err
	}
	defer root.Close()
	damaged, err := inspect(root, manifest)
	if err != nil && !repairable(err) {
		return err
	}
	if err := root.Mkdir("lua", 0700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	for _, i := range damaged {
		a := manifest[i]
		// Never truncate an existing path, which could be a hard link.
		// A partial write is rejected by Verify and can be retried.
		if err := root.Remove(a.name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		f, err := root.OpenFile(a.name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = f.Write(payload[i])
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
	}
	return verify(dir, manifest)
}
