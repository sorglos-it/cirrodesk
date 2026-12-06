package store

import (
	"archive/tar"
	"errors"
	"io"
	"slices"
)

// MaxProgram bounds one program in the archive of a release part. A static
// CirroDesk binary is a few tens of MiB; the bound only has to stop a file
// that would fill the disk.
const MaxProgram = 256 << 20

// ErrReleaseFile says the archive of a release part is not of the one form
// WalkRelease reads.
var ErrReleaseFile = errors.New("store: invalid release archive")

// releaseFiles are the programs each program part carries, in the order
// tools/build-release.sh packs them. A closed set: the archive holds these
// and nothing else. cd-db rides with cd-api (S9) because a part of its own
// would make every installed reader refuse the whole release (Validate).
var releaseFiles = map[string][]string{
	ReleaseAPI:        {"cd-api", "cd-store", "cd-db"},
	ReleaseController: {"cd-controller"},
}

// ReleaseFiles returns the programs the archive of part carries, and nil for
// a part that is no archive of programs (ReleaseWeb is a UI tar, WalkUI).
func ReleaseFiles(part string) []string { return slices.Clone(releaseFiles[part]) }

// WalkRelease reads the archive of a program part (ReleaseAPI,
// ReleaseController) and calls fn for every program once its header has been
// checked: a regular file, not sparse, named exactly as ReleaseFiles names it
// (no "./", no directory), each name once, at least one and at most
// MaxProgram bytes.
//
// Whether every name was there is only known after the last call to fn, so
// on any error the caller must discard everything fn already received. An
// archive made before S9, with cd-api and cd-store alone, is refused for the
// missing cd-db like any other incomplete one.
func WalkRelease(r io.Reader, part string, fn func(name string, size int64, body io.Reader) error) error {
	want := releaseFiles[part]
	if want == nil {
		return ErrReleaseFile
	}
	// Each program, its header blocks and the two end blocks: nothing beyond
	// that is read, whatever the archive claims.
	lr := &io.LimitedReader{R: r, N: int64(len(want))*(MaxProgram+64<<10) + 64<<10}
	tr := tar.NewReader(lr)
	seen := make([]bool, len(want))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			if lr.N == 0 {
				return ErrReleaseFile
			}
			break
		}
		// An empty program is no program; refused here and not left to a
		// health check after it is in place.
		if err != nil || h.Typeflag != tar.TypeReg || sparse(h) || h.Size <= 0 || h.Size > MaxProgram {
			return ErrReleaseFile
		}
		i := slices.Index(want, h.Name)
		if i < 0 || seen[i] {
			return ErrReleaseFile
		}
		seen[i] = true
		if err := fn(want[i], h.Size, tr); err != nil {
			return err
		}
	}
	if slices.Contains(seen, false) {
		return ErrReleaseFile
	}
	return nil
}
