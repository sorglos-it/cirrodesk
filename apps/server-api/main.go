// Command cd-api is the API of CirroDesk: sessions, rights, forwarding.
//
// Three ways to start it, and no more:
//
//	cd-api                     run the API
//	cd-api join                join an installation and fetch its shared keys;
//	                           the join code comes over the standard input
//	cd-api migrate -node <id>  bring the database schema up to this release
//	cd-api backup <file>       write a copy of the database to <file>
//	cd-api anchor              root only: set the trust anchor outside the
//	                           database to the newest version in the database
//
// migrate is a subcommand of this program and not a library the controller
// calls: one runner over one schema (Verträge V1.2, Punkt 28). The controller
// starts it like any other program. It reads no api.json: the schema account
// comes on its standard input (config.ParseMigrate, P7 (a)).
package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/apitls"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/backup"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/dbopen"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/dbwait"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/join"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/journal"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/server"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/state"
	sbackup "github.com/sorglos-it/cirrodesk/shared/backup"
	"github.com/sorglos-it/cirrodesk/shared/config"

	// The database part of this installation. Blank, because nothing of this
	// program calls it: it registers the opener and the migrator with
	// classes/dbopen in its init, and that import is the whole decision that
	// THIS program carries the drivers and the migrations. Without the line
	// server.Build comes back with dbopen.ErrNoOpener and cd-api does not
	// start -- which is exactly what it did until this line existed.
	_ "github.com/sorglos-it/cirrodesk/apps/server-db/classes/register"
	"github.com/sorglos-it/cirrodesk/shared/tunnel"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// Version is set when building: -ldflags "-X main.Version=1.0.0".
var Version = "0.0.0-dev"

func main() { os.Exit(run(os.Args[1:])) }

// run is main with the exit code as a value, so a test can drive it.
func run(args []string) int {
	// Before anything else reads the call: the flag that once took the join
	// code is answered on its own, and its value is never looked at -- it may
	// be the code.
	if joinFlag(args) {
		fmt.Fprintln(os.Stderr, msgJoinFlag)
		return 2
	}
	args, cmd, arg, ok := subcommand(args)
	if !ok {
		return 2
	}
	fs := flag.NewFlagSet("cd-api", flag.ContinueOnError)
	// The flag package names a bad value in its message ("invalid boolean
	// value ... for -version"), and a join code pasted into the wrong place
	// would be that value. Its own lines go nowhere; ours name no word.
	fs.SetOutput(io.Discard)
	version := fs.Bool("version", false, "print the version and exit")
	path := fs.String("config", config.APIFile, "configuration file")
	node := fs.String("node", "", "migrate: node ID of the server that migrates, for the migration lock")
	if err := fs.Parse(args); err != nil {
		fmt.Fprintln(os.Stderr, msgUsage)
		return 2
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	// -node belongs to migrate and -config to everything else. Either one in
	// the wrong place is refused rather than ignored: "cd-api migrate -config
	// /etc/cd/api.json" would otherwise wait on a terminal for input the admin
	// never meant to give, and "-node" on a normal start would look like it
	// set something.
	switch {
	case cmd == "migrate" && (set["config"] || !set["node"]):
		fmt.Fprintln(os.Stderr, "cd-api: migrate liest keine Konfigurationsdatei. Aufruf: "+
			"cd-api migrate -node <Knoten-ID>, der Zugang zur Datenbank kommt über die Standardeingabe.")
		return 2
	case cmd != "migrate" && set["node"]:
		fmt.Fprintln(os.Stderr, "cd-api: -node gehört nur zu migrate")
		return 2
	}
	if *version {
		fmt.Printf("cd-api %s (contract %d)\n", Version, tunnel.Contract)
		return 0
	}
	// signal.NotifyContext is what makes SIGTERM a clean stop: systemd sends
	// it, the context ends, the listener takes no new request and the open
	// ones get server.ShutdownWait to finish. A second signal kills the
	// process, which is the operating system's business and not ours.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch {
	case cmd == "migrate":
		return migrate(ctx, *node, os.Stdin)
	case cmd == "backup":
		return backupRun(ctx, *path, arg)
	case cmd == "sicherung":
		return sicherungRun(ctx, *path)
	case cmd == "restore":
		return restoreRun(*path, arg)
	case cmd == "anchor":
		return anchorRun(ctx, *path)
	case cmd == "join":
		return joinRun(ctx, *path, os.Stdin)
	}
	return serve(ctx, *path)
}

