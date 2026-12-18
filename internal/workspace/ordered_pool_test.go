package workspace

import (
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestInOrderCommitsInSubmitOrder(t *testing.T) {
	for _, workers := range []int{1, 2, 8} {
		var committed []int
		inOrder(workers, func(submit func(func() func())) {
			for i := range 200 {
				submit(func() func() {
					// Later files finish first, so commits arrive out of order.
					time.Sleep(time.Duration(200-i) * time.Microsecond)
					if i%7 == 0 {
						return nil
					}
					return func() { committed = append(committed, i) }
				})
			}
		})
		var want []int
		for i := range 200 {
			if i%7 != 0 {
				want = append(want, i)
			}
		}
		if !slices.Equal(committed, want) {
			t.Errorf("workers=%d: committed %v, want %v", workers, committed, want)
		}
	}
}

func TestInOrderBoundsFilesInFlight(t *testing.T) {
	const workers = 2
	var running, peak atomic.Int32
	release := make(chan struct{})
	go func() {
		time.Sleep(20 * time.Millisecond)
		close(release)
	}()
	inOrder(workers, func(submit func(func() func())) {
		for range 100 {
			n := running.Add(1)
			for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
			}
			submit(func() func() {
				<-release
				return func() { running.Add(-1) }
			})
		}
	})
	// Counted before submit: the queue of pending commits, the one the
	// committer waits on and the one submit blocked on the full queue.
	if got, limit := peak.Load(), int32(workers*4+2); got > limit {
		t.Errorf("%d files in flight, want at most %d", got, limit)
	}
}

func TestInOrderRaisesPanicsOnTheCaller(t *testing.T) {
	for _, tc := range []struct {
		name string
		walk func(submit func(func() func()))
	}{
		{"work", func(submit func(func() func())) {
			for i := range 50 {
				submit(func() func() {
					if i == 10 {
						panic("boom")
					}
					return func() {}
				})
			}
		}},
		{"commit", func(submit func(func() func())) {
			for i := range 50 {
				submit(func() func() {
					return func() {
						if i == 10 {
							panic("boom")
						}
					}
				})
			}
		}},
		{"walk", func(submit func(func() func())) {
			submit(func() func() { return nil })
			panic("boom")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != "boom" {
					t.Errorf("recovered %v, want boom", r)
				}
			}()
			inOrder(4, tc.walk)
		})
	}
}
