package httpapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/dbwait"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/state"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/session"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// errAway is a database that is away: an error of no package Fault reads, the
// shape the last arm of Fault was written for.
var errAway = errors.New("dial tcp 10.0.0.9:3306: connect: connection refused")

// logging catches what the function under test writes, so the log line can be
// measured as what it is: the one place an admin can tell the two cases apart
// as long as the code is the same for both.
func logging(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &buf
}

// TestFailFaultTellsBusyFromAway is the assurance of the first half. Both
// cases are E_UNREACHABLE and both are 503 -- that much is the frozen code
// list and stays -- and everything else about them has to differ: the busy
// one says in a header when to come back, the one that is away says nothing
// of the kind, and the two log lines do not read alike.
func TestFailFaultTellsBusyFromAway(t *testing.T) {
	for _, c := range []struct {
		name  string
		err   error
		code  wire.Code
		retry string
		word  string
		not   string
	}{
		{"busy", dbwait.ErrBusy, wire.CodeBusy, "5", "did not come free", "could not be reached"},
		{"away", errAway, wire.CodeUnreachable, "", "could not be reached", "did not come free"},
	} {
		t.Run(c.name, func(t *testing.T) {
			reset(t)
			buf := logging(t)
			w := httptest.NewRecorder()
			code := FailFault(w, c.err, FromRows)
			// The intermediate check: busy is E_BUSY since P9, away is still
			// the last arm of Fault. A case that came back E_INTERNAL or
			// E_NOTFOUND would be measuring an earlier wall, and the header
			// below would be missing for a reason that has nothing to do with
			// busy.
			if code != c.code {
				t.Fatalf("this error does not reach the arm under test, code = %q", code)
			}
			if got := w.Code; got != session.HTTPStatus(c.code) {
				t.Fatalf("status = %d", got)
			}
			if got := w.Header().Get("Retry-After"); got != c.retry {
				t.Fatalf("Retry-After = %q, want %q", got, c.retry)
			}
			if got := buf.String(); !strings.Contains(got, c.word) || strings.Contains(got, c.not) {
				t.Fatalf("the log line does not tell this case apart: %q", got)
			}
			// The reason is in the log; the request is not. A log line of a
			// server is passed on, and this path's errors can carry a path or
			// a configuration.
			if got := buf.String(); !strings.Contains(got, "reason=") {
				t.Fatalf("no reason in the log line: %q", got)
			}
		})
	}
}

// TestFailFaultLeavesEveryOtherCodeAlone holds the other side: FailFault adds
// a Retry-After to one case and to nothing else. Without this the function
// could answer every error of the state as "come back in five seconds".
func TestFailFaultLeavesEveryOtherCodeAlone(t *testing.T) {
	for _, err := range []error{state.ErrBadVersion, state.ErrNoTrust, dbapi.ErrNotFound} {
		w := httptest.NewRecorder()
		code := FailFault(w, err, FromRows)
		if code == wire.CodeUnreachable {
			t.Fatalf("%v came back E_UNREACHABLE, so it measures nothing here", err)
		}
		if got := w.Header().Get("Retry-After"); got != "" {
			t.Fatalf("%v got Retry-After %q", err, got)
		}
		// And the answer is written, with the status of the code it names.
		// The first draft of FailFault returned the code for these without
		// writing anything, and the handler's caller then saw the 200 of an
		// untouched recorder: three cases of package login caught it.
		if w.Code != session.HTTPStatus(code) {
			t.Fatalf("%v: status %d for code %q", err, w.Code, code)
		}
		if w.Body.Len() == 0 {
			t.Fatalf("%v: no body", err)
		}
	}
}

