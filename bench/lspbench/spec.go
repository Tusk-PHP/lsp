package main

// spec.go — declarative inputs: which servers to benchmark (servers.json) and
// which questions to ask them (suite/*.json).

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/Tusk-PHP/lsp/internal/document"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// ServerSpec describes how to launch and configure one language server.
type ServerSpec struct {
	ID          string                 `json:"id"`
	Name        string                 `json:"name"`
	Homepage    string                 `json:"homepage"`
	License     string                 `json:"license"`
	Disabled    bool                   `json:"disabled"`
	Cmd         []string               `json:"cmd"`
	Env         map[string]string      `json:"env"`
	VersionCmd  []string               `json:"versionCmd"`
	InitOptions map[string]interface{} `json:"initializationOptions"`
	// ResetPaths are wiped before every run so no server benefits from a warm
	// on-disk cache the others do not have.
	ResetPaths []string `json:"resetPaths"`
	// ReadySignals are native "I finished indexing" notifications. They are
	// recorded when seen but never required — readiness is decided by probe.
	ReadySignals    []ReadySignal `json:"readySignals"`
	ReadyTimeoutSec int           `json:"readyTimeoutSec"`
	// IndexDone is the notification a server sends once its whole index is
	// built, for suites with waitForIndex. Optional.
	IndexDone *ReadySignal `json:"indexDone"`
	// SkipFeatures excludes features the server cannot reasonably be asked for
	// (recorded as "skipped", never as a failure).
	SkipFeatures []string `json:"skipFeatures"`
	Notes        string   `json:"notes"`
}

// ReadySignal matches a server-specific indexing-finished message.
type ReadySignal struct {
	Type    string `json:"type"` // "notification" | "logMessage"
	Method  string `json:"method"`
	Pattern string `json:"pattern"`

	re *regexp.Regexp
}

func (r *ReadySignal) compile() error {
	if r.Pattern == "" {
		return nil
	}
	re, err := regexp.Compile(r.Pattern)
	if err != nil {
		return fmt.Errorf("bad readySignal pattern %q: %w", r.Pattern, err)
	}
	r.re = re
	return nil
}

// Matches reports whether a notification satisfies this signal.
func (r *ReadySignal) Matches(n Notification) bool {
	switch r.Type {
	case "notification":
		return n.Method == r.Method
	case "logMessage":
		if n.Method != "window/logMessage" {
			return false
		}
		var p struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(n.Params, &p) != nil {
			return false
		}
		return r.re == nil || r.re.MatchString(p.Message)
	}
	return false
}

// Suite is one workspace plus the cases run against it.
type Suite struct {
	Workspace   string   `json:"workspace"`
	Root        string   `json:"root"`
	Description string   `json:"description"`
	OpenFiles   []string `json:"openFiles"`
	ReadyProbe  string   `json:"readyProbe"`
	// WaitForIndex holds the cases back, after the probe passes, until a
	// server that declares indexDone has sent it. The ready time is still the
	// probe's. Use it where correctness is the point and a probe can pass on
	// a half-built index (a server that resolves classes lazily).
	WaitForIndex bool   `json:"waitForIndex"`
	Comment      string `json:"comment"`
	Cases        []Case `json:"cases"`

	file string
}

// Case is a single question put to every server at the same caret position.
type Case struct {
	ID      string `json:"id"`
	Feature string `json:"feature"`
	Desc    string `json:"desc"`
	File    string `json:"file"`

	// Caret location: the Nth occurrence of Anchor, advanced by Offset runes.
	Anchor     string `json:"anchor"`
	Occurrence int    `json:"occurrence"`
	Offset     *int   `json:"offset"`

	Query   string `json:"query"`   // workspace/symbol
	NewName string `json:"newName"` // rename
	// Before is done to the workspace right before the case is asked.
	Before      *Before  `json:"before"`
	Comment     string   `json:"comment"`
	Expect      Expect   `json:"expect"`
	Tags        []string `json:"tags"`
	SkipServers []string `json:"skipServers"`
}

