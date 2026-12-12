package native

import (
	"io"
	"runtime"
	"sync"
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
