package backend

import (
	"path/filepath"

	"app/internal/resumebatch"
)

type ResumableBatch = resumebatch.Batch

type ResumableBatchInfo struct {
	Files  []string              `json:"Files"`
	Album  string                `json:"Album"`
	Total  int                   `json:"Total"`
	Dedupe bool                  `json:"Dedupe,omitempty"`
	Queued []resumebatch.Pending `json:"Queued,omitempty"`
}

func NewResumableBatchInfo(b *ResumableBatch) ResumableBatchInfo {
	total := b.Total
	for _, q := range b.Queued {
		total += len(q.Paths)
	}
	return ResumableBatchInfo{Files: b.Paths, Album: b.Album, Total: total, Dedupe: b.Dedupe, Queued: b.Queued}
}

func resumeFilePath() string {
	dir := filepath.Dir(ConfigPath)
	if dir == "" || dir == "." {
		dir = filepath.Join(getUserConfigDir(), "Photon")
	}
	return filepath.Join(dir, "resume_batch.json")
}

func LoadAndClearResumableBatch() *ResumableBatch {
	return resumebatch.LoadAndClear(resumeFilePath())
}
