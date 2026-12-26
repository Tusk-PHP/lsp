package parser

import (
	"reflect"
	"testing"

	"github.com/Tusk-PHP/parser/token"
)

// WooCommerce and many other plugins define their constants through a method
// of their own that calls define().
func TestFileNodeDefinesThroughAMethodOfTheClass(t *testing.T) {
	file := ParseFile(`<?php
class Plugin {
    public function boot() {
        $this->define('PLUGIN_DIR', __DIR__);
        $this?->DEFINE('OTHER_CASE', 1);
        self::define('BY_SELF', 2);
        static::flag('BY_FLAG');
        $this->swapped(3, 'SWAPPED');
        $this->define(value: 4, name: 'NAMED');
        array_map(fn () => $this->define('IN_CLOSURE', 5), []);
        $this->define($name, 1);
        $this->define('not a name', 1);
        $this->define('NO_VALUE');
        $this->changed('CHANGED', 1);
        $this->later('LATER', 1);
        $this->missing('MISSING', 1);
        $other->define('OTHER_OBJECT', 1);
        Other::define('OTHER_CLASS', 1);
        $anonymous = new class { public function f() { $this->define('ANONYMOUS', 1); } };
        $this->define('AFTER', 6);
    }
    private function define($name, $value) { if (!defined($name)) { define($name, $value); } }
    private static function flag(string $name) { define($name, true); }
    private function swapped($value, $name) { \define($name, $value); }
    private function changed($name, $value) { $name = 'X_' . $name; define($name, $value); }
    private function later($name, $value) { return function ($name) { define($name, 1); }; }
    abstract function bare($name);
}
trait Defines {
    public function boot() { $this->set('IN_TRAIT', 7); }
    private function set($name, $value) { define($name, $value); }
}
class Unrelated { public function f() { $this->define('UNRELATED', 1); } }
`, token.Latest)
	type got struct{ Name, Value string }
	var defines []got
	for _, d := range file.Defines {
		defines = append(defines, got{d.Name, d.Value})
	}
	want := []got{
		{"PLUGIN_DIR", "__DIR__"}, {"OTHER_CASE", "1"}, {"BY_SELF", "2"}, {"BY_FLAG", "true"}, {"SWAPPED", "3"},
		{"NAMED", "4"}, {"IN_CLOSURE", "5"}, {"AFTER", "6"}, {"IN_TRAIT", "7"},
	}
	if !reflect.DeepEqual(defines, want) {
		t.Fatalf("defines:\n got %+v\nwant %+v", defines, want)
	}
	if d := file.Defines[0]; d.StartLine != 3 || d.StartCol != 23 {
		t.Errorf("PLUGIN_DIR is at %d:%d", d.StartLine, d.StartCol)
	}
}
