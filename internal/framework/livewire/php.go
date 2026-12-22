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
	uses  []parser.UseNode

	namespace string
	// classes and functions are the imports, by alias; a class's is folded.
	classes, functions map[string]string
	// anonymous are the names of the classes with none of their own, by the
	// line of their `class`, which is part of the name.
	anonymous map[int]string
}

func parsePHP(src string) *phpSource { return phpSourceOf(src, parser.ParseFile(src, token.Latest)) }

func phpSourceOf(src string, file *parser.FileNode) *phpSource {
	p := &phpSource{src: src, tree: file.Tree, lines: ast.NewLines(src), uses: file.Uses, namespace: file.Namespace,
		classes: map[string]string{}, functions: map[string]string{}, anonymous: map[int]string{}}
	for _, u := range file.Uses {
		switch u.Kind {
		case "function":
			p.functions[token.FoldName(u.Alias)] = u.FullName
		case "const":
		default:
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

// voltFunction returns the name of the function of Volt's a call calls.
func (p *phpSource) voltFunction(call *ast.Call) (string, bool) {
	name := ast.FunctionName(p.src, call)
	if full, ok := p.functions[token.FoldName(name)]; ok {
		name = full
	}
	return strings.CutPrefix(name, voltNamespace+`\`)
}
