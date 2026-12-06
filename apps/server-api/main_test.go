package main

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/dbopen"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/join"
	"github.com/sorglos-it/cirrodesk/shared/config"
	"github.com/sorglos-it/cirrodesk/shared/trust"
	"github.com/sorglos-it/cirrodesk/shared/trust/trusttest"
	"github.com/sorglos-it/cirrodesk/shared/tunnel"
)

// TestRunKnowsFourWaysAndNoMore nails the command line down: what exists,
// what the exit code of each is, and that anything else is refused instead of
// being quietly taken for "run the API".
func TestRunKnowsFourWaysAndNoMore(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "api.json")
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("the case did not set up what it measures")
	}
	cases := []struct {
		name string
		args []string
		want int
	}{
		{"version", []string{"-version"}, 0},
		// With a configuration that is not there, every way that reads one
		// stops at 1. That is what makes them measurable here at all: without
		// a database and without a listener none of them could run through,
		// and a case that pretended otherwise would measure nothing.
		{"run", nil, 1},
		// migrate reads no file: -config with it is refused, and so is a
		// migrate without -node or a -node without migrate.
		{"migrate with a configuration file", []string{"migrate", "-node", "db-1"}, 2},
		{"backup", []string{"backup", "/tmp/sicherung.db"}, 1},
		// A backup without a target is refused at the command line and never
		// reaches a default path: the admin would not see which file they got.
		{"backup without a target", []string{"backup"}, 2},
		{"backup with two targets", []string{"backup", "/tmp/a.db", "/tmp/b.db"}, 2},
		{"sicherung", []string{"sicherung"}, 1},
		{"sicherung with an argument", []string{"sicherung", "/tmp/x"}, 2},
		{"restore", []string{"restore", "2026-12-06T121000Z"}, 1},
		// A run is a name in backup.Dir, never a path.
		{"restore without a run", []string{"restore"}, 2},
		{"restore of a path", []string{"restore", "/tmp/2026-12-06T121000Z"}, 2},
		{"restore of a path up", []string{"restore", "../2026-12-06T121000Z"}, 2},
		// join reads its code from the standard input, after the
		// configuration: without one it stops at 1 and reads nothing.
		{"join", []string{"join"}, 1},
		{"join with the code behind it", []string{"join", "cd-join:xyz"}, 2},
		{"the flag that once took the code", []string{"-join", "cd-join:xyz"}, 2},
		{"the flag that once took the code, with =", []string{"--join=cd-join:xyz"}, 2},
		{"join with -node", []string{"join", "-node", "db-1"}, 2},
		// The way back of A29 (E): refused for whoever is not root, and for
		// root by the missing configuration -- 1 either way, never 2.
		{"anchor", []string{"anchor"}, 1},
		{"anchor with an argument", []string{"anchor", "/etc/cd/x.json"}, 2},
		{"an unknown subcommand", []string{"zerstoere-alles"}, 2},
		{"a subcommand with an argument too many", []string{"migrate", "now"}, 2},
		{"a -node without migrate", []string{"-node", "db-1"}, 2},
		{"an unknown flag", []string{"-wipe"}, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			args := append([]string{"-config", missing}, c.args...)
			if got := run(args); got != c.want {
				t.Fatalf("run(%v): got %d, want %d", args, got, c.want)
			}
		})
	}
}

