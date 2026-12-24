package symbols

import "testing"

func TestBuiltinCallSinceNamesTheVersionThatAcceptsACall(t *testing.T) {
	cases := []struct {
		method, version string
		positional      int
		named           []string
		want            string
	}{
		{"mysqli_stmt::execute", "8.0", 1, nil, "8.1"},
		{"mysqli_stmt::execute", "7.4", 1, nil, "8.1"},
		{"mysqli_stmt::execute", "7.1", 1, nil, "8.1"},
		{"mysqli_stmt::execute", "8.0", 0, []string{"params"}, "8.1"},
		{"DOMXPath::__construct", "7.4", 2, nil, "8.0"},
		{"ReflectionClass::getConstants", "7.4", 1, nil, "8.0"},
		{"SplFileObject::fputcsv", "7.4", 5, nil, "8.1"},
		{"SplFileObject::fputcsv", "8.0", 1, []string{"separator", "eol"}, "8.1"},

		// The project's version takes the call.
		{"mysqli_stmt::execute", "8.0", 0, nil, ""},
		{"mysqli_stmt::execute", "8.1", 1, nil, ""},
		{"mysqli_stmt::execute", "8.6", 0, []string{"params"}, ""},
		{"SplFileObject::fputcsv", "8.0", 4, nil, ""},
		{"SplFileObject::fputcsv", "8.0", 1, []string{"separator"}, ""},
		// No version takes it.
		{"mysqli_stmt::execute", "8.0", 2, nil, ""},
		{"mysqli_stmt::execute", "8.0", 0, []string{"parameters"}, ""},
		// Named arguments are a syntax error before PHP 8.0.
		{"SplFileObject::fputcsv", "7.4", 1, []string{"eol"}, ""},
		// 7.4 reflects these variadic parameters as one, or as none.
		{"ReflectionClass::newInstance", "7.4", 3, nil, ""},
		{"ReflectionMethod::invoke", "7.4", 4, nil, ""},
		{"PDOStatement::fetchAll", "7.4", 4, nil, ""},
		// 7.4's reflection leaves this parameter out, but takes it.
		{"DOMDocument::save", "7.4", 2, nil, ""},
		// A method whose signature never changed.
		{"ArrayObject::count", "7.4", 1, nil, ""},
	}
	for _, c := range cases {
		method := newIndexForPHP(c.version).Lookup(c.method)
		if method == nil {
			t.Fatalf("%s isn't registered on PHP %s", c.method, c.version)
		}
		got, ok := BuiltinCallSince(method, c.positional, c.named, c.version)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("%s with %d arguments and %q on PHP %s: got %q, %v, want %q", c.method, c.positional, c.named, c.version, got, ok, c.want)
		}
	}
}

func TestBuiltinCallSinceFollowsAStubThatTakesTheCall(t *testing.T) {
	for _, params := range [][]ParamInfo{{{Name: "$params"}}, {{Name: "$args", IsVariadic: true}}} {
		stubbed := &Symbol{Name: "execute", FQN: "mysqli_stmt::execute", Kind: KindMethod, Source: SourceBuiltin, URI: "builtin://php/mysqli.php", Params: params}
		if since, ok := BuiltinCallSince(stubbed, 1, nil, "8.0"); ok {
			t.Errorf("a hand-written stub with %s overrides the generated signatures: got %q", params[0].Name, since)
		}
	}
}

func TestBuiltinMethodsGainParametersOnlyInLaterVersions(t *testing.T) {
	cases := []struct {
		name, version string
		want          bool
	}{
		{"execute", "8.0", true},
		{"execute", "8.1", false},
		{"fputcsv", "7.4", true},
		{"__construct", "7.4", true},
		{"__construct", "8.0", false},
		{"newInstance", "7.4", false},
		{"field_seek", "7.4", false},
		{"noSuchMethod", "7.4", false},
	}
	for _, c := range cases {
		if got := BuiltinMethodGainsParameters(c.name, c.version); got != c.want {
			t.Errorf("%s after PHP %s: got %v, want %v", c.name, c.version, got, c.want)
		}
	}
}
