// Package coreapp serves the channels of the core apps (cd.desktop,
// cd.users, cd.store) and hands every other channel to package relay. Core
// channels carry no end-to-end handshake of their own: the session to the API
// is already encrypted end to end (package wire, "Core apps").
//
// This package is the first caller of rights.Check, and that is where the
// promise of package rights is kept or broken. Check decides out of user,
// role, app, action and node, and it may read nothing unsigned out of the
// OPEN. What holds that is the resolving done here, and nowhere else:
//
//   - Request.App and Request.Manifest come from the app's row in the database
//     and from the manifest in that row, never from the OPEN. The OPEN only
//     says which row to look for; what the row answers is what decides. The
//     OPEN may therefore name an app it is not: the right that opens the
//     channel is the one of the resolved row
//     (TestTheResolvedAppDecidesAndNotTheOpen and its control).
//   - Request.Action is the action core.Lookup resolved, for a core channel,
//     and empty for an app channel, where Check takes the action out of the
//     manifest.
//   - Request.Node for a core controller action comes out of the task in the
//     OPEN (nodeOfTask), and that is a signed part: trust.MayRoot is checked
//     against exactly that node, and task.Check refuses a task whose own node
//     is a different one. For an app channel the node comes out of the row.
//
// What is logged, and why a complaint of the log never ends a channel: every
// channel that opens is written down (docs/superpowers/specs/
// 2026-09-19-ngc-kern-design.md, "Protokoll"). audit.ErrDropped says that the
// entry was written and that one field of it reads as dropped; whoever treated
// it as a refusal would turn a saved entry into a lost one, so it is ignored
// here on purpose. Only audit.ErrEntry writes nothing, and only an invented
// kind reaches it -- this package uses the entry points that are there
// (Log.Channel, Log.Task) and invents none.
package coreapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/appstore"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/audit"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/browser"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/controllers"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/dbwait"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/guard"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/httpapi"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/link"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/login"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/reason"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/rights"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/state"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/enc"
	"github.com/sorglos-it/cirrodesk/shared/proof"
	"github.com/sorglos-it/cirrodesk/shared/session"
	"github.com/sorglos-it/cirrodesk/shared/sign"
	"github.com/sorglos-it/cirrodesk/shared/store"
	"github.com/sorglos-it/cirrodesk/shared/task"
	"github.com/sorglos-it/cirrodesk/shared/trust"
	"github.com/sorglos-it/cirrodesk/shared/tunnel"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// trustList is the trust list as package state hands it out: the cached one,
// which every caller shares. Read it, never change it.
type trustList = trust.List

// verified is the chain back to the user's key, as the login made it.
type verifiedSession = session.Verified

// Tunnels is what the dispatcher needs of the tunnels that are open right
// now; *controllers.Registry implements it. It is an interface and not that
// type because a controller cannot be added to a registry from outside
// package controllers: without it a case could only ever measure an app whose
// controller is away, and "unreachable" would be the only state this package
// ever answered.
type Tunnels interface {
	Get(node string) (*controllers.Tunnel, bool)
}

// Relay forwards a channel to a controller; package relay implements it.
//
// raw is the payload of the browser's OPEN frame, byte for byte. It travels
// next to the parsed o and NOTHING can take its place: the end-to-end prologue
// of the forwarded channel hashes exactly these bytes
// (noisep.E2EPrologue), and an OPEN that was decoded and encoded again is a
// different byte string -- member order and spacing differ, and task 17
// measured it with a space the JSON encoder does not write. A relay handed
// only o would send the controller an OPEN that is not the shell's, and the
// far side would answer with a decryption error, which names the wrong layer.
//
// So: what is passed on here is the MEASURED thing and not the asserted one.
// Whoever "tidies" raw away because o looks like it carries the same
// information breaks every app channel, and the failure will not point here.
type Relay interface {
	Forward(ctx context.Context, s *browser.Session, c *link.Channel, o wire.Open, raw []byte,
		t *task.Task, node string)
	// CallController opens a channel to a controller without a user
	// (core.WithoutUser) and returns the result, or the code the channel
	// closed with. The API uses it to push a new trust list (users.go,
	// pushTrust).
	CallController(ctx context.Context, tun *controllers.Tunnel, app, service, action string,
		params json.RawMessage, in []byte) ([]byte, wire.Code)
}

