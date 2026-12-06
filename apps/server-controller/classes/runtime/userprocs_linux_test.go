package runtime

import (
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// The real killUID: it ends a process of the uid it is given, and leaves one
// alone that runs as another uid - the check after the handle is open.
func TestKillUIDEndsOnlyAProcessOfThatUid(t *testing.T) {
	linuxOnly(t)
	own := uint32(os.Getuid())
	if own == 0 {
		// As root the processes get a number that is not root's: uid 0 is
		// refused, and that refusal is not what this case is about.
		own = 65534
	}
	// Each process is waited for by a goroutine of its own, and that is the
	// look: a killed child stays a zombie until it is waited for, and a signal
	// 0 still reaches a zombie, so asking the process would say "alive".
	start := func(t *testing.T) (int, <-chan error) {
		cmd := exec.Command("sleep", "30")
		if os.Getuid() == 0 {
			cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: own, Gid: own}}
		}
		if err := cmd.Start(); err != nil {
			t.Skipf("NOT MEASURED: no sleep here: %v", err)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		// The look below may have taken the one answer of Wait already, so
		// the end of the case waits for it only a moment.
		t.Cleanup(func() {
			_ = cmd.Process.Kill()
			select {
			case <-done:
			case <-time.After(time.Second):
			}
		})
		return cmd.Process.Pid, done
	}
	other, otherDone := start(t)
	if err := killUID(other, own+1); err != nil {
		t.Fatal(err)
	}
	select {
	case <-otherDone:
		t.Fatal("a process of another uid was ended")
	case <-time.After(500 * time.Millisecond):
	}
	mine, mineDone := start(t)
	if err := killUID(mine, own); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-mineDone:
		if err == nil {
			t.Fatal("the process of the uid ended by itself, not by the signal")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the process of the uid was not ended")
	}
}
