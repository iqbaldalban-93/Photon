package accountsync

import (
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Config struct {
	Source  Source
	Targets []Target
	History History
	TempDir string
	Workers int
	Notify func()
}

type Phase string

const (
	PhaseIdle      Phase = "idle"
	PhaseListing   Phase = "listing"
	PhaseSyncing   Phase = "syncing"
	PhasePaused    Phase = "paused"
	PhaseDone      Phase = "done"
	PhaseCancelled Phase = "cancelled"
	PhaseFailed    Phase = "failed"
)

type FileState struct {
	MediaKey string `json:"mediaKey"`
	FileName string `json:"fileName"`
	Step     string `json:"step"`
	Target   string `json:"target,omitempty"`
	Done     int64  `json:"done"`
	Total    int64  `json:"total"`
}

type Failure struct {
	MediaKey string `json:"mediaKey"`
	FileName string `json:"fileName"`
	Error    string `json:"error"`
}

type Status struct {
	Phase    Phase       `json:"phase"`
	Source   string      `json:"source"`
	Targets  []string    `json:"targets"`
	Listed   int         `json:"listed"`
	Total    int         `json:"total"`
	ListingDone bool `json:"listingDone"`
	Finished int         `json:"finished"`
	Copied   int         `json:"copied"`
	Existed  int         `json:"existed"`
	Skipped  int         `json:"skipped"`
	Failed   int         `json:"failed"`
	Active   []FileState `json:"active"`
	Failures []Failure   `json:"failures"`
	Error    string      `json:"error,omitempty"`
	Started  time.Time   `json:"started"`
	Ended    time.Time   `json:"ended"`
}

const maxFailuresKept = 50

type Engine struct {
	cfg Config

	mu      sync.Mutex
	status  Status
	workers map[int]*FileState

	paused   atomic.Bool
	resumeCh chan struct{}
	cancel   context.CancelFunc
}

func New(cfg Config) (*Engine, error) {
	if cfg.Source == nil {
		return nil, errors.New("no source account")
	}
	if len(cfg.Targets) == 0 {
		return nil, errors.New("no target accounts")
	}
	if cfg.History == nil {
		return nil, errors.New("no history store")
	}
	if cfg.TempDir == "" {
		return nil, errors.New("no temp folder")
	}
	seen := map[string]bool{strings.ToLower(cfg.Source.Account()): true}
	for _, t := range cfg.Targets {
		k := strings.ToLower(t.Account())
		if seen[k] {
			return nil, fmt.Errorf("account %s is listed twice or is also the source", t.Account())
		}
		seen[k] = true
	}
	if cfg.Workers < 1 {
		cfg.Workers = 2
	}
	e := &Engine{cfg: cfg, workers: map[int]*FileState{}, resumeCh: make(chan struct{})}
	e.status = Status{Phase: PhaseIdle, Source: cfg.Source.Account()}
	for _, t := range cfg.Targets {
		e.status.Targets = append(e.status.Targets, t.Account())
	}
	return e, nil
}

func (e *Engine) Status() Status {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.status
	s.Targets = append([]string(nil), e.status.Targets...)
	s.Failures = append([]Failure(nil), e.status.Failures...)
	s.Active = make([]FileState, 0, len(e.workers))
	for i := 0; i < e.cfg.Workers; i++ {
		if w, ok := e.workers[i]; ok {
			s.Active = append(s.Active, *w)
		}
	}
	return s
}

func (e *Engine) Pause() {
	if e.paused.CompareAndSwap(false, true) {
		e.mu.Lock()
		if e.status.Phase == PhaseSyncing || e.status.Phase == PhaseListing {
			e.status.Phase = PhasePaused
		}
		e.mu.Unlock()
		e.notify()
	}
}

func (e *Engine) Resume() {
	if e.paused.CompareAndSwap(true, false) {
		e.mu.Lock()
		if e.status.Phase == PhasePaused {
			e.status.Phase = PhaseSyncing
		}
		old := e.resumeCh
		e.resumeCh = make(chan struct{})
		e.mu.Unlock()
		close(old)
		e.notify()
	}
}

func (e *Engine) Cancel() {
	e.mu.Lock()
	c := e.cancel
	e.mu.Unlock()
	if c != nil {
		c()
	}
	if e.paused.Load() {
		e.Resume()
	}
}

func (e *Engine) notify() {
	if e.cfg.Notify != nil {
		e.cfg.Notify()
	}
}

func (e *Engine) update(fn func(s *Status)) {
	e.mu.Lock()
	fn(&e.status)
	e.mu.Unlock()
	e.notify()
}

func (e *Engine) setWorker(id int, fn func(w *FileState)) {
	e.mu.Lock()
	w, ok := e.workers[id]
	if !ok {
		w = &FileState{}
		e.workers[id] = w
	}
	fn(w)
	e.mu.Unlock()
	e.notify()
}

func (e *Engine) clearWorker(id int) {
	e.mu.Lock()
	delete(e.workers, id)
	e.mu.Unlock()
	e.notify()
}

func (e *Engine) waitIfPaused(ctx context.Context) error {
	for e.paused.Load() {
		e.mu.Lock()
		ch := e.resumeCh
		e.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return ctx.Err()
}

func (e *Engine) Run(parent context.Context) error {
	ctx, cancel := context.WithCancel(parent)
	e.mu.Lock()
	e.cancel = cancel
	e.status.Phase = PhaseListing
	e.status.Started = time.Now()
	e.mu.Unlock()
	e.notify()
	defer cancel()

	if err := resetDir(e.cfg.TempDir); err != nil {
		return e.finish(fmt.Errorf("cannot prepare temp folder: %w", err), ctx)
	}
	defer func() { _ = os.RemoveAll(e.cfg.TempDir) }()

	jobs := newQueue()
	go func() {
		<-ctx.Done()
		jobs.abort()
	}()
	var wg sync.WaitGroup
	for i := 0; i < e.cfg.Workers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for {
				it, ok := jobs.pop()
				if !ok {
					return
				}
				if ctx.Err() != nil {
					continue
				}
				if err := e.waitIfPaused(ctx); err != nil {
					continue
				}
				e.processItem(ctx, id, it)
				e.clearWorker(id)
			}
		}(i)
	}

	listErr := e.cfg.Source.ListItems(ctx, func(it Item) error {
		if err := e.waitIfPaused(ctx); err != nil {
			return err
		}
		e.update(func(s *Status) { s.Listed++ })
		if len(e.missingTargets(it)) == 0 {
			e.update(func(s *Status) { s.Skipped++ })
			return nil
		}
		e.update(func(s *Status) {
			s.Total++
			if s.Phase == PhaseListing {
				s.Phase = PhaseSyncing
			}
		})
		jobs.push(it)
		return nil
	})
	if listErr == nil {
		e.update(func(s *Status) { s.ListingDone = true })
	}
	jobs.close()
	wg.Wait()

	return e.finish(listErr, ctx)
}

