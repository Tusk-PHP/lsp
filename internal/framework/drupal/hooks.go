package drupal

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

// HookAttributeFQN is the attribute that makes a method a hook
// implementation, since Drupal 11.1.
const HookAttributeFQN = `Drupal\Core\Hook\Attribute\Hook`

// HookDeclaration is a hook an *.api.php file documents: Name is the hook's
// name as written after hook_ (cron, form_FORM_ID_alter), Function the
// documenting function's name.
type HookDeclaration struct {
	Name     string
	Function string
	URI      string
	Range    textpos.Range
}

// HookImplementation is a function or method that implements a hook: Hook is
// the hook's name as implemented (form_user_login_form_alter). Symbol is the
// implementation's fully qualified name, a function's name or Class::method.
type HookImplementation struct {
	Hook   string
	Module string
	Symbol string
	URI    string
	Range  textpos.Range
}

type fileHooks struct {
	declarations    []HookDeclaration
	implementations []HookImplementation
}

// Hooks knows the hooks a Drupal site documents and the functions and
// methods that implement them, from the symbols the index holds:
//
//   - a hook is documented by a hook_<name>() function in an *.api.php file;
//   - a <module>_<hook>() function implements one in the module's (or
//     theme's) .module, .theme, .install or theme-settings.php file, where
//     Drupal looks for them, when a <module>.info.yml is next to it;
//   - a method implements one with #[Hook('<hook>')], or a class with
//     #[Hook('<hook>', method: '…')], in a module's Drupal\<module>\Hook
//     namespace (its src/Hook folder).
//
// Implementations are linked to the documented hook of the same name, or to
// the documented hook whose placeholders match it: form_user_form_alter to
// form_FORM_ID_alter. One that matches no documented hook is kept, unlinked,
// until a declaration that matches it is indexed.
type Hooks struct {
	mu    sync.RWMutex
	scans symbols.FileScans
	files map[string]fileHooks
	// declared holds the documented hooks without placeholders, by folded
	// name; patterns the others, by their first literal segment.
	declared map[string]HookDeclaration
	patterns map[string][]hookPattern
	byName   map[string]HookDeclaration
	// implementations holds the implementations by the folded name of the
	// documented hook they implement.
	implementations map[string][]HookImplementation
}

// NewHooks returns an empty index of hooks.
func NewHooks() *Hooks {
	h := &Hooks{files: make(map[string]fileHooks)}
	h.relinkLocked()
	return h
}

// DiscoverHooks finds the documented hooks and their implementations in
// every indexed file.
func DiscoverHooks(index *symbols.Index) *Hooks {
	h := NewHooks()
	for _, uri := range index.GetAllFileURIs() {
		if found := hooksIn(uri, index.GetFileSymbols(uri)); !found.empty() {
			h.files[uri] = found
		}
	}
	h.relinkLocked()
	return h
}

// Scan reads the hooks of every indexed file again. A file UpdateFile was
// called for meanwhile stays current.
func (h *Hooks) Scan(index *symbols.Index) {
	if h == nil {
		return
	}
	scan := h.scans.Begin(&h.mu)
	defer h.scans.End(&h.mu, scan)
	h.finishScan(scan, DiscoverHooks(index), index)
}

func (h *Hooks) finishScan(scan *symbols.FileScan, found *Hooks, index *symbols.Index) {
	h.scans.Finish(&h.mu, scan, func(uri, _ string) { found.UpdateFile(index, uri) }, func() {
		h.files, h.declared, h.patterns, h.byName, h.implementations = found.files, found.declared, found.patterns, found.byName, found.implementations
	})
}

