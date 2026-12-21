package drupal

import (
	"strings"
)

// HookFunctionPrefix starts the name of every function an *.api.php file
// documents a hook with: hook_cron() documents the cron hook.
const HookFunctionPrefix = "hook_"

// hookPattern is a documented hook whose name has placeholders, written in
// capitals: hook_form_FORM_ID_alter documents form_user_login_form_alter
// and every other form's alter hook. Each run of capital segments
// (FORM_ID) stands for one or more segments of a real hook's name.
type hookPattern struct {
	name  string
	parts []patternPart
	// placeholders counts the capital segments: of two patterns that both
	// match, the one with fewer is the more specific (FORM_ID before
	// BASE_FORM_ID).
	placeholders int
}

type patternPart struct {
	literal     string
	placeholder bool
}

// isPlaceholder reports whether a segment of a documented hook's name is a
// placeholder: it has a capital letter and no lowercase one.
func isPlaceholder(segment string) bool {
	upper := false
	for i := 0; i < len(segment); i++ {
		switch c := segment[i]; {
		case c >= 'a' && c <= 'z':
			return false
		case c >= 'A' && c <= 'Z':
			upper = true
		}
	}
	return upper
}

// newHookPattern reads a documented hook's name as a pattern, or reports
// false when it has no placeholder (it names one hook) or nothing but
// placeholders (it would match any hook).
func newHookPattern(name string) (hookPattern, bool) {
	p := hookPattern{name: name}
	literal := false
	for _, segment := range strings.Split(name, "_") {
		if isPlaceholder(segment) {
			p.placeholders++
			if n := len(p.parts); n == 0 || !p.parts[n-1].placeholder {
				p.parts = append(p.parts, patternPart{placeholder: true})
			}
			continue
		}
		literal = true
		p.parts = append(p.parts, patternPart{literal: strings.ToLower(segment)})
	}
	if p.placeholders == 0 || !literal {
		return hookPattern{}, false
	}
	return p, true
}

// key is the first literal segment patterns are grouped by, or "" when the
// pattern starts with a placeholder.
func (p hookPattern) key() string {
	if p.parts[0].placeholder {
		return ""
	}
	return p.parts[0].literal
}

// matches reports whether a hook's name, split into segments, is one the
// pattern documents.
func (p hookPattern) matches(segments []string) bool {
	return matchParts(p.parts, segments)
}

// matchParts matches segments against parts in O(parts×segments): match[i][j]
// says whether parts[i:] match segments[j:]. A placeholder takes one or more
// segments: it takes segments[j] and then either stops or goes on.
func matchParts(parts []patternPart, segments []string) bool {
	np, ns := len(parts), len(segments)
	match := make([][]bool, np+1)
	for i := range match {
		match[i] = make([]bool, ns+1)
	}
	match[np][ns] = true
	for i := np - 1; i >= 0; i-- {
		for j := ns - 1; j >= 0; j-- {
			if parts[i].placeholder {
				match[i][j] = match[i+1][j+1] || match[i][j+1]
			} else {
				match[i][j] = segments[j] == parts[i].literal && match[i+1][j+1]
			}
		}
	}
	return match[0][0]
}

// better reports whether p documents a hook more specifically than q.
func (p hookPattern) better(q hookPattern) bool {
	if p.placeholders != q.placeholders {
		return p.placeholders < q.placeholders
	}
	return p.name < q.name
}

// AlterHook is the hook an alter() call with type invokes: form becomes
// form_alter.
func AlterHook(alterType string) string {
	return alterType + "_alter"
}
