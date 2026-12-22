package livewire

import "strings"

// directive is a `wire:` attribute Livewire documents.
type directive struct {
	name  string // after `wire:`
	value string // its value as completion writes it; "" for none
	doc   string
}

// directives are listed in the order completion offers them.
var directives = []directive{
	{"click", "$1", "Calls an action when the element is clicked: a public method of the component, or a magic action such as `$refresh`."},
	{"submit", "$1", "Calls an action when the form is submitted, and prevents the browser's own submit."},
	{"model", "$1", "Binds the input to a public property of the component.\n\nThe value is sent with the next request; `.live` sends it as the user types, `.live.blur` when the input loses focus, `.live.debounce.500ms` after a pause. `.number`, `.boolean` and `.fill` say how the value is read."},
	{"change", "$1", "Calls an action when the input's value changes."},
	{"input", "$1", "Calls an action as the user types."},
	{"keydown", "$1", "Calls an action when a key is pressed. A modifier names the key: `wire:keydown.enter`."},
	{"keyup", "$1", "Calls an action when a key is released. A modifier names the key: `wire:keyup.escape`."},
	{"init", "$1", "Calls an action as soon as the component is rendered on the page."},
	{"poll", "", "Refreshes the component every 2 seconds, or calls the action given. `.15s` sets the interval, `.visible` polls only while the element is on screen, `.keep-alive` in background tabs too."},
	{"key", "$1", "Identifies the element between renders, so Livewire matches it in a loop. The value must be unique in the component."},
	{"loading", "", "Shows the element while a request is running. `.remove` hides it instead, `.class` adds classes, `.attr` sets an attribute, `.delay` waits first."},
	{"target", "$1", "The actions or properties `wire:loading` or `wire:dirty` reacts to on this element, separated by commas. `.except` reacts to all others."},
	{"dirty", "", "Shows the element while the page has changes the server doesn't. `.remove` hides it, `.class` adds classes."},
	{"ignore", "", "Leaves the element and what's in it alone when the component renders again. `.self` ignores only the element's own attributes."},
	{"navigate", "", "Opens the link without a full page load. `.hover` fetches the page when the pointer rests on the link."},
	{"current", "$1", "Adds these classes to a link while its page is the current one. `.exact` matches the whole URL."},
	{"offline", "", "Shows the element while the browser is offline. `.remove` hides it, `.class` adds classes."},
	{"transition", "", "Animates the element as it appears and disappears."},
	{"replace", "", "Replaces what's in the element on each render instead of updating it in place. `.self` replaces the element too."},
	{"stream", "$1", "Receives the content the component sends with `$this->stream()` under this name while a request is still running."},
	{"show", "$1", "Shows the element while the expression is true, without a request."},
	{"text", "$1", "Sets the element's text to the value of the expression, without a request."},
	{"bind", "$1", "Sets an attribute to the value of the expression, without a request: `wire:bind:class`."},
	{"cloak", "", "Hides the element until Livewire has started."},
	{"confirm", "$1", "Asks for confirmation with this message before running the element's action. `.prompt` asks the user to type a word."},
	{"ref", "$1", "Names the element or component, to reach it from `$refs` and `$this->dispatch()->to(ref: …)`."},
	{"intersect", "$1", "Calls an action when the element comes into view. `.once` calls it only the first time."},
	{"sort", "$1", "Makes the list sortable by dragging, and calls the action with the item and its new position."},
}

// plainDirectives take a value that isn't an expression, or none.
var plainDirectives = map[string]bool{
	"key": true, "loading": true, "dirty": true, "ignore": true, "navigate": true, "current": true, "offline": true,
	"transition": true, "replace": true, "stream": true, "cloak": true, "confirm": true, "ref": true,
	"id": true, "snapshot": true, "effects": true, "data": true, "name": true,
}

// events are the attributes whose value is surely an action: what the
// browser fires, and Livewire's own. Another name may be a directive the app
// registers, with a value of its own.
var events = map[string]bool{
	"click": true, "dblclick": true, "submit": true, "change": true, "input": true, "keydown": true, "keyup": true, "keypress": true,
	"focus": true, "blur": true, "focusin": true, "focusout": true, "mouseenter": true, "mouseleave": true, "mouseover": true,
	"mouseout": true, "mousedown": true, "mouseup": true, "touchstart": true, "touchend": true, "paste": true, "drop": true,
	"scroll": true, "init": true, "poll": true, "intersect": true,
}

// directiveOf splits an attribute's name, `wire:model.live`, into the
// directive and its modifiers. ok is false for any other attribute.
func directiveOf(name string) (directive string, ok bool) {
	rest, ok := strings.CutPrefix(name, "wire:")
	if !ok {
		return "", false
	}
	rest, _, _ = strings.Cut(rest, ".")
	return rest, true
}

