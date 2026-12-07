package serve

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/access"
	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/install"
	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/runtime"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/sign"
	"github.com/sorglos-it/cirrodesk/shared/trust"
	"github.com/sorglos-it/cirrodesk/shared/tunnel"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// fakeRemover stands in for install.Manager on the three removals.
type fakeRemover struct {
	mu     sync.Mutex
	calls  []string
	list   *trust.List
	hangup func(string)
	err    error
	// kept is what Uninstall answers; nil is {}.
	kept []byte
}

func (f *fakeRemover) note(act string, l *trust.List, h func(string)) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls, f.list, f.hangup = append(f.calls, act), l, h
	return []byte("{}"), f.err
}
func (f *fakeRemover) Deactivate(_ context.Context, l *trust.List, _ access.Decision, h func(string)) ([]byte, error) {
	return f.note(core.ActDeactivate, l, h)
}
func (f *fakeRemover) Uninstall(_ context.Context, l *trust.List, _ access.Decision, h func(string)) ([]byte, error) {
	res, err := f.note(core.ActUninstall, l, h)
	if f.kept != nil {
		res = f.kept
	}
	return res, err
}
func (f *fakeRemover) DeleteData(_ context.Context, l *trust.List, _ access.Decision, h func(string)) ([]byte, error) {
	return f.note(core.ActDeleteData, l, h)
}

// removalOpen is the OPEN of a removal with a root task of the fixture's admin.
func removalOpen(t testing.TB, w *world, id byte, act string, params any) []byte {
	t.Helper()
	env := atkTask(t, w, sessionSeed, id, node, core.AppStore, core.ServiceController, act,
		json.RawMessage(mustJSON(t, params)))
	inner := mustJSON(t, wire.Open{App: core.AppStore, Service: core.ServiceController,
		Action: act, Window: wire.DefaultWindow, Task: env})
	client := atkCert(t, w)
	pr := w.admin.Prove(sign.PurposeClientCert, client)
	return mustJSON(t, tunnel.Open{Open: inner, Window: wire.MaxWindow, Client: client, Proof: &pr})
}

// A removal channel runs the Remover of this controller on the list it was
// decided on, hands it the hangup of this server, and answers the empty
// object. The two that need no re-confirmation are run through the tunnel;
// the critical ones differ only in their key
// (TestTheThreeRemovalsAreServedOnlyWithARemover).
func TestARemovalChannelRunsTheRemover(t *testing.T) {
	for i, c := range []struct {
		act    string
		params any
	}{
		{core.ActDeactivate, core.AppParams{App: testApp}},
		{core.ActUninstall, core.UninstallParams{App: testApp, KeepData: true}},
	} {
		t.Run(c.act, func(t *testing.T) {
			w := newWorld(t)
			f := &fakeRemover{}
			w.rebuild(func(d *Deps) { d.Remover = f })
			ended := w.tunnel(t, func(a *apiSide) {
				a.open(1, removalOpen(t, w, byte(0x41+i), c.act, c.params))
				a.eof(1)
				out, cl := a.result(1)
				if string(out) != "{}" {
					t.Errorf("result = %q, want the empty object", out)
				}
				wantOK(t, cl, "the CLOSE")
				a.bye()
			})
			if err := waitFor(t, ended); err != nil {
				t.Fatalf("Run = %v", err)
			}
			if len(f.calls) != 1 || f.calls[0] != c.act {
				t.Fatalf("the remover was called %v, want once for %s", f.calls, c.act)
			}
			if f.list != w.keep.List() {
				t.Error("the remover got another trust list than the channel was decided on")
			}
			if f.hangup == nil {
				t.Error("the remover got no hangup")
			}
		})
	}
}

// An uninstall answers the size its Remover measured, as core.UninstallResult
// and not as base64 of its bytes; an answer that does not read is not
// measured, {}, and the uninstall still came off.
func TestAnUninstallAnswersTheSizeItKeeps(t *testing.T) {
	for _, c := range []struct{ kept, want string }{
		{`{"keptData":5}`, `{"keptData":5}`},
		{`{}`, `{}`},
		{`{"keptData":-1}`, `{}`},
		{`not json`, `{}`},
	} {
		s := New(Deps{Remover: &fakeRemover{kept: []byte(c.kept)}})
		out, cl := s.acts[uninstallKey](t.Context(), nil, access.Decision{}, nil)
		if cl != nil {
			t.Fatalf("%s: %+v", c.kept, cl)
		}
		b, err := core.EncodeResult(out)
		if err != nil || string(b) != c.want {
			t.Errorf("%s: answered %s, %v, want %s", c.kept, b, err, c.want)
		}
	}
}

