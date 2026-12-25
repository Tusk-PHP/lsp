package workspace

import (
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	phpparser "github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

// A WordPress workspace knows the templates of its themes, those just made
// included, and forgets removed ones.
func TestWordPressWorkspaceKnowsItsThemesTemplates(t *testing.T) {
	root := t.TempDir()
	const theme = "wp-content/themes/shop/"
	writeFiles(t, root, map[string]string{
		theme + "style.css":         "/*\nTheme Name: Shop\n*/\n",
		theme + "single.php":        "<?php\n",
		theme + "parts/content.php": "<p></p>\n",
	})
	ws := New(Options{RootPath: root, Framework: "wordpress"})
	ws.IndexWorkspace()
	uri := func(name string) string {
		return symbols.PathToURI(filepath.Join(root, filepath.FromSlash(theme+name)))
	}
	finds := func(slug string) bool {
		src := "<?php get_template_part('" + slug + "');"
		arg, _ := ast.CallArgAt(phpparser.Parse(src, token.Latest), src, uint32(len(src)-4))
		template, _ := ws.WordPressThemes.TemplateArg(arg)
		_, ok := ws.WordPressThemes.Find(uri("single.php"), template)
		return ok
	}
	if !finds("parts/content") {
		t.Error("a template of the theme isn't known")
	}
	ws.IndexFile(uri("parts/new.php"), "")
	if !finds("parts/new") {
		t.Error("a template just made isn't known")
	}
	ws.RemoveFile(uri("parts/new.php"))
	if finds("parts/new") {
		t.Error("a removed template is still known")
	}

	if other := New(Options{RootPath: root, Framework: "laravel"}); other.WordPressThemes != nil {
		t.Error("a Laravel workspace has WordPress themes")
	}
}
