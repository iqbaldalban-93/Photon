package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"app/backend"
	"app/internal/accountsync"
	"app/internal/credentials"
	"app/internal/mediatypes"
)

type core struct {
	cm      *backend.ConfigManager
	syncSvc *backend.SyncService
	watch   *backend.WatchService
	app     *consoleApp
	uploads *backend.UploadManager

	watching bool
	prefs    prefs
	logFile  *os.File
	quit     chan struct{}
}

type prefs struct {
	Album     string `json:"album"`
	AlbumName string `json:"albumName"`
	Accent    string `json:"accent"`
	Compact   bool   `json:"compact"`
	NoMouse   bool   `json:"noMouse"`
}

func newCore() (*core, error) {
	if err := backend.LoadConfig(); err != nil {
		slog.Warn("config could not be read", "error", err)
	}
	c := &core{cm: &backend.ConfigManager{}, syncSvc: &backend.SyncService{}, watch: &backend.WatchService{}}

	log := slog.Default()
	if f, err := openLogFile(); err == nil {
		c.logFile = f
		log = slog.New(slog.NewTextHandler(f, &slog.HandlerOptions{Level: slog.LevelInfo}))
		slog.SetDefault(log)
	} else {
		log = slog.New(slog.NewTextHandler(discard{}, nil))
		slog.SetDefault(log)
	}

	c.app = &consoleApp{log: log, tracker: newUploadTracker()}
	c.uploads = backend.NewUploadManager(c.app)
	c.loadPrefs()
	c.quit = make(chan struct{})
	go c.watchSyncDone()

	backend.CleanSyncTemp()
	backend.StartLibraryWebIfEnabled()
	return c, nil
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

func dataDir() string {
	if backend.ConfigPath == "" {
		return "."
	}
	return filepath.Dir(backend.ConfigPath)
}

func logPath() string { return filepath.Join(dataDir(), "Photon-console.log") }

func openLogFile() (*os.File, error) {
	_ = os.MkdirAll(dataDir(), 0o755)
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if st, err := os.Stat(logPath()); err == nil && st.Size() > 2<<20 {
		flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	}
	return os.OpenFile(logPath(), flags, 0o600)
}

func (c *core) prefsPath() string { return filepath.Join(dataDir(), "console.json") }

func (c *core) loadPrefs() {
	b, err := os.ReadFile(c.prefsPath())
	if err != nil {
		return
	}
	_ = json.Unmarshal(b, &c.prefs)
}

func (c *core) savePrefs() {
	b, err := json.MarshalIndent(c.prefs, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(dataDir(), 0o755)
	_ = os.WriteFile(c.prefsPath(), b, 0o600)
}

func (c *core) shutdown() {
	close(c.quit)
	c.watch.Shutdown()
	backend.StopSync()
	backend.StopLibraryWeb()
	if c.logFile != nil {
		_ = c.logFile.Close()
	}
}

func (c *core) cfg() backend.Config { return backend.CurrentConfig() }

func (c *core) accounts() []string { return backend.AccountEmails(c.cfg()) }

func (c *core) selectedAccount() string {
	cfg := c.cfg()
	emails := backend.AccountEmails(cfg)
	if cfg.Selected != "" {
		for _, e := range emails {
			if credentials.Matches(e, cfg.Selected) {
				return e
			}
		}
	}
	if len(emails) > 0 {
		return emails[0]
	}
	return ""
}

func (c *core) selectAccount(email string) { c.cm.SetSelected(email) }

func (c *core) removeAccount(email string) error { return c.cm.RemoveCredentials(email) }

func (c *core) addToken(token string) (string, error) { return c.cm.AddGoogleAccount(token) }

func (c *core) addCredential(cred string) (email string, needsBinding bool, err error) {
	cred = strings.TrimSpace(cred)
	if err := c.cm.AddCredentials(cred); err != nil {
		return "", false, err
	}
	return credentials.Email(cred), c.cm.CredentialNeedsTokenBinding(cred), nil
}

func (c *core) addBindingFromADB(email string) error { return c.cm.AddTokenBindingAliasFromADB(email) }

type album struct {
	Key   string
	Name  string
	Count int64
}

func (c *core) listAlbums() ([]album, error) {
	api, err := backend.NewApi()
	if err != nil {
		return nil, err
	}
	infos, err := api.ListAlbums()
	if err != nil {
		return nil, err
	}
	out := make([]album, 0, len(infos))
	for _, a := range infos {
		out = append(out, album{Key: a.Key, Name: a.Name, Count: a.ItemCount})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

func isAlbumKey(s string) bool { return backend.IsAlbumKey(s) }

func albumDescription(v string) string {
	v = strings.TrimSpace(v)
	switch {
	case v == "":
		return "No album (library only)"
	case isAlbumKey(v):
		return "Existing album"
	}
	return "New album “" + v + "”"
}

func (c *core) supported(name string) bool {
	if c.cfg().DisableUnsupportedFilesFilter {
		return true
	}
	return mediatypes.IsSupportedByGooglePhotos(name)
}

func (c *core) startUpload(paths []string, album string) error {
	if c.selectedAccount() == "" {
		return errors.New("no Google account yet: add one under Accounts first")
	}
	if len(paths) == 0 {
		return errors.New("nothing selected")
	}
	go c.uploads.Upload(c.app, paths, album)
	return nil
}

func (c *core) pauseUploads()  { c.uploads.Pause() }
func (c *core) resumeUploads() { c.uploads.Resume() }
func (c *core) cancelUploads() {
	c.app.tracker.markCancelled()
	c.uploads.Cancel()
}

func (c *core) resumable() *backend.ResumableBatch {
	return backend.LoadAndClearResumableBatch()
}

// resumeUpload restarts every saved batch, in order: the first runs, the rest queue.
func (c *core) resumeUpload(batch *backend.ResumableBatch) error {
	if c.selectedAccount() == "" {
		return errors.New("no Google account yet: add one under Accounts first")
	}
	go c.uploads.ResumeBatches(c.app, batch.Parts())
	return nil
}

type toggle struct {
	Title, Desc string
	Get         func() bool
	Set         func(bool)
}

func (c *core) toggles() map[string][]toggle {
	cm := c.cm
	cfg := c.cfg
	return map[string][]toggle{
		"Quality and dates": {
			{"Original quality", "No compression. Counts against your storage quota.", func() bool { return cfg().UseQuota }, cm.SetUseQuota},
			{"Storage saver", "Compress photos and videos to use less space.", func() bool { return cfg().Saver }, cm.SetSaver},
			{"Use the date the photo was taken", "Reads the EXIF capture date instead of the file date.", func() bool { return cfg().UseExifDate }, cm.SetUseExifDate},
			{"Read the date from the file name", "Used when a file has no capture date.", func() bool { return cfg().SetDateFromFilename }, cm.SetSetDateFromFilename},
		},
		"While uploading": {
			{"Include subfolders", "Scan inside folders you choose.", func() bool { return cfg().Recursive }, cm.SetRecursive},
			{"Retry failed files", "Tries each failed file once more, 10 seconds after the batch ends.", func() bool { return cfg().AutoRetryFailed }, cm.SetAutoRetryFailed},
			{"Upload duplicates too", "Skips the duplicate check and sends everything.", func() bool { return cfg().ForceUpload }, cm.SetForceUpload},
			{"Try unsupported file types", "Sends files Google Photos may reject.", func() bool { return cfg().DisableUnsupportedFilesFilter }, cm.SetDisableUnsupportedFilesFilter},
			{"Move originals to the Recycle Bin", "Once a file is uploaded, the copy on this computer is moved to the trash.", func() bool { return cfg().DeleteFromHost }, cm.SetDeleteFromHost},
			{"Delete originals permanently", "Only applies when the option above is on. Skips the Recycle Bin, so deleted files cannot be recovered.", func() bool { return cfg().PermanentDelete }, cm.SetPermanentDelete},
		},
		"App": {
			{"Notify me when uploads finish", "Shows a system notification once every batch is done.", func() bool { return cfg().NotifyOnComplete }, cm.SetNotifyOnComplete},
		},
	}
}

func (c *core) setThreads(n int)        { c.cm.SetUploadThreads(n) }
func (c *core) setProxy(p string) error { return c.cm.SetProxy(p) }

func (c *core) historyCount() int64 { return c.cm.GetUploadHistoryCount() }
func (c *core) clearHistory() error { return c.cm.ClearUploadHistory() }
func (c *core) configPath() string  { return backend.ConfigPath }
func (c *core) hasPortableData() bool {
	return strings.Contains(strings.ToLower(filepath.ToSlash(backend.ConfigPath)), "/data/")
}

func (c *core) watched() []backend.WatchedFolder { return c.cfg().WatchedFolders }

func (c *core) startWatching() error {
	if c.watching {
		return nil
	}
	if c.selectedAccount() == "" {
		return errors.New("no Google account yet: add one under Accounts first")
	}
	if err := backend.AttachWatchService(c.watch, c.app, c.uploads); err != nil {
		return err
	}
	c.watching = true
	return nil
}

func (c *core) stopWatching() {
	if c.watching {
		c.watch.Shutdown()
		c.watching = false
	}
}

func (c *core) addWatched(path, album string) error { return c.watch.AddWatchedFolder(path, album) }
func (c *core) removeWatched(path string) error     { return c.watch.RemoveWatchedFolder(path) }
func (c *core) setWatchedAlbum(path, album string) error {
	return c.watch.SetWatchedFolderAlbum(path, album)
}
func (c *core) setWatchedEnabled(path string, on bool) error {
	return c.watch.SetWatchedFolderEnabled(path, on)
}
func (c *core) watchPaused() bool     { return c.watch.IsPaused() }
func (c *core) setWatchPaused(p bool) { c.watch.SetPaused(p) }

type syncSettings struct {
	Source  string
	Targets []string
	Threads int
}

func (c *core) syncSettings() syncSettings {
	cfg := c.cfg()
	return syncSettings{Source: cfg.SyncSource, Targets: cfg.SyncTargets, Threads: cfg.SyncThreads}
}

func (c *core) setSyncSource(email string) error     { return c.syncSvc.SetSyncSource(email) }
func (c *core) setSyncTargets(emails []string) error { return c.syncSvc.SetSyncTargets(emails) }
func (c *core) setSyncThreads(n int)                 { c.syncSvc.SetSyncThreads(n) }
func (c *core) startSync() error                     { return c.syncSvc.StartSync() }
func (c *core) pauseSync()                           { c.syncSvc.PauseSync() }
func (c *core) resumeSync()                          { c.syncSvc.ResumeSync() }
func (c *core) cancelSync()                          { c.syncSvc.CancelSync() }
func (c *core) syncStatus() accountsync.Status       { return c.syncSvc.GetSyncStatus() }
func (c *core) syncHistoryCount() int64              { return c.syncSvc.GetSyncHistoryCount() }
func (c *core) clearSyncHistory() error              { return c.syncSvc.ClearSyncHistory() }

func (c *core) syncRunning() bool {
	switch c.syncStatus().Phase {
	case accountsync.PhaseListing, accountsync.PhaseSyncing, accountsync.PhasePaused:
		return true
	}
	return false
}

type libraryStatus struct {
	Enabled, Running, LAN bool
	Port                  int
	URLs                  []string
	Error                 string
}

func toLib(s backend.LibraryWebStatus) libraryStatus {
	return libraryStatus{Enabled: s.Enabled, Running: s.Running, LAN: s.LAN, Port: s.Port, URLs: s.URLs, Error: s.Error}
}

func (c *core) libraryStatus() libraryStatus { return toLib(c.cm.GetLibraryWebStatus()) }
func (c *core) setLibraryEnabled(on bool) libraryStatus {
	return toLib(c.cm.SetLibraryWebEnabled(on))
}
func (c *core) setLibraryLAN(on bool) libraryStatus { return toLib(c.cm.SetLibraryWebLAN(on)) }
func (c *core) setLibraryPort(p int) (libraryStatus, error) {
	s, err := c.cm.SetLibraryWebPort(p)
	return toLib(s), err
}

func (c *core) watchSyncDone() {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	wasRunning := false
	for {
		select {
		case <-c.quit:
			return
		case <-tick.C:
		}
		st := c.syncStatus()
		running := false
		switch st.Phase {
		case accountsync.PhaseListing, accountsync.PhaseSyncing, accountsync.PhasePaused:
			running = true
		}
		if wasRunning && !running {
			switch st.Phase {
			case accountsync.PhaseDone:
				backend.NotifyDesktop(fmt.Sprintf("Sync complete - %d copied, %d already there, %d failed", st.Copied, st.Existed, st.Failed))
			case accountsync.PhaseFailed:
				backend.NotifyDesktop("Sync failed - open Photon Console for details")
			case accountsync.PhaseCancelled:
				backend.NotifyDesktop(fmt.Sprintf("Sync cancelled - %d copied so far", st.Copied))
			}
		}
		wasRunning = running
	}
}
