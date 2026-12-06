package store

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"slices"
	"testing"
)

// relEntry is one entry of a hand-built release archive.
type relEntry struct {
	name string
	typ  byte
	body string
	size int64 // header size when no body is written (only the header goes out)
}

// relTar writes the entries with archive/tar. An entry with size > 0 gets only
// its header: WalkRelease must refuse it from the header alone.
func relTar(t testing.TB, es ...relEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, e := range es {
		h := &tar.Header{Name: e.name, Typeflag: e.typ, Mode: 0o755, Size: int64(len(e.body))}
		if e.typ == 0 {
			h.Typeflag = tar.TypeReg
		}
		if e.typ == tar.TypeSymlink || e.typ == tar.TypeLink {
			h.Linkname, h.Size = "cd-api", 0
		}
		if e.typ == tar.TypeDir {
			h.Size = 0
		}
		if e.size > 0 {
			h.Size = e.size
			if err := tw.WriteHeader(h); err != nil {
				t.Fatal(err)
			}
			if err := tw.Flush(); err == nil {
				t.Fatal("a header without its body flushed")
			}
			return buf.Bytes()
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(tw, e.body); err != nil && h.Size > 0 {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// walkRel collects what WalkRelease hands out.
func walkRel(b []byte, part string) (map[string]string, error) {
	got := map[string]string{}
	err := WalkRelease(bytes.NewReader(b), part, func(name string, size int64, body io.Reader) error {
		d, err := io.ReadAll(body)
		if int64(len(d)) != size {
			return errors.New("size and body differ")
		}
		got[name] = string(d)
		return err
	})
	return got, err
}

var apiThree = []relEntry{{name: "cd-api", body: "A"}, {name: "cd-store", body: "S"}, {name: "cd-db", body: "D"}}

func TestWalkReleaseTakesTheArchiveBuildReleaseWrites(t *testing.T) {
	got, err := walkRel(relTar(t, apiThree...), ReleaseAPI)
	if err != nil {
		t.Fatalf("the three programs of cd-api are refused: %v", err)
	}
	if want := map[string]string{"cd-api": "A", "cd-store": "S", "cd-db": "D"}; len(got) != 3 ||
		got["cd-api"] != want["cd-api"] || got["cd-store"] != want["cd-store"] || got["cd-db"] != want["cd-db"] {
		t.Fatalf("got %v", got)
	}
	// The order is not part of the form, the names are.
	if _, err := walkRel(relTar(t, apiThree[2], apiThree[0], apiThree[1]), ReleaseAPI); err != nil {
		t.Fatalf("another order is refused: %v", err)
	}
	got, err = walkRel(relTar(t, relEntry{name: "cd-controller", body: "C"}), ReleaseController)
	if err != nil || got["cd-controller"] != "C" {
		t.Fatalf("cd-controller: %v %v", got, err)
	}
	if !slices.Equal(ReleaseFiles(ReleaseAPI), []string{"cd-api", "cd-store", "cd-db"}) || ReleaseFiles(ReleaseWeb) != nil {
		t.Fatalf("ReleaseFiles: %v %v", ReleaseFiles(ReleaseAPI), ReleaseFiles(ReleaseWeb))
	}
}

func TestWalkReleaseRefusesEveryOtherForm(t *testing.T) {
	cases := map[string]struct {
		part string
		es   []relEntry
	}{
		// Built before S9: honest name for it, refused like any incomplete one.
		"cd-api before S9, two programs": {ReleaseAPI, apiThree[:2]},
		"a fourth file":                  {ReleaseAPI, append(slices.Clone(apiThree), relEntry{name: "README.md", body: "x"})},
		"a name twice":                   {ReleaseAPI, append(slices.Clone(apiThree), relEntry{name: "cd-db", body: "x"})},
		"a name with ./":                 {ReleaseAPI, []relEntry{{name: "./cd-api", body: "A"}, apiThree[1], apiThree[2]}},
		"a program in a folder":          {ReleaseAPI, []relEntry{{name: "bin/cd-api", body: "A"}, apiThree[1], apiThree[2]}},
		"a folder entry":                 {ReleaseAPI, append([]relEntry{{name: "bin/", typ: tar.TypeDir}}, apiThree...)},
		"a symlink":                      {ReleaseAPI, []relEntry{apiThree[0], apiThree[1], {name: "cd-db", typ: tar.TypeSymlink}}},
		"a hard link":                    {ReleaseAPI, []relEntry{apiThree[0], apiThree[1], {name: "cd-db", typ: tar.TypeLink}}},
		"an empty program":               {ReleaseAPI, []relEntry{{name: "cd-api"}, apiThree[1], apiThree[2]}},
		"a program over MaxProgram":      {ReleaseAPI, []relEntry{apiThree[0], {name: "cd-store", size: MaxProgram + 1}}},
		"the api archive as control":     {ReleaseController, apiThree},
		"cd-web is no program part":      {ReleaseWeb, apiThree},
		"an unknown part":                {"cd-db", apiThree[2:]},
		"an empty archive":               {ReleaseController, nil},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := walkRel(relTar(t, c.es...), c.part); !errors.Is(err, ErrReleaseFile) {
				t.Fatalf("want ErrReleaseFile, got %v", err)
			}
		})
	}
	// archive/tar.Writer drops GNU.sparse records, so the sparse entry is
	// written by hand (sparseFile, pack_test.go) ahead of the other two.
	sparse := append(sparseFile("cd-db", []byte("D"), 1<<20), relTar(t, apiThree[:2]...)...)
	if _, err := walkRel(sparse, ReleaseAPI); !errors.Is(err, ErrReleaseFile) {
		t.Fatalf("a sparse cd-db: %v", err)
	}
	if _, err := walkRel([]byte("no tar at all, just text"), ReleaseAPI); !errors.Is(err, ErrReleaseFile) {
		t.Fatalf("no tar: %v", err)
	}
}

// What fn answers is what WalkRelease answers, so a disk error of the caller
// is not taken for a broken archive.
func TestWalkReleasePassesTheErrorOfFn(t *testing.T) {
	disk := errors.New("disk full")
	err := WalkRelease(bytes.NewReader(relTar(t, apiThree...)), ReleaseAPI,
		func(string, int64, io.Reader) error { return disk })
	if !errors.Is(err, disk) || errors.Is(err, ErrReleaseFile) {
		t.Fatalf("got %v", err)
	}
}

func FuzzWalkRelease(f *testing.F) {
	f.Add(relTar(f, apiThree...), true)
	f.Add(relTar(f, apiThree[:2]...), true)
	f.Add(relTar(f, relEntry{name: "cd-controller", body: "C"}), false)
	f.Add(relTar(f, relEntry{name: "./cd-controller", body: "C"}), false)
	f.Fuzz(func(t *testing.T, b []byte, api bool) {
		part := ReleaseController
		if api {
			part = ReleaseAPI
		}
		got, err := walkRel(b, part)
		if err != nil {
			return
		}
		// What passes is the closed set, each name once, nothing more.
		want := ReleaseFiles(part)
		if len(got) != len(want) {
			t.Fatalf("accepted %d files for %s: %v", len(got), part, got)
		}
		for _, n := range want {
			if _, ok := got[n]; !ok {
				t.Fatalf("accepted without %s", n)
			}
		}
	})
}
