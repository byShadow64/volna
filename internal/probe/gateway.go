package probe

import (
	"context"
	"crypto/rand"
	"crypto/sha1" // RFC 6455 specifies SHA-1 for the opening handshake.
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// Check only the public Discord WebSocket greeting. No login, heartbeat,
// user messages or voice calls, even when the reported symptom is voice.
func checkGateway(ctx context.Context, client *http.Client, target endpoint) issue {
	if target.host != "gateway.discord.gg" || target.service != "discord" {
		return issue{"invalid", "Ошибка адреса"}
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "https://"+target.host+target.path, nil)
	if err != nil {
		return issue{"invalid", "Ошибка адреса"}
	}
	var nonce [16]byte
	rand.Read(nonce[:])
	key := base64.StdEncoding.EncodeToString(nonce[:])
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", key)

	// RFC 6455 uses HTTP/1.1 upgrade. Clone the existing transport to preserve
	// the candidate's actual proxy selection and CONNECT handling.
	c := *client
	c.Timeout = 0
	if base, ok := c.Transport.(*http.Transport); ok {
		tr := base.Clone()
		tr.Protocols = new(http.Protocols)
		tr.Protocols.SetHTTP1(true)
		tr.ForceAttemptHTTP2 = false
		defer tr.CloseIdleConnections()
		c.Transport = tr
	}
	resp, err := c.Do(req)
	if err != nil {
		return describe(err)
	}
	defer resp.Body.Close()
	stop := context.AfterFunc(ctx, func() { resp.Body.Close() })
	defer stop()

	bad := issue{"gateway", "Нет приветствия Discord Gateway"}
	expected := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	if resp.StatusCode != 101 || !strings.EqualFold(resp.Header.Get("Upgrade"), "websocket") ||
		!upgradeHeader(resp.Header.Values("Connection")) ||
		resp.Header.Get("Sec-WebSocket-Accept") != base64.StdEncoding.EncodeToString(expected[:]) {
		return bad
	}
	if !gatewayHello(resp.Body) {
		if ctx.Err() != nil {
			return describe(ctx.Err())
		}
		return bad
	}
	if ctx.Err() != nil {
		return describe(ctx.Err())
	}
	return issue{}
}

func upgradeHeader(values []string) bool {
	for _, value := range values {
		for token := range strings.SplitSeq(value, ",") {
			if strings.EqualFold(strings.TrimSpace(token), "upgrade") {
				return true
			}
		}
	}
	return false
}

// A hello sent without compression is one small, unmasked text frame.
func gatewayHello(r io.Reader) bool {
	var header [2]byte
	if _, err := io.ReadFull(r, header[:]); err != nil || header[0] != 0x81 || header[1] > 126 {
		return false
	}
	n := int(header[1])
	if n == 126 {
		if _, err := io.ReadFull(r, header[:]); err != nil {
			return false
		}
		n = int(binary.BigEndian.Uint16(header[:]))
		if n < 126 || n > 4096 {
			return false
		}
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return false
	}
	var hello struct {
		Op   int `json:"op"`
		Data struct {
			Interval int `json:"heartbeat_interval"`
		} `json:"d"`
	}
	return json.Unmarshal(body, &hello) == nil && hello.Op == 10 && hello.Data.Interval > 0
}
