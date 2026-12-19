package checks

import (
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"strings"

	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// MessengerConfig gives the Messenger handlers and settings a Symfony app's
// service configuration holds, and whether it has been read yet.
type MessengerConfig interface {
	MessageHandlerTags() ([]frameworksymfony.ConfiguredHandler, frameworksymfony.MessengerConfig)
	Analyzed() bool
}

// UnhandledMessageRule reports `$bus->dispatch(new Message())` on a
// Messenger bus when no handler takes the message, which Messenger answers
// with a NoHandlerForMessageException. It stays quiet unless every handler
// and the whole Messenger configuration can be read, and for a message that
// may be routed to a transport.
type UnhandledMessageRule struct {
	Handlers     *frameworksymfony.MessageHandlers
	Config       MessengerConfig
	TypeResolver TypeResolver
}

const envelopeFQN = `Symfony\Component\Messenger\Envelope`

func (r *UnhandledMessageRule) Codes() []rule.Code {
	return []rule.Code{rule.UnhandledMessage}
}

func (r *UnhandledMessageRule) Check(file *parser.FileNode, source string, index *symbols.Index) []Finding {
	if r.Handlers == nil || r.Config == nil || r.TypeResolver == nil || index == nil || file == nil || file.Tree == nil || !r.Config.Analyzed() {
		return nil
	}
	if !strings.Contains(source, "dispatch") {
		return nil
	}
	configured, cfg := r.Config.MessageHandlerTags()
	lines := ast.NewLines(source)
	var findings []Finding
	ast.Walk(file.Tree, func(n ast.Node) bool {
		call, ok := n.(*ast.MethodCall)
		if !ok || call.Args == nil || len(call.Args.Args) == 0 {
			return true
		}
		if name, ok := call.Name.(*ast.IdentifierExpr); !ok || !token.EqualFold(name.Bounds().Text(source), "dispatch") {
			return true
		}
		arg := call.Args.Args[0]
		created, ok := arg.Value.(*ast.New)
		if !ok || arg.Name != nil || arg.Unpack || created.Anonymous != nil {
			return true
		}
		class, ok := created.Class.(*ast.ConstFetch)
		if !ok || class.Name == nil {
			return true
		}
		line, col := lines.Position(class.Name.Start)
		message, ok := classNamed(class.Name.Bounds().Text(source), line, col, file, index)
		if !ok || token.EqualFold(message, envelopeFQN) || !r.onBus(file, call.Object, index) {
			return true
		}
		if !r.Handlers.Unhandled(index, message, configured, cfg) {
			return true
		}
		endLine, endCol := lines.Position(class.Name.End)
		findings = append(findings, Finding{
			StartLine: line, StartCol: col, EndLine: endLine, EndCol: endCol,
			Severity: rule.SeverityWarning,
			Code:     rule.UnhandledMessage,
			Message:  "No Messenger handler takes `" + message + "`",
		})
		return true
	})
	return findings
}

// onBus reports whether receiver is surely a Messenger bus.
func (r *UnhandledMessageRule) onBus(file *parser.FileNode, receiver ast.Expr, index *symbols.Index) bool {
	owners := resolvedClassLikes(r.TypeResolver(file, receiver), file, index)
	if len(owners) == 0 {
		return false
	}
	for _, owner := range owners {
		if !token.EqualFold(owner, frameworksymfony.MessageBusFQN) && !index.IsSubtypeOf(owner, frameworksymfony.MessageBusFQN) {
			return false
		}
	}
	return true
}