// UpdateFile reads again what uri documents and implements after it was
// re-indexed, or forgets it when it was removed. An edit to an
// implementation re-links that file's implementations only; one to an
// *.api.php file re-links every implementation.
func (h *Hooks) UpdateFile(index *symbols.Index, uri string) {
	if h == nil {
		return
	}
	found := hooksIn(uri, index.GetFileSymbols(uri))
	h.mu.Lock()
	defer h.mu.Unlock()
	h.scans.Updated(uri, "")
	previous, had := h.files[uri]
	if !had && found.empty() {
		return
	}
	if found.empty() {
		delete(h.files, uri)
	} else {
		h.files[uri] = found
	}
	if len(previous.declarations) > 0 || len(found.declarations) > 0 {
		h.relinkLocked()
		return
	}
	touched := make(map[string]bool)
	for _, impl := range previous.implementations {
		if decl, ok := h.declarationLocked(impl.Hook); ok {
			touched[token.FoldName(decl.Name)] = true
		}
	}
	for key := range touched {
		impls := slices.DeleteFunc(slices.Clone(h.implementations[key]), func(impl HookImplementation) bool { return impl.URI == uri })
		if len(impls) == 0 {
			delete(h.implementations, key)
		} else {
			h.implementations[key] = impls
		}
	}
	for _, impl := range found.implementations {
		h.linkLocked(impl)
	}
}

func (f fileHooks) empty() bool {
	return len(f.declarations) == 0 && len(f.implementations) == 0
}

// relinkLocked rebuilds the declarations' maps and links every
// implementation to its declaration again.
func (h *Hooks) relinkLocked() {
	h.declared = make(map[string]HookDeclaration)
	h.patterns = make(map[string][]hookPattern)
	h.byName = make(map[string]HookDeclaration)
	h.implementations = make(map[string][]HookImplementation)
	uris := make([]string, 0, len(h.files))
	for uri := range h.files {
		uris = append(uris, uri)
	}
	// The first file in URI order wins a hook documented twice.
	slices.Sort(uris)
	for _, uri := range uris {
		for _, decl := range h.files[uri].declarations {
			key := token.FoldName(decl.Name)
			if _, ok := h.byName[key]; ok {
				continue
			}
			h.byName[key] = decl
			if p, ok := newHookPattern(decl.Name); ok {
				h.patterns[p.key()] = append(h.patterns[p.key()], p)
			} else {
				h.declared[key] = decl
			}
		}
	}
	for _, uri := range uris {
		for _, impl := range h.files[uri].implementations {
			h.linkLocked(impl)
		}
	}
}

func (h *Hooks) linkLocked(impl HookImplementation) {
	decl, ok := h.declarationLocked(impl.Hook)
	if !ok {
		return
	}
	key := token.FoldName(decl.Name)
	impls := append(h.implementations[key], impl)
	slices.SortFunc(impls, func(a, b HookImplementation) int {
		return cmp.Or(strings.Compare(a.URI, b.URI), cmp.Compare(a.Range.Start.Line, b.Range.Start.Line), strings.Compare(a.Symbol, b.Symbol))
	})
	h.implementations[key] = impls
}

// declarationLocked finds the documented hook a hook of this name is: the
// one of the same name, or the most specific pattern that matches it.
func (h *Hooks) declarationLocked(name string) (HookDeclaration, bool) {
	key := token.FoldName(name)
	if decl, ok := h.declared[key]; ok {
		return decl, true
	}
	segments := strings.Split(key, "_")
	var best hookPattern
	found := false
	for _, group := range [][]hookPattern{h.patterns[segments[0]], h.patterns[""]} {
		for _, p := range group {
			if p.matches(segments) && (!found || p.better(best)) {
				best, found = p, true
			}
		}
	}
	if !found {
		return HookDeclaration{}, false
	}
	return h.byName[token.FoldName(best.name)], true
}

