package drupal

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// RouteName is a string that names a route: Text is what it holds, Partial
// the part of it before the cursor.
type RouteName struct {
	Text    string
	Partial string
}

// routeNameParameter is a parameter that takes a route's name: of a method
// of class or anything below it, or of its constructor.
type routeNameParameter struct {
	class  string
	method string
	index  int
	name   string
}

var routeNameParameters = []routeNameParameter{
	{`Drupal\Core\Url`, "fromRoute", 0, "route_name"},
	{`Drupal\Core\Url`, "__construct", 0, "route_name"},
	{`Drupal\Core\Link`, "createFromRoute", 1, "route_name"},
	{`Drupal\Core\Controller\ControllerBase`, "redirect", 0, "route_name"},
	{`Drupal\Core\Form\FormBase`, "redirect", 0, "route_name"},
	{`Drupal\Core\Entity\Controller\EntityController`, "redirect", 0, "route_name"},
	{`Drupal\Core\Form\FormStateInterface`, "setRedirect", 0, "route_name"},
	{`Drupal\Core\Routing\UrlGeneratorInterface`, "generateFromRoute", 0, "name"},
	{`Drupal\Core\Routing\UrlGeneratorInterface`, "getPathFromRoute", 0, "name"},
	{`Symfony\Component\Routing\Generator\UrlGeneratorInterface`, "generate", 0, "name"},
	{`Drupal\Core\Routing\RouteProviderInterface`, "getRouteByName", 0, "name"},
	{`Drupal\Core\Access\AccessManagerInterface`, "checkNamedRoute", 0, "route_name"},
	{`Symfony\Component\Routing\RouteCollection`, "get", 0, "name"},
}

// NameAt recognizes the string at offset off of file that names a route:
//
//   - passed to a method that takes one, such as Url::fromRoute() or
//     $form_state->setRedirect();
//   - compared, with ==, in_array(), switch or match, to what
//     getRouteName() returns or to a $route_name variable, the name Drupal's
//     own code and hook_help() give it.
func (rs *Routes) NameAt(r *resolve.Resolver, index *symbols.Index, file *parser.FileNode, off uint32) (RouteName, bool) {
	if rs == nil {
		return RouteName{}, false
	}
	if arg, ok := ast.CallArgAt(file.Tree, file.Source, off); ok && arg.Value == ast.ArgString && !arg.InArray && takesRouteName(r, index, file, arg) {
		return RouteName{Text: arg.Text, Partial: arg.Partial}, true
	}
	return comparedRouteName(file.Tree, file.Source, off)
}

func takesRouteName(r *resolve.Resolver, index *symbols.Index, file *parser.FileNode, arg ast.CallArg) bool {
	method := arg.Method
	if arg.New {
		method = "__construct"
	}
	types, typed := "", false
	for _, p := range routeNameParameters {
		if !token.EqualFold(p.method, method) || arg.Name != p.name && (arg.Name != "" || arg.Index != p.index) {
			continue
		}
		if !typed {
			types, typed = calledTypes(r, file, arg), true
		}
		for part := range strings.SplitSeq(types, "|") {
			if part != "" && index.IsSubtypeOf(strings.TrimPrefix(part, `\`), p.class) {
				return true
			}
		}
	}
	return false
}

// calledTypes is the class a static call or new names, or the type of the
// object a method is called on.
func calledTypes(r *resolve.Resolver, file *parser.FileNode, arg ast.CallArg) string {
	switch call := arg.Call.(type) {
	case *ast.StaticCall:
		return r.ResolveClassName(call.Class.Bounds().Text(file.Source), file)
	case *ast.New:
		if arg.Class == "" {
			return ""
		}
		return r.ResolveClassName(call.Class.Bounds().Text(file.Source), file)
	}
	return resolve.PlainTypeName(r.NodeType(file, arg.Receiver))
}

// comparedRouteName reads the string at off when it's compared to the name
// of a route.
func comparedRouteName(tree *ast.File, src string, off uint32) (name RouteName, ok bool) {
	try := func(e ast.Expr) {
		if text, partial, isString := stringAt(e, src, off); isString {
			name, ok = RouteName{Text: text, Partial: partial}, true
		}
	}
	var walk func(n ast.Node)
	walk = func(n ast.Node) {
		if span := n.Bounds(); off < span.Start || off > span.End {
			return
		}
		switch n := n.(type) {
		case *ast.Binary:
			switch n.Op {
			case token.IsEqual, token.IsNotEqual, token.IsIdentical, token.IsNotIdentical:
				if isRouteNameExpr(n.Left, src) {
					try(n.Right)
				} else if isRouteNameExpr(n.Right, src) {
					try(n.Left)
				}
			}
		case *ast.Switch:
			if isRouteNameExpr(n.Subject, src) {
				for _, c := range n.Cases {
					try(c.Cond)
				}
			}
		case *ast.Match:
			if isRouteNameExpr(n.Subject, src) {
				for _, arm := range n.Arms {
					for _, cond := range arm.Conds {
						try(cond)
					}
				}
			}
		case *ast.Call:
			if n.Args != nil && len(n.Args.Args) > 1 && token.EqualFold(ast.FunctionName(src, n), "in_array") && isRouteNameExpr(n.Args.Args[0].Value, src) {
				if names, isArray := n.Args.Args[1].Value.(*ast.Array); isArray {
					for _, item := range names.Items {
						if item != nil {
							try(item.Value)
						}
					}
				}
			}
		}
		ast.Children(n, walk)
	}
	walk(tree)
	return name, ok
}

// isRouteNameExpr reports whether e holds the current route's name: a
// getRouteName() call or a $route_name variable, cast or with a default.
func isRouteNameExpr(e ast.Expr, src string) bool {
	switch n := e.(type) {
	case *ast.MethodCall:
		return token.EqualFold(ast.MethodName(src, n), "getRouteName")
	case *ast.Variable:
		name := n.Text(src)
		return name == "$route_name" || name == "$routeName"
	case *ast.Cast:
		return isRouteNameExpr(n.Operand, src)
	case *ast.Binary:
		return n.Op == token.Coalesce && isRouteNameExpr(n.Left, src)
	}
	return false
}
