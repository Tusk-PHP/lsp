package textpos

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCoreTextTurnsLoneCRsIntoNewlines(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"", ""},
		{"a\nb\r\nc", "a\nb\r\nc"},
		{"a\rb\r", "a\nb\n"},
		{"a\r\r\nb\rc\r\n", "a\n\r\nb\nc\r\n"},
	} {
		got := CoreText(c.text)
		if got != c.want || len(got) != len(c.text) {
			t.Errorf("CoreText(%q) = %q, want %q of the same length", c.text, got, c.want)
		}
	}
}

func TestReadTextReturnsCoreText(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.php")
	if err := os.WriteFile(path, []byte("<?php\rfoo();\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadText(path); err != nil || got != "<?php\nfoo();\r\n" {
		t.Errorf("ReadText = %q, %v", got, err)
	}
	if _, err := ReadText(filepath.Join(t.TempDir(), "missing.php")); err == nil {
		t.Error("reading a missing file did not fail")
	}
}

func TestLineEndingIsTheOneMostLinesHave(t *testing.T) {
	for _, c := range []struct{ name, text, want string }{
		{"empty", "", "\n"},
		{"a single line", "<?php", "\n"},
		{"LF", "a\nb\n", "\n"},
		{"CRLF", "a\r\nb\r\n", "\r\n"},
		{"lone CR", "a\rb\r", "\r"},
		{"a CR as the last byte", "a\r", "\r"},
		{"mostly LF", "a\nb\nc\r\n", "\n"},
		{"mostly CRLF", "a\r\nb\r\nc\n", "\r\n"},
		{"mostly lone CR", "a\rb\rc\r\n", "\r"},
		{"as many CRLF as LF", "a\r\nb\n", "\n"},
		{"as many CR as LF", "a\rb\n", "\n"},
		{"as many CR as CRLF", "a\rb\r\n", "\r\n"},
	} {
		if got := LineEnding(c.text); got != c.want {
			t.Errorf("%s: LineEnding(%q) = %q, want %q", c.name, c.text, got, c.want)
		}
	}
}

func TestWithLineEndingChangesOnlyBareNewlines(t *testing.T) {
	for _, c := range []struct{ text, ending, want string }{
		{"", "\r\n", ""},
		{"$a = 1;", "\r\n", "$a = 1;"},
		{"a\nb\r\n", "\n", "a\nb\r\n"},
		{"\na\n\nb\n", "\r\n", "\r\na\r\n\r\nb\r\n"},
		{"\na\n\nb\n", "\r", "\ra\r\rb\r"},
		{"a\r\nb\nc\r\n", "\r\n", "a\r\nb\r\nc\r\n"},
		{"a\r\nb\n", "\r", "a\r\nb\r"},
		{`echo "a\nb";` + "\n", "\r\n", `echo "a\nb";` + "\r\n"},
	} {
		got := WithLineEnding(c.text, c.ending)
		if got != c.want {
			t.Errorf("WithLineEnding(%q, %q) = %q, want %q", c.text, c.ending, got, c.want)
		}
		if again := WithLineEnding(got, c.ending); again != got {
			t.Errorf("a second WithLineEnding(%q, %q) gave %q", got, c.ending, again)
		}
	}
}
