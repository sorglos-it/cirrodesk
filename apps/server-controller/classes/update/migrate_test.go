package update

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/access"
	"github.com/sorglos-it/cirrodesk/shared/config"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/enc"
	"github.com/sorglos-it/cirrodesk/shared/trust"
	"github.com/sorglos-it/cirrodesk/shared/tunnel"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// migrateRun is what the stand-in of cd-api migrate saw.
type migrateRun struct {
	calls   int
	program []byte // the bytes of the file it was started as
	mode    os.FileMode
	node    string
	in      []byte
	err     error // what it answers
}

// migrateFixture is a migration that has to go through: a database server
// (role db, schema account) with the cd-api of the new version lying ready
// and a standing approval for cd-api.
func migrateFixture(t testing.TB) (*installFixture, *migrateRun) {
	t.Helper()
	f := apiFixture(t)
	f.deps.Roles = []string{tunnel.RoleDB}
	key := make([]byte, 64)
	for i := range key {
		key[i] = byte(i)
	}
	f.deps.Migrate = &config.DB{Driver: config.DriverSQLite, Path: "/var/lib/cd/api/cd.db", Key: config.NewSecret(key)}
	f.deps.Node = "db-1"
	r := &migrateRun{}
	f.deps.RunMigrate = func(_ context.Context, file, node string, in []byte) (string, error) {
		r.calls++
		r.program, _ = os.ReadFile(file)
		if st, err := os.Stat(file); err == nil {
			r.mode = st.Mode().Perm()
		}
		r.node, r.in = node, bytes.Clone(in)
		return "1 Migration eingespielt.\n", r.err
	}
	return f, r
}

func (f *installFixture) migrateDecision() access.Decision {
	f.t.Helper()
	a, ok := core.Lookup(core.AppStore, core.ServiceController, core.ActMigrate)
	if !ok {
		f.t.Fatal("the contract has no migrate action")
	}
	params, err := json.Marshal(core.InstallParams{Target: f.target, Version: f.ver, SHA256: enc.Bytes(f.sha)})
	if err != nil {
		f.t.Fatal(err)
	}
	return access.Decision{
		Opened: tunnel.Opened{Open: wire.Open{App: core.AppStore, Service: core.ServiceController,
			Action: core.ActMigrate, Params: params}},
		Action: a, Core: true, User: f.user,
	}
}

func (f *installFixture) migrate() error {
	f.t.Helper()
	_, err := New(f.deps).Migrate(context.Background(), f.migrateDecision())
	return err
}

// The way through: the staged file is the release archive, and the program
// that runs is cd-api OUT of it, 0700; every unpacked file is gone afterwards,
// cd-store and cd-db as well. The account reaches it on its input in the form
// cd-api reads, and the node goes with it. Nothing of cd-api is installed here
// and the staged row is still there for an install.
//
// Against the copy of the whole staged file this replaced, the program that
// ran was the archive and the case fails on it (exit 126 in operation).
func TestMigrateRunsTheCheckedCopyWithTheAccountOnItsInput(t *testing.T) {
	f, r := migrateFixture(t)
	staged, err := os.ReadFile(f.stage + "/" + trust.AutoAPI)
	if err != nil || bytes.Equal(staged, newProgram) {
		t.Fatalf("the case did not stage an archive, so it measures nothing: %v", err)
	}
	if err := f.migrate(); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if r.calls != 1 || !bytes.Equal(r.program, newProgram) || r.node != "db-1" {
		t.Fatalf("ran %d times, node %q, cd-api out of the archive: %v", r.calls, r.node, bytes.Equal(r.program, newProgram))
	}
	if runtime.GOOS != "windows" && r.mode != 0o700 {
		t.Errorf("the copy was started with mode %v", r.mode)
	}
	got, err := config.ParseMigrate(r.in)
	if err != nil || got.Path != f.deps.Migrate.Path || !bytes.Equal(got.Key.Bytes(), f.deps.Migrate.Key.Bytes()) {
		t.Fatalf("the input is not the account: %v", err)
	}
	if left := f.leftovers(); len(left) != 0 {
		t.Errorf("left in BinDir: %v", left)
	}
	if f.whichProgram() != "old" {
		t.Errorf("a migration installed %s", f.whichProgram())
	}
	if st := f.st.staged[trust.AutoAPI]; st.State != "downloaded" {
		t.Errorf("the staged row is %q now", st.State)
	}
}

