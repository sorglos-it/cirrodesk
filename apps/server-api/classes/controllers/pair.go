package controllers

import (
	"context"
	"crypto/ecdh"
	"crypto/sha256"
	"net/http"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/audit"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/dbwait"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/httpapi"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/once"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/reason"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/secrets"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/enc"
	"github.com/sorglos-it/cirrodesk/shared/trust"
	"github.com/sorglos-it/cirrodesk/shared/tunnel"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// NewPairCode makes a pairing code for the ulh script of a new controller: it
// names this API, its TLS pin and the newest version of the trust list, so the
// shell can check the code against what it verified itself before it shows it.
//
// The secret travels in the code and nowhere else. What the database keeps is
// its SHA-256 as the one-time value, and the secret itself as that value's
// data, so the API can check a MAC against it exactly once.
func (srv *Server) NewPairCode(ctx context.Context) (tunnel.PairCode, int64, error) {
	v, err := srv.S.Trust(ctx)
	if err != nil {
		return tunnel.PairCode{}, 0, err
	}
	secret, err := secrets.Bytes(tunnel.SecretSize)
	if err != nil {
		return tunnel.PairCode{}, 0, err
	}
	pub, err := srv.noisePublic()
	if err != nil {
		return tunnel.PairCode{}, 0, err
	}
	expires := srv.S.Now() + tunnel.PairLifetime
	h := sha256.Sum256(secret)
	if err := srv.S.DB.OnceCreate(ctx, dbapi.OncePair, h[:], enc.B64.EncodeToString(secret), expires); err != nil {
		return tunnel.PairCode{}, 0, err
	}
	return tunnel.PairCode{
		URL: srv.S.Cfg.URL, Key: pub, TLS: enc.Bytes(srv.S.Pin), Secret: enc.Bytes(secret),
		Anchor: trust.Anchor{Seq: v.List.Seq, Hash: enc.Bytes(v.Hash)},
	}, expires, nil
}

// Pair answers POST tunnel.PathPair?secret=<base64url of the SHA-256 of the
// pairing secret>. The query names which one-time value to spend; the MAC
// proves that the sender holds the secret itself, which never travels back.
//
// The order is peek, check, spend, as in join.Accept (A13, Frage 23): the
// one-time value is read with OncePeek, the MAC is checked against it, and
// only a request that holds the secret spends it with OnceUse. Before, the
// value was spent FIRST, so whoever knew the hash in the query could burn
// every waiting pairing code with a wrong MAC. That order was chosen because
// the other one let anyone who saw a code guess at the MAC for as long as
// the code is good; the count closes that instead: once.Limit wrong MACs
// lock the code (once.Miss).
// OnceUse still decides alone which of two requests with the right secret
// wins.
//
// Every attempt that gets as far as reading the one-time value is written to
// the log, and that is new: measured on 24.10.2026 at the installation of six
// VMs, twenty refused pairings left the log at exactly 338 lines, before and
// after (docs/messungen-m1-m3.md, M3). The "no failed attempts" in that
// measurement was therefore nothing seen, not nothing happening. See
// audit.Log.Pairing for why the line hangs on a real code and not on the
// request arriving.
func (srv *Server) Pair(w http.ResponseWriter, r *http.Request) {
	body, ok := httpapi.Body(w, r)
	if !ok {
		return
	}
	// The deadline of a path somebody is waiting on, set HERE rather than on
	// the route because this path is one of the four that do not go over
	// httpapi.Routes.Mux (server.routes) -- so the deadline point 49 gave the
	// five session routes never reached it. Without one a store call below
	// waits busy_timeout times maxTries, 80,6 s measured (point 48), and then
	// answers the word for a database that is AWAY.
	//
	// After Body and not before it: Body may take httpapi.readLimit (15 s)
	// for a body that trickles in, and a deadline started before it would
	// spend itself on the reading and then call a slow controller's database
	// busy.
	ctx, cancel := dbwait.User(r.Context())
	defer cancel()
	req, err := tunnel.ParsePairRequest(body)
	if err != nil {
		httpapi.Fail(w, wire.CodeProtocol)
		return
	}
	hash, err := enc.B64.DecodeString(r.URL.Query().Get("secret"))
	if err != nil || len(hash) != sha256.Size {
		httpapi.Fail(w, wire.CodeProtocol)
		return
	}
	pub, err := srv.noisePublic()
	if err != nil {
		httpapi.Fail(w, wire.CodeInternal)
		return
	}
	data, err := srv.S.DB.OncePeek(ctx, dbapi.OncePair, hash, srv.S.Now())
	if err != nil {
		// Unknown, expired and already used are one answer: telling them apart
		// would say whether a hash was ever a secret of this installation.
		//
		// A database that did not come free is NOT one of those three, and
		// answering E_VERIFY for it told a controller that is pairing
		// correctly that its code was wrong -- measured, 403 while a second
		// program held the file, and an admin would have made a new code for
		// nothing. Busy here opens no oracle: the deadline runs out before
		// there is an answer about any row, alike for a hash that exists and
		// one that never did. TestPairSaysNothingAboutWhetherACodeExists holds
		// that with the store calls, the headers and the body, as
		// TestAcceptSaysNothingAboutWhetherACodeExists does in package join.
		//
		// Since P9 a store that spent its retries (dbapi.ErrBusy) is busy
		// here too, and that is no oracle either, for the reason login/start
		// gives at its nonce: busy is a state of the installation, not of the
		// row. OncePeek is a bare read -- a SELECT without FOR UPDATE, no row
		// lock taken -- so what holds it is a lock on the file (SQLite) or a
		// node that is not ready (MariaDB), alike for a hash that names a code
		// and one that does not. And no MAC is checked yet: whoever asks
		// learns nothing of a secret. The answer counts no miss either --
		// once.Miss stands behind the MAC, and this arm returns before it.
		// TestPairAnswersABusyPeekBusyAndCountsNoMiss holds both.
		if httpapi.IsBusy(err) {
			httpapi.FailCoded(w, wire.CodeBusy, err)
			return
		}
		httpapi.Fail(w, wire.CodeVerify)
		return
	}
	secret, err := enc.B64.DecodeString(data)
	if err != nil {
		// Our own row does not read: that is damage of ours, not a wrong
		// proof, and the two must not share one line. The answer outside
		// stays the same either way.
		srv.note(ctx, wire.CodeVerify, reason.Defect)
		httpapi.Fail(w, wire.CodeVerify)
		return
	}
	if req.Verify(secret, pub) != nil {
		// THE line Frage 23 is about: somebody who knew the hash of a real
		// code and not its secret. The code stays valid for the controller
		// that holds it, until once.Limit such misses lock it.
		srv.note(ctx, wire.CodeVerify, reason.PairProof)
		_, _ = once.Miss(ctx, srv.S.DB, dbapi.OncePair, dbapi.OncePairMiss, hash, srv.S.Now())
		httpapi.Fail(w, wire.CodeVerify)
		return
	}
	if _, err := srv.S.DB.OnceUse(ctx, dbapi.OncePair, hash, srv.S.Now()); err != nil {
		// THE busy arm for a controller that pairs correctly: OncePeek is a
		// read, and a read passes a second program's write lock (WAL), so the
		// first write is where a busy database really stops it. Only a request
		// that holds the secret gets here -- the MAC is checked above -- so the
		// answer tells nobody anything about a code he does not already hold.
		if httpapi.IsBusy(err) {
			httpapi.FailCoded(w, wire.CodeBusy, err)
			return
		}
		// Another request with the same secret, or the lock of once.Miss,
		// spent it between the peek and here, or it ran out in that moment.
		httpapi.Fail(w, wire.CodeVerify)
		return
	}
	if err := srv.S.DB.PendingPut(ctx, dbapi.Pending{Name: req.Name, Key: req.Noise,
		Since: srv.S.Now()}); err != nil {
		// The code is gone and nothing was kept, so the admin has to make a
		// new one. A line that said nothing here would send him looking for a
		// pairing that never arrived.
		srv.note(ctx, wire.CodeUnreachable, reason.DB)
		// FailCoded answers E_BUSY with Retry-After when the error says the
		// database was busy (P9), and E_UNREACHABLE when it was away.
		httpapi.FailCoded(w, wire.CodeUnreachable, err)
		return
	}
	srv.note(ctx, "", reason.None)
	httpapi.NoContent(w)
}

// note writes one line of the log about a pairing. A log that does not answer
// never costs the pairing: the attempt is the event, and whoever looks for a
// hole does not need the line to be written, only the event to be missing.
// Log is nil in no program -- package server sets it -- and a nil one is
// stepped over all the same, so a test that builds a Server by hand does not
// crash on a path it is not measuring.
func (srv *Server) note(ctx context.Context, code wire.Code, why reason.Reason) {
	if srv.Log == nil {
		return
	}
	_ = srv.Log.Pairing(ctx, audit.ActionPair, code, why)
}

// noisePublic returns this API's public Noise key, derived from the private
// half in the configuration so that nothing has to keep the two in step.
func (srv *Server) noisePublic() (enc.Bytes, error) {
	k, err := ecdh.X25519().NewPrivateKey(srv.S.Cfg.NoiseKey.Bytes())
	if err != nil {
		return nil, err
	}
	return enc.Bytes(k.PublicKey().Bytes()), nil
}
