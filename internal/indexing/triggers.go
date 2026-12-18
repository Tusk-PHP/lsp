package indexing

// ComposerManifest is the project's composer.json, relative to the root. A
// change to it reads the autoload map again.
const ComposerManifest = "composer.json"

// VendorStateFiles are the files, relative to the root and slash-separated,
// that change when Composer installs, updates or removes a package: a change
// to one indexes every Composer dependency again. Read-only.
var VendorStateFiles = []string{"composer.lock", InstalledPackagesFile}

// InstalledPackagesFile is the file, relative to the root and slash-separated,
// Composer writes once it has installed, updated or removed packages: a change
// to it indexes the Composer dependencies again. composer.lock is written
// before the packages are installed, so it doesn't.
const InstalledPackagesFile = "vendor/composer/installed.json"

// ComposerStateFiles are ComposerManifest and VendorStateFiles. Read-only.
var ComposerStateFiles = append([]string{ComposerManifest}, VendorStateFiles...)
