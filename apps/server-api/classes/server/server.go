// Package server puts the API together: configuration, database, TLS, the
// paths of the shell and of the controllers, and the background rounds. It
// starts only when database and keys are in order and stops with a clear
// German message otherwise (Entwurf 4.6), instead of running half way.
//
// This package is the one place that knows every other one. That is on
// purpose: every classes/ package below it names what it needs as a field or
// an interface and nothing reaches sideways, so the wiring is readable in one
// file and a seam that is NOT wired shows up here as a field nobody sets.
package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/apitls"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/appstore"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/audit"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/backup"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/browser"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/controllers"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/coreapp"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/dbopen"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/dbwait"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/guard"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/httpapi"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/join"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/login"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/relay"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/secrets"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/setup"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/state"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/updates"
	"github.com/sorglos-it/cirrodesk/shared/config"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/sign"
	"github.com/sorglos-it/cirrodesk/shared/store"
	"github.com/sorglos-it/cirrodesk/shared/tunnel"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// SetupCodeFile is where the one-time code of the first setup lies: root's
// alone, never in the database and never in a log. The ulh script reads it.
var SetupCodeFile = filepath.Join(config.DataDir, "setup-code")

// SpoolDir is where appstore writes a package while it checks it and sends it
// on (appstore.Stores.Spool). DECISION, and the two things the contract notes
// asked to be weighed (Punkt 30) are weighed here:
//
//   - It is a directory of THIS server, under config.DataDir, and never
//     anything shared. Several API servers share the database and not the
//     disk, so a spool is only ever good for the one run that made it. That is
//     all it is used for: appstore.Activate writes the package, reads it twice
//     and removes it again within the one call (task 22, mutant spool-kept).
//   - Nothing waits here BETWEEN two calls, and nothing may: Build EMPTIES
//     this directory at every start (sweepSpool), because what lies in it
//     belongs to one call that is long over. What waits between the upload
//     and the activation of an app lies in HoldDir below, which is a
//     different directory for exactly that reason -- a package that an
//     emptying at start would take with it is a package the activation after
//     a restart will not find.
//     An app out of a store of the trust list needs neither: its package is
//     downloaded here against the checksum of the verified catalog entry.
//
// It is not the directory of the operating system: a package may be gigabytes
// and /tmp is a RAM disk on many systems. Build sweeps it, see sweepSpool.
var SpoolDir = filepath.Join(config.DataDir, "spool")

// HoldDir is where an upload keeps its package until an activation fetches
// it (appstore.Stores.Hold). IT CLOSES PUNKT 30, which was open from
// 12.10.2026 until 17.10.2026: cd.store/upload keeps only the ui-tar, and
// the shell sends no DATA on the activate channel either, so an activation of
// an uploaded app found no file and answered E_UNREACHABLE. Measured on a
// running installation on 17.10.2026, with everything else in the chain
// working: the package was uploaded, the node was offered, the admin had the
// right -- and the activation said "Dienst nicht erreichbar."
//
// Why it is a directory of ITS OWN and not SpoolDir: the spool is emptied at
// every start, and a held package has to survive a restart between the two
// calls. What this one gets instead is a sweep BY AGE, at every upload and
// once at every start (appstore.Stores.SweepHold).
//
// The limit stays what it always was, and appstore/hold.go writes it out:
// several API servers share the database and NOT the disk, so a package
// uploaded to one of them is not on the other, and an activation that reaches
// the other one answers E_UNREACHABLE as before.
var HoldDir = filepath.Join(config.DataDir, "uploads")

// AnchorFile is the trust anchor outside the database
// (config.AnchorFile, "/etc/cd/trust-anchor.json"). It is a variable of this
// package for the same reason the three above are: a case has to be able to
// put it into its own directory. Without that every case here read the file of
// the MACHINE it runs on - on windows that path can never exist and nothing
// showed, on linux with an installation in place three cases of this package
// were red (18.10.2026).
var AnchorFile = config.AnchorFile

// errNoTunnel reports that the controller a licence is meant for is away, and
// errTunnelEnded that its tunnel ended during the call. Both are what this API
// saw itself, so both are appstore.ErrGone and stop the pass (P356-1).
var (
	errNoTunnel    = fmt.Errorf("server: no tunnel to that controller: %w", appstore.ErrGone)
	errTunnelEnded = fmt.Errorf("server: the tunnel ended during the call: %w", appstore.ErrGone)
)

