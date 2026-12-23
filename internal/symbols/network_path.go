package symbols

import "strings"

// OnOtherMachine reports whether Windows would ask another machine for the
// file a project names: `\\host\share`, or a device's such as
// `\??\UNC\host\share`. Even looking whether a file is there sends that
// machine the user's credentials, so a path a project writes is refused with
// this before it reaches the disk. root is the project's directory, or one in
// it: a project that is itself on a share keeps the files of that machine.
//
// Give the path as written. Cleaning one hides its host elsewhere than on
// Windows, and replaces it anywhere by collapsing `..` past the share, which
// Windows doesn't do.
func OnOtherMachine(file, root string) bool {
	file, root = strings.ReplaceAll(file, `\`, "/"), strings.ReplaceAll(root, `\`, "/")
	host, ok := networkHost(file)
	if !ok {
		return false
	}
	switch host {
	case "", ".", "?", "??":
		// A device's name, which can lead to any machine.
		root = strings.TrimSuffix(root, "/") + "/"
		return !strings.HasPrefix(root, "//") || !strings.HasPrefix(file, root) || strings.Contains(file+"/", "/../")
	}
	rootHost, ok := networkHost(root)
	return !ok || !strings.EqualFold(host, rootHost) // not a PHP name
}

func networkHost(path string) (string, bool) {
	if !strings.HasPrefix(path, "//") && !strings.HasPrefix(path, "/??/") {
		return "", false
	}
	host, _, _ := strings.Cut(strings.TrimLeft(path, "/"), "/")
	return host, true
}
