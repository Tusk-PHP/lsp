package drupal

import (
	"strings"
	"testing"
	"time"
)

func TestHookPatternMatches(t *testing.T) {
	cases := []struct {
		pattern, name string
		want          bool
	}{
		{"form_FORM_ID_alter", "form_user_login_form_alter", true},
		{"form_FORM_ID_alter", "form_alter", false},
		{"ENTITY_TYPE_insert", "node_insert", true},
		{"ENTITY_TYPE_insert", "insert", false},
		{"update_N", "update_10001", true},
		{"preprocess_HOOK", "preprocess", false},
		{"theme_suggestions_HOOK_alter", "theme_suggestions_node_alter", true},
		{"field_widget_single_element_WIDGET_TYPE_form_alter", "field_widget_single_element_string_textfield_form_alter", true},
	}
	for _, tc := range cases {
		p, ok := newHookPattern(tc.pattern)
		if !ok {
			t.Fatalf("%s isn't a pattern", tc.pattern)
		}
		if got := p.matches(strings.Split(tc.name, "_")); got != tc.want {
			t.Errorf("%s matches %s = %v, want %v", tc.pattern, tc.name, got, tc.want)
		}
	}
	// No placeholder names one hook; nothing but placeholders would match
	// any.
	for _, name := range []string{"cron", "form_alter", "FORM_ID"} {
		if _, ok := newHookPattern(name); ok {
			t.Errorf("%s was taken for a pattern", name)
		}
	}
}

// A name with many placeholders against a long hook name that doesn't match
// must not backtrack through every split.
func TestHookPatternMatchIsNotExponential(t *testing.T) {
	var pattern, name []string
	for i := 0; i < 40; i++ {
		pattern = append(pattern, "X", "a")
	}
	for i := 0; i < 400; i++ {
		name = append(name, "a")
	}
	name = append(name, "b")
	p, ok := newHookPattern(strings.Join(pattern, "_"))
	if !ok {
		t.Fatal("not a pattern")
	}
	start := time.Now()
	if p.matches(name) {
		t.Error("matched a name ending in b")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("matching took %v", elapsed)
	}
}
