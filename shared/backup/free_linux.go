package backup

import (
	"errors"
	"os"
	"syscall"
)

func free(dir string) (int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	// Bavail, not Bfree: what root alone may still write is no room for a
	// backup that runs beside the services of this machine.
	return int64(st.Bavail) * int64(st.Bsize), nil
}

// SameDevice reports whether a and b lie on one device: a broken disk then
// takes the data and their backup together.
func SameDevice(a, b string) (bool, error) {
	var x, y syscall.Stat_t
	if err := syscall.Stat(a, &x); err != nil {
		return false, err
	}
	if err := syscall.Stat(b, &y); err != nil {
		return false, err
	}
	return x.Dev == y.Dev, nil
}

// flock takes f for this open file, without waiting.
func flock(f *os.File) error {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return ErrBusy
	}
	return err
}
