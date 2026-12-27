package symfony

import (
	"cmp"
	"github.com/Tusk-PHP/parser/token"
	"slices"
	"strings"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/lsp/internal/types"
)

// MessageHandler is a Messenger handler of one message type: the method that
// handles it, and where that method is.
type MessageHandler struct {
	Message string
	Class   string
	Method  string
	URI     string
	Range   textpos.Range
}

// MessageHandlers knows the Messenger handlers the indexed code declares:
// classes and methods with #[AsMessageHandler], and classes implementing
// MessageHandlerInterface. The message a handler takes is the `handles`
// argument when it names a class fully, or the type of the handling method's
// first parameter. Handlers service configuration registers with the
// messenger.message_handler tag are the container's, passed in to For.
//
// A handler whose message can't be told, such as one whose parameter is
// untyped or whose `handles` is a short class name, is kept with no Message:
// it may take any message.
type MessageHandlers struct {
	mu        sync.RWMutex
	scans     symbols.FileScans
	byURI     map[string][]MessageHandler
	byMessage map[string][]MessageHandler
	unknown   int
	ready     bool
}

const (
	asMessageHandlerFQN        = `Symfony\Component\Messenger\Attribute\AsMessageHandler`
	asMessageFQN               = `Symfony\Component\Messenger\Attribute\AsMessage`
	messageHandlerInterfaceFQN = `Symfony\Component\Messenger\Handler\MessageHandlerInterface`
	messageSubscriberFQN       = `Symfony\Component\Messenger\Handler\MessageSubscriberInterface`
	// MessageBusFQN is the interface every Messenger bus implements.
	MessageBusFQN        = `Symfony\Component\Messenger\MessageBusInterface`
	defaultHandlerMethod = "__invoke"
)

func NewMessageHandlers() *MessageHandlers {
	return &MessageHandlers{byURI: make(map[string][]MessageHandler), byMessage: make(map[string][]MessageHandler)}
}

// DiscoverMessageHandlers finds the handlers in every indexed file, from the
// symbols the index already holds.
func DiscoverMessageHandlers(index *symbols.Index) *MessageHandlers {
	h := NewMessageHandlers()
	for _, uri := range index.GetAllFileURIs() {
		if found := handlersIn(index, index.GetFileSymbols(uri)); len(found) > 0 {
			h.byURI[uri] = found
		}
	}
	h.rebuildLocked()
	h.ready = true
	return h
}

// Scan reads the handlers of every indexed file again. A file UpdateFile was
// called for meanwhile stays current.
func (h *MessageHandlers) Scan(index *symbols.Index) {
	if h == nil {
		return
	}
	scan := h.scans.Begin(&h.mu)
	defer h.scans.End(&h.mu, scan)
	h.finishScan(scan, DiscoverMessageHandlers(index), index)
}

func (h *MessageHandlers) finishScan(scan *symbols.FileScan, found *MessageHandlers, index *symbols.Index) {
	h.scans.Finish(&h.mu, scan, func(uri, _ string) { found.UpdateFile(index, uri) }, func() {
		h.byURI, h.byMessage, h.unknown, h.ready = found.byURI, found.byMessage, found.unknown, found.ready
	})
}

