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

func TestChecksPageListsEveryRule(t *testing.T) {
	page, err := os.ReadFile("../../docs/checks.md")
	if err != nil {
		t.Fatal(err)
	}
	var documented []Code
	for _, line := range strings.Split(string(page), "\n") {
		if !documentedRuleHeading.MatchString(line) {
			continue
		}
		for _, m := range documentedRuleCode.FindAllStringSubmatch(line, -1) {
			documented = append(documented, Code(m[1]))
		}
	}
	for _, code := range All {
		if !slices.Contains(documented, code) {
			t.Errorf("%q is a rule but docs/checks.md doesn't list it", code)
		}
	}
	for _, code := range documented {
		if !slices.Contains(All, code) {
			t.Errorf("docs/checks.md lists %q, which isn't a rule", code)
		}
	}
}
