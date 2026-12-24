package magento

import (
	"encoding/xml"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/composer"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

// DIConfig is what the project's di.xml files say about classes: the class
// Magento's object manager gives for an interface (<preference>), and every
// place a class is named, so references to a plugin or a type that is only
// wired in di.xml find that wiring. It's read-only once loaded.
type DIConfig struct {
	// preferences maps a lower-cased interface or class name to the classes
	// preferred for it, the most general first: app/etc/di.xml, then the
	// modules' global etc/di.xml, then their area etc/<area>/di.xml.
	preferences map[string][]string
	// mentions maps a lower-cased class name to where di.xml names it.
	mentions map[string][]Mention
	// virtualTypes maps a lower-cased virtual type's name to the type it
	// is made from, which may be another virtual type.
	virtualTypes map[string]string
}

// Mention is where a di.xml file names a class: Line and Col (a byte
// column) start the name, which is Len bytes long.
type Mention struct {
	Path      string
	Line, Col int
	Len       int
}

// Preference ranks, most general first.
const (
	rankApp = iota
	rankModule
	rankArea
)

// DIFiles lists the di.xml files of a Magento root: app/etc/di.xml and the
// global and area di.xml of every module under app/code and vendor, sorted
// so a load is the same every time.
func DIFiles(root string) []string {
	return moduleGlobs(root, []string{
		"app/etc/di.xml",
		"app/code/*/*/etc/di.xml",
		"app/code/*/*/etc/*/di.xml",
	}, []string{
		"*/*/etc/di.xml",
		"*/*/etc/*/di.xml",
	})
}

// moduleGlobs lists the files that match one of own, patterns from the root,
// or one of packages, patterns from the folder Composer installs packages in,
// sorted.
func moduleGlobs(root string, own, packages []string) []string {
	var files []string
	add := func(dir string, patterns []string) {
		for _, pattern := range patterns {
			matches, _ := filepath.Glob(filepath.Join(dir, filepath.FromSlash(pattern)))
			files = append(files, matches...)
		}
	}
	add(root, own)
	add(composer.VendorDir(root), packages)
	sort.Strings(files)
	return files
}

// IsDIFile reports whether path may be a di.xml file LoadDI reads: one
// named di.xml in an etc folder or an area folder of one.
func IsDIFile(path string) bool {
	dir := filepath.Dir(path)
	return filepath.Base(path) == "di.xml" && (filepath.Base(dir) == "etc" || filepath.Base(filepath.Dir(dir)) == "etc")
}

// LoadDI reads every di.xml of the Magento project at root. Files that can't
// be read or parsed contribute what was read before the error.
func LoadDI(root string) *DIConfig {
	b := newDIBuilder()
	for _, path := range DIFiles(root) {
		content, err := textpos.ReadText(path)
		if err != nil {
			continue
		}
		b.add(path, rankOf(root, path), content)
	}
	return b.config()
}

// rankOf is how general a di.xml file's preferences are.
func rankOf(root, path string) int {
	rel, err := filepath.Rel(root, path)
	if err == nil && filepath.ToSlash(rel) == "app/etc/di.xml" {
		return rankApp
	}
	if filepath.Base(filepath.Dir(path)) == "etc" {
		return rankModule
	}
	return rankArea
}

// Preferences returns the classes preferred for an interface or class, the
// most general first; nil for none.
func (c *DIConfig) Preferences(fqn string) []string {
	if c == nil {
		return nil
	}
	return c.preferences[token.FoldName(strings.TrimPrefix(fqn, `\`))]
}

// ConcreteType is the class a virtual type is made from, following virtual
// types made from other virtual types; name itself when it isn't a virtual
// type.
func (c *DIConfig) ConcreteType(name string) string {
	name = strings.TrimPrefix(name, `\`)
	if c == nil {
		return name
	}
	for range 16 {
		next, ok := c.virtualTypes[token.FoldName(name)]
		if !ok {
			return name
		}
		name = next
	}
	return name
}

// Mentions returns where the di.xml files name a class.
func (c *DIConfig) Mentions(fqn string) []Mention {
	if c == nil {
		return nil
	}
	return c.mentions[token.FoldName(strings.TrimPrefix(fqn, `\`))]
}

type rankedPreference struct {
	rank  int
	class string
}

type diBuilder struct {
	preferences  map[string][]rankedPreference
	mentions     map[string][]Mention
	virtualTypes map[string]string
}

func newDIBuilder() *diBuilder {
	return &diBuilder{preferences: map[string][]rankedPreference{}, mentions: map[string][]Mention{}, virtualTypes: map[string]string{}}
}

func (b *diBuilder) config() *DIConfig {
	c := &DIConfig{preferences: make(map[string][]string, len(b.preferences)), mentions: b.mentions, virtualTypes: b.virtualTypes}
	for key, prefs := range b.preferences {
		sort.SliceStable(prefs, func(i, j int) bool { return prefs[i].rank < prefs[j].rank })
		var classes []string
		for _, p := range prefs {
			if !containsFold(classes, p.class) {
				classes = append(classes, p.class)
			}
		}
		c.preferences[key] = classes
	}
	return c
}

func containsFold(list []string, s string) bool {
	for _, v := range list {
		if token.EqualFold(v, s) {
			return true
		}
	}
	return false
}

// attrPattern finds an attribute's name and the quote its value opens with.
var attrPattern = regexp.MustCompile(`([\w:.-]+)\s*=\s*(["'])`)

// add reads one di.xml file.
func (b *diBuilder) add(path string, rank int, content string) {
	lines := newLineIndex(content)
	mention := func(name string, offset int) {
		class := className(name)
		if class == "" {
			return
		}
		line, col := lines.position(offset + strings.Index(name, class))
		key := token.FoldName(class)
		b.mentions[key] = append(b.mentions[key], Mention{Path: path, Line: line, Col: col, Len: len(class)})
	}

	d := xml.NewDecoder(strings.NewReader(content))
	d.Strict = false
	// objectText is set inside <argument xsi:type="object"> or <item
	// xsi:type="object">, whose text is a class name.
	objectText := false
	for {
		start := int(d.InputOffset())
		tok, err := d.RawToken()
		if err == io.EOF || err != nil {
			return
		}
		end := int(d.InputOffset())
		switch t := tok.(type) {
		case xml.StartElement:
			objectText = false
			attrs := attributeOffsets(content[start:end], start)
			value := func(name string) (string, int) {
				for _, a := range t.Attr {
					if a.Name.Local == name {
						return a.Value, attrs[name]
					}
				}
				return "", -1
			}
			switch t.Name.Local {
			case "preference":
				forName, forAt := value("for")
				typeName, typeAt := value("type")
				if forAt >= 0 {
					mention(forName, forAt)
				}
				if typeAt >= 0 {
					mention(typeName, typeAt)
				}
				if f, ty := className(forName), className(typeName); f != "" && ty != "" {
					key := token.FoldName(f)
					b.preferences[key] = append(b.preferences[key], rankedPreference{rank: rank, class: ty})
				}
			case "type":
				if name, at := value("name"); at >= 0 {
					mention(name, at)
				}
			case "plugin", "virtualType":
				if name, at := value("type"); at >= 0 {
					mention(name, at)
				}
				if t.Name.Local == "virtualType" {
					name, _ := value("name")
					typeName, _ := value("type")
					name, typeName = strings.TrimPrefix(strings.TrimSpace(name), `\`), strings.TrimPrefix(strings.TrimSpace(typeName), `\`)
					if name != "" && typeName != "" {
						b.virtualTypes[token.FoldName(name)] = typeName
					}
				}
			case "argument", "item":
				if kind, _ := value("type"); kind == "object" {
					objectText = true
				}
			}
		case xml.CharData:
			if objectText {
				if text := string(t); strings.TrimSpace(text) != "" {
					mention(text, start)
				}
			}
		case xml.EndElement:
			objectText = false
		}
	}
}

// attributeOffsets maps each attribute's local name in a start tag to the
// offset its value starts at; base is the tag's offset in the file.
func attributeOffsets(tag string, base int) map[string]int {
	out := make(map[string]int)
	for _, m := range attrPattern.FindAllStringSubmatchIndex(tag, -1) {
		name := tag[m[2]:m[3]]
		if i := strings.IndexByte(name, ':'); i >= 0 {
			name = name[i+1:]
		}
		if _, seen := out[name]; !seen {
			out[name] = base + m[5]
		}
	}
	return out
}

// className is the class a di.xml value names, without a leading backslash
// or the surrounding space; "" when it isn't a class name: a virtual type's
// name has no backslash, and Magento's class names always do.
func className(value string) string {
	name := strings.TrimPrefix(strings.TrimSpace(value), `\`)
	if !strings.Contains(name, `\`) {
		return ""
	}
	for _, part := range strings.Split(name, `\`) {
		if !isIdentifier(part) {
			return ""
		}
	}
	return name
}

func isIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80 || i > 0 && c >= '0' && c <= '9' {
			continue
		}
		return false
	}
	return true
}

// lineIndex turns byte offsets into zero-based lines and byte columns.
type lineIndex []int

func newLineIndex(content string) lineIndex {
	starts := lineIndex{0}
	for i := 0; i < len(content); i++ {
		if content[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

func (l lineIndex) position(offset int) (line, col int) {
	line = sort.Search(len(l), func(i int) bool { return l[i] > offset }) - 1
	return line, offset - l[line]
}
