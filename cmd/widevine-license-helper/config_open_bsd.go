//go:build unix && !linux

package main

import "os"

// configSupported reports whether this platform can load the configuration
// file safely. Unix systems other than Linux use the single-open variant.
const configSupported = true

func openConfig(path string) (*os.File, error) { return openConfigSimple(path) }
