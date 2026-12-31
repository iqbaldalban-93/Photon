package backend

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"app/internal/accountsync"
	"app/internal/credentials"
)

const maxSyncThreads = 8

type SyncStatus = accountsync.Status

func syncTempRoot() string { return filepath.Join(os.TempDir(), "Photon-sync") }

// Each process gets its own folder, so the desktop and console apps cannot
// delete each other's downloads.
func syncTempDir() string { return filepath.Join(syncTempRoot(), strconv.Itoa(os.Getpid())) }

// CleanSyncTemp removes what earlier runs left behind.
func CleanSyncTemp() {
	entries, _ := os.ReadDir(syncTempRoot())
	for _, e := range entries {
		if pid, err := strconv.Atoi(e.Name()); err == nil && pid != os.Getpid() && processRunning(pid) {
			continue
		}
		accountsync.CleanTemp(filepath.Join(syncTempRoot(), e.Name()))
	}
}

func processRunning(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	defer func() { _ = p.Release() }()
	if runtime.GOOS == "windows" {
		return true // FindProcess already failed for a process that has ended
	}
	err = p.Signal(syscall.Signal(0))
	return err == nil || errors.Is(err, syscall.EPERM)
}

var syncRun struct {
	mu     sync.Mutex
	engine *accountsync.Engine
	done   chan struct{}
	last   *SyncStatus
}

func StopSync() {
	syncRun.mu.Lock()
	e, done := syncRun.engine, syncRun.done
	syncRun.mu.Unlock()
	if e == nil {
		return
	}
	e.Cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
}

type SyncService struct{}

func accountKnown(cfg Config, email string) bool {
	return credentials.Select(cfg.Credentials, email) != ""
}

func (s *SyncService) SetSyncSource(email string) error {
	email = strings.TrimSpace(email)
	if email != "" && !accountKnown(CurrentConfig(), email) {
		return fmt.Errorf("unknown account %s", email)
	}
	return setConfig(func(c *Config) {
		c.SyncSource = email
		kept := c.SyncTargets[:0:0]
		for _, t := range c.SyncTargets {
			if !credentials.Matches(t, email) {
				kept = append(kept, t)
			}
		}
		c.SyncTargets = kept
	})
}

func (s *SyncService) SetSyncTargets(emails []string) error {
	cfg := CurrentConfig()
	var out []string
	for _, e := range emails {
		e = strings.TrimSpace(e)
		if e == "" || !accountKnown(cfg, e) {
			continue
		}
		if cfg.SyncSource != "" && credentials.Matches(e, cfg.SyncSource) {
			return errors.New("the source account cannot also be a target")
		}
		dup := false
		for _, o := range out {
			if credentials.Matches(o, e) {
				dup = true
			}
		}
		if !dup {
			out = append(out, e)
		}
	}
	return setConfig(func(c *Config) { c.SyncTargets = out })
}

func (s *SyncService) SetSyncThreads(n int) {
	if n < 1 {
		return
	}
	n = min(n, maxSyncThreads)
	saveSet(func(c *Config) { c.SyncThreads = n })
}

func (s *SyncService) StartSync() error {
	cfg := CurrentConfig()
	if cfg.SyncSource == "" {
		return errors.New("choose a source account first")
	}
	if len(cfg.SyncTargets) == 0 {
		return errors.New("choose at least one target account")
	}

	syncRun.mu.Lock()
	if syncRun.engine != nil {
		syncRun.mu.Unlock()
		return errors.New("a sync is already running")
	}
	syncRun.mu.Unlock()

	src, err := newSyncSource(cfg.SyncSource)
	if err != nil {
		return err
	}
	var targets []accountsync.Target
	for _, email := range cfg.SyncTargets {
		t, err := newSyncTarget(email)
		if err != nil {
			return err
		}
		targets = append(targets, t)
	}
	hist, err := newSQLSyncHistory(src.Account())
	if err != nil {
		return err
	}
	engine, err := accountsync.New(accountsync.Config{
		Source:  src,
		Targets: targets,
		History: hist,
		TempDir: syncTempDir(),
		Workers: cfg.SyncThreads,
	})
	if err != nil {
		return err
	}

	syncRun.mu.Lock()
	if syncRun.engine != nil {
		syncRun.mu.Unlock()
		return errors.New("a sync is already running")
	}
	done := make(chan struct{})
	syncRun.engine, syncRun.done, syncRun.last = engine, done, nil
	syncRun.mu.Unlock()

	go func() {
		defer close(done)
		err := engine.Run(context.Background())
		st := engine.Status()
		syncRun.mu.Lock()
		syncRun.engine = nil
		syncRun.last = &st
		syncRun.mu.Unlock()
		switch {
		case err == nil:
			slog.Info("account sync finished", "copied", st.Copied, "existed", st.Existed, "skipped", st.Skipped, "failed", st.Failed)
		case errors.Is(err, context.Canceled):
			slog.Info("account sync cancelled")
		default:
			slog.Error("account sync failed", "error", err)
		}
	}()
	return nil
}

func (s *SyncService) PauseSync() {
	syncRun.mu.Lock()
	e := syncRun.engine
	syncRun.mu.Unlock()
	if e != nil {
		e.Pause()
	}
}

func (s *SyncService) ResumeSync() {
	syncRun.mu.Lock()
	e := syncRun.engine
	syncRun.mu.Unlock()
	if e != nil {
		e.Resume()
	}
}

func (s *SyncService) CancelSync() {
	syncRun.mu.Lock()
	e := syncRun.engine
	syncRun.mu.Unlock()
	if e != nil {
		e.Cancel()
	}
}

func (s *SyncService) GetSyncStatus() SyncStatus {
	syncRun.mu.Lock()
	e, last := syncRun.engine, syncRun.last
	syncRun.mu.Unlock()
	switch {
	case e != nil:
		return e.Status()
	case last != nil:
		return *last
	default:
		return SyncStatus{Phase: accountsync.PhaseIdle, Targets: []string{}, Active: []accountsync.FileState{}, Failures: []accountsync.Failure{}}
	}
}

func (s *SyncService) GetSyncHistoryCount() int64 { return countSyncHistory() }

func (s *SyncService) ClearSyncHistory() error {
	syncRun.mu.Lock()
	running := syncRun.engine != nil
	syncRun.mu.Unlock()
	if running {
		return errors.New("stop the running sync first")
	}
	return clearSyncHistory()
}