// Server is one running API.
type Server struct {
	Cfg   *config.API
	State *state.State
	Cert  tls.Certificate

	handler http.Handler
	login   *login.Handler
	setup   *setup.Handler
	st      *appstore.Stores
	up      *updates.Updates
	core    *coreapp.Dispatcher
	relay   *relay.Relay
	ctl     *controllers.Server
	tunnels *controllers.Registry
	// sessions are the open shells. The notice of a controller goes to all of
	// them (Server.notice), so this server needs the same registry the socket
	// server and the dispatcher have.
	sessions *browser.Registry

	// spool is the directory of this run, SpoolDir unless a test moves it.
	spool string
	// round and hourly are held while the matching background round runs.
	// DECISION on "how many at once": one OF EACH, and no longer one over
	// both.
	//
	// What stays: a round that outlives its tick must not start a second one
	// on top of itself. The hourly round fetches catalogs over the network
	// and writes their rows, and two of them would write the same rows
	// against each other. A tick that finds its round busy is dropped and not
	// queued: the next tick does the same work anyway.
	//
	// What changed, and the reason is measured rather than argued: one lock
	// over both rounds made a slow CATALOG round drop the HOUSEKEEPING ticks,
	// and the catalog round is the one with an unbounded part in it. Measured
	// on 15.10.2026 (appstore.Refresh): a store that accepts and never
	// answers holds the fetch for 60,001 s -- Stores.Client's own Timeout,
	// PER REQUEST -- so a trust list with four such stores holds the hourly
	// round for four minutes, and every minute tick in them was dropped.
	// Housekeeping is what logs expired sessions out, so that was expired
	// sessions left standing for a reason that had nothing to do with them.
	//
	// Separating the locks is safe for exactly the reason the shared one was
	// taken for: the rounds do not write the same rows. The minute round
	// purges sessions and reads the trust list afresh; the hourly one writes
	// catalog rows and the store notes. Each still has to be alone with
	// ITSELF, which is what two locks say and one lock said too broadly.
	round  sync.Mutex
	hourly sync.Mutex
	// trustSaid is the text of the last fault the minute round said about the
	// trust list, "" after a round that read it. Written and read only there,
	// under s.round; see Server.minute.
	trustSaid string

	// licences is st.PushLicenses, held apart so a test can see which node
	// hello hands it: a wrong one lets a returning controller miss an expired
	// licence, and nothing else would show it.
	licences func(ctx context.Context, node string,
		send func(ctx context.Context, node, app string, env sign.Envelope) error) error
	// licenceCall is callLicence, held apart so a test can answer a licence
	// slowly, not at all, or with any code, without a tunnel: the abort of a
	// pass hangs on this API's own clock and on what it knows of the tunnel,
	// and a case has to show that no answer of a controller moves either.
	licenceCall func(ctx context.Context, node string, params, body json.RawMessage) ([]byte, wire.Code, error)
	// push runs the pushes a taken licence starts (licencepush.go).
	push licencePush

	// missing remembers which nodes of the trust list were away in the last
	// rounds (missing.go). Written by the minute round, read by
	// cd.users/nodes through coreapp.Deps.Parts.
	missing *absence
}

