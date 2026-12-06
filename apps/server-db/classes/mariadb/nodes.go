package mariadb

import (
	"context"
	"database/sql/driver"
	"errors"
	"log/slog"
	"sort"
	"sync"
	"time"
)

// failPause is how long a node that refused a connection goes to the back of
// the line. Short enough that a node which comes back is used again soon,
// long enough that a dead node does not slow every connection down.
const failPause = 30 * time.Second

// connectDeadline bounds ONE node's attempt, because silence is not an answer:
// Connect only gets to the next node once the first one has answered, and a
// node that accepts the connection and then says nothing never answers.
//
// Measured on 02.10.2026 with a node that accepts and stays mute, two healthy
// nodes behind it and context.Background(): the call came back after
// 1m0.004042s, and the healthy nodes had seen NOTHING in that minute.
// config.DB's dial timeout (5 s) does not cover this - it wraps the dialer
// only - and after the accept the driver waits out its ReadTimeout of 60 s.
//
// Ten seconds is chosen, not measured: the dial itself has five, and the TLS
// handshake, the authentication, the one SET and the probe behind it are a
// round trip each on a LAN. It has to stay well under the driver's 60 s, or
// it would change nothing. The price is that a caller without its own
// deadline waits up to ten seconds per node, so up to thirty with three mute
// nodes - still half of what one mute node cost before.
const connectDeadline = 10 * time.Second

// picker decides which node a new connection goes to: round robin, so the
// load spreads over the Galera nodes, with a node that just failed at the
// back. It never drops a node, because all of them may be unreachable for a
// moment and the next try has to find them again.
type picker struct {
	mu    sync.Mutex
	count int
	next  int
	bad   []time.Time // when each node last refused, zero while it is fine
}

// order returns the nodes to try, best first. Without a node it returns
// nothing: the caller then has an error to report, and the round robin below
// would divide by zero.
func (p *picker) order(now time.Time) []int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.count <= 0 {
		return nil
	}
	if p.bad == nil {
		p.bad = make([]time.Time, p.count)
	}
	list := make([]int, p.count)
	for i := range list {
		list[i] = (p.next + i) % p.count
	}
	p.next = (p.next + 1) % p.count
	// A stable sort keeps the round robin among the nodes that are fine.
	sort.SliceStable(list, func(a, b int) bool {
		return p.resting(list[a], now) != p.resting(list[b], now) && !p.resting(list[a], now)
	})
	return list
}

// resting reports whether a node is still in its pause after a failure.
func (p *picker) resting(i int, now time.Time) bool {
	return !p.bad[i].IsZero() && now.Sub(p.bad[i]) < failPause
}

// failed records that a node refused a connection.
func (p *picker) failed(i int, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.bad == nil {
		p.bad = make([]time.Time, p.count)
	}
	p.bad[i] = now
}

// works records that a node answered.
func (p *picker) works(i int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.bad != nil {
		p.bad[i] = time.Time{}
	}
}

// probe is what a node has to answer before a connection to it is handed out,
// and it is there for one kind of node: a Galera node cut off from the
// majority. Such a node authenticates and takes the SET of nodeConfig, and
// refuses every statement that touches data with 1047 (MariaDB 11.8,
// sql_parse.cc, the check in mysql_execute_command, read in the source: SET,
// SHOW and a SELECT without a table pass). Measured on db-1 on 25.10.2026
// (docs/ausfall-nachtrag.md): SELECT 1 answers, a SELECT from a table and an
// INSERT get 1047. Without the probe that node got its share of the new
// connections and failed each one at its first real statement. DO touches no
// table and needs no right, and the same check refuses it: SQLCOM_DO is none
// of the exempt commands, and with no table wsrep_tables_accessible_when_
// detached is false (branch 11.8, read on 06.12.2026; not measured on a
// cluster). The MariaDB documentation says the same more coarsely: "By
// default, when not synchronized with the group (wsrep_ready = OFF), a node
// rejects all queries other than SET and SHOW" (Galera Cluster System
// Variables, wsrep_dirty_reads). A ping would not do: COM_PING carries
// CF_SKIP_WSREP_CHECK and passes on such a node. DO would pass with
// wsrep_dirty_reads on, because it does not carry CF_CHANGES_DATA, and
// templates/galera.cnf keeps that off.
const probe = "DO 1"

// ready runs the probe on a new connection. A node that refuses it is treated
// like one that refused the connection, and the connection is closed: the
// driver keeps an unclosed one alive (connection.go, startWatcher), and the
// node would hold every refused probe of a partition until its wait_timeout.
func ready(ctx context.Context, conn driver.Conn) error {
	// Never true for the MariaDB driver; a connection that cannot be asked is
	// not handed out either.
	ex, ok := conn.(driver.ExecerContext)
	if !ok {
		_ = conn.Close()
		return errors.New("mariadb: the connection cannot run the probe")
	}
	if _, err := ex.ExecContext(ctx, probe, nil); err != nil {
		_ = conn.Close()
		return err
	}
	return nil
}

// balancer is the driver.Connector database/sql asks for a connection. It
// hands the request to the next node that answers and can serve, so an API
// keeps working while one node is down or cut off from the majority.
type balancer struct {
	nodes  []driver.Connector
	pick   *picker
	now    func() time.Time
	driver driver.Driver
}

func (b *balancer) Driver() driver.Driver { return b.driver }

func (b *balancer) Connect(ctx context.Context) (driver.Conn, error) {
	var last error
	for _, i := range b.pick.order(b.now()) {
		// The deadline is taken off again as soon as this node has answered.
		// The driver stops watching the context it was given before Connect
		// and ExecContext return (connection.go finish() hands the watcher its
		// finished channel), so cancelling here cannot reach back into a
		// connection that worked - and every case in cluster_test.go pings over
		// the connection it got, so this is measured and not only read.
		nodeCtx, cancel := context.WithTimeout(ctx, connectDeadline)
		conn, err := b.nodes[i].Connect(nodeCtx)
		if err == nil {
			err = ready(nodeCtx, conn)
		}
		cancel()
		if err == nil {
			b.pick.works(i)
			return watch(conn), nil
		}
		b.pick.failed(i, b.now())
		// The driver's own text goes to the debug log, once for every node
		// that refused, with the index of that node. It is kept out of the
		// error this function returns, because it may carry the user name and
		// the address: a caller logs what it gets, and the debug log is the
		// one place an operator turns on deliberately. What this line passes
		// is the driver's error and nothing else - no DSN is built or logged
		// here; what the driver puts into its own text is its business and
		// NOT measured on this machine.
		slog.Debug("mariadb: a node refused the connection", "node", i, "error", err)
		last = err
		if ctx.Err() != nil {
			break
		}
	}
	if last == nil {
		return nil, errors.New("mariadb: no node configured")
	}
	// This is what the caller gets, and it names neither address nor user:
	// the driver's text stayed in the debug log above. English, like the rest
	// of the code; a German sentence belongs where a person reads it.
	return nil, errors.New("mariadb: no database node can be reached")
}
