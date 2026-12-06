package main

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"app/backend"
	"app/internal/progress"
)

type consoleApp struct {
	log     *slog.Logger
	tracker *uploadTracker
}

func (a *consoleApp) EmitEvent(event string, data any) { a.tracker.handle(event, data) }
func (a *consoleApp) GetLogger() *slog.Logger          { return a.log }

type recentItem struct {
	Path string
	Kind string
	Note string
	At   time.Time
}

type failureItem struct {
	Path string
	Msg  string
}

type uploadView struct {
	Active    bool
	Finished  bool
	Cancelled bool
	Phase     string
	Paused    bool
	Scanned   int

	Total, Done, Uploaded, Skipped, Failed int
	TotalBytes, DoneBytes                  int64
	Rate                                   float64
	RateHist                               []float64

	Workers  []backend.ThreadStatus
	Recent   []recentItem
	Failures []failureItem
	Warnings []string

	QueuedBatches int
	AlbumNote     string
	Limit, Max    int
	Retrying      bool
	Started       time.Time
	Ended         time.Time
}

type sentMark struct {
	path  string
	bytes int64
}

type uploadTracker struct {
	mu sync.Mutex
	v  uploadView

	fileBytes      map[string]int64
	completedBytes int64
	batchReported  int64
	workers        map[int]backend.ThreadStatus
	speed          progress.Meter
	sent           map[int]sentMark
	lastRate       time.Time
	rate           float64
	hist           []float64
	cancelled      bool
}

func newUploadTracker() *uploadTracker {
	t := &uploadTracker{}
	t.reset()
	return t
}

func (t *uploadTracker) reset() {
	t.v = uploadView{}
	t.fileBytes = map[string]int64{}
	t.workers = map[int]backend.ThreadStatus{}
	t.sent = map[int]sentMark{}
	t.completedBytes, t.batchReported = 0, 0
	t.speed.Reset()
	t.rate, t.lastRate = 0, time.Time{}
	t.hist = nil
	t.cancelled = false
}

func (t *uploadTracker) markCancelled() {
	t.mu.Lock()
	t.cancelled = true
	t.mu.Unlock()
}

func (t *uploadTracker) countSent(d backend.ThreadStatus) {
	if d.Status != "uploading" || d.BytesTotal <= 0 {
		delete(t.sent, d.WorkerID)
		return
	}
	prev := t.sent[d.WorkerID]
	if prev.path != d.FilePath {
		prev = sentMark{path: d.FilePath}
	}
	if d.BytesUploaded > prev.bytes {
		t.speed.Add(d.BytesUploaded - prev.bytes)
	}
	t.sent[d.WorkerID] = sentMark{path: d.FilePath, bytes: d.BytesUploaded}
}

func fileSize(path string) int64 {
	if st, err := os.Stat(path); err == nil {
		return st.Size()
	}
	return 0
}

func (t *uploadTracker) pushRecent(it recentItem) {
	it.At = time.Now()
	t.v.Recent = append(t.v.Recent, it)
	if len(t.v.Recent) > 60 {
		t.v.Recent = t.v.Recent[len(t.v.Recent)-60:]
	}
}

