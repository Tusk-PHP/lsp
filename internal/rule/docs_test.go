package rule

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// A check's heading names its code, or several codes that share one entry:
// ### `unused-private-method`, `unused-private-property`
var documentedRuleHeading = regexp.MustCompile("^### `[a-z-]+`")
var documentedRuleCode = regexp.MustCompile("`([a-z-]+)`")

// documentedRules returns the codes the checks page has an entry for.
func documentedRules(page string) []Code {
	var documented []Code
	for line := range strings.Lines(page) {
		if !documentedRuleHeading.MatchString(line) {
			continue
		}
		for _, m := range documentedRuleCode.FindAllStringSubmatch(line, -1) {
			documented = append(documented, Code(m[1]))
		}
	}
	return documented
}

func TestChecksPageListsEveryRule(t *testing.T) {
	page, err := os.ReadFile("../../docs/checks.md")
	if err != nil {
		t.Fatal(err)
	}
	documented := documentedRules(string(page))
	for _, code := range All {
		if !slices.Contains(documented, code) {
			t.Errorf("%q is a rule but docs/checks.md doesn't list it", code)
		}
	}
	for i, code := range documented {
		if !slices.Contains(All, code) {
			t.Errorf("docs/checks.md lists %q, which isn't a rule", code)
		}
		if slices.Contains(documented[i+1:], code) {
			t.Errorf("docs/checks.md lists %q twice", code)
		}
	}
}

// Git may check the page out with \r\n on Windows.
func TestDocumentedRulesAreReadWithAnyLineEnding(t *testing.T) {
	const page = "# Checks\n\n### `one`\n\nUses `other`.\n\n### `two`, `three`\n## Group\n### `one`"
	want := []Code{"one", "two", "three", "one"}
	for _, text := range []string{page, strings.ReplaceAll(page, "\n", "\r\n")} {
		if got := documentedRules(text); !slices.Equal(got, want) {
			t.Errorf("%q: got %v, want %v", text, got, want)
		}
	}
}
