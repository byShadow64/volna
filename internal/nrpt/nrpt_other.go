//go:build !windows

package nrpt

import (
	"errors"
	"os/exec"
)

func command(string) (*exec.Cmd, error) {
	return nil, errors.New("Системные правила DNS доступны только в Windows")
}

// Cleanup does nothing on platforms without Windows NRPT.
func Cleanup() error { return nil }
