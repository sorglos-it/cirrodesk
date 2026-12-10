package install

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/access"
	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/runtime"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/sign"
	"github.com/sorglos-it/cirrodesk/shared/task"
)

// The stand-ins of activate_test.go meet the two interfaces as they grew for
// the removals. No activation calls these.
func (a *apps) DeleteApp(_ context.Context, id string) error {
	if _, ok := a.rows[id]; !ok {
		return dbapi.ErrNotFound
	}
	delete(a.rows, id)
	return nil
}
func (s *sys) KeptSize(context.Context, string) (int64, error) { return 0, s.did("KeptSize") }
func (s *sys) EndCgroup(_ string) error                        { return s.did("EndCgroup") }
func (s *sys) TermCgroup(_ string) (int, error)                { return 0, s.did("TermCgroup") }

// box is this machine and this controller's store in one, for the removals:
// one trail of every call in the order it came, because what these cases hold
// is the order. It is runtime.Engine, System and Apps at once; their method
// names do not meet.
type box struct {
	trail    []string
	rows     map[string]dbapi.App
	licences map[string]sign.Envelope
	// fail names the call that fails with errBox, or with failWith where
	// that is set.
	fail     string
	failWith error
	// alsoFail names a second call that fails with errBox.
	alsoFail string
	// tasks is what TermCgroup found in the cgroup.
	tasks int
	// before runs at every call that takes a context, before the call looks
	// at it: where a case ends the channel, or holds a step until its
	// deadline. nil: nothing.
	before func(ctx context.Context, call string)
	// running and runErr are what Running answers.
	running bool
	runErr  error
	size    int64
	// activeAtHangup is what the row said when the channels were ended.
	activeAtHangup []bool
	hung           []string
	// images are the references RemoveImage was handed, users the user names
	// with them: the real Podman.RemoveImage refuses a name that is not a user
	// of ours, so a wrong name would only show as a warning.
	images []string
	users  []string
}

var errBox = errors.New("the box says no")

func newBox() *box {
	return &box{rows: map[string]dbapi.App{}, licences: map[string]sign.Envelope{}}
}

// at is a call that takes a context: what before does first, then the
// context, as every call to podman or the database heeds it, and then did.
func (b *box) at(ctx context.Context, call string) error {
	if b.before != nil {
		b.before(ctx, call)
	}
	if err := ctx.Err(); err != nil {
		b.trail = append(b.trail, call)
		return err
	}
	return b.did(call)
}

func (b *box) did(call string) error {
	b.trail = append(b.trail, call)
	if b.alsoFail == call {
		return errBox
	}
	if b.fail == call {
		if b.failWith != nil {
			return b.failWith
		}
		return errBox
	}
	return nil
}

// Engine.
func (b *box) LoadImage(context.Context, string, string) (string, error) {
	return "", b.did("LoadImage")
}
func (b *box) RemoveImage(ctx context.Context, user, ref string) error {
	b.images = append(b.images, ref)
	b.users = append(b.users, user)
	return b.at(ctx, "RemoveImage")
}
func (b *box) Create(context.Context, runtime.Container) error     { return b.did("Create") }
func (b *box) Start(context.Context, string, runtime.Limits) error { return b.did("Start") }
func (b *box) Stop(ctx context.Context, _ string) error            { return b.at(ctx, "Stop") }
func (b *box) Remove(ctx context.Context, _ string) error          { return b.at(ctx, "Remove") }
func (b *box) Exec(context.Context, runtime.Exec) (int, error)     { return 0, b.did("Exec") }
func (b *box) EndSurplus(context.Context, string) (int, error)     { return 0, b.did("EndSurplus") }
func (b *box) Running(ctx context.Context, _ string) (bool, error) {
	if err := b.at(ctx, "Running"); err != nil {
		return false, err
	}
	return b.running, b.runErr
}

// System.
func (b *box) EnsureUser(context.Context, string) (runtime.User, error) {
	return runtime.User{}, b.did("EnsureUser")
}
func (b *box) DropUser(ctx context.Context, _ string) error { return b.at(ctx, "DropUser") }
func (b *box) EnsureData(context.Context, string, runtime.User) (string, error) {
	return "", b.did("EnsureData")
}
func (b *box) DropData(ctx context.Context, _ string) error { return b.at(ctx, "DropData") }
func (b *box) EnsureRun(context.Context, runtime.User) (string, error) {
	return "", b.did("EnsureRun")
}
func (b *box) DropRun(string) error { return b.did("DropRun") }
func (b *box) KeptSize(ctx context.Context, _ string) (int64, error) {
	if err := b.at(ctx, "KeptSize"); err != nil {
		return 0, err
	}
	// As runtime.KeptSize: a count whose channel has ended counts nothing.
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return b.size, nil
}
func (b *box) EndCgroup(string) error { return b.did("EndCgroup") }
func (b *box) TermCgroup(string) (int, error) {
	if err := b.did("TermCgroup"); err != nil {
		return 0, err
	}
	return b.tasks, nil
}

// Apps.
func (b *box) App(ctx context.Context, id string) (dbapi.App, error) {
	if err := b.at(ctx, "App"); err != nil {
		return dbapi.App{}, err
	}
	row, ok := b.rows[id]
	if !ok {
		return dbapi.App{}, dbapi.ErrNotFound
	}
	return row, nil
}
func (b *box) PutApp(ctx context.Context, row dbapi.App) error {
	if err := b.at(ctx, "PutApp"); err != nil {
		return err
	}
	b.rows[row.ID] = row
	return nil
}
func (b *box) DeleteApp(ctx context.Context, id string) error {
	if err := b.at(ctx, "DeleteApp"); err != nil {
		return err
	}
	if _, ok := b.rows[id]; !ok {
		return dbapi.ErrNotFound
	}
	delete(b.rows, id)
	return nil
}
func (b *box) License(_ context.Context, app string) (sign.Envelope, int64, error) {
	env, ok := b.licences[app]
	if !ok {
		return sign.Envelope{}, 0, dbapi.ErrNotFound
	}
	return env, 1, nil
}
func (b *box) PutLicense(_ context.Context, app string, env sign.Envelope, _ int64) error {
	b.licences[app] = env
	return nil
}