// JoinCodes hands out the one-time code a new API server joins with; *join.Join
// implements it. Like Tunnels it is an interface and not that type because the
// package it lives in is a later task, and cd.users/join-code has to be
// measurable before it exists.
//
// Nothing of a code ever reaches a log or a message from here: users.go takes
// the code, puts it into the result and forgets it.
type JoinCodes interface {
	NewJoinCode(ctx context.Context) (tunnel.JoinCode, int64, error)
}

// Store is what the actions of cd.store need of package appstore. It is an
// interface for the reason Tunnels is one: *appstore.Stores reaches a
// controller and the network, so a case that had to build one could measure
// nothing of the dispatcher's own share -- the parameters it resolves, the
// code it maps, the result it encodes.
//
// The three actions of service controller are in here and are NOT left to the
// relay, and that is the point of the list: activate is a FlowTransfer action,
// so somebody has to write the Transfer header and the package on the tunnel
// hop, and relay.Forward writes neither. Deactivate and uninstall would pass
// through the relay, and then nothing on this side would happen at all:
// Deactivate is what sets the row's Active to false and writes the log line,
// and Uninstall is what removes the ui-tar and the approval of a version that
// is on no node any more, keeps the bought licence on purpose and empties or
// deletes the row. Delete-data is what removes the row of kept data once the
// controller deleted the data; through the relay that row would stand for
// good. All four therefore belong to this API and not to a pipe.
type Store interface {
	Sources(ctx context.Context) ([]core.SourceInfo, error)
	RefreshNow(ctx context.Context) ([]core.SourceInfo, error)
	Catalog(ctx context.Context, id string) (*store.Catalog, sign.Envelope, error)
	Installed(ctx context.Context) ([]core.InstalledApp, error)
	Upload(ctx context.Context, r io.Reader) (core.UploadResult, error)
	TakeLicense(ctx context.Context, app string, body []byte) (core.LicenseResult, error)
	InstallKey(ctx context.Context) (core.InstallKey, error)
	Activate(ctx context.Context, rq appstore.ActivateRequest) (wire.Code, error)
	Deactivate(ctx context.Context, rq appstore.DeactivateRequest) (wire.Code, error)
	Uninstall(ctx context.Context, rq appstore.UninstallRequest) (wire.Code, error)
	DeleteData(ctx context.Context, rq appstore.DeleteDataRequest) (wire.Code, error)
	// UsersAllowed is the seat count of a licence: how many users hold
	// "<app>/use" and whether the licence allows that many. It is not an
	// action of a channel -- cd.users/set-rights asks it before it lets a
	// right stand (setRights).
	UsersAllowed(ctx context.Context, app string) (int, bool, error)
}

// Updates is what cd.store/updates and cd.store/set-update need of package
// updates; *updates.Updates implements it. Rollout is NOT in here: a round is
// driven by the server's own beat and never by a channel of the shell, so the
// dispatcher has no way at all to start one.
type Updates interface {
	Rows(ctx context.Context) ([]core.UpdateInfo, error)
	SetSetting(ctx context.Context, s core.UpdateSetting) error
}

// Deps are what the dispatcher needs.
type Deps struct {
	S     *state.State
	Log   *audit.Log
	Login *login.Handler
	// Tunnels are the controller tunnels open right now, Controllers the
	// server that pairs new ones, Sessions the open shells and Join the join
	// codes of a new API server; the actions of cd.users use all four.
	Tunnels     Tunnels
	Controllers *controllers.Server
	Sessions    *browser.Registry
	Join        JoinCodes
	Relay       Relay
	// Store serves the actions of cd.store, Updates its two update actions.
	// Both may be nil, and then New registers NO handler for the actions that
	// need them: an action of service api without a handler answers
	// E_NOTFOUND (open), which says what is true -- this API does not serve
	// it. A handler that answered E_INTERNAL instead would blame the
	// installation for a seam nobody wired. server.Build always sets both, and
	// server.TestEveryStoreActionIsServedAfterBuild measures that through the real
	// wiring rather than through this comment.
	Store   Store
	Updates Updates
	// LicenseTaken hears of every licence Store.TakeLicense took without an
	// error, a licence that was not newer included: the controller keeps only
	// what is newer, so a second push is harmless. It must come back at once,
	// the admin's answer waits for it. nil: nothing is told.
	LicenseTaken func(ctx context.Context, app string)
	// Backup carries out cd.backup/api/* (backup.go). nil: E_NOTFOUND.
	Backup Backup
	// Parts is what the minute round found about the nodes of the trust list
	// (server/missing.go). It may be nil: then every API but this one reads
	// as offline and no part counts as missing.
	Parts Parts
}

