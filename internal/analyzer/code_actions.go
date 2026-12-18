package analyzer

import (
	"encoding/json"

	"github.com/Tusk-PHP/lsp/internal/php/lexer"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
)

// GetCodeActions returns available code actions for the given range. It
// builds only the kinds params.Context.Only asks for (all of them when it is
// empty), and its callers don't filter the result again, so a new action must
// check its kind with CodeActionKind.In before it is built.
func (a *Analyzer) GetCodeActions(uri, source string, params protocol.CodeActionParams) []protocol.CodeAction {
	actions := make([]protocol.CodeAction, 0)

	tree, file := sourcectx.IndexedTree(a.index, uri, source)

	actions = append(actions, a.unknownClassCodeActions(uri, source, tree, file, params)...)
	actions = append(actions, a.importUnusedImportQuickFixes(uri, source, params)...)
	actions = append(actions, IgnoreDiagnosticActions(uri, source, params)...)
	lexed := lexer.Lex(source, token.Latest)
	toks := newCodeTokens(source, lexed)
	if action := a.generateConstructorCodeAction(uri, toks, tree, params.Context.Only, params.Range.Start); action != nil {
		actions = append(actions, *action)
	}
	actions = append(actions, a.generateGetterSetterCodeActions(uri, source, file, params.Context.Only, params.Range.Start)...)
	actions = append(actions, a.implementMissingMethodsCodeActions(uri, source, file, params.Context.Only, params.Range.Start)...)
	if action := a.extractVariableCodeAction(uri, toks, params); action != nil {
		actions = append(actions, *action)
	}
	if action := a.inlineVariableCodeAction(uri, toks, params); action != nil {
		actions = append(actions, *action)
	}
	if action := a.importOrganizeImportsAction(uri, toks, tree, file, lexed, params.Context.Only); action != nil {
		actions = append(actions, *action)
	}

	// Offer "Copy Namespace" for any position
	ns := file.Namespace
	primaryClass := ""
	for _, cls := range file.Classes {
		primaryClass = cls.Name
		break
	}
	if primaryClass == "" {
		for _, iface := range file.Interfaces {
			primaryClass = iface.Name
			break
		}
	}
	if primaryClass == "" {
		for _, en := range file.Enums {
			primaryClass = en.Name
			break
		}
	}

	fqn := ns
	if primaryClass != "" {
		if ns != "" {
			fqn = ns + "\\" + primaryClass
		} else {
			fqn = primaryClass
		}
	}

	if fqn != "" {
		uriJSON, _ := json.Marshal(uri)
		if protocol.CodeActionSource.In(params.Context.Only) {
			actions = append(actions, protocol.CodeAction{
				Title:   "Copy Namespace: " + fqn,
				Kind:    protocol.CodeActionSource,
				Command: &protocol.Command{Title: "Copy Namespace", Command: protocol.CommandCopyNamespace, Arguments: []json.RawMessage{uriJSON}},
			})
		}
	}

	// Offer "Move to namespace" when cursor is on a type declaration
	if primaryClass != "" && ns != "" {
		// Check if cursor is on or near a declaration line
		cursorLine := params.Range.Start.Line
		isOnDecl := false
		for _, cls := range file.Classes {
			if cls.StartLine == cursorLine {
				isOnDecl = true
				break
			}
		}
		if !isOnDecl {
			for _, iface := range file.Interfaces {
				if iface.StartLine == cursorLine {
					isOnDecl = true
					break
				}
			}
		}
		if !isOnDecl {
			for _, en := range file.Enums {
				if en.StartLine == cursorLine {
					isOnDecl = true
					break
				}
			}
		}
		if !isOnDecl {
			for _, tr := range file.Traits {
				if tr.StartLine == cursorLine {
					isOnDecl = true
					break
				}
			}
		}
		if isOnDecl {
			uriJSON, _ := json.Marshal(uri)
			// The target namespace will be prompted by the editor extension
			// For now, provide the command with URI; the extension fills in the target
			if protocol.CodeActionRefactorMove.In(params.Context.Only) {
				actions = append(actions, protocol.CodeAction{
					Title: "Move to namespace...",
					Kind:  protocol.CodeActionRefactorMove,
					Command: &protocol.Command{
						Title:     "Move to namespace",
						Command:   protocol.CommandMoveToNamespace,
						Arguments: []json.RawMessage{uriJSON},
					},
				})
			}
		}
	}

	// Offer "Copy reference..." when cursor is on a resolvable named symbol.
	// The command only returns the reference strings; copying one is up to the
	// client, so the action is offered only to clients that declare they handle
	// tuskPhpLsp.copyReference. Elsewhere it would be a menu entry that does nothing.
	if a.clientCommands[protocol.CommandCopyReference] && protocol.CodeActionRefactor.In(params.Context.Only) {
		if refs := a.CopyReference(uri, source, params.Range.Start); len(refs) > 0 {
			uriJSON, _ := json.Marshal(uri)
			posJSON, _ := json.Marshal(params.Range.Start)
			actions = append(actions, protocol.CodeAction{
				Title: "Copy reference...",
				Kind:  protocol.CodeActionRefactor,
				Command: &protocol.Command{
					Title:     "Copy reference",
					Command:   protocol.CommandCopyReference,
					Arguments: []json.RawMessage{uriJSON, posJSON},
				},
			})
		}
	}

	return actions
}
