package hostdelete

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDeleteUnchanged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.jpg")
	write := func(s string) {
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("old")
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	write("edited since")
	if err := DeleteUnchanged(path, true, before.Size(), before.ModTime()); err == nil {
		t.Fatal("changed file: want an error")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("changed file was deleted")
	}
	now, _ := os.Stat(path)
	if err := DeleteUnchanged(path, true, now.Size(), now.ModTime()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("unchanged file was not deleted")
	}
}
