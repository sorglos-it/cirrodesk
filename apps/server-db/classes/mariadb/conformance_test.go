package mariadb_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-db/classes/mariadb"
	"github.com/sorglos-it/cirrodesk/apps/server-db/classes/migrate"
	"github.com/sorglos-it/cirrodesk/apps/server-db/classes/sqlstore"
	"github.com/sorglos-it/cirrodesk/shared/config"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/dbapi/dbtest"
)

var ctx = context.Background()

// clusterConfig reads the access from the environment. Without it every test
// here skips itself, so tools/check.sh runs on a machine without a cluster.
func clusterConfig(t *testing.T, migrateAccount bool) config.DB {
	t.Helper()
	nodes := os.Getenv("CD_DB_NODES")
	caFile := os.Getenv("CD_DB_CA")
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

// fresh gives a subtest an empty schema. The migrate account applies the
// migrations once and then empties every table; no test creates a table.
func fresh(t *testing.T) dbapi.Store {
	t.Helper()
	admin, err := mariadb.OpenDB(clusterConfig(t, true))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	if _, err := migrate.Apply(ctx, admin, sqlstore.MariaDB, "test", time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	for _, table := range sqlstore.Tables {
		if table == "cd_schema" {
			continue // the record of the migrations stays
		}
		if _, err := admin.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			t.Fatalf("%s leeren: %v", table, err)
		}
	}
	s, err := mariadb.Open(context.Background(), clusterConfig(t, false))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// TestConformance runs the contract's own tests against the cluster: the very
// same tests SQLite passes.
func TestConformance(t *testing.T) {
	// Asked once on the parent, so that without a cluster this case reports
	// SKIP instead of PASS over eleven skipped subtests. A PASS that holds no
	// contract at all is indistinguishable from a measurement without -v.
	clusterConfig(t, true)
	dbtest.Run(t, func(t *testing.T) dbapi.Store { return fresh(t) })
}

// TestAccountRights: the account of the API may read and write, nothing else.
// If it could create a table, an attack that got as far as a statement of its
// own could change the schema.
func TestAccountRights(t *testing.T) {
	db, err := mariadb.OpenDB(clusterConfig(t, false))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range []string{
		"CREATE TABLE cd_probe (id BIGINT NOT NULL, PRIMARY KEY (id))",
		"DROP TABLE cd_blob",
		"GRANT SELECT ON cd.* TO cd@'%'",
	} {
		if _, err := db.ExecContext(ctx, stmt); err == nil {
			t.Errorf("the account of the API was allowed to: %s", stmt)
		}
	}
}

// TestFailover switches off the node this test runs on and checks that the
// store keeps working through the others. It needs root and only runs on
// DB 1, where the session sits.
func TestFailover(t *testing.T) {
	if os.Getenv("CD_DB_FAILOVER") != "local" {
		t.Skip("kein Ausfalltest: CD_DB_FAILOVER=local fehlt")
	}
	s := fresh(t)
	defer s.Close()
	write := func(n int) error {
		return s.BlobPut(ctx, dbapi.Blob{Kind: dbapi.BlobTrust, ID: strconv.Itoa(n), Seq: uint64(n)})
	}
	if err := write(1); err != nil {
		t.Fatal(err)
	}
	// systemctl is started with an argument list, never through a shell.
	run := func(action string) {
		t.Helper()
		out, err := exec.CommandContext(ctx, "systemctl", action, "mariadb").CombinedOutput()
		if err != nil {
			t.Fatalf("systemctl %s mariadb: %v\n%s", action, err, out)
		}
	}
	run("stop")
	defer run("start")
	deadline := time.Now().Add(60 * time.Second)
	var last error
	for n := 2; time.Now().Before(deadline); n++ {
		if last = write(n); last == nil {
			break
		}
		time.Sleep(time.Second)
	}
	if last != nil {
		t.Fatalf("nach dem Ausfall eines Knotens ging nichts mehr: %v", last)
	}
	// Reading works too, and the row written before the failure is there.
	if _, err := s.BlobGet(ctx, dbapi.BlobTrust, "1"); err != nil {
		t.Errorf("lesen nach dem Ausfall: %v", err)
	}
	run("start")
	// The node comes back and the store uses it again within one pause.
	time.Sleep(35 * time.Second)
	if err := write(999); err != nil {
		t.Errorf("nachdem der Knoten zurück ist: %v", err)
	}
}

// TestTheClusterRefusesAStrangeCAOrName holds against the real cluster what
// cluster_test.go holds against fake nodes: a node is reached only with the CA
// of the installation and under a name its certificate carries. Each node is
// asked on its own, and each case is a difference: the same node, the same
// account, once as configured (it has to answer, or a dead cluster would pass
// here) and once with only the CA or only the name changed (it must not).
// The pool reports a failed node as "no database node can be reached" and
// keeps the TLS error out of that (measured 06.12.2026 against the fake
// nodes), so the difference is what this case reads, not an x509 error type.
//
// The other name is the same server reached another way: the IP of a DNS
// name, the reverse name of an IP. If the certificate carries that name as
// well, the case cannot measure anything and fails with that reason instead
// of passing; the MariaDB job of the CI runs with no skip at all.
func TestTheClusterRefusesAStrangeCAOrName(t *testing.T) {
	cfg := clusterConfig(t, false)
	foreign := foreignCA(t)
	for _, node := range cfg.Nodes {
		one := cfg
		one.Nodes = []string{node}
		if err := ping(t, one); err != nil {
			t.Fatalf("%s does not answer as configured, so nothing here would be measured: %v", node, err)
		}
		t.Run(node+" with a foreign CA", func(t *testing.T) {
			strange := one
			strange.CA = foreign
			if err := ping(t, strange); err == nil {
				t.Fatalf("%s was reached with a CA that is not the installation's", node)
			}
		})
		t.Run(node+" under another name", func(t *testing.T) {
			other, err := otherName(node)
			if err != nil {
				t.Fatalf("%s: no other name of the same server to try (%v); "+
					"the CI has to give the node one its certificate does not carry", node, err)
			}
			strange := one
			strange.Nodes = []string{other}
			if err := ping(t, strange); err == nil {
				t.Fatalf("%s was reached as %s: either the name is not checked, or the certificate "+
					"carries %s as well and this case measures nothing - fix the certificate of the CI then",
					node, other, other)
			}
		})
	}
}

// ping opens a pool for cfg and asks it once, under a deadline of its own.
// Only the answer of the ping counts as a refusal: a pool that cannot even be
// opened is a broken configuration, and taking it for a refusal would let a
// case pass without a single handshake.
func ping(t *testing.T, cfg config.DB) error {
	t.Helper()
	db, err := mariadb.OpenDB(cfg)
	if err != nil {
		t.Fatalf("the pool for %v cannot be opened, so no handshake was tried: %v", cfg.Nodes, err)
	}
	defer db.Close()
	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return db.PingContext(c)
}

// otherName is host:port of the same server under another host: the IPv4
// address of a DNS name, or the first reverse name of an IP.
func otherName(node string) (string, error) {
	host, port, err := net.SplitHostPort(node)
	if err != nil {
		return "", err
	}
	if net.ParseIP(host) != nil {
		names, err := net.LookupAddr(host)
		if err != nil {
			return "", err
		}
		for _, n := range names {
			if n = strings.TrimSuffix(n, "."); n != "" && !strings.EqualFold(n, host) {
				return net.JoinHostPort(strings.ToLower(n), port), nil
			}
		}
		return "", fmt.Errorf("%s has no reverse name", host)
	}
	addrs, err := net.LookupHost(host)
	if err != nil {
		return "", err
	}
	for _, a := range addrs {
		if ip := net.ParseIP(a); ip != nil && ip.To4() != nil {
			return net.JoinHostPort(a, port), nil
		}
	}
	return "", fmt.Errorf("%s has no IPv4 address", host)
}

// foreignCA is the PEM of a CA made for this case alone: valid, and not the
// installation's.
func foreignCA(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "cd-foreign-ca"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}