// Parts answers for one node of the trust list whether the last minute round
// found it up, and since when it counts as missing (0 while it does not).
type Parts interface {
	Part(node string) (up bool, since int64)
}

// Call is one core action the API carries out itself.
type Call struct {
	S      *state.State
	Live   *login.Live
	Action core.Action
	Params core.Params
	Task   *task.Task
	// TaskEnv is the signed task EXACTLY as the shell sent it, beside the
	// verified Task. Both travel for the reason package relay keeps the raw
	// OPEN: the controller checks the signature itself, and an envelope that
	// was decoded and encoded again is a different byte string. Only a handler
	// that passes the task on to a controller reads it; nothing here decides
	// anything out of it, because what decides is Task, which task.Check
	// verified.
	TaskEnv *sign.Envelope
	// Confirm is the user's re-confirmation of TaskEnv, exactly as the shell
	// sent it, or nil where none came. It travels for the same reason
	// TaskEnv does: a handler that opens a channel of its own to a controller
	// has to put it on that OPEN, or the controller asks for a confirmation
	// this API already had (relay.ownOpen).
	Confirm *proof.Proof
	In      io.Reader // FlowIn: at most Action.MaxIn bytes
	Out     io.Writer // FlowOut: the API writes the data itself
	Admin   bool
	Rights  map[string]bool
}

// Handler serves one core action; the bytes it returns are the result.
type Handler func(ctx context.Context, rq *Call) ([]byte, error)

// Dispatcher routes a channel to its handler.
type Dispatcher struct {
	Deps
	handlers map[string]Handler
	// totp holds the secrets of cd.desktop/totp-begin until a code confirms
	// them; desktop.go says why they stay on the server.
	totp totpStore
}

// New returns a dispatcher with the handlers of cd.desktop and cd.users;
// tasks 19 to 23 register theirs beside them.
func New(d Deps) *Dispatcher {
	dp := &Dispatcher{Deps: d, handlers: map[string]Handler{}}
	dp.registerDesktop()
	dp.registerUsers()
	dp.registerStore()
	dp.registerBackup()
	return dp
}

// Register adds a handler. A second one for the same action replaces the
// first, which is what lets a test put its own answer in place of ours.
func (d *Dispatcher) Register(app, service, name string, h Handler) {
	d.handlers[app+"/"+service+"/"+name] = h
}

// Serves reports whether this dispatcher has a handler for an action. It is
// the wiring's way to hold that a seam is set: a handler that is missing shows
// itself otherwise only as an E_NOTFOUND to a shell, which is a hole nobody
// sees until somebody clicks. It answers about the handler and about nothing
// else -- an action of service controller without one is forwarded to the
// controller and is reachable all the same (open).
func (d *Dispatcher) Serves(app, service, name string) bool {
	_, ok := d.handlers[app+"/"+service+"/"+name]
	return ok
}

// errClose carries the code a channel closes with and the sentence that says
// which check said no.
//
// The sentence is a value of the closed list of package reason and never a
// text of an error: the Error method below is what a Go caller sees, and it
// stays the code alone, so no error text of ours can drift into a log or onto
// a screen through it.
//
// cause is the store's error behind an E_UNREACHABLE, kept for the one
// reading codeOf makes of it and for nothing else: Error never shows it, and
// no log line reads it. Compare an errClose by its code and its sentence, never
// as a whole with == or errors.Is: a cause of a type that is not comparable
// makes such a comparison panic.
type errClose struct {
	code   wire.Code
	reason reason.Reason
	cause  error
}

