package accountsync

import (
	"context"
	"time"
)

type Item struct {
	MediaKey    string
	DedupKey    string
	FileName    string
	Type        string
	TimestampMS int64
	Size        int64
}

type Source interface {
	Account() string
	ListItems(ctx context.Context, fn func(Item) error) error
	Download(ctx context.Context, item Item, destPath string, progress func(done, total int64)) (fileName string, err error)
}

type Target interface {
	Account() string
	FindByHash(ctx context.Context, sha1 []byte) (string, error)
	Upload(ctx context.Context, path, fileName string, sha1 []byte, timestamp int64, progress func(done, total int64)) (string, error)
}

type Outcome string

const (
	OutcomeUploaded Outcome = "uploaded"
	OutcomeExists   Outcome = "exists"
)

type Record struct {
	Source         string
	Target         string
	MediaKey       string
	FileName       string
	SHA1           []byte
	TargetMediaKey string
	Outcome        Outcome
	At             time.Time
}

type History interface {
	Done(source, target, mediaKey string) bool
	Record(r Record) error
}
