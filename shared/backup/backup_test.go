package backup

import (
	"bytes"
	"encoding/hex"
	"errors"
	"flag"
	"strings"
	"testing"

	"github.com/sorglos-it/cirrodesk/shared/internal/golden"
)

var update = flag.Bool("update", false, "rewrite shared/testdata")

const (
	node1 = "ctl-1"
	node2 = "db-1"
	run1  = "2026-12-06T121000Z"
)

func keys(t testing.TB, b byte) Keys {
	t.Helper()
	k, err := Derive(bytes.Repeat([]byte{b}, 64))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func seal(t testing.TB, k Keys, h Header, iv, plain []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	var w *Writer
	var err error
	if iv == nil {
		w, err = NewWriter(&buf, k, h)
	} else {
		w, err = newWriter(&buf, k, h, iv)
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(plain); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func open(f []byte, k Keys, want Header) ([]byte, error) {
	var out bytes.Buffer
	_, err := Open(bytes.NewReader(f), int64(len(f)), k, func(h Header) error {
		if !h.Same(want) {
			return ErrHeader
		}
		return nil
	}, &out)
	return out.Bytes(), err
}

func appHeader() Header {
	return Header{Version: Version, Node: node1, Part: AppPart("org.example.uhr"), Run: run1, AppVersion: "1.0.0"}
}

func TestRoundTrip(t *testing.T) {
	k := keys(t, 1)
	h := appHeader()
	// Larger than one chunk of the writer and of Open, and not a multiple of it.
	plain := bytes.Repeat([]byte("Daten der Uhr "), 20000)
	f := seal(t, k, h, nil, plain)
	got, err := open(f, k, h)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("open: %v, %d of %d bytes", err, len(got), len(plain))
	}
	if bytes.Contains(f, []byte("Daten der Uhr")) {
		t.Fatal("plain text in the file")
	}
	// Two files of the same content differ: the IV is drawn per file.
	if bytes.Equal(f, seal(t, k, h, nil, plain)) {
		t.Fatal("two files with the same IV")
	}
}

func TestEveryRefusal(t *testing.T) {
	k := keys(t, 1)
	h := appHeader()
	f := seal(t, k, h, nil, []byte("geheim"))
	flip := func(i int) []byte {
		g := bytes.Clone(f)
		g[i] ^= 1
		return g
	}
	other := h
	other.Part = AppPart("org.example.terminal")
	newer := h
	newer.AppVersion = "1.0.1"
	otherNode := h
	otherNode.Node = node2
	otherRun := h
	otherRun.Run = "2026-12-06T121001Z"
	cases := []struct {
		name string
		file []byte
		k    Keys
		want Header
		err  error
	}{
		{"another key", f, keys(t, 2), h, ErrTag},
		{"a bit of the content", flip(len(f) - TagSize - 1), k, h, ErrTag},
		{"a bit of the tag", flip(len(f) - 1), k, h, ErrTag},
		{"a bit of the magic", flip(0), k, h, ErrFormat},
		{"cut short", f[:len(f)-1], k, h, ErrTag},
		{"empty", nil, k, h, ErrFormat},
		{"another app", f, k, other, ErrHeader},
		{"another version", f, k, newer, ErrHeader},
		{"another node", f, k, otherNode, ErrHeader},
		{"another run", f, k, otherRun, ErrHeader},
	}
	for _, c := range cases {
		got, err := open(c.file, c.k, c.want)
		if !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
		if len(got) != 0 {
			t.Errorf("%s: %d bytes of plain text reached the writer", c.name, len(got))
		}
	}
}

// changing is a file that is replaced after the first pass read its tag: what
// a share someone else writes can do between the two passes.
type changing struct {
	a, b  []byte
	reads int
	tagAt int64
}

func (c *changing) ReadAt(p []byte, off int64) (int, error) {
	src := c.a
	if c.reads > 0 {
		src = c.b
	}
	if off == c.tagAt && len(p) == TagSize {
		c.reads++
	}
	return bytes.NewReader(src).ReadAt(p, off)
}

func TestAFileThatChangesBetweenThePassesIsRefused(t *testing.T) {
	k := keys(t, 1)
	h := appHeader()
	plain := bytes.Repeat([]byte{7}, 1000)
	f := seal(t, k, h, nil, plain)
	g := bytes.Clone(f)
	g[len(g)-TagSize-10] ^= 0xff
	r := &changing{a: f, b: g, tagAt: int64(len(f) - TagSize)}
	var out bytes.Buffer
	_, err := Open(r, int64(len(f)), k, func(Header) error { return nil }, &out)
	if !errors.Is(err, ErrChanged) {
		t.Fatalf("err %v, want ErrChanged", err)
	}
}

func TestHeaderForm(t *testing.T) {
	k := keys(t, 1)
	bad := []Header{
		{Node: node1, Part: AppPart("org.example.uhr"), Run: run1},        // app without version
		{Node: node1, Part: PartState, Run: run1, AppVersion: "1.0.0"},    // version on state
		{Node: "Ctl 1", Part: PartState, Run: run1},                       // no node ID
		{Node: node1, Part: "app:../etc", Run: run1, AppVersion: "1.0.0"}, // no app ID
		{Node: node1, Part: PartState, Run: "2026-12-06T1210Z"},           // no run
		{Node: node1, Part: PartState, Run: "2026-02-30T121000Z"},         // no day
		{Node: node1, Part: "cd.users", Run: run1},                        // no part
	}
	for i, h := range bad {
		if _, err := NewWriter(&bytes.Buffer{}, k, h); !errors.Is(err, ErrFormat) {
			t.Errorf("%d: %v, want ErrFormat", i, err)
		}
	}
	if _, err := NewWriter(&bytes.Buffer{}, Keys{}, appHeader()); !errors.Is(err, ErrKey) {
		t.Errorf("zero keys: %v", err)
	}
	if _, err := Derive(make([]byte, MinSecret-1)); !errors.Is(err, ErrKey) {
		t.Errorf("short secret: %v", err)
	}
}

func TestRunNames(t *testing.T) {
	for s, want := range map[string]bool{
		run1: true, "2026-12-06T121000z": false, "2026-12-06T121000Z/..": false,
		"../2026-12-06T121000Z": false, "2026-12-06 121000Z": false, "": false,
	} {
		if ValidRun(s) != want {
			t.Errorf("ValidRun(%q) = %v", s, !want)
		}
	}
	if FileOf(AppPart("org.example.uhr")) != "app-org.example.uhr.cdb" || FileOf(PartState) != "state.cdb" {
		t.Fatal("FileOf")
	}
}

func sampleIndex() Index {
	return Index{Node: node1, Run: run1, Program: "cd-controller 1.2.3", Parts: []Part{
		{Part: PartState, File: "state.cdb", Size: 4096},
		{Part: AppPart("org.example.uhr"), File: "app-org.example.uhr.cdb", Size: 99,
			AppVersion: "1.0.0", UID: 998, GID: 997, SubUID: 524288, SubGID: 524288},
	}}
}

func TestIndex(t *testing.T) {
	k := keys(t, 1)
	b, err := EncodeIndex(k, sampleIndex())
	if err != nil {
		t.Fatal(err)
	}
	idx, err := ParseIndex(b, k)
	if err != nil || idx.KeyID != k.ID() || len(idx.Parts) != 2 {
		t.Fatalf("%v %+v", err, idx)
	}
	if p, ok := idx.Find(AppPart("org.example.uhr")); !ok || p.UID != 998 {
		t.Fatal("Find")
	}
	if _, err := ParseIndex(b, keys(t, 2)); !errors.Is(err, ErrIndex) {
		t.Errorf("another key: %v", err)
	}
	changed := bytes.Replace(b, []byte(`"size": 99`), []byte(`"size": 98`), 1)
	if bytes.Equal(changed, b) {
		t.Fatal("the test changed nothing")
	}
	if _, err := ParseIndex(changed, k); !errors.Is(err, ErrIndex) {
		t.Errorf("changed index: %v", err)
	}
	twice := sampleIndex()
	twice.Parts = append(twice.Parts, twice.Parts[0])
	if _, err := EncodeIndex(k, twice); !errors.Is(err, ErrIndex) {
		t.Errorf("a part twice: %v", err)
	}
	wrongFile := sampleIndex()
	wrongFile.Parts[0].File = "../state.cdb"
	if _, err := EncodeIndex(k, wrongFile); !errors.Is(err, ErrIndex) {
		t.Errorf("a file name of its own: %v", err)
	}
	if !strings.Contains(string(b), "\"keyId\": \""+k.ID()+"\"") {
		t.Errorf("the key ID is not readable in the file:\n%s", b)
	}
}

// vectors is shared/testdata/backup.json.
type vectors struct {
	Files []fileVector `json:"files"`
	Index indexVector  `json:"index"`
}

type fileVector struct {
	Name   string `json:"name"`
	Secret string `json:"secret"` // hex
	KeyID  string `json:"keyId"`
	Header Header `json:"header"`
	IV     string `json:"iv"`    // hex
	Plain  string `json:"plain"` // hex
	File   string `json:"file"`  // hex
}

type indexVector struct {
	Secret string `json:"secret"`
	Index  Index  `json:"index"`
	File   string `json:"file"`
}

func makeVectors(t *testing.T) vectors {
	secret := bytes.Repeat([]byte{0x42}, 64)
	k, err := Derive(secret)
	if err != nil {
		t.Fatal(err)
	}
	iv := []byte("0123456789abcdef")
	var v vectors
	for _, c := range []struct {
		name  string
		h     Header
		plain []byte
	}{
		{"state", Header{Node: node1, Part: PartState, Run: run1}, []byte("SQLite format 3\x00")},
		{"app", appHeader(), []byte("Daten der Uhr\n")},
		{"empty mariadb", Header{Node: node2, Part: PartMariaDB, Run: run1}, nil},
	} {
		f := seal(t, k, c.h, iv, c.plain)
		h := c.h
		h.Version, h.IV = Version, iv
		v.Files = append(v.Files, fileVector{Name: c.name, Secret: hex.EncodeToString(secret),
			KeyID: k.ID(), Header: h, IV: hex.EncodeToString(iv),
			Plain: hex.EncodeToString(c.plain), File: hex.EncodeToString(f)})
	}
	b, err := EncodeIndex(k, sampleIndex())
	if err != nil {
		t.Fatal(err)
	}
	v.Index = indexVector{Secret: hex.EncodeToString(secret), Index: sampleIndex(), File: string(b)}
	return v
}

// TestVectors holds the format to shared/testdata/backup.json in both
// directions: what this package writes is the file, and the file opens to what
// it says. A later release that can no longer read a backup fails here first.
func TestVectors(t *testing.T) {
	golden.Check(t, *update, "backup.json", makeVectors(t))
	var v vectors
	golden.Load(t, "backup.json", &v)
	for _, f := range v.Files {
		secret, _ := hex.DecodeString(f.Secret)
		k, err := Derive(secret)
		if err != nil || k.ID() != f.KeyID {
			t.Fatalf("%s: key ID %s, want %s (%v)", f.Name, k.ID(), f.KeyID, err)
		}
		file, _ := hex.DecodeString(f.File)
		got, err := open(file, k, f.Header)
		want, _ := hex.DecodeString(f.Plain)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s: %v", f.Name, err)
		}
	}
	secret, _ := hex.DecodeString(v.Index.Secret)
	k, _ := Derive(secret)
	idx, err := ParseIndex([]byte(v.Index.File), k)
	if err != nil || idx.Run != v.Index.Index.Run || len(idx.Parts) != len(v.Index.Index.Parts) {
		t.Fatalf("index: %v", err)
	}
}

func FuzzOpen(f *testing.F) {
	k := keys(f, 1)
	f.Add(seal(f, k, appHeader(), nil, []byte("Daten")))
	f.Add(seal(f, k, Header{Node: node1, Part: PartState, Run: run1}, nil, nil))
	f.Add([]byte(Magic + "\x00\x02{}"))
	f.Fuzz(func(t *testing.T, b []byte) {
		var out bytes.Buffer
		h, err := Open(bytes.NewReader(b), int64(len(b)), k, func(Header) error { return nil }, &out)
		if err != nil {
			if out.Len() != 0 {
				// Only ErrChanged may come after output, and a file that does
				// not change between the passes never gives it.
				t.Fatalf("%v after %d bytes of output", err, out.Len())
			}
			return
		}
		if h.Validate() != nil {
			t.Fatal("an invalid header passed")
		}
	})
}

func FuzzParseIndex(f *testing.F) {
	k := keys(f, 1)
	b, err := EncodeIndex(k, sampleIndex())
	if err != nil {
		f.Fatal(err)
	}
	f.Add(b)
	f.Add([]byte(`{"index":{},"mac":""}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		idx, err := ParseIndex(b, k)
		if err == nil && (idx.Validate() != nil || idx.KeyID != k.ID()) {
			t.Fatal("an invalid index passed")
		}
	})
}
