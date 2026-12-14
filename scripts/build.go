// Run from the repository root with Go and the .NET 10 SDK:
//
//	go run ./scripts/build.go [-stage]
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	version  = "1.1.2"
	exeName  = "Volna.exe"
	coreName = "app/Volna.Core.exe"
	zipName  = "Volna-" + version + "-windows-amd64.zip"
)

func main() {
	tools := toolchain{run: (*exec.Cmd).Run, unpack: unpack}
	if err := tools.build(os.Args[1:]); err != nil && err != flag.ErrHelp {
		log.Fatal(err)
	}
}

// Keep subprocess execution and package retrieval separate from the
// deterministic preparation of compiler inputs and release files.
type toolchain struct {
	run    func(*exec.Cmd) error
	unpack func(dir, id, ver, want, prefix string, files []string) error
}

func (tools toolchain) build(args []string) error {
	flags := flag.NewFlagSet("build", flag.ContinueOnError)
	stage := flags.Bool("stage", false, "собрать только приложение и ядро без архива")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("неожиданный аргумент сборки %q", flags.Arg(0))
	}
	if os.Getenv("GITHUB_REF_TYPE") == "tag" && os.Getenv("GITHUB_REF_NAME") != "v"+version {
		return fmt.Errorf("Тег выпуска должен совпадать с версией v%s", version)
	}
	if err := tools.compile(); err != nil || *stage {
		return err
	}
	return bundle()
}

// Use exact compiler and reference files on every OS. Only the two resulting
// executables are staged. Roslyn and .NET reference assemblies stay out of dist.
func (tools toolchain) compile() error {
	if _, err := exec.LookPath("dotnet"); err != nil {
		return fmt.Errorf("для сборки нужен .NET SDK 10: %w", err)
	}
	dir, err := os.MkdirTemp("", "volna-build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	overlay, err := tools.engineOverlay(dir)
	if err != nil {
		return err
	}
	corePath := filepath.Join(dir, filepath.Base(coreName))
	cmd := exec.Command("go", "build", "-mod=readonly", "-trimpath", "-buildvcs=false",
		"-tags=volna_release", "-overlay="+overlay,
		"-ldflags=-s -w -buildid= -H=windowsgui -X main.version="+version,
		"-o", corePath, "./cmd/volna")
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "GOAMD64=v1", "CGO_ENABLED=0")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := tools.run(cmd); err != nil {
		return err
	}
	core, err := os.ReadFile(corePath)
	if err != nil {
		return err
	}
	if err := tools.desktop(dir, sha256.Sum256(core)); err != nil {
		return err
	}
	gui, err := os.ReadFile(filepath.Join(dir, exeName))
	if err != nil {
		return err
	}
	if !bytes.Contains(gui, []byte(`level="asInvoker" uiAccess="false"`)) {
		return fmt.Errorf("в файле %s отсутствует манифест asInvoker", exeName)
	}
	if err := os.MkdirAll("dist/app", 0755); err != nil {
		return err
	}
	if err := os.WriteFile("dist/"+coreName, core, 0755); err != nil {
		return err
	}
	return os.WriteFile("dist/"+exeName, gui, 0755)
}

// Prepare a private deterministic archive from fetch-engine's validated,
// Windows-only output. The Go overlay supplies go:embed without placing a
// binary inside the checkout, even during concurrent builds.
func (tools toolchain) engineOverlay(dir string) (string, error) {
	engine := filepath.Join(dir, "engine")
	args := []string{"run", "-mod=readonly", "./cmd/fetch-engine"}
	if archive, ok := os.LookupEnv("VOLNA_TEST_ARCHIVE"); ok {
		args = append(args, "-archive", archive)
	}
	cmd := exec.Command("go", append(args, engine)...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := tools.run(cmd); err != nil {
		return "", err
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	src := os.DirFS(engine)
	err := fs.WalkDir(src, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unexpected engine entry %q", path)
		}
		b, err := fs.ReadFile(src, path)
		if err != nil {
			return err
		}
		// zip.Create does not include host permissions or timestamps.
		w, err := z.Create(path)
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	})
	if err != nil {
		return "", err
	}
	if err := z.Close(); err != nil {
		return "", err
	}
	payload := filepath.Join(dir, "windows-amd64.zip")
	if err := os.WriteFile(payload, buf.Bytes(), 0600); err != nil {
		return "", err
	}
	b, err := json.Marshal(map[string]map[string]string{"Replace": {
		"internal/bundle/windows-amd64.zip": payload,
	}})
	if err != nil {
		return "", err
	}
	overlay := filepath.Join(dir, "overlay.json")
	return overlay, os.WriteFile(overlay, b, 0600)
}

