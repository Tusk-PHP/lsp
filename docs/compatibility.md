# Compatibility

Back to the [README](../README.md).

From 1.0.0 on, Tusk PHP follows [SemVer](https://semver.org). This page says what
that covers: what you can build on without reading every changelog, and what
may still change under you.

- **A patch release** (`1.2.3` → `1.2.4`) only fixes bugs.
- **A minor release** (`1.2` → `1.3`) adds to what is listed here and breaks none of it.
- **A major release** (`1.x` → `2.0`) may change or remove any of it.

## What stays the same

| | Within 1.x |
|---|---|
| **Settings** in `.tusk-php.json` and your editor ([Configuration](configuration.md)) | A setting keeps its name, the values it accepts, what they mean and its default. |
| **Diagnostic codes** ([Checks](checks.md)) | A code keeps its name and what it's about, so `diagnosticRules`, `diagnosticIgnore` and `@tusk-ignore` go on working. A rule isn't made more severe, or turned off, by default. |
| **`tusk-php check`** ([Command line](command-line.md)) | Its options, its exit codes, the fields of `--format json`, the `path:line:column: severity code: message` lines, and baseline files written by an earlier 1.x. |
| **`tusk-php --stdio`, `mcp` and `--version`** | The commands and their documented options. |
| **MCP tools and resources** ([AI agents](ai-agents.md)) | Their names, their parameters and the fields of their results. A new parameter is always optional. |
| **Release files** | The names of the binaries and of `checksums.txt`, which the editor extensions and package managers download. |

New settings, codes, options, tools and result fields can arrive in any minor
release. Code that reads JSON from Tusk should ignore fields it doesn't know.

## What can change in a minor release

- **What the checks find.** A better understanding of your code reports problems
  it missed and drops warnings that were wrong, and new checks are added. A build
  that has to stay green across updates should use a
  [baseline](command-line.md#baselines), or pin the version.
- **The wording** of messages, hover texts and logs. A baseline holds messages, so
  when one is reworded its findings count as new: write the baseline again.
- **What completion, hover and navigation answer**, and in which order.
- **PHP and framework versions.** Support for new ones is added. Dropping one that
  its own project still supports waits for a major release.
- **The files Tusk keeps for itself**, such as the index of your dependencies. They
  are rebuilt when needed.

## What isn't covered

- The Go packages in this repository, which are all internal.
- The custom requests and commands (`tuskPhpLsp.*`) that Tusk's own editor
  extensions use. Each extension is released with a server it works with. If
  your client needs one of them, [open an issue](https://github.com/Tusk-PHP/lsp/issues).
- `tusk-php introspect`, `tusk-php deps`, `-parse` and `--strict`, which are for
  working on Tusk itself.
- Release candidates (`1.0.0-rc.1`), which may change until the release.

## When something has to go

A setting, code, option or tool that is going away is deprecated in a minor
release first: it keeps working for the rest of that major version, the
changelog says what replaces it, and where it can, Tusk says so when it's used.

Two things may change without waiting for a major release: a security fix that
can't be made otherwise, and behaviour that contradicts the documentation, which
is a bug. The changelog names both.
