package checks

import (
	"fmt"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/types"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/lexer"
	"github.com/Tusk-PHP/parser/token"
)

// RedundantNullsafeRule reports `?->` on a receiver that can't be null.
// It only reports what it can be sure of without following types: `$this`,
// and a parameter declared with a type that excludes null, with no `null`
// default, that its function only ever uses as a receiver, so nothing
// reassigns it. Anything else stays quiet: the types the resolver gives
// lose nullability (a `?Foo $x = null` parameter, a ternary with `null`).
type RedundantNullsafeRule struct {
	// TypeResolver is kept for the rule set's wiring; the rule no longer
	// relies on it. If nil, the rule is a no-op.
	TypeResolver TypeResolver
}

func (r *RedundantNullsafeRule) Codes() []rule.Code { return []rule.Code{rule.RedundantNullsafe} }

func (r *RedundantNullsafeRule) Check(file *parser.FileNode, source string, _ *symbols.Index) []Finding {
	if r.TypeResolver == nil || file == nil || !strings.Contains(source, "?->") {
		return nil
	}
	toks := lexer.Significant(lexer.Lex(source, token.Latest))
	lines := ast.NewLines(source)
	fns := functionSpans(file)
	var findings []Finding
	for i := 1; i < len(toks); i++ {
		q := toks[i]
		if q.Kind != token.NullsafeObjectOperator {
			continue
		}
		recv := toks[i-1]
		if recv.Kind != token.Variable || i >= 2 && isMemberAccess(toks[i-2].Kind) {
			continue
		}
		name := recv.Text(source)
		message := ""
		if name == "$this" {
			message = "Redundant nullsafe operator: $this is never null"
		} else if typ, ok := nonNullParameter(source, toks, lines, fns, recv); ok {
			message = fmt.Sprintf("Redundant nullsafe operator: type '%s' is non-nullable", typ)
		} else {
			continue
		}
		line, col := lines.Position(q.Start)
		findings = append(findings, Finding{
			StartLine: line,
			StartCol:  col,
			EndLine:   line,
			EndCol:    col + 3,
			Severity:  rule.SeverityInfo,
			Code:      rule.RedundantNullsafe,
			Message:   message,
		})
	}
	return findings
}

type functionSpan struct {
	start, end int
	params     []parser.ParamNode
}

// functionSpans lists the file's functions and methods by line.
func functionSpans(file *parser.FileNode) []functionSpan {
	var out []functionSpan
	addMethods := func(methods []parser.MethodNode) {
		for _, m := range methods {
			out = append(out, functionSpan{m.StartLine, m.EndLine, m.Params})
		}
	}
	for _, c := range file.Classes {
		addMethods(c.Methods)
	}
	for _, c := range file.AnonymousClasses {
		addMethods(c.Methods)
	}
	for _, t := range file.Traits {
		addMethods(t.Methods)
	}
	for _, e := range file.Enums {
		addMethods(e.Methods)
	}
	for _, f := range file.Functions {
		out = append(out, functionSpan{f.StartLine, f.EndLine, f.Params})
	}
	return out
}

// nonNullParameter reports whether recv is a parameter of the innermost
// function around it whose declared type excludes null, with no null
// default, and which the function only uses as a receiver (`$x->`, `$x?->`)
// after declaring it, so it is never reassigned or passed by reference.
func nonNullParameter(source string, toks []lexer.Token, lines ast.Lines, fns []functionSpan, recv lexer.Token) (string, bool) {
	recvLine, _ := lines.Position(recv.Start)
	name := recv.Text(source)
	var fn *functionSpan
	for i := range fns {
		f := &fns[i]
		if f.start <= recvLine && recvLine <= f.end && (fn == nil || f.end-f.start < fn.end-fn.start) {
			fn = f
		}
	}
	if fn == nil {
		return "", false
	}
	var param *parser.ParamNode
	for i := range fn.params {
		if fn.params[i].Name == name {
			param = &fn.params[i]
		}
	}
	if param == nil || param.IsVariadic || param.IsReference || token.EqualFold(strings.TrimSpace(param.DefaultValue), "null") {
		return "", false
	}
	typ := strings.TrimSpace(param.Type.Name)
	if typ == "" || isNullable(typ) || strings.Contains(token.FoldName(typ), "mixed") {
		return "", false
	}
	from, to := lineSpan(lines, fn.start, fn.end, len(source))
	body := tokensWithin(toks, from, to)
	declared := false
	for i, t := range body {
		if t.Kind != token.Variable || t.Text(source) != name {
			continue
		}
		if !declared {
			declared = true
			continue
		}
		if i+1 < len(body) && isObjectOperator(body[i+1].Kind) {
			continue
		}
		return "", false
	}
	return typ, declared
}

// isNullable returns true if the type can be null.
func isNullable(typ string) bool {
	if typ == "" || typ == "mixed" || typ == "null" {
		return true
	}
	expr := types.ParseTypeExpr(typ)
	if expr.Nullable {
		return true
	}
	for _, member := range expr.UnionMembers() {
		if member.IsNull() {
			return true
		}
	}
	return false
}

// RedundantUnionRule finds a class in a union beside one it extends. PHP
// refuses the other redundant members, which CompileErrorRule reports.
type RedundantUnionRule struct{}

func (r *RedundantUnionRule) Codes() []rule.Code { return []rule.Code{rule.RedundantUnionMember} }

func (r *RedundantUnionRule) Check(file *parser.FileNode, source string, index *symbols.Index) []Finding {
	if file == nil {
		return nil
	}
	var findings []Finding

	for _, cls := range file.Classes {
		for _, m := range cls.Methods {
			// Check parameter types
			for _, p := range m.Params {
				findings = append(findings, checkUnionType(p.Type.Name, m.StartLine, index)...)
			}
			// Check return type
			findings = append(findings, checkUnionType(m.ReturnType.Name, m.StartLine, index)...)
		}
		for _, p := range cls.Properties {
			findings = append(findings, checkUnionType(p.Type.Name, p.StartLine, index)...)
		}
	}
	for _, fn := range file.Functions {
		for _, p := range fn.Params {
			findings = append(findings, checkUnionType(p.Type.Name, fn.StartLine, index)...)
		}
		findings = append(findings, checkUnionType(fn.ReturnType.Name, fn.StartLine, index)...)
	}
	return findings
}

func writtenMember(member types.TypeExpr) string {
	if member.Kind == types.TypeKindNamed {
		return member.Name
	}
	return member.String()
}

func checkUnionType(typeStr string, line int, index *symbols.Index) []Finding {
	if index == nil || !strings.Contains(typeStr, "|") {
		return nil
	}
	members := types.ParseTypeExpr(typeStr).UnionMembers()
	names := make(map[string]bool, len(members))
	for _, member := range members {
		names[token.FoldName(writtenMember(member))] = true
	}
	var findings []Finding
	for _, member := range members {
		name := writtenMember(member)
		if symbols.IsPHPBuiltinType(token.FoldName(name)) {
			continue
		}
		for _, parent := range index.GetInheritanceChain(name) {
			if names[token.FoldName(parent)] {
				findings = append(findings, Finding{
					StartLine: line,
					EndLine:   line,
					Severity:  rule.SeverityInfo,
					Code:      rule.RedundantUnionMember,
					Message:   fmt.Sprintf("Redundant type '%s' in union: already covered by parent '%s'", name, parent),
				})
				break
			}
		}
	}
	return findings
}
