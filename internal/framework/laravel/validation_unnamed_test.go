package laravel

import (
	"slices"
	"testing"

	phpparser "github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

// A method or trait has no name while it is being typed. The declarations
// around it are still read.
func TestValidationReadsAroundUnnamedDeclarations(t *testing.T) {
	const unnamed = `
	public function () { return ['name' => 'required']; }
	public function
`
	t.Run("extensions", func(t *testing.T) {
		e := NewValidationExtensions(latestGrammar)
		e.IndexFile("file:///P.php", `<?php
use Illuminate\Support\Facades\Validator;
class P {
	public function boot() { Validator::extend('phone', fn () => true); }`+unnamed+`}`)
		if got := extensionNames(e); got != "phone" {
			t.Errorf("extensions = %q, want phone", got)
		}
	})
	t.Run("helpers", func(t *testing.T) {
		const helper = "\tpublic function rules() { return $this->shared(); }"
		for name, src := range map[string]string{
			"class": "<?php\nclass C {\n" + helper + unnamed + "}",
			"trait": "<?php\ntrait {\n" + helper + unnamed + "}\nclass C {\n" + helper + "}",
		} {
			if got := helpersIn(src, latestGrammar("")).names(); !slices.Contains(got, "shared") {
				t.Errorf("%s: helpers = %v, want shared", name, got)
			}
		}
	})
	t.Run("rule strings", func(t *testing.T) {
		src := `<?php
class R extends FormRequest {
	public function rules() { return ['a' => 'email']; }` + unnamed + `}
trait {
	public function shared() { return ['b' => 'url']; }
}
class C {` + unnamed + `
	public function shared() { return ['c' => 'uuid']; }
}`
		syn := rulesFixture.syntax(src)
		syn.Helper = func(class, method string) (RulesForm, bool) { return RulesArray, class == "C" && method == "shared" }
		var got []string
		ValidationRuleStrings(src, phpparser.Parse(src, token.Latest), syn, func(r RuleString) {
			got = append(got, r.Segments(src)[0].Name(src))
		})
		if !slices.Equal(got, []string{"email", "uuid"}) {
			t.Errorf("rule strings = %v, want email and uuid", got)
		}
	})
	t.Run("rule aliases", func(t *testing.T) {
		got := ruleAliases(`<?php
class ValidationRuleParser {
	public function () {}
	protected static function normalizeRule($rule) { return match ($rule) { 'Int' => 'Integer', default => $rule }; }
}`, latestGrammar(""))
		if got["Int"] != "Integer" {
			t.Errorf("aliases = %v, want Int for Integer", got)
		}
	})
}
