// The three core actions that take an app back: cd.store/controller/
// deactivate, uninstall and delete-data (install/remove.go carries them out),
// and the list of open app channels a removal ends.
package serve

import (
	"context"
	"errors"
	"sync"

	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/access"
	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/install"
	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/link"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/trust"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

var (
	deactivateKey = name{core.AppStore, core.ServiceController, core.ActDeactivate}
	uninstallKey  = name{core.AppStore, core.ServiceController, core.ActUninstall}
	deleteDataKey = name{core.AppStore, core.ServiceController, core.ActDeleteData}
)

// Remover is what carries out the removals on this server (install.Manager,
// built per channel in node like Installer). The list is the one the channel
// was decided on, for the reason written at Installer; hangup ends every open
// channel to an app, and the removal calls it once the row says the app is
// inactive.
type Remover interface {
	Deactivate(ctx context.Context, list *trust.List, d access.Decision, hangup func(app string)) ([]byte, error)
	Uninstall(ctx context.Context, list *trust.List, d access.Decision, hangup func(app string)) ([]byte, error)
	DeleteData(ctx context.Context, list *trust.List, d access.Decision, hangup func(app string)) ([]byte, error)
}

// removal is the action of one of the three: what it calls on the Remover.
func (s *Server) removal(call func(Remover, context.Context, *trust.List, access.Decision,
	func(string)) ([]byte, error)) action {
	return func(ctx context.Context, list *trust.List, d access.Decision, _ []byte) (any, *wire.Close) {
		if s.d.Remover == nil {
			return nil, refuse(wire.CodeInternal)
		}
		if _, err := call(s.d.Remover, ctx, list, d, s.hangup); err != nil {
			return nil, removeCode(err)
		}
		return emptyResult{}, nil
	}
}

// uninstall is the one removal that answers something: the size the app
// keeps (core.UninstallResult), which only the API reads. The Remover hands it
// as JSON and it is read back with the contract's parser, because
// core.EncodeResult would write raw bytes as base64. What does not read is
// not measured: the uninstall itself came off.
func (s *Server) uninstall(ctx context.Context, list *trust.List, d access.Decision, _ []byte) (any, *wire.Close) {
	if s.d.Remover == nil {
		return nil, refuse(wire.CodeInternal)
	}
	res, err := s.d.Remover.Uninstall(ctx, list, d, s.hangup)
	if err != nil {
		return nil, removeCode(err)
	}
	r, err := core.ParseUninstallResult(res)
	if err != nil {
		return core.UninstallResult{}, nil
	}
	return r, nil
}

// removeCode is the CLOSE of a removal that did not come off.
func removeCode(err error) *wire.Close {
	switch {
	case errors.Is(err, install.ErrBusy):
		// Over when whoever holds the app is done: E_BUSY, as for activate
		// (U48), and to every peer (P8, decision of 06.12.2026).
		return refuse(wire.CodeBusy)
	case errors.Is(err, install.ErrNotFound):
		return refuse(wire.CodeNotFound)
	case errors.Is(err, install.ErrForbidden):
		return refuse(wire.CodeForbidden)
	case errors.Is(err, install.ErrVerify):
		return refuse(wire.CodeVerify)
	default:
		return refuse(wire.CodeInternal)
	}
}

// openApps are the app channels running on this server, per app, so that a
// removal can end them (Server.hangup).
type openApps struct {
	mu sync.Mutex
	by map[string]map[*link.Channel]struct{}
}

// join enters a channel; the function it answers takes it out again.
func (o *openApps) join(app string, ch *link.Channel) func() {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.by == nil {
		o.by = map[string]map[*link.Channel]struct{}{}
	}
	if o.by[app] == nil {
		o.by[app] = map[*link.Channel]struct{}{}
	}
	o.by[app][ch] = struct{}{}
	return func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		delete(o.by[app], ch)
		if len(o.by[app]) == 0 {
			delete(o.by, app)
		}
	}
}

// of is every channel open to app right now.
func (o *openApps) of(app string) []*link.Channel {
	o.mu.Lock()
	defer o.mu.Unlock()
	chs := make([]*link.Channel, 0, len(o.by[app]))
	for ch := range o.by[app] {
		chs = append(chs, ch)
	}
	return chs
}

// hangup ends every channel open to app with E_FORBIDDEN: the task that
// removes the app is what an admin signed, and a channel of it may not run
// on. The CLOSE ends the context link handed the channel, and with it the
// program of the service; the goroutine of the channel finds its own CLOSE
// taken (link.Channel.Close, first claim) and writes no second one.
//
// It leaves out a channel that passed access before the row said inactive and
// enters the list after this call. That one meets the row again under the
// guard before its container is asked about (Server.ensure), and the guard is
// what the removal holds while it calls this.
func (s *Server) hangup(app string) {
	s.closeAll(app, wire.CodeForbidden)
}

// EndUnlicensed ends every channel open to app with E_LICENSE: its licence ran
// out past its grace while the channel ran, and a licence round of node stops
// the container next (node.Licenses). The caller holds the guard of the app,
// so a channel that enters the list after this call meets the licence again in
// Server.ensure.
func (s *Server) EndUnlicensed(app string) {
	s.closeAll(app, wire.CodeLicense)
}

func (s *Server) closeAll(app string, code wire.Code) {
	for _, ch := range s.open.of(app) {
		ch.Close(wire.Error(code))
	}
}