var references = []string{
	"mscorlib", "System", "System.Core", "System.Xml", "System.Xml.Linq", "System.Data",
	"System.Configuration", "System.Net.Http", "System.Runtime.Serialization", "System.Security",
	"System.Xaml", "System.Web.Extensions", "WindowsBase", "PresentationCore",
	"PresentationFramework", "System.Drawing", "System.Windows.Forms", "Microsoft.CSharp",
	"System.IO.Compression", "System.IO.Compression.FileSystem",
}

func (tools toolchain) desktop(dir string, digest [32]byte) error {
	compiler := []string{"csc.dll", "csc.deps.json", "csc.runtimeconfig.json",
		"Microsoft.CodeAnalysis.dll", "Microsoft.CodeAnalysis.CSharp.dll"}
	if err := tools.unpack(dir, "microsoft.net.compilers.toolset", "5.0.0",
		"e3f0207e7a8caf2cf79ad8f276eb20b2b880b3a7bb0e8ad27b4d3183d0a81627",
		"tasks/netcore/bincore/", compiler); err != nil {
		return err
	}
	args := []string{"exec", "csc.dll", "-noconfig", "-nostdlib+", "-nologo", "-utf8output",
		"-codepage:65001", "-deterministic+", "-optimize+", "-debug-", "-target:winexe",
		"-platform:x64", "-out:" + exeName, "-win32manifest:volna.manifest", "-win32icon:volna.ico",
		"-pathmap:" + dir + "=/_"}
	var assemblies []string
	for _, name := range references {
		assemblies = append(assemblies, name+".dll")
		args = append(args, "-reference:"+name+".dll")
	}
	if err := tools.unpack(dir, "microsoft.netframework.referenceassemblies.net48", "1.0.3",
		"8a7e348538e7eb91351696911689f49e3d4f63f8bab517432bbe159b8b1104a2",
		"build/.NETFramework/v4.8/", assemblies); err != nil {
		return err
	}
	if err := icon(dir); err != nil {
		return err
	}
	info := fmt.Sprintf(`using System.Reflection;
[assembly: System.Runtime.Versioning.TargetFramework(".NETFramework,Version=v4.8")]
[assembly: AssemblyTitle("Волна")]
[assembly: AssemblyProduct("Volna")]
[assembly: AssemblyVersion("%[1]s.0")]
[assembly: AssemblyFileVersion("%[1]s.0")]
[assembly: AssemblyInformationalVersion("%[1]s")]
namespace Volna {
    internal static class BuildInfo {
        public const string CoreSHA256 = "%[2]x";
        public const string Version = "%[1]s";
    }
}
`, version, digest)
	if err := os.WriteFile(filepath.Join(dir, "BuildInfo.g.cs"), []byte(info), 0600); err != nil {
		return err
	}
	args = append(args, "BuildInfo.g.cs")
	// Older launchers accept only the two signed-off image names. Build the
	// stand-alone installer first and embed it verbatim in the desktop image.
	setupArgs := append([]string(nil), args...)
	for i, arg := range setupArgs {
		if arg == "-out:"+exeName {
			setupArgs[i] = "-out:Volna.Setup.exe"
		}
	}
	setupArgs = append(setupArgs, "-define:VOLNA_SETUP", "UpdateWorker.cs", "UpdateFiles.cs",
		"ReleaseFeed.cs", "GitHubSignature.cs", "UpdateLink.cs", "UpdateCache.cs", "UpdateSetup.cs", "EnglishUpdates.cs")
	// Compile normalized, sorted inputs so checkout line endings and local
	// paths don't leak into the managed executable or embedded XAML.
	for _, pattern := range []string{"volna.manifest", "*.cs", "*.xaml"} {
		sources, err := filepath.Glob("desktop/" + pattern)
		if err != nil || len(sources) == 0 {
			return fmt.Errorf("не найдены исходники desktop/%s", pattern)
		}
		for _, path := range sources {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			name := filepath.Base(path)
			if err := os.WriteFile(filepath.Join(dir, name), normalize(data), 0600); err != nil {
				return err
			}
			switch filepath.Ext(name) {
			case ".cs":
				args = append(args, name)
			case ".xaml":
				args = append(args, "-resource:"+name+","+name)
			}
		}
	}
	setup := exec.Command("dotnet", setupArgs...)
	setup.Dir = dir
	setup.Stdout, setup.Stderr = os.Stdout, os.Stderr
	if err := tools.run(setup); err != nil {
		return err
	}
	args = append(args, "-resource:Volna.Setup.exe,Volna.Setup.exe")
	avatar, err := os.ReadFile("desktop/byShadow64.jpg")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "byShadow64.jpg"), avatar, 0600); err != nil {
		return err
	}
	args = append(args, "-resource:byShadow64.jpg,byShadow64.jpg")
	for _, src := range []struct{ file, resource string }{
		{"catalog/services.tsv", "directory.tsv"}, {"desktop/Playback.html", "Playback.html"},
	} {
		raw, err := os.ReadFile(src.file)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, src.resource), normalize(raw), 0600); err != nil {
			return err
		}
		args = append(args, "-resource:"+src.resource+","+src.resource)
	}
	cmd := exec.Command("dotnet", args...)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return tools.run(cmd)
}

