package livewire

import (
	"path/filepath"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/token"
)

// Component is the class every Livewire component extends.
const Component = `Livewire\Component`

// computedAttribute marks a method whose result is read as a property,
// `$this->name`.
const computedAttribute = `Livewire\Attributes\Computed`

// IsComponent reports whether class is a Livewire component.
func IsComponent(idx *symbols.Index, class string) bool {
	if idx == nil || class == "" {
		return false
	}
	for _, parent := range idx.GetInheritanceChain(class) {
		if token.EqualFold(parent, Component) {
			return true
		}
	}
	return false
}

// ViewComponent returns the component a Livewire 4 single-file or
// multi-file component's view belongs to: the class in the view itself
// (`⚡counter.blade.php`), or in the class file beside it
// (`⚡counter/counter.php` for `⚡counter/counter.blade.php`). It looks the
// files up in the index, and returns "" for any other view.
func ViewComponent(idx *symbols.Index, uri string) string {
	if class := ViewComponentClass(idx, uri); class != nil {
		return class.FQN
	}
	return ""
}

// ViewComponentClass is ViewComponent with the class itself, as declared in
// that file, or nil. Its name alone may be another file's too (see
// componentClassIn).
func ViewComponentClass(idx *symbols.Index, uri string) *symbols.Symbol {
	if idx == nil {
		return nil
	}
	if class := componentClassIn(idx, uri); class != nil {
		return class
	}
	path, err := symbols.URIToPath(uri)
	if err != nil {
		return nil
	}
	dir, file := filepath.Split(path)
	name := strings.TrimSuffix(file, ".blade.php")
	if strings.TrimPrefix(filepath.Base(dir), "⚡") != strings.TrimPrefix(name, "⚡") {
		return nil
	}
	return componentClassIn(idx, symbols.PathToURI(filepath.Join(dir, name+".php")))
}

// componentClassIn returns the component a file declares, or nil. The name
// of one with no name comes from its source, so two files that say the same,
// as new components do, share it: only the file tells them apart.
func componentClassIn(idx *symbols.Index, uri string) *symbols.Symbol {
	for _, sym := range idx.GetFileSymbols(uri) {
		if sym.Kind == symbols.KindClass && IsComponent(idx, sym.FQN) {
			return sym
		}
	}
	return nil
}

// ClassSource returns the PHP of a single-file component's class: the
// `<?php … ?>` block a view starts with, when it declares `new class`. The
// view's text up to the end of the block is kept as is, so positions in the
// class are positions in the view. ok is false for any other view.
func ClassSource(view string) (string, bool) {
	if !declaresClass(view) {
		return "", false
	}
	block, ok := phpBlock(view)
	if !ok || !declaresClass(block) {
		return "", false
	}
	return block, true
}

// declaresClass is a cheap test of whether PHP may declare an anonymous
// class: `new class`, or `new #[Title('…')] class` with attributes.
func declaresClass(php string) bool {
	return strings.Contains(php, "new class") || strings.Contains(php, "new #[")
}

// ComputedProperties returns the properties a component's computed
// properties are read as: a method marked `#[Computed]`, or Livewire 2's
// `getNameProperty()`, is `$this->name`. Each is typed as its method returns
// and placed at it. Properties the class declares itself are left out.
func ComputedProperties(class *symbols.Symbol) []*symbols.Symbol {
	if class == nil {
		return nil
	}
	declared := map[string]bool{}
	for _, m := range class.Children {
		if m.Kind == symbols.KindProperty {
			declared[m.Name] = true
		}
	}
	var out []*symbols.Symbol
	for _, m := range class.Children {
		if m.Kind != symbols.KindMethod || m.IsStatic() {
			continue
		}
		name, ok := computedName(m)
		if !ok || declared["$"+name] {
			continue
		}
		declared["$"+name] = true
		out = append(out, &symbols.Symbol{
			Name:       "$" + name,
			FQN:        class.FQN + "::$" + name,
			Kind:       symbols.KindProperty,
			URI:        m.URI,
			Source:     m.Source,
			Visibility: symbols.VisibilityPublic,
			Type:       m.ReturnType,
			DocComment: m.DocComment,
			Range:      m.Range,
			Flags:      symbols.FlagVirtual | symbols.FlagReadonly,
		})
	}
	return out
}

func computedName(m *symbols.Symbol) (string, bool) {
	if m.Attribute(computedAttribute) != nil {
		return m.Name, true
	}
	const prefix, suffix = "get", "Property"
	n := m.Name
	if len(n) <= len(prefix)+len(suffix) || !strings.HasPrefix(n, prefix) || !strings.HasSuffix(n, suffix) {
		return "", false
	}
	studly := n[len(prefix) : len(n)-len(suffix)]
	if c := studly[0]; c < 'A' || c > 'Z' {
		return "", false
	}
	return string(studly[0]+'a'-'A') + studly[1:], true
}

// AddMembers completes the components a file declares in the index: their
// computed properties are added, and their uploads typed. A file indexed
// again loses that, so this runs after each time it is.
func AddMembers(idx *symbols.Index, uri string) {
	if idx == nil {
		return
	}
	for _, sym := range idx.GetFileSymbols(uri) {
		if sym.Kind == symbols.KindClass && IsComponent(idx, sym.FQN) {
			addMembers(idx, sym)
		}
	}
}

// AddAllMembers completes every component in the index, and what Livewire's
// traits give them.
func AddAllMembers(idx *symbols.Index) {
	if idx == nil {
		return
	}
	typeOwnMembers(idx)
	for _, sym := range idx.GetDescendants(Component) {
		addMembers(idx, sym)
	}
}

func addMembers(idx *symbols.Index, class *symbols.Symbol) {
	typeUploads(idx, class)
	if props := ComputedProperties(class); len(props) > 0 {
		idx.AddVirtualMembers(class.FQN, props)
	}
}

// IsViewProperty reports whether a member of a component is a variable of
// its view: a public property, not static, declared by the app rather than
// by Livewire, and not one of the computed properties, which are only read
// through `$this`.
func IsViewProperty(m *symbols.Symbol) bool {
	return m.Kind == symbols.KindProperty && m.Visibility == symbols.VisibilityPublic && !m.IsStatic() &&
		!m.IsVirtual() && !strings.HasPrefix(m.ParentFQN, `Livewire\`)
}
