package checks

import (
	"fmt"
	"strings"

	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/lsp/internal/scope"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
)

// ModelResolverFunc gives the Eloquent model a builder call is made on, from
// the call's receiver node in file: the class of `Post::where(`, or the
// builder or model `$query->where(` is called on. Its FQN is "" when the
// model can't be worked out.
type ModelResolverFunc func(file *parser.FileNode, receiver ast.Expr) frameworklaravel.QueriedModel

// MemberChecker provides methods to verify columns and relations on a model.
type MemberChecker interface {
	IsColumn(modelFQN string, name string) bool
	IsDBColumn(modelFQN string, name string) bool
	IsRelation(modelFQN string, name string) bool
	// RelatedModelFQN returns the FQN of the model that a relation points to.
	// Returns "" if the related model cannot be determined.
	RelatedModelFQN(modelFQN string, relationName string) string
	// KnowsColumns reports whether the model's column list is complete, so a
	// name missing from it is really not a column. A list built from
	// migrations or docblocks can miss columns and is not complete.
	KnowsColumns(modelFQN string) bool
	// KnowsRelations reports whether every class and trait the model is made
	// of is indexed, so a relation method missing from it really is missing.
	KnowsRelations(modelFQN string) bool
}

// InvalidBuilderArgRule detects string arguments in Builder method calls that
// reference columns or relations that don't exist on the resolved model.
type InvalidBuilderArgRule struct {
	ModelResolver ModelResolverFunc
	Members       MemberChecker
	Shared        *Shared
}

func (r *InvalidBuilderArgRule) Codes() []rule.Code {
	return []rule.Code{rule.UnknownColumn, rule.UnknownRelation}
}

func (r *InvalidBuilderArgRule) Check(file *parser.FileNode, source string, _ *symbols.Index) []Finding {
	if r.ModelResolver == nil || r.Members == nil || file == nil {
		return nil
	}
	syntax := r.Shared.tree(source, file.Grammar)
	var findings []Finding
	selected := &builderColumns{source: source, shared: r.Shared}
	for _, m := range syntax.references().members {
		if !m.call() || len(m.args.Args) == 0 {
			continue
		}
		if method, ok := frameworklaravel.BuilderMethodNamed(syntax.text(m.name)); ok && !method.MayNameAlias {
			findings = append(findings, r.checkCall(syntax, m, method, file, selected)...)
		}
	}
	return findings
}

type builderColumns struct {
	source string
	shared *Shared
	read   bool
	tokens frameworklaravel.BuilderTokens
	doc    *scope.Document
}

func (c *builderColumns) mayHave(line, col int, column string) bool {
	if !c.read {
		c.read = true
		c.tokens = frameworklaravel.NewBuilderTokens(c.source, c.shared.lex(c.source))
		c.doc = scope.Collect(c.source)
	}
	return frameworklaravel.BuilderMayHaveColumn(c.tokens, c.doc, line, col, column)
}

func (r *InvalidBuilderArgRule) checkCall(syntax *fileSyntax, call memberReference, method frameworklaravel.BuilderMethod, file *parser.FileNode, selected *builderColumns) []Finding {
	lineNum := syntax.line(call.name)
	owner := call.owner
	at := builderCall{line: lineNum, owner: owner}
	at.operatorLine, at.operatorCol = syntax.lines.Position(syntax.memberOperator(call.owner, call.name))
	onNameLine := func(n ast.Node) bool {
		start, _ := syntax.lines.Position(n.Bounds().Start)
		end, _ := syntax.lines.Position(n.Bounds().End)
		return start == lineNum && end == lineNum
	}
	var findings []Finding
	add := func(f *Finding) {
		if f != nil {
			findings = append(findings, *f)
		}
	}
	args := call.args.Args
	first := syntax.argument(args, 0, method.Parameter)
	if first == nil {
		return nil
	}
	name, named := syntax.stringLiteral(first)
	named = named && onNameLine(first)
	if i, ok := method.SecondNameAt(len(args)); ok {
		if second := syntax.argument(args, i, method.SecondParameter()); second != nil {
			if column, ok := syntax.stringLiteral(second); ok && onNameLine(second) {
				startCol, endCol := syntax.stringContent(second)
				switch {
				case method.Second != frameworklaravel.RelatedModelColumn:
					add(r.validateArg(method, column, at, startCol, endCol, file, selected))
				case named:
					add(r.validateAggregateSecondArg(name, column, lineNum, startCol, endCol, owner, file))
				}
			}
		}
	}
	if named {
		startCol, endCol := syntax.stringContent(first)
		add(r.validateArg(method, name, at, startCol, endCol, file, selected))
	}
	if array, ok := first.(*ast.Array); ok && onNameLine(array) {
		for _, item := range array.Items {
			name := arrayItemName(item, method)
			if name == nil {
				continue
			}
			if value, ok := syntax.stringLiteral(name); ok {
				startCol, endCol := syntax.stringContent(name)
				add(r.validateArg(method, frameworklaravel.WithoutAlias(value), at, startCol, endCol, file, selected))
			}
		}
	}
	return findings
}

