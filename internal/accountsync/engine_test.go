package accountsync

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type fakeSource struct {
	items     []Item
	mu        sync.Mutex
	downloads map[string]int
	tmpSeen   []string
}

func (f *fakeSource) Account() string { return "src@x.com" }
func (f *fakeSource) ListItems(ctx context.Context, fn func(Item) error) error {
	for _, it := range f.items {
		if err := fn(it); err != nil {
			return err
		}
	}
	return nil
}
func (f *fakeSource) Download(ctx context.Context, it Item, dest string, p func(int64, int64)) (string, error) {
	f.mu.Lock()
	f.downloads[it.MediaKey]++
	f.tmpSeen = append(f.tmpSeen, dest)
	f.mu.Unlock()
	return "", os.WriteFile(dest, []byte("data-"+it.MediaKey), 0o644)
}

type fakeTarget struct {
	acct    string
	mu      sync.Mutex
	has     map[string]bool
	uploads int
	failFor string
}

func (t *fakeTarget) Account() string { return t.acct }
func (t *fakeTarget) FindByHash(ctx context.Context, sha []byte) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.has[string(sha)] {
		return "existing", nil
	}
	return "", nil
}
func (t *fakeTarget) Upload(ctx context.Context, path, name string, sha []byte, ts int64, p func(int64, int64)) (string, error) {
	if _, err := os.Stat(path); err != nil {
		return "", err
	}
	if t.failFor != "" && name == t.failFor {
		return "", errors.New("boom")
	}
	t.mu.Lock()
	t.uploads++
	t.mu.Unlock()
	return "new-" + name, nil
}

type memHistory struct {
	mu sync.Mutex
	m  map[string]Record
}

func (h *memHistory) key(s, t, k string) string { return s + "|" + t + "|" + k }
func (h *memHistory) Done(s, t, k string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.m[h.key(s, t, k)]
	return ok
}
func (h *memHistory) Record(r Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.m[h.key(r.Source, r.Target, r.MediaKey)] = r
	return nil
}

func items() []Item {
	return []Item{{MediaKey: "a", FileName: "a.jpg"}, {MediaKey: "b", FileName: "b.jpg"}, {MediaKey: "c", FileName: "c.mp4"}}
}

func TestSyncsAllAndCleansTemp(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "sync")
	src := &fakeSource{items: items(), downloads: map[string]int{}}
	t1, t2 := &fakeTarget{acct: "t1@x.com"}, &fakeTarget{acct: "t2@x.com"}
	h := &memHistory{m: map[string]Record{}}
	e, err := New(Config{Source: src, Targets: []Target{t1, t2}, History: h, TempDir: tmp})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := e.Status()
	if s.Phase != PhaseDone || s.Copied != 3 || s.Finished != 3 || s.Failed != 0 {
		t.Fatalf("bad status %+v", s)
	}
	for k, n := range src.downloads {
		if n != 1 {
			t.Fatalf("%s downloaded %d times", k, n)
		}
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatalf("temp folder not removed: %v", err)
	}
	if len(h.m) != 6 {
		t.Fatalf("history has %d", len(h.m))
	}
}

func TestRestartDoesNotRedownload(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "sync")
	h := &memHistory{m: map[string]Record{}}
	run := func(src *fakeSource) Status {
		e, _ := New(Config{Source: src, Targets: []Target{&fakeTarget{acct: "t1@x.com"}}, History: h, TempDir: tmp})
		_ = e.Run(context.Background())
		return e.Status()
	}
	src1 := &fakeSource{items: items(), downloads: map[string]int{}}
	run(src1)
	src2 := &fakeSource{items: items(), downloads: map[string]int{}}
	s := run(src2)
	if len(src2.downloads) != 0 || s.Skipped != 3 {
		t.Fatalf("redownloaded: %v status %+v", src2.downloads, s)
	}
}

func TestFailedTargetRetriedOnlyForThatTarget(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "sync")
	h := &memHistory{m: map[string]Record{}}
	src := &fakeSource{items: items()[:1], downloads: map[string]int{}}
	bad := &fakeTarget{acct: "bad@x.com", failFor: "a.jpg"}
	good := &fakeTarget{acct: "good@x.com"}
	e, _ := New(Config{Source: src, Targets: []Target{good, bad}, History: h, TempDir: tmp})
	_ = e.Run(context.Background())
	s := e.Status()
	if s.Failed != 1 || s.Finished != 0 || s.Copied != 0 {
		t.Fatalf("status %+v", s)
	}
	if !h.Done("src@x.com", "good@x.com", "a") || h.Done("src@x.com", "bad@x.com", "a") {
		t.Fatal("history wrong")
	}
	bad.failFor = ""
	src2 := &fakeSource{items: items()[:1], downloads: map[string]int{}}
	e2, _ := New(Config{Source: src2, Targets: []Target{good, bad}, History: h, TempDir: tmp})
	_ = e2.Run(context.Background())
	if good.uploads != 1 || bad.uploads != 1 || src2.downloads["a"] != 1 {
		t.Fatalf("good=%d bad=%d dl=%v", good.uploads, bad.uploads, src2.downloads)
	}
}

