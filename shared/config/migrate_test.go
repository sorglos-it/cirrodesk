package config

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// exampleMigrate is the migrate object of controller-db.json, written the way
// the controller hands it to cd-api migrate.
func exampleMigrate(t testing.TB) []byte {
	t.Helper()
	c, err := LoadController(filepath.Join("..", "testdata", "config", "controller-db.json"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := MarshalMigrate(c.Migrate)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// sameDB compares two DBs including their secrets, which String hides.
func sameDB(a, b *DB) bool {
	return a.String() == b.String() && a.CA == b.CA && a.Password.Text() == b.Password.Text() &&
		bytes.Equal(a.Key.Bytes(), b.Key.Bytes())
}

// TestMigrateRoundTrip holds the one promise between the two halves: what the
// controller writes is exactly what cd-api migrate takes, for both drivers,
// and it carries the secrets themselves.
func TestMigrateRoundTrip(t *testing.T) {
	c, err := LoadController(example(t, "controller-db.json"))
	if err != nil {
		t.Fatal(err)
	}
	sqlite := validSQLite()
	for name, d := range map[string]*DB{"mariadb": c.Migrate, "sqlite": &sqlite} {
		b, err := MarshalMigrate(d)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if bytes.Contains(b, []byte("[secret]")) || bytes.Contains(b, []byte("null")) {
			t.Errorf("%s: written with a redacted secret or null:\n%s", name, b)
		}
		got, err := ParseMigrate(b)
		if err != nil {
			t.Fatalf("%s: ParseMigrate refused what MarshalMigrate wrote: %v", name, err)
		}
		if !sameDB(got, d) {
			t.Errorf("%s: round trip changed the configuration", name)
		}
	}
}

func TestMarshalMigrateRefusesAnInvalidDB(t *testing.T) {
	if _, err := MarshalMigrate(nil); err != ErrConfig {
		t.Errorf("nil: %v", err)
	}
	if _, err := MarshalMigrate(&DB{Driver: DriverSQLite}); err != ErrConfig {
		t.Errorf("incomplete: %v", err)
	}
}

// TestParseMigrateIsStrict: the reader takes one DB object and no other form.
// A whole controller.json or api.json is refused rather than searched for the
// part it needs -- there is one form, not a second one beside it.
func TestParseMigrateIsStrict(t *testing.T) {
	good := string(exampleMigrate(t))
	cases := map[string]string{
		"unknown field":     strings.Replace(good, `"driver"`, `"node": "db-1", "driver"`, 1),
		"doubled field":     strings.Replace(good, `"driver": "mariadb"`, `"driver": "mariadb", "driver": "mariadb"`, 1),
		"other spelling":    strings.Replace(good, `"driver"`, `"Driver"`, 1),
		"null":              `null`,
		"empty":             ``,
		"no password":       strings.Replace(good, `"password": "migrate-secret",`, ``, 1),
		"unknown driver":    strings.Replace(good, `"mariadb"`, `"postgres"`, 1),
		"redacted password": strings.Replace(good, `"migrate-secret"`, `"[secret]"`, 1),
		"trailing data":     good + `{}`,
		"too many nodes":    strings.Replace(good, `"nodes": [`, `"nodes": [`+strings.Repeat(`"db-9.cd.test:3306", `, maxList), 1),
		"bad node":          strings.Replace(good, `db-1.cd.test:3306`, `db-1.cd.test:3306?tls=false`, 1),
		"too big":           good + strings.Repeat(" ", MaxConfig),
	}
	for _, file := range []string{"controller-db.json", "api.json"} {
		b, err := os.ReadFile(example(t, file))
		if err != nil {
			t.Fatal(err)
		}
		cases["whole "+file] = string(b)
	}
	for name, in := range cases {
		if d, err := ParseMigrate([]byte(in)); err == nil || d != nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := ParseMigrate([]byte(good)); err != nil {
		t.Fatalf("baseline: %v", err)
	}
}

func TestParseMigrateBoundsAllocation(t *testing.T) {
	in := hostile(`{"nodes":[`, `]}`, MaxConfig)
	var err error
	n := allocated(func() { _, err = ParseMigrate(in) })
	if n > 64<<10 {
		t.Errorf("%d bytes allocated", n)
	}
	if err != ErrConfig {
		t.Errorf("got %v, want %v", err, ErrConfig)
	}
}

// FuzzParseMigrate: whatever ParseMigrate accepts is a valid DB, and writing
// it again gives bytes it accepts as the same DB.
func FuzzParseMigrate(f *testing.F) {
	f.Add(exampleMigrate(f))
	s := validSQLite()
	b, err := MarshalMigrate(&s)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(b)
	f.Add([]byte(`{"driver":"sqlite","path":"/a","key":""}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		d, err := ParseMigrate(b)
		if err != nil {
			if d != nil {
				t.Fatal("refused with a configuration")
			}
			return
		}
		if d.Validate() != nil {
			t.Fatal("accepted an invalid configuration")
		}
		again, err := MarshalMigrate(d)
		if err != nil {
			t.Fatalf("cannot write what was accepted: %v", err)
		}
		d2, err := ParseMigrate(again)
		if err != nil || !sameDB(d, d2) {
			t.Fatalf("round trip: %v", err)
		}
	})
}
