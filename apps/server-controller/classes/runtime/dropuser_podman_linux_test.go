package runtime

import (
	"context"
	"errors"
	"os"
	"strconv"
	"testing"
	"time"
)

// DropUser on real rootless podman, with two apps A and B on the machine.
//
// What it holds: while A's container runs in its cgroup, DropUser refuses
// with ErrUserBusy and the user stays. After what an uninstall does first -
// stop, remove, end the cgroup - DropUser takes the user, although rootless
// podman leaves a pause process of A's user behind outside the cgroup (the
// management calls run outside it), which userdel would refuse as "currently
// used by process". And nothing of B ends with A.
//
// It skips under the same conditions as the attack case on the podman home
// (realPodman and the other helpers of podman_real_linux_test.go), each with
// its reason.
func TestDropUserOnRealPodman(t *testing.T) {
	bin := realPodman(t)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	top := realAppData(t)
	p := NewPodman(bin)
	run := strconv.Itoa(os.Getpid())
	a := newRealApp(t, ctx, p, "org.cd.test-dropuser-a"+run)
	b := newRealApp(t, ctx, p, "org.cd.test-dropuser-b"+run)
	hold := realHold(t, top)
	image := "localhost/cd-test-drop:1"
	for _, x := range []*realApp{a, b} {
		x.importImage(t, ctx, image)
		// Fatal and not a skip, as in the attack case: the import has proved
		// that podman works here for this user.
		if err := p.Create(ctx, x.container(image, hold)); err != nil {
			t.Fatalf("%s: create: %v", x.name, err)
		}
		if err := p.Start(ctx, x.name, Limits{}); err != nil {
			t.Fatalf("%s: start: %v", x.name, err)
		}
	}
	t.Logf("uid of A %d, of B %d", a.u.UID, b.u.UID)

	// While A's container runs: refused, and the user and the container stay.
	if !HasCgroup(a.name) {
		t.Fatalf("A's container runs outside its cgroup, so the refusal below would measure nothing")
	}
	if err := DropUser(ctx, a.app); !errors.Is(err, ErrUserBusy) {
		t.Fatalf("DropUser while A's container runs: %v, want ErrUserBusy", err)
	}
	if _, err := ofName(a.name); err != nil {
		t.Fatalf("A's user is gone after DropUser refused: %v", err)
	}
	if up, err := p.Running(ctx, a.name); err != nil || !up {
		t.Fatalf("A's container after the refusal: running %v, %v", up, err)
	}

	// What an uninstall does before the user (install.Manager.halt, then
	// Engine.Remove): stop, remove, end the cgroup as Host.EndCgroup does.
	if err := p.Stop(ctx, a.name); err != nil {
		t.Fatalf("stop A: %v", err)
	}
	if err := p.Remove(ctx, a.name); err != nil {
		t.Fatalf("remove A: %v", err)
	}
	end := DropCgroup
	if HasCgroup(a.name) {
		end = KillCgroup
	}
	if err := end(a.name); err != nil {
		t.Fatalf("end A's cgroup: %v", err)
	}
	left, err := processesOf(a.u.UID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("processes of A's user after stop, remove and the cgroup: %v", left)
	ofB, err := processesOf(b.u.UID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ofB) == 0 {
		t.Fatal("B's user runs nothing, so that B survives would measure nothing")
	}

	if err := DropUser(ctx, a.app); err != nil {
		t.Fatalf("DropUser after the container is gone: %v", err)
	}
	if _, err := ofName(a.name); err == nil {
		t.Errorf("A's user is still there")
	}
	if left, err := processesOf(a.u.UID); err != nil || len(left) != 0 {
		t.Errorf("uid %d still runs %v (%v)", a.u.UID, left, err)
	}
	for _, pid := range ofB {
		if !usesUID(pid, b.u.UID) {
			t.Errorf("process %d of B ended with A", pid)
		}
	}
	if up, err := p.Running(ctx, b.name); err != nil || !up {
		t.Errorf("B's container after A's user went: running %v, %v", up, err)
	}
}
