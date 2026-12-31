package resumebatch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"app/internal/fsx"
)

type Batch struct {
	Paths   []string  `json:"paths"`
	Album   string    `json:"album"`
	Total   int       `json:"total"`
	SavedAt int64     `json:"savedAt"`
	Dedupe  bool      `json:"dedupe,omitempty"`
	Queued  []Pending `json:"queued,omitempty"`
}

// Pending is a batch that still has to be uploaded.
type Pending struct {
	Paths []string `json:"paths"`
	Album string   `json:"album"`
	// Dedupe marks a watched-folder batch, which skips duplicates even with force upload on.
	Dedupe bool `json:"dedupe,omitempty"`
}

// Parts lists everything left to upload, the interrupted batch first.
func (b *Batch) Parts() []Pending {
	return append([]Pending{{Paths: b.Paths, Album: b.Album, Dedupe: b.Dedupe}}, b.Queued...)
}

func Save(path string, batch Batch) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(batch)
	if err != nil {
		return err
	}
	return fsx.WriteFileAtomic(path, data, 0o600)
}

func Clear(path string) error {
	return os.Remove(path)
}

func LoadAndClear(path string) *Batch {
	data, err := os.ReadFile(path)
	_ = os.Remove(path)
	if err != nil || len(data) == 0 {
		return nil
	}
	var batch Batch
	if err := json.Unmarshal(data, &batch); err != nil {
		return nil
	}
	if len(batch.Paths) == 0 {
		return nil
	}
	return &batch
}

func Peek(path string) *Batch {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var batch Batch
	if err := json.Unmarshal(data, &batch); err != nil || len(batch.Paths) == 0 {
		return nil
	}
	return &batch
}

type Tracker struct {
	mu        sync.Mutex
	path      string
	allPaths  []string
	album     string
	completed map[string]bool
	queued    []Pending
	dedupe    bool
	dirty     bool
	stopCh    chan struct{}
}

func (t *Tracker) Start(path string, paths []string, album string, dedupe bool) {
	t.mu.Lock()
	if t.stopCh != nil {
		close(t.stopCh)
	}
	t.path = path
	t.allPaths = paths
	t.dedupe = dedupe
	t.album = album
	t.completed = make(map[string]bool, len(paths))
	t.dirty = true
	stopCh := make(chan struct{})
	t.stopCh = stopCh
	t.mu.Unlock()

	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				t.Persist()
			}
		}
	}()
}

func (t *Tracker) MarkCompleted(paths ...string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.completed == nil {
		return
	}
	for _, p := range paths {
		if p != "" && !t.completed[p] {
			t.completed[p] = true
			t.dirty = true
		}
	}
}

// SetQueue records the batches waiting behind the current one and saves at once.
func (t *Tracker) SetQueue(path string, queued []Pending) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.path = path
	t.queued = queued
	t.save()
}

func (t *Tracker) Persist() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.dirty {
		t.save()
	}
}

// Stop ends the current batch. Queued batches stay in the resume file.
func (t *Tracker) Stop() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stopCh != nil {
		close(t.stopCh)
		t.stopCh = nil
	}
	t.allPaths = nil
	t.completed = nil
	t.save()
}

// save writes what is left, or removes the file when nothing is. Needs t.mu,
// which also keeps an older snapshot from overwriting a newer one.
func (t *Tracker) save() {
	t.dirty = false
	if t.path == "" {
		return
	}
	var parts []Pending
	var remaining []string
	for _, p := range t.allPaths {
		if !t.completed[p] {
			remaining = append(remaining, p)
		}
	}
	if len(remaining) > 0 {
		parts = append(parts, Pending{Paths: remaining, Album: t.album, Dedupe: t.dedupe})
	}
	parts = append(parts, t.queued...)
	if len(parts) == 0 {
		_ = os.Remove(t.path)
		return
	}
	total := len(t.allPaths)
	if len(remaining) == 0 {
		total = len(parts[0].Paths)
	}
	_ = Save(t.path, Batch{
		Paths:   parts[0].Paths,
		Album:   parts[0].Album,
		Total:   total,
		SavedAt: time.Now().Unix(),
		Dedupe:  parts[0].Dedupe,
		Queued:  parts[1:],
	})
}