// UpdateFile replaces the handlers declared in uri after it was re-indexed,
// or forgets them when it was removed.
func (h *MessageHandlers) UpdateFile(index *symbols.Index, uri string) {
	if h == nil {
		return
	}
	found := handlersIn(index, index.GetFileSymbols(uri))
	h.mu.Lock()
	defer h.mu.Unlock()
	h.scans.Updated(uri, "")
	previous := h.byURI[uri]
	if len(found) == 0 && len(previous) == 0 {
		return
	}
	if len(found) == 0 {
		delete(h.byURI, uri)
	} else {
		h.byURI[uri] = found
	}
	// Only the messages uri handled or handles now change.
	touched := make(map[string]bool, len(previous)+len(found))
	for _, handler := range previous {
		if handler.Message == "" {
			h.unknown--
		} else {
			touched[token.FoldName(handler.Message)] = true
		}
	}
	for _, handler := range found {
		if handler.Message == "" {
			h.unknown++
		} else {
			touched[token.FoldName(handler.Message)] = true
		}
	}
	for key := range touched {
		handlers := slices.DeleteFunc(slices.Clone(h.byMessage[key]), func(handler MessageHandler) bool { return handler.URI == uri })
		for _, handler := range found {
			if token.FoldName(handler.Message) == key {
				handlers = append(handlers, handler)
			}
		}
		if len(handlers) == 0 {
			delete(h.byMessage, key)
			continue
		}
		sortHandlers(handlers)
		h.byMessage[key] = handlers
	}
}

func (h *MessageHandlers) rebuildLocked() {
	h.byMessage = make(map[string][]MessageHandler)
	h.unknown = 0
	for _, handlers := range h.byURI {
		for _, handler := range handlers {
			if handler.Message == "" {
				h.unknown++
				continue
			}
			key := token.FoldName(handler.Message)
			h.byMessage[key] = append(h.byMessage[key], handler)
		}
	}
	for _, handlers := range h.byMessage {
		sortHandlers(handlers)
	}
}

func sortHandlers(handlers []MessageHandler) {
	slices.SortFunc(handlers, func(a, b MessageHandler) int {
		return cmp.Or(strings.Compare(a.Class, b.Class), strings.Compare(a.Method, b.Method))
	})
}

// HandlerTag is the service tag that registers a Messenger handler in
// service configuration.
const HandlerTag = "messenger.message_handler"

// ConfiguredHandler is a handler registered in service configuration with the
// messenger.message_handler tag: the service's class, the `handles` and
// `method` options, and where the tag is. Unknown is set for a tag whose
// handler or message the configuration doesn't tell, such as one on an
// _instanceof rule or a service whose class comes from elsewhere.
type ConfiguredHandler struct {
	Class   string
	Method  string
	Handles string
	URI     string
	Range   textpos.Range
	Unknown bool
}

// For returns the handlers a message of class message is sent to: those of
// the class itself, then those of its parents and interfaces, as Messenger's
// HandlersLocator finds them. configured are the handlers service
// configuration registers, which count too; there are as many as the
// configuration has tags, so they are matched one by one.
func (h *MessageHandlers) For(index *symbols.Index, message string, configured []ConfiguredHandler) []MessageHandler {
	if h == nil || message == "" {
		return nil
	}
	types, seen := messageTypes(index, message)
	h.mu.RLock()
	var out []MessageHandler
	for _, t := range types {
		out = append(out, h.byMessage[token.FoldName(t)]...)
	}
	h.mu.RUnlock()
	for _, c := range configured {
		for _, handler := range configuredHandlers(index, c) {
			if handler.Message != "" && seen[token.FoldName(handler.Message)] && !slices.ContainsFunc(out, func(o MessageHandler) bool {
				return o.Class == handler.Class && o.Method == handler.Method && o.Message == handler.Message
			}) {
				out = append(out, handler)
			}
		}
	}
	return out
}

