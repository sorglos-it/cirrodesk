//go:build !linux

package backup

import "errors"

// CirroDesk runs on Linux only; elsewhere the free space is not known, and a
// backup there does not start (tests set Store.Free).
func free(string) (int64, error) { return 0, errors.New("backup: free space is only known on Linux") }

// SameDevice is not known outside Linux.
func SameDevice(a, b string) (bool, error) { return false, nil }
