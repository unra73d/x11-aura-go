package get

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
)

func TestLockOutlivesGarbageCollection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	if mine, err := claim(path); !mine || err != nil {
		t.Fatal(mine, err)
	}
	for range 5 {
		runtime.GC()
		time.Sleep(20 * time.Millisecond)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
		t.Error("the lock was released")
	}
}