// Build makes everything the API needs and fails if anything is missing.
func Build(ctx context.Context, cfg *config.API, version string) (*Server, error) {
	box, err := secrets.NewBox(cfg.SecretKey)
	if err != nil {
		return nil, errors.New("der geheime Schlüssel in api.json ist unbrauchbar")
	}
	// config.LoadAPI has checked the length already; this says so where it
	// matters, because without this key session.Challenge cannot answer a name
	// that does not exist, and the API would have to give itself away.
	if len(cfg.ChallengeKey.Bytes()) != 32 {
		return nil, errors.New("der Schlüssel challengeKey in api.json ist unbrauchbar")
	}
	host, err := apitls.Host(cfg.URL)
	if err != nil {
		return nil, errors.New("die Adresse url in api.json ist keine Tunnel-Adresse")
	}
	cert, pin, err := apitls.Ensure(cfg.Cert, cfg.CertKey, host, time.Now())
	if err != nil {
		return nil, errors.New("das TLS-Zertifikat der API lässt sich nicht anlegen oder lesen")
	}
	// The owner of the migration lock. On SQLite this very call migrates, so
	// the name has to be in place before the open and not after it.
	// The deadline of the start, not none: on SQLite this call migrates, and
	// a second program on the same file holds it for the measured 80,6 s of a
	// full retry chain with no word to the admin meanwhile. Point 32 decided
	// the shape -- a service that hangs at the start is worse than one that
	// does not start, and the restart belongs in the service file.
	octx, ocancel := dbwait.Start(ctx)
	db, err := dbopen.Open(octx, cfg.DB, dbopen.OwnerOf(cfg.Node))
	ocancel()
	if behind := (*dbopen.SchemaBehind)(nil); errors.As(err, &behind) {
		// Its own sentence: the database answers, and what it lacks is
		// played in from the server with the role db, not waited for.
		return nil, fmt.Errorf("der Datenbank fehlen Migrationen dieser API (%s); einspielen mit %s "+
			"auf dem Server mit der Rolle db, den Zugang migrate aus seiner controller.json auf der Standardeingabe",
			versions(behind.Missing), dbopen.MigrateHint)
	}
	if err != nil {
		return nil, errors.New("die Datenbank ist nicht erreichbar")
	}
	s := state.New(cfg, db, box, pin)
	s.AnchorFile = AnchorFile
	lg := &audit.Log{DB: db, Now: s.Now}
	lh := login.New(s)
	tunnels := controllers.NewRegistry()
	sessions := browser.NewRegistry()
	ctl := &controllers.Server{S: s, Tunnels: tunnels, Log: lg}
	rl := &relay.Relay{S: s, Tunnels: tunnels, Log: lg}
	st := appstore.New(s)
	jn := join.New(s)
	// The two unsigned-in doors of the installation write to the SAME log an
	// admin reads in "Benutzer & Rechte", and they are the two that wrote
	// nothing at all until now (docs/messungen-m1-m3.md, M3).
	jn.Log = lg
	// The one implementation of appstore.Sender in operation. Task 22 left
	// Stores.Send nil and every step of it answered E_INTERNAL until here.
	st.Send = &sender{Tunnels: tunnels, Relay: rl}
	st.Spool = SpoolDir
	// The hold of uploaded packages, and the sweep that keeps it from growing
	// without end. It runs here, at the build of the server, because this is
	// the one moment a machine that takes no further upload still passes
	// through (HoldDir).
	st.Hold = HoldDir
	st.SweepHold()
	// ONE adapter for both packages, which is what task 23 asked for: Send is
	// the very same value appstore got, not a second one of its own. It can
	// be, because updates.Updates.Send is of type appstore.Sender -- stage and
	// install are core actions on a controller exactly as activate and
	// uninstall are. Updates uses only the half without a user (task, client
	// and proof nil, core.WithoutUser); appstore uses both halves.
	//
	// Spool is the same directory as well, and that is right rather than
	// convenient: both write a file of up to four gigabytes while they read
	// it, both remove it in the same call, and sweepSpool clears whatever a
	// killed run left behind for either of them. config.DataDir and never the
	// operating system's directory, which is a RAM disk on many systems.
	up := &updates.Updates{S: s, Stores: st, Tunnels: updates.FromRegistry(tunnels),
		Send: st.Send, Log: lg, Spool: SpoolDir}
	// The backup of this API's own SQLite (A22). Assigned only when there: a
	// nil *Node in the interface would be a Backup that is not nil.
	var bk coreapp.Backup
	if n, err := backup.Of(cfg, version); err == nil {
		bk = n
	} else if !errors.Is(err, backup.ErrNotSQLite) {
		slog.Info("this API has no folder for its backups, cd.backup/api is not served",
			"dir", backup.Dir, "err", err)
	}
	parts := &absence{}
	d := coreapp.New(coreapp.Deps{S: s, Log: lg, Login: lh, Tunnels: tunnels, Parts: parts,
		Controllers: ctl, Sessions: sessions, Join: jn, Relay: coreRelay{rl},
		Store: st, Updates: up, Backup: bk})
	bs := &browser.Server{S: s, Login: lh, Open: d, Sessions: sessions}
	sh := &setup.Handler{S: s, CodeFile: SetupCodeFile}
	if _, err := sh.EnsureCode(); err != nil {
		// Two faults end up here and they send the admin to two different
		// files. EnsureCode reads the trust list BEFORE it ever looks at the
		// code file, so a list it cannot read -- rows that contradict each
		// other, or a pin in config.AnchorFile naming a version the rows do
		// not carry -- used to come out under the name of the code file.
		// Measured on 18.10.2026 at the installation on Debian 13: such a pin
		// killed the API in a restart loop, and the one line it printed
		// blamed a file that was never touched.
		//
		// Which of the two it was is asked and not guessed: the question is
		// exactly "can the trust list be read", so it is put to state.Trust
		// instead of to a list of sentinels that the next error would not be
		// on. ErrNoTrust is the open setup and belongs to the code file.
		if _, terr := s.Trust(ctx); terr != nil && !errors.Is(terr, state.ErrNoTrust) {
			return nil, errors.New("die Vertrauensliste dieser Anlage lässt sich nicht lesen; " +
				"zuerst " + config.AnchorFile + " prüfen, dann die Datenbank")
		}
		// The reason is kept, and that is not cosmetics: this one sentence
		// fits a file somebody laid out, a read-only disk and a database that
		// was merely BUSY alike. One of those is mended by removing a file,
		// another by waiting, and the admin cannot tell which.
		//
		// What that cost is measured, and it was paid by the review of this
		// change itself. Wrapping the reason here was first justified with 6
		// of 30 pairs on 13.10.2026 refusing "with this very sentence", and
		// that was read as the O_EXCL window in setup.EnsureCode. The sentence
		// cannot carry that reading -- it is exactly the sentence that threw
		// the reason away. Re-measured on 16.10.2026 (WSL/ext4, two real
		// cd-api on one SQLite file over HTTP, 100 pairs after and 100
		// before): that window fired 0 times either way, while a start that
		// got here failed in EnsureInstallation with "state: another API is
		// at this step". Only the wrapping made that readable at all.
		//
		// Nothing of the one-time code itself can travel in it: setup.
		// EnsureCode names the file and never what stands in it.
		return nil, fmt.Errorf("der Einmal-Code für die Ersteinrichtung lässt sich nicht anlegen: %w", err)
	}
	controllers.Version = version
	srv := &Server{Cfg: cfg, State: s, Cert: cert, login: lh, setup: sh, st: st, up: up,
		core: d, relay: rl, ctl: ctl, tunnels: tunnels, sessions: sessions, spool: SpoolDir,
		missing: parts, licences: st.PushLicenses}
	// A controller that connects gets the newest trust list and the newest
	// licence of every paid app it runs, right away.
	ctl.OnHello = srv.hello
	srv.licenceCall = srv.callLicence
	// And a licence an admin takes goes to its controller at once (A32).
	d.LicenseTaken = srv.licenceTaken
	// What a controller reports about an update it was told to install.
	//
	// It needs a wrapper after all. Task 23 noted this seam as "fits without
	// one", and measured it does not: the hook is
	// func(ctx, *controllers.Tunnel, store.UpdateReport) while Report takes
	// the node as a string, and Go converts neither. The node comes off the
	// tunnel, which is the one place it can come from -- the report itself
	// carries no node, and one it carried would be the controller's word
	// about which controller it is.
	//
	// Report is called IN LINE in the tunnel's single reader
	// (controllers.Server.control), so it has to be short: it writes one map
	// entry and wakes whoever waits, and writes no log line on purpose (task
	// 23 -- a controller reports several times per update, and a line per step
	// would bury the one entry that counts, the round that was broken off).
	ctl.OnReport = func(ctx context.Context, t *controllers.Tunnel, r store.UpdateReport) {
		up.Report(ctx, t.Node, r)
	}
	// What a controller says about one of its services. Without this line the
	// API read every wire.CtlNotify and dropped it at the nil test in
	// controllers.Server.control -- "my service has died" reached no shell and
	// left nothing behind either.
	ctl.OnNotice = srv.notice
	srv.handler = requestLog(cfg.Node, srv.routes(httpapi.Routes{
		Setup: sh.Serve, Login: lh.Start, Finish: lh.Finish, Logout: lh.Logout,
		Trust: lh.Trust, Socket: bs.Socket,
	}.Mux(), ctl, jn))
	if err := srv.sweepSpool(); err != nil {
		return nil, errors.New("das Zwischenlager für Pakete lässt sich nicht anlegen oder räumen")
	}
	return srv, nil
}

