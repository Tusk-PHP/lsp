package symbols

import (
	"slices"
	"strings"
	"testing"
)

func deprecationText(sym *Symbol) string {
	attr := sym.Attribute("Deprecated")
	if attr == nil {
		return ""
	}
	return attr.Name + "(" + attr.Args.String() + ")"
}

func TestABuiltinPropertyHasTheSetVisibilityOfTheProjectsVersion(t *testing.T) {
	for _, fqn := range []string{"DOMNode::$nodeType", "DOMDocument::$xmlEncoding", "DOMEntity::$encoding", "DOMEntity::$version", "Dom\\Element::$classList"} {
		for version, want := range map[string]Visibility{"8.5": VisibilityNone, "8.6": VisibilityPrivate} {
			p := newIndexForPHP(version).Lookup(fqn)
			if p == nil || p.Visibility != VisibilityPublic || p.SetVisibility != want || p.IsReadonly() {
				t.Errorf("%s on PHP %s is public with set visibility %q: %+v", fqn, version, want, p)
			}
		}
	}
	idx := newIndexForPHP("8.6")
	if p := idx.Lookup("Random\\Randomizer::$engine"); p == nil || !p.IsReadonly() || p.SetVisibility != VisibilityNone {
		t.Errorf("a readonly property is protected(set) without saying so, as a project's own: %+v", p)
	}
	if p := idx.Lookup("DOMNode::$nodeValue"); p == nil || p.SetVisibility != VisibilityNone {
		t.Errorf("DOMNode::$nodeValue is written from anywhere: %+v", p)
	}
}

func TestABuiltinMemberIsDeprecatedFromItsVersionOn(t *testing.T) {
	ping := `\Deprecated(since: '8.4', message: 'because the reconnect feature has been removed in PHP 8.2 and this method is now redundant')`
	for _, c := range []struct{ member, version, want string }{
		{"mysqli::ping", "8.3", ""},
		{"mysqli::ping", "8.4", ping},
		{"mysqli::ping", "8.6", ping},
		{"mysqli::stmt_init", "8.5", ""},
		{"mysqli::stmt_init", "8.6", `\Deprecated(since: '8.6', message: 'use mysqli::prepare() instead')`},
		{"SplFileObject::fgetcsv", "8.5", ""},
		{"SplFileObject::fgetcsv", "8.6", `\Deprecated(since: '8.6')`},
		{"PDO::MYSQL_ATTR_SSL_CA", "8.4", ""},
		{"PDO::MYSQL_ATTR_SSL_CA", "8.5", `\Deprecated(since: '8.5', message: 'use Pdo\Mysql::ATTR_SSL_CA instead')`},
		// Dated by 8.6's attribute: no build before 8.4 reflects a constant's.
		{"NumberFormatter::TYPE_CURRENCY", "8.2", ""},
		{"NumberFormatter::TYPE_CURRENCY", "8.3", `\Deprecated(since: '8.3')`},
		// Deprecated before the oldest version, and no longer in 8.0.
		{"ReflectionType::__toString", "7.4", `\Deprecated()`},
		{"ReflectionType::__toString", "8.0", ""},
		// Members the hand-written stubs declare too.
		{"ReflectionParameter::getClass", "7.4", ""},
		{"ReflectionParameter::getClass", "8.0", `\Deprecated(since: '8.0', message: 'use ReflectionParameter::getType() instead')`},
		{"SplObjectStorage::attach", "8.4", ""},
		{"SplObjectStorage::attach", "8.5", `\Deprecated(since: '8.5', message: 'use method SplObjectStorage::offsetSet() instead')`},
		{"DateTimeInterface::RFC7231", "8.4", ""},
		{"DateTimeInterface::RFC7231", "8.5", `\Deprecated(since: '8.5', message: 'as this format ignores the associated timezone and always uses GMT')`},
	} {
		sym := newIndexForPHP(c.version).Lookup(c.member)
		if sym == nil {
			t.Errorf("%s isn't registered on PHP %s", c.member, c.version)
			continue
		}
		if got := deprecationText(sym); got != c.want || sym.IsDeprecated() != (c.want != "") {
			t.Errorf("%s on PHP %s has %q, want %q", c.member, c.version, got, c.want)
		}
	}
}

// PHP 8.6's own stub used to redeclare these to deprecate them.
func TestArrayIteratorKeepsWhatItsRemovedStubGave(t *testing.T) {
	want := map[string]string{
		"asort": "(int $flags = SORT_REGULAR): bool", "getFlags": "(): int", "ksort": "(int $flags = SORT_REGULAR): bool",
		"natcasesort": "(): bool", "natsort": "(): bool", "serialize": "(): string", "setFlags": "(int $flags): void",
		"uasort": "(callable $callback): bool", "uksort": "(callable $callback): bool", "unserialize": "(string $data): void",
	}
	before, after := newIndexForPHP("8.5"), newIndexForPHP("8.6")
	if class := after.Lookup("ArrayIterator"); class == nil || len(class.Templates()) != 2 || len(class.Supertypes()) == 0 {
		t.Errorf("ArrayIterator keeps its generics: %+v", class)
	}
	for name, signature := range want {
		m := after.Lookup("ArrayIterator::" + name)
		if m == nil || signatureText(m.Params, m.ReturnType.Text()) != signature || m.Visibility != VisibilityPublic || deprecationText(m) != `\Deprecated(since: '8.6')` {
			t.Errorf("ArrayIterator::%s%s is deprecated on PHP 8.6: %+v", name, signature, m)
		}
		if m := before.Lookup("ArrayIterator::" + name); m == nil || m.IsDeprecated() {
			t.Errorf("ArrayIterator::%s isn't deprecated on PHP 8.5: %+v", name, m)
		}
	}
}

