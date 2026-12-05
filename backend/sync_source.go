package backend

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"time"

	"app/internal/accountsync"
	"app/internal/credentials"
	gphotoclient "app/internal/gphotos"
	"app/internal/httpx"
	libgphotos "app/libweb/gphotos"
	"app/libweb/proxy"
)

type syncSource struct {
	email string
	api   *libgphotos.Api
}

func newSyncSource(email string) (*syncSource, error) {
	cfg := CurrentConfig()
	cred := credentials.Select(cfg.Credentials, email)
	if cred == "" {
		return nil, fmt.Errorf("no credentials found for %s", email)
	}
	client, err := gphotoclient.NewClient(gphotoclient.Options{
		Credentials:     cred,
		Proxy:           cfg.Proxy,
		MaxConnsPerHost: maxConnsPerHost,
	})
	if err != nil {
		return nil, err
	}
	return &syncSource{email: credentials.Email(cred), api: &libgphotos.Api{Client: client}}, nil
}

func (s *syncSource) Account() string { return s.email }

func toSyncItem(it *libgphotos.Item) accountsync.Item {
	return accountsync.Item{
		MediaKey:    it.MediaKey,
		DedupKey:    it.DedupKey,
		FileName:    it.FileName,
		Type:        it.Type,
		TimestampMS: it.TimestampUTCMS,
		Size:        it.SizeBytes,
	}
}

func (s *syncSource) ListItems(ctx context.Context, fn func(accountsync.Item) error) error {
	seen := map[string]struct{}{}
	emit := func(page *libgphotos.SyncPage) error {
		for _, it := range page.Items {
			if it.TrashTimestamp != 0 {
				continue
			}
			if _, dup := seen[it.MediaKey]; dup {
				continue
			}
			seen[it.MediaKey] = struct{}{}
			if err := fn(toSyncItem(it)); err != nil {
				return err
			}
		}
		return nil
	}

	log := slog.Default()
	body, err := s.api.GetLibraryState(ctx, "")
	if err != nil {
		return fmt.Errorf("listing library: %w", err)
	}
	page, err := libgphotos.ParseLibraryResponse(body, log)
	if err != nil {
		return fmt.Errorf("listing library: %w", err)
	}
	if err := emit(page); err != nil {
		return err
	}
	for resume := page.ResumeToken; resume != ""; resume = page.ResumeToken {
		if err := ctx.Err(); err != nil {
			return err
		}
		body, err = s.api.GetLibraryPageInit(ctx, resume)
		if err != nil {
			return fmt.Errorf("listing library: %w", err)
		}
		page, err = libgphotos.ParseLibraryResponse(body, log)
		if err != nil {
			return fmt.Errorf("listing library: %w", err)
		}
		if err := emit(page); err != nil {
			return err
		}
	}
	return nil
}

const downloadAttempts = 3

func (s *syncSource) Download(ctx context.Context, item accountsync.Item, destPath string, progress func(done, total int64)) (string, error) {
	var lastErr error
	for attempt := 1; attempt <= downloadAttempts; attempt++ {
		if attempt > 1 {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(time.Duration(attempt) * 2 * time.Second):
			}
		}
		name, retry, err := s.downloadOnce(ctx, item, destPath, progress)
		if err == nil {
			return name, nil
		}
		lastErr = err
		if !retry || ctx.Err() != nil {
			break
		}
	}
	return "", lastErr
}

func (s *syncSource) downloadOnce(ctx context.Context, item accountsync.Item, destPath string, progress func(done, total int64)) (name string, retry bool, err error) {
	info, err := s.api.GetDownloadURLs(ctx, item.MediaKey)
	if err != nil {
		return "", true, err
	}
	url := info.OriginalURL
	if item.Type == "video" && info.VideoURL != "" {
		url = info.VideoURL
	}
	if url == "" {
		for _, u := range []string{info.EditedURL, info.OriginalURL, info.VideoURL} {
			if u != "" {
				url = u
				break
			}
		}
	}
	if url == "" {
		return "", false, fmt.Errorf("no download URL for this item")
	}
	if err := proxy.ValidateGoogleURL(url); err != nil {
		return "", false, err
	}

	bearer, err := s.api.BearerToken()
	if err != nil {
		return "", true, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("User-Agent", s.api.UserAgent())
	req.Header.Set("Accept-Encoding", "identity")

	resp, err := s.api.HTTP().Do(req)
	if err != nil {
		return "", true, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			s.api.InvalidateToken()
		}
		return "", httpx.ShouldRetryStatus(resp.StatusCode) || resp.StatusCode == http.StatusUnauthorized,
			fmt.Errorf("download failed with status %d", resp.StatusCode)
	}

	partPath := destPath + ".part"
	f, err := os.Create(partPath)
	if err != nil {
		return "", false, err
	}
	total := resp.ContentLength
	if total <= 0 {
		total = item.Size
	}
	pw := &progressWriter{w: f, total: total, cb: progress}
	written, copyErr := io.Copy(pw, resp.Body)
	closeErr := f.Close()
	switch {
	case copyErr != nil:
		_ = os.Remove(partPath)
		return "", true, copyErr
	case closeErr != nil:
		_ = os.Remove(partPath)
		return "", false, closeErr
	case resp.ContentLength > 0 && written != resp.ContentLength:
		_ = os.Remove(partPath)
		return "", true, fmt.Errorf("download truncated: got %d of %d bytes", written, resp.ContentLength)
	case written == 0:
		_ = os.Remove(partPath)
		return "", true, fmt.Errorf("download returned an empty file")
	}
	if err := os.Rename(partPath, destPath); err != nil {
		_ = os.Remove(partPath)
		return "", false, err
	}
	return info.FileName, false, nil
}

type progressWriter struct {
	w     io.Writer
	done  int64
	total int64
	cb    func(done, total int64)
	last  time.Time
}

func (p *progressWriter) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	p.done += int64(n)
	if p.cb != nil && time.Since(p.last) > 200*time.Millisecond {
		p.last = time.Now()
		p.cb(p.done, p.total)
	}
	return n, err
}
