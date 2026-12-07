package controllers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/dbwait"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/httpapi"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/enc"
	"github.com/sorglos-it/cirrodesk/shared/session"
	"github.com/sorglos-it/cirrodesk/shared/trust/trusttest"
	"github.com/sorglos-it/cirrodesk/shared/tunnel"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// busyStore is a store whose calls behave as a store call behaves while a
// second program holds the SQLite file: it waits, and what it gives back is
// the CAUSE of the context it was handed (sqlstore.cause, point 49).
//
// It writes down every call, because that list is the assurance against an
// oracle: a pairing path must make the same calls for a code that exists and
// one that does not, and that is held with slices.Equal.
type busyStore struct {
	dbapi.Store
	mu    sync.Mutex
	calls []string
	// reads makes OncePeek wait as well. A read passes a second program's
	// write lock in WAL mode, so by default it goes through and is only
	// written down; with reads set the database is busy for its readers too.
	reads bool
}

func (b *busyStore) note(name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, name)
}

func (b *busyStore) list() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.calls)
}

func (b *busyStore) wait(ctx context.Context, name string) error {
	b.note(name)
	select {
	case <-ctx.Done():
		return context.Cause(ctx)
	// The cap belongs to the case: without a deadline on the handler the wait
	// never ends, and a case that HANGS is no assurance.
	case <-time.After(4 * dbwait.UserWait):
		return errTestNoDeadline
	}
}

func (b *busyStore) OnceUse(ctx context.Context, kind string, value []byte, now int64) (string, error) {
	return "", b.wait(ctx, "OnceUse")
}

func (b *busyStore) OncePeek(ctx context.Context, kind string, value []byte, now int64) (string, error) {
	if b.reads {
		return "", b.wait(ctx, "OncePeek")
	}
	b.note("OncePeek")
	return b.Store.OncePeek(ctx, kind, value, now)
}

func (b *busyStore) PendingPut(ctx context.Context, p dbapi.Pending) error {
	return b.wait(ctx, "PendingPut")
}

var errTestNoDeadline = errNoDeadline{}

type errNoDeadline struct{}

func (errNoDeadline) Error() string { return "the handler set no deadline at all" }

// logging catches the log of the function under test: the log line names
// the reason, beside the code (E_BUSY since P9) and the header.
func logging(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &buf
}

// TestPairBoundsHowLongTheDatabaseMayTake is the assurance of the deadline:
// tunnel.PathPair does not run over httpapi.Routes.Mux, so the user deadline
// point 49 gave the five session routes never reached it. Without one a store
// call of this handler waits busy_timeout times maxTries -- 80,6 s measured
// (point 48).
func TestPairBoundsHowLongTheDatabaseMayTake(t *testing.T) {
	srv, _ := newServer(t)
	code, _, err := srv.NewPairCode(ctx)
	if err != nil {
		t.Fatalf("code: %v", err)
	}
	ctrl, _ := trusttest.NodeKeys(20)
	body := pairBody(t, code, ctrl.Public, code.Secret)
	srv.S.DB = &busyStore{Store: srv.S.DB}

	w := httptest.NewRecorder()
	start := time.Now()
	srv.Pair(w, post(pairPath(code), body))
	took := time.Since(start)

	if took > 2*dbwait.UserWait {
		t.Fatalf("the caller waited %v for an answer; the deadline is %v", took, dbwait.UserWait)
	}
	if took < dbwait.UserWait/2 {
		t.Fatalf("the answer came after %v, so no store call was waited on -- this case "+
			"measures an earlier wall, not the deadline", took)
	}
}

