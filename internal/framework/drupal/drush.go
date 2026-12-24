package drupal

import (
	"os"
	"path/filepath"
	"strings"
)

// DrushIncludes returns the files Drush, when it is installed in vendorDir,
// defines its functions in, such as dt(). Drush loads them itself when it
// starts, so its Composer autoload doesn't name them.
func DrushIncludes(vendorDir string) []string {
	dir := filepath.Join(vendorDir, "drush", "drush", "includes")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var files []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".inc") {
			files = append(files, filepath.Join(dir, entry.Name()))
		}
	}
	return files
}
