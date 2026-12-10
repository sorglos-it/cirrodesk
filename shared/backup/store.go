package backup

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// The folder of the runs of one machine, shared by controller and API: where a
// run is begun, how its parts and its index are written, which runs count and
// which may go. Everything inside the folder goes through an os.Root, so no
// name - and no link someone put into a share - leads out of it.

const (
	// Keep is how many complete runs stay at least, and KeepAge how old a run
	// must be before it may go: both, so that seven quick runs in a row (a
	// hijacked session needs no confirmation for a backup) cannot push every
	// good run out.
	Keep    = 7
	KeepAge = 7 * 24 * time.Hour
	// Reserve is what the device of the folder keeps free. A run that would
	// go below it does not start, and one that gets there while it writes is
	// stopped and removed: where the folder lies on the disk of the running
	// machine, a backup must not fill it.
	Reserve = 512 << 20
	// checkEvery is how often a part asks for the free space while it writes.
	checkEvery = 64 << 20
)

var (
	ErrRunExists = errors.New("backup: a run of this name is already there")
	ErrSpace     = errors.New("backup: not enough free space for the backup")
	ErrBusy      = errors.New("backup: another step holds the app or the backups on this machine")
	// ErrMoved: the folder at the path is no longer the one opened, most often
	// a NAS or a disk mounted over it after the start. Writing on would fill
	// the hidden folder on the system disk. Restart the program.
	ErrMoved = errors.New("backup: the backup folder was mounted or replaced after the start; restart the service")
)

// MovedText is ErrMoved for a person, on the command line and, as the
// sentence of an E_INTERNAL, in the list of the web interface (the API holds
// the same words in its closed list, reason.BackupMoved).
const MovedText = "Der Sicherungsordner wurde nach dem Start eingehängt oder ersetzt. Bitte den Dienst neu starten."

// Say is what a command line prints for err: the German sentence where a
// person can act on it, the error otherwise.
func Say(err error) string {
	if errors.Is(err, ErrMoved) {
		return MovedText
	}
	return err.Error()
}

// Free answers the free bytes of the device of dir. Tests replace it.
var Free = free

// Store is the folder of the runs of one machine.
type Store struct {
	root *os.Root
	k    Keys
	// Free answers the free bytes of the device of the folder. It is Free
	// unless a test sets another.
	Free func(dir string) (int64, error)
	dir  string
}

