//go:build linux

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestSafeConfigOpen(t *testing.T) {
	dir := t.TempDir()
	regular := filepath.Join(dir, "regular")
	fifo := filepath.Join(dir, "fifo")
	link := filepath.Join(dir, "link")
	if e := os.WriteFile(regular, []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := syscall.Mkfifo(fifo, 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(regular, link); e != nil {
		t.Fatal(e)
	}
	f, e := openConfigWith(regular, syscall.Open)
	if e != nil {
		t.Fatalf("regular: %v", e)
	}
	f.Close()
	for _, path := range []string{fifo, link} {
		if f, e := openConfigWith(path, syscall.Open); e == nil {
			f.Close()
			t.Fatalf("nonregular accepted: %s", path)
		}
	}

	for _, kind := range []string{"symlink", "regular"} {
		t.Run("swap to "+kind, func(t *testing.T) {
			path := filepath.Join(dir, "swap-"+kind)
			if e := os.WriteFile(path, []byte("{}"), 0600); e != nil {
				t.Fatal(e)
			}
			f, e := openConfigWith(path, func(name string, flags int, mode uint32) (int, error) {
				if e := os.Remove(name); e != nil {
					return -1, e
				}
				if kind == "symlink" {
					if e := os.Symlink(regular, name); e != nil {
						return -1, e
					}
				} else {
					if e := os.WriteFile(name, []byte("{}"), 0600); e != nil {
						return -1, e
					}
				}
				return syscall.Open(name, flags, mode)
			})
			if e == nil {
				f.Close()
				t.Fatal("replacement accepted")
			}
		})
	}
	t.Run("swap to fifo before open", func(t *testing.T) {
		path := filepath.Join(dir, "swapped")
		if e := os.WriteFile(path, []byte("{}"), 0600); e != nil {
			t.Fatal(e)
		}
		flagsSeen := 0
		opened := make(chan error, 1)
		go func() {
			f, e := openConfigWith(path, func(name string, flags int, mode uint32) (int, error) {
				flagsSeen = flags
				if e := os.Remove(name); e != nil {
					return -1, e
				}
				if e := syscall.Mkfifo(name, 0600); e != nil {
					return -1, e
				}
				if flags&(syscall.O_NONBLOCK|syscall.O_NOFOLLOW) != (syscall.O_NONBLOCK | syscall.O_NOFOLLOW) {
					return -1, syscall.EINVAL
				}
				return syscall.Open(name, flags, mode)
			})
			if f != nil {
				f.Close()
			}
			opened <- e
		}()
		select {
		case e := <-opened:
			if e == nil {
				t.Fatal("swapped FIFO accepted")
			}
			if flagsSeen&(syscall.O_NONBLOCK|syscall.O_NOFOLLOW) != (syscall.O_NONBLOCK | syscall.O_NOFOLLOW) {
				t.Fatal("unsafe flags")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("open blocked")
		}
	})
}
