package config

import (
	"fmt"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// refuseProjectPaths drops the paths a project's file, in the directory root,
// has no say in: whoever wrote the project isn't who opens it. A program to
// run comes from the user's own settings only, and no file is looked for on
// another machine.
func (c *Config) refuseProjectPaths(root string) {
	for _, program := range []struct {
		key  string
		path *string
	}{{"phpBinary", &c.PHPBinary}, {"phpstanPath", &c.PHPStanPath}, {"pintPath", &c.PintPath}} {
		if *program.path != "" {
			*program.path = ""
			c.refusedPaths = append(c.refusedPaths, fmt.Errorf("%q is ignored in a project's file, as it names a program to run: set it in your editor's settings", program.key))
		}
	}
	for _, file := range []struct {
		key  string
		path *string
	}{{"phpstanConfig", &c.PHPStanConfig}, {"pintConfig", &c.PintConfig}, {"coverageReportPath", &c.CoverageReportPath}} {
		if symbols.OnOtherMachine(*file.path, root) {
			*file.path = ""
			c.refusedPaths = append(c.refusedPaths, fmt.Errorf("%q is ignored in a project's file, as it is on another machine: set it in your editor's settings", file.key))
		}
	}
}
