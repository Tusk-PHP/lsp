package symbols

import (
	"bytes"
	"compress/gzip"
	"testing"
)

func TestPHPManualDocOfABuiltinFunction(t *testing.T) {
	doc := PHPManualDoc(&Symbol{Name: "parse_url", Kind: KindFunction, URI: "builtin", Source: SourceBuiltin}, nil)
	if doc == nil {
		t.Fatal("parse_url has a manual page")
	}
	if doc.Summary != "Parse a URL and return its components." {
		t.Errorf("summary = %q", doc.Summary)
	}
	if doc.Params["$url"] != "The URL to parse." {
		t.Errorf("$url = %q", doc.Params["$url"])
	}
	if doc.Returns == "" {
		t.Error("parse_url documents its return value")
	}
}

func TestPHPManualDocOfABuiltinMethodIsTheDeclaringClasssPage(t *testing.T) {
	format := &Symbol{Name: "format", Kind: KindMethod, URI: "builtin", Source: SourceBuiltin}
	doc := PHPManualDoc(format, &Symbol{Name: "DateTime", FQN: "DateTime", Kind: KindClass, Source: SourceBuiltin})
	if doc == nil || doc.Summary != "Returns date formatted according to given format." {
		t.Fatalf("DateTime::format: %+v", doc)
	}
	if got := PHPManualDoc(format, nil); got != nil {
		t.Errorf("a method without its class has no page: %+v", got)
	}
}

func TestPHPManualDocIsOnlyForPHPsOwnBuiltins(t *testing.T) {
	for name, sym := range map[string]*Symbol{
		"project function": {Name: "parse_url", Kind: KindFunction, URI: "file:///app.php", Source: SourceProject},
		"framework stub":   {Name: "parse_url", Kind: KindFunction, URI: "builtin://laravel/helpers.php", Source: SourceBuiltin},
		"undocumented":     {Name: "no_such_function", Kind: KindFunction, URI: "builtin", Source: SourceBuiltin},
		"builtin class":    {Name: "DateTime", Kind: KindClass, URI: "builtin", Source: SourceBuiltin},
		"nil":              nil,
	} {
		if got := PHPManualDoc(sym, nil); got != nil {
			t.Errorf("%s: want no manual doc, got %+v", name, got)
		}
	}
}

func TestDecodeManualGivesNoEntriesForDataItCantRead(t *testing.T) {
	gz := func(s string) []byte {
		var b bytes.Buffer
		w := gzip.NewWriter(&b)
		_, _ = w.Write([]byte(s))
		_ = w.Close()
		return b.Bytes()
	}
	truncated := gz(`{"strlen":{"s":"Get string length."}}`)
	for name, data := range map[string][]byte{
		"not gzip":       []byte("{}"),
		"truncated gzip": truncated[:len(truncated)-6],
		"not JSON":       gz("strlen"),
	} {
		if got := decodeManual(data); got != nil {
			t.Errorf("%s: want no entries, got %v", name, got)
		}
	}
	if got := decodeManual(gz(`{"strlen":{"s":"Get string length.","p":[["$string","The string."]]}}`)); got["strlen"].P[0][1] != "The string." {
		t.Errorf("valid data: %v", got)
	}
}
