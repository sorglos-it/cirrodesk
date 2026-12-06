package login

import (
	"context"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"

	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/session"
)

// totpOpts are the parameters of RFC 6238 that authenticator apps expect.
// Skew 1 takes the period before and the one after this one as well, so a
// phone whose clock is half a minute off still gets in.
var totpOpts = totp.ValidateOpts{Period: session.TOTPPeriod, Skew: 1,
	Digits: otp.Digits(session.TOTPDigits), Algorithm: otp.AlgorithmSHA1}

// timeOf turns Unix seconds into the time TOTP counts its periods from.
func timeOf(now int64) time.Time { return time.Unix(now, 0).UTC() }

// BeginTOTP makes a new TOTP secret for the user of that login name and hands
// it back twice: in core.TOTPBegin, the answer of cd.desktop/totp-begin,
// where the user reads or scans it, and sealed with the key every API of the
// installation shares. The sealed one is the only form that belongs in
// dbapi.User.TOTP, and it is the only one checkTOTP reads -- so a dump of the
// database is no second factor. Nothing is written here: whoever calls this
// keeps the sealed secret until the user has confirmed it with a code.
//
// Kept where, and that is the warning: the sealed secret is bound to nothing.
// secrets.Box.Seal takes no associated data, so a sealed secret out of one
// user's row opens in another's and works there. It has to stay on the server
// between this answer and the code that confirms it -- handed to the client
// and taken back, it would let whoever ever saw one row's secret set it as
// anybody's second factor.
func (h *Handler) BeginTOTP(name string) (core.TOTPBegin, []byte, error) {
	key, err := totp.Generate(totp.GenerateOpts{
		Issuer: "CirroDesk", AccountName: name, Period: session.TOTPPeriod,
		Digits: otp.Digits(session.TOTPDigits), Algorithm: otp.AlgorithmSHA1,
	})
	if err != nil {
		return core.TOTPBegin{}, nil, err
	}
	sealed, err := h.S.Box.Seal([]byte(key.Secret()))
	if err != nil {
		return core.TOTPBegin{}, nil, err
	}
	return core.TOTPBegin{Secret: key.Secret(), URI: key.URL()}, sealed, nil
}

// checkTOTP reports whether code is a code of the sealed secret of user id for
// the time now -- this period or one either side (totpOpts) -- and spends the
// time step it belongs to: a step counts once per user (dbapi.OnceTOTP), so a
// code seen over a shoulder or on the wire is used up by its first use, at a
// login as at totp-confirm and totp-off.
//
// Everything else is false and nothing else: no secret, a code that is not six
// digits (session.ValidTOTP), a secret this API's key does not open, a step
// already spent. So a caller that asks where there is no second factor never
// lets anybody in, a damaged secret shuts the door instead of opening it, and a
// code used once more is answered like a wrong one, counted the same way. The
// error is the database's alone: then nothing is known about the code.
func (h *Handler) checkTOTP(ctx context.Context, id string, sealed []byte, code string, now int64) (bool, error) {
	if id == "" || len(sealed) == 0 || !session.ValidTOTP(code) {
		return false, nil
	}
	secret, err := h.S.Box.Open(sealed)
	if err != nil {
		return false, nil
	}
	step, ok := matchStep(string(secret), code, now, totpOpts)
	if !ok {
		return false, nil
	}
	// Until the end of the last period in which this step is still taken.
	err = h.S.DB.OnceCreate(ctx, dbapi.OnceTOTP, spentStep(id, step), "", (step+2)*session.TOTPPeriod)
	switch {
	case errors.Is(err, dbapi.ErrUsed):
		return false, nil
	case err != nil:
		return false, err
	}
	return true, nil
}

// matchStep returns the time step whose code is code, among the steps opts
// takes at now: this one and opts.Skew either side. It is what
// totp.ValidateCustom does inside, which answers only yes or no; the step is
// what has to be spent, and it is the one the code belongs to, not the one of
// now. Every step is computed and compared in constant time, so the answer
// takes as long whichever matched.
func matchStep(secret, code string, now int64, opts totp.ValidateOpts) (int64, bool) {
	cur := now / int64(opts.Period)
	var step int64
	found := false
	for s := cur - int64(opts.Skew); s <= cur+int64(opts.Skew); s++ {
		want, err := totp.GenerateCodeCustom(secret, timeOf(s*int64(opts.Period)), opts)
		if err == nil && subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 && !found {
			step, found = s, true
		}
	}
	return step, found
}

// spentStep is the value a spent step is kept under: the user ID and the step,
// 8 bytes big endian.
func spentStep(id string, step int64) []byte {
	return binary.BigEndian.AppendUint64([]byte(id), uint64(step))
}

// CheckTOTP is checkTOTP for the dispatcher of the core actions
// (cd.desktop/totp-confirm and totp-off). It is a wrapper and no second
// implementation on purpose: two places that judge a code would be two places
// that could judge it differently, and one of them would be the one that lets
// somebody in.
func (h *Handler) CheckTOTP(ctx context.Context, id string, sealed []byte, code string, now int64) (bool, error) {
	return h.checkTOTP(ctx, id, sealed, code, now)
}
