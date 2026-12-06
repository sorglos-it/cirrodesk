// Package backup is the backup of one controller (A22): it packs its state.db,
// the data of every app on it and, on a database server, the MariaDB node into a
// run of shared/backup, and it puts the data of one app back. The format and
// the folder of the runs are shared/backup's; this package decides what goes
// into a run and how it comes out again on this machine.
package backup

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// PodmanStore are the paths in the data directory of an app that are podman's
// own store: the home of the app's user is its data directory, and rootless
// podman keeps its images and container objects under $HOME. They are never
// packed and never written by a restore. On 24.10.2026 an app restored from a tar
// of its running data dir did not start (crun: devpts); the store copied while it
// ran is the likely cause, not a proven one (docs/sicherung-und-weg-zurueck.md,
// "Was nicht zurückkam"). A container is made anew from its image, never restored.
var PodmanStore = []string{".local/share/containers", ".config/containers"}

// ErrEntry reports an entry of an archive that a restore does not write: a name
// that leaves the folder, podman's store, or a kind of file no backup holds.
var ErrEntry = errors.New("backup: the archive holds an entry that is not written")

// inStore reports whether rel (slash separated, clean) is podman's store or
// lies below it.
func inStore(rel string) bool {
	for _, p := range PodmanStore {
		if rel == p || strings.HasPrefix(rel, p+"/") {
			return true
		}
	}
	return false
}

// Pack writes the tree under dir as a tar into w: folders, files and links, with
// their numeric owners and modes. Podman's store is left out where skipStore is
// set, and so is anything that holds no data (sockets, pipes, devices). A file
// that changes while it is read is cut or padded to the size it had when it was
// found: a backup of a running app is a snapshot of each file, not of the app.
func Pack(dir string, skipStore bool, w io.Writer) error {
	tw := tar.NewWriter(w)
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) && p != dir {
				return nil // gone since the folder was read
			}
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		// The names of a restore's swap are never the app's data either.
		if skipStore && (inStore(rel) || reserved(rel)) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		mode := info.Mode()
		link := ""
		switch {
		case mode.IsDir(), mode.IsRegular():
		case mode&fs.ModeSymlink != 0:
			if link, err = os.Readlink(p); err != nil {
				return err
			}
		default:
			return nil
		}
		hdr, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		// Numbers only: names are looked up on this machine and mean another
		// user on the next one.
		hdr.Uname, hdr.Gname = "", ""
		hdr.Name = rel
		if mode.IsDir() {
			hdr.Name += "/"
		}
		hdr.Format = tar.FormatPAX
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if !mode.IsRegular() {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		n, err := io.Copy(tw, io.LimitReader(f, hdr.Size))
		if err != nil {
			return err
		}
		if n < hdr.Size {
			_, err = io.CopyN(tw, zeros{}, hdr.Size-n)
		}
		return err
	})
	if err != nil {
		return err
	}
	return tw.Close()
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// Owner maps the owner a file had on the machine that wrote the backup onto
// the owner it gets here.
type Owner func(uid, gid int) (int, int)

// Unpack writes the tar in r into root, which is an empty folder. Everything
// goes through root, so neither a name nor a link of the archive leads out of
// it: a link to /etc is written as a link, and a later entry through it is
// refused by os.Root. Only folders, files and links are written, never a name
// in podman's store. With chown set (root on Linux) every entry gets the owner
// own maps it to. Modes of folders are set last, so a folder without write
// permission still gets its content.
func Unpack(r io.Reader, root *os.Root, own Owner, chown bool) error {
	type dirMode struct {
		name string
		mode fs.FileMode
	}
	var dirs []dirMode
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := path.Clean(hdr.Name)
		if !filepath.IsLocal(name) || name == "." || inStore(name) {
			return fmt.Errorf("%w: %q", ErrEntry, hdr.Name)
		}
		perm := fs.FileMode(hdr.Mode) & fs.ModePerm
		if dir := path.Dir(name); dir != "." {
			if err := root.MkdirAll(dir, 0o700); err != nil {
				return err
			}
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(name, 0o700); err != nil {
				return err
			}
			dirs = append(dirs, dirMode{name, perm})
		case tar.TypeReg:
			f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
			if err := root.Chmod(name, perm); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := root.Symlink(hdr.Linkname, name); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%w: %q has type %q", ErrEntry, hdr.Name, hdr.Typeflag)
		}
		if chown {
			uid, gid := own(hdr.Uid, hdr.Gid)
			if err := root.Lchown(name, uid, gid); err != nil {
				return err
			}
		}
	}
	// Deepest first, so a folder that loses its write permission has all of
	// its content already.
	slices.Reverse(dirs)
	for _, d := range dirs {
		if err := root.Chmod(d.name, d.mode); err != nil {
			return err
		}
	}
	return nil
}

// IDs are the owners of an app's files on one machine (shared/backup Part).
type IDs struct{ UID, GID, SubUID, SubGID uint32 }

// subIDCount is the size of every range of an app (runtime.SubIDCount).
const subIDCount = 65536

// Mapper maps owners from the machine that wrote a backup (from) onto this one
// (to): the app's user onto its user, its range onto its range at the same
// offset. Any other owner - none should be there - becomes the app's user and
// never root.
func Mapper(from, to IDs) Owner {
	one := func(id int, user, sub, toUser, toSub uint32) int {
		switch {
		case id == int(user):
			return int(toUser)
		case id >= int(sub) && id < int(sub)+subIDCount && sub != 0:
			return int(toSub) + id - int(sub)
		}
		return int(toUser)
	}
	return func(uid, gid int) (int, int) {
		return one(uid, from.UID, from.SubUID, to.UID, to.SubUID), one(gid, from.GID, from.SubGID, to.GID, to.SubGID)
	}
}