// Expect holds the assertions for a case. Only the fields relevant to the
// case's feature are consulted, and every check is deliberately loose enough to
// be answerable by servers that format their output differently.
type Expect struct {
	Contains    []string `json:"contains"`    // hover, signatureHelp
	NotContains []string `json:"notContains"` // hover, signatureHelp
	ContainsAny []string `json:"containsAny"` // hover, signatureHelp: one of them, for answers that are as right as each other

	TargetFile   string `json:"targetFile"`   // definition-family: path suffix
	TargetSymbol string `json:"targetSymbol"` // text expected on the target line

	Items  []string `json:"items"`  // completion, documentSymbol, workspaceSymbol
	Forbid []string `json:"forbid"` // completion items that must NOT appear

	MinCount int      `json:"minCount"` // references; rename: text edits
	MaxCount int      `json:"maxCount"` // references; rename: text edits
	Files    []string `json:"files"`    // references, rename: path suffixes expected
	Unedited []string `json:"unedited"` // rename: path suffixes the edit must not touch

	// diagnostics: the expected code substring, and message wording that any one
	// server might use — servers phrase the same finding very differently, so a
	// match against any entry counts.
	Code       string   `json:"code"`
	MessageAny []string `json:"messageAny"`
	Clean      bool     `json:"clean"` // file must produce no error/warning
}

// Before is a change made right before a case, as an editor or the user would
// make it while the server runs. A case with one reports its latency apart
// from the plain cases of its feature ("completion after typing").
type Before struct {
	Typing    *Typing    `json:"typing"`
	WriteFile *DiskWrite `json:"writeFile"`
}

// Typing replays a burst of didChange notifications on the case's file: Text
// is typed at the caret one character at a time, then deleted the same way,
// Rounds times, leaving the document as it was. Edits are sent as ranges when
// the server asked for incremental sync, as the whole text otherwise.
type Typing struct {
	Anchor     string `json:"anchor"`
	Occurrence int    `json:"occurrence"`
	Offset     *int   `json:"offset"`
	Text       string `json:"text"`
	Rounds     int    `json:"rounds"`
}

// DiskWrite writes a file under the workspace root while the server runs and
// reports it with workspace/didChangeWatchedFiles, as a branch switch or a
// code generator would. The case is then asked until it passes, for up to
// TimeoutSec (default 10), and the time that took is recorded as settleMs.
// The file is put back as it was (or removed) after the case.
type DiskWrite struct {
	Path       string `json:"path"`
	Text       string `json:"text"`
	TimeoutSec int    `json:"timeoutSec"`
}

func (c Case) validateBefore() error {
	b := c.Before
	if b == nil {
		return nil
	}
	switch {
	case (b.Typing == nil) == (b.WriteFile == nil):
		return fmt.Errorf("before needs exactly one of typing and writeFile")
	case c.Feature == "diagnostics":
		return fmt.Errorf("before isn't supported on diagnostics cases")
	case b.Typing != nil && (b.Typing.Text == "" || c.File == ""):
		return fmt.Errorf("before.typing needs text, and the case a file")
	case b.WriteFile != nil && !filepath.IsLocal(b.WriteFile.Path):
		return fmt.Errorf("before.writeFile.path %q is not inside the workspace", b.WriteFile.Path)
	}
	return nil
}

// kind names what a Before does, for the report's latency rows.
func (b *Before) kind() string {
	switch {
	case b == nil:
		return ""
	case b.Typing != nil:
		return "typing"
	case b.WriteFile != nil:
		return "a disk change"
	}
	return ""
}

// LoadServers reads servers.json and compiles its patterns.
func LoadServers(path string) ([]ServerSpec, error) {
	var specs []ServerSpec
	if err := readJSON(path, &specs); err != nil {
		return nil, err
	}
	for i := range specs {
		for j := range specs[i].ReadySignals {
			if err := specs[i].ReadySignals[j].compile(); err != nil {
				return nil, fmt.Errorf("server %s: %w", specs[i].ID, err)
			}
		}
		if specs[i].IndexDone != nil {
			if err := specs[i].IndexDone.compile(); err != nil {
				return nil, fmt.Errorf("%s: indexDone: %w", specs[i].ID, err)
			}
		}
		if specs[i].ReadyTimeoutSec == 0 {
			specs[i].ReadyTimeoutSec = 300
		}
	}
	return specs, nil
}