func arrayItemName(item *ast.ArrayItem, method frameworklaravel.BuilderMethod) ast.Expr {
	switch {
	case item == nil:
		return nil
	case item.Key != nil && method.NamesKeys():
		return item.Key
	case item.Key == nil && method.NamesValues():
		return item.Value
	}
	return nil
}

// isPlainName reports whether s is a bare column or relation name. Anything
// else (`*`, `count(*)`, `options->locale`, `raw sql`) is left alone.
func isPlainName(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (i > 0 && c >= '0' && c <= '9') {
			continue
		}
		return false
	}
	return true
}

// validateAggregateSecondArg validates the second argument of aggregate methods
// like withSum('relation', 'column') — the column must exist on the related model.
func (r *InvalidBuilderArgRule) validateAggregateSecondArg(relationName, columnName string, lineNum, startCol, endCol int, owner ast.Expr, file *parser.FileNode) *Finding {
	if !isPlainName(columnName) || relationName == "" {
		return nil
	}

	modelFQN := r.ModelResolver(file, owner).FQN
	if modelFQN == "" {
		return nil
	}

	// Resolve the related model from the relation
	relatedFQN := r.Members.RelatedModelFQN(modelFQN, frameworklaravel.WithoutAlias(relationName))
	if relatedFQN == "" {
		return nil // can't determine related model — skip
	}

	if r.Members.KnowsColumns(relatedFQN) && !r.Members.IsColumn(relatedFQN, columnName) {
		return &Finding{
			StartLine: lineNum,
			StartCol:  startCol,
			EndLine:   lineNum,
			EndCol:    endCol,
			Severity:  rule.SeverityWarning,
			Code:      rule.UnknownColumn,
			Message:   fmt.Sprintf("Unknown column '%s' on related model '%s'", columnName, shortName(relatedFQN)),
		}
	}
	return nil
}

type builderCall struct {
	line         int
	operatorLine int
	operatorCol  int
	owner        ast.Expr
}

func (r *InvalidBuilderArgRule) validateArg(method frameworklaravel.BuilderMethod, argValue string, call builderCall, startCol, endCol int, file *parser.FileNode, selected *builderColumns) *Finding {
	if argValue == "" {
		return nil
	}

	// Strip " as alias" (e.g., "products as product_count")
	argValue = frameworklaravel.WithoutAlias(argValue)

	isRelMethod := method.Names == frameworklaravel.BuilderRelations

	// `with('posts:id,title')` loads only those columns of the relation.
	if isRelMethod {
		if idx := strings.IndexByte(argValue, ':'); idx >= 0 {
			argValue = argValue[:idx]
		}
	}
	path := strings.Split(strings.TrimSpace(argValue), ".")

	// Column methods with dot-notation are join-qualified — skip
	if len(path) > 1 && !isRelMethod {
		return nil
	}
	for _, name := range path {
		if !isPlainName(name) {
			return nil
		}
	}
	checkName := path[0]

	model := r.ModelResolver(file, call.owner)
	modelFQN := model.FQN
	if modelFQN == "" {
		return nil
	}
	if isRelMethod && !r.Members.KnowsRelations(modelFQN) || !isRelMethod && !r.Members.KnowsColumns(modelFQN) {
		return nil
	}

	var msg string
	if isRelMethod {
		msg = r.unknownRelationInPath(modelFQN, path)
	} else if method.Names == frameworklaravel.BuilderDBColumns {
		if !r.Members.IsDBColumn(modelFQN, checkName) {
			short := shortName(modelFQN)
			msg = fmt.Sprintf("Unknown column '%s' on model '%s'", checkName, short)
		}
	} else {
		if !r.Members.IsColumn(modelFQN, checkName) {
			short := shortName(modelFQN)
			msg = fmt.Sprintf("Unknown column '%s' on model '%s'", checkName, short)
		}
	}

	if msg == "" {
		return nil
	}
	if !isRelMethod && (model.OtherTables || selected.mayHave(call.operatorLine, call.operatorCol, checkName)) {
		return nil
	}

	code := rule.UnknownColumn
	if isRelMethod {
		code = rule.UnknownRelation
	}

	return &Finding{
		StartLine: call.line,
		StartCol:  startCol,
		EndLine:   call.line,
		EndCol:    endCol,
		Severity:  rule.SeverityWarning,
		Code:      code,
		Message:   msg,
	}
}

// unknownRelationInPath follows a relation path such as products.reviews
// from model and describes the first name that isn't a relation of the
// model reached so far. It stops quietly at a relation whose model it can't
// tell or whose relations it doesn't all know.
func (r *InvalidBuilderArgRule) unknownRelationInPath(modelFQN string, path []string) string {
	current := modelFQN
	for i, name := range path {
		if i > 0 {
			current = r.Members.RelatedModelFQN(current, path[i-1])
			if current == "" || !r.Members.KnowsRelations(current) {
				return ""
			}
		}
		if !r.Members.IsRelation(current, name) {
			return fmt.Sprintf("Unknown relation '%s' on model '%s'", name, shortName(current))
		}
	}
	return ""
}

func shortName(fqn string) string {
	if idx := strings.LastIndex(fqn, "\\"); idx >= 0 {
		return fqn[idx+1:]
	}
	return fqn
}