// subcommand takes the one subcommand out of the arguments, wherever it
// stands, and gives the rest back for the flags.
//
// It is lifted out and not left to flag.FlagSet for one measured reason: that
// package stops at the first argument which is not a flag, so "cd-api
// migrate -config /etc/cd/other.json" would reach migrate with the DEFAULT
// configuration -- and that is a migration of the wrong database, silently.
// Anything other than one known subcommand is refused here rather than taken
// for "run the API".
func subcommand(args []string) (rest []string, cmd, arg string, ok bool) {
	rest = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "" || a[0] == '-' {
			rest = append(rest, a)
			// A flag that takes a value may carry it as the next argument,
			// and that value must not be read as a subcommand.
			if (a == "-config" || a == "--config" || a == "-node" || a == "--node") && i+1 < len(args) {
				i++
				rest = append(rest, args[i])
			}
			continue
		}
		// The one word that is not a flag and not the subcommand belongs to
		// "backup": the file it writes. It is an argument and not a flag
		// because it is not optional -- a backup without a target is not a
		// backup with a default but a question nobody asked. "migrate" takes
		// none, and a second word for either is refused rather than dropped:
		// "cd-api backup /mnt/a /mnt/b" would otherwise write one of the
		// two and say nothing about the other.
		//
		// Neither refusal names the word it refuses: a join code pasted onto
		// the command line ("cd-api join cd-join:...") is that word, and it
		// would go to the journal of the ulh run.
		switch {
		case cmd == "":
			if a != "migrate" && a != "backup" && a != "anchor" && a != "join" && a != "sicherung" && a != "restore" {
				fmt.Fprintln(os.Stderr, "cd-api: unbekannter Befehl. "+msgUsage)
				return nil, "", "", false
			}
			cmd = a
		case (cmd == "backup" || cmd == "restore") && arg == "":
			arg = a
		default:
			fmt.Fprintf(os.Stderr, "cd-api: zu viele Angaben hinter %s. %s\n", cmd, msgUsage)
			return nil, "", "", false
		}
	}
	// A target is required, and the refusal names the whole call: an admin who
	// typed "cd-api backup" has a backup plan in mind, and the worst answer
	// here is a default path they never see again.
	if cmd == "backup" && arg == "" {
		fmt.Fprintln(os.Stderr, "cd-api: backup braucht den Namen der Datei, die geschrieben werden soll: cd-api backup /pfad/sicherung.db")
		return nil, "", "", false
	}
	// restore takes the name of a run and nothing else: never a path.
	if cmd == "restore" && !sbackup.ValidRun(arg) {
		fmt.Fprintln(os.Stderr, "cd-api: restore braucht den Namen einer Sicherung in "+backup.Dir+", etwa 2026-12-06T121000Z")
		return nil, "", "", false
	}
	return rest, cmd, arg, true
}

// sicherungRun is cd-api sicherung: one run of this API's own SQLite into
// backup.Dir, for the nightly timer; the API may keep running.
func sicherungRun(ctx context.Context, path string) int {
	cfg, ok := load(path)
	if !ok {
		return 1
	}
	n, err := backup.Of(cfg, Version)
	if errors.Is(err, backup.ErrNotSQLite) {
		fmt.Println("Diese API hat keine eigene Datenbank (MariaDB): gesichert wird sie auf den Datenbankservern mit cd-controller sicherung.")
		return 0
	}
	if err != nil {
		slog.Error("die Sicherung kann nicht beginnen", "dir", backup.Dir, "error", err)
		return 1
	}
	run, msg, err := n.Run(ctx)
	if err != nil {
		slog.Error("die Sicherung ist fehlgeschlagen", "error", sbackup.Say(err))
		return 1
	}
	fmt.Printf("Sicherung %s geschrieben: %s.\n", run, msg)
	return 0
}

