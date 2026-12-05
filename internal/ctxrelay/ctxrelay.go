package ctxrelay

import "context"

func RelayCancel(src <-chan struct{}) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	if src != nil {
		go func() {
			select {
			case <-src:
				cancel()
			case <-ctx.Done():
			}
		}()
	}
	return ctx, cancel
}
