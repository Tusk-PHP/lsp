package magento

import (
	"encoding/xml"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// Layouts is what the project's layout XML says about templates: the block
// classes that render each one, so `$block` in a template can be typed as
// the block that renders it. It's read-only once loaded.
type Layouts struct {
	// blocks maps a template key (templateKey) to the block classes layout
	// XML renders it with, in the order they were first found.
	blocks map[string][]string
	// modules maps a module's folder to its name (Magento_Catalog), from
	// its etc/module.xml, for the templates under its view folder.
	modules map[string]string
}

// defaultBlockClass is the class of a layout <block> that names none.
const defaultBlockClass = `Magento\Framework\View\Element\Template`

// LayoutFiles lists the layout XML files of a Magento root: every module's
// view/<area>/layout/*.xml under app/code and vendor, and every theme's
// <Module_Name>/layout/*.xml under app/design and vendor, sorted so a load is
// the same every time.
func LayoutFiles(root string) []string {
	var files []string
	for _, pattern := range []string{
		"app/code/*/*/view/*/layout/*.xml",
		"vendor/*/*/view/*/layout/*.xml",
		"app/design/*/*/*/*_*/layout/*.xml",
		"vendor/*/*/*_*/layout/*.xml",
	} {
		matches, _ := filepath.Glob(filepath.Join(root, filepath.FromSlash(pattern)))
		files = append(files, matches...)
	}
	sort.Strings(files)
	return files
}

// moduleFiles lists the etc/module.xml of every module under app/code and
// vendor.
func moduleFiles(root string) []string {
	var files []string
	for _, pattern := range []string{"app/code/*/*/etc/module.xml", "vendor/*/*/etc/module.xml"} {
		matches, _ := filepath.Glob(filepath.Join(root, filepath.FromSlash(pattern)))
		files = append(files, matches...)
	}
	sort.Strings(files)
	return files
}

// IsLayoutFile reports whether path may be a file LoadLayouts reads: an XML
// file in a layout folder, or a module's etc/module.xml.
func IsLayoutFile(path string) bool {
	if filepath.Base(path) == "module.xml" {
		return filepath.Base(filepath.Dir(path)) == "etc"
	}
	return filepath.Ext(path) == ".xml" && filepath.Base(filepath.Dir(path)) == "layout"
}

// LayoutWatchGlobs are the file watcher globs for the files LoadLayouts
// reads.
func LayoutWatchGlobs() []string {
	return []string{"**/layout/*.xml", "**/etc/module.xml"}
}

// LoadLayouts reads the layout XML and module declarations of the Magento
// project at root. Files that can't be read or parsed contribute what was
// read before the error.
func LoadLayouts(root string) *Layouts {
	l := &Layouts{blocks: map[string][]string{}, modules: map[string]string{}}
	for _, path := range moduleFiles(root) {
		content, err := textpos.ReadText(path)
		if err != nil {
			continue
		}
		if m := moduleNamePattern.FindStringSubmatch(content); m != nil {
			l.modules[filepath.Dir(filepath.Dir(path))] = m[1]
		}
	}
	b := layoutBuilder{named: map[string][]string{}}
	for _, path := range LayoutFiles(root) {
		content, err := textpos.ReadText(path)
		if err != nil {
			continue
		}
		b.add(layoutArea(path), content)
	}
	for _, s := range b.settings {
		classes := s.classes
		if s.reference {
			classes = b.named[s.name]
		}
		for _, class := range classes {
			id := qualifiedTemplate(s.template, class)
			if id == "" {
				continue
			}
			key := templateKey(s.area, id)
			if !containsFold(l.blocks[key], class) {
				l.blocks[key] = append(l.blocks[key], class)
			}
		}
	}
	return l
}

// BlockClasses returns the classes layout XML renders the template at path
// with: the ones of the template's own area and of the base area, which
// every area reads. A template in the base area, or in a theme whose area
// can't be told, takes them from every area. Nil for a file no layout
// renders.
func (l *Layouts) BlockClasses(path string) []string {
	if l == nil {
		return nil
	}
	area, id := l.templateID(path)
	if id == "" {
		return nil
	}
	areas := []string{area, "base"}
	if area == "base" || area == "" {
		areas = []string{"frontend", "adminhtml", "base", ""}
	} else {
		areas = append(areas, "")
	}
	var classes []string
	for _, a := range areas {
		for _, class := range l.blocks[templateKey(a, id)] {
			if !containsFold(classes, class) {
				classes = append(classes, class)
			}
		}
	}
	return classes
}

// templateID is the area and id (Magento_Catalog::product/view.phtml) of a
// template file: one under a module's view/<area>/templates, or under a
// theme's <Module_Name>/templates. The area is "" for a theme whose area its
// path doesn't give.
func (l *Layouts) templateID(path string) (area, id string) {
	slashed := filepath.ToSlash(path)
	// The module's view folder is the first one followed by
	// <area>/templates: a template's own path may have a view folder too.
	for from := 0; ; {
		i := strings.Index(slashed[from:], "/view/")
		if i < 0 {
			break
		}
		i += from
		from = i + 1
		a, tpl, ok := strings.Cut(slashed[i+len("/view/"):], "/templates/")
		if !ok || strings.Contains(a, "/") {
			continue
		}
		if module := l.modules[filepath.FromSlash(slashed[:i])]; module != "" {
			return a, module + "::" + tpl
		}
	}
	parts := strings.Split(slashed, "/")
	for i := len(parts) - 2; i > 0; i-- {
		if parts[i] != "templates" || !moduleName.MatchString(parts[i-1]) {
			continue
		}
		return themeArea(parts[:i-1]), parts[i-1] + "::" + strings.Join(parts[i+1:], "/")
	}
	return "", ""
}

// themeArea is the area of a theme in app/design/<area>/…; "" elsewhere.
func themeArea(dirs []string) string {
	for i := len(dirs) - 2; i >= 0; i-- {
		if dirs[i] == "design" && i+1 < len(dirs) {
			return dirs[i+1]
		}
	}
	return ""
}

// layoutArea is the area of a layout file: view/<area>/layout in a module,
// app/design/<area>/… in a theme, and "" for a theme elsewhere.
func layoutArea(path string) string {
	dirs := strings.Split(filepath.ToSlash(filepath.Dir(path)), "/")
	if n := len(dirs); n >= 3 && dirs[n-3] == "view" {
		return dirs[n-2]
	}
	return themeArea(dirs)
}

var (
	moduleNamePattern = regexp.MustCompile(`<module\s[^>]*name\s*=\s*["']([A-Za-z0-9]+_[A-Za-z0-9]+)["']`)
	moduleName        = regexp.MustCompile(`^[A-Z][A-Za-z0-9]*_[A-Za-z0-9]+$`)
)

// templateKey keys a template id in an area.
func templateKey(area, id string) string {
	return area + "|" + strings.ToLower(id)
}

// qualifiedTemplate is a template setting with its module: one without
// Module_Name:: belongs to the module of the block class that renders it.
func qualifiedTemplate(template, class string) string {
	template = strings.TrimSpace(template)
	if template == "" {
		return ""
	}
	if strings.Contains(template, "::") {
		return template
	}
	parts := strings.SplitN(class, `\`, 3)
	if len(parts) < 3 {
		return ""
	}
	return parts[0] + "_" + parts[1] + "::" + template
}

// templateSetting is one place a layout file sets a block's template:
// a <block> with its classes, or a <referenceBlock> by the block's name.
type templateSetting struct {
	area      string
	template  string
	classes   []string
	name      string
	reference bool
}

type layoutBuilder struct {
	// named maps a block's name to its classes, for <referenceBlock>.
	named    map[string][]string
	settings []templateSetting
}

// layoutElement is an open element of a layout file and what it says.
type layoutElement struct {
	tag string
	// block is set on a <block> or <referenceBlock>: the block it opens.
	block *templateSetting
	// method is an <action>'s method; argName an <argument>'s name.
	method, argName string
}

// add reads one layout file.
func (b *layoutBuilder) add(area, content string) {
	d := xml.NewDecoder(strings.NewReader(content))
	d.Strict = false
	var stack []layoutElement
	var text strings.Builder
	// enclosingBlock is the innermost <block> or <referenceBlock> open.
	enclosingBlock := func() *templateSetting {
		for i := len(stack) - 1; i >= 0; i-- {
			if stack[i].block != nil {
				return stack[i].block
			}
		}
		return nil
	}
	for {
		tok, err := d.RawToken()
		if err == io.EOF || err != nil {
			return
		}
		switch t := tok.(type) {
		case xml.StartElement:
			el := layoutElement{tag: t.Name.Local}
			attr := func(name string) string {
				for _, a := range t.Attr {
					if a.Name.Local == name {
						return a.Value
					}
				}
				return ""
			}
			switch el.tag {
			case "block":
				class := strings.TrimPrefix(strings.TrimSpace(attr("class")), `\`)
				if class == "" {
					class = defaultBlockClass
				}
				s := &templateSetting{area: area, classes: []string{class}, name: attr("name")}
				if s.name != "" && !containsFold(b.named[s.name], class) {
					b.named[s.name] = append(b.named[s.name], class)
				}
				el.block = s
				b.setTemplate(s, attr("template"))
			case "referenceBlock":
				s := &templateSetting{area: area, name: attr("name"), reference: true}
				el.block = s
				if s.name != "" {
					b.setTemplate(s, attr("template"))
				}
			case "action":
				el.method = attr("method")
			case "argument":
				el.argName = attr("name")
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
			// <argument name="template"> sets the template when it is a
			// block's own argument (<arguments>) or setTemplate's.
			if el.tag == "argument" && el.argName == "template" && len(stack) >= 2 {
				parent, owner := stack[len(stack)-1], stack[len(stack)-2]
				own := parent.tag == "arguments" && owner.block != nil ||
					parent.tag == "action" && parent.method == "setTemplate"
				if s := enclosingBlock(); own && s != nil {
					b.setTemplate(s, text.String())
				}
			}
			text.Reset()
		}
	}
}

// setTemplate records that a block renders template.
func (b *layoutBuilder) setTemplate(s *templateSetting, template string) {
	template = strings.TrimSpace(template)
	if template == "" || !strings.HasSuffix(template, ".phtml") {
		return
	}
	setting := *s
	setting.template = template
	b.settings = append(b.settings, setting)
}
