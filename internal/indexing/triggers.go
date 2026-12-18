package indexing

// ComposerManifest is the project's composer.json, relative to the root. A
// change to it reads the autoload map again.
const ComposerManifest = "composer.json"

// VendorStateFiles are the files, relative to the root and slash-separated,
// that change when Composer installs, updates or removes a package: a change
// to one indexes every Composer dependency again. Read-only.
var VendorStateFiles = []string{"composer.lock", "vendor/composer/installed.json"}

// ComposerStateFiles are ComposerManifest and VendorStateFiles. Read-only.
var ComposerStateFiles = append([]string{ComposerManifest}, VendorStateFiles...)
