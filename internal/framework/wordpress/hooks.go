package wordpress

import (
	"cmp"
	"slices"
	"strings"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/lexer"
	"github.com/Tusk-PHP/parser/token"
)

// hookFunction is what a function that takes a hook's name does with it.
// WordPress keeps actions and filters in one table, so one name is one hook
// whichever functions it's given to.
type hookFunction struct {
	filter     bool // it works on filters, not actions
	adds       bool // it adds a callback to the hook
	fires      bool // it runs the hook's callbacks
	array      bool // it takes the callbacks' arguments as an array
	deprecated bool // it fires a hook that is deprecated
}

// hookFunctions are WordPress's functions whose first argument, $hook_name,
// names a hook.
var hookFunctions = map[string]hookFunction{
	"add_action":               {adds: true},
	"remove_action":            {},
	"remove_all_actions":       {},
	"has_action":               {},
	"did_action":               {},
	"doing_action":             {},
	"do_action":                {fires: true},
	"do_action_ref_array":      {fires: true, array: true},
	"do_action_deprecated":     {fires: true, deprecated: true, array: true},
	"add_filter":               {filter: true, adds: true},
	"remove_filter":            {filter: true},
	"remove_all_filters":       {filter: true},
	"has_filter":               {filter: true},
	"did_filter":               {filter: true},
	"doing_filter":             {filter: true},
	"apply_filters":            {filter: true, fires: true},
	"apply_filters_ref_array":  {filter: true, fires: true, array: true},
	"apply_filters_deprecated": {filter: true, fires: true, deprecated: true, array: true},
}

// The names of the parameters that take the hook's name and the callback.
const (
	hookNameParam     = "hook_name"
	hookCallbackParam = "callback"
)

// HookCall is a call that names a hook with a literal string.
type HookCall struct {
	Name string
	URI  string
	// Range is where the name is, without its quotes.
	Range textpos.Range

	function hookFunction
	// Offsets in the file: the name's, the call's and its docblock's, which
	// is empty when nothing documents the hook there.
	name      uint32
	call, doc ast.Span
	// args are the arguments a call that fires the hook passes to its
	// callbacks, and unread is set when they can't be told, as for
	// do_action_ref_array( 'hook', $args ).
	args   []ast.Span
	unread bool
	// callback is the function or method a call adds to the hook, when it's
	// named: see callbackOf.
	callback callback
}

// callback names a function (class is empty) or a method: class is the one
// the call is written in, whose own or inherited method it is. Both are
// fully qualified.
type callback struct {
	class, name string
}

// key is what callbacks are looked up by: a method's name alone, as the
// class that declares it may be another than the one that adds it.
func (c callback) key() string {
	if c.class != "" {
		return "::" + token.FoldName(c.name)
	}
	return token.FoldName(c.name)
}

// Hooks indexes the calls that fire, add to or ask about WordPress's hooks by
// the hook they name, per file as files are indexed. A name built at run time
// (`"save_post_{$type}"`) names no hook that can be told, so it isn't
// indexed.
type Hooks struct {
	mu     sync.RWMutex
	files  map[string][]HookCall // file → its calls
	byName map[string][]HookCall // hook → the calls that name it, in no particular order
	// callbacks holds the calls that add a named callback, by its key.
	callbacks map[string][]HookCall
}

// NewHooks returns an empty index of hooks.
func NewHooks() *Hooks {
	return &Hooks{files: map[string][]HookCall{}, byName: map[string][]HookCall{}, callbacks: map[string][]HookCall{}}
}

