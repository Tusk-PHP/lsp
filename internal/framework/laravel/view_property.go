package laravel

import (
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// viewProperty is the property a Filament widget, page or other component
// names its view in, for the render() it inherits.
const viewProperty = "$view"

// ViewNameProperty returns the view that the string at offset off names as
// the default of a class's `$view` property.
func ViewNameProperty(file *parser.FileNode, off uint32) (string, bool) {
	if file == nil || file.Tree == nil {
		return "", false
	}
	name, found := "", false
	ast.Walk(file.Tree, func(n ast.Node) bool {
		if span := n.Bounds(); found || off < span.Start || off > span.End {
			return false
		}
		item, ok := n.(*ast.PropertyItem)
		if !ok || item.Var == nil || item.Default == nil || item.Var.Bounds().Text(file.Source) != viewProperty {
			return true
		}
		if span := item.Default.Bounds(); off >= span.Start {
			name, found = ast.StringValue(item.Default, file.Source)
		}
		return false
	})
	return name, found
}

// viewProperties adds the view each class names in its `$view` property.
// Whether the class is a component is checked when the view is typed, as for
// conventions; the data its render() passes isn't in the class.
func (s *viewScan) viewProperties() {
	for _, c := range s.classes {
		depth := 0
		for i := c.start + 1; i+3 < c.end; i++ {
			switch t := s.toks[i]; {
			case t.Kind == token.LeftBrace:
				depth++
			case t.Kind == token.RightBrace:
				depth--
			case depth == 0 && t.Kind == token.Variable && t.Value == viewProperty && s.toks[i+1].Kind == token.Equals:
				end := s.toks[i+3].Kind
				if view, ok := literalString(s.toks, tokenSpan{i + 2, i + 3}); ok && (end == token.Semicolon || end == token.Comma) {
					s.consume(view)
					s.addRender(viewRender{view: view, class: c.fqn, opaque: true})
				}
			}
		}
	}
}
