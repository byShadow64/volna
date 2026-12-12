// Run from the repository root with: go run ./scripts/build.go
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const (
	version = "0.1.0"
	winres  = "github.com/tc-hib/go-winres@v0.3.3"
	exeName = "Volna.exe"
	zipName = "Volna-" + version + "-windows-amd64.zip"
)

func main() {
	if os.Getenv("GITHUB_REF_TYPE") == "tag" && os.Getenv("GITHUB_REF_NAME") != "v"+version {
		log.Fatal("Тег выпуска должен совпадать с версией v" + version)
	}
	if err := os.MkdirAll("dist", 0755); err != nil {
		log.Fatal(err)
	}
	if err := compile(); err != nil {
		log.Fatal(err)
	}
	if err := bundle(); err != nil {
		log.Fatal(err)
	}
}

func run(cmd *exec.Cmd) error {
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

func compile() error {
	// Embed the icon and the non-elevating manifest only in release builds.
	r, err := os.CreateTemp("cmd/volna", "rsrc_*_windows_amd64.syso")
	if err != nil {
		return err
	}
	defer os.Remove(r.Name())
	if err := r.Close(); err != nil {
		return err
	}
	if err := run(exec.Command("go", "run", winres, "make",
		"--in", "cmd/volna/winres/winres.json", "--arch", "amd64",
		"--file-version", version, "--product-version", version,
		"--out", r.Name(), "--no-suffix")); err != nil {
		return fmt.Errorf("ресурсы Windows: %w", err)
	}

	cmd := exec.Command("go", "build", "-mod=readonly", "-trimpath", "-buildvcs=false",
		"-ldflags=-s -w -buildid= -X main.version="+version,
		"-o", "dist/"+exeName, "./cmd/volna")
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "GOAMD64=v1", "CGO_ENABLED=0")
	return run(cmd)
}

func bundle() error {
	exe, err := os.ReadFile("dist/" + exeName)
	if err != nil {
		return err
	}
	if !bytes.Contains(exe, []byte(`level="asInvoker" uiAccess="false"`)) {
		return fmt.Errorf("в файле %s отсутствует манифест asInvoker", exeName)
	}

	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	files := []string{exeName, "README.md", "THIRD_PARTY.md",
		"licenses/go.txt", "licenses/winws2-notices.txt", "licenses/zapret2.txt"}
	files = append(files, "CHANGELOG.md", "SECURITY.md", "CONTRIBUTING.md", "docs/panel.png", "docs/dns.png", "docs/volna.svg", "docs/ARCHITECTURE.md")
	for _, name := range files {
		data := exe
		if name != exeName {
			data, err = os.ReadFile(name)
			if err != nil {
				return err
			}
			if filepath.Ext(name) != ".png" {
				data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
				// Keep source links usable when reading the docs from the release ZIP.
				if filepath.Ext(name) == ".md" {
					for _, folder := range []string{"internal/", "cmd/", ".github/"} {
						for _, prefix := range []string{"(", "(../"} {
							data = bytes.ReplaceAll(data, []byte(prefix+folder), []byte("(https://github.com/byShadow64/volna/blob/v"+version+"/"+folder))
						}
					}
					data = bytes.ReplaceAll(data, []byte(`href="go.mod"`), []byte(`href="https://github.com/byShadow64/volna/blob/v`+version+`/go.mod"`))
				}
			}
		}
		// Avoid machine-specific modes, timestamps and absolute paths.
		header := &zip.FileHeader{Name: filepath.ToSlash(name), Method: zip.Deflate}
		header.Modified = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		w, err := z.CreateHeader(header)
		if err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
	}
	if err := z.Close(); err != nil {
		return err
	}
	if err := os.WriteFile("dist/"+zipName, buf.Bytes(), 0644); err != nil {
		return err
	}
	sums := fmt.Sprintf("%x  %s\n%x  %s\n", sha256.Sum256(buf.Bytes()), zipName, sha256.Sum256(exe), exeName)
	fmt.Print(sums)
	return os.WriteFile("dist/SHA256SUMS.txt", []byte(sums), 0644)
}