// restoreRun is cd-api restore <run>: the database of a run goes where none is.
// The API is stopped - a database file in place is never overwritten.
func restoreRun(path, run string) int {
	cfg, ok := load(path)
	if !ok {
		return 1
	}
	n, err := backup.Of(cfg, Version)
	if err != nil {
		slog.Error("das Zurückspielen kann nicht beginnen", "dir", backup.Dir, "error", err)
		return 1
	}
	if err := n.Restore(run, os.Stdout); err != nil {
		slog.Error("das Zurückspielen ist fehlgeschlagen", "error", err)
		return 1
	}
	return 0
}

// load reads api.json and says so in German when it cannot.
func load(path string) (*config.API, bool) {
	cfg, err := config.LoadAPI(path)
	if err != nil {
		slog.Error("die Konfiguration lässt sich nicht lesen", "file", path, "error", err)
		return nil, false
	}
	return cfg, true
}

// serve runs the API.
func serve(ctx context.Context, path string) int {
	cfg, ok := load(path)
	if !ok {
		return 1
	}
	slog.Info("cd-api starting", "version", Version, "node", cfg.Node, "listen", cfg.Listen)
	srv, err := server.Build(ctx, cfg, Version)
	if err != nil {
		slog.Error("die API kann nicht starten", "error", err)
		return 1
	}
	if err := srv.Run(ctx); err != nil {
		slog.Error("die API ist abgebrochen", "error", err)
		return 1
	}
	return 0
}

// migrate brings the schema up to date and prints what it did.
//
// The database account comes on in, in the form of "migrate" in
// controller.json, and never from a file of its own (P7 (a), decided
// 24.10.2026). Two reasons, both measured: a db node has no api.json, and on
// MariaDB the account in an api.json may not CREATE (docs/proxmox-sechs.md,
// Error 1142). The schema account therefore travels only through a pipe:
// the controller writes it there out of its own controller.json, ulh out of
// what the admin typed at the first install. Nothing of it is written to a
// log -- a failure names the category, not the input.
func migrate(ctx context.Context, node string, in io.Reader) int {
	if !wire.ValidName(node) {
		slog.Error("migrate braucht mit -node die Knoten-ID dieses Servers")
		return 2
	}
	b, err := io.ReadAll(io.LimitReader(in, config.MaxConfig+1))
	if err != nil {
		slog.Error("der Zugang zur Datenbank lässt sich nicht von der Standardeingabe lesen")
		return 1
	}
	cfg, err := config.ParseMigrate(b)
	clear(b)
	if err != nil {
		slog.Error("auf der Standardeingabe steht kein gültiger Zugang zur Datenbank; erwartet wird der Eintrag migrate aus controller.json")
		return 1
	}
	if err := dbopen.Migrate(ctx, *cfg, dbopen.OwnerOf(node), os.Stdout); err != nil {
		if errors.Is(err, dbopen.ErrNoMigrator) {
			slog.Error("dieses Programm wurde ohne die Datenbank-Migrationen gebaut")
			return 1
		}
		slog.Error("die Migration ist fehlgeschlagen", "error", err)
		return 1
	}
	return 0
}

// joinRun is cd-api join: it asks a running API of the installation to take
// this server in and waits for an admin to sign it into the trust list.
//
// api.json is already there when this runs -- the ulh script writes it first,
// with keys of its own -- but the shared keys in it are not yet the
// installation's. That is what this fetches, and the script writes them in.
//
// The join code comes over in, never as an argument: argv is in
// /proc/<pid>/cmdline for every user of the machine, for as long as the join
// waits for an admin, and the code is good for an hour. The configuration is
// read first, so a call that cannot run asks for nothing.
func joinRun(ctx context.Context, path string, in io.Reader) int {
	cfg, ok := load(path)
	if !ok {
		return 1
	}
	code, err := readJoinCode(in)
	if err != nil {
		slog.Error(msgJoinBadCode, "node", cfg.Node)
		return 1
	}
	host, err := apitls.Host(cfg.URL)
	if err != nil {
		slog.Error("die Adresse url in api.json ist keine Tunnel-Adresse", "error", err)
		return 1
	}
	// The pin the request carries has to be the pin of the key this server
	// will really answer with, so it comes from the same call the running
	// server uses and not from a second reading of its own.
	_, pin, err := apitls.Ensure(cfg.Cert, cfg.CertKey, host, time.Now())
	if err != nil {
		slog.Error("das TLS-Zertifikat der API lässt sich nicht anlegen oder lesen", "error", err)
		return 1
	}
	// The two long-term keys of this server go in as values, not as paths: the
	// request has to name the public halves of what api.json holds, because
	// that is what a trust.Node of kind API means (setup.publicKeys) and what
	// this server answers with once it runs. Both copies are cleared again as
	// soon as Run is through with them.
	noiseKey, signSeed := cfg.NoiseKey.Bytes(), cfg.SignKey.Bytes()
	defer func() { clear(noiseKey); clear(signSeed) }()
	err = join.Run(ctx, join.JoinConfig{
		Code: code, Node: cfg.Node, URL: cfg.URL, TLS: pin,
		NoiseKey: noiseKey, SignSeed: signSeed,
	})
	if err != nil {
		// The node ID is no secret and is the name the admin looks for in
		// the shell, so it goes with every failure line.
		slog.Error(joinFailure(err), "node", cfg.Node)
		return 1
	}
	return 0
}

