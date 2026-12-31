package uploadx

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"app/internal/progress"
	"app/internal/resumebatch"
	"app/libweb/configx"
	"app/libweb/gphotos"
)

type Manager struct {
	log  *logger
	data string

	mu       sync.Mutex
	status   Status
	cancel   chan struct{}
	canceled bool
	running  bool
	wg       sync.WaitGroup

	pauseMu  sync.Mutex
	paused   bool
	pauseSig chan struct{}

	skipMu  sync.Mutex
	skipSet map[string]bool
	active  map[string]context.CancelFunc

	batch   []string // paths of the running batch, under mu
	closing bool     // the app is quitting, under mu

	resume resumebatch.Tracker

	queueMu sync.Mutex
	queue   []queuedUpload

	onBatchDone func()
	record      func(path string, size, mtime int64, sha1 []byte, mediaKey string)

	dataMu sync.RWMutex

	speed progress.Meter
	sent  map[int]sentMark
}

func NewManager(dataDir string, onBatchDone func()) *Manager {
	return &Manager{
		log:         &logger{},
		data:        dataDir,
		onBatchDone: onBatchDone,
	}
}

func (m *Manager) SetRecorder(f func(path string, size, mtime int64, sha1 []byte, mediaKey string)) {
	m.record = f
}

func (m *Manager) resumePath() string {
	m.dataMu.RLock()
	defer m.dataMu.RUnlock()
	return filepath.Join(m.data, "resumable.json")
}

func (m *Manager) SetDataDir(dir string) {
	m.dataMu.Lock()
	m.data = dir
	m.dataMu.Unlock()
}

func (m *Manager) LoadResumable() *ResumableBatch {
	return resumebatch.LoadAndClear(m.resumePath())
}

func (m *Manager) PeekResumable() *ResumableBatch {
	return resumebatch.Peek(m.resumePath())
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.status
	s.Workers = append([]ThreadStatus{}, m.status.Workers...)
	s.Results = append([]FileUploadResult{}, m.status.Results...)
	s.Warnings = append([]Warning{}, m.status.Warnings...)
	s.Queued = append([]QueuedBatch{}, m.status.Queued...)
	return s
}

func (m *Manager) Progress() (running, paused bool, total, done, failed int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := &m.status
	return st.Running, st.Paused, st.Total, st.Done + st.Skipped + st.Failed, st.Failed
}

func (m *Manager) Speed() float64 {
	m.mu.Lock()
	active := m.status.Running && !m.status.Paused
	m.mu.Unlock()
	if !active {
		return 0
	}
	return m.speed.Rate()
}

func (m *Manager) countSent(ts ThreadStatus) {
	if ts.Status != "uploading" || ts.BytesTotal <= 0 {
		delete(m.sent, ts.WorkerID)
		return
	}
	if m.sent == nil {
		m.sent = map[int]sentMark{}
	}
	prev := m.sent[ts.WorkerID]
	if prev.path != ts.FilePath {
		prev = sentMark{path: ts.FilePath}
	}
	if ts.BytesUploaded > prev.bytes {
		m.speed.Add(ts.BytesUploaded - prev.bytes)
	}
	m.sent[ts.WorkerID] = sentMark{path: ts.FilePath, bytes: ts.BytesUploaded}
}

func (m *Manager) setStatus(fn func(*Status)) {
	m.mu.Lock()
	fn(&m.status)
	m.mu.Unlock()
}

func (m *Manager) setWorker(ts ThreadStatus) {
	m.mu.Lock()
	m.countSent(ts)
	for i := range m.status.Workers {
		if m.status.Workers[i].WorkerID == ts.WorkerID {
			m.status.Workers[i] = ts
			m.mu.Unlock()
			return
		}
	}
	m.status.Workers = append(m.status.Workers, ts)
	m.mu.Unlock()
}

