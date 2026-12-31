package resumebatch

import (
	"path/filepath"
	"testing"
)

func TestQueuedBatchesSurviveTheCurrentOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "resume.json")
	var tr Tracker
	tr.Start(path, []string{"a"}, "one", false)
	tr.SetQueue(path, []Pending{{Paths: []string{"b", "c"}, Album: "two"}})
	got := Peek(path)
	if got == nil || got.Album != "one" || len(got.Parts()) != 2 {
		t.Fatalf("while running: %+v", got)
	}
	tr.Stop()
	got = Peek(path)
	if got == nil || got.Album != "two" || len(got.Paths) != 2 || len(got.Queued) != 0 {
		t.Fatalf("after current ended: %+v", got)
	}
	tr.SetQueue(path, nil)
	if got = Peek(path); got != nil {
		t.Fatalf("nothing pending, file should be gone: %+v", got)
	}
}
