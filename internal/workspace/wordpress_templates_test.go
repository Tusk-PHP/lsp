package workspace

import (
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// A WordPress workspace types a template's variables from the files it
// indexes, follows their edits, and forgets a removed file's renders.
func TestWordPressWorkspaceTypesTemplateVariables(t *testing.T) {
	root := t.TempDir()
	ws := New(Options{RootPath: root, Framework: "wordpress"})
	if ws.WordPressTemplates == nil {
		t.Fatal("a WordPress workspace has no template index")
	}
	render := symbols.PathToURI(filepath.Join(root, "inc", "render.php"))
	template := symbols.PathToURI(filepath.Join(root, "templates", "order.php"))
	src := "<?php\necho $order;\n"
	typeOfOrder := func() string {
		engine := container.NewEngine(ws.Index, ws.Container)
		r := engine.ResolverFor(template, src)
		return r.ResolveVariableTypeTyped("$order", r.Lines(src), textpos.Position{Line: 1, Character: 6}, parser.ParseFile(src, token.Latest)).FullString()
	}

	ws.IndexFile(template, src)
	ws.IndexFile(render, "<?php\nclass Order {}\nwc_get_template('order.php', array('order' => new Order()));\n")
	if got := typeOfOrder(); got != "Order" {
		t.Errorf("$order = %q, want Order", got)
	}
	ws.RemoveFile(render)
	if got := typeOfOrder(); got != "" {
		t.Errorf("after removing the render $order = %q", got)
	}

	if other := New(Options{RootPath: t.TempDir(), Framework: "laravel"}); other.WordPressTemplates != nil {
		t.Error("a Laravel workspace has a WordPress template index")
	}
}
