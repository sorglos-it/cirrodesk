package login

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"

	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/session"
)

func TestTOTP(t *testing.T) {
	h, fx := newFixture(t)
	begin, secret, err := h.BeginTOTP(fx.PasswordName)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if begin.Secret == "" || begin.URI == "" {
		t.Fatalf("begin %+v", begin)
	}
	code, err := totp.GenerateCode(begin.Secret, timeOf(testNow))
	if err != nil {
		t.Fatalf("code: %v", err)
	}
	if !session.ValidTOTP(code) {
		t.Fatalf("code %q is no TOTP", code)
	}
	if ok, err := h.checkTOTP(ctx, fx.PasswordUser, secret, "000000", testNow); ok || err != nil {
		t.Fatalf("a wrong code was taken: %v", err)
	}
	// A code of the period before last is too old: the skew is one period.
	if ok, err := h.checkTOTP(ctx, fx.PasswordUser, secret, code, testNow+3*session.TOTPPeriod); ok || err != nil {
		t.Fatalf("an old code was taken: %v", err)
	}
	if ok, err := h.checkTOTP(ctx, fx.PasswordUser, secret, code, testNow); !ok || err != nil {
		t.Fatalf("the right code was refused: %v", err)
	}
	// The secret lies sealed in the row: a database dump alone is not enough.
	if string(secret) == begin.Secret {
		t.Fatal("the TOTP secret is stored in the clear")
	}
}

// TestTOTPWithoutASecret holds checkTOTP to the one thing its callers rest on:
// a row that carries no secret has no TOTP, and no code makes it true. The
// caller in Finish asks only where a secret is there, so nothing today reaches
// this -- and the day one does, it must not be the way in.
func TestTOTPWithoutASecret(t *testing.T) {
	h, fx := newFixture(t)
	begin, _, err := h.BeginTOTP(fx.PasswordName)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	code, err := totp.GenerateCode(begin.Secret, timeOf(testNow))
	if err != nil {
		t.Fatalf("code: %v", err)
	}
	if ok, _ := h.checkTOTP(ctx, fx.PasswordUser, nil, code, testNow); ok {
		t.Fatal("a row without a secret took a code")
	}
	// Nor does a sealed value of another key open: the secret box of another
	// installation is not this one's.
	if ok, _ := h.checkTOTP(ctx, fx.PasswordUser, []byte("not sealed at all"), code, testNow); ok {
		t.Fatal("a damaged secret took a code")
	}
}

// TestBeginTOTPGivesAFreshSecret: two beginnings never hand out one secret,
// so a second user does not get the first one's.
func TestBeginTOTPGivesAFreshSecret(t *testing.T) {
	h, fx := newFixture(t)
	one, _, err := h.BeginTOTP(fx.PasswordName)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	two, _, err := h.BeginTOTP(fx.PasskeyName)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if one.Secret == two.Secret {
		t.Fatal("two users got the same TOTP secret")
	}
}

// totpVectors is shared/testdata/totp.json: RFC 6238, Appendix B, SHA1.
type totpVectors struct {
	Secret  string `json:"secret"`
	Period  uint   `json:"period"`
	Vectors []struct {
		Time  int64  `json:"time"`
		Step  int64  `json:"step"`
		Code8 string `json:"code8"`
		Code6 string `json:"code6"`
	} `json:"vectors"`
}

func readTOTPVectors(t *testing.T) totpVectors {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "shared", "testdata", "totp.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v totpVectors
	if err := json.Unmarshal(b, &v); err != nil || len(v.Vectors) != 6 || v.Period != session.TOTPPeriod {
		t.Fatalf("totp.json: %v, %d vectors", err, len(v.Vectors))
	}
	return v
}

