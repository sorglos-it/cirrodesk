// Playing the migrations of an update in: cd.store/controller/migrate (P7 (a),
// decided 24.10.2026, and Verträge V1.2 Punkt 28).
//
// This controller does not migrate. It STARTS the cd-api that lies ready, as
// "cd-api migrate -node <node>", and that program is the one runner over the
// one schema (W-1). What this file adds is the walls around the start:
//
//	1 the dependencies, and the schema account: only a server with the role
//	  db has config.Controller.Migrate, and without it nothing runs here
//	2 the params through the contract's parser; the target is cd-api and
//	  nothing else
//	3 the row Stage wrote for cd-api, in store.UpdateDownloaded
//	4 version and checksum of the params EXACTLY against that row - the
//	  params of a channel without a user are not signed
//	5 without a user: a standing approval for cd-api and the key that signed
//	  the staged file, as for the install this comes before
//	-- only now is anything on this machine touched -------------------------
//	6 a copy of the staged file in BinDir, hashed while it is written and
//	  held against the row: what runs is what was signed, byte for byte
//	7 the copy 0700, started without a shell with an argument list, the
//	  account on its standard input and nowhere else, then removed
//
// There is NO "newer than installed" here, and that is deliberate: on a
// server that is only a database server cd-api is not installed at all, so
// there is nothing to compare with (store.Newer answers false for ""). What
// stands in for it: migrations only ever add (apps/server-db/classes/migrate,
// lint.go), so an older cd-api finds nothing to play in, and the same version
// twice plays nothing the second time.
//
// The row Stage wrote stays as it is. On a server that is also an API server
// the install of cd-api comes after this and reads that row; on one that is
// not, the next stage replaces it.
package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/access"
	"github.com/sorglos-it/cirrodesk/shared/config"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/store"
	"github.com/sorglos-it/cirrodesk/shared/trust"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// ErrMigrate says cd-api migrate ran and did not succeed. What it printed is
// in the journal of this server (Migrate); the API stops its round on it and
// touches no API (apps/server-api/classes/updates, rollout.go).
var ErrMigrate = errors.New("update: the migrations did not run through")

// MigrateWait bounds one run of cd-api migrate. The migration lock of the
// database is held for 900 seconds at a time (apps/server-db/classes/migrate);
// this is above it, so a run that meets a lock another run holds ends by the
// lock's rule and not by this one.
const MigrateWait = 20 * time.Minute

// maxMigrateOutput is how much of what cd-api migrate prints is kept for the
// journal: its normal answer is one line, an error a few.
const maxMigrateOutput = 4 << 10

// Migrate plays the migrations of the cd-api lying ready in (see the head of
// this file for the order of the walls).
func (m *Manager) Migrate(ctx context.Context, d access.Decision) ([]byte, error) {
	if m == nil || m.d.State == nil || m.d.List == nil || m.d.BinDir == "" || m.d.RunMigrate == nil {
		return nil, ErrInternal
	}
	// A server without the schema account is no migration node: the API picks
	// one with the role db (updates.MigrationNode), and config insists that
	// exactly those have the account (config.Controller.Validate).
	if m.d.Migrate == nil {
		return nil, ErrForbidden
	}
	// The node goes into the migration lock as the owner a human reads. A
	// controller nobody put in the trust list yet has none, and is no node an
	// API sends an update to either.
	if !wire.ValidName(m.d.Node) {
		return nil, ErrInternal
	}
	p, err := m.migrateParams(d)
	if err != nil {
		return nil, err
	}
	st, err := m.d.State.Staged(ctx, trust.AutoAPI)
	switch {
	case err == nil:
	case errors.Is(err, dbapi.ErrNotFound):
		return nil, ErrNothing
	default:
		return nil, err
	}
	if st.State != store.UpdateDownloaded || st.File == "" {
		return nil, ErrNothing
	}
	if p.Version != st.Version || !bytes.Equal(p.SHA256, st.SHA256) {
		return nil, ErrVerify
	}
	if d.User == "" && !store.Approved(m.d.List, trust.AutoAPI, st.Signer) {
		return nil, ErrForbidden
	}
	in, err := config.MarshalMigrate(m.d.Migrate)
	if err != nil {
		return nil, ErrInternal
	}
	defer clear(in)
	prog, err := checkedCopy(m.d.BinDir, st.File, st.SHA256)
	if err != nil {
		return nil, err
	}
	defer os.Remove(prog)
	out, err := m.d.RunMigrate(ctx, prog, m.d.Node, in)
	if err != nil {
		// The output of cd-api names the failure and never the account: it
		// reads the account from a pipe and logs no value of it (cd-api,
		// main.go migrate).
		slog.Error("die Migrationen ließen sich nicht einspielen", "version", st.Version, "output", out, "error", err)
		return nil, errors.Join(ErrMigrate, err)
	}
	slog.Info("Migrationen eingespielt", "version", st.Version, "output", out)
	return emptyResult, nil
}

