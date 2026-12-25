package completion

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	frameworkwordpress "github.com/Tusk-PHP/lsp/internal/framework/wordpress"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestWordPressTemplateCompletion(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "style.css"), []byte("/*\nTheme Name: Shop\n*/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	themes := frameworkwordpress.NewThemes(root)
	for _, name := range []string{"single.php", "parts/content.php", "parts/content-page.php"} {
		themes.AddFile(symbols.PathToURI(filepath.Join(root, filepath.FromSlash(name))))
	}
	p := NewProvider(symbols.NewIndex(), nil, "wordpress")
	complete := func(code string) string {
		i := strings.Index(code, "|")
		pos := protocol.Position{Line: 1, Character: i}
		var out []string
		for _, it := range p.GetCompletions(symbols.PathToURI(filepath.Join(root, "single.php")), "<?php\n"+code[:i]+code[i+1:], pos) {
			if it.Kind != protocol.CompletionItemKindFile {
				continue
			}
			want := protocol.Range{Start: protocol.Position{Line: 1, Character: strings.LastIndexByte(code[:i], '\'') + 1}, End: pos}
			if it.TextEdit == nil || it.TextEdit.NewText != it.Label || it.TextEdit.Range != want {
				t.Errorf("%s: %s edits %+v", code, it.Label, it.TextEdit)
			}
			out = append(out, it.Label+":"+it.Detail)
		}
		return strings.Join(out, " ")
	}
	if got := complete(`get_template_part('pa|');`); got != "" {
		t.Errorf("without themes: %q", got)
	}
	p.SetWordPressThemes(themes)
	for code, want := range map[string]string{
		`get_template_part('pa|');`:                  "parts/content:parts/content.php parts/content-page:parts/content-page.php",
		`get_template_part('pa|`:                     "parts/content:parts/content.php parts/content-page:parts/content-page.php",
		`get_template_part('parts/content', 'p|a');`: "page:parts/content-page.php",
		`locate_template(['s|']);`:                   "single.php:single.php",
		`strlen('pa|');`:                             "",
	} {
		if got := complete(code); got != want {
			t.Errorf("%s offered\n%q, want\n%q", code, got, want)
		}
	}
}