func (e *Engine) finish(err error, ctx context.Context) error {
	e.mu.Lock()
	defer func() {
		e.mu.Unlock()
		e.notify()
	}()
	e.status.Ended = time.Now()
	switch {
	case ctx.Err() != nil:
		e.status.Phase = PhaseCancelled
		return ctx.Err()
	case err != nil:
		e.status.Phase = PhaseFailed
		e.status.Error = err.Error()
		return err
	default:
		e.status.Phase = PhaseDone
		return nil
	}
}

func (e *Engine) missingTargets(it Item) []Target {
	src := e.cfg.Source.Account()
	var out []Target
	for _, t := range e.cfg.Targets {
		if !e.cfg.History.Done(src, t.Account(), it.MediaKey) {
			out = append(out, t)
		}
	}
	return out
}

var unsafeName = regexp.MustCompile(`[^\w.\- ]+`)

func safeBase(name, fallback string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = unsafeName.ReplaceAllString(name, "_")
	name = strings.Trim(name, " .")
	if name == "" || name == "_" {
		name = fallback
	}
	if len(name) > 120 {
		ext := filepath.Ext(name)
		if len(ext) > 12 {
			ext = ""
		}
		name = name[:120-len(ext)] + ext
	}
	return name
}

func (e *Engine) processItem(ctx context.Context, wid int, it Item) {
	targets := e.missingTargets(it)
	if len(targets) == 0 {
		e.update(func(s *Status) { s.Finished++; s.Existed++ })
		return
	}
	name := it.FileName
	e.setWorker(wid, func(w *FileState) {
		*w = FileState{MediaKey: it.MediaKey, FileName: name, Step: "downloading", Total: it.Size}
	})

	dir := filepath.Join(e.cfg.TempDir, safeBase(it.MediaKey, "item"))
	defer func() { _ = os.RemoveAll(dir) }()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.fail(it, name, err, true)
		return
	}
	tmp := filepath.Join(dir, safeBase(name, "file.bin"))

	dlName, err := e.cfg.Source.Download(ctx, it, tmp, func(done, total int64) {
		e.setWorker(wid, func(w *FileState) { w.Step, w.Done, w.Total = "downloading", done, total })
	})
	if err != nil {
		e.fail(it, name, fmt.Errorf("download: %w", err), true)
		return
	}
	if dlName != "" {
		name = dlName
	}

	e.setWorker(wid, func(w *FileState) { *w = FileState{MediaKey: it.MediaKey, FileName: name, Step: "hashing"} })
	sum, err := hashFile(ctx, tmp)
	if err != nil {
		e.fail(it, name, fmt.Errorf("hash: %w", err), true)
		return
	}

	var ts int64
	if it.TimestampMS > 0 {
		ts = it.TimestampMS / 1000
	}

	anyFailed, anyCopied := false, false
	src := e.cfg.Source.Account()
	for _, t := range targets {
		if ctx.Err() != nil {
			return
		}
		if err := e.waitIfPaused(ctx); err != nil {
			return
		}
		tacc := t.Account()
		e.setWorker(wid, func(w *FileState) {
			*w = FileState{MediaKey: it.MediaKey, FileName: name, Step: "uploading", Target: tacc}
		})

		rec := Record{Source: src, Target: tacc, MediaKey: it.MediaKey, FileName: name, SHA1: sum, At: time.Now()}
		existing, ferr := t.FindByHash(ctx, sum)
		if ferr != nil && ctx.Err() == nil {
			existing = ""
		}
		if existing != "" {
			rec.Outcome, rec.TargetMediaKey = OutcomeExists, existing
		} else {
			key, uerr := t.Upload(ctx, tmp, name, sum, ts, func(done, total int64) {
				e.setWorker(wid, func(w *FileState) { w.Step, w.Target, w.Done, w.Total = "uploading", tacc, done, total })
			})
			if uerr != nil {
				if ctx.Err() == nil {
					e.fail(it, name, fmt.Errorf("upload to %s: %w", tacc, uerr), !anyFailed)
					anyFailed = true
				}
				continue
			}
			rec.Outcome, rec.TargetMediaKey = OutcomeUploaded, key
		}
		if herr := e.cfg.History.Record(rec); herr != nil {
			e.fail(it, name, fmt.Errorf("could not save history for %s: %w", tacc, herr), !anyFailed)
			anyFailed = true
			continue
		}
		anyCopied = anyCopied || rec.Outcome == OutcomeUploaded
	}
	if ctx.Err() == nil && !anyFailed {
		// Counts are per file, not per upload, so they add up to Finished.
		e.update(func(s *Status) {
			s.Finished++
			if anyCopied {
				s.Copied++
			} else {
				s.Existed++
			}
		})
	}
}

