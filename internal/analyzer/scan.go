package analyzer

import (
	"context"
	"runtime"
	"sync"
	"sync/atomic"
)

// scanFiles runs a scan of n files of the project: work on one goroutine per
// CPU, each taking files from next until there are none left, or ctx is done.
//
// Scans take turns. One already uses every CPU, so several at once end no
// sooner; they only hold more of the project in memory and keep hover and
// completion waiting. A scan whose ctx is done while it waits does nothing.
func (a *Analyzer) scanFiles(ctx context.Context, n int, work func(next func() (i int, ok bool))) {
	select {
	case a.scanning <- struct{}{}:
		defer func() { <-a.scanning }()
	case <-ctx.Done():
		return
	}
	var taken atomic.Int64
	next := func() (int, bool) {
		i := int(taken.Add(1) - 1)
		return i, i < n && ctx.Err() == nil
	}
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), n) {
		wg.Go(func() { work(next) })
	}
	wg.Wait()
}
