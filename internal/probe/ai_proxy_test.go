package probe

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func readSOCKSHost(t *testing.T, c net.Conn) string {
	t.Helper()
	var greeting [3]byte
	if _, err := io.ReadFull(c, greeting[:]); err != nil || greeting != [3]byte{5, 1, 0} {
		t.Fatalf("expected SOCKS5 with no credentials, got %v (%v)", greeting, err)
	}
	if _, err := c.Write([]byte{5, 0}); err != nil {
		t.Fatal(err)
	}
	var request [5]byte
	if _, err := io.ReadFull(c, request[:]); err != nil || [4]byte(request[:4]) != [4]byte{5, 1, 0, 3} {
		t.Fatalf("expected CONNECT with domain address type, got %v (%v)", request, err)
	}
	n := int(request[4])
	dest := make([]byte, n+2)
	if _, err := io.ReadFull(c, dest); err != nil || binary.BigEndian.Uint16(dest[n:]) != 443 {
		t.Fatalf("expected HTTPS target, got %v (%v)", dest, err)
	}
	return string(dest[:n])
}

func TestAIProxyUsesConcurrentRemoteDNSAndVerifiedTLS(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://private:secret@127.0.0.1:1")
	t.Setenv("NO_PROXY", "*")
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	deadline := time.Now().Add(3 * time.Second)
	if err := ln.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var calls atomic.Int32
	done := make(chan Report, 1)
	go func() {
		done <- checkAIProxy(ctx, 19087, func(ctx context.Context, network, addr string) (net.Conn, error) {
			calls.Add(1)
			if network != "tcp" || addr != "127.0.0.1:19087" {
				t.Errorf("unexpected dial to %s %s", network, addr)
				return nil, errors.New("forbidden dial")
			}
			// Substitute an ephemeral loopback port only after checking the
			// requested address. The listener never forwards any connection.
			var dialer net.Dialer
			return dialer.DialContext(ctx, "tcp4", ln.Addr().String())
		})
	}()

	// All five connections must start before any handshake is answered.
	var conns [5]net.Conn
	for i := range conns {
		c, err := ln.Accept()
		if err != nil {
			t.Fatalf("waiting for connection %d: %v", i+1, err)
		}
		defer c.Close()
		if err := c.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}
		conns[i] = c
	}
	seen := map[string]bool{}
	for _, c := range conns {
		host := readSOCKSHost(t, c)
		seen[host] = true
		switch host {
		case "chatgpt.com":
			// Admit the request, then present an unrelated test certificate.
			if _, err := c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 1}); err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewTLSServer(nil)
			defer srv.Close()
			config := srv.TLS.Clone()
			config.GetConfigForClient = func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
				if hello.ServerName != host {
					t.Errorf("unexpected TLS server name %q", hello.ServerName)
				}
				return nil, nil
			}
			if err := tls.Server(c, config).HandshakeContext(ctx); err == nil {
				t.Fatal("proxy connection accepted an invalid certificate")
			}
		case "claude.ai":
			c.Close() // Drop the tunnel before replying.
		default:
			if _, err := c.Write([]byte{5, 2, 0, 1, 0, 0, 0, 0, 0, 0}); err != nil {
				t.Fatal(err)
			}
		}
	}
	report := <-done
	if report.Total != 5 || report.Passed != 0 || calls.Load() != 5 {
		t.Fatalf("unexpected retries or fallback: %d dials, %+v", calls.Load(), report)
	}
	for i, row := range report.Results {
		want := "network"
		if row.Host == "chatgpt.com" {
			want = "tls"
		}
		if !seen[row.Host] || row.Host != Hosts()[4+i] || row.Service != "ai" ||
			row.Attempts != 1 || row.Successes != 0 || row.Problem != want {
			t.Errorf("unexpected proxy result %+v", row)
		}
	}
}

func TestAIProxyNeverFallsBackWhenUnavailable(t *testing.T) {
	var calls atomic.Int32
	report := checkAIProxy(t.Context(), 19087, func(_ context.Context, _, addr string) (net.Conn, error) {
		calls.Add(1)
		if addr != "127.0.0.1:19087" {
			t.Errorf("attempted direct connection to %s", addr)
		}
		return nil, errors.New("private socket details")
	})
	if report.Passed != 0 || report.Total != 5 || calls.Load() != 5 {
		t.Fatalf("unexpected retries: %d dials, %+v", calls.Load(), report)
	}
	for _, row := range report.Results {
		if row.Problem != "network" || row.Detail != "Ошибка соединения" {
			t.Fatal(row)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if report := CheckAIProxy(ctx); report.Total != 0 || len(report.Results) != 0 {
		t.Fatalf("cancelled check returned partial results %+v", report)
	}
}

func TestCheckAILocalPort(t *testing.T) {
	for _, invalid := range []uint16{0, 80, 443, 1023} {
		if report := CheckAILocal(t.Context(), invalid); report.Total != 0 || len(report.Results) != 0 {
			t.Fatalf("unexpected connection on port %d", invalid)
		}
	}
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if err := ln.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	port := uint16(ln.Addr().(*net.TCPAddr).Port)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan Report, 1)
	go func() { done <- CheckAILocal(ctx, port) }()
	for range 5 {
		c, err := ln.Accept()
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
	}
	if report := <-done; report.Total != 5 || report.Passed != 0 {
		t.Fatalf("unexpected local proxy report: %+v", report)
	}
}

func TestAIProxyBlocksUnexpectedSockets(t *testing.T) {
	const listener = "127.0.0.1:19087"
	tr := proxyTransport(listener, func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("dialled a socket outside the configured local proxy")
		return nil, nil
	})
	defer tr.CloseIdleConnections()
	for network, addr := range map[string]string{"udp": listener, "tcp": "chatgpt.com:443", "tcp6": "[::1]:19087"} {
		if conn, err := tr.DialContext(t.Context(), network, addr); conn != nil || !errors.Is(err, errProxyConfig) {
			t.Fatal(network, addr, conn, err)
		}
	}
}