// OpenStore opens the folder dir, which must be there (ulh makes it).
func OpenStore(dir string, k Keys) (*Store, error) {
	if !k.valid() {
		return nil, ErrKey
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &Store{root: r, k: k, Free: Free, dir: dir}, nil
}

// Close closes the folder.
func (s *Store) Close() error { return s.root.Close() }

// Dir is the folder.
func (s *Store) Dir() string { return s.dir }

// Keys are the keys of the store.
func (s *Store) Keys() Keys { return s.k }

// lockFile is the lock of the folder; Complete passes it by, its name being
// no run.
const lockFile = ".lock"

// Lock takes the folder for one job, over every process of this machine: the
// controller and "cd-controller sicherung" of the timer share the folder and
// the temporary one. A second job gets ErrBusy; release gives it back.
func (s *Store) Lock() (release func(), err error) {
	if err := s.here(); err != nil {
		return nil, err
	}
	f, err := s.root.OpenFile(lockFile, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := flock(f); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

// here reports ErrMoved when the path names another folder than the one
// opened: the space and the device of the list are those of the path.
func (s *Store) here() error {
	opened, err := s.root.Stat(".")
	if err != nil {
		return err
	}
	now, err := os.Stat(s.dir)
	if err != nil || !os.SameFile(opened, now) {
		return ErrMoved
	}
	return nil
}

// Room checks that need more bytes fit and Reserve stays free.
func (s *Store) Room(need int64) error {
	f, err := s.Free(s.dir)
	if err != nil {
		return err
	}
	if f-need < Reserve {
		return fmt.Errorf("%w: %d MiB frei, gebraucht etwa %d MiB und %d MiB Reserve",
			ErrSpace, f>>20, need>>20, Reserve>>20)
	}
	return nil
}

// Run is a run being written.
type Run struct {
	s     *Store
	name  string
	parts []Part
}

// Begin makes the folder of a new run. A folder of that name is never reused:
// a backup written over an older one would be neither.
func (s *Store) Begin(run string) (*Run, error) {
	if !ValidRun(run) {
		return nil, ErrFormat
	}
	if err := s.root.Mkdir(run, 0o700); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return nil, ErrRunExists
		}
		return nil, err
	}
	return &Run{s: s, name: run}, nil
}

// Name is the name of the run.
func (r *Run) Name() string { return r.name }

// reserveWriter stops a part when the device gets below Reserve.
type reserveWriter struct {
	w       io.Writer
	s       *Store
	written int64
	next    int64
}

func (w *reserveWriter) Write(p []byte) (int, error) {
	if w.written >= w.next {
		if err := w.s.Room(0); err != nil {
			return 0, err
		}
		w.next = w.written + checkEvery
	}
	n, err := w.w.Write(p)
	w.written += int64(n)
	return n, err
}

// Part writes the file of one part: fill gets the writer of the plain text.
// The file is synced before Part answers; p says the part and what the index
// keeps of it besides its size.
func (r *Run) Part(h Header, p Part, fill func(io.Writer) error) error {
	h.Run = r.name
	name := r.name + "/" + FileOf(h.Part)
	f, err := r.s.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	rw := &reserveWriter{w: f, s: r.s}
	w, err := NewWriter(rw, r.s.k, h)
	if err != nil {
		return err
	}
	if err := fill(w); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		return err
	}
	p.Part, p.File, p.Size, p.AppVersion = h.Part, FileOf(h.Part), st.Size(), h.AppVersion
	r.parts = append(r.parts, p)
	return nil
}

// ReadmeFile is the note of a run for the person who finds the folder: what is
// in it and the way back. It holds no secret and nothing reads it.
const ReadmeFile = "LIESMICH.txt"

// Readme writes ReadmeFile into the run.
func (r *Run) Readme(text string) error {
	return r.s.root.WriteFile(r.name+"/"+ReadmeFile, []byte(text), 0o600)
}

// Finish writes the index, last: under a temporary name, synced, then renamed.
// Only now is the run complete.
func (r *Run) Finish(node, program string) error {
	b, err := EncodeIndex(r.s.k, Index{Node: node, Run: r.name, Program: program, Parts: r.parts})
	if err != nil {
		return err
	}
	tmp := r.name + "/" + IndexFile + ".tmp"
	f, err := r.s.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err := r.s.root.Rename(tmp, r.name+"/"+IndexFile); err != nil {
		return err
	}
	return r.s.syncDir(r.name)
}

// Abort removes the run. Only a run this process began is ever removed this
// way.
func (r *Run) Abort() error { return r.s.root.RemoveAll(r.name) }