// readJoinCode reads the one line that is the join code: at most
// tunnel.MaxPairCode bytes, ended by one "\n" or "\r\n" or by the end of the
// input. A longer line, or none, is no code, and the error says nothing of what
// came in. What was read is cleared again; the string handed on is the one
// copy that stays, and join.Run needs it as a string.
func readJoinCode(in io.Reader) (string, error) {
	// Two bytes over the bound for the line end. bufio and not ReadAll: at a
	// terminal the line arrives with Enter, and ReadAll would wait for an
	// end of input the admin does not know to type.
	r := bufio.NewReaderSize(io.LimitReader(in, tunnel.MaxPairCode+2), tunnel.MaxPairCode+2)
	line, err := r.ReadSlice('\n')
	defer clear(line)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", tunnel.ErrJoinCode
	}
	code := bytes.TrimSuffix(bytes.TrimSuffix(line, []byte("\n")), []byte("\r"))
	if len(code) == 0 || len(code) > tunnel.MaxPairCode {
		return "", tunnel.ErrJoinCode
	}
	return string(code), nil
}

// joinFlag reports whether the call still carries -join, the flag that once
// took the join code. It reads the names of the words, never their values.
func joinFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if len(a) < 2 || a[0] != '-' {
			continue // subcommand looks for flags behind words too
		}
		if name, _, _ := strings.Cut(strings.TrimPrefix(a[1:], "-"), "="); name == "join" {
			return true
		}
	}
	return false
}

