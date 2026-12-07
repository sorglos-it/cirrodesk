package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/dbwait"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/state"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// RetryBusy is what a caller is told to wait when the database was busy,
// in seconds. It is short on purpose: the thing he waits for is a queue of
// writers that measured ~180 writes a second per process, not a service that
// has to be started. Longer would only be a guess with more digits.
const RetryBusy = 5

// FailFault answers an error of package state or of the store: the code
// Fault picks, with a Retry-After beside it when that code is E_BUSY.
//
// Busy and away were one answer until P9, and that is measured, not supposed
// (point 48 of docs/vertraege-v1.2.md): a second program holding the file
// ended in E_UNREACHABLE -- the same 503 a database that is gone gets. Point
// 49 put a Retry-After beside it, which told a client that reads headers;
// since P9 (v1.3) the code itself says it, E_BUSY, and the header comes with
// E_BUSY alone. An E_UNREACHABLE carries none: it is the database away, and
// asking again in five seconds brings the same answer.
//
// It logs the reason and nothing of the request. An error on this path can
// carry a path, a name or a configuration, and a log line of a server goes
// into reports and chats; the two messages differ in wording, which is what
// makes them tellable apart, and neither says what was asked for.
func FailFault(w http.ResponseWriter, err error, from Origin) wire.Code {
	return FailCoded(w, Fault(err, from), err)
}

// IsBusy reports whether err is a held lock: dbwait's deadline ran out
// (dbwait.ErrBusy), the store spent its retries on a conflict
// (dbapi.ErrBusy), or another API holds the step (state.ErrBusy). All three
// pass by themselves in a moment, and all three are E_BUSY (P9).
func IsBusy(err error) bool {
	return dbwait.Busy(err) || errors.Is(err, dbapi.ErrBusy) || errors.Is(err, state.ErrBusy)
}

// FailCoded is FailFault for a caller that already holds the code and carries
// the error beside it. Its one reading of the error: an E_UNREACHABLE whose
// error IsBusy is answered E_BUSY, because a handler that wrote
// E_UNREACHABLE down for "the store failed" cannot see which of the two it
// met, and the error can.
//
// Two kinds of caller need it rather than FailFault. One picks the code by a
// reading of its own that Fault does not have -- login's sessionFault answers
// dbapi.ErrNotFound E_LOGIN, where Fault answers E_INTERNAL, because only the
// handler knows a missing row was the answer and not a damaged one. The other
// hands a code it wrote down itself (login/finish). Recomputing the code from
// the error would quietly undo the first and is why the code comes in.
//
// So the code decides what is answered, but for that one reading, and the
// error decides the log line. An error of a code that is neither
// E_UNREACHABLE nor E_BUSY is never read, and a nil error with E_UNREACHABLE
// is answered as a database that is away. The returned code is the one
// answered.
func FailCoded(w http.ResponseWriter, code wire.Code, err error) wire.Code {
	if code == wire.CodeUnreachable && IsBusy(err) {
		code = wire.CodeBusy
	}
	if code == wire.CodeBusy {
		// Warn and not Error: nothing is broken, and an admin who sees this
		// often has one program too many on one file (point 47). The line
		// carries the reason and the number, nothing of the request or of the
		// statement (P9, condition 5).
		busy.hit("the database did not come free in time, the caller is told to come back",
			"db-busy", slog.Int("retry-after", RetryBusy))
		FailRetry(w, code, RetryBusy)
		return code
	}
	if code != wire.CodeUnreachable {
		// Every other code is answered exactly as before and said nothing
		// about in the log.
		Fail(w, code)
		return code
	}
	if errors.Is(err, state.ErrNoTrust) {
		unset.hit("the installation is not set up yet, nobody can log in before the first setup",
			"not-set-up")
		Fail(w, code)
		return code
	}
	away.hit("the database could not be reached", "db-unreachable")
	Fail(w, code)
	return code
}