func (b *box) hangup(app string) {
	b.trail = append(b.trail, "Hangup")
	b.hung = append(b.hung, app)
	b.activeAtHangup = append(b.activeAtHangup, b.rows[app].Active)
}

// installed is the row of an app that runs: a version, a manifest, grants and
// a checksum, all of which an uninstall that keeps the data has to clear.
func installed() dbapi.App {
	return dbapi.App{ID: testApp, Version: testVer, Store: testStore, Node: "ctl-1",
		Active: true, Manifest: []byte(`{"id":"org.sorglos.notes"}`), SHA256: bytes.Repeat([]byte{1}, 32),
		Grants: []string{"network"}, Image: testImage, KeptData: 7, Updated: 1}
}

func (b *box) deps() Deps {
	return Deps{State: b, Engine: b, Sys: b, Now: func() int64 { return testNow }, Hangup: b.hangup}
}

// removalOf is a checked channel of act: the signed task carries params, and
// the OPEN carries another app, so every case also measures which of the two
// is read.
func removalOf(t *testing.T, act string, params any) access.Decision {
	t.Helper()
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := core.Lookup(core.AppStore, core.ServiceController, act)
	d := access.Decision{Action: a, Core: true,
		Task: &task.Task{Installation: testInstall, Node: "ctl-1", App: core.AppStore,
			Service: core.ServiceController, Action: act, Params: raw}}
	d.Opened.Open.Params = json.RawMessage(`{"app":"org.example.other"}`)
	return d
}

func removeWith(t *testing.T, d Deps, act string, keep bool) ([]byte, error) {
	t.Helper()
	m := New(d)
	switch act {
	case core.ActDeactivate:
		return m.Deactivate(t.Context(), removalOf(t, act, core.AppParams{App: testApp}))
	case core.ActUninstall:
		return m.Uninstall(t.Context(), removalOf(t, act, core.UninstallParams{App: testApp, KeepData: keep}))
	default:
		return m.DeleteData(t.Context(), removalOf(t, act, core.AppParams{App: testApp}))
	}
}

// run is one removal and its answer: {}, but for an uninstall that keeps the
// data, which answers the size it wrote into the row (core.UninstallResult).
func run(t *testing.T, b *box, act string, keep bool) error {
	t.Helper()
	res, err := removeWith(t, b.deps(), act, keep)
	if err != nil {
		return err
	}
	if act != core.ActUninstall || !keep {
		if string(res) != "{}" {
			t.Fatalf("result %q, want {}", res)
		}
		return nil
	}
	r, perr := core.ParseUninstallResult(res)
	if perr != nil || r.KeptData != b.rows[testApp].KeptData {
		t.Fatalf("result %q, %v, want the size of the row %d", res, perr, b.rows[testApp].KeptData)
	}
	return nil
}

// after is the trail without the reads of the row.
func (b *box) after() []string {
	return slices.DeleteFunc(slices.Clone(b.trail), func(s string) bool { return s == "App" })
}

func wantTrail(t *testing.T, b *box, want ...string) {
	t.Helper()
	if got := b.after(); !slices.Equal(got, want) {
		t.Fatalf("calls %v, want %v", got, want)
	}
}

func TestDeactivateStopsButKeepsEverything(t *testing.T) {
	b := newBox()
	b.rows[testApp], b.running = installed(), true
	b.licences[testApp] = sign.Envelope{}
	if err := run(t, b, core.ActDeactivate, false); err != nil {
		t.Fatal(err)
	}
	// The row first, then the channels, then the container and its cgroup -
	// and nothing of the data, the user, the image or the container record.
	wantTrail(t, b, "PutApp", "Hangup", "Running", "Stop", "EndCgroup")
	want := installed()
	if got := b.rows[testApp]; got.Active || got.Version != want.Version || got.KeptData != 7 ||
		!slices.Equal(got.Grants, want.Grants) || string(got.Manifest) != string(want.Manifest) ||
		got.Updated != testNow {
		t.Fatalf("row %+v", got)
	}
	if !slices.Equal(b.hung, []string{testApp}) || b.activeAtHangup[0] {
		t.Fatalf("the channels were ended for %v while the row said active=%v", b.hung, b.activeAtHangup)
	}
	if _, ok := b.licences[testApp]; !ok {
		t.Fatal("the licence is gone")
	}
}

func TestDeactivateTwiceStopsAgainAndSaysOk(t *testing.T) {
	b := newBox()
	row := installed()
	row.Active = false
	b.rows[testApp], b.running = row, true
	if err := run(t, b, core.ActDeactivate, false); err != nil {
		t.Fatal(err)
	}
	// No second write of the row; the stop and the end run again.
	wantTrail(t, b, "Hangup", "Running", "Stop", "EndCgroup")
}

func TestDeactivateOfNoInstalledAppIsNotFound(t *testing.T) {
	for name, rows := range map[string]map[string]dbapi.App{
		"no row":         {},
		"kept data only": {testApp: {ID: testApp, Store: testStore, Node: "ctl-1", KeptData: 9}},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBox()
			b.rows = rows
			if err := run(t, b, core.ActDeactivate, false); !errors.Is(err, ErrNotFound) {
				t.Fatalf("got %v, want ErrNotFound", err)
			}
			wantTrail(t, b)
		})
	}
}

func TestADeactivationWhoseRowFailedStopsNothing(t *testing.T) {
	b := newBox()
	b.rows[testApp], b.running, b.fail = installed(), true, "PutApp"
	if err := run(t, b, core.ActDeactivate, false); !errors.Is(err, errBox) {
		t.Fatalf("got %v", err)
	}
	wantTrail(t, b, "PutApp")
}