// IndexFile reads the hooks a file names, replacing what was read from it
// before; an empty source removes it. file is source parsed, or nil to have it
// parsed when the file may name a hook. It reports whether the file
// names any.
func (h *Hooks) IndexFile(uri, source string, file *parser.FileNode) bool {
	if h == nil {
		return false
	}
	var calls []HookCall
	if strings.Contains(source, "_action") || strings.Contains(source, "_filter") {
		if file == nil {
			file = parser.ParseFile(source, token.Latest)
		}
		if file != nil { // nil when the parser failed on it
			calls = hookCallsIn(uri, source, file)
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range h.files[uri] {
		dropFile(h.byName, c.Name, uri)
		if c.callback.name != "" {
			dropFile(h.callbacks, c.callback.key(), uri)
		}
	}
	if len(calls) == 0 {
		delete(h.files, uri)
		return false
	}
	h.files[uri] = calls
	for _, c := range calls {
		h.byName[c.Name] = append(h.byName[c.Name], c)
		if c.callback.name != "" {
			h.callbacks[c.callback.key()] = append(h.callbacks[c.callback.key()], c)
		}
	}
	return true
}

// dropFile removes uri's calls from those under key.
func dropFile(calls map[string][]HookCall, key, uri string) {
	kept := slices.DeleteFunc(calls[key], func(c HookCall) bool { return c.URI == uri })
	if len(kept) == 0 {
		delete(calls, key)
	} else {
		calls[key] = kept
	}
}

// Calls returns every call that names the hook, by file and place.
func (h *Hooks) Calls(name string) []HookCall {
	if h == nil {
		return nil
	}
	h.mu.RLock()
	calls := slices.Clone(h.byName[name])
	h.mu.RUnlock()
	slices.SortFunc(calls, func(a, b HookCall) int {
		return cmp.Or(strings.Compare(a.URI, b.URI), cmp.Compare(a.name, b.name))
	})
	return calls
}

// Fired returns the call that stands for a hook: of those that fire it, one
// with a docblock before one without, and WordPress's own before a plugin's
// or theme's.
func (h *Hooks) Fired(name string) (HookCall, bool) {
	best, rank := HookCall{}, 0
	for _, c := range h.Calls(name) {
		if !c.function.fires {
			continue
		}
		r := 1
		if c.doc.End > 0 {
			r += 2
		}
		if inWordPressCore(c.URI) {
			r++
		}
		if r > rank {
			best, rank = c, r
		}
	}
	return best, rank > 0
}

func inWordPressCore(uri string) bool {
	return strings.Contains(uri, "/wp-includes/") || strings.Contains(uri, "/wp-admin/") || strings.HasSuffix(uri, "/wp-settings.php")
}

// HookName is a hook some code fires: as an action, as a filter or, rarely,
// both. Deprecated is set when all that fires it does so as deprecated.
type HookName struct {
	Name           string
	Action, Filter bool
	Deprecated     bool
}

// addedTo returns the hooks a function, or a method of class, is a callback of,
// sorted. related tells whether the class that adds a method of that name and
// class are the same or one extends the other.
func (h *Hooks) addedTo(c callback, related func(adds, class string) bool) []string {
	h.mu.RLock()
	calls := slices.Clone(h.callbacks[c.key()])
	h.mu.RUnlock()
	var names []string
	for _, call := range calls {
		if c.class == "" || related(call.callback.class, c.class) {
			names = append(names, call.Name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// StartingWith returns the hooks fired whose names start with prefix, sorted.
func (h *Hooks) StartingWith(prefix string) []HookName {
	if h == nil {
		return nil
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	var names []HookName
	for name, calls := range h.byName {
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		hook := HookName{Name: name, Deprecated: true}
		for _, c := range calls {
			if !c.function.fires {
				continue
			}
			hook.Action = hook.Action || !c.function.filter
			hook.Filter = hook.Filter || c.function.filter
			hook.Deprecated = hook.Deprecated && c.function.deprecated
		}
		if hook.Action || hook.Filter {
			names = append(names, hook)
		}
	}
	slices.SortFunc(names, func(a, b HookName) int { return strings.Compare(a.Name, b.Name) })
	return names
}

// HookNameArg is the string argument at the cursor that names a hook: Name is
// what it holds, or "" when the string has variables in it, and Partial the
// part before the cursor. Filter is set for a function that works on filters.
type HookNameArg struct {
	Name    string
	Partial string
	Filter  bool
}

// NameArg recognizes the argument that names a hook in a call to one of
// WordPress's hook functions.
func (h *Hooks) NameArg(arg ast.CallArg) (HookNameArg, bool) {
	if h == nil || arg.Value != ast.ArgString || arg.InArray || arg.Function == "" {
		return HookNameArg{}, false
	}
	fn, ok := hookFunctions[token.FoldName(arg.Function)]
	if !ok || arg.Name != hookNameParam && (arg.Name != "" || arg.Index != 0) {
		return HookNameArg{}, false
	}
	out := HookNameArg{Name: arg.Text, Partial: arg.Partial, Filter: fn.filter}
	if _, dynamic := arg.Arg(arg.Index).(*ast.InterpolatedString); dynamic {
		out.Name = ""
	}
	return out, true
}

// Text returns the call as written, from the source of its file, or "" when
// source isn't the text the call was read from.
func (c HookCall) Text(source string) string {
	if !c.in(source) {
		return ""
	}
	return c.call.Text(source)
}

// Doc returns the docblock that documents the hook at the call, from the
// source of its file. It is "" when there is none, or source isn't the text
// the call was read from.
func (c HookCall) Doc(source string) string {
	if !c.in(source) {
		return ""
	}
	return c.doc.Text(source)
}

func (c HookCall) in(source string) bool {
	return int(c.call.End) <= len(source) && strings.HasPrefix(source[c.name:], c.Name)
}

func hookCallsIn(uri, source string, file *parser.FileNode) []HookCall {
	tree := file.Tree
	var calls []HookCall
	var lines ast.Lines
	documented := map[uint32]bool{} // the docblocks taken, by where they start
	ast.Walk(tree, func(n ast.Node) bool {
		call, ok := n.(*ast.Call)
		if !ok || call.Args == nil {
			return true
		}
		fn, ok := hookFunctions[token.FoldName(ast.FunctionName(source, call))]
		if !ok {
			return true
		}
		value := argument(source, call.Args.Args, 0, hookNameParam)
		name, ok := ast.StringValue(value, source)
		if !ok || name == "" {
			return true
		}
		start := value.Bounds().Start + 1
		if !strings.HasPrefix(source[start:], name) { // written with escapes
			return true
		}
		if lines == nil {
			lines = ast.NewLines(source)
		}
		line, col := lines.Position(start)
		c := HookCall{
			Name: strings.Clone(name), // not to keep the whole source
			URI:  uri,
			Range: textpos.Range{
				Start: textpos.Position{Line: line, Character: col},
				End:   textpos.Position{Line: line, Character: col + len(name)},
			},
			function: fn,
			name:     start,
			call:     call.Bounds(),
		}
		if fn.fires {
			if doc, ok := hookDoc(source, tree, c.call.Start); ok && !documented[doc.Start] {
				documented[doc.Start] = true
				c.doc = doc
			}
			c.args, c.unread = hookArguments(source, call.Args.Args, fn)
		} else if fn.adds {
			c.callback = callbackOf(source, argument(source, call.Args.Args, 1, hookCallbackParam), file, c.Range.Start)
		}
		calls = append(calls, c)
		return true
	})
	return calls
}

// argument is the value passed for the parameter at position, named name, or
// nil.
func argument(source string, args []*ast.Arg, position int, name string) ast.Expr {
	for i, arg := range args {
		if arg.Unpack {
			return nil
		}
		if arg.Name == nil && i == position || arg.Name != nil && arg.Name.Bounds().Text(source) == name {
			return arg.Value
		}
	}
	return nil
}

// hookArguments are what a call that fires a hook passes to its callbacks:
// its arguments after the hook's name, or the items of the array that holds
// them. unread is set when some can't be told.
func hookArguments(source string, args []*ast.Arg, fn hookFunction) (values []ast.Span, unread bool) {
	if !fn.array {
		for _, arg := range args[1:] {
			if arg.Unpack || arg.Name != nil {
				return values, true
			}
			values = append(values, arg.Value.Bounds())
		}
		return values, false
	}
	array, ok := argument(source, args, 1, "args").(*ast.Array)
	if !ok {
		return nil, true
	}
	for _, item := range array.Items {
		if item == nil || item.Key != nil || item.Unpack {
			return values, true
		}
		values = append(values, item.Value.Bounds())
	}
	return values, false
}

// callbackOf is the function or method a callback names: 'function',
// __NAMESPACE__ . '\function', or [$this, 'method'] and the same with
// self::class, static::class or __CLASS__. Any other callback gives the zero
// callback; a closure's parameters are typed where it's written.
func callbackOf(source string, value ast.Expr, file *parser.FileNode, at textpos.Position) callback {
	switch value := value.(type) {
	case *ast.Literal:
		name, _ := ast.StringValue(value, source)
		if strings.Contains(name, "::") {
			return callback{}
		}
		return callback{name: strings.Clone(strings.TrimPrefix(name, `\`))}
	case *ast.Binary:
		namespace, ok := value.Left.(*ast.MagicConst)
		name, isString := ast.StringValue(value.Right, source)
		if !ok || namespace.Kind != token.NamespaceConst || value.Op != token.Dot || !isString {
			return callback{}
		}
		prefix := ""
		if ns := file.NamespaceAt(at.Line, at.Character); ns != nil {
			prefix = ns.Name
		}
		return callback{name: strings.TrimPrefix(prefix+name, `\`)}
	case *ast.Array:
		if len(value.Items) != 2 || value.Items[0] == nil || value.Items[1] == nil || !ownClass(source, value.Items[0].Value) {
			return callback{}
		}
		method, _ := ast.StringValue(value.Items[1].Value, source)
		class := resolve.FindEnclosingClass(file, at)
		if method == "" || class == "" {
			return callback{}
		}
		return callback{class: strings.Clone(class), name: strings.Clone(method)}
	}
	return callback{}
}

// ownClass reports whether an expression stands for the class it's written
// in.
func ownClass(source string, e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Variable:
		return e.Text(source) == "$this"
	case *ast.MagicConst:
		return e.Kind == token.ClassConst
	case *ast.ClassConstFetch:
		class := token.FoldName(e.Class.Bounds().Text(source))
		return (class == "self" || class == "static") && token.EqualFold(e.Name.Bounds().Text(source), "class")
	}
	return false
}

// maxDocDistance is how many bytes of code there may be between a docblock
// and the call it documents.
const maxDocDistance = 1024

// hookDoc finds the docblock that documents the hook a call at offset at
// fires: the one above it, or above the statement or array item it is part
// of. One that only says where the hook is documented isn't taken.
func hookDoc(source string, tree *ast.File, at uint32) (ast.Span, bool) {
	doc, ok := ast.LastDoc(tree.Docs, at)
	if !ok || at-doc.Next > maxDocDistance || strings.Contains(doc.Doc.Text(source), "is documented in") {
		return ast.Span{}, false
	}
	var open []token.Kind
	for _, tok := range lexer.LexCode(source[doc.Next:at], tree.Version) {
		switch tok.Kind {
		case token.LeftParen, token.LeftBracket, token.LeftBrace, token.Attribute, token.CurlyOpen, token.DollarOpenCurlyBraces:
			open = append(open, tok.Kind)
		case token.RightParen, token.RightBracket, token.RightBrace:
			if len(open) == 0 {
				return ast.Span{}, false
			}
			open = open[:len(open)-1]
		case token.Comma, token.Semicolon, token.CloseTag:
			if len(open) == 0 {
				return ast.Span{}, false
			}
		}
	}
	return doc.Doc, !slices.Contains(open, token.LeftBrace)
}
