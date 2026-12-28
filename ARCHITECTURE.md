# Architecture

Tusk PHP is a PHP language server written in Go, with deep Laravel and Symfony awareness. It has its own fault-tolerant lexer and parser for PHP's grammar, so no PHP runtime is needed to analyse code. PHP 7.4 is the baseline for builtin symbols; newer versions (up to 8.6, the default when a project doesn't say) and extensions are layered on from the project's `composer.json`.

This document is the map: what each part does and how a request flows through it. The rules for changing the code (package layers, performance and correctness rules, the target structure) are in [AGENTS.md](AGENTS.md). User-facing behaviour is documented in [docs/](docs/).

## One binary, several front ends

`cmd/tusk-php` builds a single `tusk-php` binary:

| Command | What it does | Docs |
|---|---|---|
| `tusk-php` (`--stdio`) | Language Server Protocol over stdio, the default | [docs/editors.md](docs/editors.md) |
| `tusk-php mcp` | MCP server over stdio for AI agents (`mcp dump` writes an AI context pack to a folder) | [docs/ai-agents.md](docs/ai-agents.md) |
| `tusk-php check` | Reports the diagnostics the server would show, as text or JSON, with baselines | [docs/command-line.md](docs/command-line.md) |
| `tusk-php introspect` | Dumps what the server parsed and resolved for one file | |
| `tusk-php deps` | Composer dependency usage (`deps unused` lists packages with no static reference) | |
| `tusk-php -parse <file>` | Prints the declarations the index reads from a file (namespaces, imports, classes, functions, constants, parse errors) as JSON | |

Other flags: `--version`, `--log <file>`, `--strict` (re-panic after recovering, also `TUSK_STRICT`).

The same code builds for WebAssembly (`GOOS=wasip1`, `make wasm`), so the server can run as a web worker (for example on vscode.dev). Platform differences live in build-tagged files (`*_wasip1.go`, `*_wasm.go`), such as stdin handling, memory limits and the live database connection.