// Declaration returns the documented hook a hook of this name is, as
// invokeAll(), alter() or #[Hook] name it: cron gives hook_cron(),
// form_user_login_form_alter gives hook_form_FORM_ID_alter().
func (h *Hooks) Declaration(name string) (HookDeclaration, bool) {
	if h == nil || name == "" {
		return HookDeclaration{}, false
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.declarationLocked(name)
}

// DeclaredBy returns the hook a function documents: fn is a hook_<name>()
// function of an *.api.php file.
func (h *Hooks) DeclaredBy(fn *symbols.Symbol) (HookDeclaration, bool) {
	if h == nil || fn == nil || fn.Kind != symbols.KindFunction || !isAPIFile(fn.URI) {
		return HookDeclaration{}, false
	}
	name, ok := cutHookPrefix(fn.FQN)
	if !ok {
		return HookDeclaration{}, false
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	decl, ok := h.byName[token.FoldName(name)]
	return decl, ok && decl.URI == fn.URI
}

// Implementations lists the functions and methods that implement a
// documented hook, in file order.
func (h *Hooks) Implementations(decl HookDeclaration) []HookImplementation {
	if h == nil {
		return nil
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return slices.Clone(h.implementations[token.FoldName(decl.Name)])
}

// ImplementationAt returns the hook the function or method fqn, declared in
// uri, implements, and that hook's documentation.
func (h *Hooks) ImplementationAt(uri, fqn string) (HookImplementation, HookDeclaration, bool) {
	if h == nil {
		return HookImplementation{}, HookDeclaration{}, false
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, impl := range h.files[uri].implementations {
		if token.EqualFold(impl.Symbol, fqn) {
			if decl, ok := h.declarationLocked(impl.Hook); ok {
				return impl, decl, true
			}
		}
	}
	return HookImplementation{}, HookDeclaration{}, false
}

// Declarations lists every documented hook, by name.
func (h *Hooks) Declarations() []HookDeclaration {
	if h == nil {
		return nil
	}
	h.mu.RLock()
	out := make([]HookDeclaration, 0, len(h.byName))
	for _, decl := range h.byName {
		out = append(out, decl)
	}
	h.mu.RUnlock()
	slices.SortFunc(out, func(a, b HookDeclaration) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// hooksIn reads what one file's symbols document and implement.
func hooksIn(uri string, syms []*symbols.Symbol) fileHooks {
	var out fileHooks
	if len(syms) == 0 {
		return out
	}
	if isAPIFile(uri) {
		for _, fn := range syms {
			if fn.Kind != symbols.KindFunction {
				continue
			}
			if name, ok := cutHookPrefix(fn.FQN); ok {
				out.declarations = append(out.declarations, HookDeclaration{Name: name, Function: fn.FQN, URI: fn.URI, Range: fn.Range})
			}
		}
		return out
	}
	module, looked := "", false
	for _, sym := range syms {
		switch sym.Kind {
		case symbols.KindFunction:
			if strings.Contains(sym.FQN, `\`) {
				continue
			}
			if !looked {
				module, looked = hookFileModule(uri), true
			}
			if module == "" {
				continue
			}
			if hook, ok := cutModulePrefix(sym.FQN, module); ok {
				out.implementations = append(out.implementations, HookImplementation{Hook: hook, Module: module, Symbol: sym.FQN, URI: sym.URI, Range: sym.Range})
			}
		case symbols.KindClass:
			out.implementations = append(out.implementations, classHooks(sym)...)
		}
	}
	return out
}

// classHooks reads the hooks a class in a module's Drupal\<module>\Hook
// namespace implements with #[Hook].
func classHooks(cls *symbols.Symbol) []HookImplementation {
	module, ok := hookClassModule(cls.FQN)
	if !ok {
		return nil
	}
	var out []HookImplementation
	add := func(attr *symbols.Attribute, m *symbols.Symbol) {
		hook, ok := attributeString(attr, "hook", 0)
		if !ok || hook == "" {
			return
		}
		owner := module
		if name, ok := attributeString(attr, "module", 2); ok && name != "" {
			owner = name
		}
		out = append(out, HookImplementation{Hook: hook, Module: owner, Symbol: m.FQN, URI: m.URI, Range: m.Range})
	}
	for i := range cls.Attributes() {
		attr := &cls.Attributes()[i]
		if !token.EqualFold(attr.FQN, HookAttributeFQN) {
			continue
		}
		method, ok := attributeString(attr, "method", 1)
		if !ok || method == "" {
			method = "__invoke"
		}
		for _, m := range cls.Children {
			if m.Kind == symbols.KindMethod && token.EqualFold(m.Name, method) {
				add(attr, m)
			}
		}
	}
	for _, m := range cls.Children {
		if m.Kind != symbols.KindMethod {
			continue
		}
		for i := range m.Attributes() {
			if attr := &m.Attributes()[i]; token.EqualFold(attr.FQN, HookAttributeFQN) {
				add(attr, m)
			}
		}
	}
	return out
}

// hookClassModule reads the module a class in Drupal\<module>\Hook (or a
// namespace below it) belongs to.
func hookClassModule(fqn string) (string, bool) {
	parts := strings.Split(strings.TrimPrefix(fqn, `\`), `\`)
	if len(parts) < 4 || parts[0] != "Drupal" || parts[2] != "Hook" {
		return "", false
	}
	return parts[1], true
}

// attributeString reads an attribute's string argument, passed by name or
// at position (counting positional arguments only).
func attributeString(attr *symbols.Attribute, name string, position int) (string, bool) {
	positional := 0
	for _, arg := range attr.Args {
		if arg.Name == name || arg.Name == "" && positional == position {
			return unquote(strings.TrimSpace(arg.Value))
		}
		if arg.Name == "" {
			positional++
		}
	}
	return "", false
}

func unquote(value string) (string, bool) {
	if len(value) < 2 || value[0] != value[len(value)-1] || value[0] != '\'' && value[0] != '"' {
		return "", false
	}
	return value[1 : len(value)-1], true
}

// cutHookPrefix strips hook_ from a documenting function's name.
func cutHookPrefix(name string) (string, bool) {
	if len(name) <= len(HookFunctionPrefix) || !strings.EqualFold(name[:len(HookFunctionPrefix)], HookFunctionPrefix) {
		return "", false
	}
	return name[len(HookFunctionPrefix):], true
}

// cutModulePrefix strips <module>_ from an implementing function's name.
func cutModulePrefix(name, module string) (string, bool) {
	prefix := module + "_"
	if len(name) <= len(prefix) || !strings.EqualFold(name[:len(prefix)], prefix) {
		return "", false
	}
	return name[len(prefix):], true
}

// isAPIFile reports whether a path or URI is an *.api.php file, where
// Drupal documents hooks.
func isAPIFile(uri string) bool {
	return strings.HasSuffix(strings.ToLower(uri), ".api.php")
}

// hookFileExtensions are the files a module or theme's procedural hooks are
// in, besides theme-settings.php.
var hookFileExtensions = []string{".module", ".theme", ".install"}

// hookFileModule returns the module or theme whose hook file uri is, or ""
// when it isn't one: <name>.module, <name>.theme or <name>.install with a
// <name>.info.yml next to it, or a theme's theme-settings.php.
func hookFileModule(uri string) string {
	path, err := symbols.URIToPath(uri)
	if err != nil {
		return ""
	}
	dir, base := filepath.Split(path)
	if strings.EqualFold(base, "theme-settings.php") {
		return extensionIn(dir)
	}
	for _, ext := range hookFileExtensions {
		if len(base) > len(ext) && strings.EqualFold(base[len(base)-len(ext):], ext) {
			name := base[:len(base)-len(ext)]
			if isFile(filepath.Join(dir, name+".info.yml")) {
				return name
			}
			return ""
		}
	}
	return ""
}

// extensionIn returns the name of the extension whose .info.yml is in dir,
// or "".
func extensionIn(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() && strings.HasSuffix(strings.ToLower(name), ".info.yml") && isExtensionInfo(filepath.Join(dir, name)) {
			return name[:len(name)-len(".info.yml")]
		}
	}
	return ""
}