// Windows Vista and later support a 256x256 PNG directly inside an ICO file.
func icon(dir string) error {
	data, err := os.ReadFile("cmd/volna/winres/volna.png")
	if err != nil {
		return err
	}
	header := []byte{0, 0, 1, 0, 1, 0, 0, 0, 0, 0, 1, 0, 32, 0}
	header = binary.LittleEndian.AppendUint32(header, uint32(len(data)))
	header = binary.LittleEndian.AppendUint32(header, 22)
	return os.WriteFile(filepath.Join(dir, "volna.ico"), append(header, data...), 0600)
}

// Never run code from the package cache. Verify the archive on each build and
// extract only named members into a fresh private directory.
func unpack(dir, id, ver, want, prefix string, files []string) error {
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	name := id + "." + ver + ".nupkg"
	path := filepath.Join(cache, "volna-build", name)
	data := cachedPackage(path)
	if data == nil || fmt.Sprintf("%x", sha256.Sum256(data)) != want {
		fmt.Println("NuGet", name)
		client := http.Client{Timeout: 2 * time.Minute}
		resp, err := client.Get("https://api.nuget.org/v3-flatcontainer/" + id + "/" + ver + "/" + name)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("%s: %s", name, resp.Status)
		}
		data, err = readPackage(resp.Body, maxPackageBytes)
		if err != nil {
			return err
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != want {
			return fmt.Errorf("не совпала контрольная сумма SHA-256 пакета %s", name)
		}
		cachePackage(path, data)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	for _, name := range files {
		f, err := z.Open(prefix + name)
		if err != nil {
			return err
		}
		data, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			return err
		}
	}
	return nil
}

const maxPackageBytes = 32 << 20

// Apply the same limit to both local and remote packages. Check one
// extra byte so an oversized package cannot pass as a valid prefix.
func readPackage(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("пакет NuGet превышает допустимый размер (%d байт)", limit)
	}
	return data, err
}

func cachedPackage(path string) []byte {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxPackageBytes {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	data, err := readPackage(f, maxPackageBytes)
	if err != nil {
		return nil
	}
	return data
}

// A cache miss is harmless. Never truncate an existing path, which could
// be a link to another file or be in use by a concurrent build.
func cachePackage(path string, data []byte) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return
	}
	f, err := os.CreateTemp(dir, ".nuget-*")
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil && closeErr == nil {
		_ = os.Rename(f.Name(), path)
	}
}

func normalize(data []byte) []byte {
	return bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
}

func bundle() error {
	var buf, sums bytes.Buffer
	z := zip.NewWriter(&buf)
	files := []string{exeName, coreName, "README.md", "THIRD_PARTY.md",
		"licenses/go.txt", "licenses/winws2-notices.txt", "licenses/zapret2.txt",
		"CHANGELOG.md", "SECURITY.md", "CONTRIBUTING.md", "docs/panel.png",
		"docs/dns.png", "docs/dark.png", "docs/volna.svg", "docs/ARCHITECTURE.md"}
	for _, name := range files {
		path := name
		if filepath.Ext(name) == ".exe" {
			path = "dist/" + name
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		switch filepath.Ext(name) {
		case ".exe":
			fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(data), name)
		case ".txt", ".svg", ".md":
			data = normalize(data)
			if filepath.Ext(name) == ".md" {
				data = sourceLinks(data)
			}
		}
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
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
	hashes := fmt.Sprintf("%x  %s\n%s", sha256.Sum256(buf.Bytes()), zipName, sums.String())
	fmt.Print(hashes)
	return os.WriteFile("dist/SHA256SUMS.txt", []byte(hashes), 0644)
}

// Keep source links usable when reading the docs from the release ZIP.
func sourceLinks(data []byte) []byte {
	base := "https://github.com/byShadow64/volna/blob/v" + version + "/"
	// Older installers enforce an exact ZIP file list. Link the new
	// DNS reference to this tag from both the root and docs/ guides.
	s := strings.NewReplacer("(docs/DNS.md)", "("+base+"docs/DNS.md)", "(DNS.md)", "("+base+"docs/DNS.md)").Replace(string(data))
	for _, folder := range []string{"internal/", "cmd/", "catalog/", "desktop/", "scripts/", ".github/"} {
		for _, prefix := range []string{"(", "(../"} {
			s = strings.ReplaceAll(s, prefix+folder, "("+base+folder)
		}
	}
	return []byte(strings.ReplaceAll(s, `href="go.mod"`, `href="`+base+`go.mod"`))
}
