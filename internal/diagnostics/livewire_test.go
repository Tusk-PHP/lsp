package diagnostics

import (
	"io"
	"log"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

func TestLivewireFindings(t *testing.T) {
	const uri = "file:///app/resources/views/livewire/counter.blade.php"
	const view = "<div>\n<a wire:click=\"nope\">\n<input wire:model=\"nothing\">\n</div>\n"
	idx := symbols.NewIndex()
	idx.IndexFile("file:///vendor/livewire/src/Component.php", "<?php\nnamespace Livewire;\nabstract class Component {}\n")
	idx.IndexFile("file:///app/Livewire/Counter.php", "<?php\nnamespace App\\Livewire;\nclass Counter extends \\Livewire\\Component {}\n")
	p := NewProvider(idx, "laravel", t.TempDir(), log.New(io.Discard, "", 0), config.DefaultConfig())
	livewireOnly := func(source string) []Diagnostic {
		var out []Diagnostic
		for _, d := range p.Analyze(uri, source) {
			if strings.HasPrefix(d.Code, "invalid-wire-") {
				out = append(out, d)
			}
		}
		return out
	}
	if got := livewireOnly(view); len(got) != 0 {
		t.Errorf("without Livewire: %+v", got)
	}
	p.Livewire = &livewire.Views{
		Index:     idx,
		Resolver:  resolve.NewEngine(idx).Resolver,
		Read:      idx.GetFileSource,
		Component: func(string) (string, bool) { return `App\Livewire\Counter`, true },
	}
	if got := livewireOnly(view); len(got) != 0 {
		t.Errorf("before the project is indexed: %+v", got)
	}
	idx.MarkReady()
	got := livewireOnly(view)
	if len(got) != 2 || got[0].Code != string(rule.InvalidWireAction) || got[1].Code != string(rule.InvalidWireModel) {
		t.Fatalf("got %+v", got)
	}
	if want := (textpos.Range{Start: textpos.Position{Line: 1, Character: 15}, End: textpos.Position{Line: 1, Character: 19}}); got[0].Range != want {
		t.Errorf("range %+v", got[0].Range)
	}
	if got := livewireOnly(strings.Replace(view, "<a", "{{-- @tusk-ignore invalid-wire-action --}}\n<a", 1)); len(got) != 1 || got[0].Code != string(rule.InvalidWireModel) {
		t.Errorf("one ignored: %+v", got)
	}

	cfg := config.DefaultConfig()
	if err := cfg.SetDiagnosticRulesJSON(`{"invalid-wire-action": "off", "invalid-wire-model": "off"}`); err != nil {
		t.Fatal(err)
	}
	p.SetConfig(cfg)
	if got := livewireOnly(view); len(got) != 0 {
		t.Errorf("rules turned off: %+v", got)
	}
}
