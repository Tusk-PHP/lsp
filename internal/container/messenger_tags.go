package container

import (
	"regexp"
	"strings"

	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// A Symfony app registers Messenger handlers in service configuration too,
// with the messenger.message_handler tag, and its Messenger configuration
// can route messages to transports or let buses take messages no handler
// takes. The container reads both from the files it already parses.

// handlerTag is a messenger.message_handler tag on a service definition:
// its `handles` and `method` options and where it is. unknown is set when
// the tag's options can't be read.
type handlerTag struct {
	handles string
	method  string
	at      textpos.Position
	unknown bool
}

// messageHandlerTags are the handlers one file registers with tags.
type messageHandlerTags []configuredTag

// configuredTag is a tagged handler and the parent service its class may
// come from.
type configuredTag struct {
	handler frameworksymfony.ConfiguredHandler
	parent  string
}

func (tags messageHandlerTags) apply(set *bindingSet) {
	set.pendingTags = append(set.pendingTags, tags...)
}

// messengerSettings is the Messenger configuration one file holds.
type messengerSettings frameworksymfony.MessengerConfig

func (s messengerSettings) apply(set *bindingSet) {
	set.messenger.Merge(frameworksymfony.MessengerConfig(s))
}

// resolveHandlerTags gives a tagged service without a class of its own its
// parent's class, once every definition is known.
func (set *bindingSet) resolveHandlerTags() {
	for _, t := range set.pendingTags {
		h := t.handler
		if h.Class == "" && !h.Unknown {
			if parent := set.bindings[t.parent]; t.parent != "" && parent != nil && isClassName(parent.Concrete) {
				h.Class = strings.TrimPrefix(parent.Concrete, `\`)
			} else if h.Handles == "" {
				h.Unknown = true
			}
		}
		set.handlerTags = append(set.handlerTags, h)
	}
	set.pendingTags = nil
}

// MessageHandlerTags returns the Messenger handlers service configuration
// registers with the messenger.message_handler tag, and what the Messenger
// configuration says. The slice is shared: don't modify it.
func (ca *ContainerAnalyzer) MessageHandlerTags() ([]frameworksymfony.ConfiguredHandler, frameworksymfony.MessengerConfig) {
	if ca == nil {
		return nil, frameworksymfony.MessengerConfig{}
	}
	set := ca.view.Load()
	return set.handlerTags, set.messenger
}

// Analyzed reports whether the configuration has been read once.
func (ca *ContainerAnalyzer) Analyzed() bool {
	return ca != nil && ca.analyzed.Load()
}

func isClassName(s string) bool {
	return strings.Contains(s, `\`) && !strings.HasSuffix(s, `\`) && !strings.ContainsAny(s, " %@")
}

// handlerTagPattern finds the handler tag's name, but not a service id
// that contains it, such as mailer.messenger.message_handler.
var handlerTagPattern = regexp.MustCompile(`(?:^|[^\w.])messenger\.message_handler(?:$|[^\w.])`)

// withMessenger adds to the parts read from a Symfony file what it says
// about Messenger: its settings, and an unknown handler when it names the
// handler tag more often than its parts register handlers, as for a tag on
// an _instanceof rule or one added in code.
func withMessenger(path, content string, phase sourcePhase, parts []part) []part {
	if !strings.Contains(content, "messenger") {
		return parts
	}
	read := 0
	for _, p := range parts {
		if tags, ok := p.contribution.(messageHandlerTags); ok {
			read += len(tags)
		}
	}
	if len(handlerTagPattern.FindAllStringIndex(content, -1)) > read {
		unknown := frameworksymfony.ConfiguredHandler{URI: symbols.PathToURI(path), Unknown: true}
		parts = append(parts, part{phase: phase, contribution: messageHandlerTags{{handler: unknown}}})
	}
	if cfg, ok := frameworksymfony.ReadMessengerConfig(content); ok {
		parts = append(parts, part{phase: phase, contribution: messengerSettings(cfg)})
	}
	return parts
}

// handlerTagsOf turns a file's tagged service definitions into handlers.
func handlerTagsOf(path string, defs []serviceDefinition) messageHandlerTags {
	var tags messageHandlerTags
	uri := symbols.PathToURI(path)
	for _, d := range defs {
		class := d.class
		if class == "" && isClassName(d.id) {
			class = d.id
		}
		for _, t := range d.handlerTags {
			tags = append(tags, configuredTag{
				handler: frameworksymfony.ConfiguredHandler{
					Class:   strings.TrimPrefix(class, `\`),
					Method:  t.method,
					Handles: strings.TrimPrefix(t.handles, `\`),
					URI:     uri,
					Range:   textpos.Range{Start: t.at, End: t.at},
					Unknown: t.unknown,
				},
				parent: d.parent,
			})
		}
	}
	return tags
}

// yamlHandlerTag reads a YAML tag that may name the handler tag: a list
// item such as `messenger.message_handler` or
// `{ name: messenger.message_handler, handles: App\Foo }`. A multi-line item
// (`- name: messenger.message_handler` with its options below) is unknown.
func yamlHandlerTag(item string, at textpos.Position) (handlerTag, bool) {
	if !strings.Contains(item, frameworksymfony.HandlerTag) {
		return handlerTag{}, false
	}
	t := handlerTag{at: at}
	switch {
	case strings.HasPrefix(item, "{"):
		t.handles = inlineYAMLMapValue(item, "handles")
		t.method = inlineYAMLMapValue(item, "method")
	case normalizeYAMLScalar(item) != frameworksymfony.HandlerTag:
		t.unknown = true
	}
	return t, true
}

// inlineYAMLMapValue is the value of key in an inline YAML mapping such as
// `{ name: x, handles: App\Foo }`, or "".
func inlineYAMLMapValue(s, key string) string {
	for _, field := range strings.Split(strings.Trim(s, "{} "), ",") {
		k, v, ok := strings.Cut(field, ":")
		if ok && strings.TrimSpace(k) == key {
			return normalizeYAMLScalar(v)
		}
	}
	return ""
}

// phpHandlerTags reads `->tag('messenger.message_handler', [...])` calls on
// a `->set()` chain: the service's class from set() or class(), its parent
// from parent(), and the handles and method options. A tag elsewhere, such
// as on instanceof() or load(), is unknown.
func (c configCalls) phpHandlerTags(path string) messageHandlerTags {
	var defs []serviceDefinition
	for _, call := range c.named("tag") {
		if len(call.args) == 0 {
			continue
		}
		if name, ok := ast.StringValue(call.args[0].Value, c.src); !ok || name != frameworksymfony.HandlerTag {
			continue
		}
		t := handlerTag{at: c.position(call.args[0])}
		d, ok := c.taggedService(call.owner)
		t.unknown = !ok
		if len(call.args) > 1 {
			options, isArray := call.args[1].Value.(*ast.Array)
			t.unknown = t.unknown || !isArray
			for _, item := range arrayItems(options) {
				key, _ := ast.StringValue(item.Key, c.src)
				switch key {
				case "handles":
					t.handles = c.serviceName(item.Value)
					t.unknown = t.unknown || t.handles == ""
				case "method":
					var isString bool
					t.method, isString = ast.StringValue(item.Value, c.src)
					t.unknown = t.unknown || !isString
				}
			}
		}
		d.handlerTags = []handlerTag{t}
		defs = append(defs, d)
	}
	return handlerTagsOf(path, defs)
}

func arrayItems(a *ast.Array) []*ast.ArrayItem {
	if a == nil {
		return nil
	}
	items := make([]*ast.ArrayItem, 0, len(a.Items))
	for _, item := range a.Items {
		if item != nil && item.Key != nil {
			items = append(items, item)
		}
	}
	return items
}

// taggedService walks a configurator chain down from a tag() call to the
// set() call it is on, collecting the class and parent the chain names.
func (c configCalls) taggedService(e ast.Expr) (serviceDefinition, bool) {
	var d serviceDefinition
	for {
		call, ok := e.(*ast.MethodCall)
		if !ok {
			return d, false
		}
		name, ok := call.Name.(*ast.IdentifierExpr)
		if !ok {
			return d, false
		}
		var args []*ast.Arg
		if call.Args != nil {
			args = call.Args.Args
		}
		switch token.FoldName(c.text(name)) {
		case "set":
			if len(args) == 0 {
				return d, false
			}
			d.id = c.serviceName(args[0].Value)
			if d.class == "" && len(args) > 1 {
				d.class = c.serviceName(args[1].Value)
			}
			return d, d.id != ""
		case "class":
			if d.class == "" && len(args) > 0 {
				d.class = c.serviceName(args[0].Value)
			}
		case "parent":
			if len(args) > 0 {
				d.parent, _ = ast.StringValue(args[0].Value, c.src)
			}
		case "load", "instanceof", "defaults":
			return d, false
		}
		e = call.Object
	}
}
