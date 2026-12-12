package native

import (
	"errors"
	"io"
	"net"
	"os"
	"runtime"
	"sync"
	"time"
)

// Keep native socket-to-socket fast paths (including Linux splice) where
// available. Go's Windows TCP implementation falls back to buffered copies.
func relay(dst io.Writer, src io.Reader) (int64, error) {
	if runtime.GOOS == "windows" {
		return bufferedRelay(dst, src)
	}
	return io.Copy(dst, src)
}

var relayBuffers = sync.Pool{New: func() any { return new([32 << 10]byte) }}

func bufferedRelay(dst io.Writer, src io.Reader) (int64, error) {
	buf := relayBuffers.Get().(*[32 << 10]byte)
	// Hide WriterTo and ReaderFrom: otherwise CopyBuffer ignores our buffer,
	// and the Windows fallback allocates a fresh 32 KiB per direction.
	n, err := io.CopyBuffer(struct{ io.Writer }{dst}, struct{ io.Reader }{src}, buf[:])
	clear(buf[:])
	relayBuffers.Put(buf)
	return n, err
}

// Keep the normal transfer on the platform fast path. The only post-handshake
// deadline is set by the other direction after a successful TCP half-close.
// Continue receiving as long as the peer keeps sending response data.
func relayResponse(client, upstream net.Conn) {
	_, err := relay(client, upstream)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		bufferedRelay(client, drainingReader{upstream})
	}
}

type drainingReader struct{ conn net.Conn }

func (r drainingReader) Read(p []byte) (int, error) {
	if err := r.conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return 0, err
	}
	return r.conn.Read(p)
}
