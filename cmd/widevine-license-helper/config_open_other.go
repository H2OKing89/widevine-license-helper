//go:build !linux

package main

import (
	"errors"
	"os"
)

// Fail closed until descriptor-based safe opening is implemented and tested.
func openConfig(string) (*os.File, error) {
	return nil, errors.New("configuration unsupported on this platform")
}
