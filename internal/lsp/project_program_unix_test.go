//go:build unix

package lsp

import (
	"os"
	"path/filepath"
	"testing"
)

// Opening a project doesn't run a program its .tusk-php.json names, while the
// editor's own settings can name one.
func TestOpeningAProjectRunsNoProgramItNames(t *testing.T) {
	t.Parallel()
	for _, fromEditor := range []bool{false, true} {
		dir := t.TempDir()
		program, ran := filepath.Join(dir, "php.sh"), filepath.Join(dir, "ran")
		if err := os.WriteFile(program, []byte("#!/bin/sh\ntouch '"+ran+"'\necho 8.3\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		file, options := `{"phpBinary": "`+program+`"}`, map[string]interface{}(nil)
		if fromEditor {
			file, options = `{}`, map[string]interface{}{"phpBinary": program}
		}
		h, _ := startWatchedProject(t, map[string]string{"composer.json": `{"name": "app/app"}`, ".tusk-php.json": file}, map[string]interface{}{}, options)
		h.await("indexing", h.server.mainFolder().indexed)
		if _, err := os.Stat(ran); (err == nil) != fromEditor {
			t.Errorf("named by the editor: %v, run: %v", fromEditor, err == nil)
		}
	}
}
