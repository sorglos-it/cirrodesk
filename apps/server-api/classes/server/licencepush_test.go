package server

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/appstore"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/controllers"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/relay"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/sign"
)

const (
	paidApp  = "org.sorglos.terminal"
	otherApp = "org.sorglos.mail"
	// waitLong bounds how long a case waits for a round it expects; a round
	// that never comes fails the case instead of hanging it.
	waitLong = 5 * time.Second
)

// pushedSend is the type of the sender PushLicenses takes.
type pushedSend = func(ctx context.Context, node, app string, env sign.Envelope) error

// servePush hands srv's pusher a context of the case, as serve does, and
// stops it when the case ends.
func servePush(t *testing.T, srv *Server) context.CancelFunc {
	t.Helper()
	c, cancel := context.WithCancel(ctx)
	srv.push.start(c)
	t.Cleanup(func() { cancel(); srv.push.close() })
	return cancel
}

// putApp writes an installed app row.
func putApp(t *testing.T, db dbapi.Store, app, node string, active bool) {
	t.Helper()
	if err := db.AppPut(ctx, dbapi.App{ID: app, Version: "1.0.0", Store: "global", Node: node,
		Active: active, Manifest: []byte(`{}`), SHA256: bytes.Repeat([]byte{1}, 32),
		Grants: []string{}, Updated: 1}); err != nil {
		t.Fatalf("app row %q: %v", app, err)
	}
}

// logged sends the default logger into a buffer for the rest of the case. Read
// it only after srv.push.close: the rounds write it from their own goroutines.
func logged(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &buf
}

// TestATakenLicenceReachesItsNodeWithoutAHello is A32 (d), first case: the
// node of the app gets a round of its own, on a deadline no shorter than one
// call to it may take.
func TestATakenLicenceReachesItsNodeWithoutAHello(t *testing.T) {
	srv, db, _ := newServer(t)
	putApp(t, db, paidApp, "ctl-1", true)
	got := make(chan string, 4)
	srv.licences = func(c context.Context, node string, send pushedSend) error {
		dl, ok := c.Deadline()
		if !ok || time.Until(dl) < relay.CallTimeout-time.Second {
			t.Errorf("the round has no deadline as long as one call (%v, %v)", dl, ok)
		}
		if send == nil {
			t.Error("the round handed no sender")
		}
		got <- node
		return nil
	}
	servePush(t, srv)
	srv.licenceTaken(ctx, paidApp)
	select {
	case node := <-got:
		if node != "ctl-1" {
			t.Fatalf("the licence went to %q, want ctl-1", node)
		}
	case <-time.After(waitLong):
		t.Fatal("a taken licence started no push")
	}
}

// TestALicenceForAnAppThatRunsNowhereIsNotPushed: no row, an inactive row and
// a row without a node start nothing and say nothing: a licence taken before
// its app is installed is an ordinary way, not a fault.
func TestALicenceForAnAppThatRunsNowhereIsNotPushed(t *testing.T) {
	srv, db, _ := newServer(t)
	said := logged(t)
	putApp(t, db, paidApp, "ctl-1", false)
	putApp(t, db, otherApp, "", true)
	var mu sync.Mutex
	rounds := 0
	srv.licences = func(context.Context, string, pushedSend) error {
		mu.Lock()
		rounds++
		mu.Unlock()
		return nil
	}
	servePush(t, srv)
	srv.licenceTaken(ctx, paidApp)
	srv.licenceTaken(ctx, otherApp)
	srv.licenceTaken(ctx, "org.sorglos.nowhere")
	srv.push.close()
	if rounds != 0 {
		t.Fatalf("%d rounds for apps that run nowhere", rounds)
	}
	if line := said.String(); line != "" {
		t.Fatalf("apps that run nowhere left a line: %q", line)
	}
}

// appGetBroken is a database that can no longer read an app row.
type appGetBroken struct{ dbapi.Store }

func (appGetBroken) AppGet(context.Context, string) (dbapi.App, error) {
	return dbapi.App{}, errors.New("database stopped")
}

// TestARowThatCannotBeReadSaysSo: a read that fails, unlike a row that is not
// there, is one line with the app, and no round starts.
func TestARowThatCannotBeReadSaysSo(t *testing.T) {
	srv, db, _ := newServer(t)
	said := logged(t)
	putApp(t, db, paidApp, "ctl-1", true)
	srv.State.DB = appGetBroken{Store: db}
	var rounds atomic.Int32
	srv.licences = func(context.Context, string, pushedSend) error {
		rounds.Add(1)
		return nil
	}
	servePush(t, srv)
	srv.licenceTaken(ctx, paidApp)
	srv.push.close()
	if rounds.Load() != 0 {
		t.Fatal("a row that could not be read started a round")
	}
	if line := said.String(); strings.Count(line, "could not be read") != 1 ||
		!strings.Contains(line, paidApp) || !strings.Contains(line, "database stopped") {
		t.Fatalf("a row that could not be read left %q, want one line with the app and the error", line)
	}
}

