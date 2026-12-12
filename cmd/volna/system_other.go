//go:build !windows

package main

import "errors"

func engineBase() (string, error) { return "", errors.New("Требуется Windows") }
func lock() (func(), error)       { return nil, errors.New("Требуется Windows") }
func checkConflict() error        { return errors.New("Требуется Windows") }

// Permit terminal I/O for development on non-Windows systems.
func redirected() bool { return true }
