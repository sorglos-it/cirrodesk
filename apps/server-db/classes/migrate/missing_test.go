package migrate

import (
	"slices"
	"testing"

	"github.com/sorglos-it/cirrodesk/apps/server-db/classes/sqlstore"
)

// TestMissingReadsTheLedger holds the start check of the API (mariadb.Open)
// on the ledger itself: a version without a row and a version stopped half
// way are missing, a ledger ahead of the program is not, and a ledger that
// cannot be read is an error and never "nothing missing".
func TestMissingReadsTheLedger(t *testing.T) {
	files, err := List()
	if err != nil {
		t.Fatal(err)
	}
	last := files[len(files)-1].Version
	db := openFile(t)
	if _, err := db.ExecContext(ctx, "SELECT 1"); err != nil {
		t.Fatal(err)
	}
	if _, err := Missing(ctx, db); err == nil {
		t.Fatal("a database without cd_schema answered without an error")
	}
	if _, err := Apply(ctx, db, sqlstore.SQLite, "test", 1790000000); err != nil {
		t.Fatal(err)
	}
	check := func(name string, want []int64) {
		t.Helper()
		got, err := Missing(ctx, db)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("%s: got %v, %v; want %v", name, got, err, want)
		}
	}
	check("all played", nil)
	// Ahead: a later API played one more and the program went back.
	if _, err := db.ExecContext(ctx, insertState, last+1, int64(1), int64(1), int64(1790000000)); err != nil {
		t.Fatal(err)
	}
	check("ledger ahead", nil)
	if _, err := db.ExecContext(ctx, "UPDATE cd_schema SET done = 0 WHERE version = ?", last); err != nil {
		t.Fatal(err)
	}
	check("stopped half way", []int64{last})
	if _, err := db.ExecContext(ctx, "DELETE FROM cd_schema WHERE version = ?", last); err != nil {
		t.Fatal(err)
	}
	check("never played", []int64{last})
}