// A stop that fails is no longer the answer (U47). Until then this case held
// the opposite: no cgroup kill behind a failed stop, because the kill would
// have come without grace and an app could lose what it had not written out,
// and the price was that the processes of an app the admin took back kept
// running for as long as podman hung. Now the cgroup gives the grace itself -
// SIGTERM and runtime.StopGrace (TermCgroup) - and only then kills
// (EndCgroup), so both hold: the grace, and an end. Deactivation and
// uninstall go on, and the journal says that podman did not stop the app.
//
// And podman gets its stop once more after the kill (U53), so its record says
// exited and the rm after it goes through. That stop fails here too - after a
// kill it answers 125 - and the removal goes on all the same.
func TestAStopThatFailsGivesTheGraceOverTheCgroup(t *testing.T) {
	for _, c := range []struct {
		act   string
		trail []string
	}{
		{core.ActDeactivate, []string{"PutApp", "Hangup", "Running", "Stop", "TermCgroup", "EndCgroup", "Stop"}},
		{core.ActUninstall, []string{"PutApp", "Hangup", "Running", "Stop", "TermCgroup", "EndCgroup", "Stop",
			"Remove", "RemoveImage", "DropRun", "DropData", "DeleteApp", "DropUser"}},
	} {
		t.Run(c.act, func(t *testing.T) {
			b := newBox()
			b.rows[testApp], b.running, b.fail, b.tasks = installed(), true, "Stop", 2
			var buf bytes.Buffer
			d := b.deps()
			d.Log = slog.New(slog.NewTextHandler(&buf, nil))
			if _, err := removeWith(t, d, c.act, false); err != nil {
				t.Fatalf("got %v, want the removal to go on after the cgroup ended the app", err)
			}
			if row, ok := b.rows[testApp]; ok && row.Active {
				t.Fatal("the row says active")
			}
			wantTrail(t, b, c.trail...)
			if got := buf.String(); !strings.Contains(got, "level=WARN") || !strings.Contains(got, "app="+testApp) ||
				!strings.Contains(got, "tasks=2") || !strings.Contains(got, "did not stop") {
				t.Fatalf("journal %q", got)
			}
		})
	}
}

// And a cgroup that does not end - a task that survives cgroup.kill - stops
// the removal at the step container: nothing after it runs, the row stays,
// and the same action again, in a new task, goes on from there.
func TestAStopAndACgroupThatBothFailStopTheRemoval(t *testing.T) {
	b := newBox()
	b.rows[testApp], b.running, b.fail, b.alsoFail, b.tasks = installed(), true, "Stop", "EndCgroup", 1
	var buf bytes.Buffer
	d := b.deps()
	d.Log = slog.New(slog.NewTextHandler(&buf, nil))
	if _, err := removeWith(t, d, core.ActUninstall, false); !errors.Is(err, errBox) {
		t.Fatalf("got %v, want the failed EndCgroup", err)
	}
	wantTrail(t, b, "PutApp", "Hangup", "Running", "Stop", "TermCgroup", "EndCgroup")
	if _, ok := b.rows[testApp]; !ok {
		t.Fatal("the row went although the app's tasks may still run")
	}
	if got := buf.String(); !strings.Contains(got, "step=container") {
		t.Fatalf("journal %q", got)
	}
}

// A Stop that fails over a cgroup that holds nothing - the tasks went before
// the deadline, or never were - is said all the same (P382-2): podman failed,
// and that is worth a line even where nothing was left to end.
func TestAStopThatFailsOverAnEmptyCgroupIsSaid(t *testing.T) {
	b := newBox()
	b.rows[testApp], b.running, b.fail = installed(), true, "Stop"
	var buf bytes.Buffer
	d := b.deps()
	d.Log = slog.New(slog.NewTextHandler(&buf, nil))
	if _, err := removeWith(t, d, core.ActDeactivate, false); err != nil {
		t.Fatal(err)
	}
	wantTrail(t, b, "PutApp", "Hangup", "Running", "Stop", "TermCgroup", "EndCgroup")
	if got := buf.String(); !strings.Contains(got, "level=WARN") || !strings.Contains(got, "did not stop") ||
		!strings.Contains(got, "tasks=0") {
		t.Fatalf("journal %q", got)
	}
}

// After a boot podman cannot answer for an app no channel opened yet (its
// runtime directory is a tmpfs). That must not hold a deactivation up: the
// cgroup needs nobody's answer. Its cgroup is empty then, so TermCgroup finds
// nothing, nothing waits, and nothing is said.
func TestARunningThatCannotAnswerLeavesTheEndToTheCgroup(t *testing.T) {
	b := newBox()
	b.rows[testApp], b.runErr = installed(), errBox
	var buf bytes.Buffer
	d := b.deps()
	d.Log = slog.New(slog.NewTextHandler(&buf, nil))
	if _, err := removeWith(t, d, core.ActDeactivate, false); err != nil {
		t.Fatal(err)
	}
	wantTrail(t, b, "PutApp", "Hangup", "Running", "TermCgroup", "EndCgroup")
	if got := buf.String(); strings.Contains(got, "level=WARN") {
		t.Fatalf("an empty cgroup was reported: %q", got)
	}
}

func TestUninstallKeepData(t *testing.T) {
	b := newBox()
	b.rows[testApp], b.running, b.size = installed(), true, 4096
	b.licences[testApp] = sign.Envelope{}
	if err := run(t, b, core.ActUninstall, true); err != nil {
		t.Fatal(err)
	}
	wantTrail(t, b, "PutApp", "Hangup", "Running", "Stop", "EndCgroup", "Remove", "RemoveImage",
		"DropRun", "KeptSize", "PutApp")
	got := b.rows[testApp]
	if got.ID != testApp || got.Store != testStore || got.Node != "ctl-1" || got.Version != "" ||
		got.Active || got.KeptData != 4096 || got.Manifest != nil || got.SHA256 != nil ||
		got.Grants != nil || got.Image != "" || got.Updated != testNow {
		t.Fatalf("row %+v", got)
	}
	if _, ok := b.licences[testApp]; !ok {
		t.Fatal("the licence is gone")
	}
}