// routes puts the tunnel paths in front of the shell's router. It is a switch
// and not a second http.ServeMux on purpose: a ServeMux answers a path it has
// to clean with a redirect of its own making, past everything this program
// promises, and httpapi.Routes.Mux guards exactly against that -- a mux
// wrapped around it would put that hole back in front of the guard.
func (s *Server) routes(shell http.Handler, ctl *controllers.Server, jn *join.Join) http.Handler {
	type route struct {
		method string
		h      http.HandlerFunc
	}
	paths := map[string]route{
		tunnel.PathTunnel: {http.MethodGet, ctl.Tunnel},
		tunnel.PathPair:   {http.MethodPost, ctl.Pair},
		tunnel.PathJoin:   {http.MethodPost, jn.Accept},
		join.PathKeys:     {http.MethodGet, jn.Keys},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The escaped path, matched EXACTLY and never cleaned. A path that
		// would have to be cleaned matches none of these four and goes to the
		// shell's router, whose own guard answers it with E_NOTFOUND -- so
		// //tunnel/pair is not the pair path, and that is measured.
		//
		// A second clean guard stood here and is gone again: a mutant that
		// took it away killed no case, because every path either matches one
		// of these four exactly or reaches the guard behind. A bolt that
		// holds nothing is worse than none, it only reads as if it did.
		rt, ok := paths[r.URL.EscapedPath()]
		if !ok {
			shell.ServeHTTP(w, r)
			return
		}
		if r.Method != rt.method {
			httpapi.Fail(w, wire.CodeProtocol)
			return
		}
		rt.h(w, r)
	})
}

// Handler returns the router; tests use it without a listener.
func (s *Server) Handler() http.Handler { return s.handler }

