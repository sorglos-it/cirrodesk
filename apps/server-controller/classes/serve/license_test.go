package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"sync"
	"testing"

	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/license"
	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/runtime"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/enc"
	"github.com/sorglos-it/cirrodesk/shared/sign"
	"github.com/sorglos-it/cirrodesk/shared/store"
	"github.com/sorglos-it/cirrodesk/shared/trust"
	"github.com/sorglos-it/cirrodesk/shared/trust/trusttest"
	"github.com/sorglos-it/cirrodesk/shared/tunnel"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// long is a span after which a licence has run out past any grace period.
const long = int64(400 * 86400)

// licenceOf signs a licence for the app of the world with the key of the
// store trusttest.Genesis lists. expires 0 never runs out; bend changes the
// licence before it is signed.
func (w *world) licenceOf(t *testing.T, issued, expires int64, bend func(*store.License)) []byte {
	t.Helper()
	_, priv := trusttest.NodeKeys(0xB1)
	fill := func(b byte, n int) enc.Bytes { return bytes.Repeat([]byte{b}, n) }
	l := store.License{ID: "lic-1", Store: trust.StoreGlobal, App: testApp, Installation: w.list.Installation,
		InstallKey: fill(0x11, 32), Per: store.PerSite, Issued: issued, Expires: expires,
		Key: &store.WrappedKey{Ephemeral: fill(0x22, 32), Nonce: fill(0x33, 12), Sealed: fill(0x44, 48)}}
	if bend != nil {
		bend(&l)
	}
	env, err := sign.Sign(priv, sign.PurposeLicense, mustJSON(t, l))
	if err != nil {
		t.Fatal(err)
	}
	return mustJSON(t, env)
}

// licenseOpen is the OPEN of cd.store/controller/license the way the API
// sends it: no client certificate (core.WithoutUser), the app in the params.
func licenseOpen(t testing.TB, params string) []byte {
	t.Helper()
	inner := mustJSON(t, wire.Open{App: core.AppStore, Service: core.ServiceController,
		Action: core.ActLicense, Params: json.RawMessage(params), Window: wire.DefaultWindow})
	return mustJSON(t, tunnel.Open{Open: inner, Window: wire.MaxWindow})
}

// pushLicence sends one licence on a tunnel of its own and gives back what
// the controller answered.
func (w *world) pushLicence(t *testing.T, params string, in []byte) ([]byte, wire.Close) {
	t.Helper()
	var (
		out []byte
		cl  wire.Close
	)
	ended := w.tunnel(t, func(a *apiSide) {
		a.open(1, licenseOpen(t, params))
		a.data(1, in)
		a.eof(1)
		out, cl = a.result(1)
		a.shut(1)
		a.bye()
	})
	if err := waitFor(t, ended); err != nil {
		t.Fatalf("Run = %v, want an orderly end after bye", err)
	}
	return out, cl
}

func (w *world) wantState(t *testing.T, out []byte, cl wire.Close, state string) {
	t.Helper()
	if cl.Status != wire.StatusOK || cl.Code != "" {
		t.Fatalf("the channel ended with %+v, want status ok", cl)
	}
	var got core.LicenseResult
	if err := enc.DecodeStrict(out, wire.MaxCallResult, &got); err != nil {
		t.Fatalf("the result %q is no LicenseResult: %v", out, err)
	}
	if got != (core.LicenseResult{App: testApp, State: state}) {
		t.Fatalf("the controller answered %+v, want %s", got, state)
	}
}

// kept is the issue time of the licence this controller holds for the app.
func (w *world) kept(t *testing.T) int64 {
	t.Helper()
	_, issued, err := w.st.License(context.Background(), testApp)
	if err != nil {
		t.Fatalf("no licence kept: %v", err)
	}
	return issued
}

const appParams = `{"app":"` + testApp + `"}`

// A newer licence is kept and the answer is its state - also when the newer
// one has already run out, because that is what the app now runs on.
func TestANewerLicenceIsKept(t *testing.T) {
	w := newWorld(t)
	if !w.srv.Serves(core.AppStore, core.ServiceController, core.ActLicense) {
		t.Fatal("the server serves no license")
	}
	out, cl := w.pushLicence(t, appParams, w.licenceOf(t, now-3*long, 0, nil))
	w.wantState(t, out, cl, core.LicenseValid)
	if got := w.kept(t); got != now-3*long {
		t.Fatalf("kept the licence of %d, want %d", got, now-3*long)
	}
	out, cl = w.pushLicence(t, appParams, w.licenceOf(t, now-2*long, now-long, nil))
	w.wantState(t, out, cl, core.LicenseExpired)
	if got := w.kept(t); got != now-2*long {
		t.Fatalf("the newer licence was not kept: %d", got)
	}
	out, cl = w.pushLicence(t, appParams, w.licenceOf(t, now-10, 0, nil))
	w.wantState(t, out, cl, core.LicenseValid)
	if got := w.kept(t); got != now-10 {
		t.Fatalf("the newest licence was not kept: %d", got)
	}
}

