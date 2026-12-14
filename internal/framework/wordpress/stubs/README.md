# WP-CLI API stubs

`wp-cli-stubs.php` declares WP-CLI's API: the `WP_CLI` class, `WP_CLI\Formatter`,
the `WP_CLI\Utils` functions and the rest of WP-CLI itself. WP-CLI is installed
apart from WordPress, so its classes are never in a site, yet every plugin's
command code calls them. These are analysis declarations, not executable code.

A WordPress workspace indexes them as built-in declarations (`builtin://wordpress/`):
a WP-CLI the project installs itself wins over them, and they don't link to the
PHP manual.

## Source and licence

[php-stubs/wp-cli-stubs](https://github.com/php-stubs/wp-cli-stubs) v3.0.0,
unchanged: `wp-cli-stubs.php` only, not the stubs of WP-CLI's bundled commands,
i18n or tools. MIT licence, copyright (c) 2019 Viktor Szépe, reproduced in
[LICENSE-wp-cli-stubs](LICENSE-wp-cli-stubs).

To update, replace `wp-cli-stubs.php` with the same file from a newer tag and
change the version here and in `../wpcli.go`.
