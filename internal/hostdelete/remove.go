package hostdelete

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"
)

// Remove permanently deletes the file. It does NOT use the Recycle Bin / Trash,
// so the file cannot be recovered afterwards.
func Remove(path string) error {
	err := os.Remove(path)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	// A read-only file can't be removed on Windows; clear the flag and retry once.
	if chmodErr := os.Chmod(path, 0o666); chmodErr == nil {
		if err2 := os.Remove(path); err2 == nil || errors.Is(err2, fs.ErrNotExist) {
			return nil
		}
	}
	return fmt.Errorf("could not permanently delete file: %w", err)
}

// DeleteUnchanged is Delete, but keeps a file whose size or modification time
// no longer match the ones it had when it was read for upload.
func DeleteUnchanged(path string, permanent bool, size int64, modTime time.Time) error {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Size() != size || !info.ModTime().Equal(modTime) {
		return errors.New("file changed during upload, so it was kept")
	}
	return Delete(path, permanent)
}

// Delete removes the local original: permanently when permanent is true,
// otherwise by moving it to the Recycle Bin / Trash.
func Delete(path string, permanent bool) error {
	if permanent {
		return Remove(path)
	}
	return Trash(path)
}
