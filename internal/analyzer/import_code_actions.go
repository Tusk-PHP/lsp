package analyzer

import (
	"github.com/Tusk-PHP/parser/token"
	"sort"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/lexer"
)

type importCodeActionLine struct {
	useStmt parser.UseNode
	text    string
}

type importCodeActionBlock struct {
	startLine int
	endLine   int
	lines     []importCodeActionLine
}

func (a *Analyzer) importUnusedImportQuickFixes(uri, source string, params protocol.CodeActionParams) []protocol.CodeAction {
	if !protocol.CodeActionQuickFix.In(params.Context.Only) {
		return nil
	}

	lines := strings.Split(source, "\n")
	if len(lines) == 0 {
		return nil
	}

	seen := make(map[int]bool)
	var actions []protocol.CodeAction
	for _, diag := range params.Context.Diagnostics {
		if diag.Code != string(rule.UnusedImport) {
			continue
		}

		line := diag.Range.Start.Line
		if line < 0 || line >= len(lines) || seen[line] || !isSimpleImportUseLine(lines[line]) {
			continue
		}
		seen[line] = true

		actions = append(actions, protocol.CodeAction{
			Title:       "Remove unused import",
			Kind:        protocol.CodeActionQuickFix,
			Diagnostics: []protocol.Diagnostic{diag},
			IsPreferred: true,
			Edit: &protocol.WorkspaceEdit{
				Changes: map[string][]protocol.TextEdit{
					uri: {{
						Range:   importWholeLineRange(lines, line),
						NewText: "",
					}},
				},
			},
		})
	}

	return actions
}

func (a *Analyzer) importOrganizeImportsAction(uri string, toks codeTokens, tree *ast.File, file *parser.FileNode, lexed []lexer.Token, only []protocol.CodeActionKind) *protocol.CodeAction {
	if !protocol.CodeActionSourceOrganizeImports.In(only) {
		return nil
	}

	block, ok := safeImportCodeActionBlock(toks, file)
	if !ok {
		return nil
	}

	refs := parser.ImportReferencesOf(toks.src, tree, file.Uses, func() []lexer.Token { return lexed })
	kept := make([]importCodeActionLine, 0, len(block.lines))
	for _, line := range block.lines {
		if refs.Used(line.useStmt) {
			kept = append(kept, line)
		}
	}

	sort.SliceStable(kept, func(i, j int) bool {
		left, right := kept[i], kept[j]
		if importKindOrder(left.useStmt.Kind) != importKindOrder(right.useStmt.Kind) {
			return importKindOrder(left.useStmt.Kind) < importKindOrder(right.useStmt.Kind)
		}
		if !token.EqualFold(left.useStmt.FullName, right.useStmt.FullName) {
			return token.FoldName(left.useStmt.FullName) < token.FoldName(right.useStmt.FullName)
		}
		if !token.EqualFold(left.useStmt.Alias, right.useStmt.Alias) {
			return token.FoldName(left.useStmt.Alias) < token.FoldName(right.useStmt.Alias)
		}
		return left.text < right.text
	})

	replacement := renderImportCodeActionBlock(kept)
	current := toks.src[toks.lines[block.startLine]:toks.lineEnd(block.endLine)]
	if replacement == strings.TrimSuffix(strings.ReplaceAll(current, "\r\n", "\n"), "\r") {
		return nil
	}

	return &protocol.CodeAction{
		Title: "Organize Imports",
		Kind:  protocol.CodeActionSourceOrganizeImports,
		Edit: &protocol.WorkspaceEdit{
			Changes: map[string][]protocol.TextEdit{
				uri: {{
					Range: protocol.Range{
						Start: protocol.Position{Line: block.startLine, Character: 0},
						End:   importBlockReplaceEnd(toks, block.endLine, len(kept) > 0),
					},
					NewText: replacement,
				}},
			},
		},
	}
}

func safeImportCodeActionBlock(toks codeTokens, file *parser.FileNode) (importCodeActionBlock, bool) {
	if file == nil || len(file.Uses) == 0 {
		return importCodeActionBlock{}, false
	}

	block := importCodeActionBlock{
		startLine: file.Uses[0].StartLine,
		endLine:   file.Uses[len(file.Uses)-1].StartLine,
		lines:     make([]importCodeActionLine, 0, len(file.Uses)),
	}
	if block.startLine < 0 || block.endLine >= len(toks.lines) || block.startLine > block.endLine {
		return importCodeActionBlock{}, false
	}

	useByLine := make(map[int]parser.UseNode, len(file.Uses))
	for _, useStmt := range file.Uses {
		if useStmt.StartLine < 0 || useStmt.StartLine >= len(toks.lines) {
			return importCodeActionBlock{}, false
		}
		if !isSimpleImportUseLine(toks.line(useStmt.StartLine)) {
			return importCodeActionBlock{}, false
		}
		useByLine[useStmt.StartLine] = useStmt
	}

	for lineNo := block.startLine; lineNo <= block.endLine; lineNo++ {
		line := toks.line(lineNo)
		if useStmt, ok := useByLine[lineNo]; ok {
			block.lines = append(block.lines, importCodeActionLine{
				useStmt: useStmt,
				text:    strings.TrimSpace(line),
			})
			continue
		}
		if strings.TrimSpace(line) != "" {
			return importCodeActionBlock{}, false
		}
	}

	return block, true
}

func renderImportCodeActionBlock(lines []importCodeActionLine) string {
	if len(lines) == 0 {
		return ""
	}

	var b strings.Builder
	lastKind := ""
	for i, line := range lines {
		if i > 0 {
			if line.useStmt.Kind != lastKind {
				b.WriteString("\n\n")
			} else {
				b.WriteByte('\n')
			}
		}
		b.WriteString(line.text)
		lastKind = line.useStmt.Kind
	}

	return b.String()
}

// importBlockReplaceEnd is the end of the imports' last line: before its line
// break, which stays with what follows, or after it when no import is kept.
func importBlockReplaceEnd(toks codeTokens, endLine int, keepsImports bool) protocol.Position {
	if !keepsImports && endLine+1 < len(toks.lines) {
		return protocol.Position{Line: endLine + 1, Character: 0}
	}
	return protocol.Position{Line: endLine, Character: len(strings.TrimSuffix(toks.line(endLine), "\r"))}
}

func importWholeLineRange(lines []string, line int) protocol.Range {
	end := protocol.Position{Line: line, Character: len(lines[line])}
	if line+1 < len(lines) {
		end = protocol.Position{Line: line + 1, Character: 0}
	}
	return protocol.Range{
		Start: protocol.Position{Line: line, Character: 0},
		End:   end,
	}
}

func isSimpleImportUseLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	return strings.HasPrefix(trimmed, "use ") &&
		strings.HasSuffix(trimmed, ";") &&
		!strings.Contains(trimmed, "{") &&
		!strings.Contains(trimmed, ",")
}

func importKindOrder(kind string) int {
	switch kind {
	case "function":
		return 1
	case "const":
		return 2
	default:
		return 0
	}
}
