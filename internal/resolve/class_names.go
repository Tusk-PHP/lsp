package resolve

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

// ResolveClassName resolves a short or partially-qualified class name to a FQN
// using use statements and the file's namespace.
func (r *Resolver) ResolveClassName(name string, file *parser.FileNode) string {
	if name == "" {
		return ""
	}
	if file == nil {
		return name
	}
	if strings.ContainsAny(name, "|&(<{") {
		return r.written(name).Expr().CompactWithNames(func(part string) string {
			return r.resolveOneClassName(part, file)
		})
	}
	return r.resolveOneClassName(name, file)
}

func (r *Resolver) resolveOneClassName(name string, file *parser.FileNode) string {
	if strings.HasPrefix(name, "\\") {
		return r.declaredClassName(strings.TrimPrefix(name, "\\"))
	}
	if strings.HasPrefix(name, "?") {
		name = name[1:]
	}
	parts := strings.SplitN(name, "\\", 2)
	for _, u := range file.Uses {
		if token.EqualFold(u.Alias, parts[0]) {
			if len(parts) > 1 {
				return r.declaredClassName(u.FullName + "\\" + parts[1])
			}
			return r.declaredClassName(u.FullName)
		}
	}
	if file.Namespace != "" {
		if sym := r.classLike(file.Namespace + "\\" + name); sym != nil {
			return sym.FQN
		}
	}
	return r.declaredClassName(name)
}

func (r *Resolver) declaredClassName(fqn string) string {
	if sym := r.classLike(fqn); sym != nil {
		return sym.FQN
	}
	return fqn
}

func (r *Resolver) classLike(fqn string) *symbols.Symbol {
	if r.Index == nil {
		return nil
	}
	return r.Index.LookupFold(fqn, (*symbols.Symbol).IsClassLike)
}

// ClassKeywordFQN resolves self, static and parent (any letter case) to the
// class they stand for at pos. ok is false when name isn't one of them; fqn is
// empty when there is no enclosing class or, for parent, no parent class.
func (r *Resolver) ClassKeywordFQN(name string, pos textpos.Position, file *parser.FileNode) (fqn string, ok bool) {
	switch token.FoldName(strings.TrimSpace(name)) {
	case "self", "static":
		return FindEnclosingClass(file, pos), true
	case "parent":
		if enclosing := FindEnclosingClass(file, pos); enclosing != "" && r.Index != nil {
			if chain := r.Index.GetInheritanceChain(enclosing); len(chain) > 0 {
				return chain[0], true
			}
		}
		return "", true
	}
	return "", false
}

// BuildFQN combines a namespace and name into a fully qualified name.
func BuildFQN(namespace, name string) string {
	if namespace == "" {
		return name
	}
	return namespace + "\\" + name
}
