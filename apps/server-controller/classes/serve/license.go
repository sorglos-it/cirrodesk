package serve

import (
	"context"
	"errors"

	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/access"
	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/license"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/sign"
	"github.com/sorglos-it/cirrodesk/shared/store"
	"github.com/sorglos-it/cirrodesk/shared/trust"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// licenseKey is cd.store/controller/license.
var licenseKey = name{core.AppStore, core.ServiceController, core.ActLicense}

// license carries out cd.store/controller/license: the API hands on the
// newest licence it holds for an app this controller runs (server.pushLicense,
// at every hello), and license.Keep keeps it if it is newer than the one here.
// Without this, a renewed licence never arrived, and an app whose old one ran
// out went off although it was paid for.
//
// The channel carries no user (core.WithoutUser): the store's signature is
// what is trusted, never the API. That is why everything Keep judges by comes
// from this side - the trust list the channel was decided on, the
// installation that list names, and the store out of this controller's own
// row of the app, not out of the licence or the params.
func (s *Server) license(ctx context.Context, list *trust.List, d access.Decision,
	in []byte) (any, *wire.Close) {
	params, err := core.ParseParams(d.Action, d.Params())
	if err != nil {
		return nil, refuse(wire.CodeVerify)
	}
	p, ok := params.(*core.AppParams)
	if !ok {
		return nil, refuse(wire.CodeInternal)
	}
	env, err := sign.ParseEnvelope(in, store.MaxLicense)
	if err != nil {
		return nil, refuse(wire.CodeVerify)
	}
	// An app this controller does not run takes no licence: E_NOTFOUND, as
	// for every channel to it (access.Check). A deactivated app gets its
	// licence again with the transfer of the next activation.
	a, err := s.d.State.App(ctx, p.App)
	switch {
	case errors.Is(err, dbapi.ErrNotFound), err == nil && !a.Active:
		return nil, refuse(wire.CodeNotFound)
	case err != nil:
		return nil, refuse(wire.CodeInternal)
	}
	if list == nil {
		return nil, refuse(wire.CodeInternal)
	}
	before := s.allowed(ctx, a)
	res, err := license.Keep(ctx, s.d.State, list, list.Installation, a.ID, a.Store, env, s.now())
	switch {
	case errors.Is(err, license.ErrVerify):
		return nil, refuse(wire.CodeVerify)
	case err != nil:
		return nil, refuse(wire.CodeInternal)
	}
	// Only the turn from "may not" to "may" is told. The API hands on the
	// newest licence at every hello, so the same licence arrives again and
	// again; telling every one of them would start an app that already runs.
	// A "could not be read" before counts as "may not": telling once too
	// often costs a look under the guard, telling once too seldom leaves a
	// paid app off.
	if !before && s.d.Relicensed != nil && s.allowed(ctx, a) {
		s.d.Relicensed(a.ID)
	}
	return res, nil
}

// allowed is Deps.Licensed with "could not be read" and "not wired" as no.
func (s *Server) allowed(ctx context.Context, a dbapi.App) bool {
	if s.d.Licensed == nil {
		return false
	}
	ok, err := s.d.Licensed(ctx, a)
	return err == nil && ok
}
