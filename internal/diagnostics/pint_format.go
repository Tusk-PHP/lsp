package diagnostics

import (
	"context"
	"os"
	"path/filepath"
)

// CanFormat reports whether Format can run: Pint was found and pintEnabled
// is on.
func (p *Provider) CanFormat() bool {
	return p.settings.Load().pint.available()
}

// Format returns source as Pint formats it, under the project's Pint
// configuration. Pint runs on a temporary copy, so the file on disk is never
// touched. ok is false when Pint isn't available or fails; failures go to the
// log.
func (p *Provider) Format(ctx context.Context, source string) (formatted string, ok bool) {
	pint := p.settings.Load().pint
	if !pint.available() {
		return "", false
	}
	return pint.format(ctx, source)
}

func (r *pintRunner) format(ctx context.Context, source string) (string, bool) {
	dir, err := os.MkdirTemp("", "tusk-pint-")
	if err != nil {
		r.logger.Printf("Pint: no temporary copy to format: %v", err)
		return "", false
	}
	defer os.RemoveAll(dir)
	copyPath := filepath.Join(dir, "format.php")
	if err := os.WriteFile(copyPath, []byte(source), 0o600); err != nil {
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