// syncDir makes a rename durable. Windows cannot sync a directory and is no
// target of CirroDesk; there the call is left out.
func (s *Store) syncDir(name string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := s.root.Open(name)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// Complete answers the complete runs, newest first: a folder (not a link) with
// the name of a run and an index that holds under the keys of this store.
// Everything else in the folder is somebody else's and stays as it is.
func (s *Store) Complete() ([]Index, error) {
	if err := s.here(); err != nil {
		return nil, err
	}
	entries, err := fs.ReadDir(s.root.FS(), ".")
	if err != nil {
		return nil, err
	}
	var out []Index
	for _, e := range entries {
		idx, ok := s.complete(e.Name())
		if ok {
			out = append(out, idx)
		}
	}
	slices.SortFunc(out, func(a, b Index) int { return -compareRuns(a.Run, b.Run) })
	return out, nil
}

func compareRuns(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// complete reports whether name is a complete run, with its index.
func (s *Store) complete(name string) (Index, bool) {
	if !ValidRun(name) {
		return Index{}, false
	}
	st, err := s.root.Lstat(name)
	if err != nil || !st.IsDir() {
		return Index{}, false
	}
	f, err := s.root.Open(name + "/" + IndexFile)
	if err != nil {
		return Index{}, false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, MaxIndex+1))
	if err != nil {
		return Index{}, false
	}
	idx, err := ParseIndex(b, s.k)
	if err != nil || idx.Run != name {
		return Index{}, false
	}
	return idx, true
}

// AbortedAge is how long nothing in a run without an index may have changed
// before Prune removes it: a run that stopped with its process (a power cut,
// a kill) never removes itself.
const AbortedAge = 24 * time.Hour

// Prune removes the runs that may go: complete, older than KeepAge, and with at
// least Keep complete runs newer than they are (gone), and the runs that were
// begun and never finished (aborted). A run it cannot remove stops it not:
// failed counts those runs, and err joins every reason with its run.
func (s *Store) Prune(now time.Time) (gone, aborted []string, failed int, err error) {
	gone, failed, err = s.pruneComplete(now)
	entries, rerr := fs.ReadDir(s.root.FS(), ".")
	if rerr != nil {
		return gone, nil, failed, errors.Join(err, rerr)
	}
	for _, e := range entries {
		if !s.aborted(e.Name(), now) {
			continue
		}
		if rerr := s.root.RemoveAll(e.Name()); rerr != nil {
			failed++
			err = errors.Join(err, fmt.Errorf("%s: %w", e.Name(), rerr))
			continue
		}
		aborted = append(aborted, e.Name())
	}
	return gone, aborted, failed, err
}

// Tidy prunes once a run is complete and answers what the run's message says
// of it, each part beginning with ", ". An older run that cannot go fails no
// run, which is complete already: the message counts what stayed, and err
// says why, for the log.
func (s *Store) Tidy(now time.Time) (string, error) {
	gone, aborted, failed, err := s.Prune(now)
	var b strings.Builder
	if len(gone) > 0 {
		fmt.Fprintf(&b, ", %d ältere Sicherungen gelöscht", len(gone))
	}
	if len(aborted) > 0 {
		fmt.Fprintf(&b, ", %d abgebrochene Sicherungen entfernt", len(aborted))
	}
	switch {
	case failed > 0:
		fmt.Fprintf(&b, ", %d ältere ließen sich nicht aufräumen", failed)
	case err != nil: // the folder could not even be listed
		b.WriteString(", ältere ließen sich nicht aufräumen")
	}
	return b.String(), err
}

// aborted reports whether name is a run that was begun and never finished:
// a folder (not a link) with the name of a run and no index at all, in which
// nothing changed for AbortedAge. Whether an index holds is not asked: a
// folder with one that does not hold under these keys is somebody else's
// and stays.
func (s *Store) aborted(name string, now time.Time) bool {
	if !ValidRun(name) {
		return false
	}
	st, err := s.root.Lstat(name)
	if err != nil || !st.IsDir() || now.Sub(st.ModTime()) < AbortedAge {
		return false
	}
	if _, err := s.root.Lstat(name + "/" + IndexFile); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	// The youngest entry counts, not the folder: writing into a file that is
	// already there leaves the folder's time as it was. ReadDir's entries
	// answer Info with Lstat, and WalkDir goes into no link.
	young := false
	err = fs.WalkDir(s.root.FS(), name, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == name {
			return err
		}
		i, err := d.Info()
		if err != nil {
			return err
		}
		if now.Sub(i.ModTime()) < AbortedAge {
			young = true
			return fs.SkipAll
		}
		return nil
	})
	return err == nil && !young
}

// OpenText is the sentence every run of a folder that its group or others
// may write ends with (OpenToOthers).
const OpenText = "Achtung: Der Ordner ist für andere beschreibbar. Wer dort schreiben darf, kann Sicherungen löschen oder ersetzen."

// OpenToOthers reports whether the folder, the one opened and not whatever
// is at its path now, may be written by its group or by others. A NAS share
// often is; a backup there is said to be at risk, not refused.
func (s *Store) OpenToOthers() (bool, error) {
	st, err := s.root.Stat(".")
	if err != nil {
		return false, err
	}
	return st.Mode().Perm()&0o022 != 0, nil
}

