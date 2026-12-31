package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"app/internal/protox"
	"app/libweb/gphotos"
)

func syncPage(token, resume string) []byte {
	return protox.NewBuilder().Msg(1, func(m *protox.Builder) {
		if resume != "" {
			m.Str(1, resume)
		}
		if token != "" {
			m.Str(6, token)
		}
	}).Bytes_()
}

// fakeAPI serves a first page that points to one more page.
type fakeAPI struct {
	calls    []string
	failPage bool
}

func (f *fakeAPI) GetLibraryState(_ context.Context, tok string) ([]byte, error) {
	f.calls = append(f.calls, "state "+tok)
	return syncPage("NEW", "p2"), nil
}

func (f *fakeAPI) GetLibraryPageInit(_ context.Context, r string) ([]byte, error) {
	f.calls = append(f.calls, "init "+r)
	return syncPage("", ""), nil
}

func (f *fakeAPI) GetLibraryPage(_ context.Context, r, tok string) ([]byte, error) {
	f.calls = append(f.calls, "page "+r+" "+tok)
	if f.failPage {
		return nil, errors.New("network down")
	}
	return syncPage("", ""), nil
}

func newTestSync(t *testing.T) (*Index, *SyncManager) {
	ix, err := NewIndexAt(filepath.Join(t.TempDir(), "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	return ix, NewSyncManager(ix, slog.Default())
}

func TestInitialSyncKeepsTokenAcrossPages(t *testing.T) {
	ix, sm := newTestSync(t)
	if err := sm.initialSync(context.Background(), &fakeAPI{}); err != nil {
		t.Fatal(err)
	}
	if tok, resume, _ := ix.Tokens(); tok != "NEW" || resume != "" {
		t.Fatalf("token=%q resume=%q, want NEW and empty", tok, resume)
	}
}

func TestInterruptedInitialSyncResumesThenAsksForChanges(t *testing.T) {
	ix, sm := newTestSync(t)
	ix.SetTokens("T1", "p7")
	api := &fakeAPI{}
	if err := sm.initialSync(context.Background(), api); err != nil {
		t.Fatal(err)
	}
	want := []string{"init p7", "state T1", "page p2 T1"}
	if !slices.Equal(api.calls, want) {
		t.Fatalf("calls %q, want %q", api.calls, want)
	}
}

func TestFailedDeltaKeepsOldToken(t *testing.T) {
	ix, sm := newTestSync(t)
	ix.SetTokens("OLD", "")
	if err := sm.deltaSync(context.Background(), &fakeAPI{failPage: true}); err == nil {
		t.Fatal("want error")
	}
	if tok, _, _ := ix.Tokens(); tok != "OLD" {
		t.Fatalf("token=%q, want OLD so the changes are fetched again", tok)
	}
}

func TestFullSyncDropsOldItems(t *testing.T) {
	ix, sm := newTestSync(t)
	ix.ApplyPage(&gphotos.SyncPage{Items: []*Item{{MediaKey: "gone"}}})
	if err := sm.sync(context.Background(), &fakeAPI{}, true); err != nil {
		t.Fatal(err)
	}
	if _, ok := ix.GetItem("gone"); ok {
		t.Fatal("item deleted on the server would stay listed forever")
	}
}

type offlineAPI struct{ fakeAPI }

func (*offlineAPI) GetLibraryState(context.Context, string) ([]byte, error) {
	return nil, errors.New("offline")
}

func TestFullSyncWhileOfflineKeepsTheLibrary(t *testing.T) {
	ix, sm := newTestSync(t)
	ix.ApplyPage(&gphotos.SyncPage{Items: []*Item{{MediaKey: "keep"}}})
	if err := sm.sync(context.Background(), &offlineAPI{}, true); err == nil {
		t.Fatal("want error")
	}
	if _, ok := ix.GetItem("keep"); !ok {
		t.Fatal("cached library was emptied")
	}
}

// Earlier versions could leave a finished or half-finished library without its sync token.
func TestLostTokenIsRecoveredByAFullListing(t *testing.T) {
	for _, state := range []struct {
		resume string
		done   bool
	}{{"", true}, {"p9", false}} {
		ix, sm := newTestSync(t)
		ix.SetTokens("", state.resume)
		if state.done {
			ix.SetInitDone()
		}
		api := &fakeAPI{}
		if err := sm.sync(context.Background(), api, false); err != nil {
			t.Fatal(err)
		}
		if tok, _, _ := ix.Tokens(); tok != "NEW" || api.calls[0] != "state " {
			t.Fatalf("%+v: token=%q calls=%q", state, tok, api.calls)
		}
	}
}

func TestParallelSavesKeepValidFile(t *testing.T) {
	ix, _ := newTestSync(t)
	for i := range 3000 {
		k := fmt.Sprint(i)
		ix.items[k] = &Item{MediaKey: k, DedupKey: k}
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 15 {
				ix.TrashItems([]string{fmt.Sprint(i)}, 1)
				if err := ix.Save(); err != nil {
					t.Error(err)
					return
				}
				if raw, err := os.ReadFile(ix.path); err != nil || !json.Valid(raw) {
					t.Error("library file is broken")
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestBulkTrashAndDelete(t *testing.T) {
	ix, _ := newTestSync(t)
	ix.ApplyPage(&gphotos.SyncPage{Items: []*Item{{MediaKey: "a", DedupKey: "1"}, {MediaKey: "b", DedupKey: "2"}, {MediaKey: "c", DedupKey: "3"}}})
	ix.TrashItems([]string{"1", "3"}, 9)
	ix.SetArchivedLocal([]string{"2"}, true)
	a, _ := ix.GetItem("a")
	b, _ := ix.GetItem("b")
	if a.TrashTimestamp != 9 || b.TrashTimestamp != 0 || !b.IsArchived || a.IsArchived {
		t.Fatalf("a=%+v b=%+v", a, b)
	}
	ix.DeleteLocal([]string{"1", "2"})
	if len(ix.items) != 1 || ix.items["c"] == nil {
		t.Fatalf("left %v", ix.items)
	}
}

func TestSortTiesHaveStableOrder(t *testing.T) {
	ix, _ := newTestSync(t)
	var items []*Item
	for i := range 50 {
		items = append(items, &Item{MediaKey: fmt.Sprintf("%02d", i), FileName: "same.jpg", SizeBytes: 1})
	}
	ix.ApplyPage(&gphotos.SyncPage{Items: items})
	for _, order := range []string{"name", "size", "dur", "old"} {
		res := ix.Query(QuerySpec{Sort: order, Limit: 100})
		if !slices.IsSortedFunc(res.Items, func(a, b *Item) int { return strings.Compare(a.MediaKey, b.MediaKey) }) {
			t.Errorf("sort %s: equal items are in random order", order)
		}
	}
}
