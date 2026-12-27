package livewire

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/types"
	"github.com/Tusk-PHP/parser/token"
)

// Another component is rendered by its tag, `<livewire:counter :count="1" />`,
// or by `@livewire('counter')`.

const tagPrefix = "livewire:"

// componentOfTag returns the name a tag gives its component. ok is false for
// another tag, and for those that are Livewire's own.
func componentOfTag(tag string) (name string, ok bool) {
	name, ok = strings.CutPrefix(tag, tagPrefix)
	if !ok || isDynamic(tag) || name == "styles" || name == "scripts" || name == "slot" || strings.HasPrefix(name, "slot:") {
		return "", false
	}
	return name, true
}

// isDynamic reports whether a tag takes its component's name in an attribute.
func isDynamic(tag string) bool {
	return tag == tagPrefix+"dynamic-component" || tag == tagPrefix+"is"
}

// namesComponent reports whether an attribute is the one a dynamic
// component's name is in, as plain text.
func namesComponent(src string, a attribute) bool {
	name := src[a.name.Start:a.name.End]
	return a.hasValue && (name == "component" || name == "is") && isDynamic(src[a.tag.Start:a.tag.End])
}

// componentNameAt returns the component name the cursor is on in a tag.
func (p *place) componentNameAt() (blade.Span, bool) {
	switch p.spot {
	case onTagName:
		name := blade.Span{Start: p.tag.Start + len(tagPrefix), End: p.tag.End}
		tag := p.src[p.tag.Start:p.tag.End]
		_, ok := componentOfTag(tag)
		return name, ok && p.offset >= name.Start
	case onValue:
		return p.value, namesComponent(p.src, p.attribute)
	}
	return blade.Span{}, false
}

// tagAttributes reads the whole tag the cursor is in.
func (p *place) tagAttributes() []attribute {
	var all []attribute
	m := markupAt(p.src, p.nodes, p.tag.Start)
	m.tag(p.tag.Start, len(p.src), func(a attribute) bool {
		all = append(all, a)
		return true
	})
	return all
}

// tagComponent returns the component of the tag the cursor is in, or nil.
func (v *Views) tagComponent(p *place, attributes []attribute) *symbols.Symbol {
	name, ok := componentOfTag(p.src[p.tag.Start:p.tag.End])
	for _, a := range attributes {
		if namesComponent(p.src, a) {
			name, ok = p.src[a.value.Start:a.value.End], true
		}
	}
	if !ok || v.Sources == nil {
		return nil
	}
	return v.component(v.Sources(), name)
}

func (v *Views) completeComponent(p *place, name blade.Span) (Completions, bool) {
	if v.Sources == nil {
		return Completions{}, false
	}
	return Completions{Range: p.rangeOf(name), Items: v.ComponentItems(p.src[name.Start:p.offset])}, true
}

// completeParameter offers what a component takes, as attributes of its tag.
func (v *Views) completeParameter(p *place) (Completions, bool) {
	span := blade.Span{Start: p.offset, End: p.offset}
	if p.spot == onName {
		span = p.name
	}
	typed := p.src[span.Start:p.offset]
	if strings.HasPrefix(typed, "@") {
		return Completions{}, false
	}
	attributes := p.tagAttributes()
	class := v.tagComponent(p, attributes)
	if class == nil {
		return Completions{}, false
	}
	given := map[string]bool{}
	for _, a := range attributes {
		if a.name != span {
			given[parameterOf(p.src[a.name.Start:a.name.End])] = true
		}
	}
	found := Completions{Range: p.rangeOf(span)}
	for _, param := range v.parameters(class.FQN) {
		if given[param.name] {
			continue
		}
		name := param.attribute
		if strings.HasPrefix(typed, ":") || !takesText(param.typ) {
			name = ":" + name
		}
		item := Item{Label: name, Insert: name, Symbol: param.property, Detail: strings.TrimSpace(strings.ReplaceAll(param.describe(), "`", ""))}
		if p.spot != onName || !p.hasValue {
			item.Insert, item.Snippet = name+`="$1"`, true
		}
		found.Items = append(found.Items, item)
	}
	return found, true
}

// takesText reports whether a parameter is given as plain text. Anything else
// is PHP, and its attribute starts with a colon.
func takesText(typ *types.Shared) bool {
	text := false
	for _, part := range typ.Expr().UnionMembers() {
		switch {
		case token.EqualFold(part.Name, "string"):
			text = true
		case !part.IsNull():
			return false
		}
	}
	return text
}

// parameterOf is the parameter an attribute gives: `:open-all` is openAll.
func parameterOf(attribute string) string {
	return parameterName(strings.TrimPrefix(strings.TrimPrefix(attribute, ":"), "$"))
}