func (e errClose) Error() string { return string(e.code) }

// fail returns an error that closes the channel with code and the backstop
// reason of that code. Every refusal of this package says something; a site
// that knows more than the code says it with failWhy, and the backstop names
// the layer and that the reason is missing (reason.ForCode), so a gap reads as
// a gap in the log and not as an explanation.
func fail(code wire.Code) error { return errClose{code, reason.ForCode(code), nil} }

// failWhy returns an error that closes the channel with code and names the
// check that said no.
func failWhy(code wire.Code, why reason.Reason) error { return errClose{code, why, nil} }

// failDB returns an error that closes the channel with E_UNREACHABLE and
// reason.DB and keeps err for codeOf, which tells a busy store from one that
// is away. A site whose answer must stay E_UNREACHABLE whatever the store
// said uses failWhy instead.
func failDB(err error) error { return errClose{wire.CodeUnreachable, reason.DB, err} }

// codeOf returns the code an error closes with; anything unexpected is
// E_INTERNAL, and nothing of the error ever reaches the shell.
//
// An E_UNREACHABLE whose cause httpapi.IsBusy is E_BUSY: a held lock passes by
// itself in a moment and a database that is away does not, and only the cause
// can tell the two apart. It is the same rule as on the HTTP path
// (httpapi.FailCoded), so a shell hears the same code for the same store on
// both. E_BUSY goes to every peer without a check of its version: decision P8
// of 06.12. sends new codes once every part has P10, and the first cd release
// does. The sentence stays reason.DB for both; the log line tells them apart
// by the code beside it.
func codeOf(err error) wire.Code {
	var e errClose
	if errors.As(err, &e) {
		if e.code == wire.CodeUnreachable && e.cause != nil && httpapi.IsBusy(e.cause) {
			return wire.CodeBusy
		}
		return e.code
	}
	return wire.CodeInternal
}

// logLine writes the one line of a channel the dispatcher served. The answer
// is dropped on purpose (see OpenChannel).
//
// It writes on a round of its own, cut loose from the session: a channel
// that ran while the admin left (a removal waits up to core.RemoveWait, U49)
// is still a channel that ran, and a line missing for it is a gap in the
// log. It is bounded by dbwait.RoundWait, and the lines of one session by
// its channels.
func (d *Dispatcher) logLine(ctx context.Context, user, app, action, node string,
	code wire.Code, why reason.Reason) {
	lctx, cancel := dbwait.Round(context.WithoutCancel(ctx))
	defer cancel()
	_ = d.Log.Channel(lctx, user, app, action, node, code, why)
}

// reasonOf returns the sentence an error carries. An error that is none of
// ours gets the backstop of E_INTERNAL, which is the code codeOf answers for
// it: the two functions agree on the same error by construction.
func reasonOf(err error) reason.Reason {
	var e errClose
	if errors.As(err, &e) {
		return e.reason
	}
	return reason.ForCode(wire.CodeInternal)
}

// inputWhy is the sentence for a break of a channel's input. Only E_TOOLARGE
// is the bound of the action; a stream that stopped (E_TIMEOUT) or broke
// (E_PROTOCOL) gets the sentence of its own code, or a browser that gave its
// upload up reads like one that sent too much.
func inputWhy(code wire.Code) reason.Reason {
	if code == wire.CodeTooLarge {
		return reason.TooLarge
	}
	return reason.ForCode(code)
}

