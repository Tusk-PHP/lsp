package composer

import (
	"path/filepath"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
)

// ClassName is the class PSR-4 expects in the file at path, or "" when e isn't
// a namespace's folder with path in it or path can't be a class's.
func (e AutoloadEntry) ClassName(path string) string {
	rel, inside := strings.CutPrefix(path, e.Path+string(filepath.Separator))
	name, isPHP := strings.CutSuffix(rel, ".php")
	if e.Namespace == "" || e.IsFile || !inside || !isPHP {
		return ""
	}
	for part := range strings.SplitSeq(name, string(filepath.Separator)) {
		if !parser.IsIdentifier(part) {
			return ""
		}
	}
	return e.Namespace + `\` + strings.ReplaceAll(name, string(filepath.Separator), `\`)
}
