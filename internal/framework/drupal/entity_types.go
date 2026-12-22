package drupal

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// entityRoutePrefix starts the names of entity types' routes.
const entityRoutePrefix = "entity."

// EntityTypes are the entity types, plugins themselves.
var EntityTypes = PluginType{
	Dir:        "Entity",
	Attribute:  `Drupal\Core\Entity\Attribute\EntityType`,
	Annotation: `Drupal\Core\Entity\Annotation\EntityType`,
}

// linkRouteName is the last part of the route's name for an entity type's
// link, as EntityBase::toUrl() makes it.
var linkRouteName = strings.NewReplacer("-", "_", "drupal:", "").Replace

// linksIn reads the links an entity type's attribute is given.
func linksIn(attr *symbols.Attribute) []string {
	value, ok := attr.Args.Get("links", -1)
	if !ok {
		return nil
	}
	src := "<?php " + value + ";"
	var array *ast.Array
	ast.Walk(parser.ParseTree(src, token.PHP80), func(n ast.Node) bool {
		if array == nil {
			array, _ = n.(*ast.Array)
		}
		return array == nil
	})
	if array == nil {
		return nil
	}
	var links []string
	for _, item := range array.Items {
		if item == nil {
			continue
		}
		if link, ok := ast.StringValue(item.Key, src); ok {
			links = append(links, linkRouteName(link))
		}
	}
	return links
}

// EntityType returns the class of the entity type id, and the handler class
// it declares under the keys of path, such as form, default; "" when it
// declares none that can be read. It reads the class's file.
func (p *Plugins) EntityType(index *symbols.Index, id string, path ...string) (class, handler string, ok bool) {
	plugin, ok := p.Find(index, EntityTypes, id)
	if !ok {
		return "", "", false
	}
	if plugin.attribute == "" {
		keys := append([]string{"handlers"}, path...)
		if sym := index.Lookup(plugin.Class); sym != nil {
			readAnnotations(sym.DocComment, func(_ string, at []string, value string) {
				if slices.Equal(at, keys) {
					handler = strings.TrimPrefix(value, `\`)
				}
			})
		}
		return plugin.Class, handler, true
	}
	src, tree, file := parsedFile(index, plugin.URI)
	r := constructorReader{src: src, file: file}
	ast.Walk(tree, func(n ast.Node) bool {
		decl, isClass := n.(*ast.ClassDecl)
		if !isClass || decl.Name == nil || !token.EqualFold(decl.Name.Text(src), ast.LastSegment(plugin.Class)) {
			return !isClass
		}
		for _, group := range decl.Attrs {
			for _, attr := range group.Attrs {
				if attr.Args == nil {
					continue
				}
				for _, arg := range attr.Args.Args {
					if arg.Name != nil && arg.Name.Bounds().Text(src) == "handlers" {
						handler = r.className(valueUnder(arg.Value, src, path))
					}
				}
			}
		}
		return false
	})
	return plugin.Class, handler, true
}

// valueUnder follows keys into nested array literals; nil when one is
// missing.
func valueUnder(e ast.Expr, src string, keys []string) ast.Expr {
	for _, key := range keys {
		array, ok := e.(*ast.Array)
		if !ok {
			return nil
		}
		e = nil
		for _, item := range array.Items {
			if item == nil {
				continue
			}
			if name, ok := ast.StringValue(item.Key, src); ok && name == key {
				e = item.Value
			}
		}
	}
	return e
}
