package livewire

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// Uploads returns the properties the file inputs of a view are bound to, by
// name: `<input type="file" wire:model="photo">`. It is true for one that
// takes several files.
func Uploads(view string) map[string]bool {
	if !strings.Contains(view, "wire:model") || !strings.Contains(view, "file") {
		return nil
	}
	nodes := blade.Parse(view)
	var found map[string]bool
	var tag blade.Span
	var model string
	var file, multiple bool
	done := func() {
		if file && parser.IsIdentifier(model) {
			if found == nil {
				found = map[string]bool{}
			}
			found[model] = found[model] || multiple
		}
	}
	attributes(view, nodes, len(view), func(a attribute) bool {
		if a.tag != tag {
			done()
			tag, model, file, multiple = a.tag, "", false, false
		}
		value := view[a.value.Start:a.value.End]
		switch name := view[a.name.Start:a.name.End]; {
		case name == "type":
			file = value == "file"
		case name == "multiple":
			multiple = true
		case a.hasValue && (name == "wire:model" || strings.HasPrefix(name, "wire:model.")):
			model = value
		}
		return true
	})
	done()
	return found
}

// UploadType returns the type of a property files are uploaded to, which
// declares typ: the files Livewire puts there, when it says nothing more.
func UploadType(m *symbols.Symbol, typ string, several bool) string {
	switch {
	case several && (untyped(m) || typ == "array"):
		return "array<int, " + uploadedFile + ">"
	case !several && untyped(m):
		return uploadedFile + "|null"
	}
	return typ
}
