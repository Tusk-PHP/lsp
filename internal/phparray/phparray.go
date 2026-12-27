// Package phparray provides shared utilities for parsing PHP array literals
// into structured shape fields. Used by completion, hover, and models packages.
package phparray

import (
	"strings"

	"github.com/Tusk-PHP/parser/token"

	"github.com/Tusk-PHP/lsp/internal/types"
)

// ParseLiteralToShape parses a PHP array literal string (e.g. "['key' => 'value']")
// into ShapeFields, preserving nested structure.
func ParseLiteralToShape(arrayText string) []types.ShapeExprField {
	arrayText = strings.TrimSpace(arrayText)
	if len(arrayText) < 2 || arrayText[0] != '[' || arrayText[len(arrayText)-1] != ']' {
		return nil
	}
	return ParseLiteralEntries(arrayText[1 : len(arrayText)-1])
}

// ParseLiteralEntries parses comma-separated 'key' => value entries,
// respecting nested brackets, strings, and parentheses.
func ParseLiteralEntries(content string) []types.ShapeExprField {
	var fields []types.ShapeExprField
	depth := 0
	inString := byte(0)
	start := 0
	for i := 0; i < len(content); i++ {
		ch := content[i]
		if inString != 0 {
			if ch == inString && (i == 0 || content[i-1] != '\\') {
				inString = 0
			}
			continue
		}
		switch ch {
		case '\'', '"':
			inString = ch
		case '[', '(':
			depth++
		case ']', ')':
			depth--
		case ',':
			if depth == 0 {
				if f := ParseLiteralEntry(content[start:i]); f != nil {
					fields = append(fields, *f)
				}
				start = i + 1
			}
		}
	}
	if start < len(content) {
		if f := ParseLiteralEntry(content[start:]); f != nil {
			fields = append(fields, *f)
		}
	}
	return fields
}

// ParseLiteralEntry parses a single "'key' => value" entry into a ShapeField.
func ParseLiteralEntry(entry string) *types.ShapeExprField {
	entry = strings.TrimSpace(entry)
	if entry == "" {
		return nil
	}
	arrowIdx := -1
	depth := 0
	inString := byte(0)
	for i := 0; i < len(entry)-1; i++ {
		ch := entry[i]
		if inString != 0 {
			if ch == inString && (i == 0 || entry[i-1] != '\\') {
				inString = 0
			}
			continue
		}
		switch ch {
		case '\'', '"':
			inString = ch
		case '[', '(':
			depth++
		case ']', ')':
			depth--
		case '=':
			if depth == 0 && i+1 < len(entry) && entry[i+1] == '>' {
				arrowIdx = i
				goto found
			}
		}
	}
found:
	if arrowIdx < 0 {
		return nil
	}
	keyPart := strings.TrimSpace(entry[:arrowIdx])
	valuePart := strings.TrimSpace(entry[arrowIdx+2:])
	if len(keyPart) >= 2 && (keyPart[0] == '\'' || keyPart[0] == '"') && keyPart[len(keyPart)-1] == keyPart[0] {
		keyPart = keyPart[1 : len(keyPart)-1]
	} else {
		return nil
	}
	valueType := InferValueType(valuePart)
	return &types.ShapeExprField{Key: keyPart, Type: valueType}
}

// InferValueType infers the type of a literal value expression: a shape for a
// nested array with string keys.
func InferValueType(value string) types.TypeExpr {
	value = strings.TrimSpace(value)
	value = strings.TrimSuffix(value, ",")
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "[") {
		if nested := ParseLiteralToShape(value); len(nested) > 0 {
			return types.TypeExpr{Kind: types.TypeKindShape, Name: "array", ShapeFields: nested}
		}
	}
	return *types.Share(literalTypeName(value)).Expr()
}

func literalTypeName(value string) string {
	switch {
	case value == "":
		return "mixed"
	case value[0] == '[':
		return "array"
	case len(value) >= 2 && (value[0] == '\'' || value[0] == '"'):
		return "string"
	}
	switch token.FoldName(value) {
	case "true", "false":
		return "bool"
	case "null":
		return "null"
	}
	if value[0] >= '0' && value[0] <= '9' || value[0] == '-' {
		if strings.ContainsAny(value, ".eE") {
			return "float"
		}
		return "int"
	}
	return "mixed"
}

// CollectReturnArray collects an array literal from a PHP return statement,
// skipping block comments (/* ... */) and line comments (// ...).
func CollectReturnArray(lines []string, startLine int) string {
	var sb strings.Builder
	depth := 0
	started := false
	inBlockComment := false
	inString := byte(0)

	for i := startLine; i < len(lines) && i < startLine+500; i++ {
		line := lines[i]
		for j := 0; j < len(line); j++ {
			ch := line[j]

			if inBlockComment {
				if ch == '*' && j+1 < len(line) && line[j+1] == '/' {
					inBlockComment = false
					j++
				}
				continue
			}

			if inString != 0 {
				if ch == inString && (j == 0 || line[j-1] != '\\') {
					inString = 0
				}
				if started {
					sb.WriteByte(ch)
				}
				continue
			}

			if ch == '/' && j+1 < len(line) {
				if line[j+1] == '/' {
					break
				}
				if line[j+1] == '*' {
					inBlockComment = true
					j++
					continue
				}
			}

			switch ch {
			case '\'', '"':
				inString = ch
				if started {
					sb.WriteByte(ch)
				}
			case '[':
				depth++
				started = true
				sb.WriteByte(ch)
			case ']':
				if started {
					depth--
					sb.WriteByte(ch)
					if depth == 0 {
						return sb.String()
					}
				}
			default:
				if started {
					sb.WriteByte(ch)
				}
			}
		}
		if started {
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}
