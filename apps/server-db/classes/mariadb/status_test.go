package mariadb

import (
	"context"
	"database/sql/driver"
	"errors"
	"io"
	"testing"
)

// statusConn answers statusQuery with rows of its own, the way the driver
// hands them out: names and numbers as bytes.
type statusConn struct {
	cols []string
	rows [][]driver.Value
	err  error
}

func (c *statusConn) QueryContext(_ context.Context, q string, _ []driver.NamedValue) (driver.Rows, error) {
	if q != statusQuery {
		return nil, errors.New("unexpected query " + q)
	}
	if c.err != nil {
		return nil, c.err
	}
	return &statusRows{cols: c.cols, rows: c.rows}, nil
}
func (*statusConn) Prepare(string) (driver.Stmt, error) { return nil, errors.ErrUnsupported }
func (*statusConn) Close() error                        { return nil }
func (*statusConn) Begin() (driver.Tx, error)           { return nil, errors.ErrUnsupported }

type statusRows struct {
	cols []string
	rows [][]driver.Value
}

func (r *statusRows) Columns() []string { return r.cols }
func (*statusRows) Close() error        { return nil }
func (r *statusRows) Next(dest []driver.Value) error {
	if len(r.rows) == 0 {
		return io.EOF
	}
	copy(dest, r.rows[0])
	r.rows = r.rows[1:]
	return nil
}

func row(name, value string) []driver.Value { return []driver.Value{[]byte(name), []byte(value)} }

var statusCols = []string{"Variable_name", "Value"}

func TestTheStateOfANodeIsReadFromItsStatus(t *testing.T) {
	for _, c := range []struct {
		name string
		conn *statusConn
		up   bool
		size int
		err  bool
	}{
		{"synced", &statusConn{cols: statusCols, rows: [][]driver.Value{row("wsrep_cluster_size", "3"), row("wsrep_local_state", "4")}}, true, 3, false},
		{"donor", &statusConn{cols: statusCols, rows: [][]driver.Value{row("wsrep_local_state", "2"), row("wsrep_cluster_size", "3")}}, false, 3, false},
		{"joining", &statusConn{cols: statusCols, rows: [][]driver.Value{row("wsrep_local_state", "1")}}, false, 0, false},
		// A server without Galera has neither variable: not up.
		{"no galera", &statusConn{cols: statusCols}, false, 0, false},
		{"not a number", &statusConn{cols: statusCols, rows: [][]driver.Value{row("wsrep_local_state", "four")}}, false, 0, false},
		{"strings", &statusConn{cols: statusCols, rows: [][]driver.Value{{"wsrep_local_state", "4"}}}, true, 0, false},
		{"other shape", &statusConn{cols: []string{"Value"}, rows: [][]driver.Value{{[]byte("4")}}}, false, 0, true},
		{"refused", &statusConn{err: errors.New("1047")}, false, 0, true},
	} {
		up, size, err := askStatus(context.Background(), c.conn)
		if up != c.up || size != c.size || (err != nil) != c.err {
			t.Errorf("%s: up %v size %d err %v, want %v %d err %v", c.name, up, size, err, c.up, c.size, c.err)
		}
	}
}

// Over the wire: each node gets a connection of its own with the account of
// cfg, is asked statusQuery and nothing else, and the connection is closed. A
// node that answers without the two rows (the fake node answers every query
// with a bare OK) is not up, and neither is one that drops the handshake.
func TestStatusAsksEveryNodeOverItsOwnConnection(t *testing.T) {
	ca := newAuthority(t, "cd-test-ca")
	good := newFakeNode(t, ca, nodeGood, "127.0.0.1", loopbackCert, nil)
	dead := newFakeNode(t, ca, nodeHandshakeDies, "127.0.0.1", loopbackCert, nil)
	got := Status(context.Background(), cluster(ca, good, dead))
	if len(got) != 2 || got[0].Node != good.addr || got[1].Node != dead.addr {
		t.Fatalf("rows %+v", got)
	}
	for _, st := range got {
		if st.Up || st.Size != 0 {
			t.Errorf("%s: %+v", st.Node, st)
		}
	}
	if _, auth := good.counts(); auth != 1 {
		t.Errorf("good node authenticated %d connections, want 1", auth)
	}
	if q := good.allQueries(); len(q) == 0 || q[len(q)-1] != statusQuery {
		t.Errorf("queries %q", q)
	}
}