// TestPairAnswersBusyWithRetryAfter is the second half of the same spot.
// Since P9 the code is E_BUSY, with the header and the log line beside it.
//
// What this changes is bigger than the one line the report named: the FIRST
// store call of this handler is the one-time value, and its error arm answered
// E_VERIFY for everything. Measured before the change: a busy database told a
// controller that is pairing correctly that its code was wrong (403), and an
// admin would have made a new code for nothing.
func TestPairAnswersBusyWithRetryAfter(t *testing.T) {
	srv, _ := newServer(t)
	code, _, err := srv.NewPairCode(ctx)
	if err != nil {
		t.Fatalf("code: %v", err)
	}
	ctrl, _ := trusttest.NodeKeys(20)
	body := pairBody(t, code, ctrl.Public, code.Secret)
	// The busy line has a brake (httpapi, warnEvery): without this the line
	// belongs to whichever case of the binary was busy first.
	httpapi.ResetCountsForTest()
	buf := logging(t)
	srv.S.DB = &busyStore{Store: srv.S.DB}

	w := httptest.NewRecorder()
	srv.Pair(w, post(pairPath(code), body))

	if got := w.Code; got != session.HTTPStatus(wire.CodeBusy) {
		t.Fatalf("status = %d, want %d", got, session.HTTPStatus(wire.CodeBusy))
	}
	if got := codeOfBody(t, w); got != wire.CodeBusy {
		t.Fatalf("code = %q", got)
	}
	if got := w.Header().Get("Retry-After"); got != "5" {
		t.Fatalf("Retry-After = %q, want \"5\"", got)
	}
	if got := buf.String(); !strings.Contains(got, "db-busy") {
		t.Fatalf("the log names no reason: %q", got)
	}
	// Nothing of the request is in the log: a pairing request carries a name
	// and a key, and a server's log goes into reports.
	if got := buf.String(); strings.Contains(got, "services-1") {
		t.Fatalf("the log carries something of the request: %q", got)
	}
}

// TestPairSaysNothingAboutWhetherACodeExists is the security assurance, held
// with numbers and not with the argument that busy is a state of the
// installation: the same status, the same headers with the same values, the
// same body and the same list of store calls in the same order.
//
// Rewritten with A13 (peek, check, spend), as its twin in package join was:
// the request carries a MAC made with a secret that is not the code's. With
// the old order the first call was OnceUse, a write that met the lock before
// any row; now it is OncePeek, and whoever holds the right secret holds its
// hash as well, so only somebody WITHOUT it can learn anything from the
// answer. Both states of a busy database are asked -- the writes only (what a
// second program's lock produces under WAL) and the reads too -- because
// each puts the wait somewhere else.
func TestPairSaysNothingAboutWhetherACodeExists(t *testing.T) {
	type answer struct {
		status int
		header http.Header
		body   string
		calls  []string
	}
	ask := func(t *testing.T, known, reads bool) answer {
		t.Helper()
		srv, _ := newServer(t)
		code, _, err := srv.NewPairCode(ctx)
		if err != nil {
			t.Fatalf("code: %v", err)
		}
		ctrl, _ := trusttest.NodeKeys(20)
		body := pairBody(t, code, ctrl.Public, []byte("wrong secret!!!!"))
		path := pairPath(code)
		if !known {
			// A query of the right shape naming a hash that was never a
			// secret of this installation.
			other := sha256.Sum256([]byte("a secret nobody ever made"))
			path = tunnel.PathPair + "?secret=" + enc.B64.EncodeToString(other[:])
		}
		b := &busyStore{Store: srv.S.DB, reads: reads}
		srv.S.DB = b
		w := httptest.NewRecorder()
		srv.Pair(w, post(path, body))
		return answer{w.Code, w.Header().Clone(), w.Body.String(), b.list()}
	}
	for _, reads := range []bool{false, true} {
		known, unknown := ask(t, true, reads), ask(t, false, reads)

		// The intermediate check: both really reached a store call, so two
		// equal answers cannot be equal for a reason that has nothing to do
		// with this.
		if len(known.calls) == 0 || len(unknown.calls) == 0 {
			t.Fatalf("reads busy %v: no store call was made: known %v, unknown %v",
				reads, known.calls, unknown.calls)
		}
		if known.status != unknown.status {
			t.Fatalf("reads busy %v: status %d for a code that exists, %d for one that does not",
				reads, known.status, unknown.status)
		}
		if !maps.EqualFunc(known.header, unknown.header, slices.Equal) {
			t.Fatalf("reads busy %v: the headers differ: %v against %v", reads, known.header, unknown.header)
		}
		if known.body != unknown.body {
			t.Fatalf("reads busy %v: the bodies differ: %q against %q", reads, known.body, unknown.body)
		}
		if !slices.Equal(known.calls, unknown.calls) {
			t.Fatalf("reads busy %v: the store calls differ: %v against %v", reads, known.calls, unknown.calls)
		}
	}
}

