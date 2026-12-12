package runner

import (
	"context"
	"errors"
	"time"
)

// DLLInitFailed identifies STATUS_DLL_INIT_FAILED before winws2 has processed
// any arguments. Only a confirmed process exit with this exact code is
// eligible for up to two retries. A failed cleanup, cancellation or another error
// must never cause a second launch.
const DLLInitFailed uint32 = 0xc0000142

var ErrDLLInit = errors.New("Windows не удалось инициализировать библиотеку движка (0xc0000142). Проверьте установку zapret2")

func WithInitRetry(ctx context.Context, attempt func() error) error {
	for _, delay := range [...]time.Duration{0, 500 * time.Millisecond, 1500 * time.Millisecond} {
		if delay > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := attempt(); err != ErrDLLInit {
			return err
		}
	}
	return ErrDLLInit
}
