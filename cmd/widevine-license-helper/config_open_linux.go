//go:build linux

package main

import (
	"errors"
	"os"
	"syscall"
)

var errUnsafeConfig = errors.New("unsafe configuration file")

// Linux O_PATH pins the inspected inode without opening its content. Holding
// that descriptor prevents unlink/recreate races from reusing its inode number.
const linuxOPath = 0x200000

func openConfig(path string) (*os.File, error) { return openConfigWith(path, syscall.Open) }

// The injected readable open lets tests replace the directory entry between
// pinning and open without relying on scheduling or a blocking FIFO.
func openConfigWith(path string, open func(string, int, uint32) (int, error)) (*os.File, error) {
	pinnedFD, e := syscall.Open(path, linuxOPath|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if e != nil {
		return nil, errUnsafeConfig
	}
	pinned := os.NewFile(uintptr(pinnedFD), path)
	if pinned == nil {
		_ = syscall.Close(pinnedFD)
		return nil, errUnsafeConfig
	}
	defer func() { _ = pinned.Close() }() // O_PATH descriptor; nothing to flush
	before, e := pinned.Stat()
	if e != nil || !before.Mode().IsRegular() || before.Mode().Perm()&0077 != 0 {
		return nil, errUnsafeConfig
	}
	fd, e := open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return nil, errUnsafeConfig
	}
	f := os.NewFile(uintptr(fd), path)
	if f == nil {
		_ = syscall.Close(fd)
		return nil, errUnsafeConfig
	}
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || !os.SameFile(before, info) {
		_ = f.Close()
		return nil, errUnsafeConfig
	}
	return f, nil
}
