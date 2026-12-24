<p align="center">
  <img src="art/tusk-php-icon.png" alt="Tusk PHP logo" width="160">
</p>

<h1 align="center">Tusk PHP</h1>

<p align="center">
  <strong>A fast, framework-aware PHP language server.</strong><br>
  One small Go binary, focused on plain PHP and framework-specific intelligence.
</p>

<p align="center">
  <a href="https://github.com/Tusk-PHP/lsp/actions/workflows/test.yml"><img alt="CI" src="https://github.com/Tusk-PHP/lsp/actions/workflows/test.yml/badge.svg"></a>
  <a href="https://codecov.io/gh/Tusk-PHP/lsp"><img alt="codecov" src="https://codecov.io/gh/Tusk-PHP/lsp/graph/badge.svg?token=BgBvrfITKq"></a>
  <a href="https://github.com/Tusk-PHP/lsp/releases/latest"><img alt="GitHub Release" src="https://img.shields.io/github/v/release/Tusk-PHP/lsp"></a>
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/badge/License-MIT-blue.svg"></a>
  <img alt="PHP 7.4-8.6" src="https://img.shields.io/badge/PHP-7.4--8.6-777BB4?logo=php&logoColor=white">
</p>

<p align="center">
  <a href="https://marketplace.visualstudio.com/items?itemName=open-southeners.tusk-php"><img alt="VS Code Marketplace" src="https://img.shields.io/badge/marketplace-0277D4?label=vscode"></a>
  <a href="https://open-vsx.org/extension/open-southeners/tusk-php"><img alt="Open VSX" src="https://img.shields.io/open-vsx/v/open-southeners/tusk-php?label=Open%20VSX&logo=vscodium&logoColor=white&color=2F80ED"></a>
  <a href="https://github.com/Tusk-PHP/zed"><img alt="Zed: coming soon" src="https://img.shields.io/badge/Zed-coming%20soon-lightgrey?logo=zedindustries&logoColor=white"></a>
</p>

---

## Why Tusk PHP

