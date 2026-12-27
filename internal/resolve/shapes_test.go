package resolve

import "testing"

func TestFieldsAtFollowsKeysIntoShapes(t *testing.T) {
	rt := ParseGenericType("string|array{db: ?array{host: string, port?: int}, name: string, 'content-type': string}|null")
	fields := rt.ShapeFields()
	if got := FieldsAt(fields, nil); len(got) != 3 || got[2].Key != "content-type" || got[2].Type.Text() != "string" {
		t.Errorf("no path: got %v", got)
	}
	if got := FieldsAt(fields, []string{"db"}); len(got) != 2 || got[0].Key != "host" || !got[1].Optional {
		t.Errorf("db: got %v", got)
	}
	if got := FieldsAt(fields, []string{"missing"}); got != nil {
		t.Errorf("a missing key: got %v", got)
	}
	if got := FieldsAt(fields, []string{"name", "x"}); got != nil {
		t.Errorf("a key of a string: got %v", got)
	}
}

func TestShapeFieldsAreFoundBesideAClass(t *testing.T) {
	for typ, want := range map[string]int{`App\Box<int>|array{a: int, b: int}`: 2, `App\Box|int`: 0, "": 0} {
		if got := len(ParseGenericType(typ).ShapeFields()); got != want {
			t.Errorf("%s has %d fields, want %d", typ, got, want)
		}
	}
}

func TestTextWritesNull(t *testing.T) {
	for _, want := range []string{"", "null", "?int", "App\\Box|App\\Bag|null", "array{a: int}"} {
		if got := ParseGenericType(want).Text(); got != want {
			t.Errorf("%q is written %q", want, got)
		}
	}
}

func TestNegatedConditionReadsItsTarget(t *testing.T) {
	rt := ParseGenericType("($x is not list<int> ? A : B)")
	if c := rt.Conditional; c == nil || !c.Negated || c.Subject != "$x" || c.Target.FullString() != "list<int>" {
		t.Errorf("read as %+v", rt.Conditional)
	}
}