// LoadSuites reads every *.json under dir.
func LoadSuites(dir string) ([]Suite, error) {
	entries, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	var suites []Suite
	for _, e := range entries {
		var s Suite
		if err := readJSON(e, &s); err != nil {
			return nil, fmt.Errorf("%s: %w", e, err)
		}
		s.file = e
		seen := map[string]bool{}
		for _, c := range s.Cases {
			if seen[c.ID] {
				return nil, fmt.Errorf("%s: duplicate case id %q", e, c.ID)
			}
			seen[c.ID] = true
			if err := c.validateBefore(); err != nil {
				return nil, fmt.Errorf("%s: case %s: %w", e, c.ID, err)
			}
		}
		suites = append(suites, s)
	}
	return suites, nil
}

func readJSON(path string, v interface{}) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// envVar matches {{env:NAME}}: the value of the environment variable NAME,
// for a secret such as a licence key that must not sit in servers.json.
var envVar = regexp.MustCompile(`\{\{env:([A-Za-z_][A-Za-z0-9_]*)\}\}`)

// takeSecrets reads every secret a spec names with {{env:NAME}}, so that it
// reaches only the place its spec puts it. The result goes into the expansion
// variables (see secretVars) and redact.
//
// The secret is read from the file NAME_FILE names, which is then deleted, or
// else from the variable NAME. Prefer the file wherever the servers can't be
// trusted with the secret, as in CI: os.Unsetenv keeps NAME from the servers'
// environments, but on Linux any process of the same user can still read it in
// /proc/<pid>/environ of this process and of the one that started it.
func takeSecrets(specs []ServerSpec) map[string]string {
	raw, err := json.Marshal(specs)
	if err != nil {
		return nil
	}
	secrets := map[string]string{}
	for _, m := range envVar.FindAllStringSubmatch(string(raw), -1) {
		name := m[1]
		if _, seen := secrets[name]; seen {
			continue
		}
		secrets[name] = readSecret(name)
		os.Unsetenv(name)
		os.Unsetenv(name + "_FILE")
	}
	return secrets
}

// readSecret reads the secret NAME from the file NAME_FILE names, deleting
// the file, or from the variable NAME. A file that can't be read gives no
// secret rather than falling back to the variable.
func readSecret(name string) string {
	path := os.Getenv(name + "_FILE")
	if path == "" {
		return os.Getenv(name)
	}
	data, err := os.ReadFile(path)
	os.Remove(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "lspbench: %s_FILE: %v\n", name, err)
		return ""
	}
	return strings.TrimRight(string(data), "\r\n")
}

// secretVars adds the secrets to a set of expansion variables as env:NAME.
func secretVars(vars, secrets map[string]string) map[string]string {
	for name, value := range secrets {
		vars["env:"+name] = value
	}
	return vars
}

// redactRun replaces every secret's value in every text a run carries: its
// command, version, ready signal, capabilities, error, stderr and notes, and
// each case's detail, tags and metadata. It edits the strings themselves, so
// nothing can fall through unredacted.
func redactRun(run ServerRun, secrets map[string]string) ServerRun {
	if !hasSecret(secrets) {
		return run
	}
	r := func(s string) string { return redact(s, secrets) }
	for _, f := range []*string{&run.ServerID, &run.ServerName, &run.Version, &run.License, &run.Workspace, &run.ReadySignal, &run.Error, &run.StderrTail, &run.Notes} {
		*f = r(*f)
	}
	run.Command = redactAll(run.Command, secrets)
	run.Capabilities = redactAll(run.Capabilities, secrets)
	cases := make([]CaseResult, len(run.Cases))
	for i, c := range run.Cases {
		c.ID, c.Feature, c.Workspace, c.Status, c.Detail = r(c.ID), r(c.Feature), r(c.Workspace), r(c.Status), r(c.Detail)
		c.Tags = redactAll(c.Tags, secrets)
		if c.Meta != nil {
			c.Meta = redactValue(c.Meta, secrets).(map[string]interface{})
		}
		cases[i] = c
	}
	if run.Cases != nil {
		run.Cases = cases
	}
	return run
}

