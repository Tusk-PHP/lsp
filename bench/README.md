# Benchmarking tusk-php against other PHP language servers

`lspbench` asks several PHP language servers the same questions an editor would
ask, at the same caret positions, in the same workspaces — then reports how fast
each one starts, how much memory it holds, how quickly it answers, and how many
answers are right.

It talks nothing but plain LSP over stdio, so adding a server is a JSON entry,
not code.

## Quick start

```bash
bash bench/tools/install.sh      # fetch the other servers into bench/.tools/
go run ./bench/lspbench -list    # what is installed, and what will be asked
go run ./bench/lspbench          # run everything, write a report
```

Results land in `bench/results/<timestamp>/`: `results.json` (every case, every
timing) and `report.md` (tables). Both are gitignored.

Useful flags:

```bash
go run ./bench/lspbench -servers tusk-php            # one server
go run ./bench/lspbench -workspaces symfony          # one workspace
go run ./bench/lspbench -features hover,completion   # one kind of question
go run ./bench/lspbench -cases eloquent -v           # cases whose id matches, verbosely
go run ./bench/lspbench -repeat 20                   # more samples per case
```

## Who is being compared

| server | what it is | how it is run |
|---|---|---|
| **tusk-php** | this repository | `build/tusk-php --stdio` |
| **Intelephense** | the de-facto default for VS Code; closed source, free tier plus a paid licence | npm package, licensed when `INTELEPHENSE_LICENCE_KEY` is set |
| **Phpactor** | open-source PHP server, also the engine behind several Vim/Neovim setups | official phar |
| **php-lsp** | Rust server by jorgsowa, MIT | prebuilt release binary, stdio with no arguments |
| **PHPantom** | Rust server, MIT | prebuilt release binary, `--stdio` |
| **Psalm** | static analyser with a language-server front end | off by default: it will not start without a `psalm.xml` in the workspace |

`install.sh` verifies a downloaded release against its published `.sha256`
sidecar when the project ships one (php-lsp does; PHPantom does not yet), and
refuses to install on a mismatch.

Deliberately absent: **php-language-server** (felixfbecker) is unmaintained and
does not run on modern PHP; **Serenata** is archived; **DEVSENSE PHP Tools** is
proprietary and not distributed as a standalone stdio server. If any of that
changes, they are three lines of `servers.json` each.

## What is measured

**Start-up.** Two numbers, both from process spawn:

- *initialize* — the response to the `initialize` request. This is only the
  handshake; every server answers it long before it can answer a question.
- *ready* — the first moment the server correctly answers a cross-file question
  (the `readyProbe` case of each workspace, polled every 250 ms). This is the
  only start-up figure that means the same thing everywhere, because servers
  signal "finished indexing" differently, or not at all. Where a server does
  emit its own signal, it is recorded alongside for reference.

**Footprint.** Peak RSS of the server *and its children*, sampled four times a
second, reported both at the moment of readiness and across the whole run, plus
total CPU seconds. Between readiness and the first case, RSS is also sampled
for a fixed window (`-settle`, 5 s): the median of the window's second half is
the **settled RSS** (`settledRssMB`), what the server holds once indexing has
finished, before the cases add their own work. A Node or PHP server carries its runtime in these numbers.
That is a real cost to the user, but it is not a like-for-like comparison of
indexing strategy — read it as "what the machine pays", not "who wrote better
code". Tusk PHP runs with PHPStan and Pint turned off (`servers.json`): in a
project that ships them it starts them as separate processes for extra
diagnostics, which no other server here does, and on the Filament demo they
alone would add about 270 MB.

**Latency.** Per case: one warm-up call, then five timed calls, reported as
p50/p95 per feature. Measured after readiness, so this is steady-state editing,
not cold start.

**Correctness.** Each case asserts what the answer must contain, loosely enough
that formatting differences do not matter:

- *hover* / *signatureHelp* — the flattened text must contain given substrings,
  or one of several where answers are as right as each other (`containsAny`)
- *definition* / *typeDefinition* / *implementation* — some returned target must
  be in the expected file, on a line containing the expected declaration
  (±2 lines, because servers disagree about whether a definition points at the
  docblock, the attribute, or the declaration)
- *completion* — the expected names must be offered; the report records their
  rank and the total item count. An item's name is what the editor matches the
  typed text against: its `filterText`, else its label without a parameter
  list, so `setName` and `setName($name)` grade the same. When the item's edit
  replaces text already typed before the caret (`app.` → `app.name`), that text
  is dropped first, so both servers that insert `name` and ones that replace
  the whole key pass
- *references* — a minimum count plus the files that must appear
- *documentSymbol* / *workspaceSymbol* — the expected names must appear
- *rename* — the edit must touch every file in `files` and none in
  `unedited`, with between `minCount` and `maxCount` text edits in all; the
  edit is never applied
- *diagnostics* — a finding on the expected line whose message uses any of
  several accepted wordings, or, for the clean file, no error or warning at all