func TestTheThreeRemovalsAreServedOnlyWithARemover(t *testing.T) {
	keys := []name{deactivateKey, uninstallKey, deleteDataKey}
	without := New(Deps{})
	with := New(Deps{Remover: &fakeRemover{}})
	for _, k := range keys {
		if without.Serves(k[0], k[1], k[2]) {
			t.Errorf("%v is served without a remover", k)
		}
		if !with.Serves(k[0], k[1], k[2]) {
			t.Errorf("%v is not served with a remover", k)
		}
	}
	// And each key calls its own method.
	f := &fakeRemover{}
	s := New(Deps{Remover: f})
	for i, k := range keys {
		if _, cl := s.acts[k](t.Context(), nil, access.Decision{}, nil); cl != nil {
			t.Fatalf("%v: %+v", k, cl)
		}
		if f.calls[i] != k[2] {
			t.Errorf("%v called %s", k, f.calls[i])
		}
	}
}

func TestEachRemovalErrorHasItsOwnCode(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		want wire.Code
	}{
		"held":           {install.ErrBusy, wire.CodeLimit},
		"no such app":    {install.ErrNotFound, wire.CodeNotFound},
		"not allowed":    {install.ErrForbidden, wire.CodeForbidden},
		"params":         {errors.Join(install.ErrVerify, errors.New("x")), wire.CodeVerify},
		"wired wrong":    {install.ErrInternal, wire.CodeInternal},
		"something else": {errors.New("x"), wire.CodeInternal},
	} {
		if cl := removeCode(c.err); cl == nil || cl.Code != c.want {
			t.Errorf("%s: %+v, want %s", name, cl, c.want)
		}
	}
	f := &fakeRemover{err: install.ErrBusy}
	if _, cl := New(Deps{Remover: f}).acts[deactivateKey](t.Context(), nil, access.Decision{}, nil); cl == nil ||
		cl.Code != wire.CodeLimit {
		t.Fatalf("an error of the remover ends %+v", cl)
	}
}

// A hangup ends a channel to the app that is running, with E_FORBIDDEN, and
// the service with it; the list is empty again once the channel is over.
func TestAHangupEndsTheOpenChannelsOfTheApp(t *testing.T) {
	envHere(t)
	w := newWorld(t)
	w.eng.running = true
	started := make(chan struct{})
	w.eng.run = func(ctx context.Context, _ runtime.Exec) (int, error) {
		close(started)
		<-ctx.Done()
		return 0, ctx.Err()
	}
	w.rebuild(func(d *Deps) {})
	payload, hs := w.appOpen(t, nil)
	ended := w.tunnel(t, func(a *apiSide) {
		sh := start(t, a, 1, payload, hs)
		sh.inner(wire.E2EEnd, nil)
		<-started
		w.srv.hangup(testApp)
		wantCode(t, sh.rest(), wire.CodeForbidden)
		a.shut(1)
		a.bye()
	})
	if err := waitFor(t, ended); err != nil {
		t.Fatalf("Run = %v", err)
	}
	// Run does not wait for the goroutine of a channel, so its entry leaves
	// the list a moment after the tunnel has ended.
	for deadline := time.Now().Add(5 * time.Second); len(w.srv.open.of(testApp)) != 0; {
		if time.Now().After(deadline) {
			t.Fatalf("%d channels still in the list", len(w.srv.open.of(testApp)))
		}
		time.Sleep(time.Millisecond)
	}
}

// A channel that passed access while the app was active, and reaches its
// container after a removal wrote the row, starts nothing: the read under the
// guard sees what the removal wrote.
func TestAChannelOfAnAppThatWentInactiveStartsNothing(t *testing.T) {
	envHere(t)
	w := newWorld(t)
	l := &lines{}
	w.rebuild(func(d *Deps) {
		d.Log = slog.New(l)
		// The removal writes its row in the instant before this channel takes
		// the guard - the order the list cannot catch.
		d.Guard = func(app string) (func(), bool) {
			row, err := w.st.App(context.Background(), app)
			if err != nil {
				t.Error(err)
			}
			row.Active = false
			if err := w.st.PutApp(context.Background(), row); err != nil {
				t.Error(err)
			}
			return func() {}, true
		}
	})
	payload, hs := w.appOpen(t, nil)
	ended := w.tunnel(t, func(a *apiSide) {
		sh := start(t, a, 1, payload, hs)
		sh.inner(wire.E2EEnd, nil)
		_, end := sh.out()
		wantCode(t, end, wire.CodeNotFound)
		a.shut(1)
		a.bye()
	})
	if err := waitFor(t, ended); err != nil {
		t.Fatalf("Run = %v", err)
	}
	if n := w.eng.starts.Load(); n != 0 {
		t.Errorf("the container was started %d times", n)
	}
	if n := w.eng.runs.Load(); n != 0 {
		t.Errorf("the service ran %d times", n)
	}
	if r := onlyCut(t, l); r["grund"] != ReasonGone {
		t.Errorf("grund = %q, want %q", r["grund"], ReasonGone)
	}
}
