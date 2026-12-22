package indexing

import "testing"

func TestIsPHPSourceAndTemplate(t *testing.T) {
	for path, want := range map[string][2]bool{
		"file:///app/Model.php":                {true, false},
		"file:///view/templates/cart.phtml":    {true, true},
		"/abs/Upper.PHTML":                     {true, true},
		"file:///composer.json":                {false, false},
		"file:///assets/app.js":                {false, false},
		"file:///templates/notphtml.phtml.bak": {false, false},
	} {
		if got := IsPHPSource(path); got != want[0] {
			t.Errorf("IsPHPSource(%q) = %v, want %v", path, got, want[0])
		}
		if got := IsTemplate(path); got != want[1] {
			t.Errorf("IsTemplate(%q) = %v, want %v", path, got, want[1])
		}
	}
}

func TestIsIDEHelperFile(t *testing.T) {
	for path, want := range map[string]bool{
		"/app/_ide_helper.php":        true,
		"/app/_ide_helper_models.php": true,
		"/app/ide_helper.php":         false,
		"/app/app/Models/User.php":    false,
	} {
		if got := IsIDEHelperFile(path); got != want {
			t.Errorf("IsIDEHelperFile(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestIsYAML(t *testing.T) {
	for path, want := range map[string]bool{
		"file:///app/config/services.yaml": true,
		"/app/config/routes.YML":           true,
		"file:///app/config/services.php":  false,
		"file:///app/yaml.json":            false,
	} {
		if got := IsYAML(path); got != want {
			t.Errorf("IsYAML(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestIsTwig(t *testing.T) {
	for path, want := range map[string]bool{
		"file:///app/templates/base.html.twig": true,
		"/app/templates/MAIL.TXT.TWIG":         true,
		"file:///app/twig.php":                 false,
		"file:///app/config/twig.yaml":         false,
	} {
		if got := IsTwig(path); got != want {
			t.Errorf("IsTwig(%q) = %v, want %v", path, got, want)
		}
	}
}
