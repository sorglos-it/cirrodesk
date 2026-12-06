package mariadb

import (
	"context"
	"database/sql/driver"
	"errors"
	"io"
	"log/slog"
	"strconv"
	"sync"

	"github.com/sorglos-it/cirrodesk/shared/config"
)

// statusQuery asks a node for the two numbers of its Galera state. SHOW runs
// on a node outside the primary component too (sql_parse.cc, see probe), so
// a cut-off node answers with its state instead of with 1047.
const statusQuery = "SHOW GLOBAL STATUS WHERE Variable_name IN ('wsrep_local_state', 'wsrep_cluster_size')"

// synced is wsrep_local_state 4: the node holds the whole data and serves.
// 1 joining, 2 donor or desynced (during an SST, say) and 3 joined are not
// ready, and neither is anything else.
const synced = 4

// NodeStatus is what one node said about itself. Up only while it is synced;
// Size is its wsrep_cluster_size, 0 when it did not answer.
type NodeStatus struct {
	Node string
	Up   bool
	Size int
}

// Status asks every node of cfg at the same time over a connection of its
// own: the driver's connector of that node, so TLS checked against the CA of
// the installation and the node's name, and the account of cfg. It never
// goes through the balancer, which would hand the question to whichever node
// answers.
//
// It is a real, authenticated connection and not a bare TCP connect on
// purpose: MariaDB counts a connection that ends before the handshake is
// through against the client host, and after max_connect_errors of them
// (100 by default) it refuses that host until FLUSH HOSTS - a probe every
// minute would lock the API out of its own database in under two hours. For
// the same reason each node gets connectDeadline, the bound the pool itself
// gives a connection, and nothing shorter: a deadline that cut a slow
// handshake short would be such an aborted connection.
func Status(ctx context.Context, cfg config.DB) []NodeStatus {
	out := make([]NodeStatus, len(cfg.Nodes))
	var wg sync.WaitGroup
	for i, node := range cfg.Nodes {
		out[i].Node = node
		wg.Add(1)
		go func() {
			defer wg.Done()
			nodeCtx, cancel := context.WithTimeout(ctx, connectDeadline)
			defer cancel()
			c, err := connector(cfg, node)
			if err == nil {
				var conn driver.Conn
				if conn, err = c.Connect(nodeCtx); err == nil {
					out[i].Up, out[i].Size, err = askStatus(nodeCtx, conn)
					_ = conn.Close()
				}
			}
			if err != nil {
				// The driver's text only in the debug log, as in Connect: it
				// may carry the user name.
				slog.Debug("mariadb: a node did not say its state", "node", i, "error", err)
			}
		}()
	}
	wg.Wait()
	return out
}

// askStatus runs statusQuery on conn and reads the two numbers. A row it does
// not know, or a number that does not read, leaves the node not up.
func askStatus(ctx context.Context, conn driver.Conn) (up bool, size int, err error) {
	q, ok := conn.(driver.QueryerContext)
	if !ok {
		return false, 0, errors.New("mariadb: the connection cannot ask for its state")
	}
	rows, err := q.QueryContext(ctx, statusQuery, nil)
	if err != nil {
		return false, 0, err
	}
	defer rows.Close()
	if len(rows.Columns()) != 2 {
		return false, 0, errors.New("mariadb: the state came in another shape")
	}
	row := make([]driver.Value, 2)
	for {
		if err := rows.Next(row); errors.Is(err, io.EOF) {
			return up, size, nil
		} else if err != nil {
			return false, 0, err
		}
		n, err := strconv.Atoi(text(row[1]))
		if err != nil {
			continue
		}
		switch text(row[0]) {
		case "wsrep_local_state":
			up = n == synced
		case "wsrep_cluster_size":
			size = n
		}
	}
}

// text is a column of the text protocol, which the driver hands out as bytes.
func text(v driver.Value) string {
	switch v := v.(type) {
	case []byte:
		return string(v)
	case string:
		return v
	}
	return ""
}