// messageTypes are message's class and its parents and interfaces, in the
// order Messenger looks for handlers, and the same by folded name.
func messageTypes(index *symbols.Index, message string) ([]string, map[string]bool) {
	types := []string{strings.TrimPrefix(message, `\`)}
	seen := map[string]bool{token.FoldName(types[0]): true}
	for i := 0; i < len(types); i++ {
		for _, super := range index.DirectSupertypes(types[i]) {
			if key := token.FoldName(super); !seen[key] {
				seen[key] = true
				types = append(types, super)
			}
		}
	}
	return types, seen
}

// Unhandled reports whether a message of class message surely has no
// handler: every handler's message is known, configured included, none
// takes it, and the Messenger configuration neither routes it to a
// transport nor lets a bus take messages without a handler. When anything
// can't be told, it is false.
func (h *MessageHandlers) Unhandled(index *symbols.Index, message string, configured []ConfiguredHandler, cfg MessengerConfig) bool {
	if h == nil || cfg.AllowNoHandlers || cfg.RoutesAll {
		return false
	}
	h.mu.RLock()
	complete := h.ready && h.unknown == 0
	h.mu.RUnlock()
	if !complete {
		return false
	}
	types, _ := messageTypes(index, message)
	for i, t := range types {
		if cfg.MayRoute(t) {
			return false
		}
		sym := index.Lookup(t)
		if sym == nil || sym.Attribute(asMessageFQN) != nil {
			return false // not indexed, or routed by #[AsMessage]
		}
		// A bundle can register a handler in its extension's code, which
		// isn't read: only the app's own messages, with no supertype from a
		// dependency, are checked.
		if sym.Source == symbols.SourceVendor || i == 0 && sym.Source != symbols.SourceProject {
			return false
		}
	}
	for _, c := range configured {
		if c.Unknown || slices.ContainsFunc(configuredHandlers(index, c), func(m MessageHandler) bool { return m.Message == "" }) {
			return false
		}
	}
	return len(h.For(index, message, configured)) == 0
}

// configuredHandlers reads the messages a configured handler takes: its
// `handles` option, or the parameter of its class's handling method. One
// with no Message is a handler whose message can't be told.
func configuredHandlers(index *symbols.Index, c ConfiguredHandler) []MessageHandler {
	if c.Unknown {
		return []MessageHandler{{URI: c.URI, Range: c.Range}}
	}
	method := cmp.Or(c.Method, defaultHandlerMethod)
	if c.Handles != "" {
		return []MessageHandler{{Message: strings.TrimPrefix(c.Handles, `\`), Class: c.Class, Method: method, URI: c.URI, Range: c.Range}}
	}
	cls := index.Lookup(c.Class)
	if cls == nil {
		return []MessageHandler{{Class: c.Class, URI: c.URI, Range: c.Range}}
	}
	return methodHandlers(cls, method, nil)
}

func handlersIn(index *symbols.Index, syms []*symbols.Symbol) []MessageHandler {
	var out []MessageHandler
	for _, cls := range syms {
		if cls.Kind != symbols.KindClass {
			continue
		}
		if cls.IsAbstract() {
			if declaresHandlerMethod(cls) {
				// Its subclasses inherit the handling methods: can't tell.
				out = append(out, MessageHandler{Class: cls.FQN, URI: cls.URI, Range: cls.Range})
			}
			continue
		}
		if implementsInterface(index, cls, messageSubscriberFQN) {
			// getHandledMessages() says what it handles: can't tell.
			out = append(out, MessageHandler{Class: cls.FQN, URI: cls.URI, Range: cls.Range})
			continue
		}
		// #[AsMessageHandler] is repeatable: each names its own method.
		classAttrs := attributesOf(cls, asMessageHandlerFQN)
		for _, attr := range classAttrs {
			method := defaultHandlerMethod
			if name, ok := attributeString(attr, "method"); ok {
				method = name
			}
			out = append(out, methodHandlers(cls, method, attr)...)
		}
		if len(classAttrs) == 0 && implementsInterface(index, cls, messageHandlerInterfaceFQN) {
			out = append(out, methodHandlers(cls, defaultHandlerMethod, nil)...)
		}
		for _, m := range cls.Children {
			if m.Kind != symbols.KindMethod {
				continue
			}
			for _, attr := range attributesOf(m, asMessageHandlerFQN) {
				out = append(out, handlersOf(cls, m, attr)...)
			}
		}
	}
	return out
}

func declaresHandlerMethod(cls *symbols.Symbol) bool {
	return slices.ContainsFunc(cls.Children, func(m *symbols.Symbol) bool {
		return m.Kind == symbols.KindMethod && m.Attribute(asMessageHandlerFQN) != nil
	})
}

// implementsInterface reports whether cls implements fqn, itself or through
// a parent class or interface.
func implementsInterface(index *symbols.Index, cls *symbols.Symbol, fqn string) bool {
	if index != nil {
		return index.IsSubtypeOf(cls.FQN, fqn)
	}
	return slices.ContainsFunc(cls.Implements(), func(i string) bool {
		return token.EqualFold(strings.TrimPrefix(i, `\`), fqn)
	})
}

func attributesOf(sym *symbols.Symbol, fqn string) []*symbols.Attribute {
	var out []*symbols.Attribute
	for i := range sym.Attributes() {
		if token.EqualFold(sym.Attributes()[i].FQN, fqn) {
			out = append(out, &sym.Attributes()[i])
		}
	}
	return out
}

// methodHandlers reads what method of cls handles. A method cls doesn't
// declare, such as an inherited one, gives a handler whose message can't be
// told.
func methodHandlers(cls *symbols.Symbol, method string, attr *symbols.Attribute) []MessageHandler {
	for _, m := range cls.Children {
		if m.Kind == symbols.KindMethod && token.EqualFold(m.Name, method) {
			return handlersOf(cls, m, attr)
		}
	}
	return []MessageHandler{{Class: cls.FQN, Method: method, URI: cls.URI, Range: cls.Range}}
}

// handlersOf reads the messages method m of cls handles: the `handles`
// argument of attr when it names a class fully or as a string, otherwise
// each class in the type of m's first parameter. When that can't be told,
// as for a short class name, an untyped parameter or one typed object, it
// gives one handler with no Message.
func handlersOf(cls, m *symbols.Symbol, attr *symbols.Attribute) []MessageHandler {
	unknown := []MessageHandler{{Class: cls.FQN, Method: m.Name, URI: m.URI, Range: m.Range}}
	var messages []string
	if attr != nil {
		if value, ok := attributeArg(attr, "handles"); ok {
			name, isClass := strings.CutSuffix(value, "::class")
			if quoted, isString := attributeString(attr, "handles"); isString {
				name, isClass = strings.ReplaceAll(quoted, `\\`, `\`), true
			} else if !strings.HasPrefix(name, `\`) {
				isClass = false // a name the file's imports resolve
			}
			if !isClass {
				return unknown
			}
			messages = []string{name}
		}
	}
	if messages == nil {
		if len(m.Params) == 0 || m.Params[0].Type == nil {
			return unknown
		}
		for _, part := range m.Params[0].Type.Expr().UnionMembers() {
			switch {
			case part.Kind == types.TypeKindIntersection, token.EqualFold(part.Name, "object"), token.EqualFold(part.Name, "mixed"):
				return unknown
			case part.Name != "" && !symbols.IsPHPBuiltinType(part.Name):
				messages = append(messages, part.Name)
			}
		}
	}
	out := make([]MessageHandler, 0, len(messages))
	for _, message := range messages {
		out = append(out, MessageHandler{
			Message: strings.TrimPrefix(message, `\`),
			Class:   cls.FQN,
			Method:  m.Name,
			URI:     m.URI,
			Range:   m.Range,
		})
	}
	return out
}

func attributeArg(attr *symbols.Attribute, name string) (string, bool) {
	for _, arg := range attr.Args {
		if arg.Name == name {
			return strings.TrimSpace(arg.Value), true
		}
	}
	return "", false
}

func attributeString(attr *symbols.Attribute, name string) (string, bool) {
	value, ok := attributeArg(attr, name)
	if !ok || len(value) < 2 || value[0] != value[len(value)-1] || value[0] != '\'' && value[0] != '"' {
		return "", false
	}
	return value[1 : len(value)-1], true
}
