package analyzer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	"github.com/Tusk-PHP/lsp/internal/models"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestDefinitionOfAConfigKeyGoesToItsLine(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "config", "services.php")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("<?php\nreturn [\n    'facebook' => [\n        'channel' => 'news',\n    ],\n];\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	analyzerFor := func(framework string) *Analyzer {
		idx := symbols.NewIndex()
		a := NewAnalyzer(idx, container.NewContainerAnalyzer(idx, root, framework))
		a.SetArrayResolver(models.NewFrameworkArrayResolver(idx, root, framework))
		return a
	}
	laravel := analyzerFor("laravel")
	const line = "$channel = config('services.facebook.channel', 'services');"
	at := func(a *Analyzer, line string, col int) *protocol.Location {
		return a.FindDefinition("file:///app/Notify.php", "<?php\n"+line+"\n", protocol.Position{Line: 1, Character: col})
	}
	want := protocol.Location{URI: symbols.PathToURI(path), Range: protocol.Range{Start: protocol.Position{Line: 3, Character: 9}, End: protocol.Position{Line: 3, Character: 16}}}
	for _, part := range []string{"services.", "facebook", "channel'", "ervices", "el', "} {
		if got := at(laravel, line, strings.Index(line, part)); got == nil || *got != want {
			t.Errorf("with the cursor on %q: %+v, want %+v", part, got, want)
		}
	}
	if got := at(laravel, line, strings.LastIndex(line, "services")+1); got != nil {
		t.Errorf("the default value is no key, got %+v", got)
	}
	missing := "config('services.facebook.token');"
	if got := at(laravel, missing, strings.Index(missing, "token")); got != nil {
		t.Errorf("a key the file doesn't have has no definition, got %+v", got)
	}
	if got := at(analyzerFor("symfony"), line, strings.Index(line, "facebook")); got != nil {
		t.Errorf("config() is Laravel's, got %+v in a Symfony app", got)
	}
}
