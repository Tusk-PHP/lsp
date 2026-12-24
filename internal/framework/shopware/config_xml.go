package shopware

import (
	"encoding/json"
	"encoding/xml"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/composer"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
)

const (
	composerFile = "composer.json"
	// pluginConfigFile is the file a plugin declares its settings in, in
	// its bundle's Resources/config.
	pluginConfigFile = "config.xml"
	// coreConfigPrefix starts the keys of core's settings.
	coreConfigPrefix = "core."
	// pluginConfigInfix comes between a plugin's name and a field's in its
	// settings' keys.
	pluginConfigInfix = ".config."
	defaultFieldType  = "text"
	defaultLanguage   = "en-GB"
)

// coreConfigDirs are where core's System bundle keeps the config files its
// `core.<domain>` settings come from: among a shop's Composer packages, in
// Shopware's own repository, and in shopware/core opened on its own.
func coreConfigDirs(root string) []string {
	return []string{
		filepath.Join(composer.VendorDir(root), "shopware", "core", "System", "Resources", "config"),
		filepath.Join(root, "src", "Core", "System", "Resources", "config"),
		filepath.Join(root, "System", "Resources", "config"),
	}
}

// configSource is one config file and the prefix its fields' keys take.
type configSource struct {
	path, prefix string
}

// pluginManifest is the part of a plugin's composer.json, or of its entry
// in vendor/composer/installed.json, that locates its config.xml.
type pluginManifest struct {
	Type        string `json:"type"`
	InstallPath string `json:"install-path"`
	Extra       struct {
		PluginClass string `json:"shopware-plugin-class"`
	} `json:"extra"`
	Autoload struct {
		PSR4 map[string]json.RawMessage `json:"psr-4"`
	} `json:"autoload"`
}

func (m pluginManifest) isPlugin() bool {
	return m.Type == PluginType || m.Extra.PluginClass != ""
}

// configSources lists the config files of the project at root: the root's
// own when it is a plugin opened on its own, else those of the plugins
// under PluginDirs and of the plugins installed in vendor/, then core's.
func configSources(root string) []configSource {
	var sources []configSource
	if m, ok := readPluginManifest(filepath.Join(root, composerFile)); ok && m.isPlugin() {
		if src, ok := pluginConfigSource(root, m); ok {
			sources = append(sources, src)
		}
	}
	for _, dir := range PluginDirs {
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(dir)))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			pluginDir := filepath.Join(root, filepath.FromSlash(dir), e.Name())
			if m, ok := readPluginManifest(filepath.Join(pluginDir, composerFile)); ok && m.isPlugin() {
				if src, ok := pluginConfigSource(pluginDir, m); ok {
					sources = append(sources, src)
				}
			}
		}
	}
	sources = append(sources, vendorPluginSources(root)...)
	return append(sources, coreConfigSources(root)...)
}

func readPluginManifest(path string) (pluginManifest, bool) {
	var m pluginManifest
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &m) != nil {
		return pluginManifest{}, false
	}
	return m, true
}

// vendorPluginSources are the config files of the plugins Composer
// installed in vendor/, as vendor/composer/installed.json lists them.
func vendorPluginSources(root string) []configSource {
	installedJSON := composer.InstalledJSONPath(root)
	data, err := os.ReadFile(installedJSON)
	if err != nil {
		return nil
	}
	var installed struct {
		Packages []pluginManifest `json:"packages"`
	}
	if json.Unmarshal(data, &installed) != nil {
		return nil
	}
	var sources []configSource
	for _, m := range installed.Packages {
		if m.Type != PluginType || m.InstallPath == "" {
			continue
		}
		if src, ok := pluginConfigSource(filepath.Join(filepath.Dir(installedJSON), filepath.FromSlash(m.InstallPath)), m); ok {
			sources = append(sources, src)
		}
	}
	return sources
}

