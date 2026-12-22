package symbols

import (
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/parser/token"
)

// Visibility is a member's declared visibility, or none when it has none
// (or isn't a member).
type Visibility uint8

const (
	VisibilityNone Visibility = iota
	VisibilityPublic
	VisibilityProtected
	VisibilityPrivate
)

// VisibilityOf reads a visibility keyword ("public", "protected" or
// "private", in any case); anything else is VisibilityNone.
func VisibilityOf(keyword string) Visibility {
	switch {
	case token.EqualFold(keyword, "public"):
		return VisibilityPublic
	case token.EqualFold(keyword, "protected"):
		return VisibilityProtected
	case token.EqualFold(keyword, "private"):
		return VisibilityPrivate
	}
	return VisibilityNone
}

// String is the keyword, or "" for VisibilityNone.
func (v Visibility) String() string {
	switch v {
	case VisibilityPublic:
		return "public"
	case VisibilityProtected:
		return "protected"
	case VisibilityPrivate:
		return "private"
	}
	return ""
}

// SymbolFlags are a symbol's yes-or-no properties, one bit each.
type SymbolFlags uint8

const (
	FlagStatic SymbolFlags = 1 << iota
	FlagAbstract
	FlagFinal
	FlagReadonly
	// FlagReturnsByRef marks a function or method declared function &name().
	FlagReturnsByRef
	FlagVirtual
	// FlagOwnClassOnly marks a virtual member that describes its own class
	// only, as one a framework derives from an attribute (PHP doesn't
	// inherit attributes): a subclass's collection isn't built with it.
	FlagOwnClassOnly
	// FlagConditional marks a class declared inside a block, such as a
	// placeholder under `if (false)` or a polyfill under
	// `if (!class_exists())`: its members may not be those of the class code
	// runs with.
	FlagConditional
)

// FlagIf is flag when on is true, and no flag otherwise.
func FlagIf(flag SymbolFlags, on bool) SymbolFlags {
	if on {
		return flag
	}
	return 0
}

// Set turns flag on or off.
func (f *SymbolFlags) Set(flag SymbolFlags, on bool) {
	if on {
		*f |= flag
	} else {
		*f &^= flag
	}
}

func (s *Symbol) IsStatic() bool      { return s.Flags&FlagStatic != 0 }
func (s *Symbol) IsAbstract() bool    { return s.Flags&FlagAbstract != 0 }
func (s *Symbol) IsFinal() bool       { return s.Flags&FlagFinal != 0 }
func (s *Symbol) IsReadonly() bool    { return s.Flags&FlagReadonly != 0 }
func (s *Symbol) ReturnsByRef() bool  { return s.Flags&FlagReturnsByRef != 0 }
func (s *Symbol) IsVirtual() bool     { return s.Flags&FlagVirtual != 0 }
func (s *Symbol) OwnClassOnly() bool  { return s.Flags&FlagOwnClassOnly != 0 }
func (s *Symbol) IsConditional() bool { return s.Flags&FlagConditional != 0 }

// symbolMore holds the fields few symbols have. A symbol shares it with its
// copies, so it is never changed once set: the setters replace it.
type symbolMore struct {
	Extends    string
	BackedType string
	Value      string
	ValueType  string
	Implements []string
	Traits     []string
	Templates  []TemplateParam
	Supertypes []Supertype
	Hooks      []parser.PropertyHook
	Attributes []Attribute
	// AliasOf is the trait method a member is an `as` alias of, under the
	// alias's own name in the class or trait whose use block makes it.
	AliasOf     *Symbol
	TypeAliases map[string]TypeAlias
	Forward     *parser.ParamForward
	traitRules  *traitRules
}

var noMore symbolMore

// moreOf is m to attach to a symbol, or nil when m holds nothing.
func moreOf(m symbolMore) *symbolMore {
	if m.empty() {
		return nil
	}
	attached := m
	return &attached
}

func (m *symbolMore) empty() bool {
	return m.Extends == "" && m.BackedType == "" && m.Value == "" && m.ValueType == "" &&
		m.Implements == nil && m.Traits == nil && m.Templates == nil && m.Supertypes == nil &&
		m.Hooks == nil && m.Attributes == nil && m.AliasOf == nil && m.TypeAliases == nil && m.Forward == nil && m.traitRules == nil
}