// TestMigrateReadsOnlyItsStandardInput: without -config, migrate takes the
// database account from its standard input and from nowhere else, and it
// refuses a node ID that is none and an input that is not one DB object --
// above all a whole api.json, the one thing it used to read. go test gives
// the program an empty standard input, so run stops at 1 there.
func TestMigrateReadsOnlyItsStandardInput(t *testing.T) {
	if got := run([]string{"migrate"}); got != 2 {
		t.Errorf("migrate without -node: %d", got)
	}
	if got := run([]string{"migrate", "-node", "db-1"}); got != 1 {
		t.Errorf("migrate with an empty standard input: %d", got)
	}
	api, err := os.ReadFile(filepath.Join("..", "..", "shared", "testdata", "config", "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for name, c := range map[string]struct {
		node, in string
		want     int
	}{
		"a whole api.json":    {"db-1", string(api), 1},
		"nothing":             {"db-1", "", 1},
		"no node":             {"", `{}`, 2},
		"a node that is none": {"DB 1", `{}`, 2},
	} {
		if got := migrate(ctx, c.node, strings.NewReader(c.in)); got != c.want {
			t.Errorf("%s: got %d, want %d", name, got, c.want)
		}
	}
}

// TestMigrateTakesTheConfigurationBehindIt is the reason subcommand exists:
// flag.FlagSet stops at the first argument that is no flag, so with the
// subcommand left to it "cd-api migrate -config other.json" would migrate
// the DEFAULT database and say nothing about it.
func TestMigrateTakesTheConfigurationBehindIt(t *testing.T) {
	named := filepath.Join(t.TempDir(), "other.json")
	rest, cmd, _, ok := subcommand([]string{"migrate", "-config", named})
	if !ok || cmd != "migrate" {
		t.Fatalf("subcommand: cmd %q, ok %v", cmd, ok)
	}
	if len(rest) != 2 || rest[0] != "-config" || rest[1] != named {
		t.Fatalf("the flags behind the subcommand were lost: %v", rest)
	}
	// And the other way round: a value that happens to read like a
	// subcommand belongs to its flag and is not one.
	rest, cmd, _, ok = subcommand([]string{"-config", "migrate"})
	if !ok || cmd != "" {
		t.Fatalf("the value of -config was taken for a subcommand: cmd %q", cmd)
	}
	if len(rest) != 2 || rest[1] != "migrate" {
		t.Fatalf("rest %v", rest)
	}
}

// Every category of join.Run gets its own line, and a failure the program
// does not know gets the cautious one. The line this replaces printed the
// error of net/http word for word into the journal, and that error carries
// the address of the issuing API together with the hash of the one-time
// secret the API spends.
func TestJoinAnswersEachFailureWithItsOwnLine(t *testing.T) {
	seen := map[string]error{}
	for _, c := range []struct {
		err   error
		want  string
		again bool // meant to land on a line already taken
	}{
		{join.ErrJoinInput, msgJoinNothing, false},
		{tunnel.ErrJoinCode, msgJoinBadCode, false},
		{join.ErrJoinNoAnswer, msgJoinNoAnswer, false},
		{join.ErrJoinTooSlow, msgJoinTooSlow, false},
		{join.ErrJoinWrongAPI, msgJoinWrongAPI, false},
		{join.ErrJoinRefused, msgJoinRefused, false},
		{join.ErrJoinNameWaits, msgJoinNameWaits, false},
		{join.ErrJoinSecret, msgJoinSecret, false},
		{join.ErrJoinTimeout, msgJoinNotListed, false},
		{errors.New("something nobody wrote a line for"), msgJoinFailed, false},
		// Wrapped is how it really arrives when a caller adds its own word.
		{fmt.Errorf("while joining: %w", join.ErrJoinNoAnswer), msgJoinNoAnswer, true},
	} {
		got := joinFailure(c.err)
		if got != c.want {
			t.Errorf("joinFailure(%v) = %q, want %q", c.err, got, c.want)
		}
		if c.again {
			continue
		}
		if other, ok := seen[got]; ok {
			t.Errorf("joinFailure gives the same line to %v and to %v", c.err, other)
		}
		seen[got] = c.err
	}
	// Nine categories plus the cautious line. Two that fell together would
	// be a category that tells the admin nothing new.
	if len(seen) != 10 {
		t.Errorf("the lines are %d different ones, want 10", len(seen))
	}
}

// What the admin reads in the journal may carry no value, and this checks for
// the ABSENCE of each: the address of the API, the file the keys of the
// installation go to, the join code and the hash of its one-time secret that
// the query names. The values are built here and looked for; none of them is
// printed, because a journal line and a test report travel the same way.
func TestJoinNamesNoValueWhateverGoesWrong(t *testing.T) {
	secret := bytes.Repeat([]byte{7}, tunnel.SecretSize)
	sum := sha256.Sum256(secret)
	quiet := []struct{ what, text string }{
		{"hash of the one-time secret", base64.RawURLEncoding.EncodeToString(sum[:])},
		{"one-time secret", base64.RawURLEncoding.EncodeToString(secret)},
		{"file of the fetched keys", join.SecretFile},
		{"path of the join request", tunnel.PathJoin},
		{"directory of the run files", config.RunDir},
	}
	lines := []string{msgJoinFailed}
	for _, err := range []error{
		join.ErrJoinInput, tunnel.ErrJoinCode, join.ErrJoinNoAnswer, join.ErrJoinTooSlow,
		join.ErrJoinWrongAPI, join.ErrJoinRefused, join.ErrJoinNameWaits, join.ErrJoinSecret,
		join.ErrJoinTimeout,
	} {
		lines = append(lines, joinFailure(err))
	}
	for i, line := range lines {
		for _, q := range quiet {
			if len(q.text) >= 4 && strings.Contains(line, q.text) {
				t.Errorf("line %d names the %s", i, q.what)
			}
		}
		// A line that does not say what to do next is the line this replaced.
		if !strings.Contains(line, "Bitte ") {
			t.Errorf("line %d says nothing to do next", i)
		}
	}
}

// TestJoinListsTheKeysThisServerHolds walks cd-api join up to the request and
// reads what it asks this server to be listed with. A trust.Node of kind API
// names the public halves of the two keys in api.json (setup.publicKeys), and
// the running server answers with exactly those (controllers.staticKey,
// login/finish.go). A request that lists any other pair puts this server into
// the trust list under keys it does not hold.
//
// The cases in classes/join hand Run its keys themselves; this one holds the
// step before, that joinRun hands it the two of api.json and each in its place.
// Against main before the change (b7a21def) it failed on both keys, 5 of 5 runs:
// Run made a pair of its own.
func TestJoinListsTheKeysThisServerHolds(t *testing.T) {
	// The api.json of the joining server: the example of the repository with
	// its own node, address and TLS files. The keys are the example's.
	dir := t.TempDir()
	raw, err := os.ReadFile(filepath.Join("..", "..", "shared", "testdata", "config", "api.json"))
	if err != nil {
		t.Fatalf("example api.json: %v", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("example api.json: %v", err)
	}
	for k, v := range map[string]string{"node": "api-2", "url": "wss://api-2.cd.test:7443/tunnel",
		"cert": filepath.Join(dir, "api.crt"), "certKey": filepath.Join(dir, "api.key")} {
		if fields[k], err = json.Marshal(v); err != nil {
			t.Fatal(err)
		}
	}
	if raw, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "api.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	// The keys as the program reads them, through the same parser.
	cfg, err := config.LoadAPI(path)
	if err != nil {
		t.Fatalf("api.json of the joining server: %v", err)
	}

	// The issuing API reads the request as the contract does and then says no,
	// so joinRun stops after the POST instead of waiting an hour for an admin.
	cert, pin := trusttest.APITLS(0xE1, "api-1.test")
	code := tunnel.JoinCode{Key: bytes.Repeat([]byte{0xE3}, 32), TLS: pin,
		Secret: bytes.Repeat([]byte{7}, tunnel.SecretSize),
		Anchor: trust.Anchor{Seq: 1, Hash: bytes.Repeat([]byte{0xAA}, sha256.Size)}}
	arrived := make(chan tunnel.JoinRequest, 1)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		if req, err := tunnel.ParseJoinRequest(body); err == nil && r.URL.Path == tunnel.PathJoin &&
			req.Verify(code.Secret, code.Key) == nil {
			select {
			case arrived <- req:
			default:
			}
		}
		w.WriteHeader(http.StatusConflict)
	}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	code.URL = "wss://" + srv.Listener.Addr().String() + "/tunnel"

	if got := joinRun(context.Background(), path, strings.NewReader(code.String()+"\n")); got != 1 {
		t.Fatalf("joinRun = %d, want 1 for a refused request", got)
	}
	var req tunnel.JoinRequest
	select {
	case req = <-arrived:
	default:
		t.Fatal("no valid join request arrived, so nothing here is measured")
	}
	noise, err := ecdh.X25519().NewPrivateKey(cfg.NoiseKey.Bytes())
	if err != nil {
		t.Fatalf("Noise key of api.json: %v", err)
	}
	if !bytes.Equal(req.Noise, noise.PublicKey().Bytes()) {
		t.Error("the request lists a Noise key that is not the public half of the one in api.json")
	}
	if !bytes.Equal(req.Sign, ed25519.NewKeyFromSeed(cfg.SignKey.Bytes()).Public().(ed25519.PublicKey)) {
		t.Error("the request lists a signing key that is not the public half of the one in api.json")
	}
}

// TestBackupTakesItsTargetAndTheConfigurationBehindIt is the same measured
// reason TestMigrateTakesTheConfigurationBehindIt names, with one more thing
// to lose: the target. "cd-api backup /mnt/stick/a.db -config other.json"
// has to reach backupRun with BOTH, or it copies the wrong database or writes
// to the wrong file -- and either way it reports success.
func TestBackupTakesItsTargetAndTheConfigurationBehindIt(t *testing.T) {
	named := filepath.Join(t.TempDir(), "other.json")
	const target = "/mnt/stick/a.db"
	rest, cmd, arg, ok := subcommand([]string{"backup", target, "-config", named})
	if !ok || cmd != "backup" {
		t.Fatalf("subcommand: cmd %q, ok %v", cmd, ok)
	}
	if arg != target {
		t.Fatalf("the target became %q", arg)
	}
	if len(rest) != 2 || rest[0] != "-config" || rest[1] != named {
		t.Fatalf("the flags behind the subcommand were lost: %v", rest)
	}
	// The target may stand behind the flags as well, and it is still the
	// target and not a second subcommand.
	_, cmd, arg, ok = subcommand([]string{"backup", "-config", named, target})
	if !ok || cmd != "backup" || arg != target {
		t.Fatalf("target behind the flags: cmd %q, arg %q, ok %v", cmd, arg, ok)
	}
	// And the value of -config is never the target.
	_, _, arg, ok = subcommand([]string{"backup", "-config", target, "/mnt/b.db"})
	if !ok || arg != "/mnt/b.db" {
		t.Fatalf("the value of -config was taken for the target: arg %q", arg)
	}
}

// TestAnchorIsForRootAlone: cd-api anchor moves the pin every API of this
// server opens its trust list by (A29, E), so anybody else is turned away
// before a file or a database is touched -- and told why, which the missing
// configuration behind it would otherwise answer for. Run as root, the step is
// allowed, and this case has nothing to measure.
func TestAnchorIsForRootAlone(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("as root cd-api anchor is allowed; this case measures the refusal")
	}
	missing := filepath.Join(t.TempDir(), "api.json")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	code := run([]string{"anchor", "-config", missing})
	os.Stderr = old
	w.Close()
	said, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if code != 1 || !strings.Contains(string(said), "nur root") {
		t.Fatalf("cd-api anchor as a user: exit %d, said %q; want 1 and the word that it is root's step", code, said)
	}
}

