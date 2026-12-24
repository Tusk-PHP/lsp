package diagnostics

import (
	"context"
	"os"
	"path/filepath"

	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// CanFormat reports whether Format can run: Pint was found and pintEnabled
// is on.
func (p *Provider) CanFormat() bool {
	return p.settings.Load().pint.available()
}

// Format returns source as Pint formats it, under the project's Pint
// configuration, but with source's own line ending: Pint's presets write \n
// whatever the file had, which would make every line of a \r\n file a change.
// Pint runs on a temporary copy, so the file on disk is never
// touched. ok is false when Pint isn't available or fails; failures go to the
// log.
func (p *Provider) Format(ctx context.Context, source string) (formatted string, ok bool) {
	pint := p.settings.Load().pint
	if !pint.available() {
		return "", false
	}
	formatted, ok = pint.format(ctx, source)
	return textpos.WithLineEnding(formatted, textpos.LineEnding(source)), ok
}

func (r *pintRunner) format(ctx context.Context, source string) (string, bool) {
	dir, err := os.MkdirTemp("", "tusk-pint-")
	copyPath := filepath.Join(dir, "format.php")
	if err == nil {
		defer os.RemoveAll(dir)
		err = os.WriteFile(copyPath, []byte(source), 0o600)
	}
	if err != nil {
		r.logger.Printf("Pint: no temporary copy to format: %v", err)
		return "", false
	}
	// The copy lives outside the project, so Pint wouldn't find pint.json
	// from it: the configuration is always passed (newPintRunner falls back
	// to the project's pint.json).
	var args []string
	if r.cfgFile != "" {
		args = append(args, "--config="+r.cfgFile)
	}
	if _, ok := r.run(ctx, copyPath, args...); !ok {
		return "", false
	}
	out, err := os.ReadFile(copyPath)
	if err != nil {
		r.logger.Printf("Pint: could not read the formatted copy: %v", err)
		return "", false
	}
	return string(out), true
}
