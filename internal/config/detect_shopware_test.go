package config

import "testing"

// A shop made from shopware/production, Shopware's own repository and a
// plugin opened on its own are Shopware; a Symfony app that requires another
// shopware/* package stays Symfony.
func TestDetectFrameworkShopware(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"production layout", map[string]string{
			"composer.json":                 `{"name":"shopware/production","require":{"shopware/core":"~6.7.0","symfony/flex":"~2"}}`,
			"bin/console":                   "#!/usr/bin/env php\n",
			"config/packages/shopware.yaml": "shopware: ~\n",
			"symfony.lock":                  "{}",
		}, "shopware"},
		{"shopware's own repository", map[string]string{
			"composer.json": `{"name":"shopware/platform","require":{"symfony/framework-bundle":"~7.2"}}`,
		}, "shopware"},
		{"plugin by its Composer type", map[string]string{
			"composer.json": `{"name":"acme/swag-plugin","type":"shopware-platform-plugin","require":{"shopware/core":"~6.7.0"}}`,
		}, "shopware"},
		{"plugin by its plugin class", map[string]string{
			"composer.json": `{"name":"acme/swag-plugin","extra":{"shopware-plugin-class":"Acme\\SwagPlugin\\SwagPlugin"}}`,
		}, "shopware"},
		{"symfony requiring the app SDK", map[string]string{
			"composer.json":       `{"require":{"symfony/framework-bundle":"^7.2","shopware/app-php-sdk":"^4.0"}}`,
			"bin/console":         "#!/usr/bin/env php\n",
			"config/packages/.gk": "",
		}, "symfony"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := DetectFramework(writeFiles(t, tc.files)); got != tc.want {
				t.Errorf("DetectFramework = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestShopwareGetsSymfonyFeatures(t *testing.T) {
	for fw, want := range map[string]string{"shopware": "symfony", "symfony": "symfony", "drupal": "drupal", "none": "none"} {
		if got := FeatureFramework(fw); got != want {
			t.Errorf("FeatureFramework(%q) = %q, want %q", fw, got, want)
		}
	}
}
