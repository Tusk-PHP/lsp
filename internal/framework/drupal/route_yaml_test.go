package drupal

import (
	"strings"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// at returns text without its | and where that was.
func at(t *testing.T, text string) (string, textpos.Position) {
	t.Helper()
	before, after, ok := strings.Cut(text, "|")
	if !ok {
		t.Fatalf("no cursor in %q", text)
	}
	return before + after, textpos.Position{Line: strings.Count(before, "\n"), Character: len(before) - strings.LastIndexByte(before, '\n') - 1}
}

func TestYAMLReferences(t *testing.T) {
	const routing, menu = "file:///m/shop.routing.yml", "file:///m/shop.links.menu.yml"
	for _, c := range []struct {
		uri, text string
		want      YAMLReference
	}{
		{routing, "a:\n  defaults:\n    _controller: '\\Drupal\\shop\\Con|troller::page'", YAMLReference{Kind: CallableReference, Text: `\Drupal\shop\Controller::page`, Partial: `\Drupal\shop\Con`, Class: `Drupal\shop\Controller`, Method: "page"}},
		{routing, "    _controller: '\\A\\B::pa|ge' # c", YAMLReference{Kind: CallableReference, Text: `\A\B::page`, Partial: `\A\B::pa`, Class: `A\B`, Method: "page", OnMethod: true}},
		{routing, "    _custom_access: 'shop.access:ch|eck'", YAMLReference{Kind: CallableReference, Text: "shop.access:check", Partial: "shop.access:ch", Class: "shop.access", Method: "check", OnMethod: true}},
		{routing, "    _title_callback: \"\\\\A\\\\B::t|\"", YAMLReference{Kind: CallableReference, Text: `\A\B::t`, Partial: `\A\B::t`, Class: `A\B`, Method: "t", OnMethod: true}},
		{routing, "    _controller: \\A\\Invok|able", YAMLReference{Kind: CallableReference, Text: `\A\Invokable`, Partial: `\A\Invok`, Class: `A\Invokable`}},
		{routing, "    _form: '\\A\\Fo|rm'", YAMLReference{Kind: CallableReference, Text: `\A\Form`, Partial: `\A\Fo`, Class: `A\Form`}},
		{routing, "    _entity_form: 'node.ed|it'", YAMLReference{Kind: EntityFormReference, Text: "node.edit", Partial: "node.ed", Class: "node", Method: "edit"}},
		{routing, "    _entity_form: no|de", YAMLReference{Kind: EntityFormReference, Text: "node", Partial: "no", Class: "node", Method: "default"}},
		{routing, "    _entity_list: 'no|de'", YAMLReference{Kind: EntityListReference, Text: "node", Partial: "no", Class: "node"}},
		{routing, "route_callbacks:\n  # why\n  - '\\A\\B::x'\n\n  - '\\A\\C::rou|tes'", YAMLReference{Kind: CallableReference, Text: `\A\C::routes`, Partial: `\A\C::rou`, Class: `A\C`, Method: "routes", OnMethod: true}},
		{routing, "a: { defaults: { _form: '\\A\\F|', x: y } }", YAMLReference{Kind: CallableReference, Text: `\A\F`, Partial: `\A\F`, Class: `A\F`}},
		{routing, "a:\n  alias: shop.b|", YAMLReference{Kind: RouteReference, Text: "shop.b", Partial: "shop.b"}},
		{menu, "a:\n  route_name: shop.se|ttings\r\n", YAMLReference{Kind: RouteReference, Text: "shop.settings", Partial: "shop.se"}},
		{menu, "a:\n  route_name: '<fr|ont>'", YAMLReference{Kind: RouteReference, Text: "<front>", Partial: "<fr"}},
		{menu, "a:\n  route_name: |", YAMLReference{Kind: RouteReference}},
		{menu, "a:\n  route_name: '|", YAMLReference{Kind: RouteReference}},
		{menu, "a:\n  route_name: ''|", YAMLReference{}},
		{menu, "a:\n  base_route: sh|", YAMLReference{Kind: RouteReference, Text: "sh", Partial: "sh"}},
		{menu, "a:\n  appears_on:\n  - shop.a\n  - sh|op.b", YAMLReference{Kind: RouteReference, Text: "shop.b", Partial: "sh"}},
		{menu, "a:\n  appears_on:\n    - |", YAMLReference{Kind: RouteReference}},
		{menu, "a:\n  appears_on: [shop.a, sh|op.b]", YAMLReference{Kind: RouteReference, Text: "shop.b", Partial: "sh"}},
		{menu, "a:\n  title: sh|op", YAMLReference{}},
		{menu, "a:\n  route_na|me: shop", YAMLReference{}},
		{menu, "a:\n  # route_name: sh|op", YAMLReference{}},
		{menu, "a:\n  route_name: shop # no|t", YAMLReference{}},
		{menu, "- sh|op", YAMLReference{}},
		{menu, "x\n- sh|op", YAMLReference{}},
		{menu, "    _form: '\\A\\F|'", YAMLReference{}},
		{routing, "a:\n  route_name: sh|op", YAMLReference{}},
		{"file:///m/shop.services.yml", "    route_name: sh|op", YAMLReference{}},
	} {
		source, pos := at(t, c.text)
		got, ok := YAMLReferenceAt(c.uri, source, pos)
		if got != c.want || ok != (c.want != YAMLReference{}) {
			t.Errorf("%q = %+v, %v; want %+v", c.text, got, ok, c.want)
		}
	}
	for _, pos := range []textpos.Position{{Line: 9}, {Line: 0, Character: 99}} {
		if got, ok := YAMLReferenceAt(menu, "route_name: x", pos); ok {
			t.Errorf("%v, outside the text = %+v", pos, got)
		}
	}
}

// Reading a routing file grows with its size, whatever is in it.
func TestRoutingFilesAreReadInLinearTime(t *testing.T) {
	for _, unit := range []string{"[", "{", "- ", "'", "\"\\", "a: ", ":", "#", " ", "a:\n", "- x\n", "\n", "{a: [", ",", "route_callbacks:\n- x\n"} {
		source := strings.Repeat(unit, 1<<19/len(unit))
		start := time.Now()
		readRouting(source)
		YAMLReferenceAt("x.links.menu.yml", source, textpos.Position{Line: strings.Count(source, "\n"), Character: 0})
		YAMLReferenceAt("x.links.menu.yml", source, textpos.Position{Line: max(0, strings.Count(source, "\n")-1), Character: 2})
		if took := time.Since(start); took > 3*time.Second {
			t.Errorf("%q repeated took %v", unit, took)
		}
	}
	for _, unit := range []string{"@A(", "{", "a={", "\"x\"=", "\"", "(\"x\","} {
		doc := "@X(" + strings.Repeat(unit, 1<<19/len(unit))
		start := time.Now()
		annotationsIn(doc)
		if took := time.Since(start); took > 3*time.Second {
			t.Errorf("annotation of %q took %v", unit, took)
		}
	}
}
