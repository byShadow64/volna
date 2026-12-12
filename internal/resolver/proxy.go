package resolver

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/byShadow64/volna/internal/profiles"
)

var errProxy = errors.New("не удалось открыть HTTPS-соединение через настроенный прокси")
var errSecureProxy = errors.New("защищённый DNS несовместим с настроенным прокси. Выберите стандартный профиль")
var proxyDomains = (profiles.Selection{Services: []string{"youtube", "discord"}}).Domains()

// Keep only the numeric status. A proxy can put arbitrary data, including
// credentials or local network details, in its reason phrase and headers.
type connectStatus int

func (connectStatus) Error() string { return errProxy.Error() }
func (connectStatus) Unwrap() error { return errProxy }

// ProxyStatus returns a rejected upstream CONNECT's HTTP status code or zero
// for success, a transport error or an invalid response.
func ProxyStatus(err error) int {
	var status connectStatus
	if errors.As(err, &status) {
		return int(status)
	}
	return 0
}

// The upstream proxy resolves only service domains. Never retry a rejected
// tunnel directly or send credentials from the environment.
func (r *Resolver) tunnel(ctx context.Context, p *url.URL, req *http.Request) (net.Conn, error) {
	if r.secure {
		return nil, errSecureProxy
	}
	if p.User != nil || p.Hostname() == "" || (p.Scheme != "http" && p.Scheme != "https") {
		return nil, errProxy
	}
	host := req.URL.Hostname()
	allowed := false
	for _, domain := range proxyDomains {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			allowed = true
			break
		}
	}
	if !allowed {
		return nil, errProxy
	}
	port := p.Port()
	if port == "" {
		port = "80"
		if p.Scheme == "https" {
			port = "443"
		}
	}
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	raw, err := r.dial(ctx, "tcp", net.JoinHostPort(p.Hostname(), port))
	if err != nil {
		return nil, errProxy
	}
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	ok := false
	defer func() {
		stop()
		if !ok {
			raw.Close()
		}
	}()
	deadline, _ := ctx.Deadline()
	if raw.SetDeadline(deadline) != nil {
		return nil, errProxy
	}
	c := raw
	if p.Scheme == "https" {
		secure := tls.Client(raw, &tls.Config{ServerName: p.Hostname(), MinVersion: tls.VersionTLS12})
		if secure.HandshakeContext(ctx) != nil {
			return nil, errProxy
		}
		c = secure
	}
	if req.Write(c) != nil {
		return nil, errProxy
	}
	headers := &io.LimitedReader{R: c, N: 16 << 10}
	reader := bufio.NewReader(headers)
	resp, err := http.ReadResponse(reader, req)
	if err != nil || resp.StatusCode < 100 || resp.StatusCode > 599 {
		return nil, errProxy
	}
	if resp.StatusCode != http.StatusOK {
		return nil, connectStatus(resp.StatusCode)
	}
	if !stop() || c.SetDeadline(time.Time{}) != nil {
		return nil, errProxy
	}
	ok = true
	if reader.Buffered() == 0 {
		return c, nil
	}
	// Preserve any application bytes read alongside the bounded response header.
	headers.N = math.MaxInt64
	return &bufferedTunnel{c, reader}, nil
}

type bufferedTunnel struct {
	net.Conn
	reader *bufio.Reader
}

func (c *bufferedTunnel) Read(buf []byte) (int, error) { return c.reader.Read(buf) }
