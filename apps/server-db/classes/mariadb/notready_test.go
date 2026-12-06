package mariadb

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

// cutConn is a pooled connection whose node can lose the majority while the
// connection waits: from then on every statement gets 1047, as the driver
// reports it. It implements fullConn, as the driver's connection does.
type cutConn struct {
	mu     sync.Mutex
	cut    bool
	closed bool
	seen   []string
}

func (c *cutConn) answer(q string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seen = append(c.seen, q)
	if c.cut {
		return &mysql.MySQLError{Number: errNotReady, Message: "WSREP has not yet prepared node for application use"}
	}
	return nil
}

// ExecContext and QueryContext skip a statement with values, as the driver
// does with InterpolateParams off: database/sql then prepares it.
func (c *cutConn) ExecContext(_ context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	if len(args) > 0 {
		return nil, driver.ErrSkip
	}
	if err := c.answer(q); err != nil {
		return nil, err
	}
	return driver.ResultNoRows, nil
}
func (c *cutConn) QueryContext(_ context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	if len(args) > 0 {
		return nil, driver.ErrSkip
	}
	return nil, c.answer(q)
}
func (c *cutConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return nil, c.answer("START TRANSACTION")
}

// PrepareContext passes, as on a cut-off node: the refusal comes at the
// execution (sql_parse.cc checks in mysql_execute_command).
func (c *cutConn) PrepareContext(_ context.Context, q string) (driver.Stmt, error) {
	return &cutStmt{c: c, q: q}, nil
}

// cutStmt is a prepared statement of a cutConn; it implements fullStmt.
type cutStmt struct {
	c *cutConn
	q string
}

func (s *cutStmt) ExecContext(context.Context, []driver.NamedValue) (driver.Result, error) {
	if err := s.c.answer(s.q); err != nil {
		return nil, err
	}
	return driver.ResultNoRows, nil
}
func (s *cutStmt) QueryContext(context.Context, []driver.NamedValue) (driver.Rows, error) {
	return nil, s.c.answer(s.q)
}
func (*cutStmt) Close() error                               { return nil }
func (*cutStmt) NumInput() int                              { return -1 }
func (*cutStmt) Exec([]driver.Value) (driver.Result, error) { return nil, errors.ErrUnsupported }
func (*cutStmt) Query([]driver.Value) (driver.Rows, error)  { return nil, errors.ErrUnsupported }
func (*cutStmt) CheckNamedValue(*driver.NamedValue) error   { return nil }
func (*cutConn) Prepare(string) (driver.Stmt, error)        { return nil, errors.ErrUnsupported }
func (*cutConn) Begin() (driver.Tx, error)                  { return nil, errors.ErrUnsupported }
func (*cutConn) Ping(context.Context) error                 { return nil }
func (*cutConn) ResetSession(context.Context) error         { return nil }
func (*cutConn) IsValid() bool                              { return true }
func (*cutConn) CheckNamedValue(*driver.NamedValue) error   { return nil }
func (c *cutConn) Close() error                             { c.mu.Lock(); c.closed = true; c.mu.Unlock(); return nil }
func (c *cutConn) setCut()                                  { c.mu.Lock(); c.cut = true; c.mu.Unlock() }
func (c *cutConn) state() (bool, []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed, append([]string(nil), c.seen...)
}

// cutNode hands out a new cutConn on every connect and keeps them all.
type cutNode struct {
	mu    sync.Mutex
	conns []*cutConn
}

func (n *cutNode) Connect(context.Context) (driver.Conn, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	c := &cutConn{}
	n.conns = append(n.conns, c)
	return c, nil
}
func (*cutNode) Driver() driver.Driver { return nil }

func (n *cutNode) all() []*cutConn {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]*cutConn(nil), n.conns...)
}

// TestAPooledConnectionOfACutOffNodeIsLeft: a connection that waited in the
// pool while its node lost the majority does not hand the caller its error.
// Its 1047 counts as a bad connection, database/sql closes it and takes a new
// one, which passes the probe, and the statement runs there.
//
// Both ways a statement reaches the driver: on its own, and with values as a
// prepared statement, which is how every statement of sqlstore with a value
// runs (InterpolateParams is off).
func TestAPooledConnectionOfACutOffNodeIsLeft(t *testing.T) {
	t.Run("plain", func(t *testing.T) { cutOffCase(t, "DO 3") })
	t.Run("prepared", func(t *testing.T) { cutOffCase(t, "DO ?", 3) })
}

func cutOffCase(t *testing.T, q string, args ...any) {
	node := &cutNode{}
	db := sql.OpenDB(&balancer{nodes: []driver.Connector{node}, pick: &picker{count: 1},
		now: time.Now})
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, "DO 2"); err != nil {
		t.Fatalf("first statement: %v", err)
	}
	if n := len(node.all()); n != 1 {
		t.Fatalf("%d connections after the first statement, want 1 in the pool", n)
	}
	pooled := node.all()[0]
	pooled.setCut()

	if _, err := db.ExecContext(ctx, q, args...); err != nil {
		t.Fatalf("the statement after the cut got %v, want it to run on a new connection", err)
	}
	if closed, seen := pooled.state(); !closed || seen[len(seen)-1] != q {
		t.Errorf("the cut-off connection: closed %v, saw %q; want closed after it refused %q", closed, seen, q)
	}
	conns := node.all()
	if len(conns) != 2 {
		t.Fatalf("%d connections, want a second one", len(conns))
	}
	if _, seen := conns[1].state(); len(seen) != 2 || seen[0] != probe || seen[1] != q {
		t.Errorf("the new connection saw %q, want the probe and then %q", seen, q)
	}
}

// TestNotReadyKeepsTheDriversError: only 1047 becomes a bad connection, and
// the driver's error stays findable behind it.
func TestNotReadyKeepsTheDriversError(t *testing.T) {
	cut := notReady(&mysql.MySQLError{Number: errNotReady})
	var me *mysql.MySQLError
	if !errors.Is(cut, driver.ErrBadConn) || !errors.As(cut, &me) || me.Number != errNotReady {
		t.Errorf("1047 became %v, want driver.ErrBadConn with the MySQLError behind it", cut)
	}
	// 1213 is a deadlock, which sqlstore retries itself: the node answered
	// and is part of the cluster, so it must not become a bad connection.
	for _, err := range []error{nil, &mysql.MySQLError{Number: 1213}, errors.New("other")} {
		if got := notReady(err); got != err {
			t.Errorf("notReady(%v) = %v, want it unchanged", err, got)
		}
	}
}

// TestTheDriversConnectionIsWatched: watch hands out a connection that is not
// a fullConn as it is, so if the driver ever dropped one of those interfaces,
// the 1047 handling would be gone without a word. This holds it against the
// real driver over a fake node.
func TestTheDriversConnectionIsWatched(t *testing.T) {
	ca := newAuthority(t, "cd-test-ca")
	n := newFakeNode(t, ca, nodeGood, "127.0.0.1", loopbackCert, nil)
	c, err := connector(cluster(ca, n), n.addr)
	if err != nil {
		t.Fatalf("connector: %v", err)
	}
	bal := &balancer{nodes: []driver.Connector{c}, pick: &picker{count: 1}, now: time.Now}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := bal.Connect(ctx)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer conn.Close()
	if _, ok := conn.(readyConn); !ok {
		t.Errorf("the driver's connection came out as %T, not wrapped", conn)
	}
}
