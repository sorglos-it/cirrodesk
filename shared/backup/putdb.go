package backup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// ErrJournal: a journal of SQLite lies where a database is put back.
var ErrJournal = errors.New("backup: a journal of another database lies beside it; move it away first")

// PutDB puts the SQLite database b at file, where none is (the caller checked
// that): through a temporary file, on the disk before it gets the name and the
// name on the disk before it returns, so a crash leaves no database or the
// whole one.
//
// SQLite would apply a journal left of another database to the one put back.
// It is refused, not removed: it may hold the last writes of that one.
func PutDB(file string, b []byte) error {
	for _, j := range []string{file + "-wal", file + "-shm"} {
		if _, err := os.Lstat(j); !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%w: %s", ErrJournal, j)
		}
	}
	tmp := file + ".zurueck"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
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
	if err == nil {
		err = os.Rename(tmp, file)
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if runtime.GOOS == "windows" {
		return nil // no directory sync there, and no target (syncDir)
	}
	d, err := os.Open(filepath.Dir(file))
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
