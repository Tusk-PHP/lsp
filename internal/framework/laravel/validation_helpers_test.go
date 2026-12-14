package laravel

import (
	"strconv"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/lexer"
	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const helperFixture = `<?php
namespace App\Services;

use App\Rules\PostRules;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Validator;

class Importer
{
    use \App\Concerns\NameRules;
    use \Illuminate\Foundation\Validation\ValidatesRequests;

    public function run(array $data, Request $request)
    {
        Validator::make($data, ['title' => self::titleRules(), 'body' => PostRules::body(), ...$this->rules()], ['title.required' => $this->messages()]);
        $request->validate(['slug' => static::slugRules()]);
        $this->validate($request, $this->authorRules());
        validator($data, $this->all());
    }

    private static function titleRules() { return 'required|max:5'; }
    private static function slugRules() { return ['alpha_dash']; }
    public function rules() { return ['name' => $this->nameRules()]; }
    public function authorRules() { return ['author' => $this->authorField()]; }
    public function authorField() { return ['string']; }
    public function all() { return [...$this->rules(), 'extra' => 'string']; }
    public function messages() { return ['x' => 'y']; }
    public function unused() { return ['required']; }
}

class PostRequest extends \Illuminate\Foundation\Http\FormRequest
{
    public function rules() { return ['tags' => $this->tagRules()]; }
    public function tagRules() { return ['array']; }
}

class NotARequest
{
    public function rules() { return ['tags' => $this->tagRules()]; }
    public function tagRules() { return ['array']; }
}
`

func TestValidationHelpers(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFileWithSource("file:///vendor/FormRequest.php", "<?php\nnamespace Illuminate\\Foundation\\Http;\nclass FormRequest {}\n", symbols.SourceVendor)
	idx.IndexFileWithSource("file:///app/NameRules.php", "<?php\nnamespace App\\Concerns;\ntrait NameRules { public function nameRules() { return ['string']; } }\n", symbols.SourceProject)
	idx.IndexFileWithSource("file:///app/Importer.php", helperFixture, symbols.SourceProject)
	h := NewValidationHelpers(idx.GrammarOf)
	h.IndexFile("file:///app/Importer.php", helperFixture)
	for _, tc := range []struct {
		class, method string
		want          RulesForm
	}{
		{`App\Services\Importer`, "titleRules", FieldRules},
		{`App\Services\Importer`, "slugRules", FieldRules},
		{`App\Rules\PostRules`, "body", FieldRules},
		{`App\Services\Importer`, "rules", RulesArray},
		{`App\Services\Importer`, "authorRules", RulesArray},
		{`App\Services\Importer`, "authorField", FieldRules},
		{`App\Services\Importer`, "all", RulesArray},
		{`App\Concerns\NameRules`, "nameRules", FieldRules},
		{`App\Services\PostRequest`, "tagRules", FieldRules},
		{`App\Services\Importer`, "messages", 0},
		{`App\Services\Importer`, "unused", 0},
		{`App\Services\NotARequest`, "tagRules", 0},
		{`App\Services\Other`, "titleRules", 0},
	} {
		form, ok := h.Form(idx, tc.class, tc.method)
		if ok != (tc.want != 0) || form != tc.want {
			t.Errorf("%s::%s: %v %v, want %v", tc.class, tc.method, form, ok, tc.want)
		}
	}
	h.IndexFile("file:///app/Importer.php", "")
	if _, ok := h.Form(idx, `App\Services\Importer`, "titleRules"); ok {
		t.Error("a removed file's helpers go")
	}
	var none *ValidationHelpers
	if _, ok := none.Form(idx, `App\Services\Importer`, "titleRules"); ok {
		t.Error("a nil set has none")
	}
}

const helperEdgeFixture = `<?php
namespace App {
use Illuminate\Support\Facades\Validator;

Validator::make($data, ['top' => Rules::topRules(), 'self' => self::nothing()]);
Validator::make(...$arguments);

trait SharedRules
{
    public function sharedRules() { return ['string']; }
    abstract public function declared();
}

class Component
{
    public function save($field, $rules)
    {
        $this->validateOnly($field, ['only' => $this->onlyRules()]);
        $this->validate(['livewire' => $this->livewireRules()], $this->messages());
        $this->validate($rules, $this->messages());
    }

    public function onlyRules() { return ['string']; }
    public function livewireRules() { return ['string']; }
    public function messages() { return []; }
}

class Form
{
    use SharedRules, \Illuminate\Foundation\Validation\ValidatesRequests;

    protected $rules = ['title' => 'required'];

    public function save(\Illuminate\Http\Request $request, $field)
    {
        $this->validateWithBag('bag', $request, ['bagged' => $this->baggedRules()]);
        $this->validate($request, ['controller' => $this->controllerRules(), 'self' => self::selfRules(), 'shared' => $this->sharedRules()]);
        validator($data, ['helper' => $this->validatorRules()]);
        $request->validate($this->dynamicRules);
        $request->validate([, 'a' => 'required', 'b' => $other->rules(), 'c' => $class::rules(), 'd' => parent::rules()]);
        $request->validate(...$arguments);
        $request->validate(['alias' => $this->aliasRules(), 'list' => $this->listRules()]);
        $request->validate($this->keyedListRules());
        $request->validate([...$this->spreadRules(), 'x' => 'string']);
        $fn = function () use ($request) {
            $request->validate(['closure' => $this->closureRules()]);
            return ['ignored' => $this->ignoredRules()];
        };
        function inner($request) { $request->validate(['inner' => 'string']); }
    }

    public function rules() { return ['r' => $this->notARequestsRules()]; }

    public function baggedRules() { return ['string']; }
    public function controllerRules() { return ['string']; }
    public static function selfRules() { return ['string']; }
    public function validatorRules() { return ['string']; }
    public function closureRules() { return ['string']; }
    public function messages() { return []; }
    public function varRules() { return $rules; }

    public function aliasRules() { return $this->aliasedRules(); }
    public function aliasedRules() { return ['string']; }
    public function listRules() { return [, ...$this->listedRules()]; }
    public function listedRules() { return ['string']; }
    public function keyedListRules() { return ['k' => 'string', ...$this->keyedSpreadRules()]; }
    public function keyedSpreadRules() { return ['s' => 'string']; }
    public function spreadRules() { return ['t' => 'string']; }

    public function loopA() { return ['a' => $this->loopB()]; }
    public function loopB() { return ['b' => $this->loopA()]; }
}
}
`

func TestValidationHelpersFollowEveryCallForm(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFileWithSource("file:///app/Form.php", helperEdgeFixture, symbols.SourceProject)
	h := NewValidationHelpers(idx.GrammarOf)
	h.IndexFile("file:///app/Form.php", "<?php\nclass Form { public function rules() { return ['a' => $this->stale()]; } }\n")
	h.IndexFile("file:///app/Form.php", helperEdgeFixture)
	h.IndexFile("file:///app/Plain.php", "<?php\necho 1;\n")
	for _, tc := range []struct {
		class, method string
		want          RulesForm
	}{
		{`App\Rules`, "topRules", FieldRules},
		{`App\SharedRules`, "sharedRules", FieldRules},
		{`App\Form`, "baggedRules", FieldRules},
		{`App\Component`, "onlyRules", 0},
		{`App\Component`, "livewireRules", 0},
		{`App\Component`, "messages", 0},
		{`App\Form`, "controllerRules", FieldRules},
		{`App\Form`, "selfRules", FieldRules},
		{`App\Form`, "validatorRules", FieldRules},
		{`App\Form`, "closureRules", FieldRules},
		{`App\Form`, "aliasRules", FieldRules},
		{`App\Form`, "aliasedRules", FieldRules},
		{`App\Form`, "listRules", FieldRules},
		{`App\Form`, "listedRules", FieldRules},
		{`App\Form`, "keyedListRules", RulesArray},
		{`App\Form`, "keyedSpreadRules", RulesArray},
		{`App\Form`, "spreadRules", RulesArray},
		{`App\Form`, "notARequestsRules", 0},
		{`App\Form`, "messages", 0},
		{`App\Form`, "varRules", 0},
		{`App\Form`, "ignoredRules", 0},
		{`App\Form`, "loopA", 0},
		{`App\Form`, "nothing", 0},
		{`App\Form`, "stale", 0},
		{`App\Other`, "baggedRules", 0},
		{`App\Other`, "aliasedRules", 0},
		{"", "baggedRules", 0},
	} {
		form, ok := h.Form(idx, tc.class, tc.method)
		if ok != (tc.want != 0) || form != tc.want {
			t.Errorf("%s::%s: %v %v, want %v", tc.class, tc.method, form, ok, tc.want)
		}
	}
	var none *ValidationHelpers
	none.IndexFile("file:///app/Form.php", helperEdgeFixture)
}

func TestRuleStringsInHelperMethodsAndMayHoldRules(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFileWithSource("file:///vendor/FormRequest.php", "<?php\nnamespace Illuminate\\Foundation\\Http;\nclass FormRequest {}\n", symbols.SourceVendor)
	idx.IndexFileWithSource("file:///app/Form.php", helperEdgeFixture, symbols.SourceProject)
	idx.IndexFileWithSource("file:///app/Importer.php", helperFixture, symbols.SourceProject)
	h := NewValidationHelpers(idx.GrammarOf)
	h.IndexFile("file:///app/Form.php", helperEdgeFixture)
	h.IndexFile("file:///app/Importer.php", helperFixture)
	rules := NewValidationRules(idx, NewValidationExtensions(idx.GrammarOf), h, func(string) string { return "" })

	seen := map[string]bool{}
	for _, src := range []string{helperEdgeFixture, helperFixture} {
		syn := rules.SyntaxOf(resolve.NewResolver(idx), parser.ParseFile(src, token.Latest))
		file := phpparser.Parse(src, token.Latest)
		for needle, want := range map[string]bool{
			"sharedRules() { return ['string":             true,
			"baggedRules() { return ['string":             true,
			"keyedSpreadRules() { return ['s' => 'string": true,
			"tagRules() { return ['array":                 true,
			"public function rules() { return ['tags' =>": false,
			"unused() { return ['required":                false,
		} {
			i := strings.Index(src, needle)
			if i < 0 {
				continue
			}
			seen[needle] = true
			_, _, ok := ValidationRuleAt(src, file, syn, uint32(i+len(needle)-1))
			if ok != want {
				t.Errorf("in %q: a rule string %v, want %v", needle, ok, want)
			}
		}
	}

	if len(seen) != 6 {
		t.Fatalf("only %d of the 6 places are in the fixtures: %v", len(seen), seen)
	}

	const callSrc = "<?php $request->validate([]);"
	const plainSrc = "<?php\nreturn ['string'];\n"
	var none *ValidationRules
	if none.MayHoldRules(lexer.LexSource(callSrc, token.Latest), callSrc, "", "") {
		t.Error("nil rules hold rules")
	}
	plain := lexer.LexSource(plainSrc, token.Latest)
	for _, tc := range []struct {
		tokens             []lexer.Token
		src, class, method string
		want               bool
	}{
		{lexer.LexSource(callSrc, token.Latest), callSrc, "", "", true},
		{plain, plainSrc, `App\Form`, "baggedRules", true},
		{plain, plainSrc, `App\Form`, "messages", false},
	} {
		if got := rules.MayHoldRules(tc.tokens, tc.src, tc.class, tc.method); got != tc.want {
			t.Errorf("MayHoldRules(%s::%s) = %v, want %v", tc.class, tc.method, got, tc.want)
		}
	}
}

const helperReceiverFixture = `<?php
namespace App;

use Illuminate\Http\Request;
use Livewire\Component;

class SchemaImporter
{
    public function run(Request $request, $untyped)
    {
        $this->schema->validate($this->payload());
        $untyped->validate(['a' => $this->untypedRules()]);
        $request->validate(['b' => $this->typedRules()]);
        request()->validate(['c' => $this->helperRequestRules()]);
        $request->validate(messages: ['x' => $this->namedMessages()], rules: ['d' => $this->namedRules()]);
        $request->other(['e' => $this->otherRules()]);
    }

    public function payload() { return ['title' => 'Hello']; }
    public function untypedRules() { return ['string']; }
    public function typedRules() { return ['string']; }
    public function helperRequestRules() { return ['string']; }
    public function namedMessages() { return 'Needed'; }
    public function namedRules() { return ['string']; }
    public function otherRules() { return ['string']; }
}

class CreatePost extends Component
{
    public function save(array $rules)
    {
        $this->validate($rules, $this->messages());
    }

    public function messages() { return ['name.required' => 'Please enter a name']; }
}
`

func TestValidationHelpersTypeTheReceiverAtQueryTime(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFileWithSource("file:///vendor/Request.php", "<?php\nnamespace Illuminate\\Http;\nclass Request {}\n", symbols.SourceVendor)
	idx.IndexFileWithSource("file:///vendor/Component.php", "<?php\nnamespace Livewire;\nclass Component {}\n", symbols.SourceVendor)
	idx.IndexFileWithSource("file:///app/Helpers.php", helperReceiverFixture, symbols.SourceProject)
	h := NewValidationHelpers(idx.GrammarOf)
	h.IndexFile("file:///app/Helpers.php", helperReceiverFixture)
	for _, tc := range []struct {
		class, method string
		want          RulesForm
	}{
		{`App\SchemaImporter`, "payload", 0},
		{`App\SchemaImporter`, "untypedRules", 0},
		{`App\SchemaImporter`, "typedRules", FieldRules},
		{`App\SchemaImporter`, "helperRequestRules", FieldRules},
		{`App\SchemaImporter`, "namedMessages", 0},
		{`App\SchemaImporter`, "namedRules", FieldRules},
		{`App\SchemaImporter`, "otherRules", 0},
		{`App\CreatePost`, "messages", 0},
	} {
		form, ok := h.Form(idx, tc.class, tc.method)
		if ok != (tc.want != 0) || form != tc.want {
			t.Errorf("%s::%s: %v %v, want %v", tc.class, tc.method, form, ok, tc.want)
		}
	}
}

const helperChainFixture = `<?php
namespace App;

class Lib
{
    public static function name() { return ['required', 'string']; }
}

trait ProfileValidationRules
{
    protected function profileRules(): array
    {
        return ['name' => Lib::name()];
    }
}

class UpdateProfile
{
    use ProfileValidationRules;

    public function update(array $input)
    {
        \Illuminate\Support\Facades\Validator::make($input, $this->profileRules());
    }
}
`

func TestValidationHelpersKeepTheCallersClass(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFileWithSource("file:///app/Profile.php", helperChainFixture, symbols.SourceProject)
	h := NewValidationHelpers(idx.GrammarOf)
	h.IndexFile("file:///app/Profile.php", helperChainFixture)
	if form, ok := h.Form(idx, `App\ProfileValidationRules`, "profileRules"); !ok || form != RulesArray {
		t.Errorf("profileRules(): %v %v", form, ok)
	}
	if form, ok := h.Form(idx, `App\Lib`, "name"); !ok || form != FieldRules {
		t.Errorf("Lib::name(), returned into a field of profileRules(): %v %v", form, ok)
	}
}

func TestValidationHelpersReadEachFileInItsGrammar(t *testing.T) {
	src := "<?php\nclass Rules {\n    public function store(\\Illuminate\\Http\\Request $request) {\n        #[Foo] $request->validate(['a' => $this->commented()]);\n        $request->validate(['b' => $this->plain()]);\n    }\n}\n"
	idx := symbols.NewIndex()
	idx.IndexFileWithSource("file:///app/Rules.php", src, symbols.SourceProject)
	h := NewValidationHelpers(func(string) phpparser.GrammarRange { return phpparser.OnlyGrammar(token.PHP74) })
	h.IndexFile("file:///app/Rules.php", src)
	if _, ok := h.Form(idx, "Rules", "commented"); ok {
		t.Error("in PHP 7.4 `#[` starts a comment")
	}
	if _, ok := h.Form(idx, "Rules", "plain"); !ok {
		t.Error("the next line is code")
	}
}

func BenchmarkMayHoldRules(b *testing.B) {
	idx := symbols.NewIndex()
	idx.IndexFileWithSource("file:///app/Form.php", helperEdgeFixture, symbols.SourceProject)
	h := NewValidationHelpers(idx.GrammarOf)
	h.IndexFile("file:///app/Form.php", helperEdgeFixture)
	rules := NewValidationRules(idx, NewValidationExtensions(idx.GrammarOf), h, func(string) string { return "" })
	var body strings.Builder
	body.WriteString("<?php\nnamespace App;\n\nclass Report\n{\n")
	for i := range 50 {
		body.WriteString("    public function line" + strconv.Itoa(i) + "(array $row): string\n    {\n        return $row['title'] . ' - ' . $row['author'];\n    }\n")
	}
	body.WriteString("}\n")
	src := body.String()
	tokens := lexer.LexSource(src, token.Latest)
	for _, tc := range []struct{ name, class, method string }{
		{"no helper", `App\Report`, "line3"},
		{"helper", `App\Form`, "baggedRules"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				rules.MayHoldRules(tokens, src, tc.class, tc.method)
			}
		})
	}
}