Every front end builds its analysis state the same way, through `workspace` (see [Startup](#startup)), and gets its providers from `session`, which wires diagnostics, completion, hover, inlay hints and the analyzer over it once. The LSP adds only what is its own: client commands, lazy completion resolve, the Composer hover card and the coverage store.

## Packages

Packages are layered: a package imports only from its own layer or the ones above it. [AGENTS.md](AGENTS.md#architecture-today) holds the rule, and `TestLayerOrder` in `internal/conformance` enforces it.

```
cmd/tusk-php/                 Entry point: flags, subcommands, stdio
internal/
├── textpos/ rule/ strict/    1. Positions and ranges, diagnostic codes, the strict switch
├── protocol/                    LSP wire types, no logic
│
├── document/                 2. Open documents' text and version, edits, and columns in the client's position encoding
├── parser/                      Declarations from the syntax tree (FileNode), PHPDoc, folding, import references
├── types/                       Type model primitives (named, union, intersection, generic, …)
├── phparray/                    PHP array literal helpers
├── stubs/                       Embedded builtin stubs, per PHP version and extension
├── phpdetect/                   Reads the local PHP version (timeout-bounded)
│
├── symbols/                  3. The central index and builtin profiles
├── scope/                       Variables, closures, imports
├── resolve/                     Types, PHPDoc, generics, member chains
├── source/                      What is under the cursor
│
├── config/                   4. .tusk-php.json, client options, framework detection
├── composer/                    composer.json, installed.json, platform; cardhover/, lockfile/, manifest/
├── coverage/                    Coverage reports from PHPUnit and Pest
├── container/                   Laravel, Symfony and Drupal service container bindings
├── models/                      Eloquent, Doctrine, migrations, database schema, array shapes
├── framework/laravel/           Routes, views and view data, translations, components, registrations, Filament closure parameters
│   └── blade/                   Blade templates as virtual PHP
├── framework/livewire/          Livewire's config, which component a view belongs to, computed properties, `wire:` attributes and `$wire`, the components other views name, events, and Volt's functions read as a class
├── framework/symfony/           Routes, translations, console commands, Twig template names and variables; Sylius resource configuration
├── framework/shopware/          Whether a root is a Shopware 6 shop or plugin; the plugins a shop loads as bundles; DAL entity definitions and their fields, and the field paths of a Criteria
├── framework/magento/           Classes Magento generates at build time; what di.xml prefers and wires; the blocks layout XML renders templates with
├── framework/drupal/            Whether a root is a Drupal site, module, theme or profile, and where its web root is; its hooks, its plugins by id and type, the storage and class of its entity types, and its routes by name
├── framework/wordpress/         Whether a root is a WordPress site, plugin or theme; the globals core sets up; the data templates get; WP-CLI stubs
├── indexing/                    What is indexed and how: PHP sources, excludePaths, the maxIndexFiles budget, the vendor file set, the read-and-parse worker pool, the vendor cache
├── workspace/                   Builds the index for a root: files, Composer dependencies, framework analysis
│
├── completion/ hover/        5. Features
├── analyzer/                    Definition, references, symbols, rename, signature help
├── inlayhint/
├── checks/                      Native rules, no LSP types
├── diagnostics/                 Runs checks, plus PHPStan and Pint
├── symquery/ introspect/ deps/ unuseddeps/ graph/
├── session/                     Wires the providers above once, for the LSP, MCP and CLI
│
├── lsp/                      6. LSP transport
├── mcpserver/                   MCP transport
│
└── conformance/              7. Whole-stack invariants and corpus tests (build-tagged)
```

## Core data

These are the shapes everything else queries. The source is authoritative; only the key fields are listed here.

### Symbol (`symbols/index.go`)

Any PHP declaration: class-like, method, property, function, constant, enum case. It carries its `FQN`, `Kind`, `Source` (project, vendor or builtin), location, modifiers, declared and PHPDoc types (`Type`, `ReturnType`, `Params`, `DocComment`), and its children (a class's members). It also records:

- inheritance (`Extends`, `Implements`) and `Supertypes` with their generic type arguments;
- `Templates` and `TypeAliases` (`@template`, `@phpstan-type`);
- PHP 8.4 `Hooks` and `SetVisibility`, and `Attributes`;
- `IsVirtual` for members synthesised from `@property` / `@method` or IDE helper files, and `IsConditional` for a class declared inside a block (a placeholder under `if (false)`, a polyfill under `if (!class_exists(...))`), whose members may not be the ones code runs with.

`symbols.IsBuiltin(sym)` is the one way to tell a builtin symbol.

### Index (`symbols/index.go`)

The thread-safe symbol table every provider reads. Besides FQN, short-name and per-file maps it keeps:

- **lookup indexes:** a case-insensitive FQN index (PHP matches class and function names case-insensitively) and sorted name/FQN lists for prefix search;
- **hierarchy, both directions:** child → parent and parent → children, class → interfaces and interface → implementers, interface → sub-interfaces, class → traits;
- **member tables** by class and name, and a **generation counter** that caches derived from the index (resolution, diagnostics) check to know when they are stale;
- **framework hooks:** call forwards (a class that forwards unknown calls, like an Eloquent model to its query builder), scope conventions for builders, and a class generator that builds Magento's generated classes on a lookup miss and drops them when their source class changes;
- the raw source of indexed files, used by find-references.

Indexing a file parses it outside the lock, then replaces that file's entries in one short critical section.

### Builtin profile (`symbols/`, `stubs/`)

A `BuiltinProfile` is a PHP version and a set of extensions. Builtins are registered in a fixed order, later layers overriding earlier ones:

1. the generated registry: every builtin function's native signature, from reflection of PHP's builds, with the PHPDoc types PHPStan's function map gives it for the selected version where they say more than the native ones (`builtin_signatures_generated.go`, `scripts/generate-builtins.php signatures`); the built-in classes' members carry theirs the same way (`builtin_classes_generated.go`, `classes` mode), and each method has the signature of the selected version: the class table keeps the newest, and `builtin_method_signatures_generated.go` (`method-signatures` mode) the ones before it; then the remaining names;
2. the PHP 7.4 core baseline (`stubs/php/core/php-7.4.php`) and the per-area core stubs (`spl/`, `date/`, `reflection/`, `io-poll/`, `time/`, `uri-*/`, …);
3. core version deltas up to the selected version (`php-8.0.php` … `php-8.6.php`);
4. extension baselines (`stubs/php/extensions/<ext>/php-7.4.php`);
5. extension version deltas;
6. hand-written availability entries (`builtinAvailabilityByName`), which say since which version a builtin exists, for `builtin-unavailable`.

### FileNode (`parser/`)

What `parser.ParseFile()` returns: the namespace and `use` imports, classes (including anonymous ones), interfaces, traits, enums, functions, top-level constants, and the syntax errors it recovered from (reported as `syntax-error`). The parser handles syntax up to PHP 8.6, including property hooks, asymmetric visibility, the pipe operator, partial function application and parameter doc comments. It is fault-tolerant: bail-out conditions, progress guards and partial results on panic.

## Startup

```
Client                              Server
  │──── initialize ─────────────────>│  Load config, detect framework, pick the
  │                                  │  builtin profile (composer platform →
  │                                  │  .tusk-php.json → local PHP), register
  │<─── InitializeResult ───────────│  builtins, create the workspace
  │                                  │
  │──── initialized ────────────────>│  In the background (goSafe):
  │                                  │   - index workspace files
  │                                  │   - index Composer dependencies
  │                                  │   - container analysis
  │                                  │   - coverage reports (read, then watched)
  │                                  │   - Laravel routes
  │                                  │   once both indexes settle:
  │                                  │   - analyse models, Symfony commands
  │                                  │   - re-publish diagnostics for open files
  │                                  │     (or ask the client to pull them again)
```

With several workspace folders this happens for each, one after the other (see [Folders](#folders)).

`workspace` owns these steps (`IndexWorkspace`, `IndexComposerDependencies`, `ScanRoutes`, `AnalyzeModels`, `ScanSymfonyCommands`). The two indexing passes take their mechanics from `indexing`: the source walk and `excludePaths`, the `maxIndexFiles` budget, and a pool of up to eight workers that read and parse files in parallel while the commits to the index happen in walk order. A class declared in several files is the one Composer's autoloader would load (`composer.ClassPaths`), else one outside the folders for tests, stubs and fixtures, whatever the order; `symbols` ranks the declarations as files are committed, and `Index.In` gives a file the view where its own declaration is the class. The LSP server runs them in the background so it can answer straight away; `tusk-php check`, `introspect` and the MCP server call `workspace.Build`, which runs them before returning.

A file can be edited, closed or deleted while a scan of the project runs. What a scan fills in file by file (Gate abilities, routes, console commands, Drupal hooks and so on) holds a `symbols.FileScans`, which notes the files updated meanwhile; the scan reads those again before its result replaces what was there. Nothing waits: no lock is held while files are read, and an edit is taken at once.

Until indexing settles, unknown-symbol findings are held back, since the index isn't complete yet and they would be false. Once it settles, diagnostics for open files are published again with every rule on.

Composer: project files are indexed as `SourceProject`; the PSR-0, PSR-4, classmap and `files` autoload entries of installed packages (Composer 1 and 2) as `SourceVendor`. The walk of the packages runs ahead of the parsing and names the class PSR-4 expects in each file, so until the index is ready `workspace/symbol` finds a class whose file hasn't been read yet: the class loader reads the files whose class name matches, up to 50 a search (`Index.LoadClassesByPrefix`).

Vendor cache: what indexing each vendor file produced (its declarations, word filter and digest) is kept on disk between runs by `indexing.VendorCache`, one file per workspace under the user cache directory (`--cache-dir`). On the next start a vendor file whose size and modification time are unchanged is decoded (`symbols.DecodePrepared`) instead of read and parsed. The cache is keyed by the executable, the project's PHP grammars, the framework and the contents of `composer.lock` and `vendor/composer/installed.json`, so a new build or a Composer change starts over; it is written to a temporary file and renamed into place, and anything that doesn't read back cleanly is parsed instead. The WebAssembly build keeps none.

## The LSP server

### Message loop and output

`Server.Run()` reads one JSON-RPC message at a time and dispatches it (`dispatch.go`). Each handler runs under `recoverPanic`; background work runs through `goSafe`, which recovers panics too. In strict mode both re-panic.

Requests are handled on the loop, so the loop does no work that grows with the workspace. Indexing, workspace-wide work, PHPStan and Pint run in the background. Requests that scan the workspace (references, rename, resolving a code lens) are answered off the loop under a context that `$/cancelRequest` for their id cancels (`cancel.go`): the scan stops taking files, and the request is answered `RequestCancelled` (`-32800`) instead of with a partial result. A cancel for a request already answered, or answered on the loop, does nothing. All output goes through one writer (`output.go`), so frames from the loop and from background goroutines never interleave.

Progress goes to clients that advertise `window.workDoneProgress` (`lsp/progress.go`). Indexing, at startup and after a Composer change, creates a token with `window/workDoneProgress/create` and reports how many files are indexed ("12,000 files") at most every 100 ms: `workspace` counts each committed file with one atomic add, and a ticker reads the count. No percentage is given, as the project's walk runs only a few files ahead of the parsing and the total isn't known until the end. `textDocument/references`, `textDocument/rename` and `workspace/symbol` begin and end progress on the `workDoneToken` a client sends with them.

### Folders

What belongs to a project is on `folder` (`lsp/folder.go`): its `workspace`, `session`, settings, coverage store and the work queued on them. What belongs to the client's connection is on `Server`: open documents, output, requests, capabilities. Handlers ask `folderFor(uri)` for the folder that answers for a file: the deepest one it is in, or for a file outside all of them the first that indexed it.

Each workspace folder is a complete project, sharing nothing with the others, so one can be dropped by letting go of it. References, rename and definitions stay in the folder that answers; `workspace/symbol` and `tusk/coverageReport` merge all of them. A file in two folders, one inside the other, is indexed by both, and edits, saves, closes and watched changes reach both (`foldersWith`).

`workspace/didChangeWorkspaceFolders` only records the folders wanted. `reconcileFolders` then opens and closes folders off the message loop, replaces the list, moves open documents to the folder that now answers for them and registers the file watchers again. Folders are indexed one at a time (`lsp/folder_indexing.go`), one with an open document before the others, which keeps the peak memory down and the first one as fast as if it were alone.

### Documents

Positions inside the server count columns in bytes. `initialize` picks the client's column unit: UTF-8 when the client offers it in `general.positionEncodings`, otherwise UTF-16, the LSP default, and advertises it as `positionEncoding`. Every handler converts request positions to bytes and every position it sends back to the client's unit, in `lsp/positions.go`, against the text of the file each position belongs to (the open document, else the source the index keeps, else the file on disk, read at most once per request). `document.Columns` does the conversion; a line that is ASCII up to the column needs none. LSP counts a lone `\r` as a line break, as PHP does; the language core splits lines on `\n`. So the core reads every file through `textpos.ReadText` and every open document through `document.Store`, both of which give it the text with each lone `\r` turned into `\n`: the same length, so byte offsets agree, and the same lines the client counts. The store keeps the editor's exact text to apply edits to. The same place gives each edit the line ending of the file it goes into: features write `\n`, and `positions.go` turns it into the ending most of that file's lines have, read from the exact text; `\n` for a new file or one without a line break. A `\r\n` in an edit was copied from the file and stays, and a snippet keeps its `\n`, as the client expands it.

Open documents live in a `document.Store`: each one's text and version, the path it was opened under (so a refresh finds the editor's copy of a file whatever spelling of its URI the editor used), and whether it has unsaved changes, all under one `RWMutex`. The server asks for incremental sync, so `didChange` carries range edits; the store converts each range from the client's units to bytes and splices the edits into one buffer in order, outside the lock, then swaps the new text in. A range past the last line is clamped to the end of the text. An edit that still doesn't fit (a negative position, an end before its start), or a document written by someone else while the edit was applied, marks the document diverged: the editor is told once, the server reads the file from disk instead, and later range edits are refused until the editor sends the whole text again or reopens it. A save meanwhile shows the saved file but doesn't end it: a keystroke that lands between the editor writing the file and `didSave` would leave the saved text one edit behind the editor's. After each change the server re-indexes the file: synchronously for files up to 5,000 lines, otherwise through a background queue that only ever indexes the latest version. Diagnostics run in the background after a 200 ms pause in typing, one pending run per file, on a snapshot of the document taken once; a result is dropped when the store has written that document since the snapshot (an edit, a save with different text, or a close and reopen), even if the text came back the same. A `didSave` for a document that isn't open is not stored.

### Methods

| Method | Handled by |
|---|---|
| `initialize`, `initialized`, `shutdown`, `exit` | `lsp` |
| `textDocument/didOpen`, `didChange`, `didClose`, `didSave` | `lsp` (documents, indexing, diagnostics) |
| `textDocument/diagnostic` | `lsp`, for clients that pull diagnostics (see [Diagnostics](#diagnostics)); sends `workspace/diagnostic/refresh` |
| `workspace/willRenameFiles` | `analyzer.RenameFiles`: the namespace, class name and reference edits that go with renaming PHP files or folders, by their PSR-4 paths |
| `workspace/didRenameFiles` | `lsp` → `workspace.Refresh` of the old and new paths |
| `workspace/didCreateFiles` | `lsp`: fills an empty new class file under a PSR-4 root through `workspace/applyEdit`; asked for only when the client supports it. `willCreateFiles` can't do it: the file doesn't exist yet when its edit is applied |
| `workspace/didChangeWorkspaceFolders` | `lsp` (see [Folders](#folders)) |
| `workspace/didChangeWatchedFiles` | `lsp` → `workspace.Refresh`: re-indexes changed project files, and every Composer dependency when `composer.lock` or `vendor/composer/installed.json` changes; registered only with clients that support dynamic registration |
| `textDocument/completion`, `completionItem/resolve` | `completion` |
| `textDocument/hover` | `hover` (`composer/cardhover` for `composer.json`) |
| `textDocument/definition`, `declaration`, `typeDefinition`, `implementation`, `references` | `analyzer` |
| `textDocument/prepareTypeHierarchy`, `typeHierarchy/supertypes`, `typeHierarchy/subtypes` | `analyzer` |
| `textDocument/prepareCallHierarchy`, `callHierarchy/incomingCalls`, `callHierarchy/outgoingCalls` | `analyzer` |
| `textDocument/codeLens`, `codeLens/resolve` | `analyzer`: a file's lenses come from its declarations alone; each is counted when the editor resolves it, as find references and go to implementation count, one at a time and once the workspace is indexed. Sends `workspace/codeLens/refresh` after startup's scans and each re-index |
| `textDocument/documentSymbol`, `workspace/symbol` | `analyzer` |
| `textDocument/documentHighlight`, `foldingRange` | `analyzer` |
| `textDocument/documentLink` | `analyzer` (`framework/laravel` for the path helpers) |
| `textDocument/selectionRange` | `lsp` |
| `textDocument/signatureHelp` | `analyzer` |
| `textDocument/prepareRename`, `rename` | `analyzer` |
| `textDocument/linkedEditingRange` | `analyzer`: a local variable's or parameter's occurrences in its function, from `scope` |
| `textDocument/codeAction` | `analyzer`: import fixes, unknown-class fixes, implement missing methods, constructor and getter/setter generation, extract and inline variable |
| `textDocument/inlayHint` | `inlayhint` |
| `textDocument/semanticTokens/full`, `full/delta`, `range` | `lsp`; sends `workspace/semanticTokens/refresh` once indexing finishes |
| `textDocument/formatting` | `diagnostics` (Laravel Pint on a temporary copy), through `session`; offered while Pint is available and enabled: registered and unregistered as Composer changes or settings change, for clients that register it dynamically, otherwise decided at `initialize` |
| `workspace/executeCommand` | `lsp`: `tuskPhpLsp.namespaceForPath`, `copyNamespace`, `moveToNamespace`, `createObject`, `copyReference`, `debugDocument` |
| `tusk/coverageReport`, `tusk/fileCoverage` | `coverage` |

The last row is behind the experimental `tuskCoverage` capability, for editors that show coverage.

Blade views (`.blade.php`) are compiled to virtual PHP (`framework/laravel/blade`) with a map back to the template. Hover, completion, definition, references and diagnostics run on that PHP and are mapped back. Requests inside the class a single-file component starts with run on that class's own text, as the index reads it; find references, rename and highlights on a component's member anywhere else in a view run on the template's own text (`analyzer/livewire_members.go`); Blade's own directives, components and view names are answered by `lsp/blade_features.go`, and `wire:` attributes, `$wire`, `<livewire:…>` components and Livewire events by `lsp/livewire.go`, on the template's own text. Blade files are not added to the symbol index, except the class of a Livewire component written in its view.

YAML documents (`.yaml`, `.yml`) are opened and kept current but never indexed or checked as PHP. `lsp/yaml.go` routes every request on one before the PHP handlers: completion and definition go to the providers' YAML entry points (`GetYAMLCompletions`, `FindYAMLDefinition`), which answer for Symfony config files (`%parameter%` and `%env(…)%` references, read by `framework/symfony`) and Drupal's routing and links files (the routes, classes and methods they name, read by `framework/drupal`), and every other request gets an empty result.

Twig templates (`.twig`) are routed the same way, to `lsp/twig.go`: completion, hover and definition go to `GetTwigCompletions`, `GetTwigHover` and `FindTwigDefinition`, which show what `framework/symfony`'s `TwigTypes` finds. The variables a template gets are read in two steps. `TwigData` indexes, file by file as PHP is indexed, the places that render each template with data (`render()` and its siblings, `TemplatedEmail::context()`, `#[Template]`); `TwigTypes` types what they pass, with the resolver, the first time a template is asked about, and keeps it until the index or those places change. A request then reads only the template's own tags up to the cursor, for what `for`, `set`, `with`, `macro` and `import` declare. No request scans the project.

## The MCP server

`mcpserver` serves tools for AI agents over stdio: symbol lookup and explanation, references, diagnostics, project summary, container bindings, coverage, Laravel and Symfony routes, Laravel model schemas, and the database schema (`db_*`). It builds the workspace with `workspace.Build` and wires its own providers. See [docs/ai-agents.md](docs/ai-agents.md).

## Features

### Shared foundations

Every feature goes through these, so completion, hover, definition, references, rename, inlay hints and diagnostics agree:

- **`source`** (package `sourcectx`, `sourcectx.Analyze`): what is under the cursor: access kind (instance, static, …), the enclosing function, closure, method and class, and the namespace and imports in effect at that position.
- **`scope`**: variables, parameters, closure captures (including implicit `fn` captures), `foreach`/`catch` bindings, destructuring, grouped imports.
- **`resolve`**: types. PHPDoc (unions, intersections, shapes, literals, conditional types, `@phpstan-`/`@psalm-` tags), generics and templates, type aliases, class-string bindings, variable types with branch-aware narrowing, and one typer for expressions, `typeOf`, that reads the file's syntax tree and that every feature uses (`NodeType` for a node, `ReceiverAt`/`ReceiverTypeAt`/`CallTypeAt` at the cursor). A project's own method or function that only hands an argument to the container, as Laravel's `Job::resolve($class)` does, gives what the container gives for it, unless it declares a type of its own: the parser reads which call a function hands a parameter to (`parser.ParamForward`, kept on its symbol, so no file is read again), and `Engine.ForwardedType` asks the container. Results are memoised per index generation.

### Providers

- **`completion`**: classifies the cursor through `source` (member access, static access, `new`, namespaces and `use`, attributes, container calls, framework strings such as route, view, config and translation names) and ranks results: types, then same-namespace project symbols, other project symbols, builtins, vendor symbols, keywords.
- **`hover`**: a markdown card: the declaration as PHP (with asymmetric visibility and property hooks), its PHPDoc, where it comes from (parent, override, container binding), coverage, and a PHP manual link for builtins.
- **`analyzer`**: definition, type definition, implementation (through the reverse hierarchy maps), references (from the index's cached source, never re-reading disk), document and workspace symbols, signature help, rename. Builtins are never renamed or navigated into, and an unresolved receiver gives no answer rather than a guess.
- **`inlayhint`**: variable types, `foreach` variable types, closure return types, method return types, and parameter names at call sites.

### Diagnostics

Three sources, kept apart:

1. **Native rules** (`checks`, run by `diagnostics`): unknown classes, functions and members, undefined and unused variables, unused imports and private members, argument counts, deprecations, unavailable builtins for the project's PHP version, invalid overrides, unreachable code, redundant types and nullsafe operators, unknown Eloquent columns and relations, and more. `checks` has no LSP types, so the same rules serve `tusk-php check` and MCP. Every rule, its default severity and an example are in [docs/checks.md](docs/checks.md); how to change them is in [docs/diagnostics.md](docs/diagnostics.md).
   - Cheap rules run after the 200 ms pause on the edited file only.
   - Heavier, type-aware rules run on save (`AnalyzeOnSave`); `tusk-php check` and MCP run both tiers.
2. **PHPStan**, on save, when the project has it: its JSON output, with ranges narrowed to the identifier each message names.
3. **Laravel Pint**, on save, when the project has it: style differences as warnings.

What a save found is kept with the text it was found in: the text as saved for the on-save rules, the file on disk for the tools. Each later pass places those findings in the current text through a line diff (`diagnostics/placement.go`): a finding moves with its lines, and one whose lines were edited or deleted isn't reported. Undoing the edit brings it back, as nothing is dropped until the next save or the close. The diff costs about 0.2 ms on a 5,000-line file with findings and nothing on one without, once per pass, so after the pause in typing rather than on each keystroke.

A client gets the findings of all three one way (`lsp/pull_diagnostics.go`). One that supports both `textDocument/diagnostic` and `workspace/diagnostic/refresh` pulls them and is never pushed any, as editors keep the two apart and would show each finding twice. Every other client is pushed them with `textDocument/publishDiagnostics`. A pull is worked out off the message loop, in the slots background passes share, once the file has gone 200 ms without an edit; an edit that arrives meanwhile starts it over. Its result id stands for the document's version and the findings themselves, so `unchanged` is right whatever else changed, and the server keeps nothing between pulls. Wherever the server would push a document again (indexing finished, a save's rules and tools, another file's declarations, Composer, settings or folders changed) it asks for a refresh instead, once for changes within 50 ms. It advertises `interFileDependencies: false`, though PHP files depend on each other: `true` has the client pull every open file after each edit, and the refresh covers the edits that matter. `workspace/diagnostic` isn't served.

### The engine boundary

The packages the editor doesn't need to analyse code (everything under `internal/` except the transports, the editor features, `session` and the CLI-only tools) are the analysis engine. They never import `protocol`, the transports or the editor features: they use `textpos` positions, read client settings as `config.ClientOptions` and return `diagnostics.Diagnostic`, and `session.LSPDiagnostics` gives those the LSP's shape at the edge. `TestEngineBoundary` in `conformance` fails when an engine package imports across.

The engine stays in this module. Moving it into a module or repository of its own was planned and dropped ([#527](https://github.com/Tusk-PHP/lsp/issues/527)): it would have to publish nearly the whole core as API that [#140](https://github.com/Tusk-PHP/lsp/issues/140) is about to change, and turn most fixes, which touch the core and an editor feature together, into two changes and a version bump.

PHP's own lexer, syntax tree and parser are the exception: they live in [Tusk-PHP/parser](https://github.com/Tusk-PHP/parser), a module of their own so other tools can reuse them ([#798](https://github.com/Tusk-PHP/lsp/issues/798)). They change less often than the engine, depend on nothing in it, and are compared with PHP itself in that repository's CI.

## Project context

- **`config`** merges `.tusk-php.json` with the client's `initializationOptions` and detects the framework (`artisan`, Shopware's core or a plugin's Composer type, `bin/console`, `bin/magento`, Drupal core or an extension's `.info.yml`, WordPress's own files or a plugin or theme header, or `composer.json`). Every option is in [docs/configuration.md](docs/configuration.md).
- **`composer`** reads `composer.json`, `composer.lock` and `vendor/composer/installed.json`: autoload entries, the PHP version and extensions for the builtin profile, suggested packages, and Laravel/Symfony package discovery. `cardhover`, `lockfile` and `manifest` power hover and definition inside `composer.json`.
- **`container`**: Laravel service providers (`bind`, `singleton`, …) and framework bindings; Symfony `services.yaml`, `services.xml` (with the files under `config/services/`; services, aliases, parents, tags, parameters and `<prototype>`, by `<when env>`), PHP config and `#[Autowire]` (a property a constructor promotes takes the type arguments of the service `#[Autowire]` or the configuration's arguments pass it, through `resolve.Engine.InjectedProperty`), and the service config of the bundles `config/bundles.php` enables (in a Shopware project, its plugins too) (found from their classes in the index, read below the app's own config and only in the environments each bundle is enabled in). A YAML service that names a `parent` and no class takes its parent's. In a Drupal site, `core/core.services.yml` and every extension's `<name>.services.yml` (beside its `.info.yml`; core, contrib, custom and a multisite's, not test modules), read with the same YAML reader, and the hook classes in each extension's `src/Hook`, registered under their class name; `framework/drupal` lists the files, as Drupal's enabled modules are only in its database. A Drupal service that a `decorates:` definition replaces, or a service provider's `alter()` changes (`setClass()` and the like on its definition, or an id it registers or aliases again), isn't typed, as what it is depends on which modules are enabled; an interface or class id aliased to one is typed as that interface or class. `entity_type.manager`, which contributed modules such as Trash decorate, is typed as `EntityTypeManagerInterface`. `getStorage('<id>')` on an entity type manager is typed through the same hook as a container call (`CallType`), from `framework/drupal`'s `StorageType`. In Drupal, `get()` resolves a service only on a receiver typed as a container, since `get('settings')` on an entity or a typed data object isn't one. `\Drupal::service()` resolves like `$container->get()`, and an `@id` argument in a Symfony config file or a Drupal services file completes and goes to the service's registration.
- **`models`**: Eloquent attributes, casts, relations, scopes and accessors; Doctrine entities; table columns from migrations (read from tokens) or, when configured, the live database; IDE helper files.
- **`framework/laravel`**: routes, views and the data each view receives, translations, Blade components and provider registrations (directives, components, view namespaces), and call forwarding for facades and models.
- **`framework/livewire`**: Livewire's config (`class_namespace`, `view_path`, `component_locations`, `component_namespaces`; the app's file over the installed Livewire's), and which component a view belongs to: the view a class component's `render()` names or, with no `render()`, the one its name under `class_namespace` gives (both are renders in Laravel's view data, linked per file), or the class a Livewire 4 single-file component declares in the view (indexed under the view's own URI) or a multi-file component in the class file beside it. A view written with Volt's functional API has no class: `FunctionalClass` (`volt.go`) writes the one Volt makes of its `state()`, `computed()` and closures, places its members where the view says them, and `symbols.Index.DeclareClass` adds it beside the view's PHP. In a linked view `$this` is the component (the view's header declares `/** @var Component $this */`, which the resolver reads outside a class) and its public properties are the view's variables, listed before the rest. A component's `#[Computed]` methods and Livewire 2's `getNameProperty()` are added to it as virtual properties, after each time its file is indexed, as models' relations are. `livewire.Views` answers what a view's `wire:` attributes and the `$wire` of its Alpine expressions name, for completion, hover, definition, signature help and the `invalid-wire-*` checks: it reads the tags of the view (`markup.go`) and only the names, calls, strings and brackets of a value's JavaScript (`expression.go`), in one pass, and follows property paths through form objects, array shapes and the keys of a property's default (`paths.go`). The checks run only when the view is surely one component's (`TypedInputs.ThisOnly`) and all that component inherits is indexed; an action is also checked against the names Alpine gives it, in the view and in the templates of the Blade components around it (`scope.go`). The component a name stands for (`<livewire:posts.show />`, `@livewire('posts.show')`, `Route::livewire()`) is looked up in the symbol index in the order Livewire uses (`names.go`): registered classes, the class namespaces, then the multi-file and single-file components of each location. There is no index of names to keep current; completion lists the known subclasses of `Livewire\Component` and names each by where it is. `livewire.Sources` holds those places: the config plus what service providers register, read by `laravel.Providers` with the Blade registrations and forgotten with them. A tag's attributes are the parameters of `mount()` and the public properties (`tags.go`). `livewire.Views.Uses` asks the opposite of what a name means: where a view names a member, in its attributes, scripts, directives, `$this->…`, variables and component tags (`uses.go`, `uses_view_php.go`), and `PHPUses` where the component's class names it in a string (`$rules`, `reset('count')`, listeners; `uses_php.go`). Each use knows how to write a new name there (`:open-all`, `updatedCount()`), and says when it may be something else: a view another component renders with a member of its own, a variable the renderer passes as well or the view reassigns, a name an `x-data` defines. References list those too; a rename is refused with that reason. `Views.Renderers` and `Views.Given`, from `laravel.ViewTypes`, say which components render a view, itself or as a part, and which give it a variable. Members named after another (`member.go`: a property's `updated…` hooks, the `$this->total` of a `#[Computed]` method) are renamed with it. A missing component is reported only when `Sources.Complete` says every place could be read, the installed Livewire is 3 or 4 without Volt, and no file is where the component would be. Events are the one thing indexed here: `livewire.Events` keeps the places that dispatch or listen for each name, per file as files are indexed, from a class's calls, `#[On]` and `$listeners` and from a view's attributes (`events_read.go`); the listeners of packages come from the symbol index once it is complete. A name only known at runtime is left out, and which listeners a dispatch reaches (`->to()`, `->self()`) is worked out when asked (`events.go`). What Livewire's traits leave untyped (`$paginators`, an uploaded file's preview, a property `#[Validate]` or a file input says is an upload) is typed in `members.go` and `viewdata.go`, which also reads the data a component's `with()` gives its view.
- **`framework/symfony`**: routes, translations and console commands; Twig template names (`templates/`, the folders `twig.paths` in `config/packages/twig.yaml` adds, and each enabled bundle's templates under `@Namespace`, overridden from `templates/bundles/`, and under `@!Namespace` past the override); the variables those templates can read, with `twig.globals` and `app`, and the members Twig finds on them (`name`, `getName()`, `isName()`, `hasName()`); and the resources Sylius' ResourceBundle registers services for, read from a bundle's `DependencyInjection/Configuration.php` (the defaults its tree builder declares, prototypes' included, with the application name its extension's `registerResources()` passes) and from the `resources` of a bundle's YAML configuration. The container reads them from the enabled bundles' `DependencyInjection` and `Resources/config` and from `config/packages`, each overriding the one before, and binds `<app>.repository|factory|manager|controller.<name>` once every other source is applied, never over a service a file defines: a repository or factory typed with the resource's model (its default the Doctrine ORM `EntityRepository` and ResourceBundle's `Factory`), and nothing for a class it can't know (another driver's default, a parameter other than a resource's model).
- **`framework/shopware`**: whether a root is Shopware 6: a shop that requires `shopware/core` (checked before Symfony, since a shop is a Symfony Flex app), Shopware's own repository, or a plugin opened on its own (its Composer type `shopware-platform-plugin` or `extra.shopware-plugin-class`); the plugin classes the container reads as bundles, from the plugins under `custom/plugins` and `custom/static-plugins` or the plugin itself; and the DAL's entities, read from their classes (those below `EntityDefinition`, through the return values of `getEntityName()`, `getEntityClass()` and `getCollectionClass()`, and those with `#[Entity]`) once the index is built and then file by file, for the container to bind `<entity>.repository` to `EntityRepository<CollectionClass>`. The same pass reads each class's part of an entity's fields (the field objects made in `defineFields()`, `defaultFields()` and `getBaseFields()`, the properties with a field attribute, and what entity extensions add), put together along the parents when asked for; a field whose name isn't a constant value is missing, so the list never says that a field doesn't exist. `FieldPathArg` recognizes a field path in a `Criteria`'s methods, filters, sortings and aggregations, and finds its entity from the repository the `Criteria` reaches in the same function (`criteriaFlow`, through variables, clones, closures and `getAssociation()`) or from a leading entity name; completion and go to definition ask it. A Shopware project gets every Symfony feature: features ask `config.FeatureFramework`, which answers `symfony` for it.
- **`framework/magento`**: generated classes (`*Factory`, `*\Proxy`, `*\Interceptor`, `*SearchResults`, `*ExtensionInterface`, `*Extension`), built from their source class on demand; and the project's `di.xml` files (`app/etc`, and every module's global and area `etc/di.xml`), which the container reads after indexing and again when one changes: a `<preference>` answers a member an interface doesn't declare from the class preferred for it, and every place `di.xml` names a class (a preference, `<type>`, `<plugin>`, virtual type or object argument) is among that class's references; and the layout XML of every module and theme (`view/<area>/layout/*.xml`, `<Module_Name>/layout/*.xml`), read with `di.xml`, which binds each template to the blocks that render it (a `<block>`'s `template`, a `<referenceBlock>`'s, `setTemplate` and a `template` argument), so `$block` in a template is typed as those blocks through the resolver's `TemplateVar` hook (`Layouts`), a virtual type as the class it's made from.
- **`framework/drupal`**: whether a root is Drupal: a site (core's `lib/Drupal.php` in its web root, which it also finds), a module, theme or profile opened on its own (its `.info.yml`), or a project that requires Drupal core or has a Drupal extension's Composer type. A Drupal project's PHP sources include `.module`, `.install`, `.theme`, `.inc`, `.profile` and `.engine` files (`indexing.Sources`), indexed, watched and analysed like `.php`; elsewhere those extensions aren't PHP. `Plugins` holds the plugins the indexed classes declare, by id, read once the index is built and then file by file: from an attribute that implements Drupal's plugin `AttributeInterface`, or an annotation in the class's doc comment, with the folder below its extension's namespace (`Plugin/Block`) that Drupal finds it by. Which plugins a manager finds (`ManagedType`) is read from what its constructor passes `DefaultPluginManager`'s, when it is first asked for and again once its class is re-indexed: the folder, the attribute and the annotation. A manager that serves several types, such as the views and migrate ones, takes the rest of the folder from the first argument its service is built with (`ServiceBinding.FirstArgument`); without it, an id that is in more than one of those types names none. `NameAt` recognizes a string that names a plugin, for completion, hover and definition: the id given to a manager's `createInstance()`, `getDefinition()` or `hasDefinition()`, the entity type id given to an entity type manager's (`getStorage()`, `getListBuilder()`, `getFormObject()` and the like), and a render array's `'#type'`. An entity type is a plugin too, so `Find` with `EntityTypes` gives an entity type id's class, and `EntityType` a handler class it declares, such as a form, read from the class's file once until it is indexed again. `StorageType` types `getStorage('<id>')` as the storage class the entity type declares, or the default for a content or config entity type, with the entity class as its type argument: `NodeStorage<Node>`. `StorageMappings`, template mappings on core's storage interfaces, make `load()`, `loadMultiple()`, `create()` and the rest give that class, unless the storage documents another type. An id that isn't a literal or names no known entity type leaves the declared type. What `hook_entity_type_alter()` or a bundle class changes isn't followed: these normally extend the class they replace. `Routes` holds the routes by name, read in one pass once the index is built, then file by file as PHP is re-indexed (`UpdateFile`) and as YAML changes on disk (`FilesChanged`): those of each extension's `<name>.routing.yml`; those `#[Route]` declares in an extension's `Controller` and `Form` namespaces, as Drupal 11.4 finds them; and those code adds by a literal name in a class `route_callbacks` names, a route subscriber (`RouteSubscriberBase`) or an entity type's route provider. `entity.<type>.<link>` is looked up in the entity type's links, as `toUrl()` names it. A name made at runtime (views', field UI's) isn't known, and nothing is reported about it. `Routes.NameAt` recognizes a route's name in PHP, by the type of the object that takes it or a comparison with `getRouteName()`, and `YAMLReferenceAt` a value of a routing or links file.
- **`framework/pest`**: what a Pest test's `$this` is: the test case and traits `uses()` or `pest()->extend()` bind in the test file, or in `tests/Pest.php` for its directory (`->in('Feature')`), read when either file is indexed;
- **`framework/wordpress`**: whether a root is WordPress: a site, a plugin or theme opened on its own (its header, read as WordPress reads it), or a project requiring a WordPress package; and the types of the globals core sets up (`$wpdb`, `$wp_query`, `$post`, …), which `global $wpdb;` takes; the data each template gets from the calls that render it (`wc_get_template()`, `wc_get_template_html()`, `load_template()`, `get_template_part()`), indexed per file by the template's name and typed where it's passed (`TemplateData`, `TemplateTypes`, the resolver's `TemplateVar` hook); and WP-CLI's API, embedded from `php-stubs/wp-cli-stubs` and indexed as built-in declarations in a WordPress workspace, so a WP-CLI the project installs wins over it.
- **`coverage`**: reads coverage reports from PHPUnit and Pest (it never runs tests) for hover, the editor's coverage view and MCP.

## Concurrency

- **Index**: `sync.RWMutex`. The lock is held only to read or swap data; files are parsed and their symbols built outside it.
- **Documents**: `document.Store`, a map under an `RWMutex` held only to read or swap a document; large-file indexing goes through a per-document queue that keeps only the latest version.
- **Message loop**: single-threaded, one message at a time.
- **Background work**: `goSafe` goroutines with panic recovery; their results are checked against the document version before they are used.
- **Output**: one writer, so frames never interleave.
- **Providers**: stateless query objects over the index.

Concurrent, cancellable request handling and versioned document snapshots are planned ([#114](https://github.com/Tusk-PHP/lsp/issues/114)).

## Request flow example

```
User hovers "info" in $this->logger->info()
  ↓
textDocument/hover {uri, position}
  ↓
Server.handleHover → hover.Provider.GetHover(uri, source, position)
  ├─ resolve.Resolver.ReceiverTypeAt finds the member access at the cursor
  │  in the file's syntax tree and types its receiver with typeOf (the typer
  │  completion, definition, inlay hints and diagnostics share):
  │    $this->logger->info → receiver $this->logger
  │    $this  → App\Service (enclosing class)
  │    logger → property type Monolog\Logger
  ├─ member lookup: Monolog\Logger::info
  └─ format the hover card
  ↓
response written through the single output writer
```

## Tests

- Unit tests sit next to the code and use the mock project in `testdata/project/` (`make test`, with `-race`).
- `conformance` (build tag `conformance`) checks whole-stack invariants over a real-world PHP corpus fetched by `scripts/fetch-corpus.sh` (`make conformance-pr`, `make conformance`).
- Field baselines hold the diagnostics for Laravel, Symfony, WordPress and Magento 2 at pinned commits in `testdata/field/*.baseline`; CI fails when findings appear or vanish (`make field-baseline`).
- `bench/` compares speed, memory and correct answers with other PHP language servers (`make bench`).

## Editor extensions

The extensions live in their own repositories and download a released `tusk-php` binary, pinned by version and checked against the SHA-256 sums published with the release:

- **VS Code**: [`Tusk-PHP/vscode`](https://github.com/Tusk-PHP/vscode), which passes its settings as `initializationOptions`.
- **Zed**: [`Tusk-PHP/zed`](https://github.com/Tusk-PHP/zed). Zed users can't configure the server, so every default has to work without configuration.
