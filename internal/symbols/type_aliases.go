package symbols

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
)

func indexTypeAliases(owner *Symbol, doc *parser.DocBlock, resolve func(string) string) {
	if owner == nil {
		return
	}
	// The class's templates and its other aliases stay names: an alias may
	// stand for a type made from them, as template-type<TCollection, …> does.
	local := templateNames(templateParams(doc, resolve))
	if local == nil {
		local = make(map[string]bool)
	}

	for _, tag := range []string{"phpstan-import-type", "psalm-import-type"} {
		for _, value := range doc.Tags[tag] {
			localName, importedName, fromFQN := parseImportedTypeAliasTag(value, resolve)
			if localName == "" || importedName == "" || fromFQN == "" {
				continue
			}
			local[localName] = true
			ensureTypeAliasMap(owner)
			owner.TypeAliases()[localName] = TypeAlias{
				Name: localName,
				Import: &ImportedTypeAlias{
					FromFQN:    fromFQN,
					ImportedAs: importedName,
				},
			}
		}
	}

	var declared [][2]string
	for _, tag := range []string{"phpstan-type", "psalm-type"} {
		for _, value := range doc.Tags[tag] {
			if name, typ := parser.ReadDocTypeAlias(value); name != "" && typ != "" {
				declared = append(declared, [2]string{name, typ})
				local[name] = true
			}
		}
	}
	for _, d := range declared {
		ensureTypeAliasMap(owner)
		owner.TypeAliases()[d[0]] = TypeAlias{Name: d[0], Type: resolveDocType(d[1], resolve, local)}
	}
}

func ensureTypeAliasMap(owner *Symbol) {
	if owner.TypeAliases() == nil {
		owner.SetTypeAliases(make(map[string]TypeAlias))
	}
}

func parseImportedTypeAliasTag(value string, resolve func(string) string) (localName, importedName, fromFQN string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", "", ""
	}

	fields := strings.Fields(value)
	if len(fields) < 3 {
		return "", "", ""
	}

	importedName = fields[0]
	localName = importedName

	fromIdx := -1
	for i := 1; i < len(fields); i++ {
		if fields[i] == "from" {
			fromIdx = i
			break
		}
	}
	if fromIdx < 0 || fromIdx+1 >= len(fields) {
		return "", "", ""
	}

	fromFQN = resolve(fields[fromIdx+1])
	if fromIdx+2 < len(fields) && fields[fromIdx+2] == "as" && fromIdx+3 < len(fields) {
		localName = fields[fromIdx+3]
	}

	return localName, importedName, fromFQN
}
