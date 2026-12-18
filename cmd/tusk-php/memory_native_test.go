//go:build !wasip1

package main

import (
	"runtime/debug"
	"testing"
)

// The default applies only when the user hasn't tuned the collector.
func TestApplyGCDefault(t *testing.T) {
	const sentinel = 137
	restore := debug.SetGCPercent(sentinel)
	defer debug.SetGCPercent(restore)

	for _, tc := range []struct {
		name string
		env  map[string]string
		want int
	}{
		{"nothing set", nil, defaultGCPercent},
		{"empty values count as unset", map[string]string{"GOGC": "", "GOMEMLIMIT": ""}, defaultGCPercent},
		{"GOGC wins", map[string]string{"GOGC": "200"}, sentinel},
		{"GOMEMLIMIT wins", map[string]string{"GOMEMLIMIT": "2GiB"}, sentinel},
	} {
		t.Run(tc.name, func(t *testing.T) {
			debug.SetGCPercent(sentinel)
			applied := applyGCDefault(func(k string) string { return tc.env[k] })
			if got := debug.SetGCPercent(sentinel); got != tc.want {
				t.Errorf("GC percent = %d, want %d", got, tc.want)
			}
			if applied != (tc.want == defaultGCPercent) {
				t.Errorf("applyGCDefault reported %v", applied)
			}
		})
	}
}
