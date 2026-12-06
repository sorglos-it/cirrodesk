package once

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/dbapi/memstore"
	"github.com/sorglos-it/cirrodesk/shared/enc"
)

const now = int64(1790000000)

var ctx = context.Background()

// newCode makes a store with one live pairing code and gives back its hash.
// Every case makes its own: a count of one case must not carry into the next.
func newCode(t *testing.T) (dbapi.Store, []byte) {
	t.Helper()
	db := memstore.New()
	h := sha256.Sum256([]byte("a pairing secret"))
	if err := db.OnceCreate(ctx, dbapi.OncePair, h[:], "data", now+3600); err != nil {
		t.Fatalf("code: %v", err)
	}
	return db, h[:]
}

func TestTheThirdWrongMACLocksTheCode(t *testing.T) {
	// 3 is a decision (Frage 23, measurement M3), not a free constant: the
	// loop below follows Limit, so only this line notices a changed number.
	if Limit != 3 {
		t.Fatalf("Limit is %d, decided is 3", Limit)
	}
	db, hash := newCode(t)
	for i := 1; i < Limit; i++ {
		locked, err := Miss(ctx, db, dbapi.OncePair, dbapi.OncePairMiss, hash, now)
		if err != nil || locked {
			t.Fatalf("miss %d: locked %v, %v", i, locked, err)
		}
		// Below the limit the code is still there for the one who holds it.
		if _, err := db.OncePeek(ctx, dbapi.OncePair, hash, now); err != nil {
			t.Fatalf("after %d misses the code is gone: %v", i, err)
		}
	}
	locked, err := Miss(ctx, db, dbapi.OncePair, dbapi.OncePairMiss, hash, now)
	if err != nil || !locked {
		t.Fatalf("miss %d: locked %v, %v", Limit, locked, err)
	}
	if _, err := db.OncePeek(ctx, dbapi.OncePair, hash, now); !errors.Is(err, dbapi.ErrUsed) {
		t.Fatalf("after %d misses the code reads %v, want used", Limit, err)
	}
	// A miss after the lock writes no second line about it.
	if locked, err := Miss(ctx, db, dbapi.OncePair, dbapi.OncePairMiss, hash, now); err != nil || locked {
		t.Fatalf("a miss after the lock: locked %v, %v", locked, err)
	}
}

// TestMissesCountPerCode holds that the count belongs to one code: misses
// against one code take nothing away from another of the same kind.
func TestMissesCountPerCode(t *testing.T) {
	db, hash := newCode(t)
	other := sha256.Sum256([]byte("another pairing secret"))
	if err := db.OnceCreate(ctx, dbapi.OncePair, other[:], "data", now+3600); err != nil {
		t.Fatalf("code: %v", err)
	}
	for i := 0; i < Limit; i++ {
		if _, err := Miss(ctx, db, dbapi.OncePair, dbapi.OncePairMiss, hash, now); err != nil {
			t.Fatalf("miss: %v", err)
		}
	}
	if _, err := db.OncePeek(ctx, dbapi.OncePair, other[:], now); err != nil {
		t.Fatalf("the other code was locked with this one: %v", err)
	}
}

// TestRacingMissesLockOnce holds the count across racers, the shape of
// several APIs on one database: of many misses at once exactly Limit are
// counted, the code ends spent, and exactly one call says it locked it.
func TestRacingMissesLockOnce(t *testing.T) {
	db, hash := newCode(t)
	const racers = 16
	var wg sync.WaitGroup
	results := make(chan bool, racers)
	for range racers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			locked, err := Miss(ctx, db, dbapi.OncePair, dbapi.OncePairMiss, hash, now)
			if err != nil {
				t.Errorf("miss: %v", err)
			}
			results <- locked
		}()
	}
	wg.Wait()
	close(results)
	n := 0
	for locked := range results {
		if locked {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d calls say they locked the code, want 1", n)
	}
	if _, err := db.OncePeek(ctx, dbapi.OncePair, hash, now); !errors.Is(err, dbapi.ErrUsed) {
		t.Fatalf("the code reads %v after %d misses, want used", err, racers)
	}
}

// failUse is a store whose OnceUse fails once, as a database that did not
// take the write would.
type failUse struct {
	dbapi.Store
	failed bool
}

var errTestDown = errors.New("the database did not take the write")

func (f *failUse) OnceUse(ctx context.Context, kind string, value []byte, now int64) (string, error) {
	if !f.failed {
		f.failed = true
		return "", errTestDown
	}
	return f.Store.OnceUse(ctx, kind, value, now)
}

// TestALockThatFailedIsTakenAgain holds the arm for all rows standing and the
// code not spent: the next wrong MAC spends it. Without it a lock the
// database once refused would leave the code open to guessing for good.
func TestALockThatFailedIsTakenAgain(t *testing.T) {
	db, hash := newCode(t)
	f := &failUse{Store: db}
	for i := 1; i < Limit; i++ {
		if _, err := Miss(ctx, f, dbapi.OncePair, dbapi.OncePairMiss, hash, now); err != nil {
			t.Fatalf("miss %d: %v", i, err)
		}
	}
	if locked, err := Miss(ctx, f, dbapi.OncePair, dbapi.OncePairMiss, hash, now); !errors.Is(err, errTestDown) || locked {
		t.Fatalf("the failed lock: locked %v, %v", locked, err)
	}
	// The way to the arm is open: the code really is still there.
	if _, err := db.OncePeek(ctx, dbapi.OncePair, hash, now); err != nil {
		t.Fatalf("the code is gone although the lock failed: %v", err)
	}
	if locked, err := Miss(ctx, f, dbapi.OncePair, dbapi.OncePairMiss, hash, now); err != nil || !locked {
		t.Fatalf("the miss after a failed lock: locked %v, %v", locked, err)
	}
	if _, err := db.OncePeek(ctx, dbapi.OncePair, hash, now); !errors.Is(err, dbapi.ErrUsed) {
		t.Fatalf("the code reads %v, want used", err)
	}
}

// TestTheLockLineCarriesNoSecret holds the journal line: there is one, and
// neither the hash of the code nor anything else of it is in it.
func TestTheLockLineCarriesNoSecret(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	db, hash := newCode(t)
	for range Limit {
		if _, err := Miss(ctx, db, dbapi.OncePair, dbapi.OncePairMiss, hash, now); err != nil {
			t.Fatalf("miss: %v", err)
		}
	}
	got := buf.String()
	if strings.Count(got, "locked after wrong MACs") != 1 || !strings.Contains(got, "kind=pair") {
		t.Fatalf("the journal has no single line about the lock: %q", got)
	}
	for _, form := range []string{hex.EncodeToString(hash), enc.B64.EncodeToString(hash), "data"} {
		if strings.Contains(got, form) {
			t.Fatalf("the journal carries %q of the code: %q", form, got)
		}
	}
}
