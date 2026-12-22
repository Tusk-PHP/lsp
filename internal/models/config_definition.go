package models

import (
	"path/filepath"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
)

// ConfigDefinition is where a configuration file declares a key: the key's
// text, or the start of the file when the key names the file itself.
type ConfigDefinition struct {
	URI   string
	Range textpos.Range
}

// ConfigDefinition returns where key, such as services.mailgun.domain, is
// declared: in the app's config file or, as a package's mergeConfigFrom()
// adds what that file leaves out, in the package's. For a key below a value
// the file computes, it is the key that holds the value.
func (r *FrameworkArrayResolver) ConfigDefinition(key string) (ConfigDefinition, bool) {
	name, rest, nested := strings.Cut(key, ".")
	if name == "" {
		return ConfigDefinition{}, false
	}
	var path []string
	if nested {
		path = strings.Split(rest, ".")
	}
	if def, ok := r.configKeyIn(filepath.Join(r.rootPath, "config", name+".php"), path); ok {
		return def, true
	}
	vendor, ok := r.vendorConfigs()[name]
	if !ok {
		return ConfigDefinition{}, false
	}
	return r.configKeyIn(vendor, path)
}

func (r *FrameworkArrayResolver) configKeyIn(file string, path []string) (ConfigDefinition, bool) {
	source, err := textpos.ReadText(file)
	if err != nil {
		return ConfigDefinition{}, false
	}
	def := ConfigDefinition{URI: symbols.PathToURI(file)}
	if len(path) == 0 {
		return def, true
	}
	value := returnedValue(parser.ParseTreeIn(source, r.index.GrammarOf(def.URI)))
	var at *ast.Literal
	for _, key := range path {
		array, ok := value.(*ast.Array)
		if !ok {
			break
		}
		if at, value = arrayEntry(array, key, source); at == nil {
			return ConfigDefinition{}, false
		}
	}
	if at != nil {
		lines := ast.NewLines(source)
		def.Range.Start.Line, def.Range.Start.Character = lines.Position(at.Start + 1)
		def.Range.End.Line, def.Range.End.Character = lines.Position(at.End - 1)
	}
	return def, true
}

func returnedValue(file *ast.File) ast.Expr {
	for _, stmt := range file.Stmts {
		if ret, ok := stmt.(*ast.Return); ok {
			return ret.Value
		}
	}
	return nil
}

// arrayEntry returns the key and value of array's entry for key: the last
// one, which is the one PHP keeps.
func arrayEntry(array *ast.Array, key, source string) (*ast.Literal, ast.Expr) {
	for i := len(array.Items) - 1; i >= 0; i-- {
		item := array.Items[i]
		if item == nil {
			continue
		}
		if name, ok := ast.StringValue(item.Key, source); ok && name == key {
			return item.Key.(*ast.Literal), item.Value
		}
	}
	return nil, nil
}