// pruneComplete removes the complete runs Prune lets go, and goes on past
// one it cannot remove.
func (s *Store) pruneComplete(now time.Time) (gone []string, failed int, err error) {
	runs, err := s.Complete()
	if err != nil {
		return nil, 0, err
	}
	for i, idx := range runs {
		t, _ := time.Parse(RunLayout, idx.Run)
		if i < Keep || now.Sub(t) < KeepAge {
			continue
		}
		// Asked again right before: a run is removed only while it is still
		// one, so nothing that changed since the list goes with it.
		if _, ok := s.complete(idx.Run); !ok {
			continue
		}
		if rerr := s.root.RemoveAll(idx.Run); rerr != nil {
			failed++
			err = errors.Join(err, fmt.Errorf("%s: %w", idx.Run, rerr))
			continue
		}
		gone = append(gone, idx.Run)
	}
	return gone, failed, err
}

// OpenPart opens the file of part in a complete run and answers its entry of
// the index. The caller reads it with Open and compares the header.
func (s *Store) OpenPart(run, part string) (*os.File, Index, Part, error) {
	idx, ok := s.complete(run)
	if !ok {
		return nil, Index{}, Part{}, fmt.Errorf("die Sicherung %s ist nicht da oder nicht vollständig", run)
	}
	p, ok := idx.Find(part)
	if !ok {
		return nil, Index{}, Part{}, fmt.Errorf("die Sicherung %s enthält %s nicht", run, part)
	}
	f, err := s.root.Open(run + "/" + p.File)
	if err != nil {
		return nil, Index{}, Part{}, err
	}
	return f, idx, p, nil
}

// States of a Job.
const (
	JobRunning = "running"
	JobOK      = "ok"
	JobError   = "error"
)

// Job is a backup or a restore of one machine; core.BackupJob is this type.
type Job struct {
	Kind    string `json:"kind"`
	Run     string `json:"run"`
	App     string `json:"app,omitzero"`
	State   string `json:"state"`
	Message string `json:"message,omitzero"`
	Started int64  `json:"started"`
	Ended   int64  `json:"ended,omitzero"`
}

// Slot holds the one job a machine runs at a time, and the last one.
type Slot struct {
	mu   sync.Mutex
	job  Job
	busy bool
	seen bool
}

// Start runs fn in the background as job j. A second job while one runs is
// ErrBusy. fn answers the message that stays with the job.
func (s *Slot) Start(j Job, now func() time.Time, fn func() (string, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy {
		return ErrBusy
	}
	j.State, j.Started, j.Ended, j.Message = JobRunning, now().Unix(), 0, ""
	s.job, s.busy, s.seen = j, true, true
	go func() {
		msg, err := fn()
		s.mu.Lock()
		defer s.mu.Unlock()
		s.job.State, s.job.Message, s.job.Ended = JobOK, shown(msg), now().Unix()
		if err != nil {
			s.job.State, s.job.Message = JobError, shown(err.Error())
		}
		s.busy = false
	}()
	return nil
}

// shown makes msg a message the shell shows: it blanks every message that is
// not wire.ValidText of at most wire.MaxMessageText (core.js,
// softenBackupList), and a reason of errors.Join spans lines, a file name may
// hold anything. So every rune ValidText refuses, a byte of broken UTF-8 too,
// becomes a space, and a message too long is cut at a rune and ends with "…".
// A message that ends with OpenText keeps that sentence whole: it is cut
// before it.
func shown(msg string) string {
	msg = strings.Map(func(r rune) rune {
		if r == utf8.RuneError || !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, msg)
	if len(msg) <= wire.MaxMessageText {
		return msg
	}
	tail := ""
	if open := ". " + OpenText; strings.HasSuffix(msg, open) {
		tail, msg = open, strings.TrimSuffix(msg, open)
	}
	cut := wire.MaxMessageText - len(tail) - len("…")
	for !utf8.RuneStart(msg[cut]) {
		cut--
	}
	return msg[:cut] + "…" + tail
}

// Last answers the running or the last job.
func (s *Slot) Last() (Job, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.job, s.seen
}
