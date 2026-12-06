//go:build !linux

package backup

import "os"

// owner is only asked on Linux (TestUnpackOwnsWithOtherNumbers).
func owner(os.FileInfo) (int, int) { return -1, -1 }
