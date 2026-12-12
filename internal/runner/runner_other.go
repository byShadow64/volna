//go:build !windows

package runner

import "errors"

func IsAdmin() bool { return false }

func launch(string, []string) (child, error) {
	return nil, errors.New("Запуск движка доступен только в Windows 10 и 11")
}
