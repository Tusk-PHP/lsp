package analyzer

import (
	"os"
	"path/filepath"
	"testing"

	frameworkwordpress "github.com/Tusk-PHP/lsp/internal/framework/wordpress"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestDefinitionOfAWordPressTemplate(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "style.css"), []byte("/*\nTheme Name: Shop\n*/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	uri := func(name string) string { return symbols.PathToURI(filepath.Join(root, filepath.FromSlash(name))) }
	themes := frameworkwordpress.NewThemes(root)
	themes.AddFile(uri("parts/content.php"))
	themes.AddFile(uri("parts/content-page.php"))
	a := NewAnalyzer(symbols.NewIndex(), nil)
	for _, withThemes := range []bool{false, true} {
		if withThemes {
			a.SetWordPressThemes(themes)
		}
		for _, c := range []struct{ source, needle, want string }{
			{"<?php\nget_template_part('parts/content', 'page');\n", "content", "parts/content-page.php"},
			{"<?php\nget_template_part('parts/content', 'page');\n", "page", "parts/content-page.php"},
			{"<?php\nlocate_template(['parts/content.php']);\n", "content", "parts/content.php"},
			{"<?php\nlocate_template(['parts/none.php']);\n", "none", ""},
			{"<?php\nlocate_template($page);\n", "page", ""},
		} {
			got, want := "", ""
			if loc := a.FindDefinition(uri("single.php"), c.source, positionOf(t, c.source, c.needle)); loc != nil {
				got = loc.URI
			}
			if withThemes && c.want != "" {
				want = uri(c.want)
			}
			if got != want {
				t.Errorf("%q on %s (themes: %v): got %q, want %q", c.source, c.needle, withThemes, got, want)
			}
		}
	}
}