func (m *Manager) Cancel() {
	m.mu.Lock()
	if m.cancel != nil && !m.canceled {
		close(m.cancel)
		m.canceled = true
	}
	m.queueMu.Lock()
	dropped := m.queue
	m.queue = nil
	if m.running { // idle: the resume file holds an earlier run's unfinished upload
		m.saveQueue()
	}
	m.queueMu.Unlock()
	m.status.Queued = nil
	closing := m.closing
	m.mu.Unlock()

	if !closing {
		for _, q := range dropped {
			removeTemp(q.Paths)
		}
	}
}

// Shutdown stops uploading but keeps the resume file and temp copies, so the
// next start can offer to finish the job.
func (m *Manager) Shutdown() {
	m.resume.Persist()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closing = true
	if m.cancel != nil && !m.canceled {
		close(m.cancel)
		m.canceled = true
	}
}

// saveQueue copies the queue into the resume file. Needs queueMu.
func (m *Manager) saveQueue() {
	pending := make([]resumebatch.Pending, 0, len(m.queue))
	for _, q := range m.queue {
		pending = append(pending, resumebatch.Pending{Paths: slices.Clone(q.Paths), Album: q.Album})
	}
	m.resume.SetQueue(m.resumePath(), pending)
}

// track remembers how to stop the file a worker is uploading.
func (m *Manager) track(path string, cancel context.CancelFunc) {
	m.skipMu.Lock()
	defer m.skipMu.Unlock()
	if m.active == nil {
		m.active = map[string]context.CancelFunc{}
	}
	m.active[path] = cancel
}

func (m *Manager) untrack(path string) {
	m.skipMu.Lock()
	defer m.skipMu.Unlock()
	delete(m.active, path)
}

func (m *Manager) Pause() {
	m.pauseMu.Lock()
	if m.paused {
		m.pauseMu.Unlock()
		return
	}
	m.paused = true
	if m.pauseSig == nil {
		m.pauseSig = make(chan struct{})
	}
	m.pauseMu.Unlock()
	m.setStatus(func(s *Status) { s.Paused = true })
}

func (m *Manager) Resume() {
	m.pauseMu.Lock()
	if !m.paused {
		m.pauseMu.Unlock()
		return
	}
	m.paused = false
	if m.pauseSig != nil {
		close(m.pauseSig)
		m.pauseSig = nil
	}
	m.pauseMu.Unlock()
	m.setStatus(func(s *Status) { s.Paused = false })
}

func (m *Manager) SkipFile(path string) {
	if path == "" {
		return
	}
	m.skipMu.Lock()
	if m.skipSet == nil {
		m.skipSet = make(map[string]bool)
	}
	m.skipSet[path] = true
	if cancel := m.active[path]; cancel != nil {
		cancel()
	}
	m.skipMu.Unlock()
}

func (m *Manager) isSkipRequested(path string) bool {
	m.skipMu.Lock()
	defer m.skipMu.Unlock()
	return m.skipSet != nil && m.skipSet[path]
}

func (m *Manager) CancelQueuedFile(path string) {
	if path == "" {
		return
	}
	m.queueMu.Lock()
	for i := range m.queue {
		for j, p := range m.queue[i].Paths {
			if p != path {
				continue
			}
			m.queue[i].Paths = append(m.queue[i].Paths[:j], m.queue[i].Paths[j+1:]...)
			if len(m.queue[i].Paths) == 0 {
				m.queue = append(m.queue[:i], m.queue[i+1:]...)
			}
			m.saveQueue()
			m.queueMu.Unlock()
			m.refreshQueueStatus()
			removeTemp([]string{path})
			return
		}
	}
	m.queueMu.Unlock()
}

func (m *Manager) refreshQueueStatus() {
	m.queueMu.Lock()
	q := make([]QueuedBatch, 0, len(m.queue))
	for i, b := range m.queue {
		q = append(q, QueuedBatch{Position: i + 1, Total: len(b.Paths), Paths: b.Paths, Album: b.Album})
	}
	m.queueMu.Unlock()
	m.setStatus(func(s *Status) { s.Queued = q })
}

