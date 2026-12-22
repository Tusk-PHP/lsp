package symfony

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// TwigItem is a variable or member offered in a template.
type TwigItem struct {
	Name string
	// Type is a variable's type or an array item's; a member's is its symbol's.
	Type   resolve.ResolvedType
	Symbol *symbols.Symbol // the property or method read, nil for the others
	Call   bool            // a method that needs arguments
}

// TwigItems is what can be written at the cursor in place of Range.
type TwigItems struct {
	Range textpos.Range
	Items []TwigItem
}

// TwigTarget is what the name under the cursor in a template reads.
type TwigTarget struct {
	Range textpos.Range
	Name  string
	// Type is the variable's or the array item's type.
	Type resolve.ResolvedType
	// Variable is set for a variable, and Sites are where it gets its value.
	Variable bool
	Sites    []TwigSite
	// Members are the properties and methods it reads, one per class of a
	// union.
	Members []*symbols.Symbol
}

// CompletionsAt returns what can be written at pos in the template src: the
// variables it can read, or after a `.` the members of what's before it.
func (t *TwigTypes) CompletionsAt(r *resolve.Resolver, uri, src string, pos textpos.Position) (TwigItems, bool) {
	s, tag, offset, ok := t.scopeAt(r, uri, src, pos)
	if !ok {
		return TwigItems{}, false
	}
	// at is the token being written, or the one that would follow it.
	at := slices.IndexFunc(tag.toks, func(tok twigToken) bool { return offset <= tok.end })
	if at < 0 {
		at = len(tag.toks)
	}
	start, end := offset, offset
	if at < len(tag.toks) && tag.toks[at].start < offset {
		switch tok := tag.toks[at]; {
		case tok.kind == twigName:
			start, end = tok.start, tok.end
		case tok.kind == twigPunct && offset == tok.end:
			at++
			if tag.isName(at) && tag.toks[at].start == offset {
				end = tag.toks[at].end
			}
		default:
			return TwigItems{}, false // in a string or a number
		}
	} else if tag.isName(at) && tag.toks[at].start == offset {
		end = tag.toks[at].end
	}
	items := TwigItems{Range: rangeOf(s.lines, start, end)}
	switch {
	case tag.isAccess(at - 1):
		items.Items = s.membersOf(s.receiver(tag, at-1))
	case tag.readsVariable(at):
		for _, v := range s.visible() {
			items.Items = append(items.Items, TwigItem{Name: v.Name, Type: v.Type})
		}
	}
	return items, len(items.Items) > 0
}

// TargetAt returns what the name at pos in the template src reads: a
// variable, or a member of what's before it.
func (t *TwigTypes) TargetAt(r *resolve.Resolver, uri, src string, pos textpos.Position) (TwigTarget, bool) {
	s, tag, offset, ok := t.scopeAt(r, uri, src, pos)
	if !ok {
		return TwigTarget{}, false
	}
	at := slices.IndexFunc(tag.toks, func(tok twigToken) bool {
		return tok.kind == twigName && tok.start <= offset && offset <= tok.end
	})
	if at < 0 {
		return TwigTarget{}, false
	}
	target := TwigTarget{Range: s.rangeOf(tag, at), Name: tag.text(at)}
	if tag.isAccess(at - 1) {
		target.Members, target.Type = s.member(s.receiver(tag, at-1), target.Name, tag.is(at+1, "("))
		return target, len(target.Members) > 0 || !target.Type.IsEmpty()
	}
	if tag.declares(at) {
		s.apply(tag)
	} else if !tag.readsVariable(at) || tag.is(at+1, "(") || tag.arrowParam(at) || tag.isArgName(at) {
		return TwigTarget{}, false
	}
	v, ok := s.lookup(target.Name)
	target.Variable, target.Type, target.Sites = true, v.Type, v.Sites
	return target, ok
}

// receiver types what is before the `.` at token dot.
func (s *twigScope) receiver(tag twigTag, dot int) resolve.ResolvedType {
	from := dot
	for from > 0 {
		from--
		// Calls and subscripts, back to the name they're on.
		for from > 0 && (tag.is(from, ")") || tag.is(from, "]") || tag.is(from, "}")) {
			opening := tag.opening(from)
			if opening < 0 {
				return resolve.ResolvedType{}
			}
			from = opening
			if from == 0 || !tag.isName(from-1) && !tag.is(from-1, ")") && !tag.is(from-1, "]") || tag.isWord(from-1) {
				break // a value in brackets itself
			}
			from--
		}
		if !tag.isAccess(from - 1) {
			break
		}
		from--
	}
	return s.expr(tag, from, dot)
}

