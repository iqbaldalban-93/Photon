package library

import (
	"log/slog"
	"testing"

	"app/internal/protox"
	"app/libweb/gphotos"
)

// Deletion entries: type 1 is a media item, types 4 and 6 are collections.
func deletionBody(kind int64, field, sub int, key string) []byte {
	return protox.NewBuilder().Msg(1, func(top *protox.Builder) {
		top.Msg(9, func(d *protox.Builder) {
			d.Msg(1, func(d1 *protox.Builder) {
				d1.Int(1, kind)
				d1.Msg(field, func(m *protox.Builder) { m.Str(sub, key) })
			})
		})
	}).Bytes_()
}

func TestDeletedAlbumLeavesTheLibrary(t *testing.T) {
	for name, body := range map[string][]byte{
		"type 4": deletionBody(4, 5, 2, "AL"),
		"type 6": deletionBody(6, 7, 1, "AL"),
	} {
		page, err := gphotos.ParseLibraryResponse(body, slog.Default())
		if err != nil {
			t.Fatal(err)
		}
		ix, _ := newTestSync(t)
		ix.ApplyPage(&gphotos.SyncPage{
			Items:  []*Item{{MediaKey: "m", CollectionIDs: []string{"AL", "KEEP"}}},
			Albums: []*Album{{Key: "AL"}, {Key: "KEEP"}},
		})
		ix.ApplyPage(page)
		if _, ok := ix.GetAlbum("AL"); ok {
			t.Errorf("%s: deleted album is still listed", name)
		}
		if _, ok := ix.GetAlbum("KEEP"); !ok {
			t.Errorf("%s: other album was removed", name)
		}
		if got := ix.items["m"]; got == nil || len(got.CollectionIDs) != 1 || got.CollectionIDs[0] != "KEEP" {
			t.Errorf("%s: photo = %+v, want it kept, only in KEEP", name, got)
		}
	}
}

// A collection deletion must never remove a photo, even if the keys match.
func TestCollectionDeletionKeepsPhotos(t *testing.T) {
	page, err := gphotos.ParseLibraryResponse(deletionBody(4, 5, 2, "m"), slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	ix, _ := newTestSync(t)
	ix.ApplyPage(&gphotos.SyncPage{Items: []*Item{{MediaKey: "m"}}})
	ix.ApplyPage(page)
	if ix.items["m"] == nil {
		t.Fatal("photo was removed")
	}
}
