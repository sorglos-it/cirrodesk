package server

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/dbopen"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/trust"
)

// missingAfter is how many minute rounds in a row a node of the trust list
// may be away before the journal and the shell say so. One round is not
// enough: a controller that restarts, or an API that has just started, is
// away for a moment, and a line for that would be the noise that teaches
// people to stop reading the log.
const missingAfter = 2

// SettingSeen is the prefix of an API's heartbeat: ID SettingSeen + node ID,
// Updated the time of its last minute round by its own clock, which a reader
// only compares with the value it read before. Every API writes only its own
// row, so two APIs never write the same row of a Galera cluster at once.
const SettingSeen = "seen."

// beatFresh is how long an API's heartbeat may stand still before this API
// counts it as down: three minute rounds, so one beat lost to a busy database
// or two rounds that drift past each other is no loss.
const beatFresh = 3 * time.Minute

// absence answers A8a ("a part can drop out without anybody seeing it"): with
// the controller of svc-1 off, every app was gone and the installation still
// reported 40 good logins out of 40.
//
// A controller counts as up while it has a tunnel to this API: every
// controller keeps one to EVERY API (server-controller node/run.go), so each
// API can tell on its own which one is missing. An API counts as up while
// THIS API saw its heartbeat change within beatFresh, timed on this API's own
// monotonic clock. The writer's time is never compared with ours: the
// servers may be up to session.MaxSkew apart, and clock drift between the
// VMs of the installation has bitten before (#249). The value only has to
// change.
//
// It says a node once when it goes missing and once when it is back, never
// every minute. Server.minute writes it under Server.once; the shell reads it
// through Part from other goroutines, hence the lock.
type absence struct {
	mu     sync.Mutex
	rounds map[string]int
	// last is when the node was last seen up, Unix seconds by this API's
	// clock. A node never seen up since this API started gets the time of
	// the first round that watched it, so for it the value is a lower bound
	// and not the real moment.
	last map[string]int64
	// beat is what this API last heard of each API's heartbeat.
	beat map[string]heard
	// db is the set of database nodes the last checkDB looked at, short
	// whether that round found the cluster smaller than configured.
	db    map[string]bool
	short bool
}

// heard is a heartbeat value and when this API saw it change.
type heard struct {
	value int64
	at    time.Time
}

// up says whether a node is there in this round, and for an API when this API
// last saw its heartbeat change (0 if never). check calls it with a.mu held.
type upFunc func(n trust.Node) (bool, int64)

// check takes one minute round at time now over the trust list's nodes.
// self, this API, is never checked.
func (a *absence) check(nodes []trust.Node, self string, now int64, up upFunc) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.rounds == nil {
		a.rounds, a.last = map[string]int{}, map[string]int64{}
	}
	listed := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		if n.ID == self || (n.Kind != trust.NodeController && n.Kind != trust.NodeAPI) {
			continue
		}
		listed[n.ID] = true
		ok, seen := up(n)
		a.mark(n.ID, string(n.Kind), ok, seen, now)
	}
	// A node taken out of the trust list is not missing; it is gone on
	// purpose, and the next list that names it again starts from nothing.
	// The database nodes are not on the trust list; checkDB keeps them.
	for id := range a.last {
		if !listed[id] && !a.db[id] {
			delete(a.rounds, id)
			delete(a.last, id)
			delete(a.beat, id)
		}
	}
}

// mark counts one round for one node; a.mu is held.
func (a *absence) mark(id, kind string, ok bool, seen, now int64) {
	if ok {
		if a.rounds[id] >= missingAfter {
			slog.Info("node is back", "kind", kind, "node", id)
		}
		delete(a.rounds, id)
		a.last[id] = now
		return
	}
	switch {
	case seen > 0:
		a.last[id] = seen
	case a.last[id] == 0:
		a.last[id] = now
	}
	a.rounds[id]++
	if a.rounds[id] == missingAfter {
		slog.Warn("node is missing", "kind", kind, "node", id)
	}
}

// checkDB takes one minute round over the database nodes as the probe found
// them (dbopen.ProbeNodes), keyed by their host:port. Those never meet a
// trust list ID: wire.ValidName has no colon. A node left out of the probe,
// because cfg no longer names it or the driver has no nodes, is dropped like
// a node taken out of the trust list.
//
// It also says once when the cluster is smaller than cfg: a node that is up
// in a cluster of 2 out of 3 names the gap before the third node's own probe
// has failed twice, and it catches a node that answers but sits in a cluster
// of its own.
func (a *absence) checkDB(states []dbopen.NodeState, now int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.rounds == nil {
		a.rounds, a.last = map[string]int{}, map[string]int64{}
	}
	listed := make(map[string]bool, len(states))
	size := 0
	for _, st := range states {
		listed[st.Node] = true
		a.mark(st.Node, core.PartDB, st.Up, 0, now)
		if st.Up {
			size = max(size, st.Size)
		}
	}
	for id := range a.db {
		if !listed[id] {
			delete(a.rounds, id)
			delete(a.last, id)
		}
	}
	a.db = listed
	short := size > 0 && size < len(states)
	switch {
	case short && !a.short:
		slog.Warn("database cluster is smaller than configured", "size", size, "configured", len(states))
	case !short && a.short:
		slog.Info("database cluster is whole again", "size", size)
	}
	a.short = short
}

// Part answers for one node of the trust list: whether the last round found
// it, and since when it counts as missing (0 while it does not). A node no
// round has looked at yet is neither up nor missing.
func (a *absence) Part(node string) (up bool, since int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.rounds[node] >= missingAfter {
		return false, a.last[node]
	}
	_, seen := a.last[node]
	return seen && a.rounds[node] == 0, 0
}

// beats writes this API's heartbeat and reads every other API's, under the
// round's deadline; at is the round's time on this API's own clock. It
// returns the up function of the round: a controller is up while it has a
// tunnel here, an API while its heartbeat changed within beatFresh.
//
// The key carries a node ID of the verified trust list and nothing else:
// this API writes its own row only while the list holds it as an API, and
// reads rows only for the list's API nodes.
//
// A failed write is not this round's concern: the other APIs then see this
// one as missing, which is what it looks like from there. A failed read
// leaves what was heard before -- with the database away, the round's own log
// lines already say why.
func (a *absence) beats(ctx context.Context, db dbapi.Local, nodes []trust.Node, self string,
	at time.Time, tunnel func(string) bool) upFunc {
	for _, n := range nodes {
		if n.ID == self && n.Kind == trust.NodeAPI {
			_ = db.BlobPut(ctx, dbapi.Blob{Kind: dbapi.BlobSetting, ID: SettingSeen + self, Updated: at.Unix()})
		}
	}
	return func(n trust.Node) (bool, int64) {
		if n.Kind == trust.NodeController {
			return tunnel(n.ID), 0
		}
		// No lock here: check calls this while it holds a.mu.
		if a.beat == nil {
			a.beat = map[string]heard{}
		}
		h, known := a.beat[n.ID]
		if b, err := db.BlobGet(ctx, dbapi.BlobSetting, SettingSeen+n.ID); err == nil && (!known || b.Updated != h.value) {
			// The first look cannot tell a heartbeat that moves from one
			// that stopped; it counts as a change now, and beatFresh later
			// decides. That is the lower bound Part hands on.
			h, known = heard{value: b.Updated, at: at}, true
			a.beat[n.ID] = h
		}
		if !known {
			return false, 0
		}
		return at.Sub(h.at) <= beatFresh, h.at.Unix()
	}
}
