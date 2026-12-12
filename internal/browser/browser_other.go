//go:build !windows

package browser

import "errors"

func openServices([]string) error {
	return errors.New("Настройте адрес PAC в отдельном профиле браузера вручную")
}
