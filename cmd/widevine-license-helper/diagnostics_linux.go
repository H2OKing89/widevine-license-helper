//go:build linux

package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// createDiagnosticFile opens dir without following a final symlink, requires
// an existing directory owned by the effective user with no group or other
// permissions, and creates a new 0600 file inside it with O_EXCL and
// O_NOFOLLOW relative to that descriptor. It never creates or chmods dir and
// never opens an existing file.
func createDiagnosticFile(dir string) (*os.File, error) {
	// A trailing slash would make the kernel resolve a final symlink despite
	// O_NOFOLLOW, so strip it (keeping "/" itself).
	for len(dir) > 1 && strings.HasSuffix(dir, "/") {
		dir = dir[:len(dir)-1]
	}
	dfd, err := syscall.Open(dir, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	d := os.NewFile(uintptr(dfd), dir)
	if d == nil {
		_ = syscall.Close(dfd)
		return nil, errDiagnostics
	}
	defer func() { _ = d.Close() }() // read-only directory descriptor
	info, err := d.Stat()
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 || !ownedByEUID(info) {
		return nil, errDiagnostics
	}
	// Soft cap on retained files; concurrent helpers can each add one more.
	names, err := d.Readdirnames(maxDiagDirEntries)
	if (err != nil && !errors.Is(err, io.EOF)) || len(names) >= maxDiagDirEntries {
		return nil, errDiagnostics
	}
	for attempt := 0; attempt < 4; attempt++ {
		name, err := diagFileName()
		if err != nil || name == "" || filepath.Base(name) != name || name == "." || name == ".." {
			return nil, errDiagnostics
		}
		fd, err := syscall.Openat(dfd, name, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_APPEND, 0600)
		if errors.Is(err, syscall.EEXIST) {
			continue
		}
		if err != nil {
			return nil, errDiagnostics
		}
		f := os.NewFile(uintptr(fd), filepath.Join(dir, name))
		if f == nil {
			_ = syscall.Close(fd)
			return nil, errDiagnostics
		}
		// The umask may have narrowed the creation mode; set exactly 0600 on
		// the new descriptor (fchmod), then verify. Only this new file is
		// changed; on failure it is removed by name relative to dir.
		st, err := f.Stat()
		if err == nil && st.Mode().IsRegular() && ownedByEUID(st) && st.Mode().Perm() != 0600 {
			if err = f.Chmod(0600); err == nil {
				st, err = f.Stat()
			}
		}
		if err != nil || !st.Mode().IsRegular() || st.Mode().Perm() != 0600 || !ownedByEUID(st) {
			_ = f.Close()
			_ = syscall.Unlinkat(dfd, name)
			return nil, errDiagnostics
		}
		return f, nil
	}
	return nil, errDiagnostics
}

func ownedByEUID(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Geteuid()
}

// diagFileName is replaced only by tests.
var diagFileName = func() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return diagFilePrefix + time.Now().UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(b) + ".jsonl", nil
}
