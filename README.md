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
| ⚡ **First answer in 42 ms** | On the 23,800-file Filament demo app, Tusk PHP answers its first cross-file request in 42 ms and peaks at 529 MB. Intelephense needs 4.2 s and 1055 MB. [See the benchmarks](#benchmarks). |
| 🧠 **Understands your framework** | `app('request')->`, `$container->get(...)`, `#[Autowire]` and interface bindings resolve to the concrete class, for completion, hover and go-to-definition. |
| 🌍 **Works where you work** | Local projects, **Remote SSH** in VS Code and Zed, **vscode.dev** (in the browser, through WebAssembly), and any editor that speaks LSP. |
| 🤖 **Talks to your AI agent** | `tusk-php mcp` gives Claude Code, Codex and Cursor the same index your editor uses: symbols, diagnostics, routes, models, test coverage and your database schema. |

## Get it

**VS Code and VSCodium**: the server is bundled with the extension ([Marketplace](https://marketplace.visualstudio.com/items?itemName=open-southeners.tusk-php), [Open VSX](https://open-vsx.org/extension/open-southeners/tusk-php)).

```bash
code --install-extension open-southeners.tusk-php
```

**macOS and Linux**: the binary for Neovim, other editors, AI agents and CI.

```bash
OS=$(uname -s | tr '[:upper:]' '[:lower:]'); ARCH=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
mkdir -p ~/.local/bin && curl -fsSL -o ~/.local/bin/tusk-php "https://github.com/Tusk-PHP/lsp/releases/latest/download/tusk-php-$OS-$ARCH" && chmod +x ~/.local/bin/tusk-php
```

**Nix**

```bash
nix profile install github:Tusk-PHP/lsp
```

**AI agents**: with the binary installed, for Claude Code ([other agents](docs/ai-agents.md)):

```bash
claude mcp add tusk-php -- tusk-php mcp --root "$(pwd)"
```

Zed (as a dev extension for now), Windows, building from source and every other option are in [Installation](docs/installation.md). Then see [Editor setup](docs/editors.md) and [Configuration](docs/configuration.md), or the [documentation](docs/README.md) for everything.

## What it does

**Navigate and understand**
- Completion that follows method chains through return types and docblocks, and adds the `use` line for you.
- Hover with signatures, docblocks, inheritance and container bindings; php.net links for built-ins.
- Go to definition, declaration, type definition and implementation; find references, type hierarchy, symbols, signature help, inlay hints and clickable `require` paths.

**Refactor**
- Rename variables, classes, methods and properties across the workspace, Blade views included.
- Move a class to another namespace, file and references with it; organize imports.
- Generate constructors, getters and setters, implement missing methods, extract or inline a variable.

**Catch mistakes**
- [Built-in checks](docs/checks.md) as you type: unknown classes and members, undefined and unused variables, wrong arguments, code PHP won't compile, dead code and more.
- PHPStan and Laravel Pint on save, when your project has them. Every check can be re-graded, turned off or ignored on one line ([Diagnostics](docs/diagnostics.md)).
- `tusk-php check` reports the same findings in the terminal and CI, with a baseline so CI fails only on new ones ([Command line](docs/command-line.md)).

**Modern PHP**
- PHP 7.4 to 8.6, following your project's version and extensions from `composer.json`.
- PHPStan-style generics, array shapes, conditional return types and assertions ([PHP support](docs/php-support.md)).

**Frameworks**
- **Laravel**: container bindings, `config()`, `env()`, routes, views, translations, Gate abilities and middleware; Eloquent chains, relations, casts and scopes; Blade views, components and Livewire.
- **Symfony**: services from YAML, PHP config and autowiring (`#[Autowire]`, `APP_ENV`), including those your bundles register (`form.factory`, `router`, …) and the ids Sylius' ResourceBundle generates (`sylius.repository.promotion`, …); container parameters and `.env` keys; routes and translations, your bundles' included; Twig template names, form type options and Messenger handlers, with dispatched messages no handler takes reported; console commands.
- **Magento 2**: generated factories and proxies, `ObjectManager::get()`, and `di.xml`: preferences answer an interface's missing methods, and references find the plugins and types it wires; `$block` in a template is the block class layout XML renders it with.
- **WordPress**: sites, plugins and themes detected on their own; `global $wpdb` and core's other globals typed; a template's variables typed from the `wc_get_template()`, `load_template()` and `get_template_part()` calls that render it; WP-CLI's API known without installing it.
- **Drupal**: sites, and modules, themes and profiles opened on their own, detected; deeper support follows in the next releases.

**In your editor and beyond**
- **VS Code**: bundled server, runs on vscode.dev and over Remote SSH, test coverage from Pest and PHPUnit Clover reports on hover and in a Show Test Coverage command, plus Restart and Re-index.
- **Zed**: downloads the right server for you; refactorings are in the code-action menu.
- **Any LSP client** over stdio, and **AI agents** over MCP with the same index.

## Benchmarks

The same LSP requests at the same cursor positions, in the four reference apps (one real project per framework, with its full `vendor/`) and two small fixtures, one server at a time with a cold cache, on a GitHub Actions runner (4 vCPU). Tusk PHP 0.20.0, Intelephense 1.18.5 (licensed), Phpactor 2026.11.22.0, php-lsp 0.34.0 and PHPantom 1.1.0. [How it's measured](bench/README.md#the-numbers-in-the-readme).

**Time to ready, and peak memory**

| Workspace | Tusk PHP | Intelephense | Phpactor | php-lsp | PHPantom |
|---|---|---|---|---|---|
| Filament demo (23.8k files) | **42 ms · 529 MB** | 4222 ms · 1055 MB | 3985 ms · 1301 MB | 479 ms · 952 MB | 637 ms · 597 MB |
| Sylius (29.6k files) | 2407 ms · 652 MB | over 5 min · 1207 MB | 60.0 s · 1125 MB | 2715 ms · 1125 MB | **895 ms · 427 MB** |
| WooCommerce (5.2k files) | 824 ms · **235 MB** | over 5 min · 1140 MB | 9.7 s · 874 MB | 958 ms · 743 MB | **552 ms** · 488 MB |
| Mage-OS (55k files) | 3723 ms · 1381 MB | over 5 min · 1963 MB | 53.8 s · 1090 MB | 5656 ms · 1609 MB | **1051 ms · 405 MB** |
| Symfony fixture (1.1k files) | **24 ms · 59 MB** | 2358 ms · 223 MB | 3373 ms · 564 MB | 470 ms · 211 MB | 286 ms · 73 MB |
| Small project (6 files) | **25 ms · 28 MB** | 924 ms · 206 MB | 3471 ms · 609 MB | 365 ms · 131 MB | 38 ms · 49 MB |

**Correct answers** (completion, definition, hover, references, signature help, symbols and diagnostics)

| Workspace | Tusk PHP | Intelephense | Phpactor | php-lsp | PHPantom |
|---|---|---|---|---|---|
| Filament demo | 29/33 | 19/33 | 22/33 | 28/33 | **30/33** |
| Sylius | **49/56** | 46/56 | 39/56 | 43/56 | 45/56 |
| WooCommerce | **52/56** | 46/56 | 40/56 | 20/56¹ | 49/56 |
| Mage-OS | **50/54** | 39/54 | 40/54 | 39/54 | 37/54 |
| Symfony fixture | 11/11 | 11/11 | 11/11 | 11/11 | 11/11 |
| Small project | 6/6 | 6/6 | 5/6 | 6/6 | 6/6 |

¹ php-lsp stopped answering on WooCommerce: 34 of its 56 requests got no reply before the timeout.

On the four reference apps Tusk PHP answers 180 of 199 correctly, PHPantom 161, Intelephense 150, Phpactor 141 and php-lsp 130. PHPantom indexes Sylius and Mage-OS fastest and with the least memory; Intelephense's index didn't finish within five minutes on the three larger apps. Tusk PHP's completion, hover, definition and signature help answer in under 5 ms at p95 in every workspace, and under 1 ms outside the Filament demo's completion.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for development setup and guidelines.

## License

[MIT](LICENSE)
