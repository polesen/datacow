package export

import (
	"io"
	"os"
	"path/filepath"
)

// WriteFileAtomic writes path through write. It uses a unique temporary file in
// the destination directory and renames it into place only when write succeeds,
// so a failed write leaves an existing destination untouched, two writers to the
// same path cannot mix their output, and no temp file survives an error.
func WriteFileAtomic(path string, write func(io.Writer) error) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if err := write(f); err != nil {
		_ = f.Close()      // the write already failed; removing the temp file is what matters
		_ = os.Remove(tmp) // best effort: report the write error, not the cleanup
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