// A link of a helper chain in a file that only names Rules with a capital
// letter is still read: the file gate ignores case.
func TestValidationHelpersFollowAChainAcrossFiles(t *testing.T) {
	idx := symbols.NewIndex()
	h := NewValidationHelpers(idx.GrammarOf)
	for uri, src := range map[string]string{
		"file:///app/Http/Controllers/ProfileController.php": "<?php\nnamespace App\\Http\\Controllers;\n\nclass ProfileController\n{\n    use \\App\\Concerns\\ProfileFields;\n\n    public function update(\\Illuminate\\Http\\Request $request)\n    {\n        $request->validate($this->profileRules());\n    }\n}\n",
		"file:///app/Concerns/ProfileFields.php":             "<?php\nnamespace App\\Concerns;\n\nuse App\\Support\\NameRule;\n\ntrait ProfileFields\n{\n    protected function profileRules(): array\n    {\n        return ['name' => NameRule::get()];\n    }\n}\n",
		"file:///app/Support/NameRule.php":                   "<?php\nnamespace App\\Support;\n\nclass NameRule\n{\n    public static function get(): array { return ['required', 'string']; }\n}\n",
		"file:///vendor/Request.php":                         "<?php\nnamespace Illuminate\\Http;\nclass Request {}\n",
	} {
		idx.IndexFileWithSource(uri, src, symbols.SourceProject)
		h.IndexFile(uri, src)
	}
	if form, ok := h.Form(idx, `App\Concerns\ProfileFields`, "profileRules"); !ok || form != RulesArray {
		t.Errorf("profileRules(): %v %v", form, ok)
	}
	if form, ok := h.Form(idx, `App\Support\NameRule`, "get"); !ok || form != FieldRules {
		t.Errorf("NameRule::get(), returned into a field of profileRules() from another file: %v %v", form, ok)
	}
}

