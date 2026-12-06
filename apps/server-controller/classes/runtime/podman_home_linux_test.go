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
)

// holdHelper is the program the case puts in place of cd-controller at
// /cd/cd-hold: "hold" keeps the container up, "write" writes a file the way an
// app writes into /data, "env" prints the environment the container got,
// "stat" prints the permission bits of a file in octal and its size, as the
// container sees them.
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
	case "stat":
		st, err := os.Stat(os.Args[2])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("%o %d\n", st.Mode().Perm(), st.Size())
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
	bin := realPodman(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	top := realAppData(t)
	p := NewPodman(bin)
	// An app of this run alone (newRealApp).
	a := newRealApp(t, ctx, p, "org.cd.test-podman-home"+strconv.Itoa(os.Getpid()))
	name := a.name
	hold := realHold(t, top)
	image := "localhost/cd-test-home:1"
	a.importImage(t, ctx, image)

	c := a.container(image, hold)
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
