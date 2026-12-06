package mariadb

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"

	"github.com/go-sql-driver/mysql"
)

// errNotReady is MariaDB's ER_UNKNOWN_COM_ERROR, which a Galera node outside
// the primary component sends for every statement it refuses ("WSREP has not
// yet prepared node for application use", sql_parse.cc; see probe).
const errNotReady = 1047

// fullConn is every interface the MariaDB driver's connection implements and
// database/sql asks for. The wrapper has to offer all of them, or database/sql
// would quietly take another path (no ResetSession, no NamedValueChecker).
type fullConn interface {
	driver.Conn
	driver.ConnBeginTx
	driver.ConnPrepareContext
	driver.ExecerContext
	driver.QueryerContext
	driver.Pinger
	driver.SessionResetter
	driver.Validator
	driver.NamedValueChecker
}

// fullStmt is the same for the driver's statements.
type fullStmt interface {
	driver.Stmt
	driver.StmtExecContext
	driver.StmtQueryContext
	driver.NamedValueChecker
}

// notReady marks a refusal of a node that lost the majority as a bad
// connection. The probe only sees a connection when it is made; one that
// waited in the pool while its node was cut off answers 1047 at its next
// statement. As driver.ErrBadConn, database/sql closes it and asks again on
// another connection, which goes through Connect and so through the probe.
// That retry is safe because a node outside the primary component cannot
// commit anything: the statement it refused left nothing behind. The driver's
// error stays in the chain, so errors.As still finds the *mysql.MySQLError.
func notReady(err error) error {
	var me *mysql.MySQLError
	if errors.As(err, &me) && me.Number == errNotReady {
		return fmt.Errorf("%w: %w", driver.ErrBadConn, err)
	}
	return err
}

// readyConn hands every statement's refusal through notReady. A transaction
// is not wrapped: database/sql never retries inside one, and the connection
// meets the check again at its next BeginTx, which a cut-off node refuses too
// (START TRANSACTION is no exempt command).
type readyConn struct{ fullConn }

// watch wraps conn if it is the driver's; a connection that is not (only the
// fakes of the tests) is handed out as it is.
func watch(conn driver.Conn) driver.Conn {
	if c, ok := conn.(fullConn); ok {
		return readyConn{c}
	}
	return conn
}

func (c readyConn) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	r, err := c.fullConn.ExecContext(ctx, q, args)
	return r, notReady(err)
}

func (c readyConn) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	r, err := c.fullConn.QueryContext(ctx, q, args)
	return r, notReady(err)
}

func (c readyConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	tx, err := c.fullConn.BeginTx(ctx, opts)
	return tx, notReady(err)
}

// PrepareContext wraps the statement, because InterpolateParams is off: every
// statement with values runs as a prepared one, and a cut-off node prepares
// it and refuses only the execution.
func (c readyConn) PrepareContext(ctx context.Context, q string) (driver.Stmt, error) {
	st, err := c.fullConn.PrepareContext(ctx, q)
	if err != nil {
		return nil, notReady(err)
	}
	if s, ok := st.(fullStmt); ok {
		return readyStmt{s}, nil
	}
	return st, nil
}

type readyStmt struct{ fullStmt }

func (s readyStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	r, err := s.fullStmt.ExecContext(ctx, args)
	return r, notReady(err)
}

func (s readyStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	r, err := s.fullStmt.QueryContext(ctx, args)
	return r, notReady(err)
}