// migrateParams reads the params of this channel through the contract's own
// parser, as installParams does for install.
func (m *Manager) migrateParams(d access.Decision) (*core.InstallParams, error) {
	a, ok := core.Lookup(core.AppStore, core.ServiceController, core.ActMigrate)
	if !ok {
		return nil, ErrInternal
	}
	if !d.Core || d.Action.App != a.App || d.Action.Service != a.Service || d.Action.Name != a.Name {
		return nil, ErrInternal
	}
	params, err := core.ParseParams(a, d.Params())
	if err != nil {
		return nil, errors.Join(ErrVerify, err)
	}
	p, ok := params.(*core.InstallParams)
	if !ok {
		return nil, ErrInternal
	}
	// cd-api is the one program that carries the migrations. Any other target
	// would start a file that is not that program with the schema account on
	// its input.
	if p.Target != trust.AutoAPI {
		return nil, ErrForbidden
	}
	return p, nil
}

// checkedCopy copies src into dir under a name of its own, hashes the bytes
// while they are written, and keeps the copy only if they are sum. The copy
// is 0700: it is started once, by root, and nobody else has to read it. The
// staged file itself stays 0600 and is never started (stage.go).
func checkedCopy(dir, src string, sum []byte) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", asDisk(err)
	}
	defer in.Close()
	out, err := os.CreateTemp(dir, "migrate-")
	if err != nil {
		return "", asDisk(err)
	}
	name := out.Name()
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, h), in)
	if err = errors.Join(err, out.Close()); err != nil {
		os.Remove(name)
		return "", asDisk(err)
	}
	if !bytes.Equal(h.Sum(nil), sum) {
		os.Remove(name)
		return "", ErrVerify
	}
	if err := os.Chmod(name, 0o700); err != nil {
		os.Remove(name)
		return "", asDisk(err)
	}
	return name, nil
}

// RunMigrate is the Deps.RunMigrate of operation: it runs "<file> migrate
// -node <node>" without a shell, with the account on the standard input and
// with an empty environment, and gives back the first maxMigrateOutput bytes
// of what the program printed. The account is never in argv, which every
// user of the machine can read (/proc/<pid>/cmdline), and never in the
// environment.
func RunMigrate(ctx context.Context, file, node string, in []byte) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, MigrateWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, file, "migrate", "-node", node)
	cmd.Stdin = bytes.NewReader(in)
	cmd.Env = []string{}
	var out headBuffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return string(out.b), err
}

// headBuffer keeps the first maxMigrateOutput bytes written to it and drops
// the rest without failing the writer: a program that prints a megabyte must
// not grow this, and must not be stopped by a broken pipe either.
type headBuffer struct{ b []byte }

func (h *headBuffer) Write(p []byte) (int, error) {
	if room := maxMigrateOutput - len(h.b); room > 0 {
		h.b = append(h.b, p[:min(room, len(p))]...)
	}
	return len(p), nil
}
