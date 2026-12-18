package indexing

import "testing"

func TestExcludeMatchNamesAnywhereAndPathsFromTheRoot(t *testing.T) {
	rules := NewExclude([]string{"vendor", "var/cache", "./build/out/", "/tmp/generated", "/dist", "./coverage", "logs/", "", "."})
	cases := map[string]bool{
		"dist":              true,
		"src/dist":          false,
		"coverage":          true,
		"app/coverage":      false,
		"logs":              true,
		"app/logs":          true,
		"vendor":            true,
		"src/vendor":        true,
		"var/cache":         true,
		"var":               false,
		"var/log":           false,
		"app/var/cache":     false,
		"cache":             false,
		"build/out":         true,
		"build":             false,
		"tmp/generated":     true,
		"src/tmp/generated": false,
		"src":               false,
	}
	for rel, want := range cases {
		if got := rules.Excludes(rel); got != want {
			t.Errorf("Excludes(%q) = %v, want %v", rel, got, want)
		}
	}
}

func TestExcludeReachOnlyFilesOutsideExcludedDirectories(t *testing.T) {
	rules := NewExclude([]string{"vendor", "var/cache"})
	cases := map[string]bool{
		"src/Kernel.php":              true,
		"Kernel.php":                  true,
		"var/cache/dev/Container.php": false,
		"var/Thing.php":               true,
		"src/vendor/lib/Thing.php":    false,
		"src/var/cache/Thing.php":     true,
		"var/cache_old/Thing.php":     true,
	}
	for rel, want := range cases {
		if got := rules.Reaches(rel); got != want {
			t.Errorf("Reaches(%q) = %v, want %v", rel, got, want)
		}
	}
}
