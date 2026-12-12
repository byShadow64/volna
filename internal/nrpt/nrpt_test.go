package nrpt

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDomainList(t *testing.T) {
	got, err := domainList([]string{"ExAmPle.Org", "example.org", "cdn.example.com"})
	if err != nil || got != "cdn.example.com,example.org" {
		t.Fatalf("got %q, %v", got, err)
	}
	for _, bad := range [][]string{nil, {""}, {"."}, {".example.com"}, {"*.example.com"},
		{"com"}, {"127.0.0.1"}, {"example.com; echo test"}, {"ok.org", "bad\n.org"}, {"a.org,b.org"},
		{strings.Repeat("x", 64) + ".org"}, make([]string, 257)} {
		if _, err := domainList(bad); err == nil {
			t.Errorf("unexpectedly accepted %q", bad)
		}
	}
}

// Never load the Windows DNS module in a test. Substitute all four cmdlets
// with inert in-memory counterparts, including on Windows CI.
const fakeDNS = `
$script:rules = @()
function Record($line) { [IO.File]::AppendAllText($env:VOLNA_TEST_LOG, $line + [Environment]::NewLine) }
function Fake-GetRule { $script:rules }
function Fake-Policy([switch]$Effective) {
    if (!$Effective) { throw 'Expected effective policy' }
    if ($env:VOLNA_TEST_MODE -eq 'ignored') { return }
    if ($env:VOLNA_TEST_MODE -eq 'policy') { [PSCustomObject]@{ Namespace = '.example.org' } }
    $script:rules
}
function Fake-AddRule($Namespace, $NameServers, $DisplayName, $Comment) {
    Record ('add ' + ($Namespace -join ',') + ' ' + $NameServers)
    $script:rules += [PSCustomObject]@{
        Name='{11111111-2222-3333-4444-555555555555}'; Namespace=$Namespace; NameServers=$NameServers
        DisplayName=$DisplayName; Comment=$Comment
    }
    if ($env:VOLNA_TEST_MODE -eq 'partial') { throw 'Simulated failure after add' }
}
function Fake-RemoveRule($Name, [switch]$Force) {
    Record ('remove ' + $Name)
    $script:rules = @(foreach ($r in $script:rules) { if ($r.Name -ne $Name) { $r } })
}
$script:rules += [PSCustomObject]@{
    Name='{99999999-2222-3333-4444-555555555555}'; Namespace=$env:VOLNA_TEST_SCOPE
    NameServers='127.0.0.1'; DisplayName='Volna temporary DNS'; Comment='unrelated'
}
if ($env:VOLNA_TEST_MODE -eq 'stale') {
    $script:rules += [PSCustomObject]@{
        Name='{11111111-2222-3333-4444-555555555555}'; Namespace='.example.org'
        NameServers='127.0.0.1'; DisplayName='Volna temporary DNS'
        Comment='github.com/byShadow64/volna/nrpt/v1/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'
    }
}
`

func mockShell(t *testing.T, mode, scope string) (factory, func() string) {
	t.Helper()
	if _, err := exec.LookPath("pwsh"); runtime.GOOS != "windows" && err != nil {
		t.Skip("PowerShell unavailable")
	}
	log := filepath.Join(t.TempDir(), "actions.txt")
	script := strings.NewReplacer(
		"Add-DnsClientNrptRule", "Fake-AddRule",
		"Get-DnsClientNrptRule", "Fake-GetRule",
		"Get-DnsClientNrptPolicy", "Fake-Policy",
		"Remove-DnsClientNrptRule", "Fake-RemoveRule",
		"Global\\Volna-NRPT-v1", "Volna-Test-"+filepath.Base(t.TempDir())+"-"+strings.ReplaceAll(t.Name(), "/", "-"),
	).Replace(guardScript)
	if strings.Contains(script, "DnsClient") {
		t.Fatal("unmocked Windows DNS operation")
	}
	return func(list string) (*exec.Cmd, error) {
			cmd, err := powerShell(list, fakeDNS+script)
			if err != nil {
				return nil, err
			}
			cmd.Env = append(cmd.Env, "VOLNA_TEST_LOG="+log, "VOLNA_TEST_MODE="+mode, "VOLNA_TEST_SCOPE="+scope)
			cmd.Stderr = os.Stderr
			return cmd, nil
		}, func() string {
			b, err := os.ReadFile(log)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			return strings.ReplaceAll(string(b), "\r\n", "\n")
		}
}

const (
	add    = "add example.org,.example.org 127.0.0.1\n"
	remove = "remove {11111111-2222-3333-4444-555555555555}\n"
)

func TestGuard(t *testing.T) {
	f, log := mockShell(t, "", ".other.org")
	stop, err := apply("example.org", f)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if got := log(); got != add {
		t.Fatalf("while running: %q", got)
	}
	for range 2 {
		if err := stop(); err != nil {
			t.Fatal(err)
		}
	}
	if got := log(); got != add+remove {
		t.Fatalf("after EOF: %q", got)
	}
}

func TestRefuseConflicts(t *testing.T) {
	for _, scope := range []string{".", ".org", "EXAMPLE.org", ".cdn.example.org", "prefix."} {
		f, log := mockShell(t, "", scope)
		if _, err := apply("example.org", f); !errors.Is(err, errConflict) || log() != "" {
			t.Fatalf("scope %q: %v, %q", scope, err, log())
		}
	}
	f, log := mockShell(t, "policy", ".other.org")
	if _, err := apply("example.org", f); !errors.Is(err, errConflict) || log() != "" {
		t.Fatalf("effective policy: %v, %q", err, log())
	}
}

func TestRollback(t *testing.T) {
	for _, mode := range []string{"partial", "ignored"} {
		f, log := mockShell(t, mode, ".other.org")
		if _, err := apply("example.org", f); err == nil || log() != add+remove {
			t.Fatalf("%s: %v, %q", mode, err, log())
		}
	}
}

func TestStaleOnly(t *testing.T) {
	f, log := mockShell(t, "stale", ".other.org")
	if err := cleanup(f); err != nil || log() != remove {
		t.Fatalf("%v %q", err, log())
	}
}