// An older or equally old licence changes nothing, and the answer is the
// state of the one that is kept, not of the one that came in.
func TestAnOlderOrEqualLicenceChangesNothing(t *testing.T) {
	w := newWorld(t)
	first := w.licenceOf(t, now-100, 0, nil)
	out, cl := w.pushLicence(t, appParams, first)
	w.wantState(t, out, cl, core.LicenseValid)
	for name, in := range map[string][]byte{
		"older":     w.licenceOf(t, now-2*long, now-long, nil),
		"equal age": w.licenceOf(t, now-100, now-99, nil),
	} {
		out, cl := w.pushLicence(t, appParams, in)
		if cl.Status != wire.StatusOK {
			t.Fatalf("%s: ended %+v", name, cl)
		}
		w.wantState(t, out, cl, core.LicenseValid)
		env, issued, err := w.st.License(context.Background(), testApp)
		if err != nil || issued != now-100 || !bytes.Equal(mustJSON(t, env), first) {
			t.Fatalf("%s: the kept licence changed (%d, %v)", name, issued, err)
		}
	}
}

// What is not this installation's, not this app's or not a licence at all
// ends E_VERIFY and leaves the kept licence alone.
func TestAForeignLicenceIsRefusedAndTheOldOneStays(t *testing.T) {
	w := newWorld(t)
	out, cl := w.pushLicence(t, appParams, w.licenceOf(t, now-100, 0, nil))
	w.wantState(t, out, cl, core.LicenseValid)
	for name, in := range map[string][]byte{
		"another installation": w.licenceOf(t, now-10, 0, func(l *store.License) {
			l.Installation = trusttest.ID(0x99)
		}),
		"another app":   w.licenceOf(t, now-10, 0, func(l *store.License) { l.App = "org.sorglos.other" }),
		"another store": w.licenceOf(t, now-10, 0, func(l *store.License) { l.Store = "second" }),
		"no envelope":   []byte(`{}`),
		"an unknown field": bytes.Replace(w.licenceOf(t, now-10, 0, nil), []byte(`{`),
			[]byte(`{"extra":1,`), 1),
	} {
		wantCode(t, w.closedLicence(t, appParams, in), wire.CodeVerify)
		if got := w.kept(t); got != now-100 {
			t.Fatalf("%s: the kept licence changed to %d", name, got)
		}
	}
}

