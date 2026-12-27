package backend

import (
	"database/sql"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"app/internal/accountsync"
)

func migrateSyncHistory(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS sync_history (
		source           TEXT NOT NULL,
		target           TEXT NOT NULL,
		media_key        TEXT NOT NULL,
		file_name        TEXT NOT NULL,
		sha1             BLOB NOT NULL,
		target_media_key TEXT NOT NULL,
		outcome          TEXT NOT NULL,
		synced_at        INTEGER NOT NULL,
		PRIMARY KEY (source, target, media_key)
	)`)
	if err != nil {
		return err
	}
	_, err = db.Exec(`CREATE INDEX IF NOT EXISTS idx_sync_history_synced_at ON sync_history(synced_at)`)
	return err
}

func syncKey(source, target, mediaKey string) string {
	return strings.ToLower(source) + "\x00" + strings.ToLower(target) + "\x00" + mediaKey
}

type sqlSyncHistory struct {
	db   *sql.DB
	mu   sync.RWMutex
	done map[string]struct{}
}

func newSQLSyncHistory(source string) (*sqlSyncHistory, error) {
	db, err := historyDB()
	if err != nil {
		return nil, fmt.Errorf("sync history unavailable: %w", err)
	}
	h := &sqlSyncHistory{db: db, done: map[string]struct{}{}}
	rows, err := db.Query(`SELECT target, media_key FROM sync_history WHERE lower(source) = lower(?)`, source)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var target, key string
		if err := rows.Scan(&target, &key); err != nil {
			return nil, err
		}
		h.done[syncKey(source, target, key)] = struct{}{}
	}
	return h, rows.Err()
}

func (h *sqlSyncHistory) Done(source, target, mediaKey string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	_, ok := h.done[syncKey(source, target, mediaKey)]
	return ok
}

func (h *sqlSyncHistory) Record(r accountsync.Record) error {
	at := r.At
	if at.IsZero() {
		at = time.Now()
	}
	_, err := h.db.Exec(`INSERT OR REPLACE INTO sync_history
		(source, target, media_key, file_name, sha1, target_media_key, outcome, synced_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		strings.ToLower(r.Source), strings.ToLower(r.Target), r.MediaKey, r.FileName, r.SHA1,
		r.TargetMediaKey, string(r.Outcome), at.Unix())
	if err != nil {
		slog.Warn("could not record sync history", "error", err)
		return err
	}
	h.mu.Lock()
	h.done[syncKey(r.Source, r.Target, r.MediaKey)] = struct{}{}
	h.mu.Unlock()
	return nil
}

func countSyncHistory() int64 {
	db, err := historyDB()
	if err != nil {
		return 0
	}
	var n int64
	if err := db.QueryRow(`SELECT COUNT(*) FROM (SELECT DISTINCT source, media_key FROM sync_history)`).Scan(&n); err != nil {
		return 0
	}
	return n
}

func clearSyncHistory() error {
	db, err := historyDB()
	if err != nil {
		return err
	}
	_, err = db.Exec(`DELETE FROM sync_history`)
	return err
}
