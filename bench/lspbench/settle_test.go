package main

import (
	"os"
	"testing"
	"time"
)

// The settled RSS is the median of the window's second half: the climb after
// readiness and a single late spike don't decide it, and unreadable samples
// are left out.
func TestSettledRSS(t *testing.T) {
	samples := func(values ...float64) func() (float64, bool) {
		i := 0
		return func() (float64, bool) {
			v := values[i]
			i++
			return v, v >= 0
		}
	}
	var slept time.Duration
	sleep := func(d time.Duration) { slept += d }

	if got := settledRSS(time.Second, 100*time.Millisecond, samples(400, 380, 300, 250, 210, 200, 202, 900, 198, 201), sleep); got != 201 {
		t.Errorf("settled = %v, want 201, the median of the last five", got)
	}
	if slept != time.Second {
		t.Errorf("slept %v over a 1s window", slept)
	}
	if got := settledRSS(400*time.Millisecond, 100*time.Millisecond, samples(500, 500, 120, 130), sleep); got != 125 {
		t.Errorf("settled = %v, want 125, the mean of an even middle", got)
	}
	if got := settledRSS(400*time.Millisecond, 100*time.Millisecond, samples(500, 500, -1, 140), sleep); got != 140 {
		t.Errorf("settled = %v, want 140, skipping the sample that couldn't be read", got)
	}
	if got := settledRSS(400*time.Millisecond, 100*time.Millisecond, samples(500, 500, -1, -1), sleep); got != 0 {
		t.Errorf("settled = %v with no readable late sample, want 0", got)
	}
	if got := settledRSS(50*time.Millisecond, 100*time.Millisecond, samples(300, 310), sleep); got != 310 {
		t.Errorf("settled = %v for a window shorter than the interval, want 310 from two samples", got)
	}
	if got := settledRSS(0, 100*time.Millisecond, nil, sleep); got != 0 {
		t.Errorf("settled = %v with the window off, want 0", got)
	}
}

// Current reads this process's own RSS and counts it towards the peak.
func TestMemSamplerCurrent(t *testing.T) {
	m := &memSampler{pid: os.Getpid()}
	mb, ok := m.Current()
	if !ok || mb <= 0 {
		t.Fatalf("Current() = %v, %v for this process", mb, ok)
	}
	if peak := float64(m.peakKB) / 1024; peak < mb {
		t.Errorf("peak %v MB is below the sample %v MB", peak, mb)
	}
	if _, ok := (&memSampler{pid: -1}).Current(); ok {
		t.Error("Current() read a process that doesn't exist")
	}
}