A case the server does not advertise support for is scored `n/a` and left out of
the denominator, never counted as a failure. A case where the server *did*
advertise the capability and then failed to answer — typically no reply at all
before the request timeout — is scored `err`, and the run records both the
server's advertised capability list and the tail of its stderr so the two can be
told apart afterwards.

## Fairness rules

These are the things that make the numbers mean anything. They are enforced by
the harness, not by convention:

1. **Same questions, same positions.** Every server gets the identical caret,
   computed from an anchor string rather than a line number, so the suite does
   not silently drift when a fixture is edited.
2. **Cold cache, every run.** Each server's cache directory lives under
   `bench/.work/<server>/<workspace>` and is deleted before the run. The harness
   refuses to delete anything outside `bench/.work`.
3. **Warm page cache.** Every PHP file in the workspace is read once before the
   first server starts, so whoever runs first does not pay for cold I/O.
4. **Sequential.** One server at a time; no CPU contention.
5. **Editor-shaped client.** The harness advertises the capabilities VS Code
   advertises and answers the server→client requests an editor answers
   (`workspace/configuration`, `window/workDoneProgress/create`,
   `client/registerCapability`). A server that stalls waiting for a reply is a
   harness bug, not a server result.
6. **Every server at its best.** Intelephense runs licensed when
   `INTELEPHENSE_LICENCE_KEY` is set, as it is for the published numbers, so
   its premium features (rename, code actions, find implementations) are
   asked like everyone else's. Without a key they are scored `n/a`, not
   failed, and the report says which way it ran.
7. **Diagnostics get `didSave` as well as `didOpen`,** because some servers only
   analyse on save, and the question is what the analysis finds — not which
   notification a server listens for.

## The numbers in the README

The README's tables come from the **release benchmark**: the
[Benchmark workflow](../.github/workflows/bench.yml) on GitHub Actions
(`ubuntu-latest`), one job per workspace, every server one after another on
the same machine, with Intelephense licensed. It runs once per release, and
only for a release that can change the numbers: tag it with `[bench]` in the
tag message and the release workflow starts it.

```bash
git tag -a 0.20.0 -m "0.20.0 [bench]"
```

It can also be started by hand for any released tag, from the Actions tab or:

```bash
gh workflow run bench.yml -f tag=0.20.0
```

The harness and the questions come from the workflow's commit and the server
is built from the tag, so an older release can be measured with today's
suite. Each job writes its `report.md` to the run's summary and uploads
`results.json` as an artifact.

To run the same thing locally (numbers on your machine will differ):

```bash
make reference-apps && make bench-install && make bench
```

How to read the tables:

- **Ready** is the first correct answer to the workspace's ready probe. On
  Sylius, WooCommerce and Mage-OS the probe is a workspace-symbol search that
  only a finished index answers, so it measures a full index; elsewhere it is
  a cross-file go-to-definition, which a server may answer before indexing
  ends. A server that doesn't answer within five minutes is shown as "over 5 min".
