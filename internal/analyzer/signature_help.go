package analyzer

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func (a *Analyzer) GetSignatureHelp(uri, source string, pos protocol.Position) *protocol.SignatureHelp {
	doc := sourcectx.IndexedDocument(a.index, uri, source)
	call, ok := doc.CallAt(pos)
	if !ok {
		return a.closureSignatureHelp(doc, pos)
	}
	sym := a.calledSymbol(uri, source, call)
	if sym == nil {
		return nil
	}
	label, params := sym.Name+formatParamLabel(sym), sym.Params
	if sym.Kind == symbols.KindClass {
		label, params = sym.Name+"()", nil
		if ctor := a.engine.ResolverFor(uri, source).FindAccessedMember(sym.FQN, "__construct", resolve.CallAccess); ctor != nil {
			label, params = sym.Name+formatParams(ctor), ctor.Params
		}
	}
	return signatureHelp(label, params, activeParameter(params, call))
}

func signatureHelp(label string, params []symbols.ParamInfo, active int) *protocol.SignatureHelp {
	sig := protocol.SignatureInformation{Label: label, Parameters: make([]protocol.ParameterInformation, 0, len(params))}
	for _, p := range params {
		sig.Parameters = append(sig.Parameters, protocol.ParameterInformation{Label: paramLabel(p)})
	}
	return &protocol.SignatureHelp{Signatures: []protocol.SignatureInformation{sig}, ActiveParameter: active}
}

func (a *Analyzer) calledSymbol(uri, source string, call sourcectx.Call) *symbols.Symbol {
	if call.AnonymousClass != "" {
		return a.index.Lookup(call.AnonymousClass)
	}
	return a.symbolTarget(a.engine.ResolverFor(uri, source), uri, source, call.Callee).sym
}

func activeParameter(params []symbols.ParamInfo, call sourcectx.Call) int {
	last := len(params) - 1
	if last < 0 {
		return 0
	}
	if call.Named != "" {
		for i, p := range params {
			if p.Name == "$"+call.Named {
				return i
			}
		}
		if params[last].IsVariadic {
			return last
		}
	}
	return min(call.Argument, last)
}

func paramLabel(p symbols.ParamInfo) string {
	if p.Type == nil {
		return p.Name
	}
	return p.Type.Text() + " " + p.Name
}

// closureSignatureHelp is the signature of a closure held in a variable
// being called, `$fn(…)`, such as the Closure a partial application makes:
// `$greet = greet(?, 'Hi'); $greet(` shows greet's open parameters.
func (a *Analyzer) closureSignatureHelp(doc *sourcectx.Document, pos protocol.Position) *protocol.SignatureHelp {
	name, at, activeParam, ok := doc.CalledVariableAt(pos)
	if !ok {
		return nil
	}
	r := a.engine.Resolver()
	rt := r.CallableOf(r.ResolveVariableTypeTyped(name, doc.Lines(), at, doc.File()))
	if rt.Callable == nil {
		return nil
	}
	sig := rt.Callable
	params := make([]string, len(sig.Params))
	info := protocol.SignatureInformation{}
	for i, p := range sig.Params {
		label := p.FullString()
		if i < len(sig.Names) && sig.Names[i] != "" {
			if label == "" || label == "mixed" {
				label = sig.Names[i]
			} else {
				label += " " + sig.Names[i]
			}
		}
		params[i] = label
		info.Parameters = append(info.Parameters, protocol.ParameterInformation{Label: label})
	}
	ret := "mixed"
	if sig.Return != nil && sig.Return.FullString() != "" {
		ret = sig.Return.FullString()
	}
	info.Label = name + "(" + strings.Join(params, ", ") + "): " + ret
	if len(params) == 0 {
		activeParam = 0
	} else if activeParam > len(params)-1 {
		activeParam = len(params) - 1
	}
	return &protocol.SignatureHelp{Signatures: []protocol.SignatureInformation{info}, ActiveParameter: activeParam}
}

// formatParams returns the parenthesized parameter list for a symbol, e.g.
// "(Type $a, $b)". Each parameter is rendered as "Type $name" when a type is
// present, or just "$name" otherwise. The return type is not included.
func formatParams(sym *symbols.Symbol) string {
	ps := make([]string, 0, len(sym.Params))
	for _, p := range sym.Params {
		ps = append(ps, paramLabel(p))
	}
	return "(" + strings.Join(ps, ", ") + ")"
}

func formatParamLabel(sym *symbols.Symbol) string {
	ret := sym.ReturnType.Text()
	if ret == "" {
		ret = "mixed"
	}
	return formatParams(sym) + ": " + ret
}