// sweepSpool makes the spool directory and removes what an earlier run left in
// it. A run that is killed between writing a package and removing it leaves up
// to four gigabytes behind: appstore removes it with defer, and defer does not
// run on SIGKILL or a power cut. Nobody else writes here, so everything found
// is a leftover of a run that is over.
func (s *Server) sweepSpool() error {
	if err := os.MkdirAll(s.spool, 0o700); err != nil {
		return err
	}
	es, err := os.ReadDir(s.spool)
	if err != nil {
		return err
	}
	for _, e := range es {
		if err := os.RemoveAll(filepath.Join(s.spool, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// Run listens and keeps the background rounds going until ctx ends.
func (s *Server) Run(ctx context.Context) error {
	ln, err := tls.Listen("tcp", s.Cfg.Listen, s.TLSConfig())
	if err != nil {
		return err
	}
	return s.serve(ctx, ln)
}

// TLSConfig is the one hop between Apache and this API.
//
// What this listener holds, measured on 12.10.2026 against a listener with
// these fields AND the CipherSuites line that used to stand below -- the point
// of the measurement is that the line changed nothing (openssl s_client 3.5.7
// and a Go client):
//
//   - TLS 1.3 and nothing else. A client that offers TLS 1.2 gets
//     "tlsv1 alert protocol version" and no connection.
//   - X25519 and P-256 as the key share groups. A client that offers only
//     secp384r1 gets "handshake failure". Both halves are a case of their own
//     now (TestTLSConfigTakesTLS13Only), measured in Go, because
//     CurvePreferences IS read under TLS 1.3 while CipherSuites is not.
//
// What it does NOT hold, and what the line that used to stand here claimed:
// the design asks for AES-256-GCM alone on this hop (Entwurf 4.5), and a
// CipherSuites field cannot ask for it. Go ignores CipherSuites under TLS 1.3
// ("TLS 1.3 cipher suites are not configurable", crypto/tls), and this
// listener therefore takes all three of them: measured, a client offering only
// TLS_CHACHA20_POLY1305_SHA256 connects, one offering only
// TLS_AES_128_GCM_SHA256 connects, and a Go client with the default list ends
// up on TLS_AES_128_GCM_SHA256 although the field named AES-256 alone. So the
// field is gone rather than left standing: a setting that reads like a bound
// and holds nothing is worse than no setting, because the next reader stops
// looking.
//
// Where the bound really is: on the CLIENT, which is Apache and only Apache in
// front of this listener -- "Apache bietet der API nur diese Verschlüsselung
// an" (Entwurf 4.5), set up by cd-web as SSLProxyProtocol TLSv1.3 and
// SSLProxyCipherSuite TLSv1.3 TLS_AES_256_GCM_SHA384 (shared/ulh.md). A
// TLS 1.3 server cannot pick a suite its client did not offer, so the hop runs
// on AES-256-GCM as long as that configuration is the one in front. What is
// open, and what no code here can close, is anything ELSE that reaches this
// port: it is not held to AES-256-GCM (decision protocol, 12.10.2026). All
// three suites are strong, so this is a promise that was not kept, not a hole.
//
// TestTLSConfigNamesNoCipherSuite and TestTLSConfigTakesTLS13Only keep both
// halves of this paragraph from drifting back.
func (s *Server) TLSConfig() *tls.Config {
	return &tls.Config{
		Certificates:     []tls.Certificate{s.Cert},
		MinVersion:       tls.VersionTLS13,
		MaxVersion:       tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{tls.X25519, tls.CurveP256},
	}
}

// ShutdownWait is how long a stopping server waits for open requests.
const ShutdownWait = 5 * time.Second

// serve runs the listener and the rounds and returns when both are done.
//
// No limit is set on how many connections may be open at once, and that is
// said rather than left to be found: Apache stands in front of this listener
// and is the only thing that reaches it, so a bound here would cap Apache and
// not a caller. What is bounded is one background round at a time
// (Server.round) and the ShutdownWait a stop waits for open requests.
func (s *Server) serve(ctx context.Context, ln net.Listener) error {
	srv := &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	s.push.start(ctx)
	var rounds sync.WaitGroup
	rounds.Add(2)
	// The catch around the LOOP, next to the one around a single round in
	// Server.once: once keeps the beat turning over a panic in the work of a
	// round, this one keeps a panic in the beat itself -- the tickers, the
	// select -- from taking the server down with every session of every user.
	// After it the housekeeping is over for the life of this process, which is
	// exactly why guard's line is ERROR and counted: an installation whose
	// sessions stop expiring must be findable (V1.2 point 50).
	go func() {
		defer rounds.Done()
		defer func() { _ = guard.Hit(recover(), "server.rounds", 0) }()
		s.rounds(ctx)
	}()
	// In the same WaitGroup, so a stop waits for a round that is running
	// instead of leaving it behind: Rollout checks the context between nodes
	// and awaitInstalled selects on it, so it comes back of its own accord.
	go func() {
		defer rounds.Done()
		defer func() { _ = guard.Hit(recover(), "server.rollouts", 0) }()
		s.rollouts(ctx, s.up.Rollout)
	}()
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		// A panic in the shutdown is the one that would be hardest to see: the
		// process is going down anyway, so a crash here looks like the stop it
		// was asked for. close(stopped) above still runs, so serve comes back
		// and the exit code stays the one the caller decides.
		defer func() { _ = guard.Hit(recover(), "server.shutdown", 0) }()
		<-ctx.Done()
		// WithoutCancel: ctx is already done, and a shutdown that inherited it
		// would cut every open connection at once instead of letting it end.
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ShutdownWait)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	slog.Info("cd-api listening", "listen", s.Cfg.Listen, "node", s.Cfg.Node)
	err := srv.Serve(ln)
	<-stopped
	rounds.Wait()
	s.push.close()
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Minute and Hour are the two beats of the background rounds; a test makes
// them milliseconds instead of waiting.
//
// FirstCatalog is how long after the start the catalog round runs for the
// FIRST time, and it is a beat of its own because the hour alone was a
// measured fault (V1.2 point 66): an installation that has just been set up
// has no catalog row, the store then says so for a whole hour, and every
// restart of cd-api pushed that first fetch out by another full hour -- so an
// installation somebody is working on never fetched one at all.
//
// A minute and not at once: nothing in the round needs to be the first thing
// the process does, and a plant that comes up after a power cut should answer
// its own users before it reaches outside.
//
// What this does NOT touch is the reason the rollout round waits an hour
// ("an installation that comes up must not begin replacing its own parts
// before anybody has looked at it", Server.rollouts). That sentence is about
// REPLACING parts, and this fetches a signed document and writes it to a row
// -- nothing is installed, activated or exchanged by it, and store.Refresh
// leaves the last good catalog in place for every store that fails.
var (
	Minute       = time.Minute
	Hour         = time.Hour
	FirstCatalog = time.Minute
)

// rounds keeps housekeeping and catalogs going until ctx ends.
func (s *Server) rounds(ctx context.Context) {
	minute := time.NewTicker(Minute)
	hour := time.NewTicker(Hour)
	// A timer and not a ticker: it fires once, and the hourly beat above is
	// untouched by it -- the two are not synchronised and nothing here resets
	// hour, so a plant still fetches on its own hour afterwards.
	first := time.NewTimer(FirstCatalog)
	defer minute.Stop()
	defer hour.Stop()
	defer first.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-minute.C:
			s.once(&s.round, func() { s.minute(ctx) })
		case <-first.C:
			// Through s.once like every other catalog round, so the first
			// fetch cannot run beside a catalog round that is already going.
			s.once(&s.hourly, func() { s.hour(ctx) })
		case <-hour.C:
			s.once(&s.hourly, func() { s.hour(ctx) })
		}
	}
}

// once runs fn unless the round that holds mu is already running; see
// Server.round. The lock is handed in rather than read off the server,
// because each round has one of its own now: the two rounds write different
// rows and only ever have to be alone with themselves.
func (s *Server) once(mu *sync.Mutex, fn func()) {
	if !mu.TryLock() {
		slog.Warn("a background round is still running, this tick is dropped")
		return
	}
	defer mu.Unlock()
	// The catch sits around ONE round, and that is the decision this line
	// carries: a background round may not quietly stop. Caught around the
	// loop alone, one panic in one minute round would end the housekeeping
	// for the life of the process -- expired sessions would stay logged in
	// and the trust list would stay as it was, and the API would keep
	// answering as if both had been done, which is the false answer of V1.2
	// point 50. Here the broken round ends loudly and the NEXT tick runs the
	// round again. Channel 0: this is nobody's channel.
	defer func() { _ = guard.Hit(recover(), "server.round", 0) }()
	fn()
}

// minute is the housekeeping round: expired sessions out, trust list afresh,
// and the count of caught programming errors said out loud if it has grown.
//
// It carries a deadline of its own (dbwait.Round, 30 s) where it carried none
// at all, and both halves of that matter. Measured before: a store call of
// this round waits busy_timeout times maxTries against a second program on
// the file -- 80,6 s, point 48 -- and because minute and hour shared s.round
// then (Server.once), that hang dropped the ticks of BOTH rounds.
// Housekeeping is what logs expired sessions out, so an hour of it dropped is
// an hour of sessions that should have ended standing. The rounds hold a lock
// each now (Server.hourly), so a hang of this round is this round's alone.
//
// A round is the one purpose that may simply come back later: the next tick
// is a minute away, so giving up costs one round and nothing else. That is
// why the figure is RoundWait and not UserWait -- nobody is waiting at a
// screen -- and why it is under the beat rather than over the retry chain.
//
// The two calls get a deadline EACH and not one over the pair, so a slow
// purge cannot eat the refresh's time and leave the trust list unread for a
// reason that is not its own.
//
// httpapi.Report stands beside guard.Report and for the same reason: it says
// how many callers were turned away because the database was busy or away,
// and without it those two counts would be numbers no running program ever
// reads. It is after guard.Report because a panic weighs more than a queue.
//
// guard.Report is LAST on purpose. A panic in either step above is caught by
// Server.once around this round, so the count it would report is one this
// round can no longer reach -- it reaches the log at the next tick instead,
// one minute later, which is the price of the catch sitting around the round
// and not around each step. Put first, the call would report the state of the
// minute before and read just as late.
func (s *Server) minute(ctx context.Context) {
	purge, cancel := dbwait.Round(ctx)
	err := s.login.Purge(purge)
	reason := roundReason(purge, err)
	cancel()
	if err != nil {
		slog.Warn("housekeeping failed", "reason", reason, "error", err)
	}
	fresh, cancel := dbwait.Round(ctx)
	defer cancel()
	_, err = s.State.Refresh(fresh)
	reason = roundReason(fresh, err)
	if err != nil {
		// Said when it CHANGES, not once a minute. Measured on the small
		// plant on 18.10.2026: 54 identical lines in the 54 minutes one
		// cd-api had been up, every one of them "state: no trust list yet"
		// -- the expected state of an installation that is set up and not
		// yet paired, so the line said nothing a reader could act on and
		// buried the lines that do. guard.Report two calls below refuses to
		// make exactly this noise, and in exactly these words ("a line every
		// minute saying none is the kind of noise that teaches people to stop
		// reading the log"); this call was the one place in the round that
		// still made it.
		//
		// The memory is the MESSAGE and not a flag: a different fault is a
		// new thing to say, and the same fault after a good round is too --
		// which is what the else below is for. A database that locks, frees
		// and locks again is two events, not one.
		//
		// No lock around the field: Server.once holds s.round while a round
		// runs, and this round is the only reader and the only writer.
		if msg := err.Error(); msg != s.trustSaid {
			s.trustSaid = msg
			slog.Warn("trust list could not be read", "reason", reason, "error", err)
		}
	} else {
		s.trustSaid = ""
	}
	// Under the refresh's OWN deadline, not under a new one and not without
	// one. State.Trust answers out of its cache and goes to the database only
	// when nothing is cached -- that is, right after the refresh above failed
	// on an empty cache. With the round's bare context that was a second,
	// unbounded wait (TestTheHousekeepingRoundBoundsItsSecondCallToo); under
	// the spent deadline it gives up at once, and with a version cached it
	// answers without a store call either way.
	if v, err := s.State.Trust(fresh); err == nil && v.List != nil {
		// A round of its own for the heartbeats: the refresh's deadline may
		// be spent, and then no API would ever see this one beat.
		beat, cancel := dbwait.Round(ctx)
		defer cancel()
		// time.Now and not State.Now: the heartbeat's three minutes are
		// timed on the monotonic clock this carries.
		at := time.Now()
		s.missing.check(v.List.Nodes, s.Cfg.Node, at.Unix(), s.missing.beats(beat, s.State.DB,
			v.List.Nodes, s.Cfg.Node, at, func(id string) bool {
				_, ok := s.tunnels.Get(id)
				return ok
			}))
	}
	// The database nodes under a round of their own: the probe gives each
	// node the pool's connect deadline, and the heartbeat round above may
	// have spent its own.
	probe, cancelProbe := dbwait.Round(ctx)
	defer cancelProbe()
	s.missing.checkDB(dbopen.ProbeNodes(probe, s.Cfg.DB), time.Now().Unix())
	guard.Report()
	httpapi.Report()
}

// hour is the catalog round.
//
// It still gets no deadline of its OWN, and that is now a measurement and no
// longer a gap. Measured on 15.10.2026 against the TLS store server of
// appstore's fixture: the whole round takes a median of 0,525 ms and at most
// 3,709 ms over twenty runs when the store answers; the fetch takes exactly
// what the store takes (204,1 ms for a store delaying 200 ms); and the only
// bound on a store that never answers is Stores.Client's own Timeout, 60,001 s
// measured. So thirty seconds over the round would cut a fetch at half the
// bound the client already holds, while the DATABASE calls underneath it had
// no bound at all -- that measurement ran into its own cap of 20,003 s and
// Refresh then answered nil, so this line logged reason=none for a database
// nobody could reach.
//
// Both halves live where they belong now: appstore.Refresh bounds each of its
// database calls with dbwait.Round and hands a database failure back, the
// fetch keeps the client's own measured figure, and this round reads the
// reason off the error it is finally given.
//
// What is NOT closed, and cannot be closed here: the client's bound is per
// REQUEST, so N stores in the trust list are N times 60 s. That is why this
// round no longer shares its lock with the minute one (Server.hourly) -- a
// catalog round that is slow for four minutes now costs its own ticks and
// none of the housekeeping's.
func (s *Server) hour(ctx context.Context) {
	if err := s.st.Refresh(ctx); err != nil {
		slog.Warn("catalogs could not be fetched", "reason", roundReason(ctx, err), "error", err)
	}
}

// roundReason is what a round puts in its log line instead of the error
// itself, and it is the whole of what a round can say: it answers nobody, so
// there is no status and no Retry-After to carry the difference the way
// httpapi.FailCoded carries it on a request path.
//
// It is asked of the CONTEXT as well as the error, and that is the one thing
// a round can do better than a handler. Point 49 had to teach apps/server-db
// to hand its deadlines back by cause, because database/sql gives the bare
// context.DeadlineExceeded and no line of ours is passed on the way out --
// so a handler can only ask the error it was given. A round holds the context
// it set itself, so it can ask the cause at the source and is right even for
// a store that does not translate.
//
// The last arm is "other" and not "db-unreachable", which looks like a
// detail and is the whole honesty of the line: the most common error of this
// round is state.ErrNoTrust, "no trust list yet", which is the normal state
// of an installation whose setup is still open and says nothing about any
// database. Calling that one unreachable would put a fault in the log where
// there is none -- the same kind of wrong word this change is here to remove,
// written by the fix instead of by the bug.
func roundReason(ctx context.Context, err error) string {
	switch {
	case err == nil:
		return "none"
	case httpapi.IsBusy(err), dbwait.Busy(context.Cause(ctx)):
		// httpapi.IsBusy: the same three names of a held lock a request path
		// answers E_BUSY for (P9), so a round and a request agree.
		return "db-busy"
	case errors.Is(err, context.Canceled):
		// The server is stopping; nothing is wrong with the database.
		return "stopping"
	}
	return "other"
}

// rollouts is the beat of the update rounds, on a goroutine of its own beside
// the two housekeeping rounds.
//
// DECISION on "who calls Rollout how often" (the question task 23 left open):
// once an hour, from here and from nowhere else, and never from a channel of
// the shell. Hourly because a round can only act on what the catalog round
// fetched, and because the controllers decide themselves whether they install
// -- a faster beat would ask the same nodes the same question sooner without
// any answer changing. The first beat is an hour after the start and not at
// the start: an installation that comes up must not begin replacing its own
// parts before anybody has looked at it.
//
// DECISION on its OWN goroutine, and not inside Server.rounds: a round waits
// updates.InstallWait (15 minutes) per node for that node to report itself up,
// so a rollout over four nodes may be busy for an hour. Inside rounds that
// hour would drop every minute tick with it -- expired sessions would stay
// logged in and the trust list would not be read afresh, which are the two
// things housekeeping is for. The reason task 24 gave for one round at a time
// was that two of them write the same catalog rows; a rollout writes none, so
// it only has to be alone with itself.
//
// And it is alone with itself WITHOUT a lock, which is the one thing worth
// saying here. This loop is the only caller, and it calls synchronously, so a
// tick cannot arrive in a round: time.Ticker keeps one place and drops what
// does not fit, so a round that outlives ten ticks is followed by ONE and not
// by ten. A TryLock stood here and is gone again -- a mutant that replaced it
// with a plain Lock killed no case, and it could not: nothing could ever find
// the lock taken. A bolt that holds nothing is worse than none.
// TestTheBeatOfTheRolloutTurns measures the property instead, against the
// mutant that does start a goroutine per tick.
//
// drive is handed in rather than read off the server, so a case can measure
// the beat and the handling of ErrNotDriving without a release, a store and a
// controller behind them. serve passes s.up.Rollout and nothing else ever
// does.
func (s *Server) rollouts(ctx context.Context, drive func(context.Context) error) {
	tick := time.NewTicker(Hour)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.rollout(ctx, drive)
		}
	}
}