- **Peak memory** is the server and its child processes across the whole run,
  runtime included (see [What is measured](#what-is-measured)).
- **Correct answers** count completion, definition, hover, references,
  signature help, symbols and diagnostics. Cases a server doesn't advertise
  support for are left out of its count, so its denominator can be smaller.
- Tusk PHP's PHPStan and Pint integrations are off, since no other server
  starts external tools.

## Workspaces

| name | source | size | what it exercises |
|---|---|---|---|
| `laravel` | `testdata/laravel` | ~9.7k PHP files with full `vendor/` | large-workspace indexing, Eloquent, framework depth |
| `filament` | `testdata/filament` (fetched: `make filament-workspace`) | ~23.8k PHP files with full `vendor/` | the large workspace: deep `static` builder chains through traits, closures, Livewire and Blade components, Eloquent |
| `symfony` | `testdata/symfony` | ~1.1k PHP files with `vendor/` | DI, autowired services, entities, PHP builtins |
| `diagnostics` | `bench/workspaces/diagnostics` | 6 files, no `vendor/` | one deliberate defect per file, plus a clean file to catch false positives |
| `sylius` | `testdata/sylius` (fetched: `bash scripts/fetch-sylius.sh`) | ~29.6k PHP files with full `vendor/` | the Symfony reference app: container, Doctrine entities and repositories, routes, translations, API Platform |
| `woocommerce` | `testdata/woocommerce` (fetched: `bash scripts/fetch-woocommerce.sh`) | ~5.2k PHP files: WordPress plus the plugin and its `vendor/` | the WordPress reference app: hooks, template variables, globals, `define()` constants, docblock-typed code |
| `mageos` | `testdata/mageos` (fetched: `bash scripts/fetch-mageos.sh`) | ~55k PHP files, Magento under `vendor/` | the Magento 2 reference app: `di.xml` preferences and plugins, generated factories, service contracts, layout |
| `drupal` | `testdata/drupal` (fetched: `bash scripts/fetch-drupal.sh`) | ~21k PHP files: Drupal 11 core and 48 contrib modules under `web/`, plus `vendor/` | the Drupal reference app: services, entity storage, routes, plugins, hooks, procedural code in `.module` files |
| `shopware` | `testdata/shopware` (fetched: `bash scripts/fetch-shopware.sh`) | ~21k PHP files: Shopware's core, storefront and administration under `vendor/`, four plugins in `custom/plugins` | the Shopware 6 reference app: DAL repositories and criteria, plugin services in PHP and XML, plugin config |

`laravel` and `symfony` are the repository's existing test fixtures, so the suite
tracks the same code the unit tests do. `filament` is the Filament demo app at a
pinned commit; it isn't committed, and a run without it skips the workspace. `diagnostics` is benchmark-only and lives here
rather than in `testdata/` precisely because it contains code that is *meant* to
be wrong — it must never reach the conformance corpus.

## Reference apps and pass marks

`filament`, `sylius`, `woocommerce`, `mageos`, `drupal` and `shopware` are the reference apps for
1.0.0, one per framework (Tusk-PHP/lsp#431). `make reference-apps` fetches
them; `make bench-reference` benchmarks this server on them and checks the
run against `bench/passmarks.json` (`-passmarks`): per workspace, the
minimum number of cases passed, the time to ready, the peak and settled RSS and the p95
latency of correct answers per feature. A miss fails the run, which is how CI
gates on them. The marks are ratchets: raise them when a change earns it, and
lower one only with a reason in the pull request.

Their suites set `waitForIndex`: once the ready probe passes, cases wait
for the server's `indexDone` notification (Tusk PHP logs `PHP LSP: Index
ready`), so a probe answered from a half-built index can't make later cases
fail by timing. The ready time is still the probe's.

Cases are tagged by the PHP syntax and the framework feature they exercise
(`variable`, `class-constant`, `match`, `generics`, `hooks`, `di-xml`, ...),
and the report adds a table of correctness per tag across all workspaces, so
a gap reads the same whichever app it shows up in.

## Adding a case

Cases live in `bench/suite/*.json`. A caret is an anchor string plus a rune
offset from its start, so it survives edits above it:

```json
{
  "id": "def.eloquent-relation",
  "feature": "definition",
  "desc": "property access that resolves to an Eloquent relation method",
  "file": "app/Http/Controllers/CategoryController.php",
  "anchor": "$category->products;",
  "offset": 13,
  "expect": { "targetFile": "app/Models/Category.php", "targetSymbol": "function products" },
  "tags": ["laravel", "eloquent"]
}
```

A case can change something first, with `before`, to measure the server
while it catches up:

- `"before": {"typing": {"anchor": "...", "offset": 9, "text": "customer->name;", "rounds": 10}}`
  types `text` at that caret one character at a time and deletes it again,
  `rounds` times (300 `didChange` notifications here), before every warm-up
  and timed call. Edits are sent as ranges when the server asked for
  incremental sync, as the whole text otherwise; the document ends as it
  started.
- `"before": {"writeFile": {"path": "app/Models/Probe.php", "text": "<?php ..."}}`
  writes the file while the server runs and sends
  `workspace/didChangeWatchedFiles`, as a branch switch or a generator would.
  The case is then asked until it passes, for up to `timeoutSec` (10), and the
  time that took is recorded as `settleMs`. The file is put back as it was, or
  removed, after the case.

Their latency is reported on its own row (`completion after typing`,
`workspaceSymbol after a disk change`), so it can't skew the plain cases' numbers,
and pass marks can name those rows.

Two rules of thumb, learned from writing the first suite:

- **When every server fails a case, suspect the case.** Sometimes it is a real
  shared gap (nobody resolves Eloquent's magic statics without a helper file),
  and sometimes the caret is in the wrong place. The failure detail includes a
  sample of what was actually returned so the two are easy to tell apart.
- **Keep framework depth in its own cases.** A case whose receiver is typed
  through `Model::first()` is testing Laravel knowledge, not member completion.
  Mixing them turns one score into two questions.

## Adding a server

```json
{
  "id": "my-server",
  "name": "My Server",
  "license": "MIT",
  "cmd": ["php", "{{tools}}/my-server.phar", "language-server"],
  "versionCmd": ["php", "{{tools}}/my-server.phar", "--version"],
  "env": { "XDG_CACHE_HOME": "{{storage}}" },
  "initializationOptions": { "storagePath": "{{storage}}" },
  "resetPaths": ["{{storage}}"],
  "readyTimeoutSec": 300
}
```

`{{root}}`, `{{bench}}`, `{{tools}}`, `{{workspace}}` and `{{storage}}` are
expanded in `cmd`, `env`, `initializationOptions` and `resetPaths`.

## Reporting numbers publicly

Publish `report.md` as-is: it carries the machine, the OS, the PHP and Node
versions, and the resolved version of every server, which is most of what makes
a benchmark reproducible. Two things to state plainly alongside it:

- the case suite was written in this repository, and a suite written by someone
  else would emphasise different things;
- memory figures include each server's language runtime;
- framework cases (tagged `laravel`, `livewire`, `blade`, `filament`) only a
  server with Laravel support can answer, so a server without it isn't wrong
  there, it doesn't try.

Both are honest to say, and saying them is cheaper than being corrected.
