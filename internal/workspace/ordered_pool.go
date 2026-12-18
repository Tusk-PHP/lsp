package workspace

import (
	"runtime"
	"sync"
)

// indexWorkers is how many goroutines read and parse files at once while
// indexing. Reading many small files is bound by the file system as much as
// by the CPU, and more than about eight readers made it slower again.
func indexWorkers() int {
	return min(runtime.GOMAXPROCS(0), 8)
}

// inOrder runs work submitted by walk on a few goroutines and the commits
// that work returns on the calling goroutine, in the order walk submitted
// it. A work function reads and parses one file and must touch no state its
// commit doesn't own; a commit puts the result in the index. At most a few
// files per worker are in flight, so memory doesn't grow with the walk, and
// with one worker (as on WebAssembly) everything runs on the caller, one file
// at a time.
//
// A panic in work or in a commit reaches the caller, after every worker has
// stopped, as it would if the files were indexed one at a time.
func inOrder(workers int, walk func(submit func(work func() (commit func())))) {
	if workers <= 1 {
		walk(func(work func() func()) {
			if commit := work(); commit != nil {
				commit()
			}
		})
		return
	}

	type job struct {
		work func() func()
		done chan func()
	}
	inFlight := workers * 4
	jobs := make(chan job, inFlight)
	pending := make(chan chan func(), inFlight)

	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				j.done <- runWork(j.work)
			}
		}()
	}

	walked := make(chan any, 1)
	go func() {
		defer func() {
			walked <- recover()
			close(jobs)
			close(pending)
		}()
		walk(func(work func() func()) {
			done := make(chan func(), 1)
			pending <- done
			jobs <- job{work: work, done: done}
		})
	}()

	var failure any
	for done := range pending {
		commit := <-done
		if commit == nil || failure != nil {
			continue
		}
		func() {
			defer func() { failure = recover() }()
			commit()
		}()
	}
	wg.Wait()
	if r := <-walked; r != nil && failure == nil {
		failure = r
	}
	if failure != nil {
		panic(failure)
	}
}

// runWork runs work on a worker. A panic is handed back as a commit that
// raises it again on the committing goroutine.
func runWork(work func() func()) (commit func()) {
	defer func() {
		if r := recover(); r != nil {
			commit = func() { panic(r) }
		}
	}()
	return work()
}
