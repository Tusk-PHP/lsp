package symfony

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Tusk-PHP/parser/ast"
)

// describeRenders writes what a file renders: the names, the method or
// attribute, and the text of the data passed.
func describeRenders(source string) string {
	var b strings.Builder
	for _, r := range parseTwigRenders("file:///C.php", source) {
		fmt.Fprintf(&b, "%s %s%s", strings.Join(r.names, ","), r.method, r.attribute)
		for _, span := range r.data {
			b.WriteString(" " + span.Text(source))
		}
		b.WriteString("\n")
	}
	return b.String()
}

func TestParseTwigRenders(t *testing.T) {
	tests := []struct{ name, body, want string }{
		{"render", `$this->render('a.html.twig', ['a' => 1]);`, "a.html.twig render ['a' => 1]\n"},
		{"renderView", `$this->renderView('a.html.twig', $data);`, "a.html.twig renderView $data\n"},
		{"stream", `$this->stream('a.html.twig', compact('x'));`, "a.html.twig stream compact('x')\n"},
		{"renderBlock's data is its third argument", `$this->renderBlock('a.html.twig', 'body', ['a' => 1]);`, "a.html.twig renderBlock ['a' => 1]\n"},
		{"named arguments", `$this->render(parameters: ['a' => 1], view: 'a.html.twig');`, "a.html.twig render ['a' => 1]\n"},
		{"Environment's named arguments", `$twig->render(name: 'a.html.twig', context: ['a' => 1]);`, "a.html.twig render ['a' => 1]\n"},
		{"either of two templates", `$this->render($x ? 'a.html.twig' : 'b.html.twig', ['a' => 1]);`, "a.html.twig,b.html.twig render ['a' => 1]\n"},
		{"no data", `$this->render('a.html.twig');`, ""},
		{"no arguments", `$this->render(); 'a.html.twig';`, ""},
		{"a name built at run time", `$this->render($name . '.html.twig', ['a' => 1]);`, ""},
		{"unpacked arguments", `$this->render(...['a.html.twig', []]);`, ""},
		{"another method", `$this->load('a.html.twig', ['a' => 1]);`, ""},
		{"an email in one chain", `(new TemplatedEmail())->to('x')->htmlTemplate('a.html.twig')->context(['a' => 1]);`, "a.html.twig htmlTemplate ['a' => 1]\n"},
		{"an email's context first", `(new TemplatedEmail())->context(['a' => 1])->textTemplate('a.txt.twig')->htmlTemplate('a.html.twig');`, "a.html.twig,a.txt.twig htmlTemplate ['a' => 1]\n"},
		{"an email in steps", `$email = new TemplatedEmail(); $email->htmlTemplate('a.html.twig'); $email->context(['a' => 1]);`, "a.html.twig htmlTemplate ['a' => 1]\n"},
		{"an email's chain continued", `$email = (new TemplatedEmail())->htmlTemplate('a.html.twig'); $email->context(['a' => 1]);`, "a.html.twig htmlTemplate ['a' => 1]\n"},
		{"two emails in one variable", `$email = (new TemplatedEmail())->htmlTemplate('a.html.twig')->context(['a' => 1]); $email = (new TemplatedEmail())->htmlTemplate('b.html.twig')->context(['b' => 1]);`, "a.html.twig htmlTemplate ['a' => 1]\nb.html.twig htmlTemplate ['b' => 1]\n"},
		{"an email with no context", `(new TemplatedEmail())->htmlTemplate('a.html.twig');`, ""},
		{"an email with no template", `$this->context([1]); $this->htmlTemplate(); 'a.html.twig';`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := describeRenders("<?php\nclass C { function f() { " + tt.body + " } }"); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// A variable is one email's only inside the function that has it.
func TestParseTwigEmailsPerFunction(t *testing.T) {
	src := `<?php class C {
    function a($email) { $email->htmlTemplate('a.html.twig'); }
    function b($email) { $email->context(['a' => 1]); }
}
function c($email) { $email->htmlTemplate('a.html.twig'); }
function d($email) { $email->context(['a' => 1]); }`
	if got := describeRenders(src); got != "" {
		t.Errorf("two functions' emails were joined: %q", got)
	}
}

func TestParseTwigTemplateAttribute(t *testing.T) {
	src := `<?php
#[Template('invoke.html.twig')]
class C {
    #[Template('show.html.twig')]
    public function show() {
        if ($x) { return ['a' => 1]; }
        $f = function () { return ['closure' => 1]; };
        $o = new class { function m() { return ['anonymous' => 1]; } };
        return ['b' => 2];
    }
    #[Other, Template(template: 'named.html.twig')]
    public function named() { return $data; }
    #[Template('void.html.twig')]
    public function nothing() { return; }
    #[Template('abstract.html.twig')]
    abstract public function none();
    #[Template]
    public function noName() { return ['a' => 1]; }
    public function plain() { return ['a' => 1]; }
    public function __invoke() { return ['c' => 3]; }
}`
	want := "invoke.html.twig Template ['c' => 3]\n" +
		"show.html.twig Template ['a' => 1] ['b' => 2]\n" +
		"named.html.twig Template $data\n"
	got := describeRenders(src)
	for _, line := range strings.SplitAfter(want, "\n") {
		if !strings.Contains(got, line) {
			t.Errorf("no render %q in:\n%s", line, got)
		}
	}
	if len(got) != len(want) {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestTwigDataKeepsWhatFilesRender(t *testing.T) {
	d := NewTwigData()
	one := `<?php $this->render('a.html.twig', ['a' => 1]); $this->render('b.html.twig', ['b' => 1]);`
	d.IndexFile("file:///1.php", one)
	d.IndexFile("file:///2.php", `<?php $this->render('a.html.twig', ['a' => 2]);`)
	d.IndexFile("file:///3.php", `<?php echo 'nothing';`)
	if got := len(d.rendersOf([]string{"a.html.twig"})); got != 2 {
		t.Errorf("a.html.twig has %d renders, want 2", got)
	}
	if got := len(d.rendersOf([]string{"b.html.twig", "a.html.twig"})); got != 3 {
		t.Errorf("under two names: %d renders, want 3", got)
	}
	gen := d.Generation()
	d.IndexFile("file:///1.php", one)
	if d.Generation() != gen {
		t.Error("the same source changed the generation")
	}
	d.IndexFile("file:///1.php", `<?php $this->render('b.html.twig', ['b' => 1]);`)
	if got := d.rendersOf([]string{"a.html.twig"}); d.Generation() == gen || len(got) != 1 || got[0].uri != "file:///2.php" {
		t.Errorf("after an edit: %+v", got)
	}
	d.IndexFile("file:///1.php", "")
	if got := d.rendersOf([]string{"b.html.twig"}); len(got) != 0 {
		t.Errorf("a deleted file still renders: %+v", got)
	}
	if len(d.files) != 1 || len(d.byName) != 1 {
		t.Errorf("kept %d files and %d names, want 1 and 1", len(d.files), len(d.byName))
	}
	var none *TwigData
	none.IndexFile("file:///1.php", one)
	if none.Generation() != 0 || none.rendersOf([]string{"a.html.twig"}) != nil {
		t.Error("a nil index answered")
	}
}

// Renders are listed in the same order however the files were indexed.
func TestTwigDataOrder(t *testing.T) {
	d := NewTwigData()
	for _, uri := range []string{"file:///b.php", "file:///a.php"} {
		d.IndexFile(uri, `<?php $this->render('a.html.twig', ['x' => 1]); $this->render('a.html.twig', ['y' => 1]);`)
	}
	var got []string
	last := ast.Span{}
	for _, r := range d.rendersOf([]string{"a.html.twig"}) {
		got = append(got, r.uri)
		if len(got) == 2 && r.data[0].Start < last.Start {
			t.Error("renders in one file are out of order")
		}
		last = r.data[0]
	}
	if strings.Join(got, " ") != "file:///a.php file:///a.php file:///b.php file:///b.php" {
		t.Errorf("order: %v", got)
	}
}
