//go:build !windows

package main

import (
	"errors"
	"os"
)

func lockRecorder(string) (*os.File, error) {
	return nil, errors.New("the window recorder requires Windows")
}
