package hover

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func hoverBuiltinCall(t *testing.T, source, word string) string {
	t.Helper()
	idx := symbols.NewIndex()
	idx.RegisterBuiltinsForProfile(symbols.BuiltinProfile{PHPVersion: "8.3"})
	p := NewProvider(idx, nil, "")
	for i, line := range strings.Split(source, "\n") {
		if c := strings.Index(line, word+"("); c >= 0 {
			h := p.GetHover("file:///app/a.php", source, protocol.Position{Line: i, Character: c + 1})
			if h == nil {
				t.Fatalf("no hover on %s", word)
			}
			return h.Contents.Value
		}
	}
	t.Fatalf("no call of %s", word)
	return ""
}

func TestHoverOnABuiltinFunctionShowsItsManualText(t *testing.T) {
	got := hoverBuiltinCall(t, "<?php\n$host = parse_url('https://example.com', PHP_URL_HOST);\n", "parse_url")
	for _, want := range []string{
		"): array | string | int | false | null\n```\n\nParse a URL and return its components.\n",
		"\n**Params**\n- `$url` — The URL to parse.\n- `$component` — Specify one of `PHP_URL_SCHEME`",
		"\n**Returns** — On seriously malformed URLs, `parse_url()` may return `false`.",
		"[PHP Manual](https://www.php.net/manual/en/function.parse-url.php)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q in:\n%s", want, got)
		}
	}
}

func TestHoverOnABuiltinMethodShowsOnlyTheParamsItTakes(t *testing.T) {
	got := hoverBuiltinCall(t, "<?php\n$d = new DateTime();\necho $d->format('Y');\n", "format")
	if !strings.Contains(got, "Returns date formatted according to given format.") || !strings.Contains(got, "- `$format` — The format of the outputted date") {
		t.Errorf("want DateTime::format's manual text, got:\n%s", got)
	}
	if strings.Contains(got, "$object") {
		t.Errorf("the procedural style's $object isn't a parameter of the method:\n%s", got)
	}
}

func TestHoverKeepsABuiltinsOwnDocblockOverTheManual(t *testing.T) {
	doc := withManual(parser.ParseDocBlock("/** Own summary.\n * @param string $url Own words.\n * @return int Own return. */"),
		&symbols.Symbol{Params: []symbols.ParamInfo{{Name: "$url"}, {Name: "$component"}}},
		&symbols.ManualDoc{Summary: "Manual summary.", Params: map[string]string{"$url": "Manual url.", "$component": "Manual component."}, Returns: "Manual return."})
	if doc.Summary != "Own summary." || doc.Return.Description != "Own return." {
		t.Errorf("own summary and return win: %+v", doc)
	}
	if len(doc.Params) != 2 || doc.Params[0].Description != "Own words." || doc.Params[1].Description != "Manual component." {
		t.Errorf("own param text wins, the manual fills the rest in signature order: %+v", doc.Params)
	}
}
