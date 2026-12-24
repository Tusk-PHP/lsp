package indexing

// ComposerManifest is the project's composer.json, relative to the root. A
// change to it reads the autoload map again.
const ComposerManifest = "composer.json"

// ComposerLock is the file, relative to the root, Composer writes the versions
// it resolved to, before it installs the packages.
const ComposerLock = "composer.lock"
