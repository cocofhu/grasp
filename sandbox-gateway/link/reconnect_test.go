package link

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestRegistrationBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		// Lose a registration, get declined seven times, then stay
		// registered long enough to reset the delay on the next drain.
		windows := []time.Duration{
			250 * time.Millisecond, 500 * time.Millisecond, time.Second,
			2 * time.Second, 4 * time.Second, 8 * time.Second,
			15 * time.Second, 15 * time.Second, 250 * time.Millisecond,
		}
		var delays []time.Duration
		var lost time.Time
		connect := func() error {
			if lost.IsZero() {
				return ErrOffline
			}
			delays = append(delays, time.Since(lost))
			switch len(delays) {
			case 8:
				time.Sleep(2 * time.Minute)
				return ErrOffline
			case len(windows):
				stop()
				return ctx.Err()
			default:
				return errors.New("registration declined")
			}
		}
		reports := 0
		err := keepRegistered(ctx, connect, func(error) {
			reports++
			lost = time.Now()
		})
		if !errors.Is(err, context.Canceled) || reports != len(windows) || len(delays) != len(windows) {
			t.Fatalf("delays=%v reports=%d err=%v", delays, reports, err)
		}
		for i, window := range windows {
			if d := delays[i]; d < window/2 || d >= window {
				t.Errorf("retry %d took %v, want [%v, %v)", i+1, d, window/2, window)
			}
		}
	})
}

func TestRegistrationStopsDuringBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		start := time.Now()
		attempts := 0
		done := make(chan error, 1)
		go func() {
			done <- keepRegistered(ctx, func() error {
				attempts++
				return ErrOffline
			}, nil)
		}()
		synctest.Wait()
		stop()
		if err := <-done; !errors.Is(err, context.Canceled) || attempts != 1 || time.Since(start) != 0 {
			t.Fatalf("attempts=%d elapsed=%v err=%v", attempts, time.Since(start), err)
		}
	})
}
