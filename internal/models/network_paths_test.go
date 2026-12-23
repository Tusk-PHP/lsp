package models

import (
	"os"
	"path/filepath"
	"testing"
)

// Elsewhere than on Windows `//tmp/x` is /tmp/x, so the file is there to be
// found if it is looked for.
func TestAProviderCantMergeAConfigFileOfAnotherMachine(t *testing.T) {
	file := filepath.Join(t.TempDir(), "horizon.php")
	if err := os.WriteFile(file, []byte("<?php return [];"), 0o644); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{file: true, "/" + file: false} {
		found := map[string]string{}
		parseMergeConfigFrom("$this->mergeConfigFrom('"+path+"', 'horizon');", "/srv/app/vendor/x/src", found)
		if _, ok := found["horizon"]; ok != want {
			t.Errorf("%s: found %v, want %v", path, ok, want)
		}
	}
}

func TestADatabaseFileOfAnotherMachineIsntOpened(t *testing.T) {
	root := t.TempDir()
	for database, want := range map[string]bool{`\\host\share\db.sqlite`: false, "//host/share/db.sqlite": false, "file://host/share/db.sqlite": false, "FILE:%5C%5Chost%5Cshare%5Cdb.sqlite": false, "file:////host/share/db.sqlite?mode=ro": false, `/srv/db.sqlite?_pragma=x;ATTACH '\\host\share\db' AS y`: false, "/srv/db.sqlite": true} {
		if err := os.WriteFile(filepath.Join(root, ".env"), []byte("DB_CONNECTION=sqlite\nDB_DATABASE="+database+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := resolveDatabaseConfig(root, "laravel") != nil; got != want {
			t.Errorf("%s: used %v, want %v", database, got, want)
		}
	}
	if resolveDatabaseConfig(root, "none") != nil {
		t.Error("a project without a framework has no database")
	}
}

// A Symfony DATABASE_URL is unescaped, so its path can hold what the driver
// would read as settings to run.
func TestASymfonyDatabaseURLCantPassTheDriverSettings(t *testing.T) {
	root := t.TempDir()
	for url, want := range map[string]bool{
		"sqlite:////srv/db.sqlite":                 true,
		"sqlite:////srv/db.sqlite?mode=ro":         true, // DATABASE_URL's own query isn't passed on
		"sqlite:////srv/db.sqlite%3F_pragma=x":     false,
		"sqlite:////srv/db.sqlite%00":              false,
		"sqlite://///host/share/db.sqlite":         false,
		"sqlite:///%5C%5Chost%5Cshare%5Cdb.sqlite": false,
		"sqlite:///file:%2F%2Fhost%2Fshare%2Fdb":   false,
	} {
		if err := os.WriteFile(filepath.Join(root, ".env"), []byte("DATABASE_URL="+url+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg := resolveDatabaseConfig(root, "symfony")
		if (cfg != nil) != want {
			t.Errorf("%s: used %+v, want %v", url, cfg, want)
		}
	}
}
