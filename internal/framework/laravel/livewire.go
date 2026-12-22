package laravel

import (
	"path/filepath"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/lexer"
	"github.com/Tusk-PHP/parser/token"
)

const (
	layoutAttribute = `Livewire\Attributes\Layout`
	voltFacade      = `Livewire\Volt\Volt`
)

// livewireLocations returns the directories Livewire 4 registers as
// locations for views and anonymous components (see livewire.Config).
// known is false when an entry can't be read, so a view or component may
// live anywhere.
func livewireLocations(root string) (dirs []string, known bool) {
	c := livewire.ReadConfig(root)
	return c.Locations, c.LocationsKnown
}

// Livewire returns where the app's Livewire components come from: its config
// alone until its providers can be read.
func (p *Providers) Livewire() livewire.Sources {
	if regs := p.Get(); regs != nil {
		return regs.Livewire
	}
	return livewire.ReadConfig(p.rootPath).Sources()
}

// onLivewire reports whether the method at i is called on Livewire: its
// facade, `app('livewire')`, or the `$livewire` a callback receives.
func (ps *providerScan) onLivewire(toks []phpToken, i int) bool {
	if i < 2 {
		return false
	}
	switch t := toks[i-2]; {
	case toks[i-1].Kind == token.DoubleColon:
		return isName(t.Kind) && lexer.LastSegment(ps.scan_.resolveClass(t.Value)) == "Livewire"
	case t.Kind == token.RightParen && i > 3:
		name, ok := literalString(toks, tokenSpan{i - 3, i - 2})
		return ok && name == "livewire"
	default:
		return t.Value == "$livewire"
	}
}

// livewireCall reads what a provider registers with Livewire.
func (ps *providerScan) livewireCall(method string, toks []phpToken, args []tokenSpan) {
	s := &ps.regs.Livewire
	arg := func(position int, name string) (tokenSpan, bool) { return namedArg(toks, args, position, name) }
	text := func(position int, name string) (value string, given bool) {
		a, given := arg(position, name)
		if !given {
			return "", false
		}
		value, _ = literalString(toks, a)
		return unescapePHP(value), true
	}
	dir := func(position int, name string) (path string, given bool) {
		a, given := arg(position, name)
		if !given {
			return "", false
		}
		path, _ = ps.path_(toks, []tokenSpan{a}, 0)
		return path, true
	}
	register := func(classAt int) {
		name, _ := text(0, "name")
		if a, given := arg(classAt, "class"); given {
			class := ps.classArg(toks, a)
			if name == "" || class == "" {
				s.Complete = false
				return
			}
			s.Classes[name] = class
			return
		}
		if len(args) == 1 {
			// A class alone goes by its own name.
			s.Complete = s.Complete && ps.classArg(toks, args[0]) != ""
			return
		}
		path, _ := dir(1, "viewPath")
		if name == "" || path == "" {
			s.Complete = false
			return
		}
		s.Files[name] = path
	}
	switch method {
	case "component":
		register(1)
	case "addComponent":
		register(2)
	case "addLocation":
		if path, given := dir(0, "viewPath"); path != "" {
			s.Locations = append(s.Locations, path)
		} else if given {
			s.Complete = false
		}
		if ns, given := text(1, "classNamespace"); ns != "" {
			s.ClassNamespaces = append(s.ClassNamespaces, strings.Trim(ns, `\`))
		} else if given {
			s.Complete = false
		}
	case "addNamespace":
		if prefix, _ := text(0, "namespace"); prefix != "" {
			var ns livewire.Namespace
			ns.Views, _ = dir(1, "viewPath")
			classes, _ := text(2, "classNamespace")
			ns.Classes = strings.Trim(classes, `\`)
			s.Namespaces[prefix] = ns
		}
	case "resolveMissingComponent":
		s.Complete = false
	}
}

// onVolt reports whether the method at i is called on Volt's facade.
func (ps *providerScan) onVolt(toks []phpToken, i int) bool {
	return i >= 2 && toks[i-1].Kind == token.DoubleColon && isName(toks[i-2].Kind) &&
		token.EqualFold(ps.scan_.resolveClass(toks[i-2].Value), voltFacade)
}

// voltMount reads the directories Volt finds its components in:
// `Volt::mount([resource_path('views/pages')])`.
func (ps *providerScan) voltMount(toks []phpToken, args []tokenSpan) {
	s := &ps.regs.Livewire
	config := livewire.ReadConfig(ps.root)
	paths, given := namedArg(toks, args, 0, "paths")
	if !given {
		views := filepath.Join(ps.root, "resources", "views")
		s.Locations = append(s.Locations, filepath.Join(views, "livewire"), filepath.Join(views, "pages"))
		return
	}
	dirs := []tokenSpan{paths}
	if toks[paths.start].Kind == token.LeftBracket {
		dirs = splitItems(toks, tokenSpan{paths.start + 1, paths.end - 1})
	}
	for _, dir := range dirs {
		// `config('livewire.view_path', …)`, as Volt's own provider writes it.
		if at := dir.start; dir.end-at > 2 && toks[at].Value == "config" && toks[at+1].Kind == token.LeftParen {
			if key, ok := literalString(toks, tokenSpan{at + 2, at + 3}); ok && key == "livewire.view_path" {
				s.Locations = append(s.Locations, config.ViewPath)
				continue
			}
		}
		if path, ok := ps.path_(toks, []tokenSpan{dir}, 0); ok {
			s.Locations = append(s.Locations, path)
		} else {
			s.Complete = false
		}
	}
}

// namedArg returns the argument given at a position, or by name.
func namedArg(toks []phpToken, args []tokenSpan, position int, name string) (tokenSpan, bool) {
	for i, a := range args {
		if a.end-a.start > 2 && toks[a.start+1].Kind == token.Colon {
			if toks[a.start].Value == name {
				return tokenSpan{a.start + 2, a.end}, true
			}
		} else if i == position {
			return a, true
		}
	}
	return tokenSpan{}, false
}

// livewireSources are where components come from before the providers add to
// it. They are complete in an app with the usual layout.
func livewireSources(root string, c livewire.Config) livewire.Sources {
	s := c.Sources()
	if appInAppDir(root) {
		s.App = filepath.Join(root, "app")
	}
	s.Complete = c.LocationsKnown && s.App != ""
	return s
}

// IsLivewireNameArg reports whether arg names the component of a full page:
// `Route::livewire('/settings', 'pages::settings')`, or Volt's
// `Volt::route('/settings', 'settings')`.
func IsLivewireNameArg(arg ast.CallArg) bool {
	return (arg.Method == "livewire" || arg.Method == "route" && isVoltFacade(arg.Class)) &&
		arg.Index == 1 && !arg.InArray && arg.Value == ast.ArgString
}

func isVoltFacade(class string) bool {
	return class == "Volt" || token.EqualFold(class, voltFacade)
}

// LayoutViewArg reads the view Livewire's `#[Layout('layouts.app')]` names.
// resolveClass resolves a class name as the file writes it.
func LayoutViewArg(arg ast.CallArg, resolveClass func(string) string) (*ViewContext, bool) {
	if !arg.Attribute || arg.InArray || arg.Value != ast.ArgString || arg.Name != "name" && (arg.Name != "" || arg.Index != 0) ||
		!token.EqualFold(resolveClass(arg.Class), layoutAttribute) {
		return nil, false
	}
	return &ViewContext{Name: arg.Text, Partial: arg.Partial, Quote: arg.Quote}, true
}
