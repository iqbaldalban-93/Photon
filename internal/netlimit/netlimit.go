// Package netlimit caps the app's outgoing connections to a shared upload and download speed.
package netlimit

import (
	"context"
	"net"
	"sync"
	"time"
)

type limiter struct {
	mu   sync.Mutex
	rate int // bytes per second, 0 = unlimited
	next time.Time
}

var up, down limiter

// Set applies limits in KB/s to open and future connections. 0 or less means unlimited.
func Set(uploadKBps, downloadKBps int) {
	up.set(uploadKBps * 1024)
	down.set(downloadKBps * 1024)
}

func (l *limiter) set(rate int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if rate = max(rate, 0); rate != l.rate {
		l.rate, l.next = rate, time.Time{}
	}
}

// chunk shrinks a transfer to about 100 ms worth, so speed stays smooth and no sleep is long.
func (l *limiter) chunk(n int) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.rate == 0 {
		return n
	}
	return min(n, max(1024, min(32<<10, l.rate/10)))
}

// wait books n bytes on the shared timeline and sleeps until their turn has passed.
func (l *limiter) wait(n int) {
	l.mu.Lock()
	if l.rate == 0 || n <= 0 {
		l.mu.Unlock()
		return
	}
	now := time.Now()
	// Allow 100 ms of credit so timer overshoot does not lower the average.
	if floor := now.Add(-100 * time.Millisecond); l.next.Before(floor) {
		l.next = floor
	}
	l.next = l.next.Add(time.Duration(n) * time.Second / time.Duration(l.rate))
	d := l.next.Sub(now)
	l.mu.Unlock()
	time.Sleep(d)
}

type conn struct{ net.Conn }

func (c conn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b[:down.chunk(len(b))])
	down.wait(n)
	return n, err
}

func (c conn) Write(b []byte) (written int, err error) {
	for len(b) > 0 {
		size := up.chunk(len(b))
		up.wait(size)
		n, err := c.Conn.Write(b[:size])
		written += n
		if err != nil {
			return written, err
		}
		b = b[size:]
	}
	return written, nil
}

type DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error)

// Dial wraps a transport's dialer so its connections obey the limits.
func Dial(dial DialFunc) DialFunc {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := dial(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return conn{c}, nil
	}
}
