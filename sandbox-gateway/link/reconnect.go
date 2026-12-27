package link

import (
	"context"
	"math/rand/v2"
	"time"
)

// Retry only the registration. The Runner and its workers live for the
// parent context, across both a Gateway drain and a temporary loss of reachability.
func keepRegistered(ctx context.Context, connect func() error, report func(error)) error {
	const (
		initialDelay = 250 * time.Millisecond
		maxDelay     = 15 * time.Second
	)
	delay := initialDelay
	for ctx.Err() == nil {
		start := time.Now()
		err := connect()
		if ctx.Err() != nil {
			break
		}
		if report != nil {
			report(err)
		}
		if time.Since(start) > time.Minute {
			delay = initialDelay
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay/2 + rand.N(delay/2)):
		}
		delay = min(delay*2, maxDelay)
	}
	return ctx.Err()
}
