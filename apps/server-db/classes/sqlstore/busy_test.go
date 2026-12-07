package sqlstore

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/ncruces/go-sqlite3"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
)

// failing is a database that answers every statement and every transaction
// with one error, so a chain of tries runs to its end without a real lock.
type failing struct{ err error }

func (f failing) Connect(context.Context) (driver.Conn, error) { return f, nil }
func (f failing) Driver() driver.Driver                        { return nil }
func (f failing) Prepare(string) (driver.Stmt, error)          { return nil, f.err }
func (f failing) Close() error                                 { return nil }
func (f failing) Begin() (driver.Tx, error)                    { return nil, f.err }
func (f failing) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	return nil, f.err
}
func (f failing) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return nil, f.err
}

// TestAConflictThatOutlastsItsTriesIsBusy holds P9 in the store: every error
// that Retry repeats becomes dbapi.ErrBusy once maxTries are spent, on the
// three roads (a transaction, one statement, a read), and the driver's error
// stays in the chain. The counter-cases: an error that is not repeated, and a
// connection that stayed gone, are not ErrBusy.
func TestAConflictThatOutlastsItsTriesIsBusy(t *testing.T) {
	b := dbapi.Blob{Kind: dbapi.BlobTrust, ID: "1", Seq: 1, Data: []byte("v1"), Updated: 1790000000}
	roads := map[string]func(dbapi.Store) error{
		"write": func(s dbapi.Store) error { return s.BlobPut(context.Background(), b) },
		"exec":  func(s dbapi.Store) error { return s.BlobDelete(context.Background(), b.Kind, b.ID) },
		"read": func(s dbapi.Store) error {
			_, err := s.BlobGet(context.Background(), b.Kind, b.ID)
			return err
		},
	}
	for _, c := range []struct {
		name string
		d    Dialect
		err  error
		busy bool
	}{
		{"SQLite busy", SQLite, sqlite3.BUSY, true},
		{"SQLite locked", SQLite, sqlite3.LOCKED, true},
		{"MariaDB lock wait timeout", MariaDB, &mysql.MySQLError{Number: errLockWait}, true},
		{"MariaDB deadlock or Galera conflict", MariaDB, &mysql.MySQLError{Number: errDeadlock}, true},
		{"MariaDB node not ready", MariaDB, &mysql.MySQLError{Number: errWsrepAborted}, true},
		{"MariaDB unknown table, not repeated", MariaDB, &mysql.MySQLError{Number: 1146}, false},
		{"SQLite constraint, not repeated", SQLite, sqlite3.CONSTRAINT_NOTNULL, false},
		{"MariaDB connection gone", MariaDB, mysql.ErrInvalidConn, false},
	} {
		for road, run := range roads {
			t.Run(c.name+"/"+road, func(t *testing.T) {
				t.Parallel()
				s := New(sql.OpenDB(failing{c.err}), c.d)
				t.Cleanup(func() { s.Close() })
				err := run(s)
				if !errors.Is(err, c.err) {
					t.Fatalf("the driver's error left the chain: %v", err)
				}
				if errors.Is(err, dbapi.ErrBusy) != c.busy {
					t.Fatalf("busy = %v, want %v: %v", !c.busy, c.busy, err)
				}
			})
		}
	}
}