func (s *Symbol) get() *symbolMore {
	if s.more == nil {
		return &noMore
	}
	return s.more
}

// set changes a copy of the symbol's rarely set fields and attaches it.
func (s *Symbol) set(change func(*symbolMore)) {
	var m symbolMore
	if s.more != nil {
		m = *s.more
	}
	change(&m)
	s.more = moreOf(m)
}

// Extends is a class's parent class, as written resolved to a name.
func (s *Symbol) Extends() string { return s.get().Extends }

// BackedType is a backed enum's type: int or string.
func (s *Symbol) BackedType() string { return s.get().BackedType }

// Value is a constant's or enum case's value, as written.
func (s *Symbol) Value() string { return s.get().Value }

// ValueType is the type of a constant's value, where it can be told.
func (s *Symbol) ValueType() string { return s.get().ValueType }

// Implements are the interfaces a class-like implements (or an interface
// extends).
func (s *Symbol) Implements() []string { return s.get().Implements }

// Traits are the traits a class-like uses.
func (s *Symbol) Traits() []string { return s.get().Traits }

// Templates are the generic type parameters of a class-like or function.
func (s *Symbol) Templates() []TemplateParam { return s.get().Templates }

// Supertypes are the parents a class-like gives type arguments in PHPDoc.
func (s *Symbol) Supertypes() []Supertype { return s.get().Supertypes }

// Hooks are a property's PHP 8.4 hooks (get and set accessors).
func (s *Symbol) Hooks() []parser.PropertyHook { return s.get().Hooks }

// Attributes are the symbol's PHP 8 attributes.
func (s *Symbol) Attributes() []Attribute { return s.get().Attributes }

// AliasOf is the trait method a member is an `as` alias of, under the
// alias's own name in the class or trait whose use block makes it.
func (s *Symbol) AliasOf() *Symbol { return s.get().AliasOf }

// TypeAliases are the PHPDoc type aliases a class-like declares or imports.
func (s *Symbol) TypeAliases() map[string]TypeAlias { return s.get().TypeAliases }

// Forward is the call a function or method hands one of its parameters to and
// returns the result of, with its class names resolved; nil for any other.
func (s *Symbol) Forward() *parser.ParamForward { return s.get().Forward }

func (s *Symbol) traitRules() *traitRules { return s.get().traitRules }

func (s *Symbol) SetExtends(v string)    { s.set(func(m *symbolMore) { m.Extends = v }) }
func (s *Symbol) SetBackedType(v string) { s.set(func(m *symbolMore) { m.BackedType = v }) }
func (s *Symbol) SetValue(v string)      { s.set(func(m *symbolMore) { m.Value = v }) }
func (s *Symbol) SetValueType(v string)  { s.set(func(m *symbolMore) { m.ValueType = v }) }
func (s *Symbol) SetImplements(v []string) {
	s.set(func(m *symbolMore) { m.Implements = v })
}
func (s *Symbol) SetTraits(v []string) { s.set(func(m *symbolMore) { m.Traits = v }) }
func (s *Symbol) SetTemplates(v []TemplateParam) {
	s.set(func(m *symbolMore) { m.Templates = v })
}
func (s *Symbol) SetSupertypes(v []Supertype) {
	s.set(func(m *symbolMore) { m.Supertypes = v })
}
func (s *Symbol) SetHooks(v []parser.PropertyHook) {
	s.set(func(m *symbolMore) { m.Hooks = v })
}
func (s *Symbol) SetAttributes(v []Attribute) {
	s.set(func(m *symbolMore) { m.Attributes = v })
}
func (s *Symbol) SetAliasOf(v *Symbol) { s.set(func(m *symbolMore) { m.AliasOf = v }) }
func (s *Symbol) SetTypeAliases(v map[string]TypeAlias) {
	s.set(func(m *symbolMore) { m.TypeAliases = v })
}
func (s *Symbol) setTraitRules(v *traitRules) { s.set(func(m *symbolMore) { m.traitRules = v }) }
