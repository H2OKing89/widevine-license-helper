//go:build !linux

package main

import "os"

// Diagnostics fail closed where descriptor-relative safe creation is not
// implemented. The helper already refuses sessions on these platforms.
func createDiagnosticFile(string) (*os.File, error) { return nil, errDiagnostics }
