//go:build unix

package diagnostics

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakePint writes its arguments to args next to it, then formats the file it
// is given (its last argument) in place: two spaces become one.
func fakePint(t *testing.T, dir string) string {
	t.Helper()
	return writeScript(t, dir, "pint", `d=$(dirname "$0")
echo "$@" > "$d/args"
for last; do :; done
sed 's/  / /g' "$last" > "$last.tmp" && mv "$last.tmp" "$last"
`)
}

func TestFormatRunsPintOnACopyWithTheProjectsConfig(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "pint.json"), []byte(`{"preset": "laravel"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "Order.php")
	onDisk := "<?php\necho  1;\n"
	if err := os.WriteFile(file, []byte(onDisk), 0o644); err != nil {
		t.Fatal(err)
	}
	pint := fakePint(t, t.TempDir())
	p := newTestProvider()
	p.rootPath = root
	cfg := *p.settings.Load().cfg
	enabled := true
	cfg.PintEnabled, cfg.PintPath = &enabled, pint
	p.SetConfig(&cfg)

	if !p.CanFormat() {
		t.Fatal("a project with Pint can format")
	}
	formatted, ok := p.Format(context.Background(), "<?php\necho  2;\n")
	if !ok || formatted != "<?php\necho 2;\n" {
		t.Errorf("Format gives Pint's output for the buffer, got %q, %v", formatted, ok)
	}
	args, err := os.ReadFile(filepath.Join(filepath.Dir(pint), "args"))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(args); !strings.Contains(got, "--config="+filepath.Join(root, "pint.json")) || strings.Contains(got, "--test") || strings.Contains(got, file) {
		t.Errorf("Pint fixes a copy under the project's pint.json, got arguments %q", got)
	}
	if got, _ := os.ReadFile(file); string(got) != onDisk {
		t.Errorf("the file on disk is not touched, got %q", got)
	}
}

func TestFormatWithAFailingPintGivesNothingAndLogsWhy(t *testing.T) {
	dir := t.TempDir()
	p, logs := toolsProvider(t, "", writeScript(t, dir, "pint", "echo 'config is broken' >&2\nexit 2\n"))
	if formatted, ok := p.Format(context.Background(), "<?php\necho  1;\n"); ok {
		t.Errorf("a failing Pint formats nothing, got %q", formatted)
	}
	if got := logs.String(); !strings.Contains(got, "failed (exit 2): config is broken") {
		t.Errorf("the log says why, got %q", got)
	}
}

func TestFormatWithoutPintGivesNothing(t *testing.T) {
	p := newTestProvider()
	if p.CanFormat() {
		t.Error("with Pint turned off there is no formatting")
	}
	if formatted, ok := p.Format(context.Background(), "<?php\n"); ok {
		t.Errorf("without Pint Format gives nothing, got %q", formatted)
	}
}

func TestFormatWithoutATemporaryDirectoryGivesNothingAndLogsWhy(t *testing.T) {
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))
	p, logs := toolsProvider(t, "", fakePint(t, t.TempDir()))
	if formatted, ok := p.Format(context.Background(), "<?php\necho  1;\n"); ok {
		t.Errorf("with no temporary copy there is nothing to format, got %q", formatted)
	}
	if got := logs.String(); !strings.Contains(got, "Pint: no temporary copy to format") {
		t.Errorf("the log says why, got %q", got)
	}
}

func TestFormatWithAPintThatLosesTheCopyGivesNothingAndLogsWhy(t *testing.T) {
	p, logs := toolsProvider(t, "", writeScript(t, t.TempDir(), "pint", "for last; do :; done\nrm \"$last\"\n"))
	if formatted, ok := p.Format(context.Background(), "<?php\necho  1;\n"); ok {
		t.Errorf("a copy Pint removed formats nothing, got %q", formatted)
	}
	if got := logs.String(); !strings.Contains(got, "Pint: could not read the formatted copy") {
		t.Errorf("the log says why, got %q", got)
	}
}

func TestFindToolsSeesAPintComposerInstalled(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	root := t.TempDir()
	p := newTestProvider()
	p.rootPath = root
	cfg := *p.settings.Load().cfg
	enabled := true
	cfg.PintEnabled = &enabled
	p.SetConfig(&cfg)
	if p.CanFormat() {
		t.Fatal("a project without Pint can't format")
	}
	vendorBin := filepath.Join(root, "vendor", "bin")
	if err := os.MkdirAll(vendorBin, 0o755); err != nil {
		t.Fatal(err)
	}
	fakePint(t, vendorBin)
	p.FindTools()
	if !p.CanFormat() {
		t.Error("FindTools finds the Pint Composer put in vendor/bin")
	}
}

// Pint's presets write \n whatever the file had.
func TestFormatKeepsTheTextsLineEndings(t *testing.T) {
	pint := writeScript(t, t.TempDir(), "pint", `for last; do :; done
tr -d '\r' < "$last" | sed 's/  / /g' > "$last.tmp" && mv "$last.tmp" "$last"
`)
	p := newTestProvider()
	cfg := *p.settings.Load().cfg
	enabled := true
	cfg.PintEnabled, cfg.PintPath = &enabled, pint
	p.SetConfig(&cfg)
	for _, c := range []struct{ name, source, want string }{
		{"LF", "<?php\necho  1;\n", "<?php\necho 1;\n"},
		{"CRLF", "<?php\r\necho  1;\r\n", "<?php\r\necho 1;\r\n"},
		{"a stray CRLF among LF", "<?php\n\necho  1;\r\n", "<?php\n\necho 1;\n"},
		{"a stray LF among CRLF", "<?php\r\n\r\necho  1;\n", "<?php\r\n\r\necho 1;\r\n"},
	} {
		if got, ok := p.Format(context.Background(), c.source); !ok || got != c.want {
			t.Errorf("%s: Format(%q) = %q, %v, want %q", c.name, c.source, got, ok, c.want)
		}
	}
}