func (e *Engine) fail(it Item, name string, err error, count bool) {
	if errors.Is(err, context.Canceled) {
		return
	}
	e.update(func(s *Status) {
		if count {
			s.Failed++
		}
		s.Failures = append(s.Failures, Failure{MediaKey: it.MediaKey, FileName: name, Error: err.Error()})
		if len(s.Failures) > maxFailuresKept {
			s.Failures = s.Failures[len(s.Failures)-maxFailuresKept:]
		}
	})
}

func hashFile(ctx context.Context, path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	h := sha1.New()
	buf := make([]byte, 1<<20)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, rerr := f.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
		}
		if rerr == io.EOF {
			return h.Sum(nil), nil
		}
		if rerr != nil {
			return nil, rerr
		}
	}
}

func resetDir(dir string) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return os.MkdirAll(dir, 0o755)
}

func CleanTemp(dir string) { _ = os.RemoveAll(dir) }

type queue struct {
	mu     sync.Mutex
	cond   *sync.Cond
	items  []Item
	closed bool
}

func newQueue() *queue {
	q := &queue{}
	q.cond = sync.NewCond(&q.mu)
	return q
}

func (q *queue) push(it Item) {
	q.mu.Lock()
	q.items = append(q.items, it)
	q.mu.Unlock()
	q.cond.Signal()
}

func (q *queue) pop() (Item, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.items) == 0 && !q.closed {
		q.cond.Wait()
	}
	if len(q.items) == 0 {
		return Item{}, false
	}
	it := q.items[0]
	q.items[0] = Item{}
	q.items = q.items[1:]
	return it, true
}

func (q *queue) close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.cond.Broadcast()
}

func (q *queue) abort() {
	q.mu.Lock()
	q.items = nil
	q.closed = true
	q.mu.Unlock()
	q.cond.Broadcast()
}
