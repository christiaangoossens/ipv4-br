package siitdc

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRateLimit(t *testing.T) {
	limit := rateLimit{max: 2}
	start := time.Now()

	first := limit.allow(start)
	second := limit.allow(start)
	third := limit.allow(start.Add(500 * time.Millisecond))

	if !first || !second || third {
		t.Errorf("with a limit of 2 per second, got %v, %v, %v for 3 packets", first, second, third)
	}

	if !limit.allow(start.Add(time.Second)) {
		t.Error("the limit did not start over after a second")
	}

	unlimited := rateLimit{}
	for range 100 {
		if !unlimited.allow(start) {
			t.Fatal("a limit of 0 refused a packet")
		}
	}
}

func TestRateLimitIsSharedBetweenQueues(t *testing.T) {
	limit := rateLimit{max: 1000}
	start := time.Now()

	var (
		allowed atomic.Int64
		queues  sync.WaitGroup
	)

	for range 4 {
		queues.Go(func() {
			for range 1000 {
				if limit.allow(start) {
					allowed.Add(1)
				}
			}
		})
	}

	queues.Wait()

	if allowed.Load() != 1000 {
		t.Errorf("4 queues got %d packets through a limit of 1000", allowed.Load())
	}
}
