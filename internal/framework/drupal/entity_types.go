package drupal

import (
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

// entityHandlers are the handler classes an entity type declares, by the
// keys that lead to each, such as "storage" or "form.default"; "" for one that
// can't be read.
type entityHandlers struct {
	// class is the symbol they were read for: once the class is indexed
	// again it is another one, and they are read again.
	class  *symbols.Symbol
	byKeys map[string]string
	// unreadable is set when the handlers aren't an array literal, so a
	// missing one may still be declared.
	unreadable bool
}

// EntityType returns the class of the entity type id, and the handler class
// it declares under the keys of path, such as form, default; "" when it
// declares none that can be read.
func (p *Plugins) EntityType(index *symbols.Index, id string, path ...string) (class, handler string, ok bool) {
	plugin, ok := p.Find(index, EntityTypes, id)
	if !ok {
		return "", "", false
	}
	return plugin.Class, p.handlersOf(index, plugin).byKeys[strings.Join(path, ".")], true
}

// handlersOf returns an entity type's handlers, read from its class's file
// once until the class is indexed again.
func (p *Plugins) handlersOf(index *symbols.Index, plugin Plugin) entityHandlers {
	class := index.Lookup(plugin.Class)
	if class == nil {
		return entityHandlers{unreadable: true}
	}
	key := token.FoldName(plugin.Class)
	p.mu.RLock()
	handlers, ok := p.handlers[key]
	p.mu.RUnlock()
	if ok && handlers.class == class {
		return handlers
	}
	handlers = readHandlers(index, plugin, class)
	p.mu.Lock()
	p.handlers[key] = handlers
	p.mu.Unlock()
	return handlers
}

func readHandlers(index *symbols.Index, plugin Plugin, class *symbols.Symbol) entityHandlers {
	out := entityHandlers{class: class, byKeys: make(map[string]string)}
	if plugin.attribute == "" {
		readAnnotations(class.DocComment, func(_ string, at []string, value string) {
			if len(at) > 1 && at[0] == "handlers" {
				out.byKeys[strings.Join(at[1:], ".")] = strings.TrimPrefix(value, `\`)
			}
		})
		return out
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
						array, isArray := arg.Value.(*ast.Array)
						if out.unreadable = !isArray; isArray {
							r.addHandlers(array, "", out.byKeys)
						}
					}
				}
			}
		}
		return false
	})
	return out
}

// addHandlers adds the classes an array literal and those nested in it name
// to byKeys, below prefix.
func (r constructorReader) addHandlers(array *ast.Array, prefix string, byKeys map[string]string) {
	for _, item := range array.Items {
		if item == nil {
			continue
		}
		key, ok := ast.StringValue(item.Key, r.src)
		if !ok {
			continue
		}
		if nested, isArray := item.Value.(*ast.Array); isArray {
			r.addHandlers(nested, prefix+key+".", byKeys)
		} else {
			byKeys[prefix+key] = r.className(item.Value)
		}
	}
}
