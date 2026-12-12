package runner

import (
	"context"
	"errors"
	"time"
)

// Windows can return STATUS_DLL_INIT_FAILED before winws2 has processed
// any arguments. Only a confirmed process exit with this exact code is
// eligible for one retry. A failed cleanup, cancellation or another error
// must never cause a second launch.
const DLLInitFailed uint32 = 0xc0000142

var ErrDLLInit = errors.New("Windows не удалось инициализировать библиотеку движка (0xc0000142). Проверьте установку zapret2")

func WithInitRetry(ctx context.Context, attempt func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := attempt(); err != ErrDLLInit {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(500 * time.Millisecond):
		if err := ctx.Err(); err != nil {
			return err
		}
		return attempt()
	}
}
