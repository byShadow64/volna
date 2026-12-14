package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func writeFixture(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0700); err != nil {
		t.Fatal(err)
	}
}
func readFixture(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

const (
	coreImage    = "core\r\n"
	desktopImage = `level="asInvoker" uiAccess="false"` + "\r\n"
	testArchive  = "source with spaces.zip"
)

// Intercept only processes and the two remote packages. All remaining
// operations use the release builder in a private, disposable checkout.
func fixture(t *testing.T) toolchain {
	t.Helper()
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("GITHUB_REF_TYPE", "tag")
	t.Setenv("GITHUB_REF_NAME", "v"+version)
	t.Setenv("VOLNA_TEST_ARCHIVE", testArchive)
	t.Setenv("PATH", root)
	for _, cmd := range []string{"go", "dotnet"} {
		if runtime.GOOS == "windows" {
			cmd += ".exe"
		}
		writeFixture(t, cmd, "")
	}
	for _, f := range []string{"catalog/services.tsv", "desktop/Playback.html", "desktop/volna.manifest", "desktop/Source.cs", "desktop/Window.xaml", "desktop/byShadow64.jpg", "cmd/volna/winres/volna.png", "THIRD_PARTY.md", "licenses/go.txt", "licenses/winws2-notices.txt", "licenses/zapret2.txt", "CHANGELOG.md", "SECURITY.md", "CONTRIBUTING.md", "docs/panel.png", "docs/dns.png", "docs/dark.png", "docs/volna.svg", "docs/ARCHITECTURE.md"} {
		writeFixture(t, f, "data\r\n")
	}
	writeFixture(t, "README.md", "[Go](cmd/volna) [catalog](catalog/services.tsv)\r\n")
	writeFixture(t, "dist/secret.txt", "not for release")
	return toolchain{
		unpack: func(dir, id, ver, want, prefix string, files []string) error {
			if len(want) != 64 || id == "" || ver == "" || prefix == "" || len(files) == 0 {
				t.Fatalf("missing build pin: %s", id)
			}
			return nil
		},
		run: func(cmd *exec.Cmd) error {
			args := cmd.Args
			switch args[1] {
			case "run":
				if !slices.Equal(args[:len(args)-1], []string{"go", "run", "-mod=readonly", "./cmd/fetch-engine", "-archive", testArchive}) {
					t.Fatalf("fetch-engine args: %q", args)
				}
				dir := args[len(args)-1]
				writeFixture(t, filepath.Join(dir, "lua", "test.lua"), "nested")
				writeFixture(t, filepath.Join(dir, "winws2.exe"), "engine")
			case "build":
				for _, v := range []string{"GOOS=windows", "GOARCH=amd64", "GOAMD64=v1", "CGO_ENABLED=0"} {
					if !slices.Contains(cmd.Env, v) {
						t.Errorf("missing %s", v)
					}
				}
				if !slices.Contains(args, "-tags=volna_release") || !slices.Contains(args, "-trimpath") {
					t.Fatalf("core arguments %q", args)
				}
				out := args[slices.Index(args, "-o")+1]
				metadata := filepath.Join(filepath.Dir(out), "overlay.json")
				if !slices.Contains(args, "-overlay="+metadata) {
					t.Fatal("missing overlay")
				}
				var overlay struct{ Replace map[string]string }
				if err := json.Unmarshal(readFixture(t, metadata), &overlay); err != nil {
					t.Fatal(err)
				}
				payload := overlay.Replace["internal/bundle/windows-amd64.zip"]
				z, err := zip.OpenReader(payload)
				if err != nil {
					return err
				}
				defer z.Close()
				if len(z.File) != 2 || z.File[0].Name != "lua/test.lua" || z.File[1].Name != "winws2.exe" {
					t.Fatal("unexpected embedded payload")
				}
				for _, f := range z.File {
					if f.ModifiedDate != 0 || f.ModifiedTime != 0 {
						t.Error("engine archive has timestamps")
					}
				}
				writeFixture(t, out, coreImage)
			case "exec":
				if args[0] != "dotnet" || !slices.Contains(args, "-deterministic+") || !slices.Contains(args, "-reference:PresentationFramework.dll") {
					t.Fatal("incorrect desktop compiler arguments")
				}
				info := string(readFixture(t, filepath.Join(cmd.Dir, "BuildInfo.g.cs")))
				if !strings.Contains(info, fmt.Sprintf("%x", sha256.Sum256([]byte(coreImage)))) || !strings.Contains(info, `AssemblyFileVersion("`+version+`.0")`) {
					t.Fatal("incorrect build binding")
				}
				icon := readFixture(t, filepath.Join(cmd.Dir, "volna.ico"))
				if binary.LittleEndian.Uint32(icon[18:]) != 22 || binary.LittleEndian.Uint32(icon[14:]) != 6 || string(icon[22:]) != "data\r\n" {
					t.Fatal("incorrect icon layout")
				}
				if slices.Contains(args, "-define:VOLNA_SETUP") {
					if !slices.Contains(args, "-out:Volna.Setup.exe") || !slices.Contains(args, "UpdateSetup.cs") {
						t.Fatal("missing setup build")
					}
					writeFixture(t, filepath.Join(cmd.Dir, "Volna.Setup.exe"), "installer")
				} else {
					if string(readFixture(t, filepath.Join(cmd.Dir, "Volna.Setup.exe"))) != "installer" {
						t.Fatal("installer must be built first")
					}
					for _, v := range []string{"-out:" + exeName, "Source.cs", "-resource:Window.xaml,Window.xaml", "-resource:directory.tsv,directory.tsv", "-resource:Playback.html,Playback.html", "-resource:Volna.Setup.exe,Volna.Setup.exe", "-resource:byShadow64.jpg,byShadow64.jpg"} {
						if !slices.Contains(args, v) {
							t.Fatalf("missing desktop argument %s", v)
						}
					}
					if string(readFixture(t, filepath.Join(cmd.Dir, "Source.cs"))) != "data\n" {
						t.Fatal("unstable source line endings")
					}
					writeFixture(t, filepath.Join(cmd.Dir, exeName), desktopImage)
				}
			default:
				t.Fatalf("unexpected command: %q", args)
			}
			return nil
		},
	}
}

func TestBuildReleaseAndStage(t *testing.T) {
	tools := fixture(t)
	if err := tools.build([]string{"-stage"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("dist/" + zipName); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("stage created release: %v", err)
	}
	for path, want := range map[string]string{exeName: desktopImage, coreName: coreImage} {
		if got := string(readFixture(t, "dist/"+path)); got != want {
			t.Fatalf("%s changed (%q)", path, got)
		}
	}
	if err := tools.build(nil); err != nil {
		t.Fatal(err)
	}
	raw := readFixture(t, "dist/"+zipName)
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if len(z.File) != 15 {
		t.Fatalf("unexpected release length %d", len(z.File))
	}
	for _, f := range z.File {
		if f.Method != zip.Deflate || f.Modified.Year() != 2026 || f.Name == "secret.txt" {
			t.Fatalf("unexpected entry %s", f.Name)
		}
	}
	for path, want := range map[string]string{
		exeName: desktopImage, coreName: coreImage, "docs/dns.png": "data\r\n", "docs/volna.svg": "data\n", "licenses/go.txt": "data\n",
		"README.md": "[Go](https://github.com/byShadow64/volna/blob/v" + version + "/cmd/volna) [catalog](https://github.com/byShadow64/volna/blob/v" + version + "/catalog/services.tsv)\n",
	} {
		got, err := fs.ReadFile(z, path)
		if err != nil || string(got) != want {
			t.Errorf("%s = %q, %v", path, got, err)
		}
	}
	sums := fmt.Sprintf("%x  %s\n%x  %s\n%x  %s\n", sha256.Sum256(raw), zipName, sha256.Sum256([]byte(desktopImage)), exeName, sha256.Sum256([]byte(coreImage)), coreName)
	if got := string(readFixture(t, "dist/SHA256SUMS.txt")); got != sums {
		t.Fatalf("invalid checksums file %s", got)
	}
	writeFixture(t, "README.md", "[Go](cmd/volna) [catalog](catalog/services.tsv)\n")
	if err := tools.build(nil); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, readFixture(t, "dist/"+zipName)) {
		t.Fatal("build depends on checkout line endings or temp paths")
	}
}

func TestBuildFailClosed(t *testing.T) {
	t.Run("bad arguments", func(t *testing.T) {
		for _, arg := range []string{"stage", "--stgae"} {
			if err := (toolchain{}).build([]string{arg}); err == nil {
				t.Fatalf("bad argument %q started a release build", arg)
			}
		}
	})
	t.Run("missing temporary directory", func(t *testing.T) {
		tools := fixture(t)
		bad := filepath.Join(t.TempDir(), "missing")
		t.Setenv("TMPDIR", bad)
		t.Setenv("TMP", bad)
		t.Setenv("TEMP", bad)
		if err := tools.build(nil); err == nil {
			t.Fatal("built without a temporary directory")
		}
	})
	t.Run("tag", func(t *testing.T) {
		tools := fixture(t)
		t.Setenv("GITHUB_REF_NAME", "v0.0.0")
		if err := tools.build(nil); err == nil || !strings.Contains(err.Error(), "Тег") {
			t.Fatalf("wrong tag: %v", err)
		}
	})
	t.Run("no SDK", func(t *testing.T) {
		tools := fixture(t)
		t.Setenv("PATH", t.TempDir())
		if err := tools.build(nil); err == nil || !strings.Contains(err.Error(), ".NET") {
			t.Fatalf("missing SDK: %v", err)
		}
	})
	for _, stage := range []string{"engine", "core", "installer", "desktop"} {
		t.Run(stage, func(t *testing.T) {
			tools := fixture(t)
			run := tools.run
			failure := errors.New(stage)
			tools.run = func(cmd *exec.Cmd) error {
				step := map[string]string{"run": "engine", "build": "core", "exec": "desktop"}[cmd.Args[1]]
				if slices.Contains(cmd.Args, "-define:VOLNA_SETUP") {
					step = "installer"
				}
				if stage == step {
					return failure
				}
				return run(cmd)
			}
			if err := tools.build(nil); !errors.Is(err, failure) {
				t.Fatalf("failure at %s: %v", stage, err)
			}
			if _, err := os.Stat("dist/" + exeName); !errors.Is(err, fs.ErrNotExist) {
				t.Fatal("published incomplete pair")
			}
		})
	}
	for _, name := range []string{"microsoft.net.compilers.toolset", "microsoft.netframework.referenceassemblies.net48"} {
		t.Run(name, func(t *testing.T) {
			tools := fixture(t)
			failure := errors.New(name)
			tools.unpack = func(dir, id, ver, want, prefix string, files []string) error {
				if id == name {
					return failure
				}
				return nil
			}
			if err := tools.build(nil); !errors.Is(err, failure) {
				t.Fatalf("missing package: %v", err)
			}
		})
	}
	for _, missing := range []string{"catalog/services.tsv", "desktop/Playback.html", "desktop/volna.manifest", "desktop/byShadow64.jpg", "cmd/volna/winres/volna.png", "SECURITY.md"} {
		t.Run(missing, func(t *testing.T) {
			tools := fixture(t)
			if err := os.Remove(missing); err != nil {
				t.Fatal(err)
			}
			if err := tools.build(nil); err == nil {
				t.Fatalf("accepted missing %s", missing)
			}
		})
	}
	for _, name := range []string{"core", "desktop", "manifest", "engine"} {
		t.Run("missing "+name, func(t *testing.T) {
			tools := fixture(t)
			run := tools.run
			tools.run = func(cmd *exec.Cmd) error {
				if name == "core" && cmd.Args[1] == "build" || name == "engine" && cmd.Args[1] == "run" {
					return nil
				}
				if slices.Contains(cmd.Args, "-out:"+exeName) {
					if name == "desktop" {
						return nil
					}
					if name == "manifest" {
						writeFixture(t, filepath.Join(cmd.Dir, exeName), "bad-manifest")
						return nil
					}
				}
				return run(cmd)
			}
			if err := tools.build(nil); err == nil {
				t.Fatalf("accepted absent %s", name)
			}
		})
	}
}

func TestBuildRejectsBlockedPaths(t *testing.T) {
	for _, name := range []string{"dist/app", "dist/" + coreName, "dist/" + zipName, "desktop/Source.cs", "BuildInfo.g.cs", "Window.xaml", "byShadow64.jpg", "directory.tsv", "Playback.html", "windows-amd64.zip"} {
		t.Run(name, func(t *testing.T) {
			tools := fixture(t)
			switch name {
			case "dist/app":
				writeFixture(t, name, "occupied")
			case "dist/" + coreName, "dist/" + zipName, "desktop/Source.cs":
				if name == "desktop/Source.cs" {
					if err := os.Remove(name); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.MkdirAll(name, 0700); err != nil {
					t.Fatal(err)
				}
			default:
				run := tools.run
				tools.run = func(cmd *exec.Cmd) error {
					if cmd.Args[1] == "run" {
						buildDir := filepath.Dir(cmd.Args[len(cmd.Args)-1])
						if err := os.Mkdir(filepath.Join(buildDir, name), 0700); err != nil {
							return err
						}
					}
					return run(cmd)
				}
			}
			if err := tools.build(nil); err == nil {
				t.Fatalf("ignored path conflict with %s", name)
			}
			if _, err := os.Stat("dist/SHA256SUMS.txt"); !os.IsNotExist(err) {
				t.Fatal("published incomplete checksums")
			}
		})
	}
}

func TestOverlayRejectsLinks(t *testing.T) {
	tools := fixture(t)
	run := tools.run
	tools.run = func(cmd *exec.Cmd) error {
		if err := run(cmd); err != nil {
			return err
		}
		engine := cmd.Args[len(cmd.Args)-1]
		if err := os.Symlink("winws2.exe", filepath.Join(engine, "alias.exe")); err != nil {
			if runtime.GOOS == "windows" {
				t.Skip("symlink permission unavailable")
			}
			t.Fatal(err)
		}
		return nil
	}
	if _, err := tools.engineOverlay(t.TempDir()); err == nil || !strings.Contains(err.Error(), "alias.exe") {
		t.Fatalf("unexpected overlay link: %v", err)
	}
}

func TestExplicitArchiveIsForwardedEvenWhenEmpty(t *testing.T) {
	t.Setenv("VOLNA_TEST_ARCHIVE", "")
	errNoArchive := errors.New("empty archive")
	tools := toolchain{run: func(cmd *exec.Cmd) error {
		if !slices.Equal(cmd.Args[4:6], []string{"-archive", ""}) {
			t.Fatalf("unexpected network fallback: %q", cmd.Args)
		}
		return errNoArchive
	}}
	if _, err := tools.engineOverlay(t.TempDir()); !errors.Is(err, errNoArchive) {
		t.Fatalf("empty archive: %v", err)
	}
}

func TestBuildHelpNeedsNoCompiler(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PATH", "")
	old := os.Args
	t.Cleanup(func() { os.Args = old })
	os.Args = []string{"build", "-help"}
	main()
	if _, err := os.Stat("dist"); !os.IsNotExist(err) {
		t.Fatalf("help staged files: %v", err)
	}
}

func TestPackagedDNSLinks(t *testing.T) {
	source := "[directory](docs/DNS.md) [catalog](DNS.md) [local](docs/ARCHITECTURE.md)"
	url := "https://github.com/byShadow64/volna/blob/v" + version + "/docs/DNS.md"
	if got := string(sourceLinks([]byte(source))); got != "[directory]("+url+") [catalog]("+url+") [local](docs/ARCHITECTURE.md)" {
		t.Fatal(got)
	}
}