func TestUninstallDeleteData(t *testing.T) {
	b := newBox()
	b.rows[testApp] = installed()
	b.licences[testApp] = sign.Envelope{}
	if err := run(t, b, core.ActUninstall, false); err != nil {
		t.Fatal(err)
	}
	wantTrail(t, b, "PutApp", "Hangup", "Running", "EndCgroup", "Remove", "RemoveImage", "DropRun",
		"DropData", "DeleteApp", "DropUser")
	if !slices.Equal(b.images, []string{testImage}) {
		t.Fatalf("images removed %v, want the one the row names", b.images)
	}
	if _, ok := b.rows[testApp]; ok {
		t.Fatal("the row is still there")
	}
	if _, ok := b.licences[testApp]; !ok {
		t.Fatal("the licence is gone")
	}
}

// Every failure of the three last steps leaves neither data without a row nor
// a row without a user, and the same action again finishes it.
func TestAPurgeThatFailsLeavesNoDataWithoutRowAndNoRowWithoutUser(t *testing.T) {
	for _, call := range []string{"DropData", "DeleteApp", "DropUser"} {
		t.Run(call, func(t *testing.T) {
			b := newBox()
			b.rows[testApp], b.fail = installed(), call
			if err := run(t, b, core.ActUninstall, false); !errors.Is(err, errBox) {
				t.Fatalf("got %v", err)
			}
			tr := b.after()
			if tr[len(tr)-1] != call {
				t.Fatalf("calls after the failure: %v", tr)
			}
			_, rowLeft := b.rows[testApp]
			if (call != "DropUser") != rowLeft {
				t.Fatalf("after %s failed the row is there: %v", call, rowLeft)
			}
			// And the repeat finishes from there.
			b.fail, b.trail = "", nil
			if err := run(t, b, core.ActUninstall, false); err != nil {
				t.Fatal(err)
			}
			if _, ok := b.rows[testApp]; ok {
				t.Fatal("the repeat left the row")
			}
			if tr := b.after(); tr[len(tr)-1] != "DropUser" {
				t.Fatalf("the repeat did not end with the user: %v", tr)
			}
		})
	}
}

func TestUninstallOfNoRow(t *testing.T) {
	t.Run("without KeepData the rest goes", func(t *testing.T) {
		b := newBox()
		if err := run(t, b, core.ActUninstall, false); err != nil {
			t.Fatal(err)
		}
		wantTrail(t, b, "Hangup", "Running", "EndCgroup", "Remove", "DropRun",
			"DropData", "DeleteApp", "DropUser")
	})
	t.Run("with KeepData nothing is touched", func(t *testing.T) {
		b := newBox()
		if err := run(t, b, core.ActUninstall, true); err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(b.trail, func(s string) bool {
			return s == "DropData" || s == "DropUser" || s == "PutApp" || s == "DeleteApp"
		}) {
			t.Fatalf("calls %v", b.trail)
		}
	})
}

// A size that cannot be measured is no failure of the uninstall (U23): the
// row keeps the data with 0, not measured, the answer is {}, and the journal
// says it. Before, a failed count stopped the uninstall at the step data.
// Until U46 a channel that ended stopped the count as well; now the count runs
// past it like every step of a removal, on its own 15 s
// (TestARemovalOutlivesAChannelThatBrokeOff measures the size it writes).
func TestAKeptSizeThatFailsIsSaidAndTheUninstallStands(t *testing.T) {
	for _, c := range []struct {
		name     string
		ctx      context.Context
		failWith error
		reason   string
	}{
		{"the count fails", t.Context(), errBox, ""},
		{"its own deadline", t.Context(), context.DeadlineExceeded, reasonCancelled},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := newBox()
			b.rows[testApp], b.size = installed(), 4096
			if c.failWith != nil {
				b.fail, b.failWith = "KeptSize", c.failWith
			}
			var buf bytes.Buffer
			d := b.deps()
			d.Log = slog.New(slog.NewTextHandler(&buf, nil))
			res, err := New(d).Uninstall(c.ctx,
				removalOf(t, core.ActUninstall, core.UninstallParams{App: testApp, KeepData: true}))
			if err != nil || string(res) != "{}" {
				t.Fatalf("result %q, %v, want {}", res, err)
			}
			if got := b.rows[testApp]; got.KeptData != 0 || got.Version != "" {
				t.Fatalf("row %+v", got)
			}
			if tr := b.after(); tr[len(tr)-1] != "PutApp" {
				t.Fatalf("the row was not written after the failed count: %v", tr)
			}
			got := buf.String()
			if !strings.Contains(got, "level=WARN") || !strings.Contains(got, "app="+testApp) ||
				!strings.Contains(got, "could not be measured") ||
				(c.reason != "" && !strings.Contains(got, "reason="+c.reason)) {
				t.Fatalf("journal %q", got)
			}
		})
	}
}

func TestUninstallKeepDataOfKeptDataMeasuresAgain(t *testing.T) {
	b := newBox()
	b.rows[testApp] = dbapi.App{ID: testApp, Store: testStore, Node: "ctl-1", KeptData: 9}
	b.size = 12
	if err := run(t, b, core.ActUninstall, true); err != nil {
		t.Fatal(err)
	}
	if got := b.rows[testApp]; got.KeptData != 12 || got.Version != "" {
		t.Fatalf("row %+v", got)
	}
}

// The image goes with the uninstall, in that one place of the trail
// (Manager.dropImage): a row with no version is kept data, whose image went
// when it was uninstalled, and a row from before P5 names none - that one is
// said, since nothing else names it.
func TestUninstallTakesOnlyTheImageItsRowNames(t *testing.T) {
	for name, c := range map[string]struct {
		row  dbapi.App
		keep bool
		want []string
		left bool
	}{
		"installed, data dropped": {installed(), false, []string{testImage}, false},
		"installed, data kept":    {installed(), true, []string{testImage}, false},
		"kept data only":          {dbapi.App{ID: testApp, Store: testStore, Node: "ctl-1", KeptData: 9}, true, nil, false},
		"a row from before P5":    {func() dbapi.App { r := installed(); r.Image = ""; return r }(), false, nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBox()
			b.rows[testApp] = c.row
			var buf bytes.Buffer
			d := b.deps()
			d.Log = slog.New(slog.NewTextHandler(&buf, nil))
			if _, err := removeWith(t, d, core.ActUninstall, c.keep); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(b.images, c.want) {
				t.Fatalf("images removed %v, want %v", b.images, c.want)
			}
			for _, u := range b.users {
				if u != runtime.UserName(testApp) {
					t.Fatalf("image removed from the store of %q, want %q", u, runtime.UserName(testApp))
				}
			}
			if got := strings.Contains(buf.String(), "was left in the store"); got != c.left {
				t.Fatalf("journal says the image was left: %v, want %v (%q)", got, c.left, buf.String())
			}
		})
	}
}

