package analyzer

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// ReferenceVariant is one labeled copy-reference format option.
type ReferenceVariant struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// CopyReference resolves the symbol under the cursor and returns a set of
// labeled reference-string formats (FQN/short × bare/call/full-signature) for
// the editor to present and copy. Returns nil when the cursor is not on a
// resolvable named symbol.
func (a *Analyzer) CopyReference(uri, source string, pos protocol.Position) []ReferenceVariant {
	r := a.engine.ResolverFor(uri, source)
	ctx := sourcectx.Analyze(a.index, uri, source, pos)
	sym := a.resolveSymbolAt(r, ctx.Name(), source)
	if sym == nil {
		return nil
	}

	// Determine whether this is a type-level symbol (class/interface/enum/trait)
	// or a member-level symbol (method/property/constant/etc.).
	isTypeKind := sym.Kind == symbols.KindClass ||
		sym.Kind == symbols.KindInterface ||
		sym.Kind == symbols.KindEnum ||
		sym.Kind == symbols.KindTrait

	var classFQN string
	if isTypeKind {
		classFQN = sym.FQN
	} else {
		classFQN = sym.ParentFQN
	}
	if parser.IsAnonymousClass(classFQN) {
		return nil
	}

	// Fall back to treating the symbol itself as the class when ParentFQN is
	// absent (e.g. standalone functions have no parent).
	if !isTypeKind && classFQN == "" {
		classFQN = sym.FQN
		isTypeKind = true // emit class variants only
	}

	// Derive the short (unqualified) class name from the FQN.
	shortName := classFQN
	if i := strings.LastIndex(classFQN, "\\"); i >= 0 {
		shortName = classFQN[i+1:]
	}

	if isTypeKind {
		return []ReferenceVariant{
			{Label: "FQN", Value: classFQN},
			{Label: "Short name", Value: shortName},
		}
	}

	switch sym.Kind {
	case symbols.KindProperty:
		prop := sym.Name
		if !strings.HasPrefix(prop, "$") {
			prop = "$" + prop
		}
		return []ReferenceVariant{
			{Label: "FQN::$property", Value: classFQN + "::" + prop},
			{Label: "Short::$property", Value: shortName + "::" + prop},
			{Label: "FQN", Value: classFQN},
			{Label: "Short name", Value: shortName},
		}
	case symbols.KindConstant, symbols.KindEnumCase:
		return []ReferenceVariant{
			{Label: "FQN::CONSTANT", Value: classFQN + "::" + sym.Name},
			{Label: "Short::CONSTANT", Value: shortName + "::" + sym.Name},
			{Label: "FQN", Value: classFQN},
			{Label: "Short name", Value: shortName},
		}
	}

	// Method symbol: build call/signature variants.
	m := sym.Name
	params := formatParams(sym)
	ret := ""
	if sym.ReturnType != nil {
		ret = ": " + sym.ReturnType.Text()
	}

	return []ReferenceVariant{
		{Label: "FQN::member()", Value: classFQN + "::" + m + "()"},
		{Label: "FQN::member(signature)", Value: classFQN + "::" + m + params + ret},
		{Label: "Short::member()", Value: shortName + "::" + m + "()"},
		{Label: "Short::member(signature)", Value: shortName + "::" + m + params + ret},
		{Label: "FQN", Value: classFQN},
		{Label: "Short name", Value: shortName},
	}
}
