package proxy

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func newFP() *FileProxy {
	urlValidator = func(string) error { return nil }
	return &FileProxy{Fetcher: Fetcher{Client: http.DefaultClient}}
}

func TestRefreshOnExpiredLink(t *testing.T) {
	var stale, fresh int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/stale" {
			atomic.AddInt32(&stale, 1)
			http.Error(w, "gone", 403)
			return
		}
		atomic.AddInt32(&fresh, 1)
		if r.Header.Get("Range") != "bytes=10-" {
			t.Errorf("range not forwarded: %q", r.Header.Get("Range"))
		}
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Range", "bytes 10-19/20")
		w.WriteHeader(206)
		_, _ = w.Write([]byte("0123456789"))
	}))
	defer up.Close()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/v", nil)
	req.Header.Set("Range", "bytes=10-")
	calls := 0
	newFP().HandlerRefresh(rec, req, up.URL+"/stale", func() (string, error) { calls++; return up.URL + "/fresh", nil }, "", "private, max-age=600")
	if rec.Code != 206 || rec.Body.String() != "0123456789" {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
	if calls != 1 || stale != 1 || fresh != 1 {
		t.Fatalf("calls=%d stale=%d fresh=%d", calls, stale, fresh)
	}
	if rec.Header().Get("Cache-Control") != "private, max-age=600" {
		t.Fatalf("cache-control %q", rec.Header().Get("Cache-Control"))
	}
}

func TestRangeNotSatisfiablePassesThrough(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Range", "bytes */20")
		w.WriteHeader(416)
	}))
	defer up.Close()
	rec := httptest.NewRecorder()
	newFP().HandlerRefresh(rec, httptest.NewRequest("GET", "/v", nil), up.URL, func() (string, error) {
		t.Error("416 must not trigger a refresh")
		return "", nil
	}, "", "private, max-age=600")
	if rec.Code != 416 || rec.Header().Get("Content-Range") != "bytes */20" {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Content-Range"))
	}
	if rec.Header().Get("Cache-Control") != "" {
		t.Fatal("errors must not be cacheable")
	}
}

func TestServerErrorIs502AndUncached(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer up.Close()
	rec := httptest.NewRecorder()
	newFP().HandlerRefresh(rec, httptest.NewRequest("GET", "/v", nil), up.URL, nil, "", "private, max-age=600")
	if rec.Code != 502 || rec.Header().Get("Cache-Control") != "" {
		t.Fatalf("got %d cc=%q", rec.Code, rec.Header().Get("Cache-Control"))
	}
}

func TestByteRangePlaylistSkipsReadAhead(t *testing.T) {
	hp := &HLSProxy{}
	body := "#EXTM3U\n#EXTINF:4,\n#EXT-X-BYTERANGE:100@0\nhttps://x.googlevideo.com/a.ts\n#EXTINF:4,\n#EXT-X-BYTERANGE:100@100\nhttps://x.googlevideo.com/a.ts\n"
	hp.rewrite([]byte(body), "https://x.googlevideo.com/m.m3u8")
	hp.initState()
	if len(hp.next) != 0 {
		t.Fatalf("read-ahead recorded for byterange playlist: %v", hp.next)
	}
	plain := strings.ReplaceAll(body, "#EXT-X-BYTERANGE:100@0\n", "")
	plain = strings.ReplaceAll(plain, "#EXT-X-BYTERANGE:100@100\n", "")
	plain = strings.Replace(plain, "a.ts\n#EXTINF", "a.ts\n#EXTINF", 1)
	hp.rewrite([]byte(plain), "https://x.googlevideo.com/m.m3u8")
	if len(hp.next) == 0 {
		t.Fatal("normal playlist should record read-ahead")
	}
}