func (m *Manager) Upload(paths []string, albumTarget string) {
	m.mu.Lock()
	if m.running {
		// Appended under mu, so finishBatch cannot miss it.
		m.queueMu.Lock()
		m.queue = append(m.queue, queuedUpload{Paths: paths, Album: albumTarget})
		m.saveQueue()
		m.queueMu.Unlock()
		m.mu.Unlock()
		m.refreshQueueStatus()
		return
	}
	m.running = true
	m.cancel = make(chan struct{})
	m.canceled = false
	m.mu.Unlock()

	m.startBatch(paths, albumTarget)
}

// ResumeBatches restarts saved batches. All of them enter the queue before the
// first one starts, so Cancel and the resume file see every one.
func (m *Manager) ResumeBatches(parts []resumebatch.Pending) {
	if len(parts) == 0 {
		return
	}
	m.mu.Lock()
	m.queueMu.Lock()
	for _, p := range parts {
		m.queue = append(m.queue, queuedUpload{Paths: p.Paths, Album: p.Album})
	}
	m.saveQueue()
	if m.running {
		m.queueMu.Unlock()
		m.mu.Unlock()
		m.refreshQueueStatus()
		return
	}
	next := m.queue[0]
	m.queue = m.queue[1:]
	m.queueMu.Unlock()
	m.running = true
	m.cancel = make(chan struct{})
	m.canceled = false
	m.mu.Unlock()
	m.refreshQueueStatus()

	m.startBatch(next.Paths, next.Album)
}

func (m *Manager) startBatch(paths []string, albumTarget string) {
	m.mu.Lock()
	m.batch = paths
	m.mu.Unlock()

	// Saved before the scan too: this batch has already left the queue.
	m.startResumeTracking(paths, albumTarget)
	m.queueMu.Lock()
	m.saveQueue()
	m.queueMu.Unlock()

	m.setStatus(func(s *Status) {
		s.Running = true
		s.Paused = false
		s.Total = 0
		s.TotalBytes = 0
		s.Done = 0
		s.Failed = 0
		s.Skipped = 0
		s.Scanning = 0
		s.Workers = nil
		s.Results = nil
		s.Warnings = nil
		s.Album = nil
		s.StartedAt = time.Now()
		s.FinishedAt = time.Time{}
		s.LastErrorMsg = ""
	})

	m.skipMu.Lock()
	m.skipSet = make(map[string]bool)
	m.skipMu.Unlock()

	cancelled := func() bool {
		m.mu.Lock()
		c := m.canceled
		m.mu.Unlock()
		return c
	}

	targetPaths, fileSizes, err := filterFiles(paths, cancelled, func() {
		m.mu.Lock()
		m.status.Scanning++
		m.mu.Unlock()
	}, func(path string, err error) {
		code, message := "folder-unreadable", "Could not be read, so it was not scanned"
		if errors.Is(err, fs.ErrNotExist) {
			code, message = "file-missing", "No longer exists, so it was skipped"
		}
		m.setStatus(func(s *Status) {
			s.Warnings = append(s.Warnings, Warning{Paths: []string{path}, Code: code, Message: message})
		})
	})
	if err != nil {
		if errors.Is(err, contextCanceled) {
			m.finishBatch()
			return
		}
		m.setStatus(func(s *Status) { s.LastErrorMsg = err.Error() })
		m.finishBatch()
		return
	}

	m.setStatus(func(s *Status) {
		s.Scanning = 0
		s.Total = len(targetPaths)
	})

	if len(targetPaths) == 0 {
		m.finishBatch()
		return
	}

	sharedApi, err := gphotos.NewApi()
	if err != nil {
		for _, p := range targetPaths {
			m.addResult(FileUploadResult{Path: p, FileName: filepath.Base(p), IsError: true, ErrorMessage: err.Error()})
		}
		m.setStatus(func(s *Status) { s.LastErrorMsg = err.Error() })
		m.finishBatch()
		return
	}

	m.startResumeTracking(targetPaths, albumTarget)

	var totalBytes int64
	for _, p := range targetPaths {
		if meta, ok := fileSizes[p]; ok {
			totalBytes += meta.Size
		}
	}
	m.setStatus(func(s *Status) { s.TotalBytes = totalBytes })

	cfg := configx.Get()
	threads := min(cfg.Photos.UploadThreads, configx.MaxUploadThreads)
	if threads < 1 {
		threads = 1
	}
	numWorkers := min(threads, len(targetPaths))

	concurrency := newAdaptiveConcurrency(numWorkers, func(limit, max int) {
		m.setStatus(func(s *Status) { s.Concurrency = [2]int{limit, max} })
	})
	m.setStatus(func(s *Status) { s.Concurrency = [2]int{numWorkers, numWorkers} })

	dep := workerDeps{
		m:           m,
		api:         sharedApi,
		concurrency: concurrency,
		fileSizes:   fileSizes,
		cancelled:   cancelled,
	}

	workChan := make(chan string, len(targetPaths))
	results := make(chan FileUploadResult, len(targetPaths))

	for i := range numWorkers {
		m.wg.Add(1)
		go m.worker(i, dep, workChan, results, m.getCancelChan())
	}

	go func() {
	LOOP:
		for _, p := range targetPaths {
			select {
			case <-m.getCancelChan():
				break LOOP
			case workChan <- p:
			}
		}
		close(workChan)
	}()

	go func() {
		go func() {
			m.wg.Wait()
			close(results)
		}()

		var mediaKeys, mediaPaths []string
		for result := range results {
			m.addResult(result)
			if !result.IsError && result.MediaKey != "" {
				mediaKeys = append(mediaKeys, result.MediaKey)
				mediaPaths = append(mediaPaths, result.Path)
			}
			if !result.IsError {
				m.markResumeCompleted(result.Path)
			}
		}

		albumTarget = strings.TrimSpace(albumTarget)
		if albumTarget != "" && len(mediaKeys) > 0 {
			m.pinToAlbum(sharedApi, albumTarget, mediaKeys)
		}

		m.finishBatch()
	}()
}