// rollout drives one update round.
//
// updates.ErrNotDriving is NOT a failure and is not logged as one: it says
// another API holds the rollout lock, which is the normal case of an
// installation with two API servers, and its own comment asks for exactly
// this. A context that ended is not one either -- that is a server stopping.
func (s *Server) rollout(ctx context.Context, drive func(context.Context) error) {
	// Per ROUND and not around the loop, for the reason Server.once gives: a
	// rollout that broke off must not take the beat with it, or an
	// installation would stop updating itself and say nothing. The next hour
	// asks the same nodes again, which is what a rollout is built to survive.
	defer func() { _ = guard.Hit(recover(), "server.rollout", 0) }()
	err := drive(ctx)
	switch {
	case err == nil, errors.Is(err, updates.ErrNotDriving), errors.Is(err, ctx.Err()):
	default:
		slog.Warn("the update round stopped", "error", err)
	}
}

// hello is what a controller gets the moment its tunnel is up: the versions of
// the trust list it is missing and the licence of every paid app it runs -
// that controller's apps only, so the nodes that are away cost no log line.
// Nothing in here may fail the hello -- a controller that cannot be reached
// gets both again at its next one.
//
// The licences get no deadline over all of them (P356-1): one after the other,
// a node that answers gets every one however long that takes, and a node that
// is silent costs one call's deadline, after which PushLicenses stops and
// counts what it left unsent into the one line below. ctx is the tunnel's own
// and ends with it, so a tunnel that closes or is replaced ends the pass too.
func (s *Server) hello(ctx context.Context, t *controllers.Tunnel) {
	s.pushTrust(ctx, t)
	if err := s.licences(ctx, t.Node, s.pushLicense); err != nil {
		slog.Warn("licences could not be pushed", "node", t.Node, "error", err)
	}
}

