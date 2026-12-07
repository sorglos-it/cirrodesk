package backup

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sorglos-it/cirrodesk/shared/wire"
)

func newStore(t *testing.T, free int64) *Store {
	t.Helper()
	s, err := OpenStore(t.TempDir(), keys(t, 1))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	s.Free = func(string) (int64, error) { return free, nil }
	return s
}

func writeRun(t *testing.T, s *Store, at time.Time) string {
	t.Helper()
	r, err := s.Begin(RunName(at))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Part(Header{Node: node1, Part: PartState}, Part{}, func(w io.Writer) error {
		_, err := w.Write([]byte("state"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.Finish(node1, "cd-controller 1.2.3"); err != nil {
		t.Fatal(err)
	}
	return r.Name()
}

func TestARunIsCompleteOnlyWithItsIndex(t *testing.T) {
	s := newStore(t, 1<<40)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	done := writeRun(t, s, now)
	if _, err := s.Begin(done); !errors.Is(err, ErrRunExists) {
		t.Fatalf("a run of the same name: %v", err)
	}
	// A run cut off before its index, one with an index of another key, a
	// folder of another name and a link named like a run: none of them count.
	if _, err := s.Begin(RunName(now.Add(time.Second))); err != nil {
		t.Fatal(err)
	}
	other, err := OpenStore(s.Dir(), keys(t, 2))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	other.Free = s.Free
	writeRun(t, other, now.Add(2*time.Second))
	os.Mkdir(filepath.Join(s.Dir(), "fremd"), 0o700)
	link := RunName(now.Add(3 * time.Second))
	if err := os.Symlink(filepath.Join(s.Dir(), done), filepath.Join(s.Dir(), link)); err != nil {
		t.Log("no symlink on this system:", err)
	}
	runs, err := s.Complete()
	if err != nil || len(runs) != 1 || runs[0].Run != done {
		t.Fatalf("complete runs %v, %v", runs, err)
	}
	f, _, p, err := s.OpenPart(done, PartState)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st, _ := f.Stat()
	var out bytes.Buffer
	if _, err := Open(f, st.Size(), s.Keys(), func(h Header) error {
		if !h.Same(Header{Version: Version, Node: node1, Part: PartState, Run: done}) {
			return ErrHeader
		}
		return nil
	}, &out); err != nil || out.String() != "state" || p.Size != st.Size() {
		t.Fatalf("%v %q %d", err, out.String(), p.Size)
	}
}

func TestPruneKeepsSevenAndAWeek(t *testing.T) {
	s := newStore(t, 1<<40)
	start := time.Date(2026, 11, 1, 3, 0, 0, 0, time.UTC)
	var runs []string
	for i := range 10 {
		runs = append(runs, writeRun(t, s, start.Add(time.Duration(i)*24*time.Hour)))
	}
	// Ten runs, but the oldest is not a week old yet: none goes.
	gone, _, _, err := s.Prune(start.Add(6 * 24 * time.Hour))
	if err != nil || len(gone) != 0 {
		t.Fatalf("within a week: removed %v, %v", gone, err)
	}
	gone, _, _, err = s.Prune(start.Add(30 * 24 * time.Hour))
	if err != nil || len(gone) != 3 || gone[0] != runs[2] {
		t.Fatalf("a month later: removed %v, %v", gone, err)
	}
	left, _ := s.Complete()
	if len(left) != Keep {
		t.Fatalf("%d runs left", len(left))
	}
}

func TestQuickRunsDoNotPushTheGoodOnesOut(t *testing.T) {
	s := newStore(t, 1<<40)
	old := time.Date(2026, 11, 1, 3, 0, 0, 0, time.UTC)
	good := writeRun(t, s, old)
	now := old.Add(30 * 24 * time.Hour)
	for i := range 6 {
		writeRun(t, s, now.Add(time.Duration(i)*time.Second))
	}
	// Seven runs, the good one old: it stays, because only six are newer.
	if gone, _, _, _ := s.Prune(now); len(gone) != 0 {
		t.Fatalf("removed %v", gone)
	}
	writeRun(t, s, now.Add(time.Minute))
	// Now seven newer ones exist and the good one is older than a week: it may
	// go - which is why seven fast runs alone still need a week to do harm.
	if gone, _, _, _ := s.Prune(now); len(gone) != 1 || gone[0] != good {
		t.Fatalf("removed %v", gone)
	}
}

// age sets the time of every entry of the run folder and then of the folder
// itself, which writing an entry would change again.
func age(t *testing.T, s *Store, run string, at time.Time) {
	t.Helper()
	dir := filepath.Join(s.Dir(), run)
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range es {
		if err := os.Chtimes(filepath.Join(dir, e.Name()), at, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chtimes(dir, at, at); err != nil {
		t.Fatal(err)
	}
}

// A run that stopped with its process has no index and never removes itself:
// Prune removes it once nothing in it changed for a day. What has an index,
// even one of other keys, what still changes and what is no run's folder
// stays.
func TestPruneRemovesAbortedRuns(t *testing.T) {
	s := newStore(t, 1<<40)
	now := time.Now()
	old := now.Add(-AbortedAge - time.Hour)
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	begin := func(i int, part, tmp bool) string {
		r, err := s.Begin(RunName(at.Add(time.Duration(i) * time.Second)))
		if err != nil {
			t.Fatal(err)
		}
		if part {
			if err := r.Part(Header{Node: node1, Part: PartState}, Part{}, func(w io.Writer) error {
				_, err := w.Write([]byte("state"))
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
		if tmp {
			if err := os.WriteFile(filepath.Join(s.Dir(), r.Name(), IndexFile+".tmp"), []byte("halb"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return r.Name()
	}
	cut := begin(1, true, true) // stopped while the index was written
	empty := begin(2, false, false)
	young := begin(3, true, false) // begun an hour ago
	// Begun just now and nothing written yet: only the folder's own time
	// says it is young.
	youngEmpty := begin(8, false, false)
	youngEntry := begin(4, true, false)
	for _, r := range []string{cut, empty, youngEntry} {
		age(t, s, r, old)
	}
	age(t, s, young, now.Add(-time.Hour))
	// Ordner mit jungem Eintrag: the part was written to just now, the folder
	// did not change by it.
	if err := os.Chtimes(filepath.Join(s.Dir(), youngEntry, FileOf(PartState)), now, now); err != nil {
		t.Fatal(err)
	}
	// Ordner mit Index unter fremdem Schluessel: a complete run of other keys.
	other, err := OpenStore(s.Dir(), keys(t, 2))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	other.Free = s.Free
	foreign := writeRun(t, other, at.Add(5*time.Second))
	age(t, s, foreign, old)
	mine := writeRun(t, s, at.Add(6*time.Second))
	age(t, s, mine, old)
	if err := os.Mkdir(filepath.Join(s.Dir(), "fremd"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(s.Dir(), "fremd"), old, old); err != nil {
		t.Fatal(err)
	}
	link := RunName(at.Add(7 * time.Second))
	// To an old folder without an index that stays: followed, the link would
	// look like an aborted run. Relative, since os.Root follows no absolute
	// link at all.
	linked := os.Symlink("fremd", filepath.Join(s.Dir(), link)) == nil
	if !linked {
		t.Log("no symlink on this system")
	}

	gone, aborted, failed, err := s.Prune(now)
	if err != nil || len(gone) != 0 || failed != 0 {
		t.Fatalf("complete runs removed %v, %d failed, %v", gone, failed, err)
	}
	if len(aborted) != 2 || aborted[0] != cut || aborted[1] != empty {
		t.Fatalf("aborted runs removed %v, want %s and %s", aborted, cut, empty)
	}
	for _, r := range []string{young, youngEmpty, youngEntry, foreign, mine, "fremd"} {
		if st, err := os.Lstat(filepath.Join(s.Dir(), r)); err != nil || !st.IsDir() {
			t.Errorf("%s did not stay: %v", r, err)
		}
	}
	if st, err := os.Lstat(filepath.Join(s.Dir(), link)); linked && (err != nil || st.Mode()&os.ModeSymlink == 0) {
		t.Errorf("the link %s did not stay: %v", link, err)
	}
}

// What Prune cannot read stays: an old run with a folder in it that cannot
// be listed, and one whose index cannot be asked for. Only "not there" is no
// index, and a walk that stopped is no answer.
func TestPruneLeavesWhatItCannotRead(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs modes that keep the owner out: not on Windows, not as root")
	}
	s := newStore(t, 1<<40)
	now := time.Now()
	old := now.Add(-AbortedAge - time.Hour)
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	unlisted, unasked := RunName(at), RunName(at.Add(time.Second))
	for _, r := range []string{unlisted, unasked} {
		if _, err := s.Begin(r); err != nil {
			t.Fatal(err)
		}
	}
	sub := filepath.Join(s.Dir(), unlisted, "zu")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	age(t, s, unlisted, old)
	age(t, s, unasked, old)
	// Modes after the times: a chmod changes no mtime. Given back before
	// t.TempDir removes the folder.
	t.Cleanup(func() {
		os.Chmod(sub, 0o700)
		os.Chmod(filepath.Join(s.Dir(), unasked), 0o700)
	})
	if err := os.Chmod(sub, 0); err != nil { // WalkDir cannot list it
		t.Fatal(err)
	}
	// Listed but not searched: Lstat of the index is EACCES, not ErrNotExist.
	if err := os.Chmod(filepath.Join(s.Dir(), unasked), 0o600); err != nil {
		t.Fatal(err)
	}
	gone, aborted, failed, err := s.Prune(now)
	if err != nil || len(gone) != 0 || len(aborted) != 0 || failed != 0 {
		t.Fatalf("removed %v and %v, %d failed, %v", gone, aborted, failed, err)
	}
	for _, r := range []string{unlisted, unasked} {
		if _, err := os.Lstat(filepath.Join(s.Dir(), r)); err != nil {
			t.Errorf("%s did not stay: %v", r, err)
		}
	}
}

// A run Prune cannot remove stops it not (K1): the others still go, failed
// counts what stayed and err names each with its reason. Tidy turns that into
// the part of a run's message, which fails no run.
func TestPruneGoesOnPastWhatItCannotRemove(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs modes that keep the owner out: not on Windows, not as root")
	}
	s := newStore(t, 1<<40)
	now := time.Now()
	start := now.Add(-40 * 24 * time.Hour)
	var runs []string
	for i := range Keep + 2 {
		runs = append(runs, writeRun(t, s, start.Add(time.Duration(i)*24*time.Hour)))
	}
	// Two runs without an index, a day old: one of them stays put.
	at := start.Add(-24 * time.Hour)
	stuck, cut := RunName(at), RunName(at.Add(time.Second))
	for _, r := range []string{stuck, cut} {
		if _, err := s.Begin(r); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(s.Dir(), r, "part"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		age(t, s, r, now.Add(-AbortedAge-time.Hour))
	}
	// Readable but not writable: nothing in them can be unlinked. Given back
	// before t.TempDir removes the folder. Complete answers the newest first,
	// so runs[1] is met before runs[0], which must still go.
	for _, r := range []string{runs[1], stuck} {
		dir := filepath.Join(s.Dir(), r)
		t.Cleanup(func() { os.Chmod(dir, 0o700) })
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
	}
	gone, aborted, failed, err := s.Prune(now)
	if len(gone) != 1 || gone[0] != runs[0] || len(aborted) != 1 || aborted[0] != cut || failed != 2 {
		t.Fatalf("removed %v and %v, %d failed", gone, aborted, failed)
	}
	if !errors.Is(err, fs.ErrPermission) || !strings.Contains(err.Error(), runs[1]+": ") ||
		!strings.Contains(err.Error(), stuck+": ") {
		t.Fatalf("the reasons do not name both runs: %v", err)
	}
	for _, r := range []string{runs[1], stuck} {
		if _, err := os.Lstat(filepath.Join(s.Dir(), r)); err != nil {
			t.Errorf("%s: %v", r, err)
		}
	}
	msg, err := s.Tidy(now)
	if msg != ", 2 ältere ließen sich nicht aufräumen" || err == nil {
		t.Fatalf("tidy: %q, %v", msg, err)
	}
}

// A folder Prune cannot even list leaves nothing to count: Tidy still says
// that older runs stayed, and hands on why.
func TestTidySaysWhenItCannotList(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs modes that keep the owner out: not on Windows, not as root")
	}
	s := newStore(t, 1<<40)
	dir := s.Dir()
	t.Cleanup(func() { os.Chmod(dir, 0o700) }) // before t.TempDir removes it
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	msg, err := s.Tidy(time.Now())
	if msg != ", ältere ließen sich nicht aufräumen" || !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("%q, %v", msg, err)
	}
}

func TestTidySaysWhatItRemoved(t *testing.T) {
	s := newStore(t, 1<<40)
	now := time.Now()
	start := now.Add(-40 * 24 * time.Hour)
	for i := range Keep + 2 {
		writeRun(t, s, start.Add(time.Duration(i)*24*time.Hour))
	}
	cut := RunName(start.Add(-24 * time.Hour))
	if _, err := s.Begin(cut); err != nil {
		t.Fatal(err)
	}
	age(t, s, cut, now.Add(-AbortedAge-time.Hour))
	msg, err := s.Tidy(now)
	if msg != ", 2 ältere Sicherungen gelöscht, 1 abgebrochene Sicherungen entfernt" || err != nil {
		t.Fatalf("%q, %v", msg, err)
	}
	if msg, err := s.Tidy(now); msg != "" || err != nil {
		t.Fatalf("nothing left to remove: %q, %v", msg, err)
	}
}

// OpenToOthers looks at the mode of the opened folder: a group or others that
// may write into it could replace or remove runs.
func TestOpenToOthers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no modes for group and others")
	}
	for _, c := range []struct {
		mode os.FileMode
		want bool
	}{{0o700, false}, {0o750, false}, {0o770, true}, {0o707, true}} {
		dir := filepath.Join(t.TempDir(), "runs")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, c.mode); err != nil {
			t.Fatal(err)
		}
		s, err := OpenStore(dir, keys(t, 1))
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.OpenToOthers()
		s.Close()
		if err != nil || got != c.want {
			t.Errorf("%v: %v, %v, want %v", c.mode, got, err, c.want)
		}
	}
}

func TestReserve(t *testing.T) {
	s := newStore(t, Reserve+10)
	if err := s.Room(100); !errors.Is(err, ErrSpace) {
		t.Fatalf("room: %v", err)
	}
	if err := s.Room(5); err != nil {
		t.Fatalf("room for 5: %v", err)
	}
	// The device fills while a part is written: the part stops.
	var free int64 = Reserve + checkEvery*2
	s.Free = func(string) (int64, error) { return free, nil }
	r, err := s.Begin(RunName(time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	err = r.Part(Header{Node: node1, Part: PartState}, Part{}, func(w io.Writer) error {
		chunk := make([]byte, 1<<20)
		for range 200 {
			if _, err := w.Write(chunk); err != nil {
				return err
			}
			free -= 1 << 20
		}
		return nil
	})
	if !errors.Is(err, ErrSpace) {
		t.Fatalf("a part that fills the disk: %v", err)
	}
	if err := r.Abort(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.Dir(), r.Name())); !os.IsNotExist(err) {
		t.Fatalf("the run is still there: %v", err)
	}
}

func TestOneJobAtATime(t *testing.T) {
	var s Slot
	now := func() time.Time { return time.Unix(1796558600, 0) }
	release := make(chan struct{})
	if err := s.Start(Job{Kind: "backup", Run: "r"}, now, func() (string, error) {
		<-release
		return "", errors.New("kaputt")
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Start(Job{Kind: "backup"}, now, func() (string, error) { return "", nil }); !errors.Is(err, ErrBusy) {
		t.Fatalf("second job: %v", err)
	}
	if j, _ := s.Last(); j.State != JobRunning {
		t.Fatalf("state %s", j.State)
	}
	close(release)
	for range 1000 {
		if j, _ := s.Last(); j.State != JobRunning {
			if j.State != JobError || j.Message != "kaputt" || j.Ended == 0 {
				t.Fatalf("%+v", j)
			}
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the job did not end")
}

// finish runs fn as a job of a fresh slot and answers the job once it ended.
func finish(t *testing.T, fn func() (string, error)) Job {
	t.Helper()
	var s Slot
	if err := s.Start(Job{Kind: "backup", Run: "r"}, time.Now, fn); err != nil {
		t.Fatal(err)
	}
	for range 1000 {
		if j, _ := s.Last(); j.State != JobRunning {
			return j
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the job did not end")
	return Job{}
}

// The shell blanks a message that is not wire.ValidText of at most
// wire.MaxMessageText, so a job's message always is, whichever way it ended.
func TestAJobsMessageIsShown(t *testing.T) {
	shell := func(t *testing.T, j Job) {
		t.Helper()
		if !wire.ValidText(j.Message, wire.MaxMessageText) {
			t.Fatalf("the shell does not show %q (%d bytes)", j.Message, len(j.Message))
		}
	}
	t.Run("an error with a file name of a line break and 300 bytes", func(t *testing.T) {
		name := strings.Repeat("x", 150) + "\n" + strings.Repeat("y", 149)
		j := finish(t, func() (string, error) {
			return "", fmt.Errorf("%s: %w", name, fs.ErrPermission)
		})
		shell(t, j)
		if j.State != JobError || !strings.HasPrefix(j.Message, strings.Repeat("x", 150)+" y") ||
			!strings.HasSuffix(j.Message, "…") {
			t.Fatalf("%+v", j)
		}
	})
	t.Run("a run of numbers near int64 that ends with the warning", func(t *testing.T) {
		const big = math.MaxInt64
		msg := fmt.Sprintf("%d Teile gesichert, %d ältere Sicherungen gelöscht, %d abgebrochene Sicherungen entfernt, "+
			"%d ältere ließen sich nicht aufräumen", big, big, big, big) + ". " + OpenText
		j := finish(t, func() (string, error) { return msg, nil })
		shell(t, j)
		if j.State != JobOK || !strings.HasPrefix(j.Message, fmt.Sprint(big)+" Teile gesichert") ||
			!strings.HasSuffix(j.Message, "…. "+OpenText) {
			t.Fatalf("%+v", j)
		}
	})
	t.Run("broken UTF-8", func(t *testing.T) {
		j := finish(t, func() (string, error) { return "", errors.New("Datei \xff\xfe.txt fehlt") })
		shell(t, j)
		if j.Message != "Datei   .txt fehlt" {
			t.Fatalf("%q", j.Message)
		}
	})
}

func TestShown(t *testing.T) {
	open := ". " + OpenText
	umlauts := strings.Repeat("ä", 200) // 400 bytes, no rune may be split
	for _, c := range []struct{ in, want string }{
		{"", ""},
		{"3 Teile gesichert", "3 Teile gesichert"},
		{"a\tb\r\nc d​e\x00", "a b  c d e "},
		{strings.Repeat("a", wire.MaxMessageText), strings.Repeat("a", wire.MaxMessageText)},
		{strings.Repeat("a", wire.MaxMessageText+1), strings.Repeat("a", wire.MaxMessageText-3) + "…"},
		{umlauts, strings.Repeat("ä", 126) + "…"},
		{"x" + umlauts, "x" + strings.Repeat("ä", 126) + "…"},
		{umlauts + open, strings.Repeat("ä", (wire.MaxMessageText-len(open)-3)/2) + "…" + open},
		{"kurz" + open, "kurz" + open},
		// Only a sentence at the very end is the warning.
		{open + strings.Repeat("a", 200), (open + strings.Repeat("a", 200))[:wire.MaxMessageText-3] + "…"},
	} {
		got := shown(c.in)
		if got != c.want {
			t.Errorf("%q: %q, want %q", c.in, got, c.want)
		}
		if c.in != "" && !wire.ValidText(got, wire.MaxMessageText) {
			t.Errorf("%q: %q is not shown", c.in, got)
		}
	}
}

func FuzzShown(f *testing.F) {
	for _, s := range []string{"", "a\nb", "\xff\xfe", strings.Repeat("ä", 200), strings.Repeat("a", 300) + ". " + OpenText} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		got := shown(in)
		if in == "" {
			if got != "" {
				t.Fatalf("%q", got)
			}
			return
		}
		if !wire.ValidText(got, wire.MaxMessageText) {
			t.Fatalf("%q: %q (%d bytes)", in, got, len(got))
		}
		if open := ". " + OpenText; strings.HasSuffix(in, open) && !strings.HasSuffix(got, open) {
			t.Fatalf("%q lost the warning: %q", in, got)
		}
	})
}

func TestOneJobPerFolder(t *testing.T) {
	s := newStore(t, 1<<40)
	release, err := s.Lock()
	if err != nil {
		t.Fatal(err)
	}
	// Another process opens the folder for itself.
	other, err := OpenStore(s.Dir(), s.Keys())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err := other.Lock(); runtime.GOOS == "linux" && !errors.Is(err, ErrBusy) {
		t.Fatalf("a second job: %v", err)
	}
	release()
	again, err := other.Lock()
	if err != nil {
		t.Fatalf("after release: %v", err)
	}
	again()
	if runs, _ := s.Complete(); len(runs) != 0 {
		t.Fatalf("the lock counts as a run: %v", runs)
	}
}

// A disk mounted over the folder after the start: the open folder is the
// hidden one below, and writing on would fill the system disk.
func TestAFolderReplacedAfterTheStartIsRefused(t *testing.T) {
	s := newStore(t, 1<<40)
	hidden := s.Dir() + ".alt"
	if err := os.Rename(s.Dir(), hidden); err != nil {
		t.Skipf("an open folder cannot be renamed here: %v", err)
	}
	if err := os.Mkdir(s.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Lock(); !errors.Is(err, ErrMoved) {
		t.Errorf("Lock: %v", err)
	}
	if _, err := s.Complete(); !errors.Is(err, ErrMoved) {
		t.Errorf("Complete: %v", err)
	}
}

func TestSayGivesThePersonTheGermanSentence(t *testing.T) {
	if got := Say(fmt.Errorf("lock: %w", ErrMoved)); got != MovedText {
		t.Errorf("ErrMoved: %q", got)
	}
	if got := Say(errors.New("disk")); got != "disk" {
		t.Errorf("another error: %q", got)
	}
}