// OpenChannel serves one channel the browser opened.
//
// It runs in a goroutine of its own (browser.(*Server).channel), and a
// goroutine is where a panic is final: nothing above it can catch one, so
// before the catch below a programming error in any handler of any channel
// took the whole cd-api with it -- every session of every user, and the
// controller tunnels (V1.2 point 38). The catch is in TWO places on purpose:
// serve holds the work, so the channel still gets its code and its log line,
// and this line holds the little that happens after it, so a defect in the
// writing down cannot do what the work can no longer do. See package guard
// for what the line carries and what it may never carry.
func (d *Dispatcher) OpenChannel(ctx context.Context, s *browser.Session, c *link.Channel,
	o wire.Open, raw []byte) {
	defer func() { _ = guard.Hit(recover(), "coreapp.OpenChannel", c.Num) }()
	code, node, why, handed := d.serve(ctx, s, c, o, raw)
	if handed {
		// The relay wrote the one line of this channel when it closed
		// (relay.Forward), with the code it ended on; a second line here said
		// "ok" after it, whatever the controller had answered (U32). The relay
		// also closed the channel, so nothing is left to do.
		return
	}
	user := s.Live.Verified.Cert().User
	// The answer is dropped on purpose: audit.ErrDropped means the entry was
	// written with one field replaced, and a channel that ran must not be
	// turned into a failed one by a complaint about the log. See the package
	// comment.
	//
	// The reason goes into the log line of EVERY refused channel, and that is
	// the hole this closes: the line carried the code and nothing else, so
	// "E_INTERNAL" was all anybody could read of a decision that had a name
	// (measured 19.-21.10.2026 on the Debian machine, three refusals in a
	// row).
	d.logLine(ctx, user, o.App, o.Action, node, code, why)
	if code != "" {
		// The screen gets the narrower list: reason.Screen keeps the one
		// sentence out that would tell a user without a right whether an app
		// is installed. CloseBecause falls back to the German text of the code
		// for anything it may not say, which is what the shell got before.
		_ = s.CloseBecause(ctx, code, why, c.Num)
	}
}

// serve is open with the catch of one channel around it. A panic here is a
// bug of ours and never a refusal, so the channel ends E_INTERNAL -- the code
// open itself uses for everything it did not foresee (codeOf) -- and the node
// goes empty, because a panic says nothing about where the channel would have
// gone and a guessed node in the audit log would be worse than none.
//
// Why the channel is not simply left to die quietly: a channel that vanishes
// without a word is a false answer of its own, and the browser would wait for
// a result that is never coming (V1.2 point 50).
func (d *Dispatcher) serve(ctx context.Context, s *browser.Session, c *link.Channel,
	o wire.Open, raw []byte) (code wire.Code, node string, why reason.Reason, handed bool) {
	defer func() {
		if guard.Hit(recover(), "coreapp.open", c.Num) {
			// A panic is a defect of ours, so the line says that and names
			// no check: nothing refused here, something broke. Not handed,
			// whatever open had done: the line and the close are ours then.
			code, node, why, handed = wire.CodeInternal, "", reason.Defect, false
		}
	}()
	return d.open(ctx, s, c, o, raw)
}

