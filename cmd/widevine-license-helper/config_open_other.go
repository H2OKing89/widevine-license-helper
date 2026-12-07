//go:build !unix

package main

import (
	"errors"
	"os"
)

// configSupported is false where permission bits cannot express "private to
// the owner" (Windows) or the descriptor semantics are missing. The helper
// fails closed until an equivalent safe opener is implemented and tested.
const configSupported = false

func openConfig(string) (*os.File, error) {
	return nil, errors.New("configuration unsupported on this platform")
}
