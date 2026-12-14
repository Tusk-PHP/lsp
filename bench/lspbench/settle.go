package main

// settle.go — the memory a server holds once indexing has finished: its RSS
// sampled over a fixed window after readiness, before any case runs.

import (
	"sort"
	"time"
)

// settledRSS samples RSS every interval over window and returns the median of
// the samples in the window's second half, in MB: what the server holds once
// the work after readiness (background indexing, the collector giving memory
// back) has calmed, without one late spike or dip deciding it. sample returns
// the current RSS in MB, false when it couldn't be read; sleep waits. It
// returns 0 when no sample in the second half could be read.
func settledRSS(window, interval time.Duration, sample func() (float64, bool), sleep func(time.Duration)) float64 {
	if window <= 0 || interval <= 0 {
		return 0
	}
	n := int(window / interval)
	if n < 2 {
		n = 2
	}
	var late []float64
	for i := 0; i < n; i++ {
		sleep(interval)
		mb, ok := sample()
		if ok && i >= n/2 {
			late = append(late, mb)
		}
	}
	if len(late) == 0 {
		return 0
	}
	sort.Float64s(late)
	mid := len(late) / 2
	if len(late)%2 == 1 {
		return late[mid]
	}
	return (late[mid-1] + late[mid]) / 2
}

// Current samples now and returns the RSS in MB, also counting it towards the
// peak; false when the process couldn't be read.
func (m *memSampler) Current() (float64, bool) {
	s, ok := treeStats(m.pid)
	if !ok {
		return 0, false
	}
	m.mu.Lock()
	if s.rssKB > m.peakKB {
		m.peakKB = s.rssKB
	}
	m.mu.Unlock()
	return float64(s.rssKB) / 1024, true
}