// An image that cannot be removed does not stop the uninstall - it lies in the
// data directory, which DropData takes now or DeleteData later - but it is said,
// with the image and the reason.
func TestAnImageThatStaysIsSaidAndTheUninstallGoesOn(t *testing.T) {
	for _, keep := range []bool{false, true} {
		t.Run(map[bool]string{false: "data dropped", true: "data kept"}[keep], func(t *testing.T) {
			b := newBox()
			b.rows[testApp], b.fail = installed(), "RemoveImage"
			var buf bytes.Buffer
			d := b.deps()
			d.Log = slog.New(slog.NewTextHandler(&buf, nil))
			if _, err := removeWith(t, d, core.ActUninstall, keep); err != nil {
				t.Fatalf("a failed RemoveImage failed the uninstall: %v", err)
			}
			last := "DropUser"
			if keep {
				last = "PutApp"
			}
			if tr := b.after(); tr[len(tr)-1] != last {
				t.Fatalf("the uninstall stopped: %v", tr)
			}
			got := buf.String()
			if !strings.Contains(got, "could not be removed") || !strings.Contains(got, "image="+testImage) ||
				!strings.Contains(got, "reason=") {
				t.Fatalf("journal %q", got)
			}
		})
	}
}

func TestDeleteDataRemovesKeptData(t *testing.T) {
	b := newBox()
	b.rows[testApp] = dbapi.App{ID: testApp, Store: testStore, Node: "ctl-1", KeptData: 9}
	b.licences[testApp] = sign.Envelope{}
	if err := run(t, b, core.ActDeleteData, false); err != nil {
		t.Fatal(err)
	}
	wantTrail(t, b, "Running", "EndCgroup", "DropData", "DeleteApp", "DropUser")
	if _, ok := b.rows[testApp]; ok {
		t.Fatal("the row is still there")
	}
	if _, ok := b.licences[testApp]; !ok {
		t.Fatal("the licence is gone")
	}
}

func TestDeleteDataOfNoRowTakesWhatIsLeft(t *testing.T) {
	b := newBox()
	if err := run(t, b, core.ActDeleteData, false); err != nil {
		t.Fatal(err)
	}
	wantTrail(t, b, "Running", "EndCgroup", "DropData", "DeleteApp", "DropUser")
}

// DeleteData ends the cgroup before anything goes (the trails above), and an
// end that fails deletes nothing: data, row and user are all still there, and
// the journal says where it stopped.
func TestDeleteDataWhoseCgroupDoesNotEndDeletesNothing(t *testing.T) {
	b := newBox()
	b.rows[testApp] = dbapi.App{ID: testApp, Store: testStore, Node: "ctl-1", KeptData: 9}
	b.fail = "EndCgroup"
	var buf bytes.Buffer
	d := b.deps()
	d.Log = slog.New(slog.NewTextHandler(&buf, nil))
	if _, err := removeWith(t, d, core.ActDeleteData, false); !errors.Is(err, errBox) {
		t.Fatalf("err = %v, want the error of EndCgroup", err)
	}
	wantTrail(t, b, "Running", "EndCgroup")
	if _, ok := b.rows[testApp]; !ok {
		t.Fatal("the row is gone")
	}
	if got := buf.String(); !strings.Contains(got, "step=container") || !strings.Contains(got, "action=delete-data") {
		t.Fatalf("journal %q", got)
	}
}

// The take-back of a first activation whose container was made ends its
// cgroup before the user goes, as halt does: the processes under the sub ids
// end with it, and runtime.DropUser refuses while it still holds one.
func TestAFailedFirstActivationEndsTheCgroupBeforeItsUser(t *testing.T) {
	s := newStand(t)
	s.eng.fail = "Start"
	if _, err := s.activate(); err == nil {
		t.Fatal("Activate came off although Start failed")
	}
	end, user := slices.Index(s.sys.calls, "EndCgroup"), slices.Index(s.sys.calls, "DropUser")
	if end < 0 || user < 0 || end > user {
		t.Fatalf("calls %v: want EndCgroup before DropUser", s.sys.calls)
	}
}

func TestDeleteDataRefusesAnInstalledOrRunningApp(t *testing.T) {
	t.Run("installed", func(t *testing.T) {
		b := newBox()
		b.rows[testApp] = installed()
		if err := run(t, b, core.ActDeleteData, false); !errors.Is(err, ErrForbidden) {
			t.Fatalf("got %v", err)
		}
		wantTrail(t, b)
	})
	t.Run("running", func(t *testing.T) {
		b := newBox()
		b.rows[testApp] = dbapi.App{ID: testApp, KeptData: 9}
		b.running = true
		if err := run(t, b, core.ActDeleteData, false); !errors.Is(err, ErrForbidden) {
			t.Fatalf("got %v", err)
		}
		wantTrail(t, b, "Running")
	})
}

func TestRemovalsChangeNothingWhileTheAppIsHeld(t *testing.T) {
	for _, act := range []string{core.ActDeactivate, core.ActUninstall, core.ActDeleteData} {
		t.Run(act, func(t *testing.T) {
			b := newBox()
			b.rows[testApp] = installed()
			if act == core.ActDeleteData {
				b.rows[testApp] = dbapi.App{ID: testApp, KeptData: 9}
			}
			d := b.deps()
			var asked string
			d.Guard = func(app string) (func(), bool) { asked = app; return nil, false }
			if _, err := removeWith(t, d, act, false); !errors.Is(err, ErrBusy) || asked != testApp {
				t.Fatalf("got %v for %q", err, asked)
			}
			if len(b.trail) != 0 {
				t.Fatalf("calls %v while the app was held", b.trail)
			}
		})
	}
}

