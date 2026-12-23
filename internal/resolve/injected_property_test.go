package resolve

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

const injectedSource = `<?php
namespace App;
/** @template T */
class Repository { public static $shared; }
class Item {}
class Service {
    /** @param Repository<Item> $documented */
    public function __construct(private Repository $injected, private Repository $documented, private Repository $plain) {}
    public function run() {
        $this->injected;
        $this->documented;
        $this->plain;
        $this->run();
        Repository::$shared;
    }
}
`

// at is the position of the end of anchor's first occurrence in src.
func at(src, anchor string) textpos.Position {
	i := strings.Index(src, anchor) + len(anchor) - 1
	return textpos.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
}

// The container's InjectedProperty hook types a property read with ->, and
// only one; PropertyTypeAt gives the type a property read has.
func TestInjectedPropertyAndPropertyTypeAt(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///app/Service.php", injectedSource)
	e := NewEngine(idx)
	var asked []string
	e.InjectedProperty = func(r *Resolver, property *symbols.Symbol) (ResolvedType, bool) {
		asked = append(asked, property.Name)
		if property.Name == "$injected" {
			return ParseGenericType(`App\Repository<App\Item>`), true
		}
		return ResolvedType{}, false
	}
	file := parser.ParseFile(injectedSource, token.Latest)
	r := e.Resolver()
	for anchor, want := range map[string]string{
		"$this->injected":     `App\Repository<App\Item>`,
		"$this->documented":   `App\Repository<App\Item>`,
		"$this->plain":        `App\Repository`,
		"$this->run":          "", // a call, not a property read
		"Repository::$shared": "",
	} {
		rt, _ := r.PropertyTypeAt(injectedSource, at(injectedSource, anchor), file)
		if got := rt.FullString(); got != want {
			t.Errorf("%s: %q, want %q", anchor, got, want)
		}
	}
	if got, _ := r.PropertyTypeAt(injectedSource, at(injectedSource, "$this->plain"), nil); !got.IsEmpty() {
		t.Errorf("without a file: %q", got.FullString())
	}
	for _, name := range asked {
		if name == "$shared" || name == "run" {
			t.Errorf("the hook was asked for %s", name)
		}
	}
	if len(asked) == 0 {
		t.Error("the hook was never asked")
	}
}
