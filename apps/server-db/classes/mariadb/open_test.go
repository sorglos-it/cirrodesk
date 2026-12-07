package mariadb

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"slices"
	"testing"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/dbopen"
	"github.com/sorglos-it/cirrodesk/apps/server-db/classes/migrate"
)

// ledger is a database that holds nothing but cd_schema: done[v] is the done
// column of version v, a version not in it has no row. It answers every
// query as the ledger read (step, done for the version asked).
type ledger struct{ done map[int64]int64 }

func (l ledger) Connect(context.Context) (driver.Conn, error) { return l, nil }
func (l ledger) Driver() driver.Driver                        { return nil }
func (l ledger) QueryContext(_ context.Context, _ string, args []driver.NamedValue) (driver.Rows, error) {
	r := &ledgerRows{}
	if len(args) == 1 {
		if v, ok := args[0].Value.(int64); ok {
			if d, ok := l.done[v]; ok {
				r.rows = [][]driver.Value{{int64(1), d}}
			}
		}
	}
	return r, nil
}
func (ledger) Prepare(string) (driver.Stmt, error) { return nil, errors.ErrUnsupported }
func (ledger) Close() error                        { return nil }
func (ledger) Begin() (driver.Tx, error)           { return nil, errors.ErrUnsupported }

type ledgerRows struct{ rows [][]driver.Value }

func (*ledgerRows) Columns() []string { return []string{"step", "done"} }
func (*ledgerRows) Close() error      { return nil }
func (r *ledgerRows) Next(dest []driver.Value) error {
	if len(r.rows) == 0 {
		return io.EOF
	}
	copy(dest, r.rows[0])
	r.rows = r.rows[1:]
	return nil
}

// TestOpenRefusesASchemaBehindTheProgram: the API's open hands out a store
// only on a ledger that has every built-in migration finished; a ledger ahead
// is fine, and a missing or half-played version is a *dbopen.SchemaBehind
// that names it.
func TestOpenRefusesASchemaBehindTheProgram(t *testing.T) {
	files, err := migrate.List()
	if err != nil {
		t.Fatal(err)
	}
	all := map[int64]int64{}
	for _, f := range files {
		all[f.Version] = 1
	}
	last := files[len(files)-1].Version
	open := func(done map[int64]int64) (bool, []int64, error) {
		s, err := checked(context.Background(), sql.OpenDB(ledger{done}))
		var behind *dbopen.SchemaBehind
		if errors.As(err, &behind) {
			return s != nil, behind.Missing, err
		}
		return s != nil, nil, err
	}
	if got, _, err := open(all); !got || err != nil {
		t.Fatalf("every migration played: %v", err)
	}
	ahead := map[int64]int64{last + 1: 1}
	for v := range all {
		ahead[v] = 1
	}
	if got, _, err := open(ahead); !got || err != nil {
		t.Fatalf("ledger ahead: %v", err)
	}
	half := map[int64]int64{}
	for v := range all {
		half[v] = 1
	}
	half[last] = 0
	if got, missing, err := open(half); got || !slices.Equal(missing, []int64{last}) || !errors.Is(err, dbopen.ErrSchemaBehind) {
		t.Fatalf("half played: store %v, missing %v, err %v", got, missing, err)
	}
	delete(half, last)
	if got, missing, _ := open(half); got || !slices.Equal(missing, []int64{last}) {
		t.Fatalf("never played: store %v, missing %v", got, missing)
	}
}

// TestOpenRefusesALedgerItCannotRead: no node answers, so nothing is known
// about the schema - no store, and not the error of a schema behind either.
func TestOpenRefusesALedgerItCannotRead(t *testing.T) {
	ca := newAuthority(t, "cd-test-ca")
	dead := newFakeNode(t, ca, nodeHandshakeDies, "127.0.0.1", loopbackCert, nil)
	s, err := Open(context.Background(), cluster(ca, dead))
	if s != nil || err == nil || errors.Is(err, dbopen.ErrSchemaBehind) {
		t.Fatalf("unreadable ledger: store %v, err %v", s, err)
	}
}
