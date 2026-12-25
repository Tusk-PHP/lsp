// Package wordpress holds what Tusk PHP knows about WordPress.
package wordpress

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ComposerPackages are the Composer packages that mark a project as
// WordPress code when no other framework claims it: the WordPress stubs a
// plugin or theme is written against, and the packages a site installs
// WordPress itself from.
var ComposerPackages = []string{
	"php-stubs/wordpress-stubs",
	"johnpbloch/wordpress-core",
	"roots/wordpress",
}

// headerBytes is how much of a file WordPress reads for its header
// (get_file_data).
const headerBytes = 8 << 10

// IsSite reports whether root is a WordPress site: WordPress's own files are
// at its top level, or in src/ as in a checkout of wordpress-develop, the
// repository WordPress is built from.
func IsSite(root string) bool {
	return hasCore(root) || hasCore(filepath.Join(root, "src"))
}

func hasCore(dir string) bool {
	return isFile(filepath.Join(dir, "wp-settings.php")) &&
		isFile(filepath.Join(dir, "wp-includes", "version.php"))
}

// IsPluginOrTheme reports whether root is a plugin or a theme opened on its
// own: a PHP file at its top level has a plugin header, or its style.css has a
// theme header, read as WordPress reads them.
func IsPluginOrTheme(root string) bool {
	if hasHeader(filepath.Join(root, "style.css"), "Theme Name") {
		return true
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".php") {
			continue
		}
		if hasHeader(filepath.Join(root, entry.Name()), "Plugin Name") {
			return true
		}
	}
	return false
}

// hasHeader reports whether the file has the header with a value.
func hasHeader(path, name string) bool {
	return headerValue(path, name) != ""
}

// headerValue is the value of a header in the file's first 8 KiB, matched as
// WordPress does: at the start of a line, after an optional "<?php" and any of
// the comment characters " \t/*#@", and in any case. It is "" without one.
func headerValue(path, name string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, headerBytes))
	if err != nil {
		return ""
	}
	data = bytes.ReplaceAll(data, []byte("\r"), []byte("\n"))
	prefix := []byte(name + ":")
	for _, line := range bytes.Split(data, []byte("\n")) {
		line = bytes.TrimLeft(line, " \t")
		line = bytes.TrimPrefix(line, []byte("<?php"))
		line = bytes.TrimLeft(line, " \t/*#@")
		if len(line) < len(prefix) || !bytes.EqualFold(line[:len(prefix)], prefix) {
			continue
		}
		value := bytes.TrimSpace(line[len(prefix):])
		value = bytes.TrimSpace(bytes.TrimSuffix(value, []byte("*/")))
		if len(value) > 0 {
			return string(value)
		}
	}
	return ""
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