// codeOfBody reads the wire code out of an error answer.
func codeOfBody(t *testing.T, rec *httptest.ResponseRecorder) wire.Code {
	t.Helper()
	var e struct {
		Code wire.Code `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
		t.Fatalf("answer %q is not an error of the contract: %v", rec.Body.String(), err)
	}
	return e.Code
}

// spentStore is a store that spent its retries on a conflict at the first
// write: the error is dbapi.ErrBusy with the driver's word behind it, and no
// deadline of ours ran out.
type spentStore struct {
	dbapi.Store
}

func (spentStore) OnceUse(context.Context, string, []byte, int64) (string, error) {
	return "", fmt.Errorf("%w: %w", dbapi.ErrBusy, errors.New("database is locked"))
}

// TestPairAnswersAStoreThatSpentItsRetriesBusy holds P9 at the one-time
// value: a store that gave up on a held lock is E_BUSY with Retry-After, not
// E_VERIFY - a controller that pairs correctly must not hear its code was
// wrong because the store, and not dbwait, was the one that gave up.
func TestPairAnswersAStoreThatSpentItsRetriesBusy(t *testing.T) {
	srv, _ := newServer(t)
	code, _, err := srv.NewPairCode(ctx)
	if err != nil {
		t.Fatalf("code: %v", err)
	}
	ctrl, _ := trusttest.NodeKeys(20)
	body := pairBody(t, code, ctrl.Public, code.Secret)
	httpapi.ResetCountsForTest()
	logging(t)
	srv.S.DB = spentStore{Store: srv.S.DB}

	w := httptest.NewRecorder()
	srv.Pair(w, post(pairPath(code), body))

	if got := codeOfBody(t, w); got != wire.CodeBusy || w.Code != 503 || w.Header().Get("Retry-After") != "5" {
		t.Fatalf("code %q, status %d, Retry-After %q", got, w.Code, w.Header().Get("Retry-After"))
	}
}

// peekBusyStore is a store that spent its retries at the first read: OncePeek
// gives dbapi.ErrBusy with the driver's word behind it. It counts what the
// handler writes after that, so a case can say that nothing was.
type peekBusyStore struct {
	dbapi.Store
	misses, uses int
}

func (*peekBusyStore) OncePeek(context.Context, string, []byte, int64) (string, error) {
	return "", fmt.Errorf("%w: %w", dbapi.ErrBusy, errors.New("database is locked"))
}

func (p *peekBusyStore) OnceCreate(ctx context.Context, kind string, value []byte, data string, expires int64) error {
	if kind == dbapi.OncePairMiss {
		p.misses++
	}
	return p.Store.OnceCreate(ctx, kind, value, data, expires)
}

func (p *peekBusyStore) OnceUse(ctx context.Context, kind string, value []byte, now int64) (string, error) {
	p.uses++
	return p.Store.OnceUse(ctx, kind, value, now)
}

// TestPairAnswersABusyPeekBusyAndCountsNoMiss holds P9 at the read before the
// MAC: a store that gave up there is E_BUSY with Retry-After, for the right
// secret and for a wrong one alike, and neither answer counts a miss or spends
// the code. Once the store is free again, the controller that holds the code
// pairs with it.
func TestPairAnswersABusyPeekBusyAndCountsNoMiss(t *testing.T) {
	srv, _ := newServer(t)
	code, _, err := srv.NewPairCode(ctx)
	if err != nil {
		t.Fatalf("code: %v", err)
	}
	ctrl, _ := trusttest.NodeKeys(20)
	wrong := bytes.Repeat([]byte{7}, len(code.Secret))
	httpapi.ResetCountsForTest()
	logging(t)
	free := srv.S.DB
	busy := &peekBusyStore{Store: free}
	srv.S.DB = busy

	for _, secret := range [][]byte{code.Secret, wrong} {
		w := httptest.NewRecorder()
		srv.Pair(w, post(pairPath(code), pairBody(t, code, ctrl.Public, secret)))
		if got := codeOfBody(t, w); got != wire.CodeBusy || w.Code != 503 || w.Header().Get("Retry-After") != "5" {
			t.Fatalf("code %q, status %d, Retry-After %q", got, w.Code, w.Header().Get("Retry-After"))
		}
	}
	if busy.misses != 0 || busy.uses != 0 {
		t.Fatalf("a busy answer wrote: %d misses, %d uses", busy.misses, busy.uses)
	}

	srv.S.DB = free
	w := httptest.NewRecorder()
	srv.Pair(w, post(pairPath(code), pairBody(t, code, ctrl.Public, code.Secret)))
	if w.Code != 204 {
		t.Fatalf("the code did not survive the busy answers: status %d, body %s", w.Code, w.Body)
	}
}
