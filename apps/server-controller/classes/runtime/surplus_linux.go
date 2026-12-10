//go:build linux

package runtime

import (
	"errors"
	"fmt"
	"strconv"
	"syscall"
)

// killTask ends one task, and it ends THAT task and no other.
//
// Between "this number is surplus" and the signal lies time, and the kernel
// hands numbers out again. A plain kill(2) on a number that was freed in that
// moment reaches whoever got it next - and on a machine that starts containers
// that is not a theoretical worry. So the number is first turned into a
// HANDLE on the process (pidfd_open), and the signal goes to the handle
// (pidfd_send_signal). A handle cannot be inherited by another process: either
// it still names the process this decided about, or opening it fails because
// that process is gone.
//
// The start time is checked once more against the handle, through
// /proc/<pid>/stat, before the signal: the handle closes the window between
// the check and the signal, the start time is what makes the decision right in
// the first place. A number alone is not a process (surplus.go).
//
// Raw system calls and no foreign library: this repository carries no
// dependencies it does not need, and these two are two numbers and a struct.
func killTask(pid int, start uint64) error {
	if pid <= 1 {
		// 1 is the init of the machine and 0 means "every process in my
		// group" - kill(0, SIGKILL) would take the controller itself with it.
		// Neither can ever be a surplus task of an app.
		return fmt.Errorf("the number %d is never a surplus task of an app", pid)
	}
	fd, _, errno := syscall.Syscall(sysPidfdOpen, uintptr(pid), 0, 0)
	if errno != 0 {
		if errno == syscall.ESRCH {
			// Gone between reading and here. That is not a failure: the task
			// this was about no longer runs, which is what was wanted.
			return nil
		}
		return fmt.Errorf("pidfd_open %d: %w", pid, errno)
	}
	defer syscall.Close(int(fd))
	// The handle is open, so this number cannot change its meaning any more.
	// Now the one check that decides whether it was the right number at all.
	if t, ok := readTask(pid); !ok {
		return nil // gone in the meantime
	} else if t.start != start {
		return errors.New("the process " + strconv.Itoa(pid) +
			" is no longer the one this decided about: start time " +
			strconv.FormatUint(t.start, 10) + " instead of " +
			strconv.FormatUint(start, 10))
	}
	if _, _, errno := syscall.Syscall6(sysPidfdSendSignal, fd,
		uintptr(syscall.SIGKILL), 0, 0, 0, 0); errno != 0 && errno != syscall.ESRCH {
		return fmt.Errorf("pidfd_send_signal %d: %w", pid, errno)
	}
	return nil
}

// killUID ends one process of an app's user, and only while it still is one.
//
// The same handle as killTask, for the same reason. The handle does not hold
// the number: a process that ends frees its number, and the kernel may hand it
// to a new one while the handle is open. What makes this safe is where the
// signal goes - pidfd_send_signal sends it to the process the handle was
// opened on and to no other, so a number that went to somebody else gets
// nothing (ESRCH). The uid is read again after the handle is open, so a
// process that by now runs as another uid gets no signal either. Whether all
// of the user's processes really ended is the caller's look afterwards
// (endUser), not this one's.
func killUID(pid int, uid uint32) error {
	if pid <= 1 || uid == 0 {
		return fmt.Errorf("the number %d of uid %d is never a process of an app's user to end", pid, uid)
	}
	fd, _, errno := syscall.Syscall(sysPidfdOpen, uintptr(pid), 0, 0)
	if errno != 0 {
		if errno == syscall.ESRCH {
			return nil
		}
		return fmt.Errorf("pidfd_open %d: %w", pid, errno)
	}
	defer syscall.Close(int(fd))
	if !usesUID(pid, uid) {
		return nil
	}
	if _, _, errno := syscall.Syscall6(sysPidfdSendSignal, fd,
		uintptr(syscall.SIGKILL), 0, 0, 0, 0); errno != 0 && errno != syscall.ESRCH {
		return fmt.Errorf("pidfd_send_signal %d: %w", pid, errno)
	}
	return nil
}

// termTask sends SIGTERM to one task of an app's cgroup, and only while it
// still is one (TermCgroup).
//
// Never kill(2) on the bare number: between reading cgroup.procs and the
// signal the task may end and the kernel may hand its number to another
// process. The handle (pidfd_open) names the process it was opened on and no
// other; the cgroup is read after it is open, and the signal goes to the
// handle, so a number that went to somebody else gets nothing (ESRCH). There
// is no fallback to the bare number: pidfd_open needs Linux 5.3 and
// pidfd_send_signal 5.1, and cgroup.kill, which KillCgroup needs anyway,
// 5.14. That is also why this is not os.FindProcess: where pidfd_open fails,
// Go's FindProcess falls back to the bare number without a word
// (os/exec_unix.go, findProcess).
func termTask(pid int, rel string) error {
	if pid <= 1 {
		return fmt.Errorf("the number %d is never a task of an app", pid)
	}
	fd, _, errno := syscall.Syscall(sysPidfdOpen, uintptr(pid), 0, 0)
	if errno != 0 {
		if errno == syscall.ESRCH {
			return nil
		}
		return fmt.Errorf("pidfd_open %d: %w", pid, errno)
	}
	defer syscall.Close(int(fd))
	if !inCgroupOf(pid, rel) {
		return nil
	}
	if _, _, errno := syscall.Syscall6(sysPidfdSendSignal, fd,
		uintptr(syscall.SIGTERM), 0, 0, 0, 0); errno != 0 && errno != syscall.ESRCH {
		return fmt.Errorf("pidfd_send_signal %d: %w", pid, errno)
	}
	return nil
}

// The two numbers are the same on every architecture Linux offers them on;
// they are written out here because the standard library does not name them.
const (
	sysPidfdOpen       = 434
	sysPidfdSendSignal = 424
)
