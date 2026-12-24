package lsp

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/document"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const lineEndingsShop = `<?php
namespace App;

use App\Models\User;
use App\Models\Post;

class Shop implements Repository
{
    private string $name;

    public function run(User $u, Post $p): array
    {
        $rows = [
            'é' . "\n",
        ];
        $size = max(1, 2) + 2;
        new Comment();
        missing_fn();
        return $rows;
    }
}
`

var lineEndingsProject = map[string]string{
	"app/Repository.php":              "<?php\nnamespace App;\ninterface Repository\n{\n    public function save(string $id): void;\n    public function all(): array;\n}\n",
	"app/Models/User.php":             "<?php\nnamespace App\\Models;\nclass User {}\n",
	"app/Models/Post.php":             "<?php\nnamespace App\\Models;\nclass Post {}\n",
	"app/Models/Listing.php":          "<?php\nnamespace App\\Models;\n\nclass Listing\n{\n    public Post $post;\n}\n",
	"app/Blog/Comment.php":            "<?php\nnamespace App\\Blog;\nclass Comment {}\n",
	"app/Shop.php":                    lineEndingsShop,
	"resources/views/shop.blade.php":  "<p>\n@php use App\\Models\\{User, Post}; @endphp\n</p>\n",
	"resources/views/empty.blade.php": "<p>\n@if\n</p>\n",
}

// applyTextEdits applies edits as an editor does that takes their line breaks
// as they are.
func applyTextEdits(t *testing.T, text string, edits []protocol.TextEdit) string {
	t.Helper()
	edits = slices.Clone(edits)
	slices.SortStableFunc(edits, func(a, b protocol.TextEdit) int {
		return cmp.Or(b.Range.Start.Line-a.Range.Start.Line, b.Range.Start.Character-a.Range.Start.Character)
	})
	changes := make([]document.Change, len(edits))
	for i, e := range edits {
		changes[i] = document.Change{Text: e.NewText, Range: &document.Range{
			Start: document.Position{Line: e.Range.Start.Line, Character: e.Range.Start.Character},
			End:   document.Position{Line: e.Range.End.Line, Character: e.Range.End.Character},
		}}
	}
	out, err := document.Apply(text, document.UTF16, changes)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func resultAs[T any](t *testing.T, h *lspHarness, method string, params map[string]interface{}) T {
	t.Helper()
	raw, err := json.Marshal(h.readResponse(h.send(method, params))["result"])
	if err != nil {
		t.Fatal(err)
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s: %v in %s", method, err, raw)
	}
	return out
}

// editedTexts starts a server on lineEndingsProject with ending in every
// file, and returns the text each edit it offers leaves, by what the edit is.
func editedTexts(t *testing.T, ending string) map[string]string {
	t.Helper()
	files := make(map[string]string)
	for path, text := range lineEndingsProject {
		files[path] = strings.ReplaceAll(text, "\n", ending)
	}
	h, root, _ := fileOpsProject(t, files)
	uriOf := func(path string) string { return symbols.PathToURI(filepath.Join(root, path)) }
	out := make(map[string]string)

	shop, text := uriOf("app/Shop.php"), files["app/Shop.php"]
	openDocument(h, shop, text)
	lines := strings.Split(lineEndingsShop, "\n")
	rangeOf := func(find string) map[string]interface{} {
		line := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, find) })
		at := strings.Index(lines[line], find)
		return map[string]interface{}{
			"start": map[string]interface{}{"line": line, "character": at},
			"end":   map[string]interface{}{"line": line, "character": at + len(find)},
		}
	}
	for _, at := range []struct{ find, code string }{
		{"class Shop", ""}, {"$name", ""}, {"$rows", ""}, {"max(1, 2)", ""}, {"Comment", "unknown-class"}, {"missing_fn", "unknown-function"},
	} {
		diagnostics := []interface{}{}
		if at.code != "" {
			diagnostics = append(diagnostics, map[string]interface{}{"range": rangeOf(at.find), "source": "tusk-php", "code": at.code, "message": "Unknown class '" + at.find + "'"})
		}
		actions := resultAs[[]protocol.CodeAction](t, h, "textDocument/codeAction", map[string]interface{}{
			"textDocument": map[string]interface{}{"uri": shop}, "range": rangeOf(at.find), "context": map[string]interface{}{"diagnostics": diagnostics},
		})
		for _, action := range actions {
			if action.Edit != nil {
				out[action.Title] = applyTextEdits(t, text, action.Edit.Changes[shop])
			}
		}
	}

	items := resultAs[[]protocol.CompletionItem](t, h, "textDocument/completion", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": shop}, "position": rangeOf("Comment")["end"],
	})
	for _, item := range items {
		if item.Label == "Comment" {
			out["auto-import"] = applyTextEdits(t, text, item.AdditionalTextEdits)
		}
	}

	moved := resultAs[protocol.WorkspaceEdit](t, h, "workspace/willRenameFiles", map[string]interface{}{
		"files": []map[string]string{{"oldUri": uriOf("app/Models/Post.php"), "newUri": uriOf("app/Blog/Post.php")}},
	})
	openDocument(h, uriOf("app/Models/Post.php"), files["app/Models/Post.php"])
	command := resultAs[protocol.WorkspaceEdit](t, h, "workspace/executeCommand", map[string]interface{}{
		"command": protocol.CommandMoveToNamespace, "arguments": []interface{}{uriOf("app/Models/Post.php"), `App\Blog`},
	})
	for what, edit := range map[string]protocol.WorkspaceEdit{"rename file": moved, "move to namespace": command} {
		for path, before := range files {
			if edits := edit.Changes[uriOf(path)]; len(edits) > 0 {
				out[what+": "+path] = applyTextEdits(t, before, edits)
			}
		}
	}
	return out
}

func TestEditsKeepTheFilesLineEnding(t *testing.T) {
	t.Parallel()
	lf := editedTexts(t, "\n")
	for _, title := range []string{
		"Organize Imports", "Generate Constructor", "Generate getter and setter for $name", "Implement missing methods", "Inline variable", "Extract variable",
		`Import App\Blog\Comment`, "Ignore unknown-function on this line", "auto-import",
		"rename file: app/Models/Listing.php", "rename file: resources/views/shop.blade.php", "move to namespace: app/Models/Listing.php",
	} {
		if lf[title] == "" {
			t.Errorf("no edit for %q among %q", title, slices.Sorted(maps.Keys(lf)))
		}
	}
	for _, ending := range []string{"\r\n", "\r"} {
		t.Run(fmt.Sprintf("%q", ending), func(t *testing.T) {
			got := editedTexts(t, ending)
			for title, text := range lf {
				if want := strings.ReplaceAll(text, "\n", ending); got[title] != want {
					t.Errorf("%s gives\n%q, want\n%q", title, got[title], want)
				}
			}
			if len(got) != len(lf) {
				t.Errorf("got the edits %q, want %q", slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(lf)))
			}
		})
	}
}

func TestSnippetsKeepTheirOwnLineBreaks(t *testing.T) {
	t.Parallel()
	h, root, _ := fileOpsProject(t, nil)
	uri := symbols.PathToURI(filepath.Join(root, "resources/views/a.blade.php"))
	openDocument(h, uri, "<p>\r\n@if\r\n</p>\r\n")
	items := resultAs[[]protocol.CompletionItem](t, h, "textDocument/completion", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri}, "position": map[string]interface{}{"line": 1, "character": 3},
	})
	for _, item := range items {
		if item.InsertTextFormat == 2 && item.TextEdit != nil && strings.Contains(item.TextEdit.NewText, "\n") {
			if strings.Contains(item.TextEdit.NewText, "\r") {
				t.Errorf("the client expands a snippet, and puts in its own line breaks: %q", item.TextEdit.NewText)
			}
			return
		}
	}
	t.Fatalf("no snippet of several lines in %+v", items)
}
