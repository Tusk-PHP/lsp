package symbols

import "testing"

func TestLookupConstantFoldsTheNamespaceAndNotTheName(t *testing.T) {
	idx := NewIndex()
	idx.RegisterBuiltins()
	idx.IndexFile("file:///foo.php", "<?php\nnamespace Foo;\nconst BARX = 1;\nclass Box { const SIZE = 1; }\nfunction run() {}\n")
	idx.IndexFile("file:///global.php", "<?php\ndefine('APP_VERSION', '1');\n")
	for fqn, want := range map[string]string{
		`Foo\BARX`:      `Foo\BARX`,
		`fOO\BARX`:      `Foo\BARX`,
		`Foo\barx`:      "",
		`Bar\BARX`:      "",
		"BARX":          "",
		"APP_VERSION":   "APP_VERSION",
		"app_version":   "",
		"PHP_EOL":       "PHP_EOL",
		`Foo\Box`:       "",
		`Foo\run`:       "",
		`Foo\Box::SIZE`: "",
		"":              "",
	} {
		got := ""
		if sym := idx.LookupConstant(fqn); sym != nil {
			got = sym.FQN
		}
		if got != want {
			t.Errorf("LookupConstant(%q) = %q, want %q", fqn, got, want)
		}
	}
}

func TestAConstantAndAClassOfTheSameNameAreBothFound(t *testing.T) {
	constant, class := "<?php\nnamespace Foo;\nconst Bar = 1;\n", "<?php\nnamespace Foo;\nclass Bar {}\n"
	for _, files := range [][]string{{constant, class}, {class, constant}} {
		idx := NewIndex()
		idx.IndexFile("file:///1.php", files[0])
		idx.IndexFile("file:///2.php", files[1])
		if sym := idx.LookupConstant(`Foo\Bar`); sym == nil || sym.Kind != KindConstant {
			t.Errorf("LookupConstant = %+v, want the constant", sym)
		}
		if sym := idx.LookupNonConstant(`Foo\Bar`); sym == nil || sym.Kind != KindClass {
			t.Errorf("LookupNonConstant = %+v, want the class", sym)
		}
	}
}

func TestLookupNonConstantLeavesClassConstantsAlone(t *testing.T) {
	idx := NewIndex()
	idx.IndexFile("file:///foo.php", "<?php\nconst BARX = 1;\nclass Box { const SIZE = 1; }\n")
	if sym := idx.LookupNonConstant("Box::SIZE"); sym == nil || sym.Kind != KindConstant {
		t.Errorf("a class constant is a member: %+v", sym)
	}
	for _, fqn := range []string{"BARX", "Missing"} {
		if sym := idx.LookupNonConstant(fqn); sym != nil {
			t.Errorf("LookupNonConstant(%q) = %+v, want nothing", fqn, sym)
		}
	}
}
