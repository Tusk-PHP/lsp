package lsp

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/document"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestEditsTakeTheLineEndingOfTheTextTheyGoInto(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, text, newText, want string }{
		{"LF", "<?php\n", "a\nb\n", "a\nb\n"},
		{"CRLF", "<?php\r\n", "a\nb\n", "a\r\nb\r\n"},
		{"lone CR", "<?php\r", "a\nb\n", "a\rb\r"},
		{"text copied from a CRLF file", "<?php\r\n", "a\r\nb\n", "a\r\nb\r\n"},
		{"mostly CRLF", "<?php\r\n\r\n\n", "\n", "\r\n"},
		{"mostly LF", "<?php\n\n\r\n", "\n", "\n"},
		{"a single line", "<?php", "\n", "\n"},
		{"an escape in a string", "<?php\r\n", `"\n"` + "\n", `"\n"` + "\r\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			reads := 0
			p := &positions{enc: document.UTF16, logf: t.Logf, text: func(uri string) (sourceText, bool) {
				reads++
				return textOf(c.text)(uri)
			}}
			edits := func() []protocol.TextEdit { return []protocol.TextEdit{{NewText: c.newText}, {NewText: "x"}} }
			items := p.completionsOut(copyURI, []protocol.CompletionItem{
				{TextEdit: &protocol.TextEdit{NewText: c.newText}, AdditionalTextEdits: edits()},
				{TextEdit: &protocol.TextEdit{NewText: c.newText}, AdditionalTextEdits: edits(), InsertTextFormat: 2},
			})
			edit := p.workspaceEditOut(&protocol.WorkspaceEdit{
				Changes: map[string][]protocol.TextEdit{copyURI: edits()},
				DocumentChanges: []protocol.DocumentChange{{TextDocumentEdit: &protocol.TextDocumentEdit{
					TextDocument: protocol.VersionedTextDocumentIdentifier{URI: copyURI}, Edits: edits(),
				}}},
			})
			for what, got := range map[string]string{
				"a completion":                 items[0].TextEdit.NewText,
				"a completion's other edit":    items[0].AdditionalTextEdits[0].NewText,
				"a snippet's other edit":       items[1].AdditionalTextEdits[0].NewText,
				"a workspace edit":             edit.Changes[copyURI][0].NewText,
				"a workspace edit by document": edit.DocumentChanges[0].TextDocumentEdit.Edits[0].NewText,
			} {
				if got != c.want {
					t.Errorf("%s inserts %q, want %q", what, got, c.want)
				}
			}
			if got := items[1].TextEdit.NewText; got != c.newText {
				t.Errorf("a snippet is left for the client to expand, got %q", got)
			}
			if reads != 1 {
				t.Errorf("the text was read %d times, want once", reads)
			}
		})
	}
}

// Each file is deleted once it was read, so reading it again would find no
// line ending.
func TestAnEditReadsAFileFromDiskOnce(t *testing.T) {
	t.Parallel()
	h, root, _ := fileOpsProject(t, map[string]string{
		"app/Shop.php":      "<?php // é\r",
		"views/a.blade.php": "<p>é</p>\r",
	})
	for path, indexed := range map[string]bool{"app/Shop.php": true, "views/a.blade.php": false} {
		uri := symbols.PathToURI(filepath.Join(root, path))
		remove := func() {
			if err := os.Remove(filepath.Join(root, path)); err != nil {
				t.Errorf("%s was read twice: %v", path, err)
			}
		}
		p := h.server.positions()
		read := p.text
		p.text = func(uri string) (sourceText, bool) {
			text, ok := read(uri)
			if !indexed {
				remove()
				return text, ok
			}
			// The index has the text, but not the line ending.
			return sourceText{text.core, func() string { defer remove(); return text.lineEnding() }}, ok
		}
		at := protocol.Position{Character: 8}
		edit := protocol.TextEdit{Range: protocol.Range{Start: at, End: at}, NewText: "x\n"}
		out := p.workspaceEditOut(&protocol.WorkspaceEdit{Changes: map[string][]protocol.TextEdit{uri: {edit, edit}}})
		for _, e := range out.Changes[uri] {
			if e.NewText != "x\r" {
				t.Errorf("%s: got %q", path, e.NewText)
			}
		}
	}
}

func TestTheReaderOfMovedClassesKeepsTheTemplatesItRead(t *testing.T) {
	t.Parallel()
	h, root, _ := fileOpsProject(t, map[string]string{
		"app/Shop.php":      "<?php\r\n",
		"views/a.blade.php": "<p>\r</p>\r",
		"views/b.blade.php": "<p>\n</p>\n",
	})
	uriOf := func(path string) string { return symbols.PathToURI(filepath.Join(root, path)) }
	openDocument(h, uriOf("views/b.blade.php"), "<b>\r\n</b>\r\n")
	resultAs[any](t, h, "textDocument/documentSymbol", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uriOf("views/b.blade.php")}})

	p := h.server.positions()
	read := h.server.movedClassReader(p)
	for path, want := range map[string]string{
		"app/Shop.php": "", "views/a.blade.php": "<p>\n</p>\n", "views/b.blade.php": "<b>\r\n</b>\r\n", "views/gone.blade.php": "",
	} {
		if got := read(uriOf(path)); got != want {
			t.Errorf("%s reads %q, want %q", path, got, want)
		}
	}
	if err := os.Remove(filepath.Join(root, "views/a.blade.php")); err != nil {
		t.Fatal(err)
	}
	if got := read(uriOf("views/a.blade.php")); got != "<p>\n</p>\n" {
		t.Errorf("a template read already is kept, got %q", got)
	}
	for path, want := range map[string]string{"views/a.blade.php": "\r", "views/b.blade.php": "\r\n", "app/Shop.php": "\r\n", "app/New.php": "\n"} {
		if got := p.lineEnding(uriOf(path)); got != want {
			t.Errorf("%s has the line ending %q, want %q", path, got, want)
		}
	}
}

func TestAnIndexedFileGoneFromDiskGetsNewlines(t *testing.T) {
	t.Parallel()
	h, root, _ := fileOpsProject(t, map[string]string{"app/Shop.php": "<?php\r\nnamespace App;\r\nclass Shop {}\r\n"})
	path := filepath.Join(root, "app/Shop.php")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := h.server.positions().lineEnding(symbols.PathToURI(path)); got != "\n" {
		t.Errorf("got %q, want \\n", got)
	}
}
