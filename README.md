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
| ⚡ **Ready in under a third of a second** | On the 23,800-file Filament demo app, Tusk PHP answers its first cross-file request in 280 ms and peaks at 499 MB. Intelephense needs 2.0 s and 984 MB. [See the benchmarks](#benchmarks). |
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
- **Symfony**: services from YAML, PHP config and autowiring (`#[Autowire]`, `APP_ENV`), including those your bundles register (`form.factory`, `router`, …); routes, console commands and translations.
- **Magento 2**: generated factories and proxies, `ObjectManager::get()`, and `di.xml`: preferences answer an interface's missing methods, and references find the plugins and types it wires.
- **WordPress**: sites, plugins and themes detected on their own; `global $wpdb` and core's other globals typed; WP-CLI's API known without installing it.

**In your editor and beyond**
- **VS Code**: bundled server, runs on vscode.dev and over Remote SSH, test coverage from Pest and PHPUnit Clover reports on hover and in a Show Test Coverage command, plus Restart and Re-index.
- **Zed**: downloads the right server for you; refactorings are in the code-action menu.
- **Any LSP client** over stdio, and **AI agents** over MCP with the same index.

## Benchmarks

The same LSP requests at the same cursor positions, in the four reference apps (one real project per framework, with its full `vendor/`) and two small fixtures, one server at a time with a cold cache. Tusk PHP 0.17.0, Intelephense 1.18.5, Phpactor 2026.11.22.0, php-lsp 0.33.0 and PHPantom 1.1.0. [How it's measured](bench/README.md#the-numbers-in-the-readme).

**Time to ready, and peak memory**

| Workspace | Tusk PHP | Intelephense | Phpactor | php-lsp | PHPantom |
|---|---|---|---|---|---|
| Filament demo (23.8k files) | **280 ms · 499 MB** | 1967 ms · 984 MB | 3757 ms · 1330 MB | 314 ms · 951 MB | 902 ms · 595 MB |
| Sylius (29.6k files) | 1425 ms · 613 MB | over 5 min · 1199 MB | 49.8 s · 997 MB | 2672 ms · 1106 MB | **1144 ms · 364 MB** |
| WooCommerce (5.2k files) | 648 ms · **205 MB** | over 5 min · 1200 MB | 10.4 s · 875 MB | **508 ms** · 826 MB | 609 ms · 612 MB |
| Mage-OS (55k files) | 3281 ms · 1226 MB | over 5 min · 1260 MB | 89.0 s · 1281 MB | 5363 ms · 1574 MB | **1988 ms · 483 MB** |
| Symfony fixture (1.1k files) | **42 ms · 45 MB** | 704 ms · 356 MB | 2341 ms · 508 MB | 285 ms · 138 MB | 322 ms · 67 MB |
| Small project (6 files) | **45 ms · 28 MB** | 190 ms · 292 MB | 2141 ms · 554 MB | 299 ms · 97 MB | 105 ms · 39 MB |

**Correct answers** (completion, definition, hover, references, signature help, symbols and diagnostics)

| Workspace | Tusk PHP | Intelephense | Phpactor | php-lsp | PHPantom |
|---|---|---|---|---|---|
| Filament demo | 27/33 | 14/33 | 20/33 | 23/33 | **28/33** |
| Sylius | 41/56 | 43/53 | 36/56 | 43/56 | **45/56** |
| WooCommerce | 43/56 | 44/54 | 36/56 | 45/56 | **49/56** |
| Mage-OS | **41/54** | 36/51 | 36/54 | 39/54 | 37/54 |
| Symfony fixture | 11/11 | 11/11 | 11/11 | 11/11 | 11/11 |
| Small project | 6/6 | 6/6 | 5/6 | 6/6 | 6/6 |

Tusk PHP is the only server that resolves Magento's generated factories and proxies, which puts it first on Mage-OS, and its interactive answers (completion, hover, definition, signature help) take under 2 ms at p95 in every workspace.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for development setup and guidelines.

## License

[MIT](LICENSE)
