// Package dbopen opens the database the configuration names. The part
// apps/server-db implements dbapi for MariaDB and SQLite and registers its
// opener here, so the API itself holds no driver and no SQL. Without a
// registered opener the API refuses to start with a clear message instead of
// running half way.
package dbopen

import (
	"context"
	"errors"
	"sync"

	"github.com/sorglos-it/cirrodesk/shared/config"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
)

// Opener opens a store for cfg. owner names who opens it and goes into the
// migration lock cd_lock: on SQLite every Open migrates (apps/server-db
// classes/sqlite, Open), so the lock is what keeps two openers of one file
// apart, and owner is the only part of that row a human reads. It is an
// argument and not a value of apps/server-db because only the program knows
// its own node.
type Opener func(ctx context.Context, cfg config.DB, owner string) (dbapi.Store, error)

// Owner is the first part of what cd-api writes into cd_lock, and it is a
// DECISION of this file. It names the PROGRAM, as cd-controller does for
// itself: the one thing an admin wants from that row is which program is
// migrating, and "cd" would say nothing.
const Owner = "cd-api"

// OwnerOf is that name for one node. The form is Owner + "/" + node, one part
// shorter than the controller's "cd-controller/<name>[/<node>]", and the
// reason is in the contract rather than in taste: config.API has no Name
// field at all, and its Node is never empty -- (*API).Validate refuses a
// configuration without a node ID, so unlike a freshly paired controller an
// API always has this one name. A second part would have to be invented here,
// and an invented name in a lock is worse than a short one.
//
// It is NOT the database name or the file path: two APIs of one installation
// share the database, and whoever reads the lock wants to know which SERVER
// holds it.
func OwnerOf(node string) string { return Owner + "/" + node }

// ErrNoOpener reports that no part registered an opener.
var ErrNoOpener = errors.New("dbopen: no database implementation registered")

// ErrSchemaBehind reports that the database lacks migrations this program was
// built with; SchemaBehind carries which. An API on such a schema would fail
// every query on what is new with E_INTERNAL and say nothing, so it does not
// start: cd-api migrate plays them in, run on the server with the role db
// (apps/server-controller/classes/update, migrate.go), and the rollout does
// that before it touches any API.
var ErrSchemaBehind = errors.New("dbopen: the database schema is behind this program")

// MigrateHint is the command that plays the migrations in, as the journal
// line names it. main.go parses exactly this; TestTheSchemaHintIsTheRealCommand
// holds the two together.
const MigrateHint = "cd-api migrate -node <Knoten-ID>"

// SchemaBehind is ErrSchemaBehind with the numbers of the missing migrations.
type SchemaBehind struct{ Missing []int64 }

func (e *SchemaBehind) Error() string { return ErrSchemaBehind.Error() }

// Is lets errors.Is find ErrSchemaBehind in it.
func (e *SchemaBehind) Is(target error) bool { return target == ErrSchemaBehind }

var (
	mu     sync.Mutex
	opener Opener
)

// Register makes o the opener. main.go calls it once with the opener of
// apps/server-db.
func Register(o Opener) {
	mu.Lock()
	defer mu.Unlock()
	opener = o
}

// Open opens the database of cfg. owner travels on to the migration lock;
// OwnerOf makes it out of the node ID.
func Open(ctx context.Context, cfg config.DB, owner string) (dbapi.Store, error) {
	mu.Lock()
	o := opener
	mu.Unlock()
	if o == nil {
		return nil, ErrNoOpener
	}
	return o(ctx, cfg, owner)
}