// Every wall in front of the start, and that none of them starts anything.
func TestMigrateRefusesBeforeAnythingRuns(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*installFixture)
		want   error
	}{
		"no schema account":  {func(f *installFixture) { f.deps.Migrate = nil }, ErrForbidden},
		"another target":     {func(f *installFixture) { f.target = trust.AutoWeb }, ErrForbidden},
		"another version":    {func(f *installFixture) { f.ver = "1.3.0" }, ErrVerify},
		"another checksum":   {func(f *installFixture) { f.sha = bytes.Repeat([]byte{1}, 32) }, ErrVerify},
		"no approval":        {func(f *installFixture) { f.deps.List = &trust.List{} }, ErrForbidden},
		"nothing lies ready": {func(f *installFixture) { delete(f.st.staged, trust.AutoAPI) }, ErrNothing},
		"no node ID":         {func(f *installFixture) { f.deps.Node = "" }, ErrInternal},
		"no runner":          {func(f *installFixture) { f.deps.RunMigrate = nil }, ErrInternal},
		"the file was changed after the stage": {func(f *installFixture) {
			mustWrite(f.t, f.stage+"/"+trust.AutoAPI, oldProgram)
		}, ErrVerify},
		// The checksum is right, the archive is not one: cd-api twice and
		// nothing else. The walk refuses it, and the first cd-api it had
		// already written is gone again.
		"a signed archive the walk refuses": {func(f *installFixture) {
			bad := rawTar(f.t, "cd-api", "cd-api")
			mustWrite(f.t, f.stage+"/"+trust.AutoAPI, bad)
			f.sha = sha(bad)
			st := f.st.staged[trust.AutoAPI]
			st.SHA256 = f.sha
			f.st.staged[trust.AutoAPI] = st
		}, ErrVerify},
	} {
		f, r := migrateFixture(t)
		c.change(f)
		err := f.migrate()
		if !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
		if r.calls != 0 {
			t.Errorf("%s: cd-api migrate was started", name)
		}
		// leftovers skips the program of the target, which is cd-api here.
		f.target = trust.AutoAPI
		if left := f.leftovers(); len(left) != 0 {
			t.Errorf("%s: left in BinDir: %v", name, left)
		}
	}
}

// A signed task stands in for the standing approval, as at install.
func TestMigrateWithAUserNeedsNoStandingApproval(t *testing.T) {
	f, r := migrateFixture(t)
	f.deps.List = &trust.List{}
	f.user = "admin"
	if err := f.migrate(); err != nil || r.calls != 1 {
		t.Fatalf("Migrate: %v, %d runs", err, r.calls)
	}
}

// A run that fails is ErrMigrate, and the copy is gone all the same.
func TestMigrateThatFailsIsItsOwnError(t *testing.T) {
	f, r := migrateFixture(t)
	r.err = errors.New("exit status 1")
	if err := f.migrate(); !errors.Is(err, ErrMigrate) {
		t.Fatalf("got %v", err)
	}
	if left := f.leftovers(); len(left) != 0 {
		t.Errorf("left in BinDir: %v", left)
	}
}

// RunMigrate itself, RUN against a program built for the case: the account is
// on the standard input and NOT in argv or the environment, the arguments are
// "migrate -node <node>", and the output is bounded.
func TestRunMigrateHandsTheAccountOnlyToTheInput(t *testing.T) {
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Skipf("LOUD SKIP: no go toolchain to build a program with: %v", err)
	}
	dir := t.TempDir()
	src := dir + "/main.go"
	mustWrite(t, src, []byte(`package main

import (
	"fmt"
	"io"
	"os"
	"strings"
)

func main() {
	in, _ := io.ReadAll(os.Stdin)
	fmt.Printf("args=%s\nenv=%d\nin=%s\n", strings.Join(os.Args[1:], " "), len(os.Environ()), in)
	fmt.Print(strings.Repeat("x", 1<<16))
	if os.Args[len(os.Args)-1] == "bad" {
		os.Exit(1)
	}
}
`))
	prog := dir + "/prog.exe"
	build := exec.Command(gobin, "build", "-o", prog, src)
	build.Dir = dir
	build.Env = append(os.Environ(), "GO111MODULE=off", "GOFLAGS=")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("the program for this case does not build: %v\n%s", err, out)
	}
	out, err := RunMigrate(context.Background(), prog, "db-1", []byte("secret-account"))
	if err != nil {
		t.Fatalf("RunMigrate: %v", err)
	}
	if !strings.Contains(out, "args=migrate -node db-1\n") || !strings.Contains(out, "in=secret-account\n") {
		t.Fatalf("the program saw:\n%.200s", out)
	}
	if strings.Contains(out[:strings.Index(out, "in=")], "secret") {
		t.Fatalf("the account was in argv or the environment:\n%.200s", out)
	}
	if !strings.Contains(out, "env=0\n") && runtime.GOOS != "windows" {
		t.Errorf("the program got an environment:\n%.200s", out)
	}
	if len(out) != maxMigrateOutput {
		t.Errorf("kept %d bytes of the output, want %d", len(out), maxMigrateOutput)
	}
	if _, err := RunMigrate(context.Background(), prog, "bad", nil); err == nil {
		t.Error("a program that ends with 1 gave no error")
	}
}
