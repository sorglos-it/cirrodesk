package runtime

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// The signal path of TermCgroup on real processes (U47). Every process here is
// a child of this test, and every signal goes to one of them: the foreign
// process of the second case is a child as well, and only its line in a proc
// tree of this test says it is somebody else's.

// startScript runs a shell script of this test as a child and waits until it
// says it is ready - a signal before its trap is set would end it for the
// wrong reason. done closes when the child has ended and been waited for.
func startScript(t *testing.T, script string, attr *syscall.SysProcAttr) (*exec.Cmd, <-chan struct{}) {
	t.Helper()
	dir := t.TempDir()
	bin, ready := filepath.Join(dir, "child"), filepath.Join(dir, "ready")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, ready)
	cmd.SysProcAttr = attr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t.Cleanup(func() {
		select {
		case <-done:
		default:
			_ = cmd.Process.Kill()
			<-done
		}
	})
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(ready); err == nil {
			return cmd, done
		}
		if time.Now().After(deadline) {
			t.Fatal("the child did not get ready within 5 s")
		}
	}
}

// inProcTree writes the kernel's line for a task into the proc tree of this
// test (paths.procRoot).
func inProcTree(t *testing.T, pid int, rel string) {
	t.Helper()
	dir := paths.procRoot + "/" + strconv.Itoa(pid)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/cgroup", []byte("0::"+rel+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A task that catches SIGTERM gets it, ends by its own hand, and TermCgroup
// comes back as soon as the cgroup is empty - long before the grace is over.
func TestTermCgroupEndsATaskThatCatchesTheSignalBeforeTheGrace(t *testing.T) {
	k := aKernel(t)
	paths.procRoot = t.TempDir()
	const name = "cd-uhr-ad8c00e2"
	if _, err := ensureCgroup(name, Limits{}); err != nil {
		t.Fatal(err)
	}
	cmd, done := startScript(t, "trap 'exit 0' TERM\n: > \"$1\"\nwhile :; do sleep 0.05; done\n", nil)
	pid := cmd.Process.Pid
	inProcTree(t, pid, "/"+cgroupParent+"/"+name)
	procs := cgroupDirOf(name) + "/cgroup.procs"
	k.write(procs, strconv.Itoa(pid))
	// The kernel's part: a task that ended is out of cgroup.procs.
	go func() { <-done; _ = os.WriteFile(procs, nil, 0o600) }()

	start := time.Now()
	n, err := TermCgroup(name)
	took := time.Since(start)
	if n != 1 || err != nil {
		t.Fatalf("TermCgroup = %d, %v, want 1 and no error", n, err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the task is still there 5 s after TermCgroup came back")
	}
	if code := cmd.ProcessState.ExitCode(); code != 0 {
		t.Fatalf("the task ended with %v, want 0 from its own trap: it did not get SIGTERM", cmd.ProcessState)
	}
	if took > termWait/2 {
		t.Fatalf("TermCgroup took %v, want well under the grace of %v: it sat out a cgroup that was empty", took, termWait)
	}
}

// A number in cgroup.procs whose process is not in the cgroup - moved, or the
// number went to somebody else - gets no signal. The process here is a child of
// this test; the proc tree of the test says it is in another cgroup.
func TestTermCgroupSignalsNoProcessOutsideTheCgroup(t *testing.T) {
	k := aKernel(t)
	paths.procRoot = t.TempDir()
	was := termWait
	t.Cleanup(func() { termWait = was })
	termWait = 50 * time.Millisecond
	const name = "cd-uhr-ad8c00e2"
	if _, err := ensureCgroup(name, Limits{}); err != nil {
		t.Fatal(err)
	}
	// No trap: SIGTERM would end it at once.
	cmd, done := startScript(t, ": > \"$1\"\nexec sleep 30\n", nil)
	pid := cmd.Process.Pid
	inProcTree(t, pid, "/user.slice/user-1000.slice")
	k.write(cgroupDirOf(name)+"/cgroup.procs", strconv.Itoa(pid))

	if n, err := TermCgroup(name); n != 1 || err != nil {
		t.Fatalf("TermCgroup = %d, %v, want 1 and no error", n, err)
	}
	select {
	case <-done:
		t.Fatalf("a process outside the cgroup ended (%v): it got the signal", cmd.ProcessState)
	case <-time.After(300 * time.Millisecond):
	}

	// The numbers no app task ever has are refused before any handle.
	for _, p := range []int{0, 1, -1} {
		if err := termTask(p, "/"+cgroupParent+"/"+name); err == nil {
			t.Errorf("termTask(%d) = nil, want a refusal", p)
		}
	}
	// A task that is gone is no error: the signal had nothing left to do.
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	if err := termTask(gone.Process.Pid, "/"+cgroupParent+"/"+name); err != nil {
		t.Fatalf("termTask of a task that is gone = %v, want nil", err)
	}
}

// On the real tree, as root: a task that ignores SIGTERM is still there after
// TermCgroup, and KillCgroup after it ends it and takes the cgroup away - the
// order halt runs (install/remove.go).
func TestTermCgroupThenKillCgroupEndATaskThatIgnoresTheSignal(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("a cgroup of the real tree needs root")
	}
	was := termWait
	t.Cleanup(func() { termWait = was })
	termWait = 300 * time.Millisecond
	// A name no app has: the pid of this test.
	name := "cd-termtest-" + strconv.Itoa(os.Getpid())
	if _, err := ensureCgroup(name, Limits{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if HasCgroup(name) {
			_ = KillCgroup(name)
		}
		_ = DropCgroup(name)
	})
	dir, err := openCgroup(name)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	cmd, done := startScript(t, "trap '' TERM\n: > \"$1\"\nwhile :; do sleep 0.05; done\n",
		&syscall.SysProcAttr{UseCgroupFD: true, CgroupFD: int(dir.Fd())})
	if !HasCgroup(name) {
		t.Fatal("the preparation did not hold: the child is not in the cgroup")
	}

	n, err := TermCgroup(name)
	if n < 1 || err != nil {
		t.Fatalf("TermCgroup = %d, %v, want the task and no error", n, err)
	}
	select {
	case <-done:
		t.Fatalf("the task ended on SIGTERM (%v), but it ignores it: this case measures nothing", cmd.ProcessState)
	default:
	}
	if err := KillCgroup(name); err != nil {
		t.Fatalf("KillCgroup = %v", err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the task is still there 5 s after KillCgroup")
	}
	if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); !ok || ws.Signal() != syscall.SIGKILL {
		t.Fatalf("the task ended with %v, want SIGKILL from cgroup.kill", cmd.ProcessState)
	}
	if _, err := os.Stat(cgroupDirOf(name)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the cgroup is still there after the kill: %v", err)
	}
}
