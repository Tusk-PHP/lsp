package hover

import (
	"fmt"
	"strings"

	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// SetTwigTypes gives hover what a Symfony project's Twig templates can read.
func (p *Provider) SetTwigTypes(types *frameworksymfony.TwigTypes) {
	p.twigTypes = types
}

// maxTwigSites is how many of the places a variable gets its value hover
// lists.
const maxTwigSites = 5

// GetTwigHover answers hover in a Twig template: the property or method a
// member reads, or a variable's type and where it gets its value.
func (p *Provider) GetTwigHover(uri, source string, pos protocol.Position) *protocol.Hover {
	target, ok := p.twigTypes.TargetAt(p.engine.Resolver(), uri, source, pos)
	if !ok {
		return nil
	}
	var text string
	if len(target.Members) > 0 {
		cards := make([]string, len(target.Members))
		for i, m := range target.Members {
			cards[i] = p.formatHover(m)
		}
		text = strings.Join(cards, "\n---\n\n")
	} else {
		text = p.twigValueHover(target)
	}
	return &protocol.Hover{Contents: protocol.MarkupContent{Kind: "markdown", Value: text}, Range: &target.Range}
}

func (p *Provider) twigValueHover(target frameworksymfony.TwigTarget) string {
	typ := "mixed"
	if !target.Type.IsEmpty() {
		typ = target.Type.FullString()
	}
	var b strings.Builder
	b.WriteString("```twig\n" + target.Name + ": " + typ + "\n```\n")
	if len(target.Sites) == 0 {
		return b.String()
	}
	b.WriteString("\nGets its value from:\n")
	for i, site := range target.Sites {
		if i == maxTwigSites {
			fmt.Fprintf(&b, "\n- and %d more", len(target.Sites)-i)
			break
		}
		fmt.Fprintf(&b, "\n- `%s:%d`", p.twigTypes.Templates.Path(site.URI), site.Range.Start.Line+1)
	}
	return b.String()
}
