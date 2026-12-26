package resolve

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// variableTypeNames writes a variable's type as the names of its parts,
// without type arguments, for tests that only care about those.
func variableTypeNames(r *Resolver, varName string, lines []string, pos textpos.Position, file *parser.FileNode) string {
	rt := r.ResolveVariableTypeTyped(varName, lines, pos, file)
	var names []string
	for _, part := range rt.Parts() {
		if !slices.Contains(names, part.FQN) {
			names = append(names, part.FQN)
		}
	}
	if len(rt.Union) > 0 && rt.Nullable {
		names = append(names, "null")
	}
	return strings.Join(names, "|")
}