func TestFileFailingOnEveryTargetCountsOnce(t *testing.T) {
	src := &fakeSource{items: items()[:1], downloads: map[string]int{}}
	targets := []Target{&fakeTarget{acct: "t1@x.com", failFor: "a.jpg"}, &fakeTarget{acct: "t2@x.com", failFor: "a.jpg"}}
	e, _ := New(Config{Source: src, Targets: targets, History: &memHistory{m: map[string]Record{}}, TempDir: filepath.Join(t.TempDir(), "sync")})
	_ = e.Run(context.Background())
	if s := e.Status(); s.Failed != 1 || len(s.Failures) != 2 {
		t.Fatalf("status %+v", s)
	}
}

func TestExistingInTargetIsNotUploaded(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "sync")
	h := &memHistory{m: map[string]Record{}}
	src := &fakeSource{items: items()[:1], downloads: map[string]int{}}
	tg := &fakeTarget{acct: "t@x.com", has: map[string]bool{}}
	p := filepath.Join(t.TempDir(), "x")
	_ = os.WriteFile(p, []byte("data-a"), 0o644)
	sum, _ := hashFile(context.Background(), p)
	tg.has[string(sum)] = true
	e, _ := New(Config{Source: src, Targets: []Target{tg}, History: h, TempDir: tmp})
	_ = e.Run(context.Background())
	s := e.Status()
	if tg.uploads != 0 || s.Existed != 1 || s.Copied != 0 {
		t.Fatalf("%+v uploads=%d", s, tg.uploads)
	}
}

func TestCancelCleansTemp(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "sync")
	ctx, cancel := context.WithCancel(context.Background())
	src := &fakeSource{items: items(), downloads: map[string]int{}}
	cancel()
	e, _ := New(Config{Source: src, Targets: []Target{&fakeTarget{acct: "t@x.com"}}, History: &memHistory{m: map[string]Record{}}, TempDir: tmp})
	if err := e.Run(ctx); err == nil {
		t.Fatal("expected cancel error")
	}
	if e.Status().Phase != PhaseCancelled {
		t.Fatalf("phase %v", e.Status().Phase)
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatal("temp left")
	}
}

func TestValidation(t *testing.T) {
	h := &memHistory{m: map[string]Record{}}
	src := &fakeSource{}
	if _, err := New(Config{Source: src, Targets: []Target{&fakeTarget{acct: "SRC@x.com"}}, History: h, TempDir: "x"}); err == nil {
		t.Fatal("source as target must fail")
	}
	if _, err := New(Config{Source: src, History: h, TempDir: "x"}); err == nil {
		t.Fatal("no targets must fail")
	}
}

func TestSafeBase(t *testing.T) {
	for in, want := range map[string]string{"a/b/../c.jpg": "c.jpg", "..": "file.bin", "x:y?.png": "x_y_.png", "": "file.bin"} {
		if got := safeBase(in, "file.bin"); got != want {
			t.Errorf("%q -> %q want %q", in, got, want)
		}
	}
}

type blockingSource struct {
	fakeSource
	release chan struct{}
}

func (b *blockingSource) Download(ctx context.Context, it Item, dest string, p func(int64, int64)) (string, error) {
	select {
	case <-b.release:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	return b.fakeSource.Download(ctx, it, dest, p)
}

func TestTotalCountsWholeLibraryWhileDownloading(t *testing.T) {
	var many []Item
	for i := 0; i < 500; i++ {
		many = append(many, Item{MediaKey: string(rune('A'+i%26)) + string(rune('a'+i/26)), FileName: "f.jpg"})
	}
	src := &blockingSource{fakeSource: fakeSource{items: many, downloads: map[string]int{}}, release: make(chan struct{})}
	tmp := filepath.Join(t.TempDir(), "sync")
	e, _ := New(Config{Source: src, Targets: []Target{&fakeTarget{acct: "t@x.com"}}, History: &memHistory{m: map[string]Record{}}, TempDir: tmp, Workers: 1})
	done := make(chan struct{})
	go func() { _ = e.Run(context.Background()); close(done) }()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !e.Status().ListingDone {
		time.Sleep(10 * time.Millisecond)
	}
	s := e.Status()
	if !s.ListingDone || s.Total != 500 || s.Finished != 0 {
		t.Fatalf("listing stalled: %+v", s)
	}
	e.Cancel()
	close(src.release)
	<-done
}
