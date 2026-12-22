package laravel

import (
	"regexp"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/parser/token"
)

// selectGives reports whether the call of method, with its arguments' `(` at
// open, may select a column named column. A select list it can't read may.
func selectGives(tokens []phpToken, method string, open int, column string) bool {
	switch method {
	case "select", "addselect", "selectraw", "selectsub":
	default:
		return false
	}
	closing := matchingClose(tokens, open)
	if closing < 0 {
		return false
	}
	args := tokens[open+1 : closing]
	switch method {
	case "selectraw":
		return rawArgumentGives(args, column)
	case "selectsub":
		alias, ok := onlyString(args[min(argumentEnd(args, 0)+1, len(args)):])
		return !ok || strings.EqualFold(alias, column)
	}
	return selectListGives(args, column)
}

func selectListGives(args []phpToken, column string) bool {
	for i := 0; i < len(args); i++ {
		switch t := args[i]; {
		case t.Kind == token.Comma, t.Kind == token.LeftBracket, t.Kind == token.RightBracket, t.Kind == token.New:
		case t.Kind == token.ConstantString:
			name, _ := parser.StringLiteral(t.Value)
			if kindAt(args, i+1) == token.DoubleArrow {
				if strings.EqualFold(name, column) {
					return true
				}
				i = argumentEnd(args, i+2) - 1
			} else if strings.EqualFold(selectedAs(name), column) {
				return true
			}
		case isName(t.Kind) && kindAt(args, i+1) == token.DoubleColon:
			i++
		case isName(t.Kind) && isRawExpression(t.Value) && opensCall(args, i):
			closing := matchingClose(args, i+1)
			if rawArgumentGives(args[i+2:closing], column) {
				return true
			}
			i = closing
		default:
			return true
		}
	}
	return false
}

func isRawExpression(name string) bool {
	name = token.FoldName(name[strings.LastIndexByte(name, '\\')+1:])
	return name == "raw" || name == "expression"
}

// argumentEnd is the index of the comma or closing bracket that ends the
// argument or array item starting at from, or len(args).
func argumentEnd(args []phpToken, from int) int {
	for i := from; i < len(args); i++ {
		switch args[i].Kind {
		case token.Comma, token.RightBracket:
			return i
		}
		if closing := matchingClose(args, i); closing > 0 {
			i = closing
		}
	}
	return len(args)
}

func onlyString(args []phpToken) (string, bool) {
	if len(args) == 0 || args[0].Kind != token.ConstantString || argumentEnd(args, 0) != 1 {
		return "", false
	}
	return parser.StringLiteral(args[0].Value)
}

// selectedAs is the name select() gives a column under when that isn't the
// name it was asked by: its alias, or the last part of `table.column` and
// `column->path`. It is "" for a bare column.
func selectedAs(name string) string {
	if m := sqlAlias.FindStringSubmatch(name); m != nil {
		return m[1]
	}
	if i := strings.LastIndexAny(name, ".>"); i >= 0 {
		return name[i+1:]
	}
	return ""
}

var (
	sqlAlias  = regexp.MustCompile("(?is)\\sas\\s+[`\"\\[]?(\\w+)[`\"\\]]?\\s*$")
	sqlColumn = regexp.MustCompile("^(?:[`\"\\[]?\\w+[`\"\\]]?\\.)*(?:[`\"\\[]?(\\w+)[`\"\\]]?|\\*)$")
)

// rawArgumentGives reads the first of args as SQL's select list.
func rawArgumentGives(args []phpToken, column string) bool {
	sql, ok := onlyString(args)
	if !ok {
		return true
	}
	items, ok := splitSQLList(sql)
	if !ok {
		return true
	}
	for _, item := range items {
		m := sqlAlias.FindStringSubmatch(item)
		if m == nil {
			m = sqlColumn.FindStringSubmatch(item)
		}
		if m == nil || strings.EqualFold(m[1], column) {
			return true
		}
	}
	return false
}

// splitSQLList splits sql at the commas outside parentheses and quotes.
func splitSQLList(sql string) ([]string, bool) {
	var items []string
	depth, start := 0, 0
	quote := byte(0)
	for i := 0; i < len(sql); i++ {
		switch c := sql[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"' || c == '`':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			if depth--; depth < 0 {
				return nil, false
			}
		case c == ',' && depth == 0:
			items = append(items, strings.TrimSpace(sql[start:i]))
			start = i + 1
		}
	}
	return append(items, strings.TrimSpace(sql[start:])), depth == 0 && quote == 0
}
