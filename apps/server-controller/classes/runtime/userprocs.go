package runtime

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// ErrUserBusy says that a process of an app's user still ran after it was
// ended and the wait for it was over, or that the app's cgroup still holds a
// process. DropUser then leaves the user where it is: userdel would refuse it
// all the same.
var ErrUserBusy = errors.New("runtime: a process of the app's user still runs")

// How long endUser waits for the processes it signalled, in looks of
// userLookEvery each. SIGKILL cannot be caught, so what is left after this is
// a process the kernel does not let go of (in an uninterruptible wait), and a
// longer wait would hold the app's lock for nothing.
const (
	userWait      = 5 * time.Second
	userLookEvery = 50 * time.Millisecond
)

// endUser ends every process of uid and waits until none is left.
//
// A process belongs to uid when its real, effective or saved uid is uid - the
// same three userdel looks at before it refuses a user as "currently used".
// The number 1 and this process itself are never ended, whatever /proc says
// about them.
//
// uid 0 is refused before /proc is read: it is the number of root, never the
// number of an app, and a call with it could only be a mistake that ends the
// machine. The caller has held the number against the user database already
// (DropUser, ofUserDB); this is the wall that holds even if it did not.
func endUser(uid uint32) error {
	if uid == 0 {
		return errors.Join(ErrIdentity, errors.New("the processes of uid 0 are never an app's to end"))
	}
	pids, err := processesOf(uid)
	if err != nil {
		return errors.Join(ErrUserBusy, err)
	}
	var bad []error
	for _, pid := range pids {
		if err := paths.killUID(pid, uid); err != nil {
			bad = append(bad, fmt.Errorf("%d: %w", pid, err))
		}
	}
	for waited := time.Duration(0); ; waited += userLookEvery {
		left, err := processesOf(uid)
		if err != nil {
			return errors.Join(ErrUserBusy, err)
		}
		if len(left) == 0 {
			return nil
		}
		if waited >= userWait {
			return errors.Join(append([]error{ErrUserBusy,
				fmt.Errorf("uid %d still runs %v", uid, left)}, bad...)...)
		}
		paths.sleep(userLookEvery)
	}
}

// processesOf reads every process of uid out of paths.procRoot. A process that
// ends while it is read is no error: that is the ordinary case, not a fault.
func processesOf(uid uint32) ([]int, error) {
	entries, err := os.ReadDir(paths.procRoot)
	if err != nil {
		return nil, err
	}
	self := os.Getpid()
	var pids []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 1 || pid == self {
			continue
		}
		if usesUID(pid, uid) {
			pids = append(pids, pid)
		}
	}
	return pids, nil
}

// usesUID says whether the process pid runs with uid as its real, effective or
// saved uid, read from the line "Uid:" of /proc/<pid>/status. A process that
// is gone, or a line that cannot be read, is not one of uid's.
func usesUID(pid int, uid uint32) bool {
	b, err := os.ReadFile(paths.procRoot + "/" + strconv.Itoa(pid) + "/status")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(b), "\n") {
		rest, ok := strings.CutPrefix(line, "Uid:")
		if !ok {
			continue
		}
		// real, effective, saved, filesystem. The fourth follows the second
		// on every change but setfsuid, and userdel does not ask for it.
		f := strings.Fields(rest)
		if len(f) < 3 {
			return false
		}
		for _, w := range f[:3] {
			if n, err := strconv.ParseUint(w, 10, 32); err == nil && uint32(n) == uid {
				return true
			}
		}
		return false
	}
	return false
}
