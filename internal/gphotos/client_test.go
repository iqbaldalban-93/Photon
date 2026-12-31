package gphotos

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"app/internal/gauth"
)

type hang chan struct{}

func (h hang) RoundTrip(*http.Request) (*http.Response, error) {
	<-h
	return nil, errors.New("closed")
}

func TestCancelDuringSignInReturnsAtOnce(t *testing.T) {
	release := make(hang)
	defer close(release)
	c := &Client{tokens: gauth.NewTokenSource("Email=a", &http.Client{Transport: release})}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)

	done := make(chan error, 2)
	go func() { _, err := c.DoProto(ctx, "http://example.invalid", nil, false); done <- err }()
	go func() { _, _, err := c.DoProtoHeader(ctx, "http://example.invalid", nil, false, nil); done <- err }()
	for range 2 {
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("still waiting for sign-in after cancel")
		}
	}
}