// twigWords are the names that are operators wherever they are.
var twigWords = []string{"in", "and", "or", "xor", "not", "is"}

// twigLiterals are the names that are values.
var twigLiterals = []string{"true", "false", "null", "none"}

// twigTagWords are the words of the tags that aren't expressions alone.
var twigTagWords = map[string][]string{
	"include": {"with", "only", "ignore", "missing"},
	"embed":   {"with", "only", "ignore", "missing"},
	"with":    {"only"},
	"import":  {"as"},
	"trans":   {"with", "from", "into"},
	"for":     {"if", "in"},
}

// isWord reports whether the name at token i is an operator or a word of
// its tag, and not something read. Token i is a name.
func (t twigTag) isWord(i int) bool {
	text := t.text(i)
	if t.block && (i == 0 || slices.Contains(twigTagWords[t.name()], text)) {
		return true
	}
	// Only operators after a value, or after the first of their two words.
	switch text {
	case "with":
		return t.is(i-1, "starts") || t.is(i-1, "ends")
	case "some", "every":
		return t.is(i-1, "has")
	case "has", "matches", "starts", "ends":
		return t.endsValue(i - 1)
	}
	return slices.Contains(twigWords, text)
}

// endsValue reports whether token i is the end of a value, which an
// operator comes after.
func (t twigTag) endsValue(i int) bool {
	switch {
	case i < 0 || t.block && i == 0:
		return false
	case t.toks[i].kind == twigPunct:
		return t.is(i, ")") || t.is(i, "]") || t.is(i, "}")
	case t.toks[i].kind == twigName:
		return t.isAccess(i-1) || !t.isWord(i)
	}
	return true
}

// twigNoExpr are the tags with no expression in them, beside the end tags.
var twigNoExpr = []string{"else", "macro", "from", "use", "apply", "filter", "verbatim", "raw", "spaceless", "sandbox", "flush"}

// readsVariable reports whether a name at token i is a variable read, by
// what comes before it: where an operand goes, and not a tag's name, a
// filter, a test, a key or a name being declared.
func (t twigTag) readsVariable(i int) bool {
	if i < len(t.toks) && t.isName(i) && (slices.Contains(twigLiterals, t.text(i)) || t.isWord(i) && t.endsValue(i-1)) {
		return false
	}
	if t.block {
		name := t.name()
		switch {
		case i == 0 || slices.Contains(twigNoExpr, name) || strings.HasPrefix(name, "end"):
			return false
		case name == "for" && !t.has("in", i), name == "set" && !t.has("=", i), name == "block" && i == 1, name == "import" && i > 1:
			return false
		}
		if i == 1 || name == "block" && i == 2 {
			return true
		}
	}
	if i == 0 {
		return true
	}
	switch prev := t.text(i - 1); {
	case t.toks[i-1].kind == twigName:
		return t.isWord(i-1) && prev != "is" && !(prev == "not" && t.is(i-2, "is")) && prev != "only" && prev != "missing"
	case t.toks[i-1].kind != twigPunct:
		return false
	case prev == "{" || prev == "," && t.is(t.opening(i), "{"):
		return t.isKey(i) && !t.is(i+1, ":") // `{ name }` reads name
	default:
		return !t.endsValue(i-1) && prev != "|" && !t.isAccess(i-1)
	}
}

// has reports whether the operator or word s is before token i.
func (t twigTag) has(s string, i int) bool {
	at := t.index(s)
	return at >= 0 && at < i
}

// declares reports whether the name at token i is one its tag declares: the
// variables of a for or a set, an import's or a macro's arguments.
func (t twigTag) declares(i int) bool {
	switch t.name() {
	case "for":
		return i > 0 && !t.has("in", i) && !t.is(i, "in")
	case "set":
		return i > 0 && !t.has("=", i)
	case "import":
		return t.is(i-1, "as")
	case "macro":
		return t.isMacroArg(i)
	}
	return false
}

// isArgName reports whether token i names an argument of a call:
// `date(timezone: 'UTC')` or `date(timezone='UTC')`.
func (t twigTag) isArgName(i int) bool {
	return (t.is(i+1, ":") || t.is(i+1, "=")) && t.is(t.opening(i), "(") && (t.is(i-1, "(") || t.is(i-1, ","))
}
