// Package pest knows what Pest binds `$this` to in the closures its tests are
// written in: the test case and traits a test file, or tests/Pest.php for the
// directory the file is in, gives with uses() or pest()->extend().
package pest

import (
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// Bindings indexes the uses() and pest() calls of a project's files.
type Bindings struct {
	mu    sync.RWMutex
	files map[string][]binding // by URI, what each file binds
	// targeted holds the URIs of the files with a binding for other files:
	// tests/Pest.php, and rarely anything else.
	targeted []string
}

// binding is the classes and traits one uses() or pest() call gives.
type binding struct {
	classes []string // fully qualified
	// targets are the files and directories it is for, as absolute glob
	// patterns with forward slashes, or nil for the file it is written in.
	targets []string
}

// NewBindings returns an empty index.
func NewBindings() *Bindings {
	return &Bindings{files: map[string][]binding{}}
}

// IndexFile reads what a file binds, replacing what was read from it before;
// an empty source removes it. file is source parsed, or nil to have it parsed
// when it may bind something. It reports whether what the file binds, now or
// before, may change an answer.
func (b *Bindings) IndexFile(uri, source string, file *parser.FileNode) bool {
	if b == nil {
		return false
	}
	var found []binding
	if strings.Contains(source, "uses(") || strings.Contains(source, "pest(") {
		if file == nil {
			file = parser.ParseFile(source, token.Latest)
		}
		if dir, name, ok := place(uri); ok && file != nil && file.Tree != nil {
			found = read(source, file, dir, name)
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	_, had := b.files[uri]
	b.targeted = slices.DeleteFunc(b.targeted, func(u string) bool { return u == uri })
	if len(found) == 0 {
		delete(b.files, uri)
		return had
	}
	b.files[uri] = found
	if slices.ContainsFunc(found, func(f binding) bool { return f.targets != nil }) {
		b.targeted = append(b.targeted, uri)
		slices.Sort(b.targeted) // the same answer whatever order files are read in
	}
	return true
}

// For returns the classes and traits bound to the tests of the file at uri,
// fully qualified: its own first, then those of the directories it is in. Pest
// adds them all up.
func (b *Bindings) For(uri string) []string {
	if b == nil {
		return nil
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	var classes []string
	add := func(more []string) {
		for _, class := range more {
			if !slices.ContainsFunc(classes, func(c string) bool { return token.EqualFold(c, class) }) {
				classes = append(classes, class)
			}
		}
	}
	for _, f := range b.files[uri] {
		if f.targets == nil {
			add(f.classes)
		}
	}
	if len(b.targeted) == 0 {
		return classes
	}
	dir, name, ok := place(uri)
	if !ok {
		return classes
	}
	file := path.Join(dir, name)
	for _, from := range b.targeted {
		for _, f := range b.files[from] {
			if slices.ContainsFunc(f.targets, func(target string) bool { return covers(target, file) }) {
				add(f.classes)
			}
		}
	}
	return classes
}

// place splits the path of the file at uri, with forward slashes.
func place(uri string) (dir, name string, ok bool) {
	p, err := symbols.URIToPath(uri)
	if err != nil {
		return "", "", false
	}
	p = filepath.ToSlash(p)
	return path.Dir(p), path.Base(p), true
}

// covers reports whether target, a glob pattern, matches file or a directory
// it is in. As in PHP's glob(), `*` doesn't match a slash.
func covers(target, file string) bool {
	depth := strings.Count(target, "/")
	end := 0
	for ; depth >= 0; depth-- {
		next := strings.IndexByte(file[end:], '/')
		if next < 0 {
			if depth > 0 {
				return false
			}
			end = len(file) + 1
			break
		}
		end += next + 1
	}
	matched, err := path.Match(target, file[:end-1])
	return err == nil && matched
}

// configFile is the file Pest reads a test directory's configuration from.
const configFile = "Pest.php"

func read(source string, file *parser.FileNode, dir, name string) []binding {
	var found []binding
	ast.Walk(file.Tree, func(n ast.Node) bool {
		stmt, ok := n.(*ast.ExprStmt)
		if !ok {
			return true
		}
		c, ok := configurationOf(source, file, stmt.Expr)
		if !ok || len(c.classes) == 0 {
			return true
		}
		switch {
		case c.in != nil:
			targets := make([]string, 0, len(c.in))
			for _, arg := range c.in {
				if target, ok := targetPath(source, arg.Value, dir); ok {
					targets = append(targets, target)
				}
			}
			found = append(found, binding{classes: c.classes, targets: targets})
		case name != configFile:
			found = append(found, binding{classes: c.classes})
		case c.pest:
			// Without in(), pest() in Pest.php is for its whole directory. A
			// uses() there is for Pest.php alone, which has no tests.
			found = append(found, binding{classes: c.classes, targets: []string{dir}})
		}
		return true
	})
	return found
}

// configuration is a chain of calls on uses() or pest().
type configuration struct {
	pest    bool
	classes []string
	in      []*ast.Arg // the last in()'s arguments, nil without one
}

// configurationOf reads e as such a chain; ok is false when it isn't one.
func configurationOf(source string, file *parser.FileNode, e ast.Expr) (c configuration, ok bool) {
	var calls []*ast.MethodCall
	for {
		call, isCall := e.(*ast.MethodCall)
		if !isCall {
			break
		}
		calls = append(calls, call)
		e = call.Object
	}
	root, isCall := e.(*ast.Call)
	if !isCall {
		return configuration{}, false
	}
	switch functionName(source, root) {
	case "uses":
		c.classes = classNames(source, file, root.Args)
	case "pest":
		c.pest = true
	default:
		return configuration{}, false
	}
	for _, call := range slices.Backward(calls) {
		switch token.FoldName(call.Name.Bounds().Text(source)) {
		case "extend", "extends", "use", "uses":
			c.classes = append(c.classes, classNames(source, file, call.Args)...)
		case "in":
			c.in = append([]*ast.Arg{}, call.Args.Args...)
		}
	}
	return c, true
}

// functionName is the name of the function call calls, in lower case, or "".
func functionName(source string, call *ast.Call) string {
	name, ok := call.Callee.(*ast.ConstFetch)
	if !ok {
		return ""
	}
	return token.FoldName(strings.TrimPrefix(name.Bounds().Text(source), `\`))
}

// classNames are the classes args name, as Foo::class or as a string.
func classNames(source string, file *parser.FileNode, args *ast.ArgList) []string {
	var names []string
	for _, arg := range args.Args {
		if name, ok := ast.StringValue(arg.Value, source); ok {
			names = append(names, strings.TrimPrefix(name, `\`))
			continue
		}
		fetch, ok := arg.Value.(*ast.ClassConstFetch)
		if !ok || !token.EqualFold(fetch.Name.Bounds().Text(source), "class") {
			continue
		}
		class, ok := fetch.Class.(*ast.ConstFetch)
		if !ok {
			continue
		}
		span := class.Bounds()
		line, col := ast.NewLines(source).Position(span.Start)
		names = append(names, file.NamespaceAt(line, col).ResolveClassName(span.Text(source)))
	}
	return names
}

// targetPath is the path an argument of in() gives: a string, relative to dir,
// or __DIR__, which is dir, with a string after it.
func targetPath(source string, e ast.Expr, dir string) (string, bool) {
	switch e := e.(type) {
	case *ast.MagicConst:
		return dir, e.Kind == token.DirConst
	case *ast.Binary:
		if e.Op != token.Dot {
			return "", false
		}
		base, ok := targetPath(source, e.Left, dir)
		rest, isString := ast.StringValue(e.Right, source)
		return path.Clean(base + filepath.ToSlash(rest)), ok && isString
	}
	target, ok := ast.StringValue(e, source)
	if !ok {
		return "", false
	}
	target = strings.ReplaceAll(target, `\`, "/")
	if path.IsAbs(target) || filepath.VolumeName(filepath.FromSlash(target)) != "" {
		return path.Clean(target), true
	}
	return path.Join(dir, target), true
}
