//go:build !wasip1

package main

import (
	"runtime/debug"
	"testing"
)

// The default applies only when the user hasn't tuned the collector and there
// are more than two CPUs.
func TestApplyGCDefault(t *testing.T) {
	const sentinel = 137
	restore := debug.SetGCPercent(sentinel)
	defer debug.SetGCPercent(restore)

	for _, tc := range []struct {
		name  string
		env   map[string]string
		procs int
		want  int
	}{
		{"nothing set", nil, 8, defaultGCPercent},
		{"empty values count as unset", map[string]string{"GOGC": "", "GOMEMLIMIT": ""}, 8, defaultGCPercent},
		{"GOGC wins", map[string]string{"GOGC": "200"}, 8, sentinel},
		{"GOMEMLIMIT wins", map[string]string{"GOMEMLIMIT": "2GiB"}, 8, sentinel},
		{"three CPUs", nil, 3, defaultGCPercent},
		{"two CPUs keep Go's default", nil, 2, sentinel},
		{"one CPU keeps Go's default", nil, 1, sentinel},
	} {
		t.Run(tc.name, func(t *testing.T) {
			debug.SetGCPercent(sentinel)
			applied := applyGCDefault(func(k string) string { return tc.env[k] }, tc.procs)
			if got := debug.SetGCPercent(sentinel); got != tc.want {
				t.Errorf("GC percent = %d, want %d", got, tc.want)
			}
			if applied != (tc.want == defaultGCPercent) {
				t.Errorf("applyGCDefault reported %v", applied)
			}
		})
	}
}