// The store a licence is judged by is the one of this controller's own row of
// the app, not the one the licence names: a licence of the global store for
// an app this server took from another store is not this app's.
func TestTheStoreOfALicenceIsTheOneOfTheRow(t *testing.T) {
	w := newWorld(t)
	a, err := w.st.App(context.Background(), testApp)
	if err != nil {
		t.Fatal(err)
	}
	a.Store = "second"
	if err := w.st.PutApp(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	wantCode(t, w.closedLicence(t, appParams, w.licenceOf(t, now-10, 0, nil)), wire.CodeVerify)
	if _, _, err := w.st.License(context.Background(), testApp); err != dbapi.ErrNotFound {
		t.Fatalf("a licence of another store was kept: %v", err)
	}
}

// A licence over store.MaxLicense fits the channel (core.MaxLicenseIn is
// twice that) and is refused by the envelope all the same, before the app is
// looked up: for an app that does not run here the answer is E_VERIFY and not
// E_NOTFOUND, and that is what tells a wider bound of ParseEnvelope apart.
func TestALicenceOverMaxLicenseIsRefused(t *testing.T) {
	w := newWorld(t)
	big := mustJSON(t, sign.Envelope{Payload: bytes.Repeat([]byte{'x'}, store.MaxLicense+1),
		KeyID: enc.B64.EncodeToString(make([]byte, sign.KeyIDSize)), Sig: make([]byte, 64)})
	if len(big) > core.MaxLicenseIn {
		t.Fatalf("the case is %d bytes, more than the channel takes: it measures the wrong bound", len(big))
	}
	for _, params := range []string{appParams, `{"app":"org.sorglos.other"}`} {
		wantCode(t, w.closedLicence(t, params, big), wire.CodeVerify)
	}
	if _, _, err := w.st.License(context.Background(), testApp); err != dbapi.ErrNotFound {
		t.Fatalf("an oversized licence was kept: %v", err)
	}
}

// An app this controller does not run takes no licence, and keeps none.
func TestALicenceForAnAppThatDoesNotRunHere(t *testing.T) {
	w := newWorld(t)
	wantCode(t, w.closedLicence(t, `{"app":"org.sorglos.other"}`, w.licenceOf(t, now-10, 0, nil)),
		wire.CodeNotFound)
	a, err := w.st.App(context.Background(), testApp)
	if err != nil {
		t.Fatal(err)
	}
	a.Active = false
	if err := w.st.PutApp(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	wantCode(t, w.closedLicence(t, appParams, w.licenceOf(t, now-10, 0, nil)), wire.CodeNotFound)
	if _, _, err := w.st.License(context.Background(), testApp); err != dbapi.ErrNotFound {
		t.Fatalf("a deactivated app kept a licence: %v", err)
	}
}

// Params the contract does not take end E_VERIFY before anything is read.
func TestLicenceParamsGoThroughTheContract(t *testing.T) {
	w := newWorld(t)
	for _, p := range []string{`{"app":""}`, `{"app":"` + testApp + `","x":1}`, `{"App":"` + testApp + `"}`} {
		wantCode(t, w.closedLicence(t, p, w.licenceOf(t, now-10, 0, nil)), wire.CodeVerify)
	}
	if _, _, err := w.st.License(context.Background(), testApp); err != dbapi.ErrNotFound {
		t.Fatalf("a refused channel kept a licence: %v", err)
	}
}

// closedLicence is pushLicence for a channel that is refused.
func (w *world) closedLicence(t *testing.T, params string, in []byte) wire.Close {
	t.Helper()
	out, cl := w.pushLicence(t, params, in)
	if len(out) != 0 {
		t.Errorf("the controller answered %q on a channel it refuses", out)
	}
	return cl
}

// relicensed wires the world the way node does: Licensed is license.Allowed
// over its own state and list at the clock of the world, and Relicensed
// writes down every app it is told. told reads what was written.
func (w *world) relicensed() (told func() []string) {
	var (
		mu  sync.Mutex
		got []string
	)
	w.rebuild(func(d *Deps) {
		d.Licensed = func(ctx context.Context, a dbapi.App) (bool, error) {
			return license.Allowed(ctx, w.st, w.keep.List(), w.list.Installation, a, now)
		}
		d.Relicensed = func(app string) {
			mu.Lock()
			defer mu.Unlock()
			got = append(got, app)
		}
	})
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(got)
	}
}

// A renewal after the licence ran out is told once (A32 g). The same licence
// again, an older one and a newer one while the app may already run are not
// (h): the API hands the newest licence on at every hello, and telling each
// of them would start an app that already runs.
func TestARenewalIsToldOnceOnTheTurn(t *testing.T) {
	w := newWorld(t)
	told := w.relicensed()
	expired := w.licenceOf(t, now-3*long, now-2*long, nil)
	out, cl := w.pushLicence(t, appParams, expired)
	w.wantState(t, out, cl, core.LicenseExpired)
	if got := told(); len(got) != 0 {
		t.Fatalf("a licence that ran out was told: %v", got)
	}
	renewed := w.licenceOf(t, now-long, 0, nil)
	out, cl = w.pushLicence(t, appParams, renewed)
	w.wantState(t, out, cl, core.LicenseValid)
	if got := told(); !slices.Equal(got, []string{testApp}) {
		t.Fatalf("told %v after the renewal, want [%s]", got, testApp)
	}
	for name, in := range map[string][]byte{
		"the same licence": renewed,
		"an older one":     w.licenceOf(t, now-2*long, 0, nil),
		"a newer one":      w.licenceOf(t, now-10, 0, nil),
	} {
		out, cl = w.pushLicence(t, appParams, in)
		w.wantState(t, out, cl, core.LicenseValid)
		if got := told(); len(got) != 1 {
			t.Fatalf("%s told again: %v", name, got)
		}
	}
}

// A newer licence that has run out as well is no renewal (A32 i).
func TestANewerLicenceThatRanOutToo(t *testing.T) {
	w := newWorld(t)
	told := w.relicensed()
	out, cl := w.pushLicence(t, appParams, w.licenceOf(t, now-3*long, now-2*long, nil))
	w.wantState(t, out, cl, core.LicenseExpired)
	out, cl = w.pushLicence(t, appParams, w.licenceOf(t, now-2*long, now-long, nil))
	w.wantState(t, out, cl, core.LicenseExpired)
	if got := w.kept(t); got != now-2*long {
		t.Fatalf("the newer licence was not kept: %d", got)
	}
	if got := told(); len(got) != 0 {
		t.Fatalf("a licence that ran out was told: %v", got)
	}
}

// A deactivated app takes no licence, so nothing is told either (A32 j).
func TestARenewalOfADeactivatedAppIsNotTold(t *testing.T) {
	w := newWorld(t)
	told := w.relicensed()
	a, err := w.st.App(context.Background(), testApp)
	if err != nil {
		t.Fatal(err)
	}
	a.Active = false
	if err := w.st.PutApp(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	wantCode(t, w.closedLicence(t, appParams, w.licenceOf(t, now-10, 0, nil)), wire.CodeNotFound)
	if got := told(); len(got) != 0 {
		t.Fatalf("a deactivated app was told: %v", got)
	}
}

// EndUnlicensed ends a channel to the app that is running with E_LICENSE, not
// with the E_FORBIDDEN of a removal: the app was not taken back, its licence
// ran out, and a renewal brings it back (A32 c).
func TestEndUnlicensedEndsTheOpenChannelsWithELicense(t *testing.T) {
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
		w.srv.EndUnlicensed(testApp)
		wantCode(t, sh.rest(), wire.CodeLicense)
		a.shut(1)
		a.bye()
	})
	if err := waitFor(t, ended); err != nil {
		t.Fatalf("Run = %v", err)
	}
}
