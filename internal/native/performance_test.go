package native

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/dnsroute"
	"github.com/byShadow64/volna/internal/profiles"
)

// Measure local policy and admission work independently of external DNS,
// provider availability, and network round-trip times.
func BenchmarkHub(b *testing.B) {
	h, err := Listen()
	if err != nil {
		b.Fatal(err)
	}
	defer h.Close()
	// Keep the benchmark focused on admission, even on very large hosts.
	if workers := runtime.GOMAXPROCS(0); workers > cap(h.slots) {
		h.slots = make(chan struct{}, workers)
	}
	h.newDNSDialer = func(dnsroute.Route) dialer {
		return testDial(func(context.Context, string) (net.Conn, error) {
			return nil, errors.New("offline")
		})
	}
	plan := make(catalog.Plan)
	for _, c := range catalog.Categories {
		plan[c.ID] = catalog.Result{Provider: "quad9"}
	}
	if err := h.SetDNS(plan); err != nil {
		b.Fatal(err)
	}
	if _, err := h.Start(profiles.Selection{
		Profile: profiles.SmartBrowser, Services: []string{"youtube", "discord"},
		Routes: map[string]string{"youtube": "local", "discord": "direct"},
	}); err != nil {
		b.Fatal(err)
	}
	b.Run("Connect", func(b *testing.B) {
		req := httptest.NewRequest(http.MethodConnect, "store.steampowered.com:443", nil)
		b.ReportAllocs()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				l, status := h.reserve(req)
				if status != 0 {
					b.Errorf("unexpected status %d", status)
					return
				}
				h.release(l)
			}
		})
	})
	b.Run("PAC", func(b *testing.B) {
		req := httptest.NewRequest("GET", "http://"+h.Address()+"/volna.pac", nil)
		b.ReportAllocs()
		for b.Loop() {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != http.StatusOK {
				b.Fatal(w.Code)
			}
		}
	})
}

// Closing a browser tab before CONNECT completes should release its DNS
// lookup and connection budget well before the upstream timeout.
func TestAbandonedConnectCancelsDial(t *testing.T) {
	started := make(chan struct{})
	done := make(chan error, 1)
	h := testHub(t, func(ctx context.Context, _ string) (net.Conn, error) {
		close(started)
		<-ctx.Done()
		done <- ctx.Err()
		return nil, ctx.Err()
	})
	start(t, h, "local")
	c, err := net.DialTimeout("tcp4", h.Address(), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := io.WriteString(c, "CONNECT www.youtube.com:443 HTTP/1.1\r\nHost: www.youtube.com:443\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("CONNECT never reached the dialer")
	}
	at := time.Now()
	c.Close()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("dial ended after %s with %v", time.Since(at), err)
		}
		t.Logf("abandoned dial cancelled in %s", time.Since(at))
	case <-time.After(7 * time.Second):
		t.Fatal("dialer did not return")
	}
}

// Compare generic buffered forwarding with the Windows relay helper.
// Deliberately avoid loopback network timings or Linux splice here.
func BenchmarkBufferedRelay(b *testing.B) {
	data := make([]byte, 128<<10)
	for _, tc := range []struct {
		name string
		copy func(io.Writer, io.Reader) (int64, error)
	}{
		{"generic", func(w io.Writer, r io.Reader) (int64, error) {
			return io.Copy(struct{ io.Writer }{w}, struct{ io.Reader }{r})
		}},
		{"reused", bufferedRelay},
	} {
		b.Run(tc.name, func(b *testing.B) {
			r := bytes.NewReader(data)
			b.ReportAllocs()
			for b.Loop() {
				r.Reset(data)
				if n, err := tc.copy(io.Discard, r); err != nil || n != int64(len(data)) {
					b.Fatalf("copy: %d bytes, %v", n, err)
				}
			}
		})
	}
}

func TestBufferedRelay(t *testing.T) {
	for n := range 8 {
		t.Run(string(rune('a'+n)), func(t *testing.T) {
			t.Parallel()
			for _, size := range []int{0, 1, 32767, 32768, 32769, 131077} {
				data := bytes.Repeat([]byte{byte(n)}, size)
				var out bytes.Buffer
				count, err := bufferedRelay(&out, bytes.NewReader(data))
				if err != nil || count != int64(size) || !bytes.Equal(out.Bytes(), data) {
					t.Fatalf("relay: %d of %d bytes, %v", count, size, err)
				}
			}
		})
	}
}

func TestBufferedRelayReadError(t *testing.T) {
	failure := errors.New("connection lost")
	src := io.MultiReader(bytes.NewReader([]byte("prefix")), iotest.ErrReader(failure))
	var out bytes.Buffer
	n, err := bufferedRelay(&out, src)
	if n != 6 || !errors.Is(err, failure) || out.String() != "prefix" {
		t.Fatalf("interrupted copy: %d bytes, %v, %q", n, err, out.String())
	}
}

func TestRoutingTableRefresh(t *testing.T) {
	h := testHub(t, nil)
	s := start(t, h, "local")
	plan := catalog.Plan{"ai": {Provider: "quad9"}}
	req := httptest.NewRequest("GET", "http://"+h.Address()+"/volna.pac", nil)
	pac := func() string {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Errorf("unexpected PAC status %d", w.Code)
		}
		return w.Body.String()
	}
	first := pac()
	if err := h.SetDNS(plan); err != nil {
		t.Fatal(err)
	}
	second := pac()
	if first == second || !strings.Contains(second, "chatgpt.com") {
		t.Fatal("new DNS rule missing from PAC")
	}

	// Readers must see one complete snapshot through a rapid series of
	// reloads. Reading a previous response must never race with mutation.
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				if body := pac(); body != first && body != second {
					t.Error("mixed PAC snapshots")
					return
				}
			}
		}()
	}
	for i := range 50 {
		next := plan
		if i%2 == 1 {
			next = nil
		}
		if err := h.SetDNS(next); err != nil {
			t.Error(err)
			break
		}
	}
	wg.Wait()
	if pac() != first {
		t.Fatal("stale PAC after DNS removal")
	}
	s.Stop()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable || len(h.RoutedHosts()) != 0 {
		t.Fatal("inactive profile kept stale routes")
	}
}
