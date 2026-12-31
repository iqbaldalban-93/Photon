package backend

import (
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"app/internal/resumebatch"
)

type fakeApp struct {
	mu     sync.Mutex
	events []string
}

func (a *fakeApp) EmitEvent(event string, _ any) {
	a.mu.Lock()
	a.events = append(a.events, event)
	a.mu.Unlock()
}

func (a *fakeApp) GetLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }

func (a *fakeApp) count(event string) (n int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, e := range a.events {
		if e == event {
			n++
		}
	}
	return n
}

func tempConfig(t *testing.T) {
	old := ConfigPath
	ConfigPath = filepath.Join(t.TempDir(), "config.yaml")
	t.Cleanup(func() { ConfigPath = old })
}

func busyManager(app AppInterface) *UploadManager {
	m := NewUploadManager(app)
	m.running = true
	m.cancel = make(chan struct{})
	return m
}

func TestScanSkipsMissingFile(t *testing.T) {
	here := filepath.Join(t.TempDir(), "a.jpg")
	if err := os.WriteFile(here, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(t.TempDir(), "gone.jpg")
	var skipped []string
	files, _, err := filterGooglePhotosFilesWithCancel(Config{DisableUnsupportedFilesFilter: true}, []string{gone, here}, nil, nil,
		func(p string, _ error) { skipped = append(skipped, p) })
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0] != here || len(skipped) != 1 || skipped[0] != gone {
		t.Fatalf("files=%v skipped=%v", files, skipped)
	}
}

func TestBatchAddedAfterCancelStillRuns(t *testing.T) {
	tempConfig(t)
	app := &fakeApp{}
	m := busyManager(app)
	m.Cancel()
	m.Upload(app, []string{t.TempDir()}, "")
	m.finishBatch(app)
	if app.count(EventUploadStart) == 0 {
		t.Fatalf("batch added after cancel was dropped: %v", app.events)
	}
	if m.running || len(m.queue) != 0 {
		t.Fatalf("running=%v queue=%d", m.running, len(m.queue))
	}
}

func TestNoBatchIsStranded(t *testing.T) {
	tempConfig(t)
	empty := t.TempDir()
	app := &fakeApp{}
	m := NewUploadManager(app)
	for range 500 {
		var wg sync.WaitGroup
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				m.Upload(app, []string{empty}, "")
			}()
		}
		wg.Wait()
		if m.running || len(m.queue) != 0 {
			t.Fatalf("stranded: running=%v queue=%d", m.running, len(m.queue))
		}
	}
}

func TestQueuedBatchIsSavedForResume(t *testing.T) {
	tempConfig(t)
	app := &fakeApp{}
	m := busyManager(app)
	m.Upload(app, []string{"a.jpg"}, "Trip")
	saved := resumebatch.Peek(resumeFilePath())
	if saved == nil || saved.Album != "Trip" || len(saved.Paths) != 1 {
		t.Fatalf("queued batch not saved: %+v", saved)
	}
}

func TestCleanSyncTempKeepsOtherRunningApp(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	root := filepath.Join(tmp, "Photon-sync")
	other := filepath.Join(root, strconv.Itoa(os.Getppid()))
	dead := filepath.Join(root, "999999999")
	loose := filepath.Join(root, "old-file")
	for _, dir := range []string{other, dead} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(loose, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	CleanSyncTemp()
	if _, err := os.Stat(other); err != nil {
		t.Fatal("removed the folder of a running process")
	}
	for _, p := range []string{dead, loose} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("stale %s not removed", p)
		}
	}
	if own := syncTempDir(); own != filepath.Join(root, strconv.Itoa(os.Getpid())) {
		t.Fatalf("own dir = %s", own)
	}
}

func TestIdleCancelKeepsTheUnfinishedUpload(t *testing.T) {
	tempConfig(t)
	if err := resumebatch.Save(resumeFilePath(), resumebatch.Batch{Paths: []string{"a.jpg"}}); err != nil {
		t.Fatal(err)
	}
	NewUploadManager(&fakeApp{}).Cancel()
	if resumebatch.Peek(resumeFilePath()) == nil {
		t.Fatal("cancel with nothing running removed the resume file")
	}
}

// cancelOnStart cancels during the first batch's scan, as a user would.
type cancelOnStart struct {
	fakeApp
	m *UploadManager
}

func (a *cancelOnStart) EmitEvent(event string, data any) {
	a.fakeApp.EmitEvent(event, data)
	if event == EventUploadStart && a.count(event) == 1 {
		a.m.Cancel()
	}
}

func TestCancelDuringResumeStopsEveryBatch(t *testing.T) {
	tempConfig(t)
	dir := t.TempDir()
	app := &cancelOnStart{}
	app.m = NewUploadManager(app)
	app.m.ResumeBatches(app, []resumebatch.Pending{{Paths: []string{dir}}, {Paths: []string{dir}}})
	if n := app.count(EventUploadStart); n != 1 {
		t.Fatalf("%d batches started, want only the cancelled one", n)
	}
	if app.m.running || len(app.m.queue) != 0 {
		t.Fatalf("running=%v queue=%d", app.m.running, len(app.m.queue))
	}
}

func TestQueuedWatchedBatchKeepsItsDuplicateCheck(t *testing.T) {
	tempConfig(t)
	app := &fakeApp{}
	m := busyManager(app)
	m.UploadWatched(app, []string{"a.jpg"}, "")
	saved := resumebatch.Peek(resumeFilePath())
	if saved == nil || !saved.Parts()[0].Dedupe {
		t.Fatalf("duplicate check lost: %+v", saved)
	}
}
