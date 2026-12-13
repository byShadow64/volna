package native

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type disconnectedClient struct {
	*httptest.ResponseRecorder
	socket net.Conn
}

func (w disconnectedClient) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return w.socket, bufio.NewReadWriter(bufio.NewReader(w.socket), bufio.NewWriter(w.socket)), nil
}

// A successful dial does not guarantee that the client can take a tunnel.
// In particular an unsupported HTTP transport must not receive an implicit 200.
func TestConnectInterruptedAtHandoff(t *testing.T) {
	for _, test := range []string{"unsupported transport", "client disconnected", "profile stopped", "request cancelled"} {
		t.Run(test, func(t *testing.T) {
			upstream, peer := net.Pipe()
			defer peer.Close()
			defer upstream.Close()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var session *Session
			h := testHub(t, func(context.Context, string) (net.Conn, error) {
				switch test {
				case "profile stopped":
					session.Stop()
				case "request cancelled":
					cancel()
				}
				return upstream, nil
			})
			session = start(t, h, "local")
			rec := httptest.NewRecorder()
			var writer http.ResponseWriter = rec
			want := http.StatusServiceUnavailable
			switch test {
			case "unsupported transport":
				want = http.StatusBadGateway
			case "client disconnected":
				client, remote := net.Pipe()
				defer client.Close()
				remote.Close()
				writer = disconnectedClient{rec, client}
				want = 0 // The connection was hijacked before the write failed.
			}
			h.ServeHTTP(writer, httptest.NewRequestWithContext(ctx, http.MethodConnect, "youtube.com:443", nil))
			if want != 0 && rec.Code != want {
				t.Errorf("status = %d, want %d", rec.Code, want)
			}
			if len(h.slots) != 0 || len(h.active) != 0 {
				t.Fatal("failed handoff leaked a lease")
			}
			peer.SetReadDeadline(time.Now().Add(time.Second))
			if n, err := peer.Read(make([]byte, 1)); n != 0 || !errors.Is(err, io.EOF) {
				t.Fatalf("upstream left open or received data: %d %v", n, err)
			}
			session.Stop()
			if session.Err() == nil {
				t.Fatal("missing session end reason")
			}
			retry := httptest.NewRecorder()
			h.ServeHTTP(retry, httptest.NewRequest(http.MethodConnect, "youtube.com:443", nil))
			if retry.Code != http.StatusServiceUnavailable {
				t.Fatalf("new connection after stop: %d", retry.Code)
			}
		})
	}
}

func TestHandshakeReadLimits(t *testing.T) {
	const record = "\x16\x03\x03\x00\x01x"
	src := bufio.NewReader(strings.NewReader(strings.Repeat(record, 33)))
	reader := helloReader{src: src}
	if n, err := reader.Read(nil); n != 0 || err != nil || reader.records != 0 {
		t.Fatal(n, err)
	}
	for range 32 {
		var buf [len(record)]byte
		if _, err := io.ReadFull(&reader, buf[:]); err != nil || string(buf[:]) != record {
			t.Fatalf("record: %x %v", buf, err)
		}
	}
	if n, err := reader.Read(make([]byte, 1)); n != 0 || err == nil || reader.records != 32 || src.Buffered() != len(record) {
		t.Fatalf("read beyond record limit: %d %v", n, err)
	}
}

func TestClosedPeerDuringHandshakeAndDrain(t *testing.T) {
	var sink helloSink
	client := tls.Client(&sink, &tls.Config{ServerName: "youtube.com"})
	if err := client.Handshake(); err == nil || sink.raw.Len() == 0 {
		t.Fatal("missing handshake")
	}
	conn, peer := net.Pipe()
	defer conn.Close()
	peer.Close()
	err := forwardHello(bufio.NewReader(bytes.NewReader(sink.raw.Bytes())), conn, "youtube.com", true)
	if !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("handshake failure: %v", err)
	}
	if _, err := (drainingReader{conn}).Read(make([]byte, 1)); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("read after peer closed: %v", err)
	}
}
