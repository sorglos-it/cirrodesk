package runtime

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A15 on real rootless podman: what an app writes into /data is data and never
// a program (createArgs, noexec on /data). The app's own program here is a
// copy of the helper that holds the container up, written into the data folder
// as a file of the app's user with mode 0755 - what the app could write there
// itself. Started out of /data it is refused; the same bytes started as
// /cd/cd-hold run, so the refusal is the mount's and not a broken program's.
//
// It skips under the same conditions as the attack case on the podman home
// (realPodman and the other helpers of podman_real_linux_test.go), each with
// its reason.
func TestAttackAppRunsAProgramOutOfData(t *testing.T) {
	bin := realPodman(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	top := realAppData(t)
	p := NewPodman(bin)
	a := newRealApp(t, ctx, p, "org.cd.test-noexec"+strconv.Itoa(os.Getpid()))
	hold := realHold(t, top)
	image := "localhost/cd-test-noexec:1"
	a.importImage(t, ctx, image)

	prog, err := os.ReadFile(hold)
	if err != nil {
		t.Fatal(err)
	}
	own := a.home + "/" + DataSub + "/prog"
	if err := os.WriteFile(own, prog, 0o755); err != nil {
		t.Fatal(err)
	}
	// WriteFile's mode goes through the umask of this process.
	if err := os.Chmod(own, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(own, int(a.u.UID), int(a.u.GID)); err != nil {
		t.Fatal(err)
	}

	// Fatal and not a skip, as in the attack case: the import has proved that
	// podman works here for this user.
	if err := p.Create(ctx, a.container(image, hold)); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := p.Start(ctx, a.name, Limits{}); err != nil {
		t.Fatalf("start: %v", err)
	}
	run := func(cmd ...string) (code int, out, said string, err error) {
		var o, e, s bytes.Buffer
		code, err = p.Exec(ctx, Exec{Name: a.name, Command: cmd, Stdout: &o, Stderr: &e, Said: &s})
		return code, o.String(), e.String() + s.String(), err
	}

	// The control: the same bytes outside /data run.
	if code, _, said, err := run("/cd/cd-hold", "env"); err != nil || code != 0 {
		t.Fatalf("the program does not run outside /data either (%d, %v, %s), so a refusal "+
			"below would measure a broken program", code, err, said)
	}
	// The copy is where the attack starts it, as the host wrote it - seen from
	// inside the container. A file that is not there, or not executable, would
	// be refused too, and the case would be red for a reason of its own.
	code, out, said, err := run("/cd/cd-hold", "stat", "/data/prog")
	if want := fmt.Sprintf("755 %d", len(prog)); err != nil || code != 0 || strings.TrimSpace(out) != want {
		t.Fatalf("stat /data/prog in the container: %q (%d, %v, %s), want %q", out, code, err, said, want)
	}

	// The attack.
	code, out, said, err = run("/data/prog", "env")
	t.Logf("started out of /data: status %d, error %v, said %q", code, err, said)
	if err == nil && code == 0 {
		t.Fatalf("a program the app wrote into /data ran (%q)", out)
	}
	// Only "permission denied" and a status other than 0 are held, in any case
	// of letters: the words around them are crun's and podman's, and CI runs
	// podman 4.9.3 where this was measured with 5.4.2 (WSL, Debian 13, crun):
	// status 126, "Error: crun: the path `/data/prog` exists but it is not
	// executable: Operation not permitted: OCI permission denied".
	text := strings.ToLower(said)
	if err != nil {
		text += strings.ToLower(err.Error())
	}
	if !strings.Contains(text, "permission denied") {
		t.Errorf("started out of /data it failed, but not as refused: %d, %v, %q", code, err, said)
	}
}
