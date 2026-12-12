package nrpt

import (
	"errors"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

var primary = netip.MustParseAddrPort("127.0.0.1:53")

func TestRejectInvalidEndpoint(t *testing.T) {
	for _, value := range []string{"127.0.0.1:5353", "127.0.0.5:53", "0.0.0.0:53", "192.168.1.1:53", "[::1]:53", "[::ffff:127.0.0.1]:53"} {
		if _, err := apply("example.org", netip.MustParseAddrPort(value), nil); !errors.Is(err, errGuard) {
			t.Fatal(value, err)
		}
	}
}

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
    if ($env:VOLNA_TEST_MODE -eq 'wrong-address') {
        foreach ($rule in $script:rules) {
            [PSCustomObject]@{ Namespace=$rule.Namespace; NameServers='127.0.0.1' }
        }
        return
    }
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
if ($env:VOLNA_TEST_MODE -in @('stale','fallback','changed-v1','changed-v2')) {
    $addr = '127.0.0.1'
    $version = 'v1/'
    if ($env:VOLNA_TEST_MODE -in @('fallback','changed-v2')) {
        $version = 'v2/127.0.0.3/'
        $addr = '127.0.0.3'
    }
    if ($env:VOLNA_TEST_MODE -like 'changed-*') { $addr = '127.0.0.2' }
    $script:rules += [PSCustomObject]@{
        Name='{11111111-2222-3333-4444-555555555555}'; Namespace='.example.org'
        NameServers=$addr; DisplayName='Volna temporary DNS'
        Comment=('github.com/byShadow64/volna/nrpt/' + $version + 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa')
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
	stop, err := apply("example.org", primary, f)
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

func TestGuardUsesBoundAddress(t *testing.T) {
	for _, server := range []string{"127.0.0.2", "127.0.0.3", "127.0.0.4"} {
		f, log := mockShell(t, "", ".other.org")
		stop, err := apply("example.org", netip.MustParseAddrPort(server+":53"), f)
		if err != nil {
			t.Fatal(server, err)
		}
		if err := stop(); err != nil || log() != strings.Replace(add, "127.0.0.1", server, 1)+remove {
			t.Fatal(server, log(), err)
		}
	}
}

func TestGuardRejectsWrongEffectiveServer(t *testing.T) {
	f, log := mockShell(t, "wrong-address", ".other.org")
	stop, err := apply("example.org", netip.MustParseAddrPort("127.0.0.2:53"), f)
	if stop != nil {
		defer stop()
	}
	if !errors.Is(err, errIgnored) || log() != strings.Replace(add, "127.0.0.1", "127.0.0.2", 1)+remove {
		t.Fatal(err, log())
	}
}

func TestRefuseConflicts(t *testing.T) {
	for _, scope := range []string{".", ".org", "EXAMPLE.org", ".cdn.example.org", "prefix."} {
		f, log := mockShell(t, "", scope)
		if _, err := apply("example.org", primary, f); !errors.Is(err, errConflict) || log() != "" {
			t.Fatalf("scope %q: %v, %q", scope, err, log())
		}
	}
	f, log := mockShell(t, "policy", ".other.org")
	if _, err := apply("example.org", primary, f); !errors.Is(err, errConflict) || log() != "" {
		t.Fatalf("effective policy: %v, %q", err, log())
	}
}

func TestRollback(t *testing.T) {
	for _, mode := range []string{"partial", "ignored"} {
		f, log := mockShell(t, mode, ".other.org")
		if _, err := apply("example.org", primary, f); err == nil || log() != add+remove {
			t.Fatalf("%s: %v, %q", mode, err, log())
		}
	}
}

func TestRollbackRetriesOnlyFailedCleanup(t *testing.T) {
	var releases, cleanups int
	stop := rollback(func() error {
		releases++
		return errGuard
	}, func() error {
		cleanups++
		if cleanups == 1 {
			return errTimeout
		}
		return nil
	})
	if err := stop(); !errors.Is(err, errCleanup) {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := stop(); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if releases != 1 || cleanups != 2 {
		t.Fatalf("releases %d, cleanups %d", releases, cleanups)
	}
}

func TestRollbackNeverRetriesSuccessfulRelease(t *testing.T) {
	var releases int
	stop := rollback(func() error {
		releases++
		return nil
	}, func() error {
		t.Error("unexpected fallback cleanup")
		return nil
	})
	for range 2 {
		if err := stop(); err != nil {
			t.Fatal(err)
		}
	}
	if releases != 1 {
		t.Fatal(releases)
	}
}

func TestStaleOnly(t *testing.T) {
	for _, mode := range []string{"stale", "fallback"} {
		f, log := mockShell(t, mode, ".other.org")
		if err := cleanup(f); err != nil || log() != remove {
			t.Fatalf("%s: %v %q", mode, err, log())
		}
	}
	for _, mode := range []string{"changed-v1", "changed-v2"} {
		f, log := mockShell(t, mode, ".other.org")
		if err := cleanup(f); err == nil || log() != "" {
			t.Fatalf("changed address %s: %v %q", mode, err, log())
		}
	}
}