// TestOneRoundRunsPerNodeAndLaterLicencesMarkOneMore is A32 (c): ten licences
// taken while a round runs give exactly one more round for that node, another
// node does not wait for it, and no taking waits for a round (KA2).
func TestOneRoundRunsPerNodeAndLaterLicencesMarkOneMore(t *testing.T) {
	srv, db, _ := newServer(t)
	putApp(t, db, paidApp, "ctl-1", true)
	putApp(t, db, otherApp, "ctl-2", true)
	release := make(chan struct{})
	started := make(chan string, 16)
	var mu sync.Mutex
	rounds := map[string]int{}
	srv.licences = func(_ context.Context, node string, _ pushedSend) error {
		mu.Lock()
		rounds[node]++
		first := node == "ctl-1" && rounds[node] == 1
		mu.Unlock()
		started <- node
		if first {
			<-release
		}
		return nil
	}
	var once sync.Once
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	servePush(t, srv)
	// The admin's call never waits for a round: each taking must return while
	// the first round of ctl-1 is still blocked.
	taken := func(apps ...string) {
		t.Helper()
		done := make(chan struct{})
		go func() {
			defer close(done)
			for _, app := range apps {
				srv.licenceTaken(ctx, app)
			}
		}()
		select {
		case <-done:
		case <-time.After(waitLong):
			t.Fatal("taking a licence waits for the push")
		}
	}
	taken(paidApp)
	if n := <-started; n != "ctl-1" {
		t.Fatalf("first round for %q", n)
	}
	ten := make([]string, 10)
	for i := range ten {
		ten[i] = paidApp
	}
	taken(ten...)
	taken(otherApp)
	select {
	case n := <-started:
		if n != "ctl-2" {
			t.Fatalf("a round for %q started while ctl-1 still runs its first", n)
		}
	case <-time.After(waitLong):
		t.Fatal("ctl-2 waits for the round of ctl-1")
	}
	once.Do(func() { close(release) })
	srv.push.close()
	if rounds["ctl-1"] != 2 || rounds["ctl-2"] != 1 {
		t.Fatalf("rounds %v, want ctl-1: 2 and ctl-2: 1", rounds)
	}
}

// TestTheNewerOfTwoQuickLicencesIsTheLastSent is A32 (d), third case: a round
// reads the licence when it runs, so the one taken during a round is what the
// round after it sends, and the controller ends with the newer one.
func TestTheNewerOfTwoQuickLicencesIsTheLastSent(t *testing.T) {
	srv, db, _ := newServer(t)
	putApp(t, db, paidApp, "ctl-1", true)
	var mu sync.Mutex
	held := "L1" // what the database holds when a round reads it
	var sent []string
	inSend := make(chan struct{})
	release := make(chan struct{})
	srv.licences = func(_ context.Context, _ string, _ pushedSend) error {
		mu.Lock()
		l := held
		mu.Unlock()
		if l == "L1" {
			close(inSend)
			<-release
		}
		mu.Lock()
		sent = append(sent, l)
		mu.Unlock()
		return nil
	}
	servePush(t, srv)
	srv.licenceTaken(ctx, paidApp)
	<-inSend
	mu.Lock()
	held = "L2"
	mu.Unlock()
	srv.licenceTaken(ctx, paidApp)
	close(release)
	srv.push.close()
	if len(sent) == 0 || sent[len(sent)-1] != "L2" {
		t.Fatalf("sent %v, the controller ends without the newer licence", sent)
	}
}

// TestAControllerThatIsAwayGetsTheLicenceAtItsHello is A32 (d), second case:
// the round meets no tunnel, says so in a line without the licence, and the
// node's next hello pushes again.
func TestAControllerThatIsAwayGetsTheLicenceAtItsHello(t *testing.T) {
	srv, db, _ := newServer(t)
	said := logged(t)
	putApp(t, db, paidApp, "ctl-1", true)
	var mu sync.Mutex
	var calls []string
	srv.licences = func(c context.Context, node string, send pushedSend) error {
		mu.Lock()
		calls = append(calls, node)
		mu.Unlock()
		return send(c, node, paidApp, sign.Envelope{Payload: []byte("secret-payload")})
	}
	servePush(t, srv)
	srv.licenceTaken(ctx, paidApp)
	srv.push.close()
	line := said.String()
	if !strings.Contains(line, "licences could not be pushed") || !strings.Contains(line, "ctl-1") {
		t.Fatalf("a push that met no tunnel left no line: %q", line)
	}
	if strings.Contains(line, "secret-payload") {
		t.Fatalf("the licence is in the log: %q", line)
	}
	srv.hello(ctx, &controllers.Tunnel{Node: "ctl-1"})
	if len(calls) != 2 || calls[1] != "ctl-1" {
		t.Fatalf("pushes %v, want one for the licence and one at the hello", calls)
	}
}

