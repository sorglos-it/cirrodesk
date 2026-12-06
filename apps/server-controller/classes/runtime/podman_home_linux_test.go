package runtime

import (
	"archive/tar"
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sorglos-it/cirrodesk/shared/config"
)

// holdHelper is the program the case puts in place of cd-controller at
// /cd/cd-hold: "hold" keeps the container up, "write" writes a file the way an
// app writes into /data, "env" prints the environment the container got.
const holdHelper = `package main

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
)

func main() {
	switch os.Args[1] {
	case "hold":
		c := make(chan os.Signal, 1)
		signal.Notify(c, syscall.SIGTERM, syscall.SIGINT)
		<-c
	case "write":
		if err := os.MkdirAll(filepath.Dir(os.Args[2]), 0o700); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := os.WriteFile(os.Args[2], []byte(os.Args[3]), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "env":
		for _, e := range os.Environ() {
			fmt.Println(e)
		}
	}
}
`

// The attack of the finding of 06.12.2026, carried out on real podman: an app
// writes containers.conf of its own user through /data, and the next container
// the controller creates for it carries what the app wrote. Here that is one
// environment variable; the same file names hooks, runtimes and conmon, which
// is code on this server as the app's user. The case is red for as long as
// /data reaches the configuration rootless podman reads for the app.
//
// It needs Linux, root and podman, and where one is missing it says NOT
// MEASURED. It changes this machine the way an activation does - a system
// user, a range in /etc/subuid and /etc/subgid, a file under config.BinDir -
// and takes all of it away again.
func TestAttackAppWritesThePodmanConfigurationOfItsUser(t *testing.T) {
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
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	// The data directories lie where every app user can reach its own: the
	// directories t.TempDir makes are root's and 0700, both levels of them.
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

	// An app of this run alone: the user, its store and its container are named
	// after the app, and two runs at once on one machine sharing them failed -
	// measured in one WSL, the cleanup of one dropped the user under the other.
	app := "org.cd.test-podman-home" + strconv.Itoa(os.Getpid())
	name := UserName(app)
	u, err := EnsureUser(ctx, app)
	if err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}
	p := NewPodman(bin)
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
		_ = DropCgroup(name)
		_ = DropRun(name)
		_ = DropUser(bg, app)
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

	// cd-hold has to lie under config.BinDir (createArgs), so the helper is
	// put there under a name of this run alone: the parent of t.TempDir comes
	// out of os.MkdirTemp, its own base is a counter ("001") in every run.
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

	// An image without a registry: an almost empty root file system,
	// imported as the app's user into the app's own store.
	image := "localhost/cd-test-home:1"
	tarPath := filepath.Join(home, "rootfs.tar")
	writeRootfs(t, tarPath, int(u.UID), int(u.GID))
	au, err := ofName(name)
	if err != nil {
		t.Fatal(err)
	}
	said := newCapped()
	if _, err := p.run(ctx, au, nil, []string{"import", tarPath, image}, nil, nil, said); err != nil {
		t.Skipf("NOT MEASURED: podman import as the app's user: %v (%s)", err, said.String())
	}
	_ = os.Remove(tarPath)

	c := Container{Name: name, Image: image, UID: u.UID, GID: u.GID, DataDir: home, Hold: hold}
	// Fatal and not a skip: the import above has proved that podman works here
	// for this user, so a create or start that fails is this change broken
	// (the data folder, its check in Create, the --volume) - and a skip would
	// pass the count in CI grey instead of red.
	up := func(step string) {
		t.Helper()
		if err := p.Create(ctx, c); err != nil {
			t.Fatalf("%s: create: %v", step, err)
		}
		if err := p.Start(ctx, name, Limits{}); err != nil {
			t.Fatalf("%s: start: %v", step, err)
		}
	}
	down := func() {
		_ = p.Stop(ctx, name)
		_ = p.Remove(ctx, name)
	}
	run := func(args ...string) string {
		t.Helper()
		var out, errOut bytes.Buffer
		code, err := p.Exec(ctx, Exec{Name: name, Command: append([]string{"/cd/cd-hold"}, args...),
			Stdout: &out, Stderr: &errOut})
		if err != nil || code != 0 {
			t.Fatalf("exec %q: %d, %v (%s)", args, code, err, errOut.String())
		}
		return out.String()
	}

	up("the first container")
	// Intermediate check: the variable is not there to begin with, so the
	// question below is about what the app wrote and nothing else.
	if strings.Contains(run("env"), "CD_PWNED=") {
		t.Fatal("CD_PWNED is set before the app wrote anything")
	}
	// The app: it writes where rootless podman reads containers.conf for its
	// user, if /data is that user's home.
	run("write", "/data/.config/containers/containers.conf", "[containers]\nenv = [\"CD_PWNED=1\"]\n")
	down()

	// The controller makes the container again, as an activation or an update
	// does.
	up("the second container")
	if strings.Contains(run("env"), "CD_PWNED=1") {
		t.Errorf("the app wrote containers.conf of its own user through /data, and the next container carries what it wrote")
	}
	down()
}

// buildHelper builds holdHelper statically into to: the container has no
// libraries, and a test binary may be linked against the host's.
func buildHelper(t *testing.T, to string) {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	if err := os.WriteFile(src, []byte(holdHelper), 0o600); err != nil {
		t.Fatal(err)
	}
	gobin := filepath.Join(goruntime.GOROOT(), "bin", "go")
	cmd := exec.Command(gobin, "build", "-o", to, src)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOFLAGS=", "GO111MODULE=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("NOT MEASURED: the helper does not build: %v (%s)", err, out)
	}
	if err := os.Chmod(to, 0o755); err != nil {
		t.Fatal(err)
	}
}

// writeRootfs writes a root file system with nothing but the mount points of
// the contract, owned by the app's user so that its podman can read it.
func writeRootfs(t *testing.T, path string, uid, gid int) {
	t.Helper()
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, d := range []string{"data/", "cd/", "tmp/"} {
		if err := tw.WriteHeader(&tar.Header{Name: d, Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(path, uid, gid); err != nil {
		t.Fatal(err)
	}
}