// notice carries a controller's notice to the open shells it is for, and
// writes a line where none could take it.
//
// The line is the half this seam was missing: a notice that reaches no shell
// is exactly the case an administrator has to hear about ("my service has
// died" while nobody is logged in), and until now nothing anywhere said that
// one had come. It goes to the operator log and not to audit.Log on purpose:
// a controller decides how often it sends, and a row per notice would let it
// write the log of an installation full -- the same reason OnReport keeps no
// row (above).
//
// The text of the notice is NOT in the line. It is text from another machine,
// and what this line has to say is that one came and found nobody; the text
// itself is the shell's business, and a controller that put a secret in it must
// not get it written down here.
//
// Who sees it is decided (07.12.2026): a notice that names an app goes to the
// shells of admins alone, one without an app to every open shell
// (browser.Registry.NotifyAll). A notice of an app tells that the app exists,
// and a user without a right to it is told that nowhere else. The test is the
// admin role in the session's own trust list and not the right to the one app,
// because the rights are rows of the database and this runs in the tunnel's
// reader. So a notice of an app that finds no admin logged in leaves the line
// below, as one that finds nobody at all does.
//
// It runs IN LINE in the tunnel's single reader (controllers.Server.control),
// like OnReport, so it has to be short: one pass over the open sessions, each
// a write on a link that is already there, and nothing that waits for a
// network of its own.
func (s *Server) notice(ctx context.Context, t *controllers.Tunnel, n core.Notice) {
	if s.sessions.NotifyAll(ctx, n) == 0 {
		slog.Warn("notice of a controller reached no shell",
			"node", t.Node, "level", n.Level, "app", n.App)
	}
}