// A Livewire component's rules() is rules, so the helpers it calls are too.
func TestValidationHelpersInALivewireRulesMethod(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFileWithSource("file:///vendor/Component.php", "<?php\nnamespace Livewire;\nclass Component {}\n", symbols.SourceVendor)
	idx.IndexFileWithSource("file:///vendor/Form.php", "<?php\nnamespace Livewire;\nclass Form {}\n", symbols.SourceVendor)
	const src = "<?php\nnamespace App\\Livewire;\n\nclass CreatePost extends \\Livewire\\Component\n{\n    public function rules() { return ['title' => $this->titleRules()]; }\n    public function titleRules() { return ['required']; }\n}\n\nclass PostForm extends \\Livewire\\Form\n{\n    public function rules() { return ['body' => $this->bodyRules()]; }\n    public function bodyRules() { return ['string']; }\n}\n\nclass Plain\n{\n    public function rules() { return ['body' => $this->otherRules()]; }\n    public function otherRules() { return ['string']; }\n}\n"
	idx.IndexFileWithSource("file:///app/Livewire/CreatePost.php", src, symbols.SourceProject)
	h := NewValidationHelpers(idx.GrammarOf)
	h.IndexFile("file:///app/Livewire/CreatePost.php", src)
	for _, tc := range []struct {
		class, method string
		want          RulesForm
	}{
		{`App\Livewire\CreatePost`, "titleRules", FieldRules},
		{`App\Livewire\PostForm`, "bodyRules", FieldRules},
		{`App\Livewire\Plain`, "otherRules", 0},
	} {
		form, ok := h.Form(idx, tc.class, tc.method)
		if ok != (tc.want != 0) || form != tc.want {
			t.Errorf("%s::%s: %v %v, want %v", tc.class, tc.method, form, ok, tc.want)
		}
	}
}