func (m *Manager) getCancelChan() <-chan struct{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cancel
}

func (m *Manager) addResult(r FileUploadResult) {
	r.FileName = filepath.Base(r.Path)
	m.mu.Lock()
	m.status.Results = append(m.status.Results, r)
	if len(m.status.Results) > 500 {
		m.status.Results = m.status.Results[len(m.status.Results)-500:]
	}
	switch {
	case r.IsError:
		m.status.Failed++
		m.status.LastErrorMsg = r.ErrorMessage
	case r.Skipped:
		m.status.Skipped++
	default:
		m.status.Done++
	}
	m.mu.Unlock()
}

func (m *Manager) finishBatch() {
	m.mu.Lock()
	batch, closing := m.batch, m.closing
	m.mu.Unlock()
	if closing {
		m.mu.Lock()
		m.running = false
		m.status.Running = false
		m.mu.Unlock()
		return
	}
	m.stopResumeTracking()
	removeTemp(batch)

	m.mu.Lock()
	m.queueMu.Lock()
	if len(m.queue) == 0 {
		m.queueMu.Unlock()
		m.running = false
		m.status.Running = false
		m.status.FinishedAt = time.Now()
		m.mu.Unlock()
		if m.onBatchDone != nil {
			m.onBatchDone()
		}
		return
	}
	next := m.queue[0]
	m.queue = m.queue[1:]
	m.queueMu.Unlock()
	m.cancel = make(chan struct{})
	m.canceled = false
	m.mu.Unlock()
	m.refreshQueueStatus()

	m.startBatch(next.Paths, next.Album)
}

func (m *Manager) startResumeTracking(targetPaths []string, album string) {
	m.resume.Start(m.resumePath(), targetPaths, album, false)
}

func (m *Manager) markResumeCompleted(paths ...string) {
	m.resume.MarkCompleted(paths...)
}

func (m *Manager) stopResumeTracking() {
	m.resume.Stop()
}
