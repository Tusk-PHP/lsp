package analyzer

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const (
	constantFooURI = "file:///foo.php"
	constantUseURI = "file:///use.php"
	constantFoo    = "<?php\nnamespace Foo;\nconst BARX = 1;\necho BARX;\n"
	constantUse    = `<?php
echo BARX;
namespace Other;
use const Foo\BARX as RENAMED;
echo BARX;
echo \Foo\BARX, \fOO\BARX, \Foo\barx;
echo RENAMED;
new BARX();
class Own { const BARX = 2; function f() { return BARX + self::BARX; } }
namespace Third;
use const Foo\BARX;
echo BARX;
`
)

func constantAnalyzer() (*Analyzer, func(string) string) {
	sources := map[string]string{constantFooURI: constantFoo, constantUseURI: constantUse}
	idx := symbols.NewIndex()
	for uri, src := range sources {
		idx.IndexFile(uri, src)
	}
	return NewAnalyzer(idx, nil), func(uri string) string { return sources[uri] }
}

func constantAt(t *testing.T, src string, line int, needle string) protocol.Position {
	t.Helper()
	at := strings.Index(strings.Split(src, "\n")[line], needle)
	if at < 0 {
		t.Fatalf("%q isn't on line %d", needle, line)
	}
	return protocol.Position{Line: line, Character: at + 1}
}

func places(uri string, ranges ...protocol.Range) []string {
	var out []string
	for _, r := range ranges {
		out = append(out, fmt.Sprintf("%s:%d:%d", strings.TrimPrefix(uri, "file:///"), r.Start.Line, r.Start.Character))
	}
	return out
}

// fooBarx is every place that names Foo\BARX.
var fooBarx = []string{"foo.php:2:6", "foo.php:3:5", "use.php:10:14", "use.php:11:5", "use.php:3:14", "use.php:5:21", "use.php:5:10"}

func TestDefinitionOfAConstantLooksWherePHPDoes(t *testing.T) {
	a, _ := constantAnalyzer()
	for _, c := range []struct {
		line         int
		needle, want string
	}{
		{1, "BARX", ""},
		{3, "BARX", "foo.php:2:6"},
		{3, "RENAMED", "foo.php:2:6"},
		{4, "BARX", ""},
		{5, `Foo\BARX`, "foo.php:2:6"},
		{5, `fOO\BARX`, "foo.php:2:6"},
		{5, `Foo\barx`, ""},
		{6, "RENAMED", "foo.php:2:6"},
		{7, "BARX", ""},
		{8, "BARX = 2", "use.php:8:18"},
		{8, "BARX + ", ""},
		{8, "BARX; }", "use.php:8:18"},
		{11, "BARX", "foo.php:2:6"},
	} {
		got := ""
		if loc := a.FindDefinition(constantUseURI, constantUse, constantAt(t, constantUse, c.line, c.needle)); loc != nil {
			got = places(loc.URI, loc.Range)[0]
		}
		if got != c.want {
			t.Errorf("line %d, %q: definition = %q, want %q", c.line, c.needle, got, c.want)
		}
	}
}

func TestReferencesHighlightsAndRenameOfAConstantAgree(t *testing.T) {
	a, read := constantAnalyzer()
	want := slices.Sorted(slices.Values(fooBarx))
	for _, from := range []struct {
		uri, src string
		line     int
		needle   string
	}{
		{constantFooURI, constantFoo, 2, "BARX"},
		{constantFooURI, constantFoo, 3, "BARX"},
		{constantUseURI, constantUse, 5, `fOO\BARX`},
		{constantUseURI, constantUse, 11, "BARX"},
	} {
		pos := constantAt(t, from.src, from.line, from.needle)
		var refs []string
		for _, loc := range a.FindAllReferences(from.uri, from.src, pos, read) {
			refs = append(refs, places(loc.URI, loc.Range)...)
		}
		if slices.Sort(refs); !slices.Equal(refs, want) {
			t.Errorf("%s:%d: references = %v, want %v", from.uri, from.line, refs, want)
		}

		edit, err := a.Rename(context.Background(), from.uri, from.src, pos, "NEWX", read)
		if err != nil || edit == nil {
			t.Fatalf("%s:%d: rename = %v, %v", from.uri, from.line, edit, err)
		}
		var renamed []string
		for uri, edits := range edit.Changes {
			for _, e := range edits {
				renamed = append(renamed, places(uri, e.Range)...)
			}
		}
		if slices.Sort(renamed); !slices.Equal(renamed, want) {
			t.Errorf("%s:%d: renamed = %v, want %v", from.uri, from.line, renamed, want)
		}

		var highlights, here []string
		for _, h := range a.GetDocumentHighlights(from.uri, from.src, pos) {
			highlights = append(highlights, places(from.uri, h.Range)...)
		}
		for _, place := range want {
			if strings.HasPrefix(place, strings.TrimPrefix(from.uri, "file:///")) {
				here = append(here, place)
			}
		}
		if slices.Sort(highlights); !slices.Equal(highlights, here) {
			t.Errorf("%s:%d: highlights = %v, want %v", from.uri, from.line, highlights, here)
		}
	}
}

func TestAnUndefinedConstantHasNoReferencesHighlightsOrRename(t *testing.T) {
	a, read := constantAnalyzer()
	src := "<?php\nfunction BARX() {}\necho BARX;\n"
	if p := a.PrepareRename("file:///new.php", src, constantAt(t, src, 2, "BARX")); p != nil {
		t.Errorf("a function of the same name isn't renamed: %+v", p)
	}
	pos := constantAt(t, constantUse, 4, "BARX")
	if refs := a.FindAllReferences(constantUseURI, constantUse, pos, read); refs != nil {
		t.Errorf("references = %+v, want none", refs)
	}
	if h := a.GetDocumentHighlights(constantUseURI, constantUse, pos); h != nil {
		t.Errorf("highlights = %+v, want none", h)
	}
	if p := a.PrepareRename(constantUseURI, constantUse, pos); p != nil {
		t.Errorf("prepareRename = %+v, want nothing", p)
	}
}

func TestReferencesToADefinedConstantReachEveryNamespace(t *testing.T) {
	sources := map[string]string{
		"file:///boot.php": "<?php\nnamespace Boot;\ndefine('APP_VERSION', '1');\n",
		constantUseURI:     "<?php\nnamespace A;\necho APP_VERSION;\nnamespace B;\nconst APP_VERSION = 2;\necho APP_VERSION, \\APP_VERSION;\n",
	}
	idx := symbols.NewIndex()
	for uri, src := range sources {
		idx.IndexFile(uri, src)
	}
	a := NewAnalyzer(idx, nil)
	var refs []string
	for _, loc := range a.FindAllReferences(constantUseURI, sources[constantUseURI], protocol.Position{Line: 2, Character: 6}, func(uri string) string { return sources[uri] }) {
		refs = append(refs, places(loc.URI, loc.Range)...)
	}
	slices.Sort(refs)
	if want := []string{"boot.php:2:8", "use.php:2:5", "use.php:5:19"}; !slices.Equal(refs, want) {
		t.Errorf("references = %v, want %v", refs, want)
	}
}
