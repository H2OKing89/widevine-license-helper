//go:build unix

package main

import (
	"errors"
	"os"
	"syscall"
)

var errUnsafeConfig = errors.New("unsafe configuration file")

// openConfigSimple opens the configuration file once, without following a
// final symlink and without blocking on a FIFO, then checks the descriptor it
// actually opened: a regular file with no group or other permissions. Checking
// the opened descriptor, rather than the path, leaves no window in which a
// replaced entry could be read unchecked. Linux uses a stricter variant that
// also pins the inode (config_open_linux.go).
func openConfigSimple(path string) (*os.File, error) {
	fd, e := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return nil, errUnsafeConfig
	}
	f := os.NewFile(uintptr(fd), path)
	if f == nil {
		_ = syscall.Close(fd)
		return nil, errUnsafeConfig
	}
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		_ = f.Close()
		return nil, errUnsafeConfig
	}
	return f, nil
}
