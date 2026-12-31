package backend

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
)

func TestSkipStopsFileInProgress(t *testing.T) {
	m := NewUploadManager(&fakeApp{})
	ctx, cancel := context.WithCancel(context.Background())
	defer m.track("a.jpg", cancel)()
	m.SkipFile("a.jpg")
	if ctx.Err() == nil {
		t.Fatal("running upload was not stopped")
	}
}

func TestFileSkippedMidUploadIsNotAFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gone.jpg") // the upload of it errors
	asked := 0
	deps := workerDeps{
		api: &Api{},
		app: &fakeApp{},
		// Not skipped when the worker picks the file up, skipped by the time it fails.
		skipRequested: func(string) bool { asked++; return asked > 2 },
	}
	work := make(chan UploadWorkItem, 1)
	work <- UploadWorkItem{Kind: UploadWorkSingle, Single: &SingleMedia{Path: path}}
	close(work)
	results := make(chan FileUploadResult, 1)
	var wg sync.WaitGroup
	wg.Add(1)
	startUploadWorker(0, deps, work, results, make(chan struct{}), &wg)
	if r := <-results; !r.Skipped || r.IsError {
		t.Fatalf("result = %+v", r)
	}
}
