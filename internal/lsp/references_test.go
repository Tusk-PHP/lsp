package lsp

import (
	"fmt"
	"slices"
	"testing"
)

func TestReferencesHonourIncludeDeclaration(t *testing.T) {
	t.Parallel()
	h := initHarness(t)
	defer h.close()
	const uri = "file:///tmp/references_context.php"
	source := `<?php
class ZebraToFind { public function run(): void {} }
function fooToFind(ZebraToFind $x) { $x?->run(); return new ZebraToFind(); }
$result = new ZebraToFind(); strlen("abc"); array_slice([1], 0, 2);
class LonelyToFind {}
`
	h.notify("textDocument/didOpen", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri, "languageId": "php", "version": 1, "text": source},
	})
	with := map[string]interface{}{"context": map[string]interface{}{"includeDeclaration": true}}
	without := map[string]interface{}{"context": map[string]interface{}{"includeDeclaration": false}}
	uses := []string{"2:19", "2:60", "3:14"}
	for _, c := range []struct {
		at     string
		params map[string]interface{}
		want   []string
	}{
		{"ZebraToFind {", with, append([]string{"1:6"}, uses...)},
		{"ZebraToFind {", nil, append([]string{"1:6"}, uses...)},
		{"ZebraToFind {", without, uses},
		{"ZebraToFind()", without, uses},
		{"$x)", without, []string{"2:37"}},
		{"LonelyToFind", with, []string{"4:6"}},
		{"LonelyToFind", without, []string{}},
	} {
		var locs []testLocation
		request(t, h, "textDocument/references", uri, posOf(t, source, c.at, 1), c.params, &locs)
		if locs == nil {
			t.Errorf("%s with %v: the result is null, not a list", c.at, c.params)
		}
		got := []string{}
		for _, l := range locs {
			got = append(got, fmt.Sprintf("%d:%d", l.Range.Start.Line, l.Range.Start.Character))
		}
		slices.Sort(got)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s with %v: got %v, want %v", c.at, c.params, got, c.want)
		}
	}
}
