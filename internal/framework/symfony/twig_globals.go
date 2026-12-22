package symfony

import (
	"strconv"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// twigGlobal is a variable twig.globals gives every template: a service
// written `'@id'`, or a value of a type its YAML shows ("" when it doesn't,
// as for a container parameter).
type twigGlobal struct {
	name, service, typ string
	site               TwigSite
}

// twigAppGlobal is the variable Symfony gives every template, and its class.
const (
	twigAppGlobal   = "app"
	appVariableFQN  = `Symfony\Bridge\Twig\AppVariable`
	twigGlobalsPart = "globals"
)

// parseTwigGlobals reads the globals entry of the top-level twig key in the
// YAML file at uri.
func parseTwigGlobals(uri, content string) []twigGlobal {
	lines := twigConfigEntry(content, twigGlobalsPart)
	var globals []twigGlobal
	for i, line := range lines {
		if line.indent != lines[0].indent {
			continue // inside a global that is a list or a mapping
		}
		key, value, ok := cutYAMLKey(line.text)
		name := unquoteYAML(key)
		if !ok || !isTwigVarName(name) {
			continue
		}
		at := textpos.Position{Line: line.number, Character: line.indent + strings.Index(key, name)}
		g := twigGlobal{name: name, site: TwigSite{URI: uri, Range: textpos.Range{Start: at, End: textpos.Position{Line: at.Line, Character: at.Character + len(name)}}}}
		if value == "" && i+1 < len(lines) && lines[i+1].indent > line.indent {
			g.typ = "array"
		} else {
			g.service, g.typ = twigGlobalValue(value)
		}
		globals = append(globals, g)
	}
	return globals
}

// twigGlobalValue reads a global's value: the id of the service it is, or
// its type.
func twigGlobalValue(value string) (service, typ string) {
	text := unquoteYAML(value)
	if text != value {
		if len(value) > 0 && value[0] == '"' {
			text = strings.ReplaceAll(text, `\\`, `\`)
		}
		if id, ok := strings.CutPrefix(text, "@"); ok && !strings.HasPrefix(id, "@") {
			if strings.HasPrefix(id, "=") {
				return "", "" // an expression
			}
			return strings.TrimPrefix(id, "?"), ""
		}
		if strings.HasPrefix(text, "%") && strings.HasSuffix(text, "%") {
			return "", "" // a parameter, of any type
		}
		return "", "string"
	}
	switch text {
	case "", "~", "null":
		return "", ""
	case "true", "false":
		return "", "bool"
	}
	if _, err := strconv.Atoi(text); err == nil {
		return "", "int"
	}
	if _, err := strconv.ParseFloat(text, 64); err == nil {
		return "", "float"
	}
	switch text[0] {
	case '[', '{':
		return "", "array"
	case '%', '!', '&', '*', '|', '>':
		return "", ""
	}
	return "", "string"
}

// globals are the variables every template gets.
func (t *TwigTypes) globals() []TwigVar {
	configured := t.Templates.globals()
	vars := make([]TwigVar, 0, len(configured)+1)
	app := TwigVar{Name: twigAppGlobal, Type: resolve.ResolvedType{FQN: appVariableFQN}}
	for _, g := range configured {
		v := TwigVar{Name: g.name, Type: resolve.ResolvedType{FQN: g.typ}, Sites: []TwigSite{g.site}}
		if g.service != "" {
			v.Type.FQN = t.serviceClass(g.service)
		}
		if g.name == twigAppGlobal {
			app = v
			continue
		}
		vars = append(vars, v)
	}
	return append(vars, app)
}

// serviceClass is the class of the service id: as the container has it, or
// the class the id names.
func (t *TwigTypes) serviceClass(id string) string {
	if t.ServiceClass != nil {
		if class := t.ServiceClass(id); class != "" {
			return class
		}
	}
	if t.Index.Lookup(id) != nil {
		return id
	}
	return ""
}
