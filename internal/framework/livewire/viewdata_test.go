package livewire

import (
	"maps"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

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
		{symbols.Symbol{}, "", false, uploadedFile + "|null"},
		{symbols.Symbol{}, "", true, "array<int, " + uploadedFile + ">"},
		{symbols.Symbol{Type: "array"}, "array", true, "array<int, " + uploadedFile + ">"},
		{symbols.Symbol{Type: "array"}, "array", false, "array"},
		{symbols.Symbol{Type: "?string"}, "?string", false, "?string"},
		{symbols.Symbol{DocComment: "/** @var Photo */"}, "", false, ""},
	} {
		if got := UploadType(&tt.m, tt.typ, tt.several); got != tt.want {
			t.Errorf("%+v: %q, want %q", tt, got, tt.want)
		}
	}
}