// What a failed join says, one line per CATEGORY of join.Run, and each of
// them says what to do next. None names a value: not the address of the
// issuing API, not the path of a key file, not the code and no answer of a
// server. The line before them was
//
//	slog.Error("der Beitritt ist fehlgeschlagen", "error", err)
//
// and measured on 17.10.2026 the error behind it read "Post
// \"https://.../tunnel/join?secret=d5En6nQB...\": dial tcp ..." -- the
// address AND the base64url of the SHA-256 of the one-time secret, into the
// journal of this machine. A second one answered a key that could not be
// written with the path of that key file. join.Run keeps both to itself now;
// these lines are what is left to say.
const (
	msgJoinFlag      = "Der Beitrittscode wird nicht mehr in der Kommandozeile übergeben. Bitte cd-api join aufrufen und den Code über die Standardeingabe geben, zum Beispiel aus ulh."
	msgUsage         = "Aufruf: cd-api [-config <Datei>] [join | backup <Datei> | anchor | sicherung | restore <Lauf>], cd-api migrate -node <Knoten-ID> oder cd-api -version."
	msgJoinFailed    = "Der Beitritt ist gescheitert. Bitte einen neuen Beitrittscode in CirroDesk erzeugen und es noch einmal versuchen."
	msgJoinNothing   = "Der Beitritt wurde nicht abgeschickt: dieser Server passt mit seinen eigenen Angaben nicht zu einem Beitritt. Bitte die Einrichtung dieses Servers mit ulh wiederholen. Der Beitrittscode ist noch gültig."
	msgJoinBadCode   = "Kein gültiger Beitrittscode. Bitte den Code aus CirroDesk vollständig einfügen und es noch einmal versuchen."
	msgJoinNoAnswer  = "Die API hat nicht geantwortet. Bitte prüfen, ob der erste Server von CirroDesk läuft und von hier aus erreichbar ist, dann noch einmal versuchen. Der Beitrittscode ist noch gültig."
	msgJoinTooSlow   = "Die API hat nicht rechtzeitig geantwortet. Bitte in ein paar Minuten noch einmal versuchen. Ob der Beitrittscode dabei verbraucht wurde, lässt sich von hier aus nicht sagen; falls es wieder scheitert, einen neuen erzeugen."
	msgJoinWrongAPI  = "Es hat ein anderer Server geantwortet als der, den der Beitrittscode nennt. Bitte nicht wiederholen: in CirroDesk einen neuen Beitrittscode erzeugen und, wenn es wieder geschieht, das Netz dieses Servers prüfen."
	msgJoinRefused   = "Die API hat den Beitrittscode abgelehnt. Er ist wahrscheinlich schon benutzt oder abgelaufen. Bitte in CirroDesk einen neuen erzeugen und diesen einfügen."
	msgJoinNameWaits = "Unter dem Namen dieses Servers wartet in CirroDesk schon ein anderer Beitritt. Bitte dort nachsehen, welcher Server das ist: diesen Server unter einem anderen Namen neu einrichten, oder den wartenden zuerst annehmen oder verwerfen. Der Beitrittscode ist noch gültig."
	msgJoinSecret    = "Ein Schlüssel dieses Servers ließ sich nicht speichern. Bitte Platz und Rechte auf diesem Server prüfen und den Beitritt mit einem neuen Beitrittscode wiederholen."
	// Nobody signed the server in. Nothing is lost and nothing is spent: the
	// request stands in the API and waits for an administrator.
	msgJoinNotListed = "Innerhalb einer Stunde hat niemand diesen Server in die Vertrauensliste eingetragen. Bitte als Administrator bei CirroDesk anmelden, diesen Server dort eintragen und den Beitritt danach noch einmal aufrufen."
)

// joinFailure picks the line for what join.Run came back with. It asks the
// categories and never the text, and a failure that is none of them gets the
// cautious line -- an unknown failure may well have spent the code.
func joinFailure(err error) string {
	switch {
	case errors.Is(err, join.ErrJoinInput):
		return msgJoinNothing
	case errors.Is(err, tunnel.ErrJoinCode):
		return msgJoinBadCode
	case errors.Is(err, join.ErrJoinNoAnswer):
		return msgJoinNoAnswer
	case errors.Is(err, join.ErrJoinTooSlow):
		return msgJoinTooSlow
	case errors.Is(err, join.ErrJoinWrongAPI):
		return msgJoinWrongAPI
	case errors.Is(err, join.ErrJoinNameWaits):
		return msgJoinNameWaits
	case errors.Is(err, join.ErrJoinRefused):
		return msgJoinRefused
	case errors.Is(err, join.ErrJoinSecret):
		return msgJoinSecret
	case errors.Is(err, join.ErrJoinTimeout):
		return msgJoinNotListed
	}
	return msgJoinFailed
}

// backupRun is cd-api backup <file>. It writes a copy of the database this
// configuration names and then says the one sentence the file itself cannot.
//
// THAT SENTENCE IS THE POINT OF THIS FUNCTION as much as the copy is. The
// file is encrypted with db.key of api.json, and nothing of that key is in
// it. A backup kept without the key opens on no machine, ever, by anybody --
// and a plan that keeps only the database is exactly what an admin builds who
// was never told. It is printed to stdout, after the copy and not before, so
// it is read as what happened and not as advice that might apply.
//
// The key itself is NOT printed, and not the path it came from either: a
// backup run goes into a journal, a report and a screen somebody photographs.
// What is named is the file to keep beside the copy, which is api.json, and
// that path the admin already has -- it is the -config they just typed.
func backupRun(ctx context.Context, path, target string) int {
	cfg, ok := load(path)
	if !ok {
		return 1
	}
	if err := dbopen.Backup(ctx, cfg.DB, target); err != nil {
		if errors.Is(err, dbopen.ErrNoBackuper) {
			slog.Error("dieses Programm wurde ohne den Datenbankteil gebaut, es kann nicht sichern")
			return 1
		}
		slog.Error("die Sicherung ist fehlgeschlagen", "error", err)
		return 1
	}
	fmt.Printf("Die Sicherung liegt in %s.\n", target)
	fmt.Printf("WICHTIG: Diese Datei ist verschlüsselt, und der Schlüssel steht NICHT darin.\n"+
		"Er steht in %s. Ohne diese Konfiguration lässt sich die Sicherung auf keinem\n"+
		"Rechner mehr öffnen - von niemandem, auch nicht von CirroDesk. Bewahren Sie\n"+
		"beide Dateien auf, und den Schlüssel an einem anderen Ort als die Sicherung.\n", path)
	return 0
}

