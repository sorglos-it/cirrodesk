package runtime

import (
	"context"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// userProcs lays out a /proc with one status file per process, each with the
// given line "Uid:", and puts stand-ins in place of killUID and sleep. The
// stand-in of killUID notes the number and takes the process away, unless the
// case names it in stays: that is how a process that does not end looks.
type userProcs struct {
	killed []int
	uids   []uint32
	stays  map[int]bool
	looks  int
}

func aUserProc(t *testing.T, uidLines map[int]string) *userProcs {
	t.Helper()
	f := &userProcs{stays: map[int]bool{}}
	root := t.TempDir()
	was := paths
	t.Cleanup(func() { paths = was })
	paths.procRoot = filepath.Join(root, "proc")
	for pid, line := range uidLines {
		d := filepath.Join(paths.procRoot, strconv.Itoa(pid))
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		status := "Name:\tcatatonit\nState:\tS (sleeping)\n" + line + "\nGid:\t5\t5\t5\t5\n"
		if err := os.WriteFile(filepath.Join(d, "status"), []byte(status), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	paths.killUID = func(pid int, uid uint32) error {
		f.killed = append(f.killed, pid)
		f.uids = append(f.uids, uid)
		if !f.stays[pid] {
			return os.RemoveAll(filepath.Join(paths.procRoot, strconv.Itoa(pid)))
		}
		return nil
	}
	paths.sleep = func(time.Duration) { f.looks++ }
	return f
}

// A process belongs to a uid by its real, effective or saved uid - the three
// userdel asks for - and by nothing else: not by the fourth number, not by a
// line it cannot read, and the number 1 and this process are never in the list.
func TestProcessesOfReadsTheUidLineOfEveryProcess(t *testing.T) {
	aUserProc(t, map[int]string{
		1:           "Uid:\t1234\t1234\t1234\t1234",
		100:         "Uid:\t1234\t1234\t1234\t1234",
		101:         "Uid:\t0\t1234\t0\t0",
		102:         "Uid:\t0\t0\t1234\t0",
		103:         "Uid:\t0\t0\t0\t1234",
		104:         "Uid:\t999\t999\t999\t999",
		105:         "Uid:\t1234",
		106:         "Uid:\t12345\t12345\t12345\t12345",
		os.Getpid(): "Uid:\t1234\t1234\t1234\t1234",
	})
	// A directory that is no process, and a process without a status file:
	// neither is an error, and neither is one of 1234's.
	if err := os.MkdirAll(filepath.Join(paths.procRoot, "self"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(paths.procRoot, "107"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := processesOf(1234)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	if want := []int{100, 101, 102}; !slices.Equal(got, want) {
		t.Fatalf("processes of 1234 = %v, want %v", got, want)
	}
}

// endUser ends every process of the uid, each with that uid, and nothing of
// anybody else's.
func TestEndUserEndsEveryProcessOfTheUid(t *testing.T) {
	f := aUserProc(t, map[int]string{
		200: "Uid:\t1234\t1234\t1234\t1234",
		201: "Uid:\t1234\t1234\t1234\t1234",
		300: "Uid:\t999\t999\t999\t999",
	})
	if err := endUser(1234); err != nil {
		t.Fatal(err)
	}
	slices.Sort(f.killed)
	if !slices.Equal(f.killed, []int{200, 201}) {
		t.Fatalf("ended %v, want 200 and 201", f.killed)
	}
	for _, uid := range f.uids {
		if uid != 1234 {
			t.Fatalf("a process was ended as one of uid %d", uid)
		}
	}
}

// uid 0 is root's: endUser refuses it before it reads /proc, and sends
// nothing - although every process of the machine would match.
func TestEndUserSendsNothingForUid0(t *testing.T) {
	f := aUserProc(t, map[int]string{400: "Uid:\t0\t0\t0\t0"})
	if err := endUser(0); !errors.Is(err, ErrIdentity) {
		t.Fatalf("endUser(0) = %v, want ErrIdentity", err)
	}
	if len(f.killed) != 0 {
		t.Fatalf("ended %v for uid 0", f.killed)
	}
}

// A process that is still there when the wait is over is ErrUserBusy, after
// exactly the looks the wait allows, and it names the number.
func TestEndUserSaysSoWhenAProcessStays(t *testing.T) {
	f := aUserProc(t, map[int]string{500: "Uid:\t1234\t1234\t1234\t1234"})
	f.stays[500] = true
	err := endUser(1234)
	if !errors.Is(err, ErrUserBusy) || !strings.Contains(err.Error(), "500") {
		t.Fatalf("endUser = %v, want ErrUserBusy naming 500", err)
	}
	if want := int(userWait / userLookEvery); f.looks != want {
		t.Fatalf("looked %d times, want %d", f.looks, want)
	}
}

// dropUserStand puts a user database of one entry in place of the real one,
// the app's user with this uid and this home, and a userdel that writes into
// the log it answers with. home is called once paths is set up, because
// DataDirOf reads paths.appData, which fakeUseradd sets.
func dropUserStand(t *testing.T, app, uid string, home func(app string) string) (log string) {
	t.Helper()
	log = fakeUseradd(t)
	// A cgroup tree of the case's own, empty: the real one of this machine
	// says nothing about an app of a case.
	paths.cgroupRoot = filepath.Join(t.TempDir(), "cgroup")
	name := UserName(app)
	h := home(app)
	paths.userDB = func(n string) (*user.User, error) {
		if n != name {
			return nil, user.UnknownUserError(n)
		}
		return &user.User{Username: name, Uid: uid, Gid: uid, HomeDir: h}, nil
	}
	if err := os.WriteFile(paths.subuid, []byte(name+":524288:65536\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return log
}

func userdelRan(t *testing.T, log string) bool {
	t.Helper()
	b, err := os.ReadFile(log)
	if errors.Is(err, os.ErrNotExist) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(b), "userdel")
}

// The processes of the user end BEFORE userdel runs, and they are found by the
// uid the user database has for this app's user.
func TestDropUserEndsTheProcessesOfItsUserFirst(t *testing.T) {
	app := "org.example.a"
	log := dropUserStand(t, app, "1234", DataDirOf)
	f := aUserProc(t, map[int]string{600: "Uid:\t1234\t1234\t1234\t1234", 601: "Uid:\t999\t999\t999\t999"})
	kill := paths.killUID
	paths.killUID = func(pid int, uid uint32) error {
		if userdelRan(t, log) {
			t.Errorf("userdel ran before process %d was ended", pid)
		}
		return kill(pid, uid)
	}
	if err := DropUser(context.Background(), app); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.killed, []int{600}) {
		t.Fatalf("ended %v, want 600", f.killed)
	}
	if !userdelRan(t, log) {
		t.Fatal("userdel did not run")
	}
}

// failingUserdel puts a userdel in place that writes said to stderr and ends
// with code. paths comes back with the cleanup of fakeUseradd.
func failingUserdel(t *testing.T, said string, code int) {
	t.Helper()
	dir := t.TempDir()
	out := filepath.Join(dir, "said")
	if err := os.WriteFile(out, []byte(said), 0o600); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ncat '" + out + "' >&2\nexit " + strconv.Itoa(code) + "\n"
	paths.userdel = filepath.Join(dir, "userdel")
	if err := os.WriteFile(paths.userdel, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
}

// A userdel that fails is named as such, with its status and what it said -
// not as ErrUser, which says there is no user, while the user is there. Only
// its status for a user that still runs a process brings ErrUserBusy, the
// state install.reasonFor has a reason for.
func TestDropUserNamesAUserdelThatFailed(t *testing.T) {
	app := "org.example.a"
	for _, c := range []struct {
		name string
		code int
		said string
		busy bool
	}{
		{"the user still runs a process", userdelBusy,
			"userdel: user " + UserName(app) + " is currently used by process 4242", true},
		{"another refusal", 1, "userdel: cannot lock /etc/passwd; try again later.", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dropUserStand(t, app, "1234", DataDirOf)
			aUserProc(t, map[int]string{601: "Uid:\t999\t999\t999\t999"})
			failingUserdel(t, c.said+"\n", c.code)
			err := DropUser(context.Background(), app)
			if !errors.Is(err, ErrUserDel) {
				t.Fatalf("%v, want ErrUserDel", err)
			}
			if errors.Is(err, ErrUser) {
				t.Errorf("%v says there is no user, while userdel refused one that is there", err)
			}
			if got := errors.Is(err, ErrUserBusy); got != c.busy {
				t.Errorf("ErrUserBusy %v for exit status %d, want %v", got, c.code, c.busy)
			}
			for _, want := range []string{"exit status " + strconv.Itoa(c.code), c.said} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("%q does not say %q", err, want)
				}
			}
		})
	}
}

// What userdel said reaches the journal, so it is bounded and holds no control
// or format character: an escape sequence, a carriage return, a reversal of
// the writing direction and a flood behind them.
func TestDropUserCutsWhatUserdelSaid(t *testing.T) {
	app := "org.example.a"
	dropUserStand(t, app, "1234", DataDirOf)
	aUserProc(t, map[int]string{601: "Uid:\t999\t999\t999\t999"})
	failingUserdel(t, "\x1b[31mred\x1b[0m\r‮turned\n"+strings.Repeat("x", 4*maxSaid), 1)
	err := DropUser(context.Background(), app)
	if !errors.Is(err, ErrUserDel) {
		t.Fatalf("%v, want ErrUserDel", err)
	}
	msg := err.Error()
	if len(msg) > 1024 {
		t.Errorf("the error is %d bytes long, want it cut", len(msg))
	}
	if strings.ContainsAny(msg, "\x1b\r‮") {
		t.Errorf("%q carries a control or format character of userdel", msg)
	}
	if !strings.Contains(msg, "red") || !strings.Contains(msg, "turned") {
		t.Errorf("%q lost the readable part of what userdel said", msg)
	}
}

// The wall: a user of uid 0, or one whose home is not this app's data
// directory - which is what a user of another app, or of nobody's app, looks
// like - is refused, no signal is sent, and userdel does not run.
func TestDropUserSendsNothingForUid0OrAForeignUser(t *testing.T) {
	for _, c := range []struct {
		what, uid string
		home      func(app string) string
		want      error
	}{
		{"uid 0", "0", DataDirOf, ErrIdentity},
		{"another home", "1234", func(string) string { return "/home/somebody" }, ErrHome},
	} {
		t.Run(c.what, func(t *testing.T) {
			app := "org.example.a"
			log := dropUserStand(t, app, c.uid, c.home)
			f := aUserProc(t, map[int]string{700: "Uid:\t" + c.uid + "\t" + c.uid + "\t" + c.uid + "\t0"})
			if err := DropUser(context.Background(), app); !errors.Is(err, c.want) {
				t.Fatalf("DropUser = %v, want %v", err, c.want)
			}
			if len(f.killed) != 0 {
				t.Fatalf("ended %v", f.killed)
			}
			if userdelRan(t, log) {
				t.Fatal("userdel ran")
			}
		})
	}
}

// A process that does not end leaves the user AND its ranges where they are:
// userdel would refuse the user, and a range freed under a running process
// could go to the next app.
func TestDropUserLeavesTheUserWhileAProcessRuns(t *testing.T) {
	app := "org.example.a"
	log := dropUserStand(t, app, "1234", DataDirOf)
	f := aUserProc(t, map[int]string{800: "Uid:\t1234\t1234\t1234\t1234"})
	f.stays[800] = true
	if err := DropUser(context.Background(), app); !errors.Is(err, ErrUserBusy) {
		t.Fatalf("DropUser = %v, want ErrUserBusy", err)
	}
	if userdelRan(t, log) {
		t.Fatal("userdel ran although a process of the user was left")
	}
	b, err := os.ReadFile(paths.subuid)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), UserName(app)+":") {
		t.Fatal("the range of the user was dropped although the user stays")
	}
}

// The lock: while the cgroup of the app still holds a process - one under the
// sub ids of the container - DropUser refuses with ErrUserBusy, on both paths,
// the user there and the user gone: no signal, no userdel, and /etc/subuid and
// /etc/subgid stay as they were.
func TestDropUserRefusesWhileTheCgroupHoldsAProcess(t *testing.T) {
	for _, there := range []bool{true, false} {
		t.Run(map[bool]string{true: "the user is there", false: "the user is gone"}[there], func(t *testing.T) {
			app := "org.example.a"
			log := dropUserStand(t, app, "1234", DataDirOf)
			if !there {
				paths.userDB = func(n string) (*user.User, error) { return nil, user.UnknownUserError(n) }
			}
			dir := cgroupDirOf(UserName(app))
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "cgroup.procs"), []byte("4242\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(paths.subgid, []byte(UserName(app)+":524288:65536\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			before := map[string][]byte{}
			for _, p := range []string{paths.subuid, paths.subgid} {
				b, err := os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
				before[p] = b
			}
			f := aUserProc(t, map[int]string{900: "Uid:\t1234\t1234\t1234\t1234"})
			if err := DropUser(context.Background(), app); !errors.Is(err, ErrUserBusy) {
				t.Fatalf("DropUser = %v, want ErrUserBusy", err)
			}
			if len(f.killed) != 0 {
				t.Fatalf("ended %v while the cgroup held a process", f.killed)
			}
			if userdelRan(t, log) {
				t.Fatal("userdel ran while the cgroup held a process")
			}
			for p, b := range before {
				now, err := os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
				if string(now) != string(b) {
					t.Fatalf("%s changed: %q, was %q", p, now, b)
				}
			}
		})
	}
}
