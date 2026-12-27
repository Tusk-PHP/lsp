package livewire

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/token"
)

// Livewire's own traits and classes declare few types. Those a component's
// code and its view read are filled in here.

const (
	paginationTrait = `Livewire\WithPagination`
	uploadsTrait    = `Livewire\WithFileUploads`
	uploadedFile    = `Livewire\Features\SupportFileUploads\TemporaryUploadedFile`
	pagesTrait      = `Livewire\Features\SupportPagination\HandlesPagination`
)

// A page is a number, or a cursor with cursorPaginate().
const pages = "array<string, int|string>"

// memberTypes are what the methods return.
var memberTypes = map[string]string{
	pagesTrait + "::getPage":         "int|string",
	uploadedFile + "::temporaryUrl":  "string",
	uploadedFile + "::isPreviewable": "bool",
	uploadedFile + "::exists":        "bool",
	uploadedFile + "::delete":        "bool",
	uploadedFile + "::get":           "string|null",
	uploadedFile + "::storeAs":       "string",
}

// typeOwnMembers types the members WithPagination and WithFileUploads give a
// component.
func typeOwnMembers(idx *symbols.Index) {
	idx.RefineProperty(pagesTrait+"::$paginators", pages, false)
	for method, typ := range memberTypes {
		idx.RefineMethodReturnType(method, typ)
	}
}

// typeUploads types the properties of a class with WithFileUploads whose
// `#[Validate]` wants a file, when they declare no type of their own.
func typeUploads(idx *symbols.Index, class *symbols.Symbol) {
	for _, m := range class.Children {
		if m.Kind == symbols.KindProperty && isPublic(m) && untyped(m) && validatesFile(m) && idx.IsSubtypeOf(class.FQN, uploadsTrait) {
			idx.SetPropertyType(m.FQN, uploadedFile+"|null")
		}
	}
}

func untyped(m *symbols.Symbol) bool {
	return m.Type == nil && !strings.Contains(m.DocComment, "@var")
}

// fileRules are the validation rules only a file passes.
var fileRules = map[string]bool{"file": true, "image": true, "mimes": true, "mimetypes": true, "extensions": true, "dimensions": true}

// validatesFile reports whether a property's own rules are a file's.
func validatesFile(m *symbols.Symbol) bool {
	for _, a := range m.Attributes() {
		if !token.EqualFold(a.FQN, `Livewire\Attributes\Validate`) && !token.EqualFold(a.FQN, `Livewire\Attributes\Rule`) {
			continue
		}
		rules, _ := a.Args.Get("rule", 0)
		if strings.Contains(rules, "=>") {
			return false // rules of the items: `['photos.*' => 'image']`
		}
		for _, rule := range strings.FieldsFunc(rules, func(c rune) bool { return strings.ContainsRune(`'"[]|, `, c) }) {
			name, _, _ := strings.Cut(rule, ":")
			if fileRules[name] {
				return true
			}
		}
	}
	return false
}
