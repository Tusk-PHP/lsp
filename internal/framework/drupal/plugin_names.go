package drupal

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// elementTypeKey is the render array key that names an element plugin.
const elementTypeKey = "#type"

// PluginName is a string that names a plugin: ID is what it holds, Partial
// the part of it before the cursor, and Type the type of plugin it names,
// the zero value when that isn't known.
type PluginName struct {
	Type    PluginType
	ID      string
	Partial string
}

// NameAt recognizes the string at offset off of file that names a plugin:
//
//   - the id passed to a plugin manager's createInstance(), getDefinition()
//     or hasDefinition();
//   - the entity type id passed to an entity type manager's getStorage(),
//     getListBuilder() and the like, or its getDefinition();
//   - the '#type' of a render array, '#type' => '…' or
//     $element['#type'] = '…', which names an element plugin.
//
// serviceArgument tells the first argument of the service an expression
// fetches from the container (see ManagedType). A receiver that isn't known
// to be a plugin manager, or whose plugins aren't classes, isn't one.
func (p *Plugins) NameAt(r *resolve.Resolver, index *symbols.Index, file *parser.FileNode, off uint32, serviceArgument func(src string, e ast.Expr) string) (PluginName, bool) {
	if p == nil {
		return PluginName{}, false
	}
	if id, partial, ok := elementTypeAt(file.Tree, file.Source, off); ok {
		return PluginName{Type: ElementPlugins, ID: id, Partial: partial}, true
	}
	arg, ok := ast.CallArgAt(file.Tree, file.Source, off)
	namesPlugin, namesEntityType := isIDArg(arg, "plugin_id", pluginMethods), isIDArg(arg, "entity_type_id", entityTypeMethods)
	if !ok || !namesPlugin && !namesEntityType {
		return PluginName{}, false
	}
	manager := resolve.PlainTypeName(r.NodeType(file, arg.Receiver))
	if namesEntityType && isAny(index, manager, EntityTypeManagerInterface) {
		return PluginName{Type: EntityTypes, ID: arg.Text, Partial: arg.Partial}, true
	}
	if !namesPlugin || !isAny(index, manager, pluginManagerFQN) {
		return PluginName{}, false
	}
	typ, ok := p.ManagedType(index, manager, serviceArgument(file.Source, arg.Receiver))
	return PluginName{Type: typ, ID: arg.Text, Partial: arg.Partial}, ok
}

// pluginMethods are a plugin manager's methods that take a plugin's id
// first, and entityTypeMethods an entity type manager's that take an entity
// type's, lower-cased.
var (
	pluginMethods     = []string{"createinstance", "getdefinition", "hasdefinition"}
	entityTypeMethods = []string{"getdefinition", "hasdefinition", "getstorage", "getlistbuilder", "getviewbuilder", "getaccesscontrolhandler", "getformobject", "gethandler", "hashandler", "getrouteproviders"}
)

// isIDArg reports whether arg is a string passed first, or as param, to one
// of methods.
func isIDArg(arg ast.CallArg, param string, methods []string) bool {
	if arg.Value != ast.ArgString || arg.InArray || arg.Receiver == nil || arg.Static {
		return false
	}
	return slices.Contains(methods, strings.ToLower(arg.Method)) && (arg.Name == param || arg.Name == "" && arg.Index == 0)
}

// isAny reports whether one of types, separated by |, is fqn or a subtype.
func isAny(index *symbols.Index, types, fqn string) bool {
	for part := range strings.SplitSeq(types, "|") {
		if part != "" && index.IsSubtypeOf(strings.TrimPrefix(part, `\`), fqn) {
			return true
		}
	}
	return false
}

// elementTypeAt reads the string at off when it's a render array's '#type':
// the value of that key in an array literal, or what is assigned to it. A
// value chosen with ?: is either of its strings.
func elementTypeAt(tree *ast.File, src string, off uint32) (id, partial string, ok bool) {
	var value ast.Expr
	var walk func(n ast.Node)
	walk = func(n ast.Node) {
		if span := n.Bounds(); off < span.Start || off > span.End {
			return
		}
		switch n := n.(type) {
		case *ast.ArrayItem:
			value = nil
			if key, ok := ast.StringValue(n.Key, src); ok && key == elementTypeKey {
				value = n.Value
			}
		case *ast.Assign:
			if fetch, ok := n.Target.(*ast.ArrayDimFetch); ok && n.Op == token.Equals {
				if key, ok := ast.StringValue(fetch.Dim, src); ok && key == elementTypeKey {
					value = n.Value
				}
			}
		}
		ast.Children(n, walk)
	}
	walk(tree)
	if ternary, ok := value.(*ast.Ternary); ok {
		value = ternary.Else
		if ternary.Then != nil && off <= ternary.Then.Bounds().End {
			value = ternary.Then
		}
	}
	return stringAt(value, src, off)
}

// stringAt reads the string e is when off is in it, one not closed yet
// included, and the part of it before off.
func stringAt(e ast.Expr, src string, off uint32) (text, partial string, ok bool) {
	literal, isLiteral := e.(*ast.Literal)
	if !isLiteral || off <= literal.Start || off > literal.End {
		return "", "", false
	}
	end := literal.End
	switch literal.Kind {
	case token.ConstantString:
		if end--; off > end {
			return "", "", false
		}
	case token.EncapsedAndWhitespace: // not closed yet
	default:
		return "", "", false
	}
	return src[literal.Start+1 : end], src[literal.Start+1 : off], true
}