func TestTheGuardIsHeldToTheEnd(t *testing.T) {
	for _, act := range []string{core.ActDeactivate, core.ActUninstall, core.ActDeleteData} {
		t.Run(act, func(t *testing.T) {
			b := newBox()
			b.rows[testApp] = installed()
			if act == core.ActDeleteData {
				b.rows[testApp] = dbapi.App{ID: testApp, KeptData: 9}
			}
			d := b.deps()
			held := false
			d.Guard = func(string) (func(), bool) {
				held = true
				return func() { held = false }, true
			}
			// The last call of every removal is made while the app is held.
			last := false
			d.Sys = &heldSys{box: b, held: &held, last: &last}
			if _, err := removeWith(t, d, act, false); err != nil {
				t.Fatal(err)
			}
			if !last {
				t.Fatal("the last step ran outside the guard")
			}
			if held {
				t.Fatal("the guard was not given back")
			}
		})
	}
}

// heldSys says whether the guard was held at the last step of each removal:
// EndCgroup for a deactivation, DropUser for the other two.
type heldSys struct {
	*box
	held, last *bool
}

func (h *heldSys) EndCgroup(n string) error { *h.last = *h.held; return h.box.EndCgroup(n) }
func (h *heldSys) DropUser(ctx context.Context, app string) error {
	*h.last = *h.held
	return h.box.DropUser(ctx, app)
}

func TestRemovalsReadTheSignedTaskOnly(t *testing.T) {
	b := newBox()
	d := removalOf(t, core.ActDeactivate, core.AppParams{App: testApp})
	d.Task = nil
	if _, err := New(b.deps()).Deactivate(t.Context(), d); !errors.Is(err, ErrForbidden) {
		t.Fatalf("without a task: %v", err)
	}
	d = removalOf(t, core.ActUninstall, map[string]any{"app": testApp, "keepData": true, "more": 1})
	if _, err := New(b.deps()).Uninstall(t.Context(), d); !errors.Is(err, ErrVerify) {
		t.Fatalf("params that do not parse: %v", err)
	}
	if _, err := removeWith(t, Deps{}, core.ActDeleteData, false); !errors.Is(err, ErrInternal) {
		t.Fatalf("a Manager wired without its parts: %v", err)
	}
	if len(b.trail) != 0 {
		t.Fatalf("calls %v", b.trail)
	}
	// And the app of the task, not the one of the OPEN, is the one touched.
	b.rows[testApp] = installed()
	if err := run(t, b, core.ActDeactivate, false); err != nil || b.hung[0] != testApp {
		t.Fatalf("%v, ended %v", err, b.hung)
	}
}

func TestARemovalThatStopsSaysWhereInTheJournal(t *testing.T) {
	b := newBox()
	b.rows[testApp], b.fail = installed(), "DropUser"
	var buf bytes.Buffer
	d := b.deps()
	d.Log = slog.New(slog.NewTextHandler(&buf, nil))
	if _, err := removeWith(t, d, core.ActUninstall, false); err == nil {
		t.Fatal("no error")
	}
	if got := buf.String(); !strings.Contains(got, "step=user") || !strings.Contains(got, "action=uninstall") {
		t.Fatalf("journal %q", got)
	}
}

// A user that still runs a process after DropUser ended them is said as that,
// and not as "something else": it is the one cause an administrator can act on
// (runtime.ErrUserBusy).
func TestARemovalWhoseUserStaysSaysWhy(t *testing.T) {
	b := newBox()
	b.rows[testApp], b.fail, b.failWith = installed(), "DropUser", runtime.ErrUserBusy
	var buf bytes.Buffer
	d := b.deps()
	d.Log = slog.New(slog.NewTextHandler(&buf, nil))
	if _, err := removeWith(t, d, core.ActUninstall, false); !errors.Is(err, runtime.ErrUserBusy) {
		t.Fatalf("err = %v, want ErrUserBusy", err)
	}
	if got := buf.String(); !strings.Contains(got, "step=user") ||
		!strings.Contains(got, `reason="`+reasonUserBusy+`"`) {
		t.Fatalf("journal %q", got)
	}
}

// A first activation that fails takes its user back, and where the user stays
// that is one more line in the journal: nothing else would ever name it.
func TestAFailedFirstActivationSaysWhenItsUserStays(t *testing.T) {
	s := newStand(t)
	j := withJournal(s)
	s.sys.fail, s.sys.dropUser = "EnsureData", runtime.ErrUserBusy
	if _, err := s.activate(); err == nil {
		t.Fatal("Activate came off although a step failed")
	}
	var found bool
	for _, l := range j.lines {
		if l["reason"] == reasonUserBusy && l["app"] == testApp {
			found = true
		}
	}
	if !found {
		t.Fatalf("no line says the user stayed: %v", j.lines)
	}
}

