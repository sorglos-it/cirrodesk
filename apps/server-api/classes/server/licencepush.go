package server

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/guard"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/relay"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
)

// licenceRoundWait bounds one round of pushing a node's licences after one was
// taken, the whole round and not each call: pushLicense ends its call with
// this deadline or its own relay.CallTimeout, whichever comes first, and
// PushLicenses stops at it (U36). It is relay.CallTimeout and not less, so
// the first call of a round gets all the time a call may take, and not more,
// because a node that let that one run out takes the next one no better.
const licenceRoundWait = relay.CallTimeout

// licencePush runs the pushes that a taken licence starts (A32), apart from
// the call that took it: the admin's answer never waits for a controller.
//
// At most one round runs per node. A licence taken while one runs only marks
// that one more round follows, and that round reads the licences afresh, so an
// older licence can never overtake a newer one. Nothing outlives the server:
// rounds run on the context serve hands to start, and close marks the end
// under the same lock as every wg.Add, so no round starts once Wait runs.
type licencePush struct {
	mu     sync.Mutex
	ctx    context.Context // serve's, nil before start
	closed bool
	// running holds the nodes a round runs for; true says one more follows.
	running map[string]bool
	wg      sync.WaitGroup
}

// start hands the pusher the context its rounds run on.
func (p *licencePush) start(ctx context.Context) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ctx = ctx
}

// close lets no round start any more and waits for the ones that run.
func (p *licencePush) close() {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	p.wg.Wait()
}

// kick starts a round for node, or marks one more if a round runs already.
func (p *licencePush) kick(node string, round func(ctx context.Context, node string)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.ctx == nil || p.ctx.Err() != nil {
		return
	}
	if _, ok := p.running[node]; ok {
		p.running[node] = true
		return
	}
	if p.running == nil {
		p.running = map[string]bool{}
	}
	p.running[node] = false
	p.wg.Add(1)
	go p.run(node, round)
}

// run does rounds for node until no more is marked.
func (p *licencePush) run(node string, round func(ctx context.Context, node string)) {
	defer p.wg.Done()
	for {
		func() {
			// A panic ends this round, not the node's pushes for good: the
			// mark below still clears.
			defer func() { _ = guard.Hit(recover(), "server.licencePush", 0) }()
			ctx, cancel := context.WithTimeout(p.ctx, licenceRoundWait)
			defer cancel()
			round(ctx, node)
		}()
		p.mu.Lock()
		again := p.running[node]
		if !again || p.ctx.Err() != nil {
			delete(p.running, node)
			p.mu.Unlock()
			return
		}
		p.running[node] = false
		p.mu.Unlock()
	}
}

// licenceTaken is coreapp.Deps.LicenseTaken: a licence for app was taken, so
// the controller that runs it gets it now and not at its next hello. Only the
// row is read here; the push itself never runs in the admin's call.
func (s *Server) licenceTaken(ctx context.Context, app string) {
	a, err := s.st.S.DB.AppGet(ctx, app)
	if errors.Is(err, dbapi.ErrNotFound) {
		// A licence may come before its app is installed: that app runs
		// nowhere yet, as a row without a node does, and is no warning.
		return
	}
	if err != nil {
		slog.Warn("the node of a taken licence could not be read", "app", app, "error", err)
		return
	}
	if !a.Active || a.Node == "" {
		return
	}
	s.push.kick(a.Node, s.licenceRound)
}

// licenceRound pushes node's licences once. A failure is a line and no more:
// the node's next hello brings them all the same.
func (s *Server) licenceRound(ctx context.Context, node string) {
	if err := s.licences(ctx, node, s.pushLicense); err != nil {
		slog.Warn("licences could not be pushed", "node", node, "error", err)
	}
}