// open does the work and returns the code to close with -- "" when the channel
// ran and closed itself -- the node the channel went to, for the log, the
// sentence that says which check said no, and whether the channel went to the
// relay, which then closed it and wrote its line itself.
func (d *Dispatcher) open(ctx context.Context, s *browser.Session, c *link.Channel,
	o wire.Open, raw []byte) (wire.Code, string, reason.Reason, bool) {
	v, err := d.S.Trust(ctx)
	if err != nil {
		return wire.CodeUnreachable, "", reason.Trust, false
	}
	now := d.S.Now()
	verified := s.Live.Verified
	if !wire.CoreApp(o.App) {
		return d.forward(ctx, s, c, o, raw, v.List, &verified, now)
	}
	action, ok := core.Lookup(o.App, o.Service, o.Action)
	if !ok {
		return wire.CodeNotFound, "", reason.ActionUnknown, false
	}
	node := nodeOfTask(o)
	t, code, why := rights.Check(ctx, d.S.DB, v.List, rights.Request{
		Action: action, Node: node, Open: o, Session: &verified}, now)
	if code != "" {
		return code, node, why, false
	}
	d.logTask(ctx, verified.Cert().User, o, t)
	if action.Service == core.ServiceController {
		// A root task of service controller runs on a controller, so the node
		// is the VERIFIED task's own and not the guess nodeOfTask read out of
		// the unverified payload. Without a task there is nothing to run and
		// nothing to forward; rights.Check has answered E_CONFIRM for that
		// case already, and this says it a second time instead of
		// dereferencing nil.
		if t == nil {
			return wire.CodeConfirm, node, reason.NoTask, false
		}
		node = t.Node
	} else {
		node = ""
	}
	// The handler is looked for FIRST and the relay comes second. Task 24
	// found it the other way round, and that order made three actions of the
	// contract unreachable: every action of service controller went to the
	// relay before a handler was ever looked for, and relay.Forward has for a
	// FlowTransfer action neither the Transfer header nor the file, so
	// cd.store/controller/activate ended in E_INTERNAL -- while deactivate
	// and uninstall did reach the controller and left this API's own books
	// untouched (the app's row, its log line, the rows of the version that was
	// removed).
	//
	// Turning it round moves ONLY what this API serves itself. What has no
	// handler is forwarded exactly as before -- cd.store/controller/install
	// and .../migrate are root tasks the controller carries out alone, and
	// TestAControllerActionWithoutAHandlerStillGoesToTheRelay holds that half.
	//
	// What it does not move is who may open any of this. rights.Check ran
	// above, before this line, for the handler path and the relay path alike:
	// every cd.store action is core.Action.Admin, so a user who is no admin
	// is already turned away with E_FORBIDDEN, and a root task without its
	// signed task with E_CONFIRM. A handler registered here therefore cannot
	// widen who gets in; it only decides what happens once somebody is in.
	h, ok := d.handlers[action.App+"/"+action.Service+"/"+action.Name]
	if !ok {
		if action.Service == core.ServiceController {
			// The relay writes the log line of a forwarded channel itself
			// (relay.Forward); handed tells OpenChannel not to write another.
			d.Relay.Forward(ctx, s, c, o, raw, t, node)
			return "", node, reason.None, true
		}
		return wire.CodeNotFound, node, reason.ActionUnserved, false
	}
	granted, admin, err := rights.Of(ctx, d.S.DB, v.List, verified.Cert().User)
	if err != nil {
		return codeOf(failDB(err)), node, reason.DB, false
	}
	code, why = d.run(ctx, s, c, o, action, t, h, granted, admin)
	return code, node, why, false
}

// forward resolves an app channel and hands it to the relay. App, manifest and
// node all come from the row; the OPEN only picked which row to read.
func (d *Dispatcher) forward(ctx context.Context, s *browser.Session, c *link.Channel, o wire.Open,
	raw []byte, l *trustList, verified *verifiedSession,
	now int64) (wire.Code, string, reason.Reason, bool) {
	row, err := d.S.DB.AppGet(ctx, o.App)
	switch {
	case errors.Is(err, dbapi.ErrNotFound):
		// An app that is not installed answers exactly like a missing right,
		// so the answer tells a user without the right nothing about the
		// installation (package rights, Check). The LOG says which of the two
		// it was -- its reader is an admin of this installation -- and
		// reason.Screen keeps that sentence off the screen.
		return wire.CodeForbidden, "", reason.AppUnknown, false
	case err != nil:
		return codeOf(failDB(err)), "", reason.DB, false
	}
	m, err := store.ParseManifest(row.Manifest)
	if err != nil {
		// A manifest the database cannot hold is a broken row, and a broken
		// row grants nothing.
		return wire.CodeForbidden, "", reason.AppUnknown, false
	}
	t, code, why := rights.Check(ctx, d.S.DB, l, rights.Request{
		App: &row, Manifest: m, Node: row.Node, Open: o, Session: verified}, now)
	if code != "" {
		return code, row.Node, why, false
	}
	d.logTask(ctx, verified.Cert().User, o, t)
	d.Relay.Forward(ctx, s, c, o, raw, t, row.Node)
	return "", row.Node, reason.None, true
}

// logTask notes a signed task with its signature. The signature goes in as
// base64url, which is the one form audit.Task keeps: handed the raw bytes it
// would drop them, and the task would stand in the log without the proof of
// who ordered it.
func (d *Dispatcher) logTask(ctx context.Context, user string, o wire.Open, t *task.Task) {
	if t == nil {
		return
	}
	sig := ""
	if o.Task != nil {
		sig = enc.B64.EncodeToString(o.Task.Sig)
	}
	_ = d.Log.Task(ctx, user, t.App, t.Action, t.Node, sig)
}