// stderrOf runs cd-api with args and gives back what it wrote to os.Stderr.
func stderrOf(t *testing.T, args []string) (int, string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	code := run(args)
	os.Stderr = old
	w.Close()
	said, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return code, string(said)
}

// TestRunKeepsTheJoinCodeQuiet: a join code put anywhere on the command line
// is refused with 2, and no line of cd-api repeats it -- the ulh run keeps its
// output, and a line that quoted the word it refused would put the code there.
func TestRunKeepsTheJoinCodeQuiet(t *testing.T) {
	const code = "cd-join:eyJzZWNyZXQiOiJkNUVuNm5RQiJ9"
	missing := filepath.Join(t.TempDir(), "api.json")
	for _, args := range [][]string{
		{"-join", code},                     // the old call
		{"--join=" + code},                  // the old call, one word
		{"-config", missing, "-join", code}, // the old call behind the file
		{"join", code},                      // pasted behind the command
		{code},                              // pasted without a command
		{"-version=" + code},                // pasted onto a flag that takes no value
		{"join", "-config", missing, code},  // one word too many, behind a flag
		{"backup", "/tmp/a.db", code},       // one word too many for backup
	} {
		got, said := stderrOf(t, args)
		if got != 2 {
			t.Errorf("run(%q) = %d, want 2", args, got)
		}
		if strings.Contains(said, "eyJ") {
			t.Errorf("run(%q) printed the join code: %q", args, said)
		}
	}
	// The old flag gets its own answer, which says what to do instead.
	if _, said := stderrOf(t, []string{"-join", code}); !strings.Contains(said, "cd-api join") {
		t.Errorf("the old -join was not told the new call: %q", said)
	}
}

