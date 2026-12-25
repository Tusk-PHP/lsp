package wordpress

import (
	"cmp"
	"slices"
	"strings"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// AssetKind tells scripts from styles: WordPress keeps the handles of each
// apart, so one may name both.
type AssetKind string

const (
	Script AssetKind = "script"
	Style  AssetKind = "style"
)

// Asset is a place that registers a script or a style under a handle.
type Asset struct {
	Handle string
	Kind   AssetKind
	URI    string
	// Range is where the handle is written, without its quotes: in the call,
	// or in the list or variable the call takes it from.
	Range textpos.Range

	// enqueues is set for a call that enqueues the asset as well, which
	// registers it only when nothing did before.
	enqueues bool
}

// assetFunction is what a function that takes a handle does with it.
type assetFunction struct {
	kind      AssetKind
	registers bool // it makes the handle, rather than use one that exists
	enqueues  bool // it makes the handle when it's given a source
}

// takesDependencies reports whether the function takes a list of handles too.
func (f assetFunction) takesDependencies() bool {
	return f.registers || f.enqueues
}

// assetFunctions are WordPress's functions whose first argument, $handle, is
// a script's or a style's handle.
var assetFunctions = map[string]assetFunction{
	"wp_register_script":         {kind: Script, registers: true},
	"wp_enqueue_script":          {kind: Script, enqueues: true},
	"wp_dequeue_script":          {kind: Script},
	"wp_deregister_script":       {kind: Script},
	"wp_localize_script":         {kind: Script},
	"wp_add_inline_script":       {kind: Script},
	"wp_set_script_translations": {kind: Script},
	"wp_script_is":               {kind: Script},
	"wp_script_add_data":         {kind: Script},
	"wp_register_style":          {kind: Style, registers: true},
	"wp_enqueue_style":           {kind: Style, enqueues: true},
	"wp_dequeue_style":           {kind: Style},
	"wp_deregister_style":        {kind: Style},
	"wp_add_inline_style":        {kind: Style},
	"wp_style_is":                {kind: Style},
	"wp_style_add_data":          {kind: Style},
}

// The parameters of the functions that register an asset, and of
// WP_Dependencies::add(), by position and name.
const (
	handleParam, handlePosition = "handle", 0
	sourceParam, sourcePosition = "src", 1
	depsParam, depsPosition     = "deps", 2
)

// assetRegistry is the kind of asset a WP_Scripts or WP_Styles object holds,
// told by the names WordPress gives it: `$scripts->add()` in a
// wp_default_scripts callback, `$wp_scripts` and `wp_scripts()`.
func assetRegistry(source string, e ast.Expr) (AssetKind, bool) {
	name := ""
	switch e := e.(type) {
	case *ast.Variable:
		name = e.Text(source)
	case *ast.Call:
		name = token.FoldName(ast.FunctionName(source, e))
	}
	switch name {
	case "$scripts", "$wp_scripts", "wp_scripts":
		return Script, true
	case "$styles", "$wp_styles", "wp_styles":
		return Style, true
	}
	return "", false
}

type assetKey struct {
	kind   AssetKind
	handle string
}

// Assets indexes the handles of the scripts and styles the project and
// WordPress register, per file as files are indexed.
type Assets struct {
	mu       sync.RWMutex
	files    map[string][]Asset
	byHandle map[assetKey][]Asset
}

// NewAssets returns an empty index of handles.
func NewAssets() *Assets {
	return &Assets{files: map[string][]Asset{}, byHandle: map[assetKey][]Asset{}}
}

// IndexFile reads the handles a file registers, replacing what was read from
// it before; an empty source removes it. file is source parsed, or nil to have
// it parsed when the file may register any. It reports whether it does.
func (a *Assets) IndexFile(uri, source string, file *parser.FileNode) bool {
	if a == nil {
		return false
	}
	var assets []Asset
	if packages := isPackagesFile(uri); packages || mayRegisterAssets(source) {
		if file == nil {
			file = parser.ParseFile(source, token.Latest)
		}
		if file != nil { // nil when the parser failed on it
			r := newAssetReader(uri, source, file.Tree)
			if packages {
				r.readPackages()
			}
			r.readCalls()
			assets = r.assets
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, old := range a.files[uri] {
		key := assetKey{old.Kind, old.Handle}
		kept := slices.DeleteFunc(a.byHandle[key], func(o Asset) bool { return o.URI == uri })
		if len(kept) == 0 {
			delete(a.byHandle, key)
		} else {
			a.byHandle[key] = kept
		}
	}
	if len(assets) == 0 {
		delete(a.files, uri)
		return false
	}
	a.files[uri] = assets
	for _, asset := range assets {
		key := assetKey{asset.Kind, asset.Handle}
		a.byHandle[key] = append(a.byHandle[key], asset)
	}
	return true
}

// mayRegisterAssets is a cheap test of whether a file can register a script
// or a style, so most files are never parsed for it. Function names are
// written in any case, but hardly ever are.
func mayRegisterAssets(source string) bool {
	for _, call := range []string{"p_register_s", "P_Register_S", "p_enqueue_s", "P_Enqueue_S", "scripts->add(", "scripts()->add(", "styles->add(", "styles()->add("} {
		if strings.Contains(source, call) {
			return true
		}
	}
	return false
}

// AssetArg is the string at the cursor that names an asset by its handle.
type AssetArg struct {
	Kind    AssetKind
	Handle  string
	Partial string // what is written before the cursor
}

// HandleArg recognizes an argument that takes the handle of an asset that
// exists: the first of wp_enqueue_script(), wp_localize_script() and the like,
// or an item of a list of dependencies.
func (a *Assets) HandleArg(arg ast.CallArg) (AssetArg, bool) {
	if a == nil || arg.Value != ast.ArgString {
		return AssetArg{}, false
	}
	is := func(position int, name string) bool {
		return arg.Name == name || arg.Name == "" && arg.Index == position
	}
	fn, ok := assetFunctions[token.FoldName(arg.Function)]
	if !ok && arg.Receiver != nil && token.EqualFold(arg.Method, "add") {
		fn.registers = true
		fn.kind, ok = assetRegistry(arg.Source(), arg.Receiver)
	}
	if !ok {
		return AssetArg{}, false
	}
	out := AssetArg{Kind: fn.kind, Handle: arg.Text, Partial: arg.Partial}
	if arg.InArray {
		return out, fn.takesDependencies() && is(depsPosition, depsParam)
	}
	return out, !fn.registers && is(handlePosition, handleParam)
}

// Find returns where the asset arg names is registered: by a call that only
// does that before one that enqueues it too, and in the file at uri, where it
// is named, before another.
func (a *Assets) Find(uri string, arg AssetArg) (Asset, bool) {
	a.mu.RLock()
	found := slices.Clone(a.byHandle[assetKey{arg.Kind, arg.Handle}])
	a.mu.RUnlock()
	if len(found) == 0 {
		return Asset{}, false
	}
	first := func(before, after bool) int {
		switch {
		case before == after:
			return 0
		case before:
			return -1
		}
		return 1
	}
	return slices.MinFunc(found, func(x, y Asset) int {
		return cmp.Or(first(!x.enqueues, !y.enqueues), first(x.URI == uri, y.URI == uri), cmp.Compare(x.URI, y.URI),
			cmp.Compare(x.Range.Start.Line, y.Range.Start.Line), cmp.Compare(x.Range.Start.Character, y.Range.Start.Character))
	}), true
}

// StartingWith returns the handles of arg's kind that start with what is
// written before the cursor, sorted.
func (a *Assets) StartingWith(arg AssetArg) []string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	var handles []string
	for key := range a.byHandle {
		if key.kind == arg.Kind && strings.HasPrefix(key.handle, arg.Partial) {
			handles = append(handles, key.handle)
		}
	}
	slices.Sort(handles)
	return handles
}
