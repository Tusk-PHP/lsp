package wordpress

import _ "embed"

// WPCLIStubs declares WP-CLI's API: the WP_CLI class, WP_CLI\Formatter, the
// WP_CLI\Utils functions and the rest of WP-CLI itself, from
// php-stubs/wp-cli-stubs v3.0.0 (MIT, see stubs/LICENSE-wp-cli-stubs).
// WP-CLI is installed apart from WordPress, so its classes are never in a
// site, yet every plugin's command code calls them.
//
//go:embed stubs/wp-cli-stubs.php
var WPCLIStubs string

// WPCLIStubsURI is where the index keeps WP-CLI's stubs: a built-in file, so
// a WP-CLI the project installs itself wins over it.
const WPCLIStubsURI = "builtin://wordpress/wp-cli-stubs.php"
