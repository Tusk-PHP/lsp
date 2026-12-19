package laravel

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// filamentField is the base class of the form fields, whose make() name is
// a state path $get() and $set() can read: TextInput, Select, Repeater and
// the rest, but not layout components like Section, whose make() takes a
// heading.
const filamentField = `Filament\Forms\Components\Field`

// FilamentFieldArg reports whether arg is the path given to a Filament Get
// or Set utility: `$get('hours')` or `$set('total', …)`.
func FilamentFieldArg(r *resolve.Resolver, file *parser.FileNode, arg ast.CallArg) bool {
	call, ok := arg.Call.(*ast.Call)
	if !ok || arg.Index != 0 || arg.Name != "" && arg.Name != "path" || arg.Value != ast.ArgString {
		return false
	}
	if _, ok := call.Callee.(*ast.Variable); !ok {
		return false
	}
	class := r.NodeType(file, call.Callee).FQN
	return isAny(class, filamentGet) || isAny(class, filamentSet)
}

// SplitFilamentPath splits a path given to $get() or $set() into its leading
// ../ (and ./) steps out of a repeater or builder, and the field name after
// them.
func SplitFilamentPath(path string) (up, name string) {
	n := 0
	for {
		switch {
		case strings.HasPrefix(path[n:], "../"):
			n += 3
		case strings.HasPrefix(path[n:], "./"):
			n += 2
		default:
			return path[:n], path[n:]
		}
	}
}

// FilamentField is a form field made in a file: its name, and where the
// name is written.
type FilamentField struct {
	Name, Class string
	At          ast.Span
}

// FilamentFields lists the form fields made with Field::make('name') in
// tree, the syntax tree of file, in the order they're written. A field's
// schema is usually the file it's written in (a resource, or Filament 4's
// separate form class), so these are the names $get() and $set() can
// reach from it.
func FilamentFields(r *resolve.Resolver, idx *symbols.Index, file *parser.FileNode, tree *ast.File) []FilamentField {
	var fields []FilamentField
	fieldClass := map[string]bool{}
	ast.Walk(tree, func(n ast.Node) bool {
		call, ok := n.(*ast.StaticCall)
		if !ok || call.Args == nil || len(call.Args.Args) == 0 || !token.EqualFold(ast.MethodName(file.Source, call), "make") {
			return true
		}
		first := call.Args.Args[0]
		if first.Name != nil && first.Name.Text(file.Source) != "name" {
			return true
		}
		name, ok := ast.StringValue(first.Value, file.Source)
		if !ok || name == "" {
			return true
		}
		short, ok := call.Class.(*ast.ConstFetch)
		if !ok {
			return true
		}
		class := r.ResolveClassName(short.Name.Text(file.Source), file)
		isField, seen := fieldClass[class]
		if !seen {
			isField = idx.IsSubtypeOf(class, filamentField)
			fieldClass[class] = isField
		}
		if isField {
			fields = append(fields, FilamentField{Name: name, Class: class, At: first.Value.Bounds()})
		}
		return true
	})
	return fields
}

func isAny(class string, classes []string) bool {
	for _, c := range classes {
		if token.EqualFold(class, c) {
			return true
		}
	}
	return false
}
