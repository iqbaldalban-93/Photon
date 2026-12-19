package hostdelete

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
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

// Delete removes the local original: permanently when permanent is true,
// otherwise by moving it to the Recycle Bin / Trash.
func Delete(path string, permanent bool) error {
	if permanent {
		return Remove(path)
	}
	return Trash(path)
}
