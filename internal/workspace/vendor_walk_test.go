package workspace

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/composer"
)

func TestTheVendorWalkGivesEachFolderItsFilesAndTheClassesOfAll(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"vendor/a/src/One.php":     "<?php",
		"vendor/a/src/Sub/Two.php": "<?php",
		"vendor/a/src/readme.md":   "",
		"vendor/b/legacy/old.php":  "<?php",
	})
	a := composer.AutoloadEntry{Namespace: "A", Path: filepath.Join(root, "vendor/a/src"), IsVendor: true}
	b := composer.AutoloadEntry{Path: filepath.Join(root, "vendor/b/legacy"), IsVendor: true}
	gone := composer.AutoloadEntry{Namespace: "Gone", Path: filepath.Join(root, "vendor/gone"), IsVendor: true}
	project := composer.AutoloadEntry{Namespace: "App", Path: filepath.Join(root, "vendor/a")}
	file := composer.AutoloadEntry{Path: filepath.Join(root, "vendor/b/legacy/old.php"), IsVendor: true, IsFile: true}

	var classes []string
	walk := walkVendor([]composer.AutoloadEntry{project, a, file, gone, b},
		func(path string) bool { return filepath.Ext(path) == ".php" },
		func(found []string) { classes = found })

	files := func() (rel []string) {
		walk.next(func(path string) {
			r, _ := filepath.Rel(root, path)
			rel = append(rel, filepath.ToSlash(r))
		})
		return rel
	}
	if got := files(); !slices.Equal(got, []string{"vendor/a/src/One.php", "vendor/a/src/Sub/Two.php"}) {
		t.Errorf("first folder: %v", got)
	}
	if got := files(); got != nil {
		t.Errorf("a folder that isn't there: %v", got)
	}
	if got := files(); !slices.Equal(got, []string{"vendor/b/legacy/old.php"}) {
		t.Errorf("last folder: %v", got)
	}
	walk.next(func(path string) { t.Errorf("a file past the last folder: %s", path) })
	if !slices.Equal(classes, []string{`A\One`, `A\Sub\Two`}) {
		t.Errorf("classes: %v", classes)
	}
}

func TestVendorClassesAreFoundByNameBeforeTheirFilesAreRead(t *testing.T) {
	ws := loadingWorkspace(laravelModelsProject(t), nil)
	for range ws.walkVendorClasses(ws.autoload()).paths { // Listed only: nothing is indexed.
	}
	ws.Index.LoadClassesByPrefix("mod", 10)
	if found := ws.Index.SearchByPrefix("Model"); len(found) != 1 || found[0].FQN != `Illuminate\Database\Eloquent\Model` {
		t.Errorf("found %+v, want Eloquent's Model", found)
	}
}
