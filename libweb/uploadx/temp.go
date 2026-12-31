package uploadx

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"app/libweb/configx"
)

// TempDir holds the copies of files sent by a browser, one folder per file so
// each keeps its own name.
func TempDir() string { return filepath.Join(configx.Get().DataDir, "uploads") }

func isTemp(path string) bool {
	rel, err := filepath.Rel(TempDir(), path)
	return err == nil && filepath.IsLocal(rel) && !strings.HasPrefix(rel, "..")
}

// Deleting the original from the host only makes sense for a file that lives there.
func deletesOriginal(cfg configx.Photos, path string) bool {
	return cfg.DeleteFromHost && !isTemp(path)
}

func removeTemp(paths []string) {
	for _, p := range paths {
		if !isTemp(p) {
			continue
		}
		_ = os.Remove(p)
		if dir := filepath.Dir(p); dir != TempDir() {
			_ = os.Remove(dir) // only succeeds once empty
		}
	}
}

// CleanStaleTemp drops copies left by a run that never finished.
// shortcut: by age, so an interrupted upload can be resumed for a week.
func CleanStaleTemp() {
	entries, _ := os.ReadDir(TempDir())
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > 7*24*time.Hour {
			_ = os.RemoveAll(filepath.Join(TempDir(), e.Name()))
		}
	}
}
