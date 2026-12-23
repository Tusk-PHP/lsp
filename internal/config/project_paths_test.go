package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func loadProjectFile(t *testing.T, content string) (*Config, []string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFromFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var problems []string
	for _, problem := range cfg.Problems() {
		problems = append(problems, problem.Error())
	}
	return cfg, problems
}

// Opening a project mustn't run a program it chose.
func TestAProjectFileCantNameAProgramToRun(t *testing.T) {
	cfg, problems := loadProjectFile(t, `{"phpBinary": "./php.sh", "phpstanPath": "tools/phpstan", "pintPath": "/tmp/pint", "phpstanLevel": "5"}`)
	if cfg.PHPBinary != "" || cfg.PHPStanPath != "" || cfg.PintPath != "" {
		t.Errorf("programs %q, %q and %q are taken from the project's file", cfg.PHPBinary, cfg.PHPStanPath, cfg.PintPath)
	}
	if cfg.PHPStanLevel != "5" {
		t.Errorf("the other settings stay, got level %q", cfg.PHPStanLevel)
	}
	want := []string{
		`"phpBinary" is ignored in a project's file, as it names a program to run: set it in your editor's settings`,
		`"phpstanPath" is ignored in a project's file, as it names a program to run: set it in your editor's settings`,
		`"pintPath" is ignored in a project's file, as it names a program to run: set it in your editor's settings`,
	}
	if !slices.Equal(problems, want) {
		t.Errorf("problems:\n got %q\nwant %q", problems, want)
	}
	if _, problems := loadProjectFile(t, `{"phpBinary": "", "phpstanPath": "", "pintPath": ""}`); len(problems) != 0 {
		t.Errorf("an empty path names nothing: %q", problems)
	}
	merged := cfg.WithClientOptions(&ClientOptions{PHPBinary: "/usr/bin/php", PHPStanPath: "/usr/bin/phpstan", PintPath: "/usr/bin/pint"})
	if merged.PHPBinary != "/usr/bin/php" || merged.PHPStanPath != "/usr/bin/phpstan" || merged.PintPath != "/usr/bin/pint" {
		t.Errorf("the editor's settings name them: %q, %q, %q", merged.PHPBinary, merged.PHPStanPath, merged.PintPath)
	}
}

func TestAProjectFileCantNameAFileOnAnotherMachine(t *testing.T) {
	cfg, problems := loadProjectFile(t, `{"phpstanConfig": "\\\\host\\share\\p.neon", "pintConfig": "//host/share/pint.json", "coverageReportPath": "\\\\host\\share\\clover.xml"}`)
	if cfg.PHPStanConfig != "" || cfg.PintConfig != "" || cfg.CoverageReportPath != "" || len(problems) != 3 {
		t.Errorf("paths %q, %q, %q, problems %q", cfg.PHPStanConfig, cfg.PintConfig, cfg.CoverageReportPath, problems)
	}
	cfg, problems = loadProjectFile(t, `{"phpstanConfig": "p.neon", "pintConfig": "pint.json", "coverageReportPath": "build/clover.xml"}`)
	if cfg.PHPStanConfig != "p.neon" || cfg.PintConfig != "pint.json" || cfg.CoverageReportPath != "build/clover.xml" || len(problems) != 0 {
		t.Errorf("the project's own files stay: %q, %q, %q, problems %q", cfg.PHPStanConfig, cfg.PintConfig, cfg.CoverageReportPath, problems)
	}
}