// countingReader counts what was taken out of it.
type countingReader struct {
	r io.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

// TestReadJoinCode: one line, ended by "\n", "\r\n" or the end of the input,
// at most tunnel.MaxPairCode bytes; anything else is no code. A flood is not
// read past the bound.
func TestReadJoinCode(t *testing.T) {
	long := strings.Repeat("x", tunnel.MaxPairCode)
	for _, c := range []struct {
		name, in, want string
		ok             bool
	}{
		{"with a line end", "cd-join:abc\n", "cd-join:abc", true},
		{"with a Windows line end", "cd-join:abc\r\n", "cd-join:abc", true},
		{"without a line end", "cd-join:abc", "cd-join:abc", true},
		{"only the first line", "cd-join:abc\nmore\n", "cd-join:abc", true},
		{"exactly the bound", long + "\r\n", long, true},
		{"one byte over the bound", long + "x\n", "", false},
		{"one byte over the bound, no line end", long + "x", "", false},
		{"empty", "", "", false},
		{"an empty line", "\n", "", false},
	} {
		got, err := readJoinCode(strings.NewReader(c.in))
		if (err == nil) != c.ok || got != c.want {
			t.Errorf("%s: got %q, %v", c.name, got, err)
		}
		if err != nil && !errors.Is(err, tunnel.ErrJoinCode) {
			t.Errorf("%s: %v, want tunnel.ErrJoinCode", c.name, err)
		}
	}
	flood := &countingReader{r: strings.NewReader(strings.Repeat("y", 1<<20))}
	if _, err := readJoinCode(flood); err == nil {
		t.Error("a megabyte without a line end was taken for a code")
	}
	if flood.n > tunnel.MaxPairCode+2 {
		t.Errorf("read %d bytes of a flood, the bound is %d", flood.n, tunnel.MaxPairCode+2)
	}
}

// TestTheSchemaHintIsTheRealCommand: the journal line of an API on a schema
// behind it (server.Build) names dbopen.MigrateHint, and that has to be a
// call this program takes. With a node ID in place of the placeholder it gets
// past the flags and stops only at the empty standard input of go test (1);
// a hint with a wrong flag or subcommand would stop at the usage (2).
func TestTheSchemaHintIsTheRealCommand(t *testing.T) {
	words := strings.Fields(strings.ReplaceAll(dbopen.MigrateHint, "<Knoten-ID>", "db-1"))
	if len(words) < 2 || words[0] != "cd-api" {
		t.Fatalf("the hint %q does not call cd-api", dbopen.MigrateHint)
	}
	if got := run(words[1:]); got != 1 {
		t.Fatalf("run(%q) = %d, want 1 (parsed, then no account on stdin)", words[1:], got)
	}
}