// A REMOVAL RUNS TO ITS END ONCE IT HOLDS THE APP (U46), even if its channel
// ends on the way - here at the first call to podman, which is where the 50 s
// of the API run out in practice. Every step after it still runs, on a
// context the channel can no longer end, and what is left is what a run with
// an open channel leaves. The admins learn of it by a notice, since the
// answer reaches nobody.
func TestARemovalOutlivesAChannelThatBrokeOff(t *testing.T) {
	kept := dbapi.App{ID: testApp, Store: testStore, Node: "ctl-1", KeptData: 9}
	for _, c := range []struct {
		name  string
		act   string
		keep  bool
		row   dbapi.App
		trail []string
		text  string
	}{
		{"deactivate", core.ActDeactivate, false, installed(),
			[]string{"PutApp", "Hangup", "Running", "Stop", "EndCgroup"},
			"Das Abschalten ist fertig geworden"},
		{"uninstall", core.ActUninstall, false, installed(),
			[]string{"PutApp", "Hangup", "Running", "Stop", "EndCgroup", "Remove", "RemoveImage",
				"DropRun", "DropData", "DeleteApp", "DropUser"},
			"Das Deinstallieren ist fertig geworden"},
		{"uninstall keeping the data", core.ActUninstall, true, installed(),
			[]string{"PutApp", "Hangup", "Running", "Stop", "EndCgroup", "Remove", "RemoveImage",
				"DropRun", "KeptSize", "PutApp"},
			"Das Deinstallieren ist fertig geworden"},
		{"delete-data", core.ActDeleteData, false, kept,
			[]string{"Running", "EndCgroup", "DropData", "DeleteApp", "DropUser"},
			"Das Löschen der aufgehobenen Daten ist fertig geworden"},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := newBox()
			b.rows[testApp], b.running, b.size = c.row, c.act != core.ActDeleteData, 4096
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			b.before = func(_ context.Context, call string) {
				if call == "Running" {
					cancel()
				}
			}
			d := b.deps()
			var said []core.Notice
			d.Notify = func(level, text, app string) { said = append(said, core.Notice{Level: level, Text: text, App: app}) }
			if _, err := removeAs(t, ctx, d, c.act, c.keep); err != nil {
				t.Fatalf("got %v, want the removal to finish after its channel ended", err)
			}
			wantTrail(t, b, c.trail...)
			row, there := b.rows[testApp]
			switch {
			case c.keep && (!there || row.Version != "" || row.KeptData != 4096):
				t.Fatalf("row %+v, %v, want the kept data measured", row, there)
			case !c.keep && c.act != core.ActDeactivate && there:
				t.Fatalf("a row stands: %+v", row)
			case c.act == core.ActDeactivate && (!there || row.Active):
				t.Fatalf("row %+v, %v, want it inactive", row, there)
			}
			wantNotice(t, said, "info", c.text+", nachdem die Verbindung abgebrochen war. "+
				"Bitte noch einmal auslösen, damit die Übersicht stimmt.")
		})
	}
}

// removeAs is removeWith on a context of the case's own.
func removeAs(t *testing.T, ctx context.Context, d Deps, act string, keep bool) ([]byte, error) {
	t.Helper()
	m := New(d)
	switch act {
	case core.ActDeactivate:
		return m.Deactivate(ctx, removalOf(t, act, core.AppParams{App: testApp}))
	case core.ActUninstall:
		return m.Uninstall(ctx, removalOf(t, act, core.UninstallParams{App: testApp, KeepData: keep}))
	default:
		return m.DeleteData(ctx, removalOf(t, act, core.AppParams{App: testApp}))
	}
}

// wantNotice holds that exactly one notice was said, of the app, with that
// level and text, and one the API takes (core.ParseNotice).
func wantNotice(t *testing.T, said []core.Notice, level, text string) {
	t.Helper()
	if len(said) != 1 {
		t.Fatalf("notices %+v, want one", said)
	}
	n := said[0]
	if n.Level != level || n.Text != text || n.App != testApp {
		t.Fatalf("notice %+v, want %s %q of %s", n, level, text, testApp)
	}
	raw, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.ParseNotice(raw); err != nil {
		t.Fatalf("the API would refuse the notice %s: %v", raw, err)
	}
}

// A removal that stops at a step after its channel ended says that step, in
// words of a fixed table and never in the words of the error: the error of
// this case carries a path, and the notice goes to every admin. A removal
// whose channel stays open says nothing, done or not - its admin has the
// answer. Nor does one that changed nothing (no such app).
func TestARemovalThatOutlivedItsChannelSaysSo(t *testing.T) {
	const marker = "/var/lib/cirrodesk/MARKER"
	kept := dbapi.App{ID: testApp, Store: testStore, Node: "ctl-1", KeptData: 9}
	for _, c := range []struct {
		act  string
		row  dbapi.App
		fail string
		step string
	}{
		{core.ActDeactivate, installed(), "PutApp", "Eintrag"},
		{core.ActDeactivate, installed(), "EndCgroup", "Container"},
		{core.ActUninstall, installed(), "EndCgroup", "Container"},
		{core.ActUninstall, installed(), "DropRun", "Laufzeitordner"},
		{core.ActUninstall, installed(), "DropData", "Daten"},
		{core.ActUninstall, installed(), "DeleteApp", "Eintrag"},
		{core.ActUninstall, installed(), "DropUser", "Systembenutzer"},
		{core.ActDeleteData, kept, "EndCgroup", "Container"},
		{core.ActDeleteData, kept, "DropData", "Daten"},
		{core.ActDeleteData, kept, "DropUser", "Systembenutzer"},
	} {
		for _, open := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%s/open=%v", c.act, c.fail, open), func(t *testing.T) {
				b := newBox()
				b.rows[testApp], b.fail, b.failWith = c.row, c.fail, errors.New("no: "+marker)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if !open {
					b.before = func(context.Context, string) { cancel() }
				}
				d := b.deps()
				var said []core.Notice
				d.Notify = func(level, text, app string) { said = append(said, core.Notice{Level: level, Text: text, App: app}) }
				if _, err := removeAs(t, ctx, d, c.act, false); err == nil || !strings.Contains(err.Error(), marker) {
					t.Fatalf("got %v, want the failure of %s", err, c.fail)
				}
				if open {
					if len(said) != 0 {
						t.Fatalf("a removal with an open channel said %+v", said)
					}
					return
				}
				wantNotice(t, said, "warn", actionWords[c.act]+" ist nach dem Abbruch der Verbindung beim Schritt „"+
					c.step+"“ stehen geblieben. Bitte noch einmal auslösen.")
				if strings.Contains(said[0].Text, "MARKER") {
					t.Fatalf("the notice carries the error: %q", said[0].Text)
				}
			})
		}
	}
	t.Run("nothing changed", func(t *testing.T) {
		b := newBox()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		b.before = func(context.Context, string) { cancel() }
		d := b.deps()
		var said []core.Notice
		d.Notify = func(level, text, app string) { said = append(said, core.Notice{Level: level, Text: text, App: app}) }
		if _, err := removeAs(t, ctx, d, core.ActDeactivate, false); !errors.Is(err, ErrNotFound) {
			t.Fatalf("got %v, want ErrNotFound", err)
		}
		if len(said) != 0 {
			t.Fatalf("a removal that changed nothing said %+v", said)
		}
	})
}