// TestNoRoundStartsOnceThePusherCloses is the WaitGroup rule: licences taken
// while the server stops start rounds only before close marks the end, so Add
// never races Wait. Run it with -race.
func TestNoRoundStartsOnceThePusherCloses(t *testing.T) {
	srv, db, _ := newServer(t)
	putApp(t, db, paidApp, "ctl-1", true)
	putApp(t, db, otherApp, "ctl-2", true)
	var mu sync.Mutex
	rounds := 0
	srv.licences = func(context.Context, string, pushedSend) error {
		mu.Lock()
		rounds++
		mu.Unlock()
		return nil
	}
	servePush(t, srv)
	var kickers sync.WaitGroup
	for _, app := range []string{paidApp, otherApp, paidApp, otherApp} {
		kickers.Add(1)
		go func() {
			defer kickers.Done()
			for range 200 {
				srv.licenceTaken(ctx, app)
			}
		}()
	}
	srv.push.close()
	mu.Lock()
	atClose := rounds
	mu.Unlock()
	kickers.Wait()
	srv.licenceTaken(ctx, paidApp)
	mu.Lock()
	defer mu.Unlock()
	if rounds != atClose {
		t.Fatalf("%d rounds at close, %d after: a round started once the pusher had closed", atClose, rounds)
	}
}

// TestARoundEndsWithTheServer: a round runs on serve's context, so stopping
// the server ends a round that hangs instead of waiting out its deadline.
func TestARoundEndsWithTheServer(t *testing.T) {
	srv, db, _ := newServer(t)
	putApp(t, db, paidApp, "ctl-1", true)
	started := make(chan struct{})
	srv.licences = func(c context.Context, _ string, _ pushedSend) error {
		close(started)
		<-c.Done()
		return c.Err()
	}
	stop := servePush(t, srv)
	srv.licenceTaken(ctx, paidApp)
	<-started
	stop()
	done := make(chan struct{})
	go func() { srv.push.close(); close(done) }()
	select {
	case <-done:
	case <-time.After(waitLong):
		t.Fatal("the server stopped and a round still hangs")
	}
}

// TestBuildWiresTheRealPushLicenses closes the gap #314 left (mutant M6): the
// cases above put a stand-in into licences, so here the one Build set is
// called. It is the real appstore.PushLicenses when it reads the node's rows:
// a licence row nobody can judge is reported and not sent, and the rows of
// another node are not looked at.
func TestBuildWiresTheRealPushLicenses(t *testing.T) {
	srv, db, _ := newServer(t)
	putApp(t, db, paidApp, "ctl-1", true)
	if err := db.BlobPut(ctx, dbapi.Blob{Kind: dbapi.BlobLicense, ID: paidApp,
		Data: []byte("not an envelope"), Updated: 1}); err != nil {
		t.Fatalf("licence row: %v", err)
	}
	send := func(_ context.Context, node, app string, _ sign.Envelope) error {
		t.Errorf("a licence nobody could judge was sent to %s for %s", node, app)
		return nil
	}
	if err := srv.licences(ctx, "ctl-1", send); !errors.Is(err, appstore.ErrLicense) {
		t.Fatalf("licences for ctl-1: %v, want appstore.ErrLicense from the real PushLicenses", err)
	}
	if err := srv.licences(ctx, "ctl-2", send); err != nil {
		t.Fatalf("licences for ctl-2, which runs nothing: %v", err)
	}
}

// TestServeRunsThePushesAndWaitsForThem: serve hands the pusher its context,
// so a licence taken while it serves is pushed, and serve comes back only
// after that round has ended -- nothing of it outlives the server.
func TestServeRunsThePushesAndWaitsForThem(t *testing.T) {
	srv, db, _ := newServer(t)
	putApp(t, db, paidApp, "ctl-1", true)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	started := make(chan struct{})
	var ended atomic.Bool
	srv.licences = func(c context.Context, _ string, _ pushedSend) error {
		close(started)
		<-c.Done()
		// Long enough that a serve which did not wait is back before it.
		time.Sleep(100 * time.Millisecond)
		ended.Store(true)
		return c.Err()
	}
	rctx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- srv.serve(rctx, ln) }()
	waitUntilServing(t, ln.Addr().String())
	// Through the hook the dispatcher calls, so the case also says Build wired it.
	if srv.core.LicenseTaken == nil {
		cancel()
		t.Fatal("Build left coreapp.Deps.LicenseTaken unset: a taken licence waits for the next hello")
	}
	srv.core.LicenseTaken(ctx, paidApp)
	select {
	case <-started:
	case <-time.After(waitLong):
		cancel()
		t.Fatal("a licence taken while serve runs started no push")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve: %v", err)
		}
	case <-time.After(waitLong):
		t.Fatal("serve did not come back")
	}
	if !ended.Load() {
		t.Fatal("serve came back while a push still ran")
	}
}