|   |   |
|---|---|
| ⚡ **First answer in 116 ms** | On the 23,800-file Filament demo app, Tusk PHP answers its first cross-file request in 116 ms and peaks at 279 MB. Intelephense needs 5.7 s and 1118 MB. [See the benchmarks](#benchmarks). |
| 🧠 **Understands your framework** | `app('request')->`, `$container->get(...)`, `#[Autowire]` and interface bindings resolve to the concrete class, also through your own `resolve($class)` helpers that call the container, for completion, hover and go-to-definition. |
| 🌍 **Works where you work** | Local projects, **Remote SSH** in VS Code and Zed, **vscode.dev** (in the browser, through WebAssembly), and any editor that speaks LSP. |
| 🤖 **Talks to your AI agent** | `tusk-php mcp` gives Claude Code, Codex and Cursor the same index your editor uses: symbols, diagnostics, routes, models, test coverage and your database schema. Claude Code gets it all from one [plugin](https://github.com/Tusk-PHP/claude-plugin). |

## Get it

**VS Code and VSCodium**: the server is bundled with the extension ([Marketplace](https://marketplace.visualstudio.com/items?itemName=open-southeners.tusk-php), [Open VSX](https://open-vsx.org/extension/open-southeners/tusk-php)).

```bash
code --install-extension open-southeners.tusk-php
```

**macOS and Linux**: the binary for Neovim, other editors, AI agents and CI, with [Homebrew](https://brew.sh).

```bash
brew install tusk-php/tap/tusk-php
```

**Windows**: the same binary with winget.

```powershell
winget install OpenSoutheners.TuskPHP
```

**Nix**

```bash
nix profile install github:Tusk-PHP/lsp
```

**Claude Code**: with the binary installed, the [Tusk PHP plugin](https://github.com/Tusk-PHP/claude-plugin) adds the MCP server, Tusk as Claude's PHP language server, and a skill for its tools ([other agents](docs/ai-agents.md)):

```
/plugin marketplace add Tusk-PHP/claude-plugin
/plugin install tusk-php@tusk
```

Zed (as a dev extension for now), installing without a package manager, building from source and every other option are in [Installation](docs/installation.md). Then see [Editor setup](docs/editors.md) and [Configuration](docs/configuration.md), or the [documentation](docs/README.md) for everything.

## What it does

**Navigate and understand**
- Completion that follows method chains through return types and docblocks, and adds the `use` line for you.
- Hover with signatures, docblocks, inheritance and container bindings; the PHP manual's description of built-ins, with a php.net link.
- Go to definition, declaration, type definition and implementation; find references, type and call hierarchy, symbols, signature help, inlay hints, reference and implementation counts above declarations, and clickable `require` paths.

**Refactor**
- Rename variables, classes, methods and properties across the workspace, Blade views included, with the `wire:` attributes and tags of a Livewire component.
- Linked editing: edit a local variable or parameter and its other occurrences in the function, closure or arrow function change as you type.
- Move a class to another namespace, file and references with it; organize imports.
- Generate constructors, getters and setters, implement missing methods, extract or inline a variable.

**Catch mistakes**
- [Built-in checks](docs/checks.md) as you type: unknown classes and members, undefined and unused variables, wrong arguments, code PHP won't compile, dead code and more.
- PHPStan and Laravel Pint on save, when your project has them; Format Document runs Pint under your `pint.json` ([Formatting with Pint](docs/configuration.md#formatting-with-pint)). Every check can be re-graded, turned off or ignored on one line ([Diagnostics](docs/diagnostics.md)).
- `tusk-php check` reports the same findings in the terminal and CI, with a baseline so CI fails only on new ones ([Command line](docs/command-line.md)).

**Modern PHP**
- PHP 7.4 to 8.6, following your project's version and extensions from `composer.json`.
- PHPStan-style generics, array shapes, conditional return types and assertions ([PHP support](docs/php-support.md)).

**Frameworks**
- **Laravel**: container bindings, `config()`, `env()`, routes, views, translations, Gate abilities and middleware; Eloquent chains, relations, casts and scopes; Blade views, components and Livewire.
- **Filament**: closure parameters Filament injects (`$record`, `$get`, `$set`, …) typed, and form field names in `$get()` and `$set()` completed and linked.
- **Symfony**: services from YAML, XML, PHP config and autowiring (`#[Autowire]`, `APP_ENV`), including those your bundles register (`form.factory`, `router`, …) and the ids Sylius' ResourceBundle generates (`sylius.repository.promotion`, …); container parameters and `.env` keys, in PHP and in `%…%` references in YAML config; routes and translations, your bundles' included; Twig template names, and inside `.twig` templates the variables your controllers and emails pass them, with their getters and properties (in editors that open `.twig` files with Tusk PHP); form type options and Messenger handlers, with dispatched messages no handler takes reported; console commands.
- **Magento 2**: generated factories and proxies, `ObjectManager::get()`, and `di.xml`: preferences answer an interface's missing methods, and references find the plugins and types it wires; `$block` in a template is the block class layout XML renders it with.
- **WordPress**: sites, plugins and themes detected on their own; `global $wpdb` and core's other globals typed; a template's variables typed from the `wc_get_template()`, `load_template()` and `get_template_part()` calls that render it; WP-CLI's API known without installing it.
- **Drupal**: sites, and modules, themes and profiles opened on their own, detected; `.module`, `.install`, `.theme` and `.inc` files read as PHP, and `dt()` and Drush's other functions known when it's installed; services from every module's `*.services.yml`, with `\Drupal::service()` and `$container->get()` typed; hooks linked to their `hook_<name>()` documentation and implementations, from `#[Hook]` methods, `mymodule_<hook>()` functions and `invokeAll()` or `alter()` calls; plugin ids completed and linked to their class, in `createInstance()`, `getDefinition()` and `hasDefinition()` calls and in a render array's `'#type'`; entities typed from their entity type id, so `getStorage('node')->load()` gives a `Node`, with the ids completed and linked to their class; route names completed and linked to where they're declared (`*.routing.yml`, `#[Route]`, an entity type's links), in `Url::fromRoute()`, `setRedirect()` and the like, `getRouteName()` comparisons and `*.links.*.yml`; a routing file's controllers, forms and access checks linked to their class and method.
- **Shopware 6**: shops and plugins detected, with every Symfony feature and plugins' service configuration read; DAL repositories (`product.repository`, …) typed by their entity, however they're injected; DAL fields and associations completed in a `Criteria`, dotted paths included, and linked to their definition; plugin and core config keys in `SystemConfigService` completed and linked to their `config.xml` field.

**In your editor and beyond**
- **VS Code**: bundled server, runs on vscode.dev and over Remote SSH, test coverage from Pest and PHPUnit Clover reports on hover and in a Show Test Coverage command, plus Restart and Re-index.
- **Zed**: downloads the right server for you; refactorings are in the code-action menu.
- **Any LSP client** over stdio, and **AI agents** over MCP with the same index.

## Benchmarks

The same LSP requests at the same cursor positions, in the six reference apps (one real project per framework, with its full `vendor/`) and two small fixtures, one server at a time with a cold cache, on a GitHub Actions runner (4 vCPU). Tusk PHP 0.23.0, Intelephense 1.18.5 (licensed), Phpactor 2026.11.22.0, php-lsp 0.34.0 and PHPantom 1.1.0. [How it's measured](bench/README.md#the-numbers-in-the-readme).

**Time to ready, and peak memory**

| Workspace | Tusk PHP | Intelephense | Phpactor | php-lsp | PHPantom |
|---|---|---|---|---|---|
| Filament demo (23.8k files) | **116 ms · 279 MB** | 5749 ms · 1118 MB | 4188 ms · 1515 MB | 598 ms · 993 MB | 657 ms · 605 MB |
| Sylius (29.6k files) | 1712 ms · **326 MB** | over 5 min · 1221 MB | 33.6 s · 1052 MB | 976 ms · 1126 MB | **662 ms** · 431 MB |
| WooCommerce (5.2k files) | 594 ms · **239 MB** | over 5 min · 1465 MB | 5049 ms · 773 MB | 1651 ms · 662 MB | **314 ms** · 489 MB |
| Mage-OS (55k files) | 4011 ms · 548 MB | over 5 min · 1936 MB | 28.9 s · 1044 MB | 6424 ms · 1629 MB | **991 ms · 409 MB** |
| Drupal CMS (21.5k files) | 3214 ms · **293 MB** | over 5 min · 1004 MB | 9031 ms · 866 MB | 2540 ms · 956 MB | **1720 ms** · 526 MB |
| Shopware (20.8k files) | **309 ms** · 306 MB | over 5 min · 1041 MB | 2989 ms · 866 MB | over 5 min · 829 MB | 557 ms · **168 MB** |
| Symfony fixture (1.1k files) | **21 ms · 46 MB** | 1900 ms · 224 MB | 2134 ms · 598 MB | 304 ms · 224 MB | 301 ms · 71 MB |
| Small project (6 files) | **27 ms · 27 MB** | 702 ms · 206 MB | 3602 ms · 628 MB | 436 ms · 121 MB | 37 ms · 49 MB |

**Correct answers** (completion, definition, hover, references, signature help, symbols and diagnostics)

| Workspace | Tusk PHP | Intelephense | Phpactor | php-lsp | PHPantom |
|---|---|---|---|---|---|
| Filament demo | **33/36** | 21/36 | 23/36 | 31/36 | **33/36** |
| Sylius | **53/56** | 46/56 | 41/56 | 43/56 | 45/56 |
| WooCommerce | **55/56** | 46/56 | 26/56 | 0/56¹ | 49/56 |
| Mage-OS | **51/54** | 39/54 | 34/54 | 39/54 | 37/54 |
| Drupal CMS | 16/21 | 10/21 | 7/21 | 11/21 | **17/21** |
| Shopware | **14/15** | 10/15 | 10/15 | 8/15 | 11/15 |
| Symfony fixture | 11/11 | 11/11 | 11/11 | 11/11 | 11/11 |
| Small project | 6/6 | 6/6 | 5/6 | 6/6 | 6/6 |

¹ php-lsp crashed on WooCommerce (a stack overflow in one of its threads) right after it was ready, so none of its 56 requests got an answer.

On the six reference apps Tusk PHP answers 222 of 238 correctly, PHPantom 192, Intelephense 172, Phpactor 141 and php-lsp 132. Tusk PHP has the lowest peak memory in six of the eight workspaces. PHPantom is ready first on Sylius, WooCommerce, Mage-OS and Drupal CMS, ties Tusk PHP on the Filament demo, and answers one more case on Drupal CMS, where Tusk PHP still misses Drupal's routes, plugins and entities. Intelephense's index didn't finish within five minutes on five of the six apps. Tusk PHP's completion, hover, definition and signature help answer in 3.2 ms or less at p95 in every workspace, and in 0.7 ms or less apart from completion.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for development setup and guidelines.

## License

[MIT](LICENSE)

Hover cards quote the descriptions of PHP's builtin functions and methods from the [PHP Manual](https://www.php.net/manual/), copyright the PHP Documentation Group, under [CC BY 3.0](https://creativecommons.org/licenses/by/3.0/).
