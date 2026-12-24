package diagnostics

import (
	"context"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Tusk-PHP/lsp/internal/composer"
)

const toolWaitDelay = 2 * time.Second

// loggedOutput is how many characters of an output that can't be read are logged.
const loggedOutput = 300

type externalTool struct {
	label    string
	option   string
	binPath  string
	rootPath string
	timeout  time.Duration
	logger   *log.Logger
	enabled  bool
}

func newExternalTool(label, bin, timeoutOption, rootPath, configuredPath string, enabled *bool, timeout time.Duration, logger *log.Logger) externalTool {
	t := externalTool{label: label, option: timeoutOption, rootPath: rootPath, timeout: timeout, logger: logger, enabled: toolEnabled(startsProcesses, enabled)}
	installed := filepath.Join(composer.VendorDir(rootPath), "bin", bin)
	switch {
	case !t.enabled:
	case configuredPath != "":
		t.binPath = configuredPath
	case fileExists(installed):
		t.binPath = installed
	default:
		if path, err := exec.LookPath(bin); err == nil {
			t.binPath = path
		} else {
			t.enabled = false
		}
	}
	return t
}

func toolEnabled(startsProcesses bool, configured *bool) bool {
	return startsProcesses && (configured == nil || *configured)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (t externalTool) available() bool {
	return t.enabled && t.binPath != ""
}

func (t externalTool) run(ctx context.Context, filePath string, args ...string) ([]byte, bool) {
	ctx, cancel := context.WithTimeout(ctx, t.timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, t.binPath, append(args, filePath)...)
	cmd.Dir = t.rootPath
	cmd.Env = toolEnviron(os.Environ())
	cmd.WaitDelay = toolWaitDelay
	stopProcessTreeOnCancel(cmd)
	output, err := cmd.Output()
	if err == nil {
		return output, true
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.logger.Printf("%s on %s stopped after %s, its timeout; raise %s if the project needs longer", t.label, filePath, t.timeout, t.option)
		return nil, false
	}
	if ctx.Err() != nil {
		return nil, false
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.logger.Printf("%s on %s could not run: %v", t.label, filePath, err)
		return nil, false
	}
	if exitErr.ExitCode() != 1 {
		t.logger.Printf("%s on %s failed (exit %d): %s", t.label, filePath, exitErr.ExitCode(), exitErr.Stderr)
		return nil, false
	}
	return output, true
}

// logUnreadable says that output isn't in the format the tool was asked for,
// so an empty result is never mistaken for a clean file.
func (t externalTool) logUnreadable(output []byte) {
	shown := strings.TrimSpace(string(output))
	if runes := []rune(shown); len(runes) > loggedOutput {
		shown = string(runes[:loggedOutput]) + "…"
	}
	if shown == "" {
		shown = "nothing"
	}
	t.logger.Printf("%s answered with output Tusk can't read, so its findings are missing: %s", t.label, shown)
}