// pluginConfigSource is the config.xml of the plugin in dir, which
// Shopware reads from Resources/config in the folder of the plugin class,
// with the keys `<Plugin>.config.<name>`, Plugin being the class's short
// name.
func pluginConfigSource(dir string, m pluginManifest) (configSource, bool) {
	class := strings.TrimPrefix(m.Extra.PluginClass, `\`)
	name := ast.LastSegment(class)
	if name == "" {
		return configSource{}, false
	}
	path := filepath.Join(pluginClassDir(dir, class, m.Autoload.PSR4), "Resources", "config", pluginConfigFile)
	return configSource{path: path, prefix: name + pluginConfigInfix}, true
}

// pluginClassDir is the folder the plugin's class file is in, from the
// plugin's PSR-4 autoload; src/ when no prefix maps the class.
func pluginClassDir(dir, class string, psr4 map[string]json.RawMessage) string {
	best, bestPath, found := "", "", false
	for prefix, raw := range psr4 {
		ns := strings.Trim(prefix, `\`)
		if ns != "" && !strings.HasPrefix(class, ns+`\`) || found && len(ns) <= len(best) {
			continue
		}
		var path string
		if json.Unmarshal(raw, &path) != nil {
			var paths []string
			if json.Unmarshal(raw, &paths) != nil || len(paths) == 0 {
				continue
			}
			path = paths[0]
		}
		best, bestPath, found = ns, path, true
	}
	if !found {
		return filepath.Join(dir, "src")
	}
	rest := class
	if best != "" {
		rest = class[len(best)+1:]
	}
	sub := filepath.Dir(filepath.FromSlash(strings.ReplaceAll(rest, `\`, "/")))
	return filepath.Join(dir, filepath.FromSlash(bestPath), sub)
}

// coreConfigSources are core's config files: each XML file in the System
// bundle's Resources/config gives the domain `core.<file name>`.
func coreConfigSources(root string) []configSource {
	for _, dir := range coreConfigDirs(root) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		var sources []configSource
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !strings.HasSuffix(name, ".xml") {
				continue
			}
			sources = append(sources, configSource{path: filepath.Join(dir, name), prefix: coreConfigPrefix + strings.TrimSuffix(name, ".xml") + "."})
		}
		sort.Slice(sources, func(i, j int) bool { return sources[i].path < sources[j].path })
		return sources
	}
	return nil
}

// isCoreConfigDir reports whether dir is where core's config files are.
func isCoreConfigDir(root, dir string) bool {
	return slices.Contains(coreConfigDirs(root), dir)
}

// readConfigFile reads the fields a config file declares, each <input-field>
// and <component> in any <card>, keyed prefix + its <name>. It reports false
// when the file can't be read or isn't a <config>.
func readConfigFile(path, prefix string) ([]*ConfigField, bool) {
	content, err := textpos.ReadText(path)
	if err != nil {
		return nil, false
	}
	return parseConfigXML(content, symbols.PathToURI(path), prefix)
}

// configElement is an open element of a config file.
type configElement struct {
	tag string
	// field is set on an <input-field> or a <component>: the field it
	// declares.
	field *ConfigField
	// lang is a <label>'s language.
	lang string
	// at is the offset just past the start tag.
	at int
}

func parseConfigXML(content, uri, prefix string) ([]*ConfigField, bool) {
	lines := ast.NewLines(content)
	dec := xml.NewDecoder(strings.NewReader(content))
	dec.Strict = false
	var (
		stack  []configElement
		fields []*ConfigField
		text   strings.Builder
		// labelled tells a field whose label is already the English one.
		labelled = make(map[*ConfigField]bool)
	)
	position := func(offset int) textpos.Position {
		line, col := lines.Position(uint32(offset))
		return textpos.Position{Line: line, Character: col}
	}
	for {
		tok, err := dec.RawToken()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			el := configElement{tag: t.Name.Local, at: int(dec.InputOffset())}
			if len(stack) == 0 && el.tag != "config" {
				return nil, false
			}
			switch el.tag {
			case "input-field":
				el.field = &ConfigField{Type: attr(t, "type"), URI: uri}
				if el.field.Type == "" {
					el.field.Type = defaultFieldType
				}
			case "component":
				el.field = &ConfigField{Type: attr(t, "name"), Component: true, URI: uri}
			case "label":
				el.lang = attr(t, "lang")
			}
			stack = append(stack, el)
			text.Reset()
		case xml.CharData:
			text.Write(t)
		case xml.EndElement:
			if len(stack) == 0 {
				continue
			}
			el := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			var field *ConfigField
			if len(stack) > 0 {
				field = stack[len(stack)-1].field
			}
			raw := text.String()
			value := strings.TrimSpace(raw)
			text.Reset()
			switch {
			case el.field != nil:
				if el.field.Key != "" {
					fields = append(fields, el.field)
				}
			case field == nil:
			case el.tag == "name" && field.Key == "" && value != "":
				field.Key = prefix + value
				start := el.at + len(raw) - len(strings.TrimLeft(raw, " \t\r\n"))
				field.Range = textpos.Range{Start: position(start), End: position(start + len(value))}
			case el.tag == "label" && !labelled[field] && value != "":
				english := el.lang == "" || el.lang == defaultLanguage
				if english || field.Label == "" {
					field.Label = strings.Join(strings.Fields(value), " ")
				}
				labelled[field] = english
			case el.tag == "defaultValue":
				field.Default = value
			}
		}
	}
	return fields, true
}

func attr(t xml.StartElement, name string) string {
	for _, a := range t.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}
