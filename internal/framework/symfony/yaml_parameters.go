package symfony

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// IsConfigYAML reports whether uri (or a path) is a YAML file in a config
// directory, as the container reads: the app's config/**/*.yaml and a
// bundle's Resources/config.
func IsConfigYAML(uri string) bool {
	return indexing.IsYAML(uri) && strings.Contains(strings.ReplaceAll(uri, `\`, "/"), "/config/")
}

// YAMLParameterIn reads the parameter reference at pos in a YAML document,
// as YAMLParameterAt does for its line.
func YAMLParameterIn(source string, pos textpos.Position) (*ParameterContext, bool) {
	for line := 0; line < pos.Line; line++ {
		i := strings.IndexByte(source, '\n')
		if i < 0 {
			return nil, false
		}
		source = source[i+1:]
	}
	if i := strings.IndexByte(source, '\n'); i >= 0 {
		source = source[:i]
	}
	return YAMLParameterAt(source, pos.Character)
}

// YAMLParameterAt reads the `%name%` or `%env(NAME)%` reference at byte
// column col of a YAML line, in a quoted or plain scalar. It follows the
// container's own rule: `%%` is a literal percent sign, and a name runs to
// the next `%` with no whitespace in it. A comment, or a scalar with no
// reference at col, gives false.
func YAMLParameterAt(line string, col int) (*ParameterContext, bool) {
	line = strings.TrimSuffix(line, "\r")
	if col < 0 || col > len(line) {
		return nil, false
	}
	var quote byte
	start := 0 // start of the scalar being read
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch quote {
		case '\'':
			if c != '\'' {
				continue
			}
			if i+1 < len(line) && line[i+1] == '\'' {
				i++
				continue
			}
		case '"':
			if c == '\\' {
				i++
				continue
			}
			if c != '"' {
				continue
			}
		default:
			opensQuote := (c == '\'' || c == '"') && (i == 0 || strings.IndexByte(" \t[{,", line[i-1]) >= 0)
			isComment := c == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t')
			if !opensQuote && !isComment {
				continue
			}
			if col >= start && col <= i {
				return referenceAt(line[:i], start, col)
			}
			if isComment {
				return nil, false
			}
			quote, start = c, i+1
			continue
		}
		// The closing quote of a quoted scalar.
		if col >= start && col <= i {
			return referenceAt(line[:i], start, col)
		}
		quote, start = 0, i+1
	}
	return referenceAt(line, start, col)
}

// referenceAt finds the reference in scalar[start:] whose name col is in.
func referenceAt(scalar string, start, col int) (*ParameterContext, bool) {
	if col < start {
		return nil, false
	}
	for i := start; i < len(scalar); i++ {
		if scalar[i] != '%' {
			continue
		}
		if i+1 < len(scalar) && scalar[i+1] == '%' {
			i++
			continue
		}
		j := i + 1
		for j < len(scalar) && scalar[j] != '%' && scalar[j] != ' ' && scalar[j] != '\t' {
			j++
		}
		closed := j < len(scalar) && scalar[j] == '%'
		if col > i && col <= j {
			return yamlReference(scalar[i+1:j], col-i-1, closed)
		}
		if closed {
			i = j
		} else {
			i = j - 1
		}
	}
	return nil, false
}

// yamlReference reads name, the text between a reference's `%`s, with the
// cursor at offset in it. closed tells whether the closing `%` is there.
func yamlReference(name string, offset int, closed bool) (*ParameterContext, bool) {
	partial := name[:offset]
	inner, isEnv := strings.CutPrefix(name, "env(")
	if !isEnv || offset < len("env(") {
		ctx := &ParameterContext{Kind: ParameterContainer, Name: name, Partial: partial}
		if !closed {
			ctx.Close = parameterDelimiter
		}
		return ctx, true
	}
	partial = partial[len("env("):]
	if strings.Contains(partial, ")") {
		return nil, false
	}
	envName, _, hasParen := strings.Cut(inner, ")")
	ctx := &ParameterContext{
		Kind:    ParameterEnv,
		Name:    envName[strings.LastIndexByte(envName, ':')+1:],
		Partial: partial[strings.LastIndexByte(partial, ':')+1:],
	}
	switch {
	case !hasParen && closed:
		ctx.Close = ")"
	case !hasParen:
		ctx.Close = envReferenceSuffix
	}
	return ctx, true
}