// anchorRun is cd-api anchor, the way back of A29 (E). After a backup of the
// database was put back, the trust anchor outside it (config.AnchorFile) can
// name a version the database no longer holds, and every API of this server
// answers E_NOT_SET_UP. This sets the anchor onto the newest version in the
// database, once that list verified from version 1 on (state.ResetAnchor), and
// says so in the journal: which file, from which version to which.
//
// Root's step and nobody else's, said here before anything is opened: the
// file decides which trust list the APIs of this server take, and the refusal
// of the file system would come later and name less. os.Geteuid is -1 on
// windows, so it refuses there as well.
//
// A journal that does not answer does not undo the step: the anchor is set by
// then, and a way back that fails over its own record is the wall this step is
// for. The line goes to stdout either way, and stderr says it missed the
// journal.
func anchorRun(ctx context.Context, path string) int {
	if os.Geteuid() != 0 {
		fmt.Fprintln(os.Stderr, "cd-api: anchor darf nur root aufrufen.")
		return 1
	}
	cfg, ok := load(path)
	if !ok {
		return 1
	}
	// As server.Build opens it, and for its reasons: the deadline of the
	// start, and no error text, which may carry the address of the database.
	octx, ocancel := dbwait.Start(ctx)
	db, err := dbopen.Open(octx, cfg.DB, dbopen.OwnerOf(cfg.Node))
	ocancel()
	if err != nil {
		slog.Error("die Datenbank ist nicht erreichbar; der Anker bleibt, wie er war")
		return 1
	}
	defer db.Close()
	s := state.New(cfg, db, nil, nil)
	was := "keine lesbare Datei"
	if a, err := config.LoadAnchor(s.AnchorPath()); err == nil {
		was = fmt.Sprintf("Fassung %d, %s", a.Seq, tunnel.Fingerprint(a.Hash))
	}
	a, err := s.ResetAnchor(ctx)
	if errors.Is(err, state.ErrNoTrust) {
		slog.Error("in der Datenbank steht keine Vertrauensliste, auf die der Anker zeigen könnte; er bleibt, wie er war. "+
			"Ist die Datenbank leer, ist die Ersteinrichtung der Weg: sie setzt den Anker selbst.",
			"file", s.AnchorPath())
		return 1
	}
	if err != nil {
		slog.Error("die Vertrauensliste in der Datenbank hält der Prüfung nicht stand, oder die Datei lässt sich nicht schreiben; der Anker bleibt, wie er war",
			"file", s.AnchorPath(), "error", err)
		return 1
	}
	line := fmt.Sprintf("Der Vertrauensanker %s steht jetzt auf Fassung %d, %s (vorher: %s); gesetzt mit cd-api anchor.",
		s.AnchorPath(), a.Seq, tunnel.Fingerprint(a.Hash), was)
	if err := journal.Notice(line); err != nil {
		fmt.Fprintln(os.Stderr, "cd-api: der Eintrag ins Journal ist nicht gelungen; die Zeile darunter ist alles, was davon bleibt.")
	}
	fmt.Println(line)
	// A running API keeps the list it holds in memory (state.Trust) and does
	// not read the file again, so the step takes hold with the next start.
	fmt.Println("Starten Sie cd-api danach neu (systemctl restart cd-api), damit der Dienst die Liste neu liest.")
	return 0
}
