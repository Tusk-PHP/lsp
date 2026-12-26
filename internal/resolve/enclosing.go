package resolve

import (
	"sort"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// classLike is the part of a class, trait, interface or enum that positions are
// matched against.
type classLike struct {
	fqn       string
	startLine int
	methods   []parser.MethodNode
}

// classLikes returns the file's class-likes, latest declared first.
func classLikes(file *parser.FileNode) []classLike {
	fqn := func(fullName, name string) string {
		if fullName != "" {
			return fullName
		}
		return BuildFQN(file.Namespace, name)
	}
	var all []classLike
	for _, c := range file.Classes {
		all = append(all, classLike{fqn(c.FullName, c.Name), c.StartLine, c.Methods})
	}
	for _, c := range file.Traits {
		all = append(all, classLike{fqn(c.FullName, c.Name), c.StartLine, c.Methods})
	}
	for _, c := range file.Interfaces {
		all = append(all, classLike{fqn(c.FullName, c.Name), c.StartLine, c.Methods})
	}
	for _, c := range file.Enums {
		all = append(all, classLike{fqn(c.FullName, c.Name), c.StartLine, c.Methods})
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].startLine > all[j].startLine })
	return all
}

// FindEnclosingClass returns the FQN of the class, trait, interface or enum that
// contains the given position.
func FindEnclosingClass(file *parser.FileNode, pos textpos.Position) string {
	if file == nil {
		return ""
	}
	if anon := file.AnonymousClassAt(pos.Line, pos.Character); anon != nil {
		return anon.FullName
	}
	for _, c := range classLikes(file) {
		if pos.Line >= c.startLine {
			return c.fqn
		}
	}
	return ""
}

// FindEnclosingMethod returns the method node that contains the given position.
func FindEnclosingMethod(file *parser.FileNode, pos textpos.Position) *parser.MethodNode {
	if file == nil {
		return nil
	}
	if anon := file.AnonymousClassAt(pos.Line, pos.Character); anon != nil {
		var best *parser.MethodNode
		for mi := range anon.Methods {
			m := &anon.Methods[mi]
			if pos.Line >= m.StartLine && (best == nil || m.StartLine > best.StartLine) {
				best = m
			}
		}
		return best
	}
	for _, c := range classLikes(file) {
		if pos.Line < c.startLine {
			continue
		}
		var best *parser.MethodNode
		for mi := range c.methods {
			m := &c.methods[mi]
			if pos.Line >= m.StartLine {
				if best == nil || m.StartLine > best.StartLine {
					best = m
				}
			}
		}
		if best != nil {
			return best
		}
	}
	return nil
}