// EACH STEP OF A REMOVAL HAS A DEADLINE OF ITS OWN (stepWait). One step hangs
// until its context ends; the removal takes exactly that one stepWait and
// goes on where a failure of that step goes on. Since U47 a Running or Stop
// that does not answer leaves the end to the cgroup and the removal goes on;
// rm and rmi do not count. DropData and DropUser stop it at their step. Where
// the cgroup held tasks, the stop after the kill (U53) is a step of its own
// and hangs on its own deadline too. With
// no deadline synctest finds the removal stuck for ever; with one deadline
// for the whole removal the steps after the one that hung would meet a
// context that has ended.
func TestEachStepOfARemovalHasADeadlineOfItsOwn(t *testing.T) {
	all := []string{"PutApp", "Hangup", "Running", "Stop", "EndCgroup", "Remove", "RemoveImage",
		"DropRun", "DropData", "DeleteApp", "DropUser"}
	for _, c := range []struct {
		name  string
		hang  []string
		tasks int
		waits int
		trail []string
		stops bool
	}{
		{"Running", []string{"Running"}, 0, 1, []string{"PutApp", "Hangup", "Running", "TermCgroup", "EndCgroup",
			"Remove", "RemoveImage", "DropRun", "DropData", "DeleteApp", "DropUser"}, false},
		{"Stop", []string{"Stop"}, 0, 1, []string{"PutApp", "Hangup", "Running", "Stop", "TermCgroup", "EndCgroup",
			"Remove", "RemoveImage", "DropRun", "DropData", "DeleteApp", "DropUser"}, false},
		{"Stop and the stop after the kill", []string{"Stop"}, 1, 2, []string{"PutApp", "Hangup", "Running", "Stop",
			"TermCgroup", "EndCgroup", "Stop", "Remove", "RemoveImage", "DropRun", "DropData", "DeleteApp", "DropUser"}, false},
		{"Remove", []string{"Remove"}, 0, 1, all, false},
		{"RemoveImage", []string{"RemoveImage"}, 0, 1, all, false},
		{"DropData", []string{"DropData"}, 0, 1, all[:9], true},
		{"DropUser", []string{"DropUser"}, 0, 1, all, true},
		{"Remove and RemoveImage", []string{"Remove", "RemoveImage"}, 0, 2, all, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b := newBox()
				b.rows[testApp], b.running, b.tasks = installed(), true, c.tasks
				b.before = func(ctx context.Context, call string) {
					if slices.Contains(c.hang, call) {
						<-ctx.Done()
					}
				}
				start := time.Now()
				_, err := removeWith(t, b.deps(), core.ActUninstall, false)
				if got, want := time.Since(start), time.Duration(c.waits)*stepWait; got != want {
					t.Errorf("the removal took %v, want %v", got, want)
				}
				wantTrail(t, b, c.trail...)
				_, there := b.rows[testApp]
				if c.stops {
					// The trail says what stays: the row before DropData, the
					// user before DropUser (purge).
					if !errors.Is(err, context.DeadlineExceeded) {
						t.Fatalf("got %v, want the deadline of %v", err, c.hang)
					}
					return
				}
				if err != nil || there {
					t.Fatalf("got %v, row there %v; want the removal finished", err, there)
				}
			})
		})
	}
}

// While a removal runs past its channel, the app stays held: a second
// removal changes nothing and is ErrBusy, and once the first is done a third
// goes through.
func TestASecondRemovalWhileTheFirstRunsIsBusy(t *testing.T) {
	var mu sync.Mutex
	held := map[string]bool{}
	guard := func(app string) (func(), bool) {
		mu.Lock()
		defer mu.Unlock()
		if held[app] {
			return nil, false
		}
		held[app] = true
		return func() { mu.Lock(); delete(held, app); mu.Unlock() }, true
	}
	b := newBox()
	b.rows[testApp], b.running = installed(), true
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	in, goOn := make(chan struct{}), make(chan struct{})
	b.before = func(_ context.Context, call string) {
		if call == "Stop" {
			cancel()
			close(in)
			<-goOn
		}
	}
	d := b.deps()
	d.Guard = guard
	first := make(chan error, 1)
	go func() {
		_, err := removeAs(t, ctx, d, core.ActUninstall, false)
		first <- err
	}()
	<-in
	calls := len(b.trail)
	if _, err := removeWith(t, d, core.ActDeactivate, false); !errors.Is(err, ErrBusy) {
		t.Fatalf("the second removal got %v, want ErrBusy", err)
	}
	if len(b.trail) != calls {
		t.Fatalf("the second removal touched something: %v", b.trail[calls:])
	}
	close(goOn)
	if err := <-first; err != nil {
		t.Fatalf("the first removal got %v", err)
	}
	if _, there := b.rows[testApp]; there {
		t.Fatal("a row stands after the first removal")
	}
	b.before = nil
	if _, err := removeWith(t, d, core.ActUninstall, false); err != nil {
		t.Fatalf("the third removal got %v", err)
	}
}

// THE DEADLINES OF A REMOVAL STAY UNDER core.RemoveWait, which is how long the
// API waits for its answer (U49). The longest removal is an uninstall that
// deletes the data: everything that can wait in it, one after the other.
func TestTheDeadlinesOfARemovalStayUnderRemoveWait(t *testing.T) {
	// Running, Stop, the stop after the kill (U53), rm, rmi, DropData, DropUser:
	// one stepWait each (within). KeptSize (15 s) only comes instead of
	// DropData and DropUser.
	steps := 7 * stepWait
	// TermCgroup waits up to runtime.StopGrace for the tasks after SIGTERM.
	term := runtime.StopGrace
	// shortcut: the rest of runtime's own bounds is a fixed sum, because runtime
	// exports none of them (decision of the coordinator, 10.12.2026): the kill
	// behind each of the two stops (killTimeout, 2 x 5 s), EndCgroup's wait
	// for an empty cgroup (0.5 s), and waitDelay (0.5 s) of every call to podman
	// or userdel that runs into its deadline (8, 4 s) - 14.5 s. Upgrade to
	// runtime's own numbers when runtime exports them.
	rest := 15 * time.Second
	if sum := steps + term + rest; sum >= core.RemoveWait {
		t.Fatalf("a removal can take %v, and the API waits %v", sum, core.RemoveWait)
	}
}