// TestAUserRouteBoundsHowLongTheDatabaseMayTake is the assurance of the
// second half: the five routes before the WebSocket hand their handler a
// context with a deadline, and the socket does not. Measured without one: a
// store call waits 10 s times 8 tries, 80,6 s (point 48).
func TestAUserRouteBoundsHowLongTheDatabaseMayTake(t *testing.T) {
	var left time.Duration
	var had bool
	seen := func(w http.ResponseWriter, r *http.Request) {
		d, ok := r.Context().Deadline()
		had = ok
		if ok {
			left = time.Until(d)
		}
		w.WriteHeader(http.StatusOK)
	}
	rt := Routes{Setup: seen, Login: seen, Finish: seen, Logout: seen, Trust: seen, Socket: seen}
	mux := rt.Mux()

	for _, c := range []struct {
		path, method string
		want         bool
	}{
		{session.PathSetup, http.MethodGet, true},
		{session.PathLoginStart, http.MethodPost, true},
		{session.PathLoginFinish, http.MethodPost, true},
		{session.PathLogout, http.MethodPost, true},
		{session.PathTrust, http.MethodGet, true},
		// The socket is held open for as long as the session lives.
		{session.PathSocket, http.MethodGet, false},
	} {
		t.Run(c.path, func(t *testing.T) {
			had, left = false, 0
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest(c.method, c.path, nil))
			if w.Code != http.StatusOK {
				t.Fatalf("the route did not reach the handler, status %d", w.Code)
			}
			if had != c.want {
				t.Fatalf("deadline = %v, want %v", had, c.want)
			}
			if !c.want {
				return
			}
			// The figure, not just the fact: a deadline of an hour would pass
			// a check that only asks whether there is one.
			if left > dbwait.UserWait || left < dbwait.UserWait/2 {
				t.Fatalf("%v left of %v", left, dbwait.UserWait)
			}
		})
	}
}

// TestAUserRouteEndsInBusyAndNotInSilence is the two halves together, at the
// shape the measurement found: a store that never answers. Before, the caller
// waited 80,6 s and then heard the same word as for a database that is gone.
func TestAUserRouteEndsInBusyAndNotInSilence(t *testing.T) {
	reset(t)
	buf := logging(t)
	// The handler is the store's caller: it waits on the context it was
	// given, exactly as a store call does while another program holds the
	// file, and then answers what came back.
	h := func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		// The cap is the test's own and not the thing under test: without a
		// deadline on the route the wait above never ends, and a case that
		// HANGS is no assurance -- it has to fail and say what it waited for.
		case <-time.After(3 * dbwait.UserWait):
			t.Error("the request got no deadline at all, the store call would wait on")
		}
		// What apps/server-db hands back for a deadline of dbwait: the cause,
		// not the bare context.DeadlineExceeded (sqlstore.cause).
		FailFault(w, context.Cause(r.Context()), FromRows)
	}
	mux := Routes{Trust: h}.Mux()
	w := httptest.NewRecorder()
	start := time.Now()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, session.PathTrust, nil))
	took := time.Since(start)
	if took > 2*dbwait.UserWait {
		t.Fatalf("the caller waited %v", took)
	}
	if w.Code != session.HTTPStatus(wire.CodeUnreachable) {
		t.Fatalf("status = %d", w.Code)
	}
	if got := w.Header().Get("Retry-After"); got == "" {
		t.Fatal("no Retry-After, so this is not tellable from a database that is away")
	}
	if got := buf.String(); !strings.Contains(got, "db-busy") {
		t.Fatalf("the log does not name the reason: %q", got)
	}
}

// TestANotSetUpInstallationDoesNotBlameTheDatabase is A3: an installation that
// is migrated and not yet set up said "the database could not be reached" at
// every login/start. The answer stays E_UNREACHABLE; only the line changes, and
// it is braked like the other two.
func TestANotSetUpInstallationDoesNotBlameTheDatabase(t *testing.T) {
	reset(t)
	buf := logging(t)
	for range 3 {
		w := httptest.NewRecorder()
		if code := FailCoded(w, wire.CodeUnreachable, state.ErrNoTrust); code != wire.CodeUnreachable {
			t.Fatalf("code = %q", code)
		}
		if w.Code != session.HTTPStatus(wire.CodeUnreachable) || w.Header().Get("Retry-After") != "" {
			t.Fatalf("answer changed: %d %q", w.Code, w.Header().Get("Retry-After"))
		}
	}
	got := buf.String()
	if strings.Contains(got, "could not be reached") || strings.Count(got, "not set up yet") != 1 ||
		!strings.Contains(got, "reason=not-set-up") {
		t.Fatalf("log = %q", got)
	}
	if Unreachable() != 0 {
		t.Fatalf("counted as an unreachable database: %d", Unreachable())
	}
}

