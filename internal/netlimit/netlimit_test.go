package netlimit_test

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"app/internal/httpx"
	"app/internal/netlimit"
)

// 512 KB at 256 KB/s should take about 2 s in either direction, shared by parallel requests.
func TestLimits(t *testing.T) {
	payload := make([]byte, 256<<10)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, _ := io.Copy(io.Discard, r.Body)
		if n == 0 {
			_, _ = w.Write(payload)
		}
	}))
	defer srv.Close()
	defer netlimit.Set(0, 0)

	client, err := httpx.NewClientWithProxy("", httpx.ClientOptions{})
	if err != nil {
		t.Fatal(err)
	}
	client.Transport.(*http.Transport).TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig

	run := func(upload bool) time.Duration {
		start := time.Now()
		done := make(chan error, 2)
		for range 2 {
			go func() {
				var body io.Reader
				if upload {
					body = bytes.NewReader(payload)
				}
				req, _ := http.NewRequest(http.MethodPost, srv.URL, body)
				resp, err := client.Do(req)
				if err == nil {
					_, err = io.Copy(io.Discard, resp.Body)
					_ = resp.Body.Close()
				}
				done <- err
			}()
		}
		for range 2 {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		return time.Since(start)
	}

	for _, tc := range []struct {
		name            string
		up, down        int
		upload, limited bool
	}{
		{"upload limited", 256, 0, true, true},
		{"download limited", 0, 256, false, true},
		{"download unaffected by upload limit", 256, 0, false, false},
		{"unlimited", 0, 0, true, false},
	} {
		netlimit.Set(tc.up, tc.down)
		got := run(tc.upload)
		t.Logf("%s: %v", tc.name, got)
		if tc.limited && (got < 1700*time.Millisecond || got > 3*time.Second) {
			t.Errorf("%s: took %v, want about 2s", tc.name, got)
		}
		if !tc.limited && got > time.Second {
			t.Errorf("%s: took %v, want fast", tc.name, got)
		}
	}
}