// languageOf returns how the value of an attribute is read. ok is false when
// it says nothing about the component. component is set on a component's tag,
// where `:name` is PHP.
func languageOf(name string, component, livewireTag bool) (language, bool) {
	if d, ok := directiveOf(name); ok {
		d, _, _ = strings.Cut(d, ":")
		switch {
		case d == "model":
			return pathLanguage, true
		case d == "" || plainDirectives[d] || livewireTag:
			// An action on `<livewire:…>` is the child's.
			return 0, false
		case d == "target":
			return targetLanguage, true
		}
		return actionLanguage, true
	}
	switch {
	case strings.HasPrefix(name, "x-"), strings.HasPrefix(name, "@"), strings.HasPrefix(name, "::"):
		return alpineLanguage, true
	case strings.HasPrefix(name, ":"):
		return alpineLanguage, !component
	}
	return 0, false
}

// directiveDoc describes a `wire:` attribute.
func directiveDoc(name string) (string, bool) {
	base, _, _ := strings.Cut(name, ":")
	for _, d := range directives {
		if d.name == base {
			return "```html\nwire:" + d.name + "\n```\n\n" + d.doc, true
		}
	}
	if events[base] {
		return "```html\nwire:" + base + "\n```\n\nCalls an action on the browser's `" + base + "` event.", true
	}
	return "", false
}

// magic is something Livewire gives every component's `$wire`.
type magic struct {
	name      string // with its `$`
	signature string
	doc       string
	// argument is what its first argument names, when it is a string.
	argument refKind
	action   bool // offered as an action
	alias    bool // reached as `$wire.name` too, without the `$`
}

var magics = []magic{
	{name: "$refresh", signature: "$refresh()", doc: "Renders the component again, without calling an action.", action: true},
	{name: "$set", signature: "$set(property, value, live = true)", doc: "Sets a public property and sends it. With `false`, it waits for the next request.", argument: refPath, action: true, alias: true},
	{name: "$toggle", signature: "$toggle(property, live = true)", doc: "Switches a boolean property on or off.", argument: refPath, action: true},
	{name: "$dispatch", signature: "$dispatch(event, params = {})", doc: "Dispatches an event to every component on the page.", action: true, alias: true},
	{name: "$dispatchSelf", signature: "$dispatchSelf(event, params = {})", doc: "Dispatches an event to this component only.", action: true, alias: true},
	{name: "$dispatchTo", signature: "$dispatchTo(component, event, params = {})", doc: "Dispatches an event to the components with this name.", action: true, alias: true},
	{name: "$parent", signature: "$parent", doc: "The parent component, whose actions and properties it gives: `$parent.save()`.", action: true},
	{name: "$js", signature: "$js.name()", doc: "Calls an action the component defines in JavaScript.", action: true, alias: true},
	{name: "$get", signature: "$get(property)", doc: "Reads a public property.", argument: refPath, alias: true},
	{name: "$call", signature: "$call(method, ...params)", doc: "Calls a public method of the component.", argument: refMethod, alias: true},
	{name: "$commit", signature: "$commit()", doc: "Sends the pending changes to the server.", alias: true},
	{name: "$watch", signature: "$watch(property, callback)", doc: "Runs the callback when a property changes.", argument: refPath, alias: true},
	{name: "$entangle", signature: "$entangle(property, live = false)", doc: "Shares a property between Livewire and Alpine: a change on either side reaches the other.", argument: refPath, alias: true},
	{name: "$dirty", signature: "$dirty(property)", doc: "Whether a property, or anything with no argument, has changes the server doesn't.", argument: refPath, alias: true},
	{name: "$upload", signature: "$upload(property, file, finish, error, progress)", doc: "Uploads a file to a property.", argument: refPath, alias: true},
	{name: "$uploadMultiple", signature: "$uploadMultiple(property, files, finish, error, progress)", doc: "Uploads several files to a property.", argument: refPath, alias: true},
	{name: "$removeUpload", signature: "$removeUpload(property, filename, finish, error)", doc: "Removes an uploaded file from a property.", argument: refPath, alias: true},
	{name: "$cancelUpload", signature: "$cancelUpload(property)", doc: "Cancels the upload to a property.", argument: refPath, alias: true},
	{name: "$errors", signature: "$errors", doc: "The component's validation errors.", alias: true},
	{name: "$refs", signature: "$refs", doc: "The elements marked with `wire:ref`, by name.", alias: true},
	{name: "$el", signature: "$el", doc: "The component's root element.", alias: true},
	{name: "$id", signature: "$id", doc: "The component's id.", alias: true},
	{name: "$on", signature: "$on(event, callback)", doc: "Listens for an event dispatched to this component.", alias: true},
	{name: "$hook", signature: "$hook(name, callback)", doc: "Runs the callback at a point of the component's life in the browser.", alias: true},
}

// magicNamed finds a magic by the name it's written with.
func magicNamed(name string) *magic {
	for i := range magics {
		if m := &magics[i]; m.name == name || m.alias && m.name[1:] == name {
			return m
		}
	}
	return nil
}

func (m *magic) markdown() string {
	return "```js\n" + m.signature + "\n```\n\n" + m.doc
}

// stringArgument returns what the string given first to a call names.
func stringArgument(callee *ref) (refKind, bool) {
	if !callee.called || callee.kind != refMember || len(callee.segs) != 1 {
		return 0, false
	}
	m := magicNamed(callee.segs[0].name)
	if m == nil || m.argument == refMember {
		return 0, false
	}
	return m.argument, true
}