func hasSecret(secrets map[string]string) bool {
	for _, value := range secrets {
		if value != "" {
			return true
		}
	}
	return false
}

func redactAll(in []string, secrets map[string]string) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = redact(s, secrets)
	}
	return out
}

// redactValue redacts the strings in a decoded JSON value, keys included.
func redactValue(v interface{}, secrets map[string]string) interface{} {
	switch v := v.(type) {
	case string:
		return redact(v, secrets)
	case []string:
		return redactAll(v, secrets)
	case []interface{}:
		out := make([]interface{}, len(v))
		for i, e := range v {
			out[i] = redactValue(e, secrets)
		}
		return out
	case map[string]interface{}:
		out := make(map[string]interface{}, len(v))
		for k, e := range v {
			out[redact(k, secrets)] = redactValue(e, secrets)
		}
		return out
	default:
		return v
	}
}

// redact replaces every secret's value in s, for anything written to a report.
func redact(s string, secrets map[string]string) string {
	for _, value := range secrets {
		if value != "" {
			s = strings.ReplaceAll(s, value, "[redacted]")
		}
	}
	return s
}

// expandVars substitutes {{root}}, {{workspace}}, {{storage}}, {{tools}} and
// the secrets from takeSecrets ({{env:NAME}}); an {{env:NAME}} that isn't
// one expands to nothing.
func expandVars(s string, vars map[string]string) string {
	for k, v := range vars {
		s = strings.ReplaceAll(s, "{{"+k+"}}", v)
	}
	return envVar.ReplaceAllString(s, "")
}

func expandSlice(in []string, vars map[string]string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = expandVars(s, vars)
	}
	return out
}

func expandMap(in map[string]interface{}, vars map[string]string) map[string]interface{} {
	if in == nil {
		return nil
	}
	out := make(map[string]interface{}, len(in))
	for k, v := range in {
		switch t := v.(type) {
		case string:
			out[k] = expandVars(t, vars)
		case map[string]interface{}:
			out[k] = expandMap(t, vars)
		default:
			out[k] = v
		}
	}
	return out
}

// Position is a zero-based LSP position (Character counts UTF-16 units).
type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// resolveCaret converts a case's anchor into a concrete position in src.
func resolveCaret(src string, c Case) (Position, error) {
	at, err := caretOffset(src, c)
	if err != nil {
		return Position{}, err
	}
	return byteOffsetToPosition(src, at), nil
}

// caretOffset is the byte offset in src of a case's anchor, advanced by its
// offset in runes.
func caretOffset(src string, c Case) (int, error) {
	if c.Anchor == "" {
		return 0, fmt.Errorf("case %s: missing anchor", c.ID)
	}
	occurrence := c.Occurrence
	if occurrence <= 0 {
		occurrence = 1
	}
	idx := -1
	from := 0
	for i := 0; i < occurrence; i++ {
		rel := strings.Index(src[from:], c.Anchor)
		if rel < 0 {
			return 0, fmt.Errorf("case %s: anchor %q occurrence %d not found in file", c.ID, c.Anchor, occurrence)
		}
		idx = from + rel
		from = idx + 1
	}
	offset := utf8.RuneCountInString(c.Anchor)
	if c.Offset != nil {
		offset = *c.Offset
	}
	// Advance offset runes from the anchor start.
	byteIdx := idx
	for i := 0; i < offset && byteIdx < len(src); i++ {
		_, size := utf8.DecodeRuneInString(src[byteIdx:])
		byteIdx += size
	}
	return byteIdx, nil
}

func byteOffsetToPosition(src string, byteIdx int) Position {
	if byteIdx > len(src) {
		byteIdx = len(src)
	}
	line := strings.Count(src[:byteIdx], "\n")
	lineStart := strings.LastIndexByte(src[:byteIdx], '\n') + 1
	prefix := src[lineStart:byteIdx]
	return Position{Line: line, Character: document.NewColumns(prefix, document.UTF16).ToClient(0, len(prefix))}
}

func pathToURI(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = p
	}
	return symbols.PathToURI(abs)
}