// A closure's parameter doesn't take the class of a method parameter of the
// same name; one it imports with use does, and an arrow function sees it
// unless its own parameter hides it.
func TestValidationHelpersScopeClosureParameters(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFileWithSource("file:///vendor/Request.php", "<?php\nnamespace Illuminate\\Http;\nclass Request {}\n", symbols.SourceVendor)
	const src = "<?php\nnamespace App;\n\nuse Illuminate\\Http\\Request;\n\nclass Importer\n{\n    public function run(Request $request, array $rows)\n    {\n        array_map(function ($request) { $request->validate($this->shadowedRules()); }, $rows);\n        array_map(function () use ($request) { $request->validate($this->importedRules()); }, $rows);\n        array_map(fn () => $request->validate($this->arrowRules()), $rows);\n        array_map(fn ($request) => $request->validate($this->hiddenRules()), $rows);\n    }\n    public function shadowedRules() { return ['a' => 'x']; }\n    public function importedRules() { return ['a' => 'x']; }\n    public function arrowRules() { return ['a' => 'x']; }\n    public function hiddenRules() { return ['a' => 'x']; }\n}\n"
	idx.IndexFileWithSource("file:///app/Importer.php", src, symbols.SourceProject)
	h := NewValidationHelpers(idx.GrammarOf)
	h.IndexFile("file:///app/Importer.php", src)
	for method, want := range map[string]bool{"shadowedRules": false, "importedRules": true, "arrowRules": true, "hiddenRules": false} {
		if _, ok := h.Form(idx, `App\Importer`, method); ok != want {
			t.Errorf("%s follows: %v, want %v", method, ok, want)
		}
	}
}

func TestContainsFold(t *testing.T) {
	for _, tc := range []struct {
		s, sub string
		want   bool
	}{
		{"ProfileRules", "rules", true},
		{"VALIDATOR", "alidat", true},
		{"rule", "rules", false},
		{"", "rules", false},
	} {
		if got := containsFold(tc.s, tc.sub); got != tc.want {
			t.Errorf("containsFold(%q, %q) = %v", tc.s, tc.sub, got)
		}
	}
}
