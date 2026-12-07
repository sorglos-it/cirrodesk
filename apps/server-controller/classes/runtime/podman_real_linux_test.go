package runtime

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/sorglos-it/cirrodesk/shared/config"
)

// The cases on real podman build their apps the way an activation does: a
// system user, its home under config.AppDataDir, the data folder, the runtime
// directory, an image in the user's own store and a container that is held up
// by a helper under config.BinDir. They need Linux, root, podman and useradd,
// and where one is missing they say NOT MEASURED and skip. Everything they
// make on this machine they take away again.

// realPodman is the podman of a case on real podman, or a skip that says what
// is missing.
func realPodman(t *testing.T) string {
	t.Helper()
	linuxOnly(t)
	if os.Geteuid() != 0 {
		t.Skip("NOT MEASURED: a system user and rootless podman for it need root")
	}
	bin, err := exec.LookPath("podman")
	if err != nil {
		t.Skipf("NOT MEASURED: podman is not installed: %v", err)
	}
	if _, err := os.Stat(paths.useradd); err != nil {
		t.Skipf("NOT MEASURED: no useradd here: %v", err)
	}
	return bin
}

// realAppData points paths.appData at a directory of this case and answers the
// directory above it, whose name is the case's own (realHold).
//
// The data directories lie where every app user can reach its own: the
// directories t.TempDir makes are root's and 0700, both levels of them.
func realAppData(t *testing.T) string {
	t.Helper()
	top := t.TempDir()
	for _, d := range []string{top, filepath.Dir(top)} {
		if err := os.Chmod(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for d := filepath.Dir(filepath.Dir(top)); d != "/"; d = filepath.Dir(d) {
		if st, err := os.Stat(d); err != nil || st.Mode().Perm()&0o001 == 0 {
			t.Skipf("NOT MEASURED: %s is not searchable for an app user", d)
		}
	}
	was := paths
	t.Cleanup(func() { paths = was })
	paths.appData = filepath.Join(top, "apps")
	if err := os.Mkdir(paths.appData, 0o755); err != nil {
		t.Fatal(err)
	}
	return top
}

// realApp is one app on real podman.
type realApp struct {
	app, name string
	u         User
	home      string
	p         *Podman
}

// newRealApp makes the user of app, its home, its data folder and its runtime
// directory, and takes all of it away when the case is over.
//
// The app should be named after the run (os.Getpid): the user, its store and
// its container are named after the app, and two runs at once on one machine
// sharing them failed - measured in one WSL, the cleanup of one dropped the
// user under the other.
func newRealApp(t *testing.T, ctx context.Context, p *Podman, app string) *realApp {
	t.Helper()
	name := UserName(app)
	u, err := EnsureUser(ctx, app)
	if err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		_ = p.Stop(bg, name)
		_ = p.Remove(bg, name)
		if au, err := ofName(name); err == nil {
			_, _ = p.run(bg, au, nil, []string{"system", "reset", "--force"}, nil, nil, nil)
		}
		// Rootless podman leaves a pause process of the user behind, and
		// userdel refuses a user that still runs anything.
		_ = exec.Command("pkill", "-KILL", "-u", name).Run()
		// A Stop that failed leaves the container's tasks in its cgroup, and
		// DropUser refuses while the cgroup holds one (ErrUserBusy).
		if HasCgroup(name) {
			_ = KillCgroup(name)
		}
		_ = DropCgroup(name)
		_ = DropRun(name)
		if err := DropUser(bg, app); err != nil {
			t.Errorf("cleanup: the user %s of this case stays on this machine: %v", name, err)
		}
		_ = os.RemoveAll(DataDirOf(app))
	})
	home := DataDirOf(app)
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(home, int(u.UID), int(u.GID)); err != nil {
		t.Fatal(err)
	}
	// What EnsureData does after the encryption, which this machine may not
	// have: the folder the container sees.
	if err := ensureDataSub(home+"/"+DataSub, u); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureRun(ctx, u); err != nil {
		t.Skipf("NOT MEASURED: the runtime directory: %v", err)
	}
	return &realApp{app: app, name: name, u: u, home: home, p: p}
}

// realHold puts the helper that holds a container up under config.BinDir
// (createArgs) and answers its path. Its name is of this run alone: the parent
// of t.TempDir comes out of os.MkdirTemp, its own base is a counter ("001") in
// every run.
func realHold(t *testing.T, top string) string {
	t.Helper()
	hold := filepath.Join(config.BinDir, "cd-test-hold-"+filepath.Base(filepath.Dir(top)))
	if _, err := os.Stat(config.BinDir); os.IsNotExist(err) {
		if err := os.MkdirAll(config.BinDir, 0o755); err != nil {
			t.Skipf("NOT MEASURED: %s: %v", config.BinDir, err)
		}
		// Removes only an empty directory: one this case made.
		t.Cleanup(func() { _ = os.Remove(config.BinDir) })
	}
	buildHelper(t, hold)
	t.Cleanup(func() { _ = os.Remove(hold) })
	return hold
}

// importImage puts an image without a registry into the app's own store: an
// almost empty root file system, imported as the app's user.
func (a *realApp) importImage(t *testing.T, ctx context.Context, image string) {
	t.Helper()
	tarPath := filepath.Join(a.home, "rootfs.tar")
	writeRootfs(t, tarPath, int(a.u.UID), int(a.u.GID))
	au, err := ofName(a.name)
	if err != nil {
		t.Fatal(err)
	}
	said := newCapped()
	if _, err := a.p.run(ctx, au, nil, []string{"import", tarPath, image}, nil, nil, said); err != nil {
		t.Skipf("NOT MEASURED: podman import as the app's user: %v (%s)", err, said.String())
	}
	_ = os.Remove(tarPath)
}

// container is the container of the app on image, held up by hold.
func (a *realApp) container(image, hold string) Container {
	return Container{Name: a.name, Image: image, UID: a.u.UID, GID: a.u.GID, DataDir: a.home, Hold: hold}
}