func (t *uploadTracker) handle(event string, data any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	v := &t.v
	switch event {
	case backend.EventUploadStart:
		d, ok := data.(backend.UploadBatchStart)
		if !ok {
			return
		}
		if d.Phase == "preflight" {
			if !v.Active {
				t.reset()
				v.Active, v.Phase, v.Started = true, "scanning", time.Now()
				return
			}
			v.Scanned, t.batchReported = 0, 0
			v.Phase = "scanning"
			if v.QueuedBatches > 0 {
				v.QueuedBatches--
			}
			return
		}
		v.Active, v.Phase = true, "uploading"
		v.Total += d.Total
	case backend.EventUploadQueued:
		if v.Active {
			v.QueuedBatches++
		}
	case backend.EventQueuedFileCancelled:
	case backend.EventUploadPreflightProgress:
		if d, ok := data.(backend.UploadPreflightProgress); ok {
			v.Scanned = d.Scanned
		}
	case backend.EventUploadTotalBytes:
		if n, ok := data.(int64); ok {
			v.TotalBytes += n - t.batchReported
			t.batchReported = n
		}
	case backend.EventUploadTotalBytesDelta:
		if n, ok := data.(int64); ok {
			v.TotalBytes += n
		}
	case backend.EventUploadConcurrency:
		if d, ok := data.(backend.UploadConcurrencyStatus); ok {
			v.Limit, v.Max = d.Limit, d.Max
		}
	case backend.EventThreadStatus:
		d, ok := data.(backend.ThreadStatus)
		if !ok || !v.Active {
			return
		}
		if d.Status == "uploading" && d.FilePath != "" && d.BytesTotal > 0 {
			t.fileBytes[d.FilePath] = d.BytesTotal
		}
		t.workers[d.WorkerID] = d
		t.countSent(d)
	case backend.EventFileStatus:
		d, ok := data.(backend.FileUploadResult)
		if !ok || !v.Active {
			return
		}
		v.Done++
		name := filepath.Base(d.Path)
		switch {
		case d.IsError:
			v.Failed++
			msg := d.ErrorMessage
			if msg == "" && d.Error != nil {
				msg = d.Error.Error()
			}
			v.Failures = append(v.Failures, failureItem{Path: d.Path, Msg: msg})
			t.pushRecent(recentItem{Path: name, Kind: "fail", Note: msg})
			v.TotalBytes -= t.sizeOf(d.Path)
		case d.Skipped:
			v.Skipped++
			note := d.SkipReason
			if note == "" {
				note = "skipped"
			}
			t.pushRecent(recentItem{Path: name, Kind: "skip", Note: note})
			v.TotalBytes -= t.sizeOf(d.Path)
		default:
			v.Uploaded++
			t.pushRecent(recentItem{Path: name, Kind: "ok", Note: "uploaded"})
			t.completedBytes += t.sizeOf(d.Path)
		}
		paths := d.Paths
		if len(paths) == 0 {
			paths = []string{d.Path}
		}
		for _, p := range paths {
			delete(t.fileBytes, p)
		}
	case backend.EventUploadPauseState:
		if p, ok := data.(bool); ok {
			v.Paused = p
		}
	case backend.EventUploadWarning:
		if d, ok := data.(backend.PreflightWarning); ok {
			v.Warnings = append(v.Warnings, d.Message)
		}
	case backend.EventAlbumProgress, backend.EventAlbumComplete:
		if d, ok := data.(backend.AlbumStatus); ok {
			v.Phase = "adding"
			v.AlbumNote = fmt.Sprintf("%d of %d added to “%s”", d.ItemsAdded, d.TotalItems, albumLabelFor(d.AlbumName))
			if d.IsComplete {
				v.AlbumNote = fmt.Sprintf("%d items added to “%s”", d.ItemsAdded, albumLabelFor(d.AlbumName))
			}
		}
	case backend.EventAlbumError:
		if d, ok := data.(backend.AlbumError); ok {
			v.Warnings = append(v.Warnings, fmt.Sprintf("Album “%s”: %s", albumLabelFor(d.AlbumName), d.Error))
			v.AlbumNote = "album error: " + d.Error
		}
	case backend.EventUploadAutoRetry:
		if n, ok := data.(int); ok && n > 0 {
			v.Retrying = true
			v.Failed -= n
			v.Done -= n
			v.Total -= n
			if v.Failed < 0 {
				v.Failed = 0
			}
			v.Failures = nil
			v.Warnings = append(v.Warnings, fmt.Sprintf("Retrying %d failed file(s) in 10 seconds", n))
		}
	case backend.EventUploadStop:
		if !v.Active {
			return
		}
		v.Active, v.Finished, v.Phase = false, true, ""
		v.Ended = time.Now()
		v.Cancelled = t.cancelled
		v.Paused = false
		t.workers = map[int]backend.ThreadStatus{}
		t.sent = map[int]sentMark{}
		t.speed.Reset()
	}
}

func (t *uploadTracker) sizeOf(path string) int64 {
	if n := t.fileBytes[path]; n > 0 {
		return n
	}
	return fileSize(path)
}

func albumLabelFor(s string) string {
	if backend.IsAlbumKey(s) {
		return "album"
	}
	return s
}

func (t *uploadTracker) snapshot() uploadView {
	t.mu.Lock()
	defer t.mu.Unlock()
	v := t.v
	if v.Total < v.Done {
		v.Total = v.Done
	}
	v.Recent = append([]recentItem(nil), t.v.Recent...)
	v.Failures = append([]failureItem(nil), t.v.Failures...)
	v.Warnings = append([]string(nil), t.v.Warnings...)
	for _, w := range t.workers {
		v.Workers = append(v.Workers, w)
	}
	sort.Slice(v.Workers, func(i, j int) bool { return v.Workers[i].WorkerID < v.Workers[j].WorkerID })

	var active int64
	for _, w := range t.workers {
		switch {
		case w.Status == "uploading" && w.BytesTotal > 0:
			active += w.BytesUploaded
		case w.Status == "finalizing" && w.FilePath != "":
			active += t.fileBytes[w.FilePath]
		}
	}
	v.DoneBytes = t.completedBytes + active
	if v.TotalBytes < v.DoneBytes {
		v.TotalBytes = v.DoneBytes
	}
	if now := time.Now(); now.Sub(t.lastRate) >= time.Second {
		t.rate = t.speed.Rate()
		t.lastRate = now
		if v.Active && !v.Paused {
			t.hist = append(t.hist, t.rate)
			if len(t.hist) > 120 {
				t.hist = t.hist[len(t.hist)-120:]
			}
		}
	}
	v.Rate = t.rate
	v.RateHist = append([]float64(nil), t.hist...)
	return v
}
