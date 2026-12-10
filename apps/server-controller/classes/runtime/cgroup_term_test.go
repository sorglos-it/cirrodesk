package runtime

import (
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The cases of TermCgroup (U47): the grace podman could not give, over the
// cgroup. They run on the fake kernel of cgroup_test.go and a stand-in for the
// signal, so they run everywhere; what the signal itself does to a real
// process is in cgroup_term_linux_test.go.

type termCall struct {
	pid int
	rel string
}

// termRecorder puts a stand-in for the signal in place and returns what it was
// asked. fail names a task whose signal goes wrong. Call it after aKernel,
// which puts paths back at the end of the case.
func termRecorder(fail int) *[]termCall {
	var calls []termCall
	paths.termTask = func(pid int, rel string) error {
		calls = append(calls, termCall{pid, rel})
		if pid == fail {
			return errors.New("the signal went wrong")
		}
		return nil
	}
	return &calls
}

// Every task of the cgroup gets its signal, with the cgroup it has to be in,
// and the wait ends at the first look that finds the cgroup empty - it does not
// sit out termWait on tasks that went. It kills nothing: that is KillCgroup,
// after it.
func TestTermCgroupSignalsEveryTaskAndWaitsUntilTheCgroupIsEmpty(t *testing.T) {
	k := aKernel(t)
	const name = "cd-uhr-ad8c00e2"
	if _, err := ensureCgroup(name, Limits{}); err != nil {
		t.Fatal(err)
	}
	procs := cgroupDirOf(name) + "/cgroup.procs"
	k.write(procs, "4711\n4712\n")
	calls := termRecorder(0)
	var waited int
	// Tasks that catch SIGTERM and go: empty at the first look after the
	// signal.
	paths.sleep = func(time.Duration) {
		waited++
		k.write(procs, "")
	}
	n, err := TermCgroup(name)
	if err != nil || n != 2 {
		t.Fatalf("TermCgroup = %d, %v, want 2 tasks and no error", n, err)
	}
	rel := "/" + cgroupParent + "/" + name
	if want := []termCall{{4711, rel}, {4712, rel}}; !slices.Equal(*calls, want) {
		t.Fatalf("signalled %v, want %v", *calls, want)
	}
	if waited != 1 {
		t.Fatalf("looked %d times after the signal, want once: the cgroup was empty at the first look", waited)
	}
	if len(k.killed) != 0 {
		t.Fatalf("cgroup.kill was written (%v): TermCgroup only signals, the kill is KillCgroup's", k.killed)
	}
}

// Tasks that do not go: the wait ends at termWait, which is the grace podman
// gives (StopGrace), and not before. A line of cgroup.procs that is no number
// and a signal that goes wrong are said, and the other tasks still get theirs.
func TestTermCgroupWaitsNoLongerThanTheGrace(t *testing.T) {
	if termWait != StopGrace {
		t.Fatalf("termWait = %v, want the grace of a stop, %v", termWait, StopGrace)
	}
	k := aKernel(t)
	const name = "cd-uhr-ad8c00e2"
	if _, err := ensureCgroup(name, Limits{}); err != nil {
		t.Fatal(err)
	}
	k.write(cgroupDirOf(name)+"/cgroup.procs", "4711\nzz\n4713\n")
	calls := termRecorder(4713)
	var waited int
	paths.sleep = func(time.Duration) { waited++ }
	n, err := TermCgroup(name)
	if n != 3 {
		t.Fatalf("n = %d, want the 3 lines that were there", n)
	}
	if err == nil || !strings.Contains(err.Error(), `"zz"`) || !strings.Contains(err.Error(), "task 4713") {
		t.Fatalf("err = %v, want it to name the line zz and the task 4713", err)
	}
	rel := "/" + cgroupParent + "/" + name
	if want := []termCall{{4711, rel}, {4713, rel}}; !slices.Equal(*calls, want) {
		t.Fatalf("signalled %v, want %v", *calls, want)
	}
	if want := int(termWait / termPoll); waited != want {
		t.Fatalf("looked %d times, want %d: the wait is termWait and not more or less", waited, want)
	}
	if !HasCgroup(name) || len(k.killed) != 0 {
		t.Fatalf("the tasks that stayed were killed (%v): that is KillCgroup's, after this", k.killed)
	}
}

// An empty cgroup, or none at all - the state after a boot - answers 0 at once:
// no signal, no wait, and no warning in halt, which goes by this number.
func TestTermCgroupOfNothingAnswersAtOnce(t *testing.T) {
	k := aKernel(t)
	const name = "cd-uhr-ad8c00e2"
	calls := termRecorder(0)
	var waited int
	paths.sleep = func(time.Duration) { waited++ }
	if n, err := TermCgroup(name); n != 0 || err != nil {
		t.Fatalf("no cgroup: %d, %v, want 0 and no error", n, err)
	}
	if _, err := ensureCgroup(name, Limits{}); err != nil {
		t.Fatal(err)
	}
	k.write(cgroupDirOf(name)+"/cgroup.procs", "")
	if n, err := TermCgroup(name); n != 0 || err != nil {
		t.Fatalf("an empty cgroup: %d, %v, want 0 and no error", n, err)
	}
	if len(*calls) != 0 || waited != 0 {
		t.Fatalf("signalled %v and waited %d times for nothing", *calls, waited)
	}
	if _, err := TermCgroup("../etc"); !errors.Is(err, ErrName) {
		t.Fatalf("a name out of the tree: %v, want ErrName", err)
	}
}

// Membership is the kernel's own line, whole: not a cgroup whose name begins
// with this one, not one below it, not a line of a v1 hierarchy.
func TestInCgroupOfTakesOnlyTheWholeLine(t *testing.T) {
	was := paths
	t.Cleanup(func() { paths = was })
	paths.procRoot = t.TempDir()
	const rel = "/cd.apps/cd-uhr-ad8c00e2"
	for pid, c := range map[int]struct {
		file string
		want bool
	}{
		10: {"0::/cd.apps/cd-uhr-ad8c00e2\n", true},
		11: {"0::/cd.apps/cd-uhr-ad8c00e2-x\n", false},
		12: {"0::/cd.apps/cd-uhr-ad8c00e2/sub\n", false},
		13: {"1:name=systemd:/cd.apps/cd-uhr-ad8c00e2\n", false},
		14: {"0::/user.slice\n", false},
	} {
		dir := paths.procRoot + "/" + strconv.Itoa(pid)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dir+"/cgroup", []byte(c.file), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := inCgroupOf(pid, rel); got != c.want {
			t.Errorf("%q: %v, want %v", c.file, got, c.want)
		}
	}
	if inCgroupOf(99, rel) {
		t.Error("a task that is gone counted as a member")
	}
}