func TestChangingThePHPVersionSwapsBuiltinMemberFlags(t *testing.T) {
	idx := newIndexForPHP("8.6")
	for _, version := range []string{"8.4", "8.6", "8.3"} {
		idx.ReplaceBuiltins(BuiltinProfile{PHPVersion: version})
		if p := idx.Lookup("DOMNode::$nodeType"); p == nil || (p.SetVisibility == VisibilityPrivate) != (version == "8.6") {
			t.Errorf("DOMNode::$nodeType on PHP %s: %+v", version, p)
		}
		for member, since := range map[string]string{"mysqli::ping": "8.4", "ArrayIterator::asort": "8.6", "SplObjectStorage::attach": "8.5"} {
			if m := idx.Lookup(member); m == nil || m.IsDeprecated() != (compareBuiltinVersions(version, since) >= 0) {
				t.Errorf("%s is deprecated from PHP %s on; on %s: %+v", member, since, version, m)
			}
		}
	}
}

func TestADeprecatedBuiltinMemberMakesTheIndexHaveAttributes(t *testing.T) {
	if !newIndexForPHP("8.4").HasAttributedSymbols() {
		t.Error("the rules reading attributes skip an index that says it has none")
	}
	hidden := NewIndex()
	hidden.IndexFile("file:///mysqli.php", "<?php\nclass mysqli { public function ping(): bool {} }\n")
	hidden.RegisterBuiltinsForProfile(BuiltinProfile{PHPVersion: "8.4"})
	if m := hidden.Lookup("mysqli::ping"); m == nil || m.Source != SourceProject || m.IsDeprecated() {
		t.Errorf("a project's own class of the name keeps its members: %+v", m)
	}
}

func TestALaterStubLayerKeepsTheFlagsOfAnEarlierOne(t *testing.T) {
	idx := NewIndex()
	idx.IndexFileWithSource("builtin://core/php-7.4.php", `<?php
class Box {
    public private(set) int $size;
    public protected(set) int $depth;
    #[\Deprecated('use drop()')] public function pop(): int {}
    #[\Deprecated('old')] public function shift(): int {}
    public function drop(): int {}
    #[\Deprecated] public function LIMIT(): int {}
}
`, SourceBuiltin)
	idx.IndexFileWithSource("builtin://core/php-8.0.php", `<?php
class Box {
    public int $size;
    public private(set) int $depth;
    #[\NoDiscard] public function pop(): int {}
    #[\Deprecated('new')] public function shift(): int {}
    /** @deprecated use pop() */
    public function drop(): int {}
    const LIMIT = 1;
}
`, SourceBuiltin)
	if c := idx.Lookup("Box::LIMIT"); c == nil || c.Kind != KindConstant || c.IsDeprecated() {
		t.Errorf("a constant takes nothing from a method of its name: %+v", c)
	}
	if p := idx.Lookup("Box::$size"); p.SetVisibility != VisibilityPrivate {
		t.Errorf("$size stays private(set): %+v", p)
	}
	if p := idx.Lookup("Box::$depth"); p.SetVisibility != VisibilityPrivate {
		t.Errorf("$depth has the later layer's set visibility: %+v", p)
	}
	if m := idx.Lookup("Box::pop"); deprecationText(m) != `\Deprecated('use drop()')` || m.Attribute("NoDiscard") == nil {
		t.Errorf("pop() stays deprecated and keeps its own attribute: %+v", m.Attributes())
	}
	if m := idx.Lookup("Box::shift"); deprecationText(m) != `\Deprecated('new')` || len(m.Attributes()) != 1 {
		t.Errorf("shift() has the later layer's deprecation alone: %+v", m.Attributes())
	}
	if m := idx.Lookup("Box::drop"); !m.IsDeprecated() || deprecationText(m) != "" {
		t.Errorf("drop() is deprecated by its PHPDoc: %+v", m)
	}
}

func TestEveryBuiltinMemberFlagIsUsed(t *testing.T) {
	members := map[string]*builtinMember{}
	for i := range generatedBuiltinClassLikes {
		c := &generatedBuiltinClassLikes[i]
		for j := range c.Members {
			members[c.Name+"::"+c.Members[j].Name] = &c.Members[j]
		}
	}
	if !slices.IsSortedFunc(generatedBuiltinSetVisibilities, func(a, b builtinSetVisibility) int { return strings.Compare(a.Property, b.Property) }) ||
		!slices.IsSortedFunc(generatedBuiltinDeprecations, func(a, b builtinDeprecation) int { return strings.Compare(a.Member, b.Member) }) {
		t.Error("the tables are looked up by binary search, so they must be sorted")
	}
	for _, s := range generatedBuiltinSetVisibilities {
		if m := members[s.Property]; m == nil || m.Kind != KindProperty || m.IsReadonly || s.Visibility == VisibilityNone || s.Since == "" {
			t.Errorf("%s is no property of the class table with a set visibility: %+v %+v", s.Property, s, m)
		}
	}
	for _, d := range generatedBuiltinDeprecations {
		m := members[d.Member]
		if m == nil || m.Kind == KindProperty {
			t.Errorf("%s isn't a method or constant of the class table", d.Member)
			continue
		}
		if m.Removed != "" && compareBuiltinVersions(d.Since, m.Removed) >= 0 || d.Until != "" && compareBuiltinVersions(d.Since, d.Until) >= 0 {
			t.Errorf("%s is never deprecated: %+v, removed in %q", d.Member, d, m.Removed)
		}
		if strings.ContainsAny(d.Message, `'"`) || strings.HasSuffix(d.Message, `\`) {
			t.Errorf("%s: the message is quoted as it is: %s", d.Member, d.Message)
		}
	}
}
