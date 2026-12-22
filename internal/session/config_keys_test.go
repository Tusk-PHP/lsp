package session

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestConfigKeyDefinitionThroughTheSession(t *testing.T) {
	root := t.TempDir()
	const class = "<?php\nnamespace App;\nclass Notify { public function run() { return config('services.facebook.channel'); } }\n"
	for rel, content := range map[string]string{
		"artisan":             "",
		"composer.json":       `{"require": {"laravel/framework": "^13.0"}, "autoload": {"psr-4": {"App\\": "app/"}}}`,
		"config/services.php": "<?php\nreturn [\n    'facebook' => [\n        'channel' => 'news',\n    ],\n];\n",
		"app/Notify.php":      class,
	} {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(t.Context(), root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	loc := s.Analyzer().FindDefinition(symbols.PathToURI(filepath.Join(root, "app", "Notify.php")), class, positionOf(t, class, "facebook", 3))
	if loc == nil || loc.URI != symbols.PathToURI(filepath.Join(root, "config", "services.php")) || loc.Range.Start != (protocol.Position{Line: 3, Character: 9}) {
		t.Errorf("definition of the config key = %+v, want its line in config/services.php", loc)
	}
}
