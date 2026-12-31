package gphotos

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"app/internal/credentials"
	"app/internal/gauth"
	"app/internal/httpx"
)

const (
	PhotosCreateMediaItemsEndpoint = "https://photosdata-pa.googleapis.com/6439526531001121323/16538846908252377752"
	HashCheckEndpoint              = "https://photosdata-pa.googleapis.com/6439526531001121323/5084965799730810217"
	CreateAlbumEndpoint            = "https://photosdata-pa.googleapis.com/6439526531001121323/8386163679468898444"
	AddMediaToAlbumEndpoint        = "https://photosdata-pa.googleapis.com/6439526531001121323/484917746253879292"
	DeleteAlbumEndpoint            = "https://photosdata-pa.googleapis.com/6439526531001121323/11165707358190966680"
	RenameAlbumEndpoint            = "https://photosdata-pa.googleapis.com/6439526531001121323/16466587394238175348"

	defaultModel           = "Pixel XL"
	defaultMake            = "Google"
	clientVersionCodeInt64 = int64(49029607)
	androidAPIVersionInt64 = int64(28)

	RequestTimeout = 2 * time.Minute
)

type CommitDevice struct {
	Model   string
	Quality int64
}

func DeviceFromFlags(saver, useQuota bool) CommitDevice {
	model := defaultModel
	quality := int64(3)
	if saver {
		model = "Pixel 2"
		quality = 1
	}
	if useQuota {
		model = "Pixel 8"
	}
	return CommitDevice{Model: model, Quality: quality}
}

type Options struct {
	Credentials     string
	Proxy           string
	MaxConnsPerHost int
	CommitRetry     *httpx.RetryConfig
}

type Client struct {
	authData  string
	language  string
	userAgent string
	model     string
	make      string

	client   *http.Client
	tokens   *gauth.TokenSource
	uploader *gauth.Uploader

	commitRetry *httpx.RetryConfig
}

func NewClient(opts Options) (*Client, error) {
	params, ok := credentials.Values(opts.Credentials)
	if !ok {
		return nil, fmt.Errorf("failed to parse credentials")
	}

	client, err := httpx.NewClientWithProxy(opts.Proxy, httpx.ClientOptions{
		MaxConnsPerHost:       opts.MaxConnsPerHost,
		ResponseHeaderTimeout: 3 * time.Minute,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create HTTP client: %w", err)
	}

	language := params.Get("lang")
	if language == "" {
		language = "en_US"
	}
	userAgent := fmt.Sprintf(
		"com.google.android.apps.photos/%d (Linux; U; Android 9; %s; %s; Build/PQ2A.190205.001; Cronet/127.0.6510.5) (gzip)",
		clientVersionCodeInt64, language, defaultModel,
	)
	tokens := gauth.NewTokenSource(strings.TrimSpace(opts.Credentials), client)

	return &Client{
		authData:  strings.TrimSpace(opts.Credentials),
		language:  language,
		userAgent: userAgent,
		model:     defaultModel,
		make:      defaultMake,
		client:    client,
		tokens:    tokens,
		uploader: &gauth.Uploader{
			Client:    client,
			Tokens:    tokens,
			Language:  language,
			UserAgent: userAgent,
		},
		commitRetry: opts.CommitRetry,
	}, nil
}

func (c *Client) Email() string {
	return credentials.Email(c.authData)
}

func (c *Client) AuthData() string { return c.authData }

func (c *Client) BearerToken() (string, error) {
	return c.tokens.BearerToken()
}

// bearerCtx is BearerToken that stops waiting when ctx ends. The shared sign-in
// request carries on and fills the cache for the next file.
func (c *Client) bearerCtx(ctx context.Context) (string, error) {
	type result struct {
		token string
		err   error
	}
	ch := make(chan result, 1)
	go func() {
		token, err := c.BearerToken()
		ch <- result{token, err}
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case r := <-ch:
		return r.token, r.err
	}
}

func (c *Client) InvalidateToken() {
	c.tokens.Invalidate()
}

func (c *Client) HTTP() *http.Client { return c.client }

func (c *Client) UserAgent() string { return c.userAgent }

func (c *Client) protoHeaders(bearer string, withExt bool) map[string]string {
	h := map[string]string{
		"Accept-Encoding": "gzip",
		"Accept-Language": c.language,
		"Content-Type":    "application/x-protobuf",
		"User-Agent":      c.userAgent,
		"Authorization":   "Bearer " + bearer,
	}
	if withExt {
		h["x-goog-ext-173412678-bin"] = "CgcIAhClARgC"
		h["x-goog-ext-174067345-bin"] = "CgIIAg=="
	}
	return h
}

func (c *Client) DoProto(ctx context.Context, endpoint string, body []byte, withExt bool) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, RequestTimeout)
	defer cancel()
	bearer, err := c.bearerCtx(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get bearer token: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	for k, v := range c.protoHeaders(bearer, withExt) {
		req.Header.Set(k, v)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == http.StatusUnauthorized {
			c.InvalidateToken()
		}
		return nil, httpx.NewStatusError(resp)
	}
	return httpx.ReadResponseBody(resp)
}

func (c *Client) DoProtoHeader(ctx context.Context, endpoint string, body []byte, withExt bool, extraHeaders map[string]string) ([]byte, http.Header, error) {
	ctx, cancel := context.WithTimeout(ctx, RequestTimeout)
	defer cancel()
	bearer, err := c.bearerCtx(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get bearer token: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create request: %w", err)
	}
	for k, v := range c.protoHeaders(bearer, withExt) {
		req.Header.Set(k, v)
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == http.StatusUnauthorized {
			c.InvalidateToken()
		}
		return nil, nil, httpx.NewStatusError(resp)
	}
	header := resp.Header
	bodyBytes, err := httpx.ReadResponseBody(resp)
	return bodyBytes, header, err
}