// run answers the first GRANT, reads the input, calls the handler and sends
// the result.
func (d *Dispatcher) run(ctx context.Context, s *browser.Session, c *link.Channel, o wire.Open,
	action core.Action, t *task.Task, h Handler, granted map[string]bool,
	admin bool) (wire.Code, reason.Reason) {
	// With a task the signed params are the params; the OPEN carries none of
	// its own then (wire.Open.Validate, and rights.Check again).
	raw := o.Params
	if t != nil {
		raw = t.Params
	}
	params, err := core.ParseParams(action, raw)
	if err != nil {
		return wire.CodeProtocol, reason.Params
	}
	// A core channel carries no end-to-end handshake of its own, so this GRANT
	// carries no Noise message 2: the session to the API is already encrypted
	// end to end (package wire, "Core apps").
	if err := s.SendGrant(ctx, c, wire.DefaultWindow, nil); err != nil {
		// The link, not a check: whoever reads this line is looking for a
		// session that went away, not for a refusal.
		return wire.CodeInternal, reason.Link
	}
	// The DATA of a FlowIn channel is STREAMED to the handler and not read
	// into a []byte first. It matters for one action and it decides whether
	// the process survives it: core.Action.MaxIn for cd.store/api/upload is
	// store.MaxPackage, four gigabytes, and a []byte of that is what an admin
	// with a large package used to kill this process with. Measured over the
	// channel at 16 and 64 MiB, before and after, with a run that collects on
	// purpose beside it: TestUploadHoldsNoPackageOnTheChannel.
	//
	// The bound is unchanged -- browser.Input counts what it hands out and
	// grants no credit past it -- and so is the code a broken input closes
	// with; only the moment it is known moved behind the handler
	// (browser.Input.Code).
	var in io.Reader = bytes.NewReader(nil)
	var stream *browser.Input
	if action.Flow == core.FlowIn {
		stream = s.Input(ctx, c, action.MaxIn)
		in = stream
	}
	out := &bytes.Buffer{}
	rq := &Call{S: d.S, Live: s.Live, Action: action, Params: params, Task: t, TaskEnv: o.Task,
		Confirm: o.Confirm, In: in, Out: out, Admin: admin, Rights: granted}
	body, err := h(ctx, rq)
	// The input is asked before the handler's own error: a handler answers
	// what IT made of a broken stream, and the code of the channel belongs to
	// the break itself. A handler that swallowed the error of its reader
	// cannot answer a result for half an upload either.
	if stream != nil && stream.Code() != "" {
		// The break of the input and not a check that said no: the stream
		// names the code.
		return stream.Code(), inputWhy(stream.Code())
	}
	if err != nil {
		return codeOf(err), reasonOf(err)
	}
	// What a handler did not read is read away here, so a channel never ends
	// quietly on half an input. Every FlowIn handler of this API reads to the
	// EOF itself, so this costs one comparison -- but it is what keeps the
	// sentence true for the next one.
	if stream != nil {
		if code := stream.Drain(); code != "" {
			return code, inputWhy(code)
		}
	}
	if action.Flow == core.FlowOut {
		// A data stream and not a result, so wire.MaxCallResult is not its
		// bound; what the one FlowOut action carries is a ui-tar, whose bound
		// is store.MaxUITotal.
		body = out.Bytes()
		if len(body) > store.MaxUITotal {
			return wire.CodeTooLarge, reason.TooLarge
		}
	} else if len(body) > wire.MaxCallResult {
		return wire.CodeTooLarge, reason.TooLarge
	}
	if err := s.SendResult(ctx, c, body); err != nil {
		return wire.CodeInternal, reason.Link
	}
	return "", reason.None
}

// nodeOfTask returns the node a task names, "" when the OPEN carries none: the
// API checks a task with the node it will forward to.
//
// This reads a field out of a payload nothing has verified yet, and that is
// allowed for one reason only: the value picks the target, and task.Check
// compares it against the signed task and refuses a mismatch (t.Node !=
// in.Node is an error). So a wrong value here can refuse a channel, never open
// one on a node the signed task did not name.
func nodeOfTask(o wire.Open) string {
	if o.Task == nil {
		return ""
	}
	var t struct {
		Node string `json:"node"`
	}
	if json.Unmarshal(o.Task.Payload, &t) != nil {
		return ""
	}
	return t.Node
}
