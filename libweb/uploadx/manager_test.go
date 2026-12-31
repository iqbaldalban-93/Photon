package uploadx

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"app/internal/resumebatch"
	"app/libweb/configx"
)

func setup(t *testing.T) (*Manager, string) {
	dir := t.TempDir()
	if _, err := configx.Load(filepath.Join(dir, "config")); err != nil {
		t.Fatal(err)
	}
	if err := configx.Update(func(c *configx.Config) { c.DataDir = dir }); err != nil {
		t.Fatal(err)
	}
	temp := filepath.Join(dir, "uploads")
	if err := os.MkdirAll(temp, 0o700); err != nil {
		t.Fatal(err)
	}
	return NewManager(dir, nil), temp
}

func write(t *testing.T, path, data string) string {
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func busy(m *Manager) {
	m.running = true
	m.cancel = make(chan struct{})
}

func TestScanSkipsMissingFile(t *testing.T) {
	setup(t)
	here := write(t, filepath.Join(t.TempDir(), "a.jpg"), "x")
	gone := here + ".gone.jpg"
	var skipped []string
	files, _, err := filterFiles([]string{gone, here}, func() bool { return false }, nil,
		func(p string, _ error) { skipped = append(skipped, p) })
	if err != nil || len(files) != 1 || len(skipped) != 1 {
		t.Fatalf("files=%v skipped=%v err=%v", files, skipped, err)
	}
}

func TestNoBatchIsStranded(t *testing.T) {
	m, _ := setup(t)
	empty := t.TempDir()
	for range 300 {
		var wg sync.WaitGroup
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				m.Upload([]string{empty}, "")
			}()
		}
		wg.Wait()
		if m.running || len(m.queue) != 0 {
			t.Fatalf("stranded: running=%v queue=%d", m.running, len(m.queue))
		}
	}
}

func TestShutdownKeepsQueuedBatches(t *testing.T) {
	m, _ := setup(t)
	busy(m)
	m.Upload([]string{"a.jpg"}, "Trip")
	m.Shutdown()
	m.finishBatch()
	saved := resumebatch.Peek(m.resumePath())
	if saved == nil || saved.Album != "Trip" {
		t.Fatalf("queued batch not kept: %+v", saved)
	}
}

func TestTempCopiesRemovedWithTheirBatch(t *testing.T) {
	m, temp := setup(t)
	mine := write(t, filepath.Join(temp, "a.txt"), "x")
	queued := write(t, filepath.Join(temp, "b.txt"), "x")
	original := write(t, filepath.Join(t.TempDir(), "c.txt"), "x")

	m.Upload([]string{mine, original}, "") // unsupported type: the batch ends at once
	if _, err := os.Stat(mine); err == nil {
		t.Fatal("temp copy left behind")
	}
	if _, err := os.Stat(original); err != nil {
		t.Fatal("removed a file that is not a temp copy")
	}

	busy(m)
	m.Upload([]string{queued}, "")
	m.Cancel()
	if _, err := os.Stat(queued); err == nil {
		t.Fatal("temp copy of a cancelled batch left behind")
	}
}

func TestDeleteFromHostIgnoresTempCopies(t *testing.T) {
	_, temp := setup(t)
	cfg := configx.Photos{DeleteFromHost: true}
	if deletesOriginal(cfg, filepath.Join(temp, "a.jpg")) {
		t.Fatal("a browser temp copy must not go to the Recycle Bin")
	}
	if !deletesOriginal(cfg, filepath.Join(t.TempDir(), "a.jpg")) {
		t.Fatal("a real file should be deleted")
	}
}

// A TIFF holding only DateTimeOriginal = 2019:05:04 10:00:00.
func tiffWithDate() []byte {
	le := binary.LittleEndian
	b := []byte("II*\x00")
	b = le.AppendUint32(b, 8)
	entry := func(tag, typ uint16, count, value uint32) {
		b = le.AppendUint16(b, 1) // entries in this IFD
		b = le.AppendUint16(b, tag)
		b = le.AppendUint16(b, typ)
		b = le.AppendUint32(b, count)
		b = le.AppendUint32(b, value)
		b = le.AppendUint32(b, 0) // no next IFD
	}
	entry(0x8769, 4, 1, 26)
	entry(0x9003, 2, 20, 44)
	return append(b, "2019:05:04 10:00:00\x00"...)
}

func TestUploadTimestampUsesExif(t *testing.T) {
	path := write(t, filepath.Join(t.TempDir(), "IMG_20200101_120000.tif"), string(tiffWithDate()))
	got := uploadTimestamp(path, 1, configx.Photos{UseExifDate: true, SetDateFromFilename: true})
	want := time.Date(2019, 5, 4, 10, 0, 0, 0, time.Local).Unix()
	if got != want {
		t.Fatalf("got %d want %d", got, want)
	}
}

func TestSkipStopsFileInProgress(t *testing.T) {
	m, _ := setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	m.track("a.jpg", cancel)
	m.SkipFile("a.jpg")
	if ctx.Err() == nil {
		t.Fatal("running upload was not stopped")
	}
}

func TestCleanStaleTemp(t *testing.T) {
	_, temp := setup(t)
	copyIn := func(dir string) (string, string) {
		d := filepath.Join(temp, dir)
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
		return d, write(t, filepath.Join(d, "a.jpg"), "x")
	}
	oldDir, old := copyIn("old")
	_, fresh := copyIn("new")
	before := time.Now().Add(-8 * 24 * time.Hour)
	// The age that counts is the folder's: the file carries the photo's own date.
	for _, p := range []string{oldDir, fresh} {
		if err := os.Chtimes(p, before, before); err != nil {
			t.Fatal(err)
		}
	}
	CleanStaleTemp()
	if _, err := os.Stat(old); err == nil {
		t.Fatal("stale copy kept")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal("fresh copy removed")
	}
}

func TestIdleCancelKeepsTheUnfinishedUpload(t *testing.T) {
	m, _ := setup(t)
	if err := resumebatch.Save(m.resumePath(), resumebatch.Batch{Paths: []string{"a.jpg"}}); err != nil {
		t.Fatal(err)
	}
	m.Cancel()
	if resumebatch.Peek(m.resumePath()) == nil {
		t.Fatal("cancel with nothing running removed the resume file")
	}
}

func TestResumeQueuesEverythingBeforeStarting(t *testing.T) {
	m, _ := setup(t)
	busy(m)
	m.ResumeBatches([]resumebatch.Pending{{Paths: []string{"a"}}, {Paths: []string{"b"}}})
	m.Cancel()
	if len(m.queue) != 0 {
		t.Fatal("cancel left resumed batches queued")
	}
}
