package lsp

import (
	"strings"
	"testing"
)

func TestTypeHierarchyThroughTheServer(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	defer h.close()
	h.readResponse(h.send("initialize", initParams()))
	h.notify("initialized", map[string]interface{}{})
	uri := rootURI() + "/hierarchy_probe.php"
	text := "<?php\ninterface HProbe {}\nclass HBase implements HProbe {}\nclass HLeaf extends HBase {}\n"
	h.notify("textDocument/didOpen", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri, "languageId": "php", "version": 1, "text": text},
	})
	resp := h.readResponse(h.send("textDocument/prepareTypeHierarchy", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri},
		"position":     map[string]interface{}{"line": 3, "character": 22},
	}))
	items, _ := resp["result"].([]interface{})
	if len(items) != 1 {
		t.Fatalf("prepare: %v", resp)
	}
	base := items[0].(map[string]interface{})
	if base["name"] != "HBase" || base["data"].(map[string]interface{})["fqn"] != "HBase" {
		t.Fatalf("item: %v", base)
	}
	for method, want := range map[string]string{"typeHierarchy/supertypes": "HProbe", "typeHierarchy/subtypes": "HLeaf"} {
		resp := h.readResponse(h.send(method, map[string]interface{}{"item": base}))
		got, _ := resp["result"].([]interface{})
		if len(got) != 1 || got[0].(map[string]interface{})["name"] != want {
			t.Errorf("%s: got %v, want %s", method, resp["result"], want)
		}
	}
	for _, method := range []string{"textDocument/prepareTypeHierarchy", "typeHierarchy/supertypes"} {
		resp := h.readResponse(h.send(method, "not an object"))
		if errObj, _ := resp["error"].(map[string]interface{}); errObj == nil || errObj["code"] != float64(-32602) {
			t.Errorf("%s with invalid params: %v", method, resp)
		}
	}
}

func TestTypeHierarchyInBladeHTML(t *testing.T) {
	t.Parallel()
	h, _, viewURI := bladeWorkspace(t, bladeTestView)
	defer h.close()
	resp := h.readResponse(h.send("textDocument/prepareTypeHierarchy", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": viewURI},
		"position":     posOf(t, bladeTestView, "profile", 1),
	}))
	if resp["result"] != nil {
		t.Errorf("HTML has no type hierarchy, got %v", resp["result"])
	}
}

type testHierarchyItem struct {
	Name, Detail, URI     string
	Range, SelectionRange testRange
}

func relations(t *testing.T, h *lspHarness, method string, item map[string]interface{}) []testHierarchyItem {
	t.Helper()
	var items []testHierarchyItem
	request(t, h, method, "", nil, map[string]interface{}{"item": item}, &items)
	return items
}

func TestTypeHierarchyWithoutDataAndUnsavedEdits(t *testing.T) {
	t.Parallel()
	h, modelURI, _ := bladeWorkspace(t, bladeTestView)
	defer h.close()
	// The column of Admin differs in UTF-16 and UTF-8, and the file on disk
	// has neither class.
	text := "<?php\nnamespace App\\Models;\nclass User\n{\n}\n/* 😀é */ class Admin extends User\n{\n    /* 😀é */ }\n"
	h.notify("textDocument/didChange", map[string]interface{}{
		"textDocument":   map[string]interface{}{"uri": modelURI, "version": 2},
		"contentChanges": []interface{}{map[string]interface{}{"text": text}},
	})
	start := map[string]interface{}{"line": 5, "character": 16}
	admin := map[string]interface{}{"name": "Admin", "kind": 5, "uri": modelURI, "range": map[string]interface{}{"start": start, "end": start}, "selectionRange": map[string]interface{}{"start": start, "end": start}}
	up := relations(t, h, "typeHierarchy/supertypes", admin)
	if len(up) != 1 || up[0].Name != "User" {
		t.Fatalf("supertypes of an item without data: %+v", up)
	}
	if r := up[0].Range; r.Start.Line != 2 || r.Start.Character != 0 || r.End.Line != 4 || r.End.Character != 1 {
		t.Errorf("range covers the unsaved declaration: %+v", r)
	}
	if r := up[0].SelectionRange; r.Start.Line != 2 || r.Start.Character != 6 || r.End.Character != 10 {
		t.Errorf("selectionRange is the name: %+v", r)
	}
	user := map[string]interface{}{"name": "User", "kind": 5, "uri": modelURI, "range": up[0].Range, "selectionRange": map[string]interface{}{"start": map[string]interface{}{"line": 2, "character": 6}, "end": map[string]interface{}{"line": 2, "character": 10}}}
	down := relations(t, h, "typeHierarchy/subtypes", user)
	if len(down) != 1 || down[0].Name != "Admin" {
		t.Fatalf("subtypes of an item without data: %+v", down)
	}
	if r := down[0].SelectionRange; r.Start.Character != 16 || r.End.Character != 21 {
		t.Errorf("columns are the client's: %+v", r)
	}
	if r := down[0].Range; r.Start.Character != 10 || r.End.Line != 7 || r.End.Character != 15 {
		t.Errorf("columns are the client's: %+v", r)
	}
	start["character"] = 0
	if got := relations(t, h, "typeHierarchy/supertypes", admin); len(got) != 0 {
		t.Errorf("no class is there: %+v", got)
	}
}

func TestTypeHierarchyInBladePHP(t *testing.T) {
	t.Parallel()
	const view = `<div>
@php
    $made = new \App\Models\User();
@endphp
{{ \App\Models\User::class }}
@if ($made instanceof \App\Models\User) yes @endif
</div>
`
	h, modelURI, viewURI := bladeWorkspace(t, view)
	defer h.close()
	for _, marker := range []string{"User();", "User::class", "User) yes"} {
		var items []testHierarchyItem
		request(t, h, "textDocument/prepareTypeHierarchy", viewURI, posOf(t, view, marker, 1), nil, &items)
		if len(items) != 1 || items[0].Name != "User" || items[0].URI != modelURI {
			t.Errorf("on %q: %+v", marker, items)
			continue
		}
		if r := items[0].Range; r.Start.Line != 4 || r.End.Line != 12 || r.End.Character != 1 {
			t.Errorf("on %q: the range is the model's declaration, got %+v", marker, r)
		}
	}
}

func TestTypeHierarchyOfAClassInABladeView(t *testing.T) {
	t.Parallel()
	const view = `<?php
use App\Models\User;
new class extends User {
    public function make(): self
    {
        return parent::make();
    }
}; ?>
<p>{{ $this->name }}</p>
`
	h, modelURI, viewURI := bladeWorkspace(t, view)
	defer h.close()
	var items []testHierarchyItem
	request(t, h, "textDocument/prepareTypeHierarchy", viewURI, posOf(t, view, "self", 1), nil, &items)
	if len(items) != 1 || items[0].URI != viewURI || items[0].Range.Start.Line != 2 || items[0].Range.End.Line != 7 || items[0].Range.End.Character != 1 {
		t.Errorf("self is the view's class: %+v", items)
	}
	request(t, h, "textDocument/prepareTypeHierarchy", viewURI, posOf(t, view, "parent", 1), nil, &items)
	if len(items) != 1 || items[0].URI != modelURI || !strings.HasSuffix(items[0].Detail, `App\Models`) {
		t.Errorf("parent is the model: %+v", items)
	}
}
