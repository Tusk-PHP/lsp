package parser

import "strings"

// promotedParamDoc is the docblock a promoted property takes from its
// constructor's docblock ctorDoc: `/** @var T */` for the type the
// constructor's @param gives the parameter name ($items), or "" when it gives
// none. A @phpstan-param or @psalm-param wins over @param, as in PHPStan.
//
// It reads only the tag lines that name the parameter, as every documented
// constructor that promotes a property pays for it while indexing.
func promotedParamDoc(ctorDoc, name string) string {
	var plain, prefixed string
	for rest := ctorDoc; rest != ""; {
		var line string
		line, rest, _ = strings.Cut(rest, "\n")
		at := strings.IndexByte(line, '@')
		if at < 0 || !strings.Contains(line[at:], name) {
			continue
		}
		tag, value, _ := strings.Cut(line[at:], " ")
		switch tag {
		case "@param":
			if plain == "" {
				plain = paramTypeBefore(value, name)
			}
		case "@phpstan-param", "@psalm-param":
			if prefixed == "" {
				prefixed = paramTypeBefore(value, name)
			}
		}
	}
	if prefixed != "" {
		plain = prefixed
	}
	if plain == "" {
		return ""
	}
	return "/** @var " + plain + " */"
}

// paramTypeBefore is the type a @param tag's value gives before the
// variable name: "Repository<A, B> $items the items" gives "Repository<A, B>"
// for $items. A name that only starts another one ($itemsById) doesn't count.
func paramTypeBefore(value, name string) string {
	for from := 0; ; {
		i := strings.Index(value[from:], name)
		if i < 0 {
			return ""
		}
		i += from
		end := i + len(name)
		if end == len(value) || !isIdentByte(value[end]) {
			typ := strings.TrimSpace(value[:i])
			typ = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(typ, "..."), "&"))
			if strings.HasPrefix(typ, "$") || strings.ContainsRune(typ, '$') {
				return ""
			}
			return typ
		}
		from = end
	}
}

func isIdentByte(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80
}
