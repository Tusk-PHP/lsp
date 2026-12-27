package types

import (
	"reflect"
	"testing"
)

// A rendered shape reads back as the same shape, whatever its keys hold.
func TestShapeKeysSurviveRendering(t *testing.T) {
	for raw, want := range map[string]string{
		`array{'a:b': int}`:                       `array{'a:b': int}`,
		`array{'c, d'?: X}`:                       `array{'c, d'?: X}`,
		`array{'k{': int, "l>": int}`:             `array{'k{': int, 'l>': int}`,
		`array{'really?': int}`:                   `array{'really?': int}`,
		`array{"it's": int}`:                      `array{"it's": int}`,
		`array{'name': int, 'first-name': int}`:   `array{name: int, first-name: int}`,
		`array{Foo::BAR: int, Foo::BAZ?: string}`: `array{Foo::BAR: int, Foo::BAZ?: string}`,
		`array{0: int, -1: int, string}`:          `array{0: int, -1: int, string}`,
		`object{'x:y': array{'z:': int}}`:         `object{'x:y': array{'z:': int}}`,
	} {
		expr := ParseTypeExpr(raw)
		got := expr.String()
		if got != want {
			t.Errorf("%s renders as %s, want %s", raw, got, want)
		}
		if again := ParseTypeExpr(got); !reflect.DeepEqual(again, expr) {
			t.Errorf("%s reads back as %+v, want %+v", got, again.ShapeFields, expr.ShapeFields)
		}
		if expr.Name != "array" {
			continue
		}
		fields := ParseArrayShape(raw)
		for i, f := range fields {
			if f.Key != expr.ShapeFields[i].Key || f.Optional != expr.ShapeFields[i].Optional {
				t.Errorf("%s: field %d is %+v, want %+v", raw, i, f, expr.ShapeFields[i])
			}
		}
	}
}
