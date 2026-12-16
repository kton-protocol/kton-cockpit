//go:build windows

package ktonwatch

import "errors"

func restartAs(string) error { return errors.New("restart it by hand on Windows") }