// parameterTarget returns the property or the parameter of mount() the
// attribute at the cursor gives.
func (v *Views) parameterTarget(p *place) (Target, bool) {
	class := v.tagComponent(p, p.tagAttributes())
	if class == nil {
		return Target{}, false
	}
	name := parameterOf(p.nameText())
	params := v.parameters(class.FQN)
	i := slices.IndexFunc(params, func(param parameter) bool { return param.name == name })
	if i < 0 {
		return Target{}, false
	}
	t := Target{Range: p.rangeOf(p.name), Symbol: params[i].property}
	if t.Symbol == nil {
		mount := params[i].mount
		signature := strings.TrimSpace(params[i].typ.Text() + " $" + name)
		if def := params[i].def; def != "" {
			signature += " = " + def
		}
		t.Doc = "```php\n" + signature + "\n```\n\nA parameter of `" + mount.Name + "()`."
		t.Declared = &Location{URI: mount.URI, Range: mount.Range}
	}
	return t, true
}

func (v *Views) componentTargetAt(p *place, name blade.Span) (Target, bool) {
	t, ok := v.ComponentTarget(p.src[name.Start:name.End])
	t.Range = p.rangeOf(name)
	return t, ok
}

// The class that knows a component's name, in the versions of Livewire whose
// lookup this package follows.
const (
	finderClass   = `Livewire\Finder\Finder`                // 4
	registryClass = `Livewire\Mechanisms\ComponentRegistry` // 3
	// voltComponent is there with Volt, which finds components of its own.
	voltComponent = `Livewire\Volt\Component`
)

// maxMissing bounds how many names of a view are looked for on disk.
const maxMissing = 100

// missingComponents reports the components a view names that don't exist.
func (v *Views) missingComponents(s Sources, src string, nodes []blade.Node) []blade.Diagnostic {
	var found []blade.Diagnostic
	known := map[string]bool{}
	missing := 0
	check := func(name string, at blade.Span) {
		exists, seen := known[name]
		if !seen {
			exists = missing == maxMissing || !v.missing(s, name)
			known[name] = exists
		}
		if exists {
			return
		}
		if !seen {
			missing++
		}
		found = append(found, blade.Diagnostic{
			Problem:  blade.Problem{Span: at, Message: "Livewire component `" + name + "` not found"},
			Code:     rule.UnknownComponent,
			Severity: rule.SeverityWarning,
		})
	}
	for _, n := range nodes {
		if n.Kind != blade.KindComponent {
			continue
		}
		name, ok := componentOfTag(n.Name)
		if end := n.Span.End; ok && (end == len(src) || isSpace(src[end]) || src[end] == '>' || src[end] == '/') {
			check(name, blade.Span{Start: n.Expr.Start + len(tagPrefix), End: n.Expr.End})
		}
	}
	for _, r := range blade.Refs(src, nodes) {
		if r.Kind == blade.RefLivewire {
			check(r.Name, r.Span)
		}
	}
	return found
}

// namesComplete reports whether a component not found doesn't exist.
func (v *Views) namesComplete(s Sources) bool {
	if !s.Complete || !v.Index.Ready() || v.Index.Lookup(voltComponent) != nil ||
		v.Index.Lookup(finderClass) == nil && v.Index.Lookup(registryClass) == nil {
		return false
	}
	return !slices.ContainsFunc(s.ClassNamespaces, func(ns string) bool {
		_, ok := s.classFile(ns)
		return !ok
	})
}

// classFile is where the class of a name in the `App\` namespace is, without
// its extension. ok is false for another namespace.
func (s Sources) classFile(class string) (path string, ok bool) {
	rel, ok := strings.CutPrefix(class, `App\`)
	return filepath.Join(s.App, filepath.FromSlash(strings.ReplaceAll(rel, `\`, "/"))), ok && s.App != ""
}

// missing reports whether no component has a name, and no file is where its
// class or view would be: one may be too new for the index, or something the
// index doesn't take for a component. A package's (`pkg::name`) is never
// reported, as for Blade components.
func (v *Views) missing(s Sources, name string) bool {
	if !plainName(name) || s.Classes[name] != "" || s.Files[name] != "" || v.component(s, name) != nil {
		return false
	}
	for _, ns := range s.ClassNamespaces {
		for _, class := range classNames(name) {
			if path, _ := s.classFile(ns + `\` + class); exists(path + ".php") {
				return false
			}
		}
	}
	for _, dir := range s.Locations {
		for _, path := range viewPaths(dir, name) {
			if exists(path+".blade.php") || exists(multiFileClass(path)) {
				return false
			}
		}
	}
	return true
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// componentRef returns the component name a directive holds at offset,
// closed or still being typed.
func (p *place) componentRef(typing bool) (blade.Span, bool) {
	if typing {
		ref, ok := blade.PartialRefAt(p.src, p.offset)
		return ref.Span, ok && ref.Kind == blade.RefLivewire
	}
	ref, ok := blade.RefAt(blade.Refs(p.src, p.nodes), p.offset)
	return ref.Span, ok && ref.Kind == blade.RefLivewire
}
