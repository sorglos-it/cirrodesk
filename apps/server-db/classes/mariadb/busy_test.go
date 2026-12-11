package mariadb

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/sorglos-it/cirrodesk/apps/server-db/classes/migrate"
	"github.com/sorglos-it/cirrodesk/apps/server-db/classes/sqlstore"
	"github.com/sorglos-it/cirrodesk/shared/config"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
)

// holdBlob is the read of the other program: it holds the row until its
// transaction ends.
const holdBlob = "SELECT seq FROM cd_blob WHERE kind = ? AND id = ? FOR UPDATE"

// lockWaitTimeout is MariaDB's error 1205, the number sqlstore repeats as
// errLockWait; written here because that constant is the store's own.
const lockWaitTimeout = 1205

// busyFor is the most a store may take to give up on a held row: eight tries
// of one second each and the pauses between them, with room to spare.
const busyFor = 30 * time.Second

// busyAtLeast is the least it may take, so a store that gives up after too
// few tries fails here. Each try waits out the lock wait of one second, so
// eight tries cannot give up in less than 8 s; a slow machine only adds.
// Measured on MariaDB 11.8 in WSL (cd-db and cd-dbknoten, 10.12.2026): with
// eight tries the whole test took 8.5 to 10.2 s; with four and five tries the
// store gave up after 4.1 s and 5.1 s. 6 s catches one to five tries and
// stays 2 s below the least eight can take.
// It is a fixed number on purpose and not derived from maxTries, which is
// not exported, so it does not move down when the tries do.
const busyAtLeast = 6 * time.Second

// envDB reads the access the way TestConformance in this directory does, and
// skips under the same condition, so the job that runs one runs both. It is
// a copy because that one lives in package mariadb_test and this case needs
// nodeConfig, which only package mariadb sees.
func envDB(t *testing.T, migrateAccount bool) config.DB {
	t.Helper()
	nodes, caFile := os.Getenv("CD_DB_NODES"), os.Getenv("CD_DB_CA")
	if nodes == "" || caFile == "" {
		t.Skip("kein Verbund: CD_DB_NODES und CD_DB_CA fehlen (apps/server-db/config/dbtest.env.example)")
	}
	ca, err := os.ReadFile(caFile)
	if err != nil {
		t.Fatalf("das Zertifikat der CA ist nicht lesbar: %v", err)
	}
	user, password := os.Getenv("CD_DB_USER"), os.Getenv("CD_DB_PASSWORD")
	if migrateAccount {
		user, password = os.Getenv("CD_DB_MIGRATE_USER"), os.Getenv("CD_DB_MIGRATE_PASSWORD")
	}
	return config.DB{
		Driver: config.DriverMariaDB, Nodes: strings.Split(nodes, ","),
		Name: os.Getenv("CD_DB_NAME"), User: user,
		Password: config.NewSecretText(password), CA: string(ca),
	}
}

// TestALockHeldPastTheTriesIsBusy measures P9 on a real node: another program
// holds a row, every try of the store waits for it until MariaDB gives up
// with 1205, and once the tries are spent the caller gets dbapi.ErrBusy with
// the driver's error still in the chain - in a time that is measured, not
// assumed. When the row is let go, the very same write goes through, so no
// try left a transaction behind.
//
// The store is built the way OpenDB builds it, from nodeConfig of the first
// node, with ONE change for this case: innodb_lock_wait_timeout of 1 second
// for its sessions. Left at MariaDB's 50 seconds, eight tries would wait for
// minutes. Nothing the installation runs sets it.
func TestALockHeldPastTheTriesIsBusy(t *testing.T) {
	ctx := context.Background()
	cfg := envDB(t, false)

	admin, err := OpenDB(envDB(t, true))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	if _, err := migrate.Apply(ctx, admin, sqlstore.MariaDB, "test", time.Now().Unix()); err != nil {
		t.Fatal(err)
	}

	c, err := nodeConfig(cfg, cfg.Nodes[0])
	if err != nil {
		t.Fatal(err)
	}
	c.Params["innodb_lock_wait_timeout"] = "1"
	conn, err := mysql.NewConnector(c)
	if err != nil {
		t.Fatal(err)
	}
	s := sqlstore.New(sql.OpenDB(conn), sqlstore.MariaDB)
	t.Cleanup(func() { s.Close() })
	other, err := OpenDB(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Close() })

	// A key of its own per run, so the cases of the contract in the same
	// database never meet this row.
	id := make([]byte, 8)
	rand.Read(id)
	b := dbapi.Blob{Kind: dbapi.BlobSetting, ID: "busy-" + hex.EncodeToString(id), Seq: 1,
		Data: []byte("v1"), Updated: time.Now().Unix()}
	if err := s.BlobPut(ctx, b); err != nil {
		t.Fatalf("without a held row: %v", err)
	}
	t.Cleanup(func() {
		if err := s.BlobDelete(context.Background(), b.Kind, b.ID); err != nil {
			t.Errorf("the row of this run stays behind: %v", err)
		}
	})

	tx, err := other.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Registered after the delete, so it runs before it: a case that fails
	// half way never leaves the row held.
	t.Cleanup(func() { tx.Rollback() })
	var seq int64
	if err := tx.QueryRowContext(ctx, holdBlob, []byte(b.Kind), []byte(b.ID)).Scan(&seq); err != nil {
		t.Fatal(err)
	}

	b.Seq, b.Data = 2, []byte("v2")
	start := time.Now()
	err = s.BlobPut(ctx, b)
	took := time.Since(start)
	if !errors.Is(err, dbapi.ErrBusy) {
		t.Errorf("a write on a held row ended in %v, want dbapi.ErrBusy", err)
	}
	var my *mysql.MySQLError
	if !errors.As(err, &my) || my.Number != lockWaitTimeout {
		t.Errorf("the driver's 1205 is not in the chain: %v", err)
	}
	if took > busyFor {
		t.Errorf("giving up took %v, more than %v", took, busyFor)
	}
	if took < busyAtLeast {
		t.Errorf("giving up took %v, less than %v: the store did not repeat", took, busyAtLeast)
	}

	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := s.BlobPut(ctx, b); err != nil {
		t.Fatalf("after the row was let go: %v", err)
	}
	if got, err := s.BlobGet(ctx, b.Kind, b.ID); err != nil || string(got.Data) != "v2" {
		t.Fatalf("after the row was let go: %q, %v", got.Data, err)
	}
}
