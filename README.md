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
| ⚡ **First answer in 95 ms** | On the 23,800-file Filament demo app, Tusk PHP answers its first cross-file request in 95 ms and peaks at 272 MB. Intelephense needs 4.1 s and 1220 MB. [See the benchmarks](#benchmarks). |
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
- **Pest**: `$this` in a test is your project's test case and traits, as bound in the test or in `tests/Pest.php`, with the properties `beforeEach()` sets.
- **Magento 2**: generated factories and proxies, `ObjectManager::get()`, and `di.xml`: preferences answer an interface's missing methods, and references find the plugins and types it wires; `$block` in a template is the block class layout XML renders it with.
- **WordPress**: sites, plugins and themes detected on their own; `global $wpdb` and core's other globals typed; a template's variables typed from the `wc_get_template()`, `load_template()` and `get_template_part()` calls that render it; hook names completed in `add_action()`, `apply_filters()` and the like, linked to the call that fires them and its documentation, with callback parameters typed from what the hook passes; templates completed in `get_template_part()` and `locate_template()`, and linked to the file WordPress would load; script and style handles completed in `wp_enqueue_script()`, lists of dependencies and the like, and linked to where they're registered; WP-CLI's API known without installing it.
- **Drupal**: sites, and modules, themes and profiles opened on their own, detected; `.module`, `.install`, `.theme` and `.inc` files read as PHP, and `dt()` and Drush's other functions known when it's installed; services from every module's `*.services.yml`, with `\Drupal::service()` and `$container->get()` typed; hooks linked to their `hook_<name>()` documentation and implementations, from `#[Hook]` methods, `mymodule_<hook>()` functions and `invokeAll()` or `alter()` calls; plugin ids completed and linked to their class, in `createInstance()`, `getDefinition()` and `hasDefinition()` calls and in a render array's `'#type'`; entities typed from their entity type id, so `getStorage('node')->load()` gives a `Node`, with the ids completed and linked to their class; route names completed and linked to where they're declared (`*.routing.yml`, `#[Route]`, an entity type's links), in `Url::fromRoute()`, `setRedirect()` and the like, `getRouteName()` comparisons and `*.links.*.yml`; a routing file's controllers, forms and access checks linked to their class and method.
- **Shopware 6**: shops and plugins detected, with every Symfony feature and plugins' service configuration read; DAL repositories (`product.repository`, …) typed by their entity, however they're injected; DAL fields and associations completed in a `Criteria`, dotted paths included, and linked to their definition; plugin and core config keys in `SystemConfigService` completed and linked to their `config.xml` field.

**In your editor and beyond**
- **VS Code**: bundled server, runs on vscode.dev and over Remote SSH, test coverage from Pest and PHPUnit Clover reports on hover and in a Show Test Coverage command, plus Restart and Re-index.
- **Zed**: downloads the right server for you; refactorings are in the code-action menu.
- **Any LSP client** over stdio, and **AI agents** over MCP with the same index.

## Benchmarks

The same LSP requests at the same cursor positions, in the six reference apps (one real project per framework, with its full `vendor/`) and two small fixtures, one server at a time with a cold cache, on a GitHub Actions runner (4 vCPU). Tusk PHP 1.0.0, Intelephense 1.18.5 (licensed), Phpactor 2026.11.22.0, php-lsp 0.34.0 and PHPantom 1.1.0. [How it's measured](bench/README.md#the-numbers-in-the-readme).

**Time to ready, and peak memory**

| Workspace | Tusk PHP | Intelephense | Phpactor | php-lsp | PHPantom |
|---|---|---|---|---|---|
| Filament demo (23.8k files) | **95 ms · 272 MB** | 4130 ms · 1220 MB | 3559 ms · 1504 MB | 454 ms · 1013 MB | 615 ms · 608 MB |
| Sylius (29.6k files) | 1398 ms · **316 MB** | over 5 min · 1164 MB | 14.2 s · 938 MB | 2884 ms · 1116 MB | **438 ms** · 424 MB |
| WooCommerce (5.2k files) | 574 ms · **265 MB** | over 5 min · 1291 MB | 1167 ms · 736 MB | 529 ms · 706 MB | **465 ms** · 491 MB |
| Mage-OS (55k files) | 5133 ms · 567 MB | over 5 min · 1955 MB | 44.3 s · 1265 MB | 9791 ms · 1568 MB | **1485 ms · 403 MB** |
| Drupal CMS (21.5k files) | 3015 ms · **319 MB** | over 5 min · 985 MB | 8064 ms · 883 MB | 3557 ms · 972 MB | **1801 ms** · 523 MB |
| Shopware (20.8k files) | **333 ms** · 300 MB | over 5 min · 1057 MB | 4338 ms · 822 MB | over 5 min · 814 MB | 662 ms · **171 MB** |
| Symfony fixture (1.1k files) | **46 ms · 49 MB** | 1969 ms · 227 MB | 3559 ms · 598 MB | 469 ms · 214 MB | 329 ms · 66 MB |
| Small project (6 files) | **32 ms · 29 MB** | 692 ms · 210 MB | 3967 ms · 589 MB | 269 ms · 124 MB | 39 ms · 49 MB |

**Correct answers** (completion, definition, hover, references, signature help, symbols and diagnostics)

| Workspace | Tusk PHP | Intelephense | Phpactor | php-lsp | PHPantom |
|---|---|---|---|---|---|
| Filament demo | **36/36** | 21/36 | 23/36 | 31/36 | 33/36 |
| Sylius | **56/56** | 46/56 | 41/56 | 44/56 | 46/56 |
| WooCommerce | **56/56** | 46/56 | 15/56 | 0/56¹ | 49/56 |
| Mage-OS | **54/54** | 39/54 | 34/54 | 39/54 | 37/54 |
| Drupal CMS | **21/21** | 10/21 | 7/21 | 11/21 | 19/21 |
| Shopware | **15/15** | 10/15 | 10/15 | 8/15 | 11/15 |
| Symfony fixture | 11/11 | 11/11 | 11/11 | 11/11 | 11/11 |
| Small project | 6/6 | 6/6 | 5/6 | 6/6 | 6/6 |

¹ php-lsp stopped running on WooCommerce right after it was ready, so none of its 56 requests got an answer.

On the six reference apps Tusk PHP answers all 238 correctly, PHPantom 195, Intelephense 172, php-lsp 133 and Phpactor 130. Tusk PHP has the lowest peak memory in six of the eight workspaces. PHPantom is ready first on Sylius, WooCommerce, Mage-OS and Drupal CMS, and uses the least memory on Mage-OS and Shopware. Intelephense's index didn't finish within five minutes on five of the six apps. Tusk PHP's completion, hover, definition and signature help answer in 2.1 ms or less at p95 in every workspace, and in 0.8 ms or less apart from completion.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for development setup and guidelines.

## License

[MIT](LICENSE)

Hover cards quote the descriptions of PHP's builtin functions and methods from the [PHP Manual](https://www.php.net/manual/), copyright the PHP Documentation Group, under [CC BY 3.0](https://creativecommons.org/licenses/by/3.0/).
