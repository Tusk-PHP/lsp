package lsp

import (
	"testing"
)

func linkedEditingRanges(t *testing.T, h *lspHarness, uri string, pos map[string]interface{}) (ranges []interface{}, wordPattern interface{}) {
	t.Helper()
	resp := h.readResponse(h.send("textDocument/linkedEditingRange", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri},
		"position":     pos,
	}))
	if resp["error"] != nil {
		t.Fatalf("error: %v", resp)
	}
	result, _ := resp["result"].(map[string]interface{})
	if result == nil {
		return nil, nil
	}
	ranges, _ = result["ranges"].([]interface{})
	return ranges, result["wordPattern"]
}

func rangeAt(line, startChar, endChar int) map[string]interface{} {
	return map[string]interface{}{
		"start": map[string]interface{}{"line": float64(line), "character": float64(startChar)},
		"end":   map[string]interface{}{"line": float64(line), "character": float64(endChar)},
	}
}

func sameRanges(got []interface{}, want ...map[string]interface{}) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		g, _ := got[i].(map[string]interface{})
		if g == nil || g["start"].(map[string]interface{})["line"] != want[i]["start"].(map[string]interface{})["line"] ||
			g["start"].(map[string]interface{})["character"] != want[i]["start"].(map[string]interface{})["character"] ||
			g["end"].(map[string]interface{})["character"] != want[i]["end"].(map[string]interface{})["character"] {
			return false
		}
	}
	return true
}

func TestLinkedEditingRangeThroughTheServer(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	defer h.close()
	h.readResponse(h.send("initialize", initParams()))
	h.notify("initialized", map[string]interface{}{})
	uri := rootURI() + "/linked_probe.php"
	// "é" is two bytes but one UTF-16 unit: the second range's columns show
	// the conversion.
	text := "<?php\nfunction total(int $qty) {\n    echo \"é\" . $qty;\n    return $this;\n}\n$top = 1;\n"
	h.notify("textDocument/didOpen", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri, "languageId": "php", "version": 1, "text": text},
	})

	ranges, pattern := linkedEditingRanges(t, h, uri, map[string]interface{}{"line": 1, "character": 21})
	if !sameRanges(ranges, rangeAt(1, 20, 23), rangeAt(2, 16, 19)) {
		t.Errorf("ranges = %v", ranges)
	}
	if pattern == nil || pattern == "" {
		t.Error("no wordPattern")
	}
	for name, pos := range map[string]map[string]interface{}{
		"$this":           {"line": 3, "character": 13},
		"top of the file": {"line": 5, "character": 2},
	} {
		if ranges, _ := linkedEditingRanges(t, h, uri, pos); ranges != nil {
			t.Errorf("%s: got %v, want null", name, ranges)
		}
	}

	resp := h.readResponse(h.send("textDocument/linkedEditingRange", "not an object"))
	if errObj, _ := resp["error"].(map[string]interface{}); errObj == nil || errObj["code"] != float64(-32602) {
		t.Errorf("invalid params: %v", resp)
	}
}

const linkedEditingView = `<div>
@php
    $label = fn ($item) => strtoupper($item);
@endphp
@foreach($users as $member)
    <p>{{ $label($member) }}</p>
@endforeach
</div>
`

func TestLinkedEditingRangeInBlade(t *testing.T) {
	t.Parallel()
	h, _, viewURI := bladeWorkspace(t, linkedEditingView)
	defer h.close()
	ranges, _ := linkedEditingRanges(t, h, viewURI, posOf(t, linkedEditingView, "$item)", 2))
	if !sameRanges(ranges, rangeAt(2, 18, 22), rangeAt(2, 39, 43)) {
		t.Errorf("arrow function parameter in @php: %v", ranges)
	}
	for _, needle := range []string{"$member)", "$label(", "div"} {
		if ranges, _ := linkedEditingRanges(t, h, viewURI, posOf(t, linkedEditingView, needle, 2)); ranges != nil {
			t.Errorf("%s: got %v, want null", needle, ranges)
		}
	}
}
