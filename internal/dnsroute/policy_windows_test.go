package dnsroute

import (
	"context"
	"net"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/nrpt"
	dns "golang.org/x/net/dns/dnsmessage"
)

// Exercise real NRPT registration only in the disposable Windows CI VM. The
// namespace is reserved for tests. The DoH upstream is an in-memory fixture.
func TestHostedWindowsPolicy(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("VOLNA_NRPT_TEST") != "1" {
		t.Skip("requires an opted-in disposable GitHub runner")
	}
	t.Run("Default", func(t *testing.T) {
		checkWindowsPolicy(t, "volna-integration.test", false)
	})
	t.Run("OccupiedLoopback", func(t *testing.T) {
		// Hold only the original TCP endpoint. Windows must resolve via
		// the chosen alternative even when UDP on .1 would be available.
		occupied, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 53})
		if err == nil {
			defer occupied.Close()
		} else {
			t.Logf("primary endpoint already unavailable: %v", err)
		}
		checkWindowsPolicy(t, "volna-fallback.test", true)
	})
}

func checkWindowsPolicy(t *testing.T, zone string, fallback bool) {
	t.Helper()
	names := []string{zone, "media." + zone}
	server, err := listen(53, mock(t, providers["google"], func(m *dns.Message) {
		if m.Questions[0].Type != dns.TypeA {
			m.Answers = nil
			return
		}
		m.Answers = []dns.Resource{resource(m.Questions[0].Name, 1, &dns.AResource{A: [4]byte{8, 8, 8, 8}})}
	}), func(host string) Route {
		if slices.Contains(names, host) {
			return Route{Primary: "google"}
		}
		return Route{}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	t.Logf("Testing Windows DNS via %s", server.Addr())
	if fallback && server.Addr().Addr().String() == "127.0.0.1" {
		t.Fatal("selected the occupied endpoint")
	}
	undo, err := nrpt.Apply([]string{zone}, server.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := undo(); err != nil {
			t.Error(err)
		}
	}()
	for _, host := range names {
		ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
		addrs, err := net.DefaultResolver.LookupHost(ctx, host+".")
		cancel()
		if err != nil || !slices.Contains(addrs, "8.8.8.8") {
			t.Errorf("Windows DNS for %s: %v, %v", host, addrs, err)
		}
	}
}
