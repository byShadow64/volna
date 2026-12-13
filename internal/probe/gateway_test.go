package probe

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const greeting = `{"op":10,"d":{"heartbeat_interval":41250}}`

func textFrame(body string) []byte {
	header := []byte{0x81, byte(len(body))}
	if len(body) >= 126 {
		header = []byte{0x81, 126, byte(len(body) >> 8), byte(len(body))}
	}
	return append(header, body...)
}

func TestGatewayHello(t *testing.T) {
	for _, body := range []string{greeting, greeting + strings.Repeat(" ", 90)} {
		if !gatewayHello(bytes.NewReader(textFrame(body))) {
			t.Fatal("valid hello rejected")
		}
	}
	for _, frame := range [][]byte{
		nil, {0x81}, {0x81, 126}, {0x81, 126, 0, 20}, {0x81, 127}, {0x81, 128}, {0x81, 126, 16, 1},
		{0x82, 1, 1}, {0x01, 1, 1}, {0xc1, 1, 1}, {0x81, 5, 0}, textFrame("invalid"),
		textFrame(`{"op":10}`), textFrame(`{"op":0,"d":{"heartbeat_interval":20}}`),
	} {
		if gatewayHello(bytes.NewReader(frame)) {
			t.Errorf("accepted malformed frame %x", frame)
		}
	}
}

func handshakeAccept(key string) string {
	expected := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	return base64.StdEncoding.EncodeToString(expected[:])
}

func TestGatewayOverTLS(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("Sec-WebSocket-Key")
		nonce, err := base64.StdEncoding.DecodeString(key)
		if err != nil || len(nonce) != 16 || r.Host != "gateway.discord.gg" || r.Method != "GET" || r.URL.RequestURI() != "/?v=10&encoding=json" ||
			r.Header.Get("Upgrade") != "websocket" || r.Header.Get("Sec-WebSocket-Version") != "13" ||
			r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Proto != "HTTP/1.1" {
			t.Errorf("unexpected handshake %+v", r)
			w.WriteHeader(400)
			return
		}
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		fmt.Fprintf(rw, "HTTP/1.1 101 Switching Protocols\r\nConnection: keep-alive, upgrade\r\nUpgrade: WebSocket\r\nSec-WebSocket-Accept: %s\r\n\r\n", handshakeAccept(key))
		rw.Write(textFrame(greeting))
		if err := rw.Flush(); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	tr := server.Client().Transport.(*http.Transport).Clone()
	tr.TLSClientConfig.ServerName = "example.com" // Test server's generated certificate.
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != "gateway.discord.gg:443" {
			return nil, fmt.Errorf("unexpected address %s", addr)
		}
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	tr.DisableKeepAlives = true
	tr.ForceAttemptHTTP2 = true
	row, issues := measure(t.Context(), probeClient(tr), applicationTargets[0], 1)
	if !row.OK || row.Kind != "gateway" || row.Detail != "Discord Gateway HELLO" {
		t.Fatalf("%+v %v", row, issues)
	}
}

func TestGatewayRejectionAndCancellation(t *testing.T) {
	for _, failure := range []string{"status", "key", "connection", "frame", "cancel", "late"} {
		t.Run(failure, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			c := probeClient(roundTrip(func(r *http.Request) (*http.Response, error) {
				resp := response(101, "", string(textFrame(greeting)))
				resp.Header.Set("Connection", "Upgrade")
				resp.Header.Set("Upgrade", "websocket")
				resp.Header.Set("Sec-WebSocket-Accept", handshakeAccept(r.Header.Get("Sec-WebSocket-Key")))
				switch failure {
				case "status":
					resp.StatusCode = 200
				case "key":
					resp.Header.Set("Sec-WebSocket-Accept", "invalid")
				case "connection":
					resp.Header.Set("Connection", "Notupgrade")
				case "frame":
					resp.Body = io.NopCloser(strings.NewReader("error"))
				case "late":
					// Even a complete greeting cannot win after cancellation.
					cancel()
				case "cancel":
					reader, writer := io.Pipe()
					t.Cleanup(func() { writer.Close() })
					resp.Body = reader
					time.AfterFunc(15*time.Millisecond, cancel)
				}
				return resp, nil
			}))
			start := time.Now()
			err := check(ctx, c, applicationTargets[0])
			if failure == "cancel" || failure == "late" {
				if err.code == "" || time.Since(start) > time.Second {
					t.Fatal(err)
				}
			} else if err.code != "gateway" {
				t.Fatal(err)
			}
		})
	}
	if got := checkGateway(t.Context(), nil, endpoint{}); got.code != "invalid" {
		t.Fatal(got)
	}
}
