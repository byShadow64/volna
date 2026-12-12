//go:build !windows

package browser

import "errors"

func openPanel(string) error {
	return errors.New("Откройте адрес панели в браузере")
}

func openServices([]string) error {
	return errors.New("Настройте адрес PAC в отдельном профиле браузера вручную")
}
