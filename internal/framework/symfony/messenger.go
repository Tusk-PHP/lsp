package symfony

import (
	"cmp"
	"slices"
	"strings"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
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
// first parameter. Handlers registered only in service configuration (the
// messenger.message_handler tag) aren't known.
type MessageHandlers struct {
	mu        sync.RWMutex
	byURI     map[string][]MessageHandler
	byMessage map[string][]MessageHandler
}

const (
	asMessageHandlerFQN        = `Symfony\Component\Messenger\Attribute\AsMessageHandler`
	messageHandlerInterfaceFQN = `Symfony\Component\Messenger\Handler\MessageHandlerInterface`
	defaultHandlerMethod       = "__invoke"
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
	return h
}

// ReplaceWith makes h hold the handlers other holds.
func (h *MessageHandlers) ReplaceWith(other *MessageHandlers) {
	if h == nil || other == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.byURI, h.byMessage = other.byURI, other.byMessage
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
	for _, handler := range slices.Concat(previous, found) {
		touched[symbols.FoldName(handler.Message)] = true
	}
	for key := range touched {
		handlers := slices.DeleteFunc(slices.Clone(h.byMessage[key]), func(handler MessageHandler) bool { return handler.URI == uri })
		for _, handler := range found {
			if symbols.FoldName(handler.Message) == key {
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
	for _, handlers := range h.byURI {
		for _, handler := range handlers {
			key := symbols.FoldName(handler.Message)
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

// For returns the handlers a message of class message is sent to: those of
// the class itself, then those of its parents and interfaces, as Messenger's
// HandlersLocator finds them.
func (h *MessageHandlers) For(index *symbols.Index, message string) []MessageHandler {
	if h == nil || message == "" {
		return nil
	}
	types := []string{strings.TrimPrefix(message, `\`)}
	seen := map[string]bool{symbols.FoldName(types[0]): true}
	for i := 0; i < len(types); i++ {
		for _, super := range index.DirectSupertypes(types[i]) {
			if key := symbols.FoldName(super); !seen[key] {
				seen[key] = true
				types = append(types, super)
			}
		}
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	var out []MessageHandler
	for _, t := range types {
		out = append(out, h.byMessage[symbols.FoldName(t)]...)
	}
	return out
}

func handlersIn(index *symbols.Index, syms []*symbols.Symbol) []MessageHandler {
	var out []MessageHandler
	for _, cls := range syms {
		if cls.Kind != symbols.KindClass || cls.IsAbstract {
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
		if len(classAttrs) == 0 && implementsHandlerInterface(index, cls) {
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

// implementsHandlerInterface reports whether cls implements
// MessageHandlerInterface, itself or through a parent class or interface.
func implementsHandlerInterface(index *symbols.Index, cls *symbols.Symbol) bool {
	if index != nil {
		return index.IsSubtypeOf(cls.FQN, messageHandlerInterfaceFQN)
	}
	return slices.ContainsFunc(cls.Implements, func(i string) bool {
		return symbols.EqualFold(strings.TrimPrefix(i, `\`), messageHandlerInterfaceFQN)
	})
}

func attributesOf(sym *symbols.Symbol, fqn string) []*symbols.Attribute {
	var out []*symbols.Attribute
	for i := range sym.Attributes {
		if symbols.EqualFold(sym.Attributes[i].FQN, fqn) {
			out = append(out, &sym.Attributes[i])
		}
	}
	return out
}

func methodHandlers(cls *symbols.Symbol, method string, attr *symbols.Attribute) []MessageHandler {
	for _, m := range cls.Children {
		if m.Kind == symbols.KindMethod && strings.EqualFold(m.Name, method) {
			return handlersOf(cls, m, attr)
		}
	}
	return nil
}

// handlersOf reads the messages method m of cls handles: the `handles`
// argument of attr when it names a class fully, otherwise each class in the
// type of m's first parameter.
func handlersOf(cls, m *symbols.Symbol, attr *symbols.Attribute) []MessageHandler {
	var messages []string
	if attr != nil {
		if value, ok := attributeArg(attr, "handles"); ok {
			name, isClass := strings.CutSuffix(value, "::class")
			if !isClass || !strings.HasPrefix(name, `\`) {
				return nil // a name the file's imports resolve: can't tell
			}
			messages = []string{name}
		}
	}
	if messages == nil {
		if len(m.Params) == 0 {
			return nil
		}
		for _, part := range strings.Split(m.Params[0].Type, "|") {
			part = strings.TrimPrefix(strings.TrimSpace(part), "?")
			if part != "" && !symbols.IsPHPBuiltinType(part) && !strings.ContainsAny(part, "&()") {
				messages = append(messages, part)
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
