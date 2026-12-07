//go:build unix

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestOpenConfigSimple(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, mode os.FileMode) string {
		p := filepath.Join(dir, name)
		if e := os.WriteFile(p, []byte("{}"), mode); e != nil {
			t.Fatal(e)
		}
		if e := os.Chmod(p, mode); e != nil {
			t.Fatal(e)
		}
		return p
	}
	regular := write("regular", 0600)
	f, e := openConfigSimple(regular)
	if e != nil {
		t.Fatalf("regular: %v", e)
	}
	f.Close()

	link := filepath.Join(dir, "link")
	if e := os.Symlink(regular, link); e != nil {
		t.Fatal(e)
	}
	fifo := filepath.Join(dir, "fifo")
	if e := syscall.Mkfifo(fifo, 0600); e != nil {
		t.Fatal(e)
	}
	for name, path := range map[string]string{
		"symlink":        link,
		"fifo":           fifo,
		"directory":      dir,
		"group-readable": write("group", 0640),
		"world-readable": write("world", 0604),
		"missing":        filepath.Join(dir, "missing"),
	} {
		done := make(chan error, 1)
		go func() {
			f, e := openConfigSimple(path)
			if f != nil {
				f.Close()
			}
			done <- e
		}()
		select {
		case e := <-done:
			if e == nil {
				t.Errorf("%s accepted", name)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: open blocked", name)
		}
	}
}
