package container

import (
	"cmp"
	"encoding/xml"
	"path/filepath"
	"strconv"
	"strings"

	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
)

// Symfony's XML service configuration, which bundles for Symfony 7.3 and
// older and Shopware 6 plugins (services.xml) still use. Symfony 7.4
// deprecated it and 8.0 removed it, so this reads what existing code has and
// no more than the YAML reader does: services (class, alias, parent, shared,
// tags, the services passed as constructor arguments), parameters and
// prototypes, by environment (<when env>). <defaults> change no binding, so
// they aren't read. A file whose root isn't
// <container> (routing, Doctrine mapping, validation) is no service file.

// parseSymfonyServicesXML reads one services XML file.
func (ca *ContainerAnalyzer) parseSymfonyServicesXML(path, content string, phase sourcePhase) []part {
	type section struct {
		when   when
		defs   serviceDefinitions
		params parameterDefinitions
	}
	sections := []section{{}}
	at := 0
	lines := ast.NewLines(content)
	dec := xml.NewDecoder(strings.NewReader(content))
	dec.Strict = false
	var (
		stack   []string
		current = -1 // the <service> being read, in sections[at].defs
	)
	for {
		offset := dec.InputOffset()
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local
			parent := ""
			if len(stack) > 0 {
				parent = stack[len(stack)-1]
			}
			stack = append(stack, name)
			if len(stack) == 1 && name != "container" {
				return nil
			}
			line, col := lines.Position(uint32(offset))
			pos := textpos.Position{Line: line, Character: col}
			switch {
			case name == "when" && parent == "container":
				if env := xmlAttr(t, "env"); env != "" {
					sections = append(sections, section{when: onlyIn(env)})
					at = len(sections) - 1
				}
			case name == "service" && parent == "services":
				current = -1
				id := xmlAttr(t, "id")
				if !shouldTrackSymfonyServiceID(id) {
					continue
				}
				def := serviceDefinition{id: id, source: path, at: pos, class: xmlAttr(t, "class"), parent: xmlAttr(t, "parent")}
				if alias := xmlAttr(t, "alias"); alias != "" {
					def.setAlias(alias)
				}
				switch xmlAttr(t, "shared") {
				case "true":
					def.sharing = sharingShared
				case "false":
					def.sharing = sharingUnshared
				}
				sections[at].defs = append(sections[at].defs, def)
				current = len(sections[at].defs) - 1
			case name == "prototype" && parent == "services":
				current = -1
				sections[at].defs = append(sections[at].defs, ca.xmlPrototype(path, pos, xmlAttr(t, "namespace"), xmlAttr(t, "resource"))...)
			case name == "argument" && parent == "service" && current >= 0:
				def := &sections[at].defs[current]
				key := cmp.Or(xmlAttr(t, "key"), xmlAttr(t, "index"))
				if key == "" {
					key = strconv.Itoa(def.argCount)
					def.argCount++
				}
				if xmlAttr(t, "type") == "service" {
					def.setArgument(key, xmlAttr(t, "id"))
				}
			case name == "tag" && parent == "service" && current >= 0:
				def := &sections[at].defs[current]
				tag := xmlAttr(t, "name")
				if tag == "" {
					continue
				}
				def.tags = append(def.tags, tag)
				if tag == frameworksymfony.HandlerTag {
					def.handlerTags = append(def.handlerTags, handlerTag{handles: xmlAttr(t, "handles"), method: xmlAttr(t, "method"), at: pos})
				}
			case name == "parameter" && parent == "parameters":
				if key := xmlAttr(t, "key"); key != "" {
					value, _ := xmlText(dec)
					stack = stack[:len(stack)-1]
					sections[at].params = append(sections[at].params, newParameter(path, key, yamlParameterValue(value), pos, len(key)))
				}
			}
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			switch t.Name.Local {
			case "service":
				current = -1
			case "when":
				at = 0
			}
		}
	}
	parts := make([]part, 0, len(sections))
	for _, s := range sections {
		if len(s.defs) > 0 {
			parts = append(parts, part{phase: phase, when: s.when, contribution: s.defs})
		}
		if len(s.params) > 0 {
			parts = append(parts, part{phase: phase, when: s.when, contribution: s.params})
		}
		if tags := handlerTagsOf(path, s.defs); len(tags) > 0 {
			parts = append(parts, part{phase: phase, when: s.when, contribution: tags})
		}
	}
	return parts
}

// xmlPrototype registers each indexed class of namespace under resource, a
// path relative to the file that may end in a glob, as a service named after
// it, the way <prototype namespace resource> does. Interfaces, traits and
// abstract classes aren't services. Classes the resource's exclude names are
// registered too: binding a class nothing asks for does no harm.
func (ca *ContainerAnalyzer) xmlPrototype(path string, at textpos.Position, namespace, resource string) serviceDefinitions {
	namespace = strings.TrimPrefix(namespace, `\`)
	if namespace == "" || resource == "" {
		return nil
	}
	if i := strings.IndexAny(resource, "*{["); i >= 0 {
		resource = resource[:i]
	}
	dir := filepath.Clean(filepath.Join(filepath.Dir(path), filepath.FromSlash(resource)))
	var defs serviceDefinitions
	for _, uri := range ca.index.FilesUnder(dir) {
		for _, sym := range ca.index.GetFileSymbols(uri) {
			if sym.Kind != symbols.KindClass || sym.IsAbstract() || !strings.HasPrefix(sym.FQN, namespace) {
				continue
			}
			defs = append(defs, serviceDefinition{id: sym.FQN, class: sym.FQN, source: path, at: at})
		}
	}
	return defs
}

func xmlAttr(t xml.StartElement, name string) string {
	for _, a := range t.Attr {
		if a.Name.Local == name {
			return strings.TrimSpace(a.Value)
		}
	}
	return ""
}

// xmlText reads the text of the element just started, up to its end.
func xmlText(dec *xml.Decoder) (string, error) {
	var b strings.Builder
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return b.String(), err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
		case xml.EndElement:
			depth--
		case xml.CharData:
			if depth == 1 {
				b.Write(t)
			}
		}
	}
	return strings.TrimSpace(b.String()), nil
}
