package backup

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o640); err != nil {
		t.Fatal(err)
	}
}

func openRoot(t *testing.T, dir string) *os.Root {
	t.Helper()
	r, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r
}

// openUp gives every folder under dir its rights back before t.TempDir
// removes it: Unpack keeps a folder of mode 0o000 as the app had it, and
// without root nobody can list it to delete what it holds. Call it right
// after t.TempDir, so that it runs before the removal. WalkDir reads every
// entry with Lstat, so a link is never followed, and it lists a folder only
// after the chmod here.
func openUp(t *testing.T, dir string) {
	t.Helper()
	t.Cleanup(func() {
		filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsDir() {
				err = os.Chmod(p, 0o700)
			}
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("opening %s up again: %v", p, err)
			}
			return nil
		})
	})
}

// entry is one entry of an archive built by hand, as an attacker would.
type entry struct {
	h    tar.Header
	body string
}

func tarOf(t *testing.T, es ...entry) []byte {
	t.Helper()
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, e := range es {
		e.h.Size = int64(len(e.body))
		if err := tw.WriteHeader(&e.h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func link(name, to string) entry {
	return entry{h: tar.Header{Name: name, Typeflag: tar.TypeSymlink, Linkname: to, Mode: 0o777}}
}

func file(name, body string) entry {
	return entry{h: tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644}, body: body}
}

// Since the container gets only the data folder (runtime.DataSub), all of it
// is the app's: a folder named like podman's store is packed like any other.
// Left out are only the names of a restore's swap.
func TestPackLeavesTheSwapOut(t *testing.T) {
	src := t.TempDir()
	write(t, filepath.Join(src, "notes", "a.txt"), "Daten der App")
	write(t, filepath.Join(src, ".local", "share", "containers", "x"), "auch der App")
	write(t, filepath.Join(src, ".config", "containers", "storage.conf"), "auch der App")
	write(t, filepath.Join(src, oldDir, "alt"), "Tausch")
	write(t, filepath.Join(src, marker), "old")
	var b bytes.Buffer
	if err := Pack(src, &b); err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(bytes.NewReader(b.Bytes()))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Uname != "" || h.Gname != "" {
			t.Errorf("%s carries names %q %q", h.Name, h.Uname, h.Gname)
		}
	}
	dst := t.TempDir()
	if err := Unpack(bytes.NewReader(b.Bytes()), openRoot(t, dst), nil, false); err != nil {
		t.Fatal(err)
	}
	same(t, "packed", content(t, dst), map[string]string{"notes/a.txt": "Daten der App",
		".local/share/containers/x": "auch der App", ".config/containers/storage.conf": "auch der App"})
}

// TestUnpackNeverWritesOutside: a link to /etc in the app data, then a file
// through it. Nothing may land outside the folder - neither through a link nor
// through a name with ".." or an absolute one.
func TestUnpackNeverWritesOutside(t *testing.T) {
	base := t.TempDir()
	outside := filepath.Join(base, "etc")
	if err := os.Mkdir(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	refused := []struct {
		name  string
		b     []byte
		entry bool // refused by the name or kind, before os.Root is asked
	}{
		{"link to /etc", tarOf(t, link("etc", "/etc"), file("etc/cd-backup-test", "root::0:0")), false},
		{"link to the neighbour", tarOf(t, link("up", outside), file("up/passwd", "root::0:0")), false},
		{"relative link out", tarOf(t, link("rel", "../etc"), file("rel/passwd", "root::0:0")), false},
		{"folder through a link", tarOf(t, link("d", "../etc"), entry{h: tar.Header{Name: "d/sub/", Typeflag: tar.TypeDir, Mode: 0o755}}), false},
		{"dot dot", tarOf(t, file("../etc/passwd", "x")), true},
		{"absolute", tarOf(t, file("/etc/cd-backup-test", "x")), true},
		{"a device", tarOf(t, entry{h: tar.Header{Name: "dev", Typeflag: tar.TypeChar, Mode: 0o644}}), true},
		{"a hard link", tarOf(t, entry{h: tar.Header{Name: "hard", Typeflag: tar.TypeLink, Linkname: "/etc/shadow", Mode: 0o644}}), true},
	}
	for _, c := range refused {
		app, err := os.MkdirTemp(base, "app")
		if err != nil {
			t.Fatal(err)
		}
		err = Unpack(bytes.NewReader(c.b), openRoot(t, app), nil, false)
		if err == nil || c.entry && !errors.Is(err, ErrEntry) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if _, err := os.Stat("/etc/cd-backup-test"); err == nil {
		t.Fatal("a file was written to /etc")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("written outside: %v", entries)
	}
	if runtime.GOOS == "windows" {
		t.Log("Windows makes no symlinks without the right to: the link cases end at the link")
	}
}

// Into the store: once a restore refused names of podman's store. Since the
// container gets only the data folder, a name like that inside it is the app's
// and comes back like any other; no exception for the store may come back.
func TestUnpackWritesANameOfTheStoreLikeAnyData(t *testing.T) {
	dst := t.TempDir()
	b := tarOf(t, file(".local/share/containers/storage/x", "x"), file(".config/containers/storage.conf", "y"))
	if err := Unpack(bytes.NewReader(b), openRoot(t, dst), nil, false); err != nil {
		t.Fatal(err)
	}
	same(t, "into the store", content(t, dst), map[string]string{
		".local/share/containers/storage/x": "x", ".config/containers/storage.conf": "y"})
}

// A folder the app left without any right comes back without any right - the
// app's root in the container still gets in, and the controller swaps it as
// root - but the special bits never come back: no restore writes a setuid
// file or folder. Its content is there.
func TestUnpackKeepsAFolderWithoutRights(t *testing.T) {
	dst := t.TempDir()
	openUp(t, dst)
	dir := entry{h: tar.Header{Name: "a/", Typeflag: tar.TypeDir, Mode: 0o7000}}
	if err := Unpack(bytes.NewReader(tarOf(t, dir, file("a/b", "Daten"))), openRoot(t, dst), nil, false); err != nil {
		t.Fatal(err)
	}
	st, err := os.Lstat(filepath.Join(dst, "a"))
	if err != nil {
		t.Fatal(err)
	}
	if special := st.Mode() & (fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky); special != 0 {
		t.Errorf("a has the special bits %v", special)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0 {
		t.Errorf("a is %v, want no right at all", st.Mode().Perm())
	}
	// Opened up here, so that a test without root can read what is inside.
	if err := os.Chmod(filepath.Join(dst, "a"), 0o700); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dst, "a", "b")); err != nil || string(b) != "Daten" {
		t.Errorf("a/b: %q, %v", b, err)
	}
}

func TestMapperWithOtherNumbers(t *testing.T) {
	from := IDs{UID: 1001, GID: 1002, SubUID: 524288, SubGID: 589824}
	to := IDs{UID: 2001, GID: 2002, SubUID: 655360, SubGID: 720896}
	own := Mapper(from, to)
	for _, c := range []struct{ uid, gid, wantU, wantG int }{
		{1001, 1002, 2001, 2002},                         // the app's user
		{524288, 589824, 655360, 720896},                 // root in the container
		{524288 + 1000, 589824 + 33, 656360, 720929},     // a user in the container
		{524288 + 65535, 589824, 655360 + 65535, 720896}, // the last of the range
		{0, 0, 2001, 2002},                               // root of the old machine: never root here
		{524288 + 65536, 99, 2001, 2002},                 // just past the range
		{1002, 1001, 2001, 2002},                         // numbers swapped: no owner of the app
	} {
		u, g := own(c.uid, c.gid)
		if u != c.wantU || g != c.wantG {
			t.Errorf("%d:%d -> %d:%d, want %d:%d", c.uid, c.gid, u, g, c.wantU, c.wantG)
		}
	}
}

// TestUnpackOwnsWithOtherNumbers writes the files of a backup from a machine
// whose app user had other numbers; as root they get the numbers of this one.
func TestUnpackOwnsWithOtherNumbers(t *testing.T) {
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		t.Skip("chown needs root on Linux; the root job of CI must run it (tools/ci-must-run-root.txt)")
	}
	from := IDs{UID: 1001, GID: 1001, SubUID: 524288, SubGID: 524288}
	to := IDs{UID: 2001, GID: 2001, SubUID: 655360, SubGID: 655360}
	dir := entry{h: tar.Header{Name: "d/", Typeflag: tar.TypeDir, Mode: 0o750, Uid: 1001, Gid: 1001}}
	f := file("d/f", "x")
	f.h.Uid, f.h.Gid = 524288+33, 524288+33
	l := link("d/l", "f") // owner 0 in the archive
	dst := t.TempDir()
	if err := Unpack(bytes.NewReader(tarOf(t, dir, f, l)), openRoot(t, dst), Mapper(from, to), true); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]int{"d": 2001, "d/f": 655360 + 33, "d/l": 2001} {
		st, err := os.Lstat(filepath.Join(dst, name))
		if err != nil {
			t.Fatal(err)
		}
		if uid, gid := owner(st); uid != want || gid != want {
			t.Errorf("%s is %d:%d, want %d", name, uid, gid, want)
		}
	}
}

func FuzzUnpack(f *testing.F) {
	src := f.TempDir()
	write2 := func(p, s string) {
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, []byte(s), 0o600)
	}
	write2(filepath.Join(src, "a", "b", "c"), "Daten")
	os.Symlink("b/c", filepath.Join(src, "a", "l"))
	var b bytes.Buffer
	if err := Pack(src, &b); err != nil {
		f.Fatal(err)
	}
	f.Add(b.Bytes())
	f.Fuzz(func(t *testing.T, in []byte) {
		base := t.TempDir()
		openUp(t, base)
		app := filepath.Join(base, "app")
		if err := os.Mkdir(app, 0o700); err != nil {
			t.Fatal(err)
		}
		Unpack(bytes.NewReader(in), openRoot(t, app), nil, false)
		if entries, _ := os.ReadDir(base); len(entries) != 1 {
			t.Fatalf("written beside the folder: %v", entries)
		}
	})
}
