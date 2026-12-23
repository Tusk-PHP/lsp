package symbols

import (
	"path"
	"strings"
)

// OnOtherMachine reports whether Windows would ask another machine for the
// file a project names: `\\host\share`, or a device's such as
// `\??\UNC\host\share`. Even looking whether a file is there sends that
// machine the user's credentials, so a path a project writes is refused with
// this before it reaches the disk. root is the project's directory, or one in
// it: a project that is itself on a share keeps the files of that machine.
// Take the path as written: cleaning one elsewhere than on Windows hides its
// host.
func OnOtherMachine(file, root string) bool {
	file, root = strings.ReplaceAll(file, `\`, "/"), strings.ReplaceAll(root, `\`, "/")
	if !strings.HasPrefix(file, "//") && !strings.HasPrefix(file, "/??/") {
		return false
	}
	onShare := strings.HasPrefix(root, "//")
	file, root = path.Clean(file), path.Clean(root)
	if onShare && (strings.EqualFold(file, root) || len(file) > len(root) && strings.EqualFold(file[:len(root)+1], root+"/")) {
		return false
	}
	host, _, _ := strings.Cut(file[1:], "/")
	if host == "" || host == "." || host == "?" || host == "??" {
		return true // a device's name, which can lead to any machine
	}
	rootHost, _, _ := strings.Cut(strings.TrimPrefix(root, "/"), "/")
	return !onShare || !strings.EqualFold(host, rootHost)
}
