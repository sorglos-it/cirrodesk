package migrate

import (
	"context"
	"database/sql"
)

// Missing answers the built-in migrations the database has not finished, in
// order: a ledger row with done 0 is a migration that stopped half way and
// counts as missing. Rows for migrations this program does not know are not
// looked at -- a ledger ahead of the program is the way back to an older API
// after an update, and migrations only ever add (lint.go).
//
// It asks the ledger one version at a time with the read the runner uses
// itself (state), so it needs no statement of its own and no right beyond
// SELECT on cd_schema. An error is an error: a ledger that cannot be read
// says nothing about the schema, and the caller must not read it as "none
// missing".
func Missing(ctx context.Context, db *sql.DB) ([]int64, error) {
	files, err := List()
	if err != nil {
		return nil, err
	}
	var out []int64
	for _, f := range files {
		_, done, err := state(ctx, db, f.Version)
		if err != nil {
			return nil, err
		}
		if !done {
			out = append(out, f.Version)
		}
	}
	return out, nil
}
