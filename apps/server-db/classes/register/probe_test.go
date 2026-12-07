package register

import (
	"context"
	"testing"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/dbopen"
	"github.com/sorglos-it/cirrodesk/shared/config"
)

// SQLite has no nodes to watch, and the probe must not try to dial its path
// as a MariaDB node; init registers the probe the API's minute round asks.
func TestTheProbeLeavesSQLiteAlone(t *testing.T) {
	cfg := config.DB{Driver: config.DriverSQLite, Path: "/var/lib/cd/cd.db", Nodes: []string{"db-1.cd.test:3306"}}
	if got := dbopen.ProbeNodes(context.Background(), cfg); got != nil {
		t.Fatalf("SQLite gave rows: %+v", got)
	}
}
