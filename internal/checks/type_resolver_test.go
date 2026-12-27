package checks

import (
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/parser/ast"
)

func typesByText(types func(expr string) string) TypeResolver {
	return func(file *parser.FileNode, e ast.Expr) resolve.ResolvedType {
		return resolve.ParseGenericType(types(e.Bounds().Text(file.Source)))
	}
}
