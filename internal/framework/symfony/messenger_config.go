package symfony

import (
	"regexp"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// MessengerConfig is what configuration files say about where messages go,
// read loosely: enough to tell when a message without a handler may be fine.
// AllowNoHandlers is set when a bus is configured with the
// allow_no_handlers middleware. RoutesAll is set for a `'*'` routing rule.
// Routed holds every class name a routing configuration mentions, by its
// folded fully qualified name and by its folded short name, as a PHP file's
// `Foo::class` is read without its imports.
type MessengerConfig struct {
	AllowNoHandlers bool
	RoutesAll       bool
	Routed          map[string]bool
}

var (
	qualifiedClassPattern = regexp.MustCompile(`[A-Za-z_]\w*(?:\\{1,2}[A-Za-z_]\w*)+`)
	classConstantPattern  = regexp.MustCompile(`\b([A-Za-z_]\w*)::class\b`)
	routesAllPattern      = regexp.MustCompile(`['"]\*['"]\s*(?::|=>)|routing\(\s*['"]\*['"]`)
)

// ReadMessengerConfig reads the Messenger settings content, a YAML or PHP
// configuration file, holds. ok is false when it holds none.
func ReadMessengerConfig(content string) (cfg MessengerConfig, ok bool) {
	cfg.AllowNoHandlers = strings.Contains(content, "allow_no_handlers")
	at := strings.Index(content, "routing")
	if at < 0 {
		return cfg, cfg.AllowNoHandlers
	}
	routing := content[at:]
	cfg.RoutesAll = routesAllPattern.MatchString(routing)
	cfg.Routed = make(map[string]bool)
	for _, name := range qualifiedClassPattern.FindAllString(routing, -1) {
		name = strings.TrimPrefix(strings.ReplaceAll(name, `\\`, `\`), `\`)
		cfg.Routed[symbols.FoldName(name)] = true
		cfg.Routed[symbols.FoldName(shortName(name))] = true
	}
	for _, m := range classConstantPattern.FindAllStringSubmatch(routing, -1) {
		cfg.Routed[symbols.FoldName(m[1])] = true
	}
	return cfg, true
}

// Merge adds what other says to c.
func (c *MessengerConfig) Merge(other MessengerConfig) {
	c.AllowNoHandlers = c.AllowNoHandlers || other.AllowNoHandlers
	c.RoutesAll = c.RoutesAll || other.RoutesAll
	if len(other.Routed) > 0 && c.Routed == nil {
		c.Routed = make(map[string]bool, len(other.Routed))
	}
	for name := range other.Routed {
		c.Routed[name] = true
	}
}

// MayRoute reports whether the routing configuration may send a message of
// class fqn to a transport, where a handler in another process may take it.
func (c MessengerConfig) MayRoute(fqn string) bool {
	return c.RoutesAll || c.Routed[symbols.FoldName(fqn)] || c.Routed[symbols.FoldName(shortName(fqn))]
}

func shortName(fqn string) string {
	return fqn[strings.LastIndexByte(fqn, '\\')+1:]
}