// TestRetryAfterBelongsToEBusyAlone is condition 1 of P9: no answer with
// E_UNREACHABLE carries a Retry-After any more, whatever error comes with it,
// and every answer with E_BUSY does. A handler that wrote E_UNREACHABLE down
// for a store error that was busy is answered E_BUSY, because the error says
// what the handler could not see.
func TestRetryAfterBelongsToEBusyAlone(t *testing.T) {
	locked := errors.New("database is locked")
	for _, c := range []struct {
		name string
		code wire.Code
		err  error
		want wire.Code
	}{
		{"away", wire.CodeUnreachable, errAway, wire.CodeUnreachable},
		{"away without an error", wire.CodeUnreachable, nil, wire.CodeUnreachable},
		{"not set up", wire.CodeUnreachable, state.ErrNoTrust, wire.CodeUnreachable},
		{"deadline of dbwait", wire.CodeUnreachable, dbwait.ErrBusy, wire.CodeBusy},
		{"store past its retries", wire.CodeUnreachable, fmt.Errorf("%w: %w", dbapi.ErrBusy, locked), wire.CodeBusy},
		{"another API at the step", wire.CodeUnreachable, state.ErrBusy, wire.CodeBusy},
		{"busy written down", wire.CodeBusy, nil, wire.CodeBusy},
		{"another code with a busy error", wire.CodeVerify, dbwait.ErrBusy, wire.CodeVerify},
	} {
		t.Run(c.name, func(t *testing.T) {
			reset(t)
			logging(t)
			w := httptest.NewRecorder()
			got := FailCoded(w, c.code, c.err)
			body, err := wire.ParseClose(w.Body.Bytes())
			if got != c.want || err != nil || body.Code != c.want || w.Code != session.HTTPStatus(c.want) {
				t.Fatalf("answered %q, body %s (%v), status %d; want %q", got, w.Body, err, w.Code, c.want)
			}
			if retry := w.Header().Get("Retry-After"); (retry != "") != (c.want == wire.CodeBusy) {
				t.Fatalf("%s with Retry-After %q", c.want, retry)
			}
		})
	}
	if !IsBusy(fmt.Errorf("put: %w", fmt.Errorf("%w: %w", dbapi.ErrBusy, locked))) || IsBusy(locked) || IsBusy(nil) {
		t.Fatal("IsBusy reads the chain wrong")
	}
}

// TestTheBusyLineQuotesNothingOfTheDriver is condition 5 of P9: the line
// db-busy carries the reason and the number, and nothing of the statement or
// its parameters. A driver's error may quote them -- a nonce, a user ID -- and
// it travels in the chain behind dbapi.ErrBusy right up to this function.
func TestTheBusyLineQuotesNothingOfTheDriver(t *testing.T) {
	const nonce, user = "nonce-7f3a9c41e2d8", "user-4711"
	driver := fmt.Errorf("%w: %w", dbapi.ErrBusy, fmt.Errorf(
		"Error 1213 (40001): Deadlock found when trying to get lock; statement INSERT INTO cd_once VALUES ('%s', '%s')",
		nonce, user))
	for _, c := range []struct {
		name string
		fail func(http.ResponseWriter) wire.Code
	}{
		{"FailFault", func(w http.ResponseWriter) wire.Code { return FailFault(w, driver, FromRows) }},
		{"FailCoded", func(w http.ResponseWriter) wire.Code { return FailCoded(w, wire.CodeUnreachable, driver) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			reset(t)
			buf := logging(t)
			if code := c.fail(httptest.NewRecorder()); code != wire.CodeBusy {
				t.Fatalf("code = %q, the busy arm was not reached", code)
			}
			got := buf.String()
			// The intermediate check: the line was written at all, or its
			// silence would pass below for a line that keeps its mouth shut.
			if !strings.Contains(got, "reason=db-busy") {
				t.Fatalf("no db-busy line: %q", got)
			}
			for _, leak := range []string{nonce, user, "INSERT", "Deadlock", "1213"} {
				if strings.Contains(got, leak) {
					t.Fatalf("the line quotes %q of the driver: %q", leak, got)
				}
			}
		})
	}
}
