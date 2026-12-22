package livewire

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// phpBlock returns the `<?php … ?>` block a view starts with, with the
// view's text before it: positions in it are positions in the view.
func phpBlock(view string) (string, bool) {
	if !strings.HasPrefix(strings.TrimLeft(view, " \t\r\n"), "<?php") {
		return "", false
	}
	if k := strings.Index(view, "?>"); k >= 0 {
		return view[:k+len("?>")], true
	}
	return view, true
}

// phpSource is a PHP file, or the block a view starts with, parsed, and the
// names its code goes by. Each is looked up once per use, so they're in maps.
type phpSource struct {
	src   string
	tree  *ast.File
	lines ast.Lines

	namespace string
	// classes are the imports, by alias.
	classes map[string]string
	// anonymous are the names of the classes with none of their own, by the
	// line of their `class`, which is part of the name.
	anonymous map[int]string
}

func parsePHP(src string) *phpSource {
	file := parser.ParseFile(src, token.Latest)
	p := &phpSource{src: src, tree: file.Tree, lines: ast.NewLines(src), namespace: file.Namespace,
		classes: map[string]string{}, anonymous: map[int]string{}}
	for _, u := range file.Uses {
		if u.Kind != "function" && u.Kind != "const" {
			p.classes[token.FoldName(u.Alias)] = u.FullName
		}
	}
	for _, c := range file.AnonymousClasses {
		p.anonymous[c.StartLine] = c.FullName
	}
	return p
}

func (p *phpSource) text(n ast.Node) string { return n.Bounds().Text(p.src) }

// className resolves a class's name as the file writes it.
func (p *phpSource) className(name string) string {
	if rest, ok := strings.CutPrefix(name, `\`); ok {
		return rest
	}
	first, rest, nested := strings.Cut(name, `\`)
	if full, ok := p.classes[token.FoldName(first)]; ok {
		if nested {
			return full + `\` + rest
		}
		return full
	}
	return p.inNamespace(name)
}

func (p *phpSource) inNamespace(name string) string {
	if p.namespace == "" {
		return name
	}
	return p.namespace + `\` + name
}

// classConst returns the class `Name::class` names, or "".
func (p *phpSource) classConst(e ast.Expr) string {
	fetch, ok := e.(*ast.ClassConstFetch)
	if !ok {
		return ""
	}
	class, ok := fetch.Class.(*ast.ConstFetch)
	if !ok || class.Name == nil {
		return ""
	}
	return p.className(p.text(class.Name))
}

// declared returns the full name of a class the file declares.
func (p *phpSource) declared(name *ast.Identifier, span ast.Span) string {
	if name != nil {
		return p.inNamespace(p.text(name))
	}
	// Its attributes may come first, on lines of their own.
	line, _ := p.lines.Position(span.Start)
	for end, _ := p.lines.Position(span.End); line <= end; line++ {
		if class, ok := p.anonymous[line]; ok {
			return class
		}
	}
	return ""
}
