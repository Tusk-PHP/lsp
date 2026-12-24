package checks

import (
	"fmt"
	"slices"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// signatureFindings reports the calls to a builtin method that the project's
// PHP version doesn't take and a newer one does, as mysqli_stmt::execute()
// with an array before PHP 8.1. argument-count-mismatch skips builtins, and a
// method the version lacks altogether is unknown-member's.
func (r *BuiltinUnavailableRule) signatureFindings(syntax *fileSyntax, file *parser.FileNode, source string, index *symbols.Index) []Finding {
	var findings []Finding
	gainsParameters := func(site callSite) bool {
		if site.kind == callFunction || len(site.args.Args) == 0 {
			return false
		}
		name := "__construct"
		if site.kind != callConstructor {
			name = syntax.text(site.name)
		}
		return symbols.BuiltinMethodGainsParameters(name, r.PHPVersion)
	}
	eachResolvedCall(syntax, file, source, index, r.TypeResolver, gainsParameters, func(call resolvedCall) {
		if len(call.callees) != 1 || call.callees[0].sym.Source != symbols.SourceBuiltin {
			return
		}
		method := call.callees[0].sym
		positional := 0
		var named []string
		for _, arg := range call.args.Args {
			switch {
			case arg.Unpack || arg.Placeholder:
				return
			case arg.Name != nil:
				named = append(named, syntax.text(arg.Name))
			default:
				positional++
			}
		}
		since, ok := symbols.BuiltinCallSince(method, positional, named, r.PHPVersion)
		if !ok {
			return
		}
		findings = append(findings, syntax.at(call.name, Finding{
			Severity: rule.SeverityWarning,
			Code:     rule.BuiltinUnavailable,
			Message:  signatureMessage(method, positional, named, since),
		}))
	})
	return findings
}

func signatureMessage(method *symbols.Symbol, positional int, named []string, since string) string {
	with := fmt.Sprintf("%d arguments", positional)
	if positional == 1 {
		with = "1 argument"
	}
	if positional <= len(method.Params) {
		unknown := slices.IndexFunc(named, func(name string) bool { return !anyHasParam([]callee{{sym: method}}, name) })
		with = "argument '" + named[unknown] + "'"
	}
	return fmt.Sprintf("Calling '%s' with %s requires PHP >= %s", method.FQN, with, since)
}
