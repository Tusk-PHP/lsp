package drupal

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDrushIncludesAreTheIncFilesDrushLoads(t *testing.T) {
	vendor := t.TempDir()
	for _, name := range []string{
		"drush/drush/includes/output.inc",
		"drush/drush/includes/batch.inc",
		"drush/drush/includes/README.md",
		"drush/drush/includes/old.inc/nested.inc",
		"drush/drush/src/Drush.php",
		"drush/drush/other.inc",
		"acme/lib/includes/output.inc",
	} {
		path := filepath.Join(vendor, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("<?php\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	includes := filepath.Join(vendor, "drush", "drush", "includes")
	want := []string{filepath.Join(includes, "batch.inc"), filepath.Join(includes, "output.inc")}
	if got := DrushIncludes(vendor); !slices.Equal(got, want) {
		t.Errorf("DrushIncludes = %v, want %v", got, want)
	}
}

func TestDrushIncludesWithoutDrush(t *testing.T) {
	if got := DrushIncludes(t.TempDir()); len(got) != 0 {
		t.Errorf("DrushIncludes without Drush = %v, want none", got)
	}
}