// TestMatchStepKnowsTheVectorsOfRFC6238 runs the step loop that replaced
// totp.ValidateCustom against the RFC's own values: eight digits against the
// RFC, six against their last six. At the vector's time the code is this
// step's; thirty seconds later it is the step before, and that is the step
// matchStep names -- the one that has to be spent, not the one of now.
func TestMatchStepKnowsTheVectorsOfRFC6238(t *testing.T) {
	v := readTOTPVectors(t)
	for _, digits := range []otp.Digits{otp.DigitsEight, otp.DigitsSix} {
		opts := totpOpts
		opts.Digits = digits
		for _, c := range v.Vectors {
			code := c.Code6
			if digits == otp.DigitsEight {
				code = c.Code8
			}
			for _, at := range []struct {
				now  int64
				ok   bool
				step int64
			}{
				{c.Time, true, c.Step},
				{c.Time - session.TOTPPeriod, true, c.Step},   // the step after: one either side
				{c.Time + session.TOTPPeriod, true, c.Step},   // the step before: the code from t-30
				{c.Time + 2*session.TOTPPeriod, false, 0},     // too old
				{(c.Step - 2) * session.TOTPPeriod, false, 0}, // too early
			} {
				step, ok := matchStep(v.Secret, code, at.now, opts)
				if ok != at.ok || step != at.step {
					t.Errorf("%d digits, %s at %d: step %d %v, want %d %v", digits, code, at.now, step, ok, at.step, at.ok)
				}
			}
		}
	}
}

// TestACodeOfTheStepBeforeSpendsThatStep: a code from thirty seconds ago is
// taken, and what is spent is ITS step: the code of now still gets in once,
// the old one never again.
func TestACodeOfTheStepBeforeSpendsThatStep(t *testing.T) {
	h, fx := newFixture(t)
	v := readTOTPVectors(t)
	sealed, err := h.S.Box.Seal([]byte(v.Secret))
	if err != nil {
		t.Fatal(err)
	}
	c := v.Vectors[3]
	now := c.Time + session.TOTPPeriod
	if ok, err := h.checkTOTP(ctx, fx.PasswordUser, sealed, c.Code6, now); !ok || err != nil {
		t.Fatalf("the code of the step before was refused: %v", err)
	}
	if err := h.S.DB.OnceCreate(ctx, dbapi.OnceTOTP, spentStep(fx.PasswordUser, c.Step), "", 1); !errors.Is(err, dbapi.ErrUsed) {
		t.Fatalf("step -1 was not spent: %v", err)
	}
	if ok, _ := h.checkTOTP(ctx, fx.PasswordUser, sealed, c.Code6, now); ok {
		t.Fatal("the same code got in twice")
	}
	opts := totpOpts
	nowCode, err := totp.GenerateCodeCustom(v.Secret, timeOf(now), opts)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := h.checkTOTP(ctx, fx.PasswordUser, sealed, nowCode, now); !ok || err != nil {
		t.Fatalf("the code of now was refused after the one before: %v", err)
	}
	// Per user: the same code of another user is that user's own.
	if ok, err := h.checkTOTP(ctx, fx.PasskeyUser, sealed, c.Code6, now); !ok || err != nil {
		t.Fatalf("a step spent for one user was spent for another: %v", err)
	}
}

// TestASpentStepIsKeptUntilItsWindowEnds: the step is kept until the last
// period that still takes it is over, (step+2)*30, and not a second less.
func TestASpentStepIsKeptUntilItsWindowEnds(t *testing.T) {
	h, fx := newFixture(t)
	v := readTOTPVectors(t)
	sealed, err := h.S.Box.Seal([]byte(v.Secret))
	if err != nil {
		t.Fatal(err)
	}
	c := v.Vectors[3]
	if ok, err := h.checkTOTP(ctx, fx.PasswordUser, sealed, c.Code6, c.Time); !ok || err != nil {
		t.Fatalf("refused: %v", err)
	}
	end := (c.Step + 2) * session.TOTPPeriod
	if _, err := h.S.DB.OnceUse(ctx, dbapi.OnceTOTP, spentStep(fx.PasswordUser, c.Step), end-1); err != nil {
		t.Fatalf("the spent step is gone before its window ends: %v", err)
	}
	if _, err := h.S.DB.OnceUse(ctx, dbapi.OnceTOTP, spentStep(fx.PasswordUser, c.Step), end); !errors.Is(err, dbapi.ErrNotFound) {
		t.Fatalf("the spent step outlives its window: %v", err)
	}
}
