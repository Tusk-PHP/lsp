package livewire

import (
	"maps"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/types"
)

func TestWithData(t *testing.T) {
	const volt = "<?php\nuse function Livewire\\Volt\\{state, with};\n"
	for _, tt := range []struct{ src, class, want string }{
		{"<?php\nnamespace App;\nclass A { function with() { if ($x) { return ['a' => 1]; } return ['b' => $this->b(), 'c-d' => 1, 3, ...$x]; } }", `App\A`, "a=1 b=$this->b()"},
		{"<?php\nclass A { function with() { return $all; } function f() { return ['a' => 1]; } }", "A", ""},
		{"<?php\nclass A { function with() { array_map(function () { return ['a' => 1]; }, []); return; } }", "A", ""},
		{"<?php\nclass A { abstract function with(); } class B { function with() { return ['b' => 1]; } }", "A", ""},
		{"<?php\nclass A { function with() { return ['b' => 1]; } }", "Other", ""},
		{"\n<?php\n#[A]\nnew\n#[B]\nclass { function with() { return ['b' => 1]; } };\n?>\n<p>with(</p>", "class@anonymous", "b=1"},
		{volt + "with(['a' => fn () => 1, 'b' => 2]);\n?>\n<p></p>", "", "a=1 b=2"},
		{volt + "with(fn () => ['a' => 1]);", "", "a=1"},
		{volt + "with(function () { return ['a' => 1]; });", "", "a=1"},
		{volt + "with('a', 1);", "", "a=1"},
		{volt + "with(a: 1, b: 2);", "", "a=1 b=2"},
		{volt + "with(); with($x); with('a'); with($a, 1); state(with(['a' => 1])); other()->with(['a' => 1]); $x = 1;", "", ""},
		{"<p>no PHP</p>", "", ""},
	} {
		class := tt.class
		if class == "class@anonymous" {
			block, _ := phpBlock(tt.src)
			for _, name := range parsePHP(block).anonymous {
				class = name
			}
		}
		var got []string
		for _, p := range WithData(tt.src, class) {
			if key := tt.src[p.Key.Start:p.Key.End]; key != p.Name {
				t.Errorf("%s: $%s is at %q", tt.src, p.Name, key)
			}
			got = append(got, p.Name+"="+tt.src[p.Value.Start:p.Value.End])
		}
		if strings.Join(got, " ") != tt.want {
			t.Errorf("%s:\n got %v\nwant %s", tt.src, got, tt.want)
		}
	}
}

func TestUploads(t *testing.T) {
	for view, want := range map[string]map[string]bool{
		`<input type="file" wire:model="a"><input wire:model.live="b" multiple type='file'>`:        {"a": false, "b": true},
		`<x-field type="file" wire:model="a" /><input type="file" wire:model="a" multiple>`:         {"a": true},
		`<input type="text" wire:model="a" accept="file"><input type="file"><i wire:model="b"></i>`: nil,
		`<input type="file" wire:model="form.a"><input type="file" wire:model="{{ $x }}">`:          nil,
		`<input type="file">`: nil,
	} {
		if got := Uploads(view); !maps.Equal(got, want) {
			t.Errorf("%s: %v, want %v", view, got, want)
		}
	}
}

func TestUploadType(t *testing.T) {
	for _, tt := range []struct {
		m       symbols.Symbol
		typ     string
		several bool
		want    string
	}{
		{symbols.Symbol{}, "", false, "?" + uploadedFile},
		{symbols.Symbol{}, "", true, "array<int, " + uploadedFile + ">"},
		{symbols.Symbol{Type: types.Share("array")}, "array", true, "array<int, " + uploadedFile + ">"},
		{symbols.Symbol{Type: types.Share("array")}, "array", false, "array"},
		{symbols.Symbol{Type: types.Share("?string")}, "?string", false, "?string"},
		{symbols.Symbol{DocComment: "/** @var Photo */"}, "", false, ""},
	} {
		if got := UploadType(&tt.m, resolve.ParseGenericType(tt.typ), tt.several).Text(); got != tt.want {
			t.Errorf("%+v: %q, want %q", tt, got, tt.want)
		}
	}
}