// The two counters of this path, and why they exist at all.
//
// Measured on 17.10.2026 against the running installation on Debian 13 (WSL2),
// 4096 callers at once on POST /api/v1/login/start: 12288 answers of this
// function wrote 12288 lines, up to 480 of them in ONE second, 1.3 MB of
// journal in 3.9 seconds. Every one of those requests is unauthenticated --
// the name in the body need not exist (login/start answers every name) -- so
// the lines are written at the asking of whoever asks, and the only brake on
// them is how fast the machine answers.
//
// login/start says this very thing one file over, about its OWN warning:
// "login/start has no brake in front of it, so anything oftener would be a way
// to fill a disk by asking" (login/start.go, nonceWarnTTL). That warning has a
// brake and is said at most once every five minutes; this one sat on the same
// unauthenticated path with none. The two halves of the fix are the two halves
// guard uses for the same problem one layer down (point 55):
//
//   - The COUNT is what survives, and it is what an overload looks like from
//     outside: Busy() and Unreachable() grow and never shrink, Report() puts
//     them in the log out of the housekeeping round once a minute and is
//     silent while neither has grown. Before this there was NO number for "too
//     full" anywhere in cd-api -- only lines, and a line is gone once
//     somebody rotates the file.
//   - The LINE stays, because the first of a kind is the news, and it carries
//     "since" -- how many answers of that kind came in the window that just
//     ended. So nothing is lost by the brake: 480 rejections in a second are
//     one line saying 480, where they were 480 lines saying nothing each.
//
// state.ErrNoTrust -- an installation that is MIGRATED but not yet set up --
// has a third line of its own (A3, B7). Before it, every login/start of such an
// installation said "the database could not be reached" about a database that
// answers perfectly well: 12288 of these lines in 3.9 s against a reachable
// file. Since E_NOT_SET_UP (PR 220) login/start and login/finish answer that
// code themselves and no longer come here with the error, so no caller reaches
// this line today. It stays as the brake for the next caller that hands
// E_UNREACHABLE with it: without it that caller would blame the database again,
// one unbraked line per unauthenticated request.
const warnEvery = 60 // seconds between two lines of one kind

// counter is one kind of rejection: how many there were, how many have been
// said out loud, and when a line of this kind was last written.
type counter struct {
	seen atomic.Uint64
	said atomic.Uint64
	last atomic.Int64
}

var (
	busy  counter // the database was there and would not come free
	away  counter // the database could not be reached
	unset counter // there is no trust list yet: the setup has not run
)

// Busy is how many callers have been told to come back because the database
// was busy, since the process started. Unreachable is the same for a database
// that could not be reached. They are the answer to "an overload that is only
// in the log is one nobody finds": the pair of numbers is what an admin can
// read after the fact, and what a report can carry.
func Busy() uint64        { return busy.seen.Load() }
func Unreachable() uint64 { return away.seen.Load() }

// hit counts one rejection and writes the line when the window has run out.
//
// The count is raised FIRST and always: a rejection the brake keeps quiet
// still has to show up in Busy(), or the brake would be the swallowing of
// point 50 with a nicer name.
func (c *counter) hit(msg, reason string, extra ...slog.Attr) {
	n := c.seen.Add(1)
	now := time.Now().Unix()
	last := c.last.Load()
	if n > 1 && now-last < warnEvery {
		return
	}
	// CompareAndSwap and not a plain store: under this load the line is
	// reached by many goroutines in the same moment, and exactly one of them
	// may have the turn. Whoever loses says nothing -- his rejection is
	// already counted, and the winner's "since" carries it.
	if !c.last.CompareAndSwap(last, now) {
		return
	}
	since := n - c.said.Swap(n)
	args := []any{"reason", reason, "count", n, "since", since}
	for _, a := range extra {
		args = append(args, a)
	}
	slog.Warn(msg, args...)
}

// Report writes the two totals to the log when either has grown since the last
// call, and nothing at all when neither has. It is called once a minute out of
// the housekeeping round, the same place guard.Report is called from, and for
// the same reason: a number no running program ever reads is a diagnostic with
// no way out (point 22).
//
// It is the SECOND way of showing and not a repetition of the first. The line
// of a single rejection is gone once somebody rotates the file; this one
// carries the total of the whole life of the process, so an overload an hour
// ago is still a number.
func Report() {
	b, u := busy.seen.Load(), away.seen.Load()
	lb, lu := reportedBusy.Swap(b), reportedAway.Swap(u)
	if b <= lb && u <= lu {
		return
	}
	slog.Warn("callers were turned away because the database was busy or could not be reached",
		"busy", b, "unreachable", u, "new-busy", b-lb, "new-unreachable", u-lu)
}

// ResetCountsForTest puts both counters and both windows back where a fresh
// process has them. It is here for tests and for nothing else, and it is
// exported for one measured reason: the counters are state of the PROCESS, so
// a case in ANOTHER package that wants to measure the LINE is only the first
// of its kind if nothing before it in the same test binary already was. Two
// cases in package login measured exactly that and went quiet when the brake
// arrived -- and a case that reads the silence of an earlier case is the trap
// messen.md names for counters and one-shot values.
//
// Nothing in the running program calls it: an operator who could put the
// numbers back could make an overload invisible, which is the whole thing the
// counters are against.
func ResetCountsForTest() {
	for _, c := range []*counter{&busy, &away, &unset} {
		c.seen.Store(0)
		c.said.Store(0)
		c.last.Store(0)
	}
	reportedBusy.Store(0)
	reportedAway.Store(0)
}

// What Report has already said out loud. Kept apart from counter.said, which
// belongs to the line of a single rejection: the two ways of showing count
// their own windows, or one would eat the other's news.
var (
	reportedBusy atomic.Uint64
	reportedAway atomic.Uint64
)