// pushTrust sends one controller the versions of the trust list it is missing.
func (s *Server) pushTrust(ctx context.Context, t *controllers.Tunnel) {
	v, err := s.State.Trust(ctx)
	if err != nil {
		return
	}
	chain, err := s.State.Chain(ctx, v, t.Hello().TrustSeq+1)
	if err != nil || len(chain.Versions) == 0 {
		return
	}
	body, err := json.Marshal(chain)
	if err != nil {
		return
	}
	_, _ = s.relay.CallController(ctx, t, core.AppUsers, core.ServiceController,
		core.ActTrust, nil, body)
}

// pushLicense is the sender appstore.PushLicenses takes: one envelope to the
// controller that runs the app. It is the first caller that function has ever
// had -- task 21 built it, task 22 left it without one on purpose.
//
// Its call ends with ctx (the pass ended) or with its own relay.CallTimeout.
// Only the second is silence, the one error that stops a pass whose ctx still
// lives (context.DeadlineExceeded), and silence is this API's own clock that
// ran out -- never a code the controller sent: one that answers E_TIMEOUT
// fast refused this licence, and the next one is tried (P356-1).
func (s *Server) pushLicense(ctx context.Context, node, app string, env sign.Envelope) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	body, err := json.Marshal(env)
	if err != nil {
		return err
	}
	params, err := json.Marshal(core.AppParams{App: app})
	if err != nil {
		return err
	}
	cctx, cancel := context.WithTimeout(ctx, relay.CallTimeout)
	defer cancel()
	out, code, err := s.licenceCall(cctx, node, params, body)
	if err != nil {
		return err
	}
	answer := licenceAnswer(app, out, code)
	switch {
	case answer == nil:
		return nil
	case ctx.Err() != nil:
		return fmt.Errorf("server: the licence of %s did not reach %s: %w", app, node, ctx.Err())
	case errors.Is(cctx.Err(), context.DeadlineExceeded):
		return fmt.Errorf("server: %s gave no answer to the licence of %s within %v: %w",
			node, app, relay.CallTimeout, context.DeadlineExceeded)
	}
	return answer
}

// callLicence is licenceCall: the one call that hands a licence to node's
// controller. Its error is only ever what this API knows of the tunnel -- none
// in the registry (errNoTunnel), or the tunnel of this call hung up while it
// ran (errTunnelEnded, controllers.Tunnel.Gone). Whatever the controller
// sends, E_UNREACHABLE included, comes back as a code and never as gone.
func (s *Server) callLicence(ctx context.Context, node string, params, body json.RawMessage) ([]byte, wire.Code, error) {
	t, ok := s.tunnels.Get(node)
	if !ok || t == nil {
		return nil, "", errNoTunnel
	}
	// cd.store/controller/license is one of core.WithoutUser: it carries no
	// user, so CallController and not CallAs.
	out, code := s.relay.CallController(ctx, t, core.AppStore, core.ServiceController,
		core.ActLicense, params, body)
	if code != "" && t.Gone() {
		return nil, code, errTunnelEnded
	}
	return out, code, nil
}

// licenceAnswer reads what a controller answered to a licence for app: a
// refusal, an answer that does not parse, or one for another app is an error.
// The state in it is the controller's to act on; an expired one here is the
// newest licence this API holds, so there is nothing to send instead.
func licenceAnswer(app string, out []byte, code wire.Code) error {
	if code != "" {
		return fmt.Errorf("server: the controller refused the licence: %s", code)
	}
	r, err := core.ParseLicenseResult(out)
	if err != nil {
		return err
	}
	if r.App != app {
		return errors.New("server: the controller answered for another app")
	}
	// After Keep the controller holds a licence, the one sent or an older
	// one, and answers its state (license.Keep): "none" says it holds nothing.
	if r.State == core.LicenseNone {
		return errors.New("server: the controller kept no licence")
	}
	return nil
}

// versions writes migration numbers as their files are named, 0003.
func versions(v []int64) string {
	out := make([]string, len(v))
	for i, n := range v {
		out[i] = fmt.Sprintf("%04d", n)
	}
	return strings.Join(out, ", ")
}
