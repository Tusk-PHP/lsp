# Editor setup

How to install and configure Tusk PHP in each editor. Back to the [README](../README.md).

## VS Code / VS Codium

Install the extension from the registry used by your editor:

- [VS Code Marketplace](https://marketplace.visualstudio.com/items?itemName=open-southeners.tusk-php) for Visual Studio Code.
- [Open VSX Registry](https://open-vsx.org/extension/open-southeners/tusk-php) for VS Codium and other Open VSX-based editors.

VS Code can also install it from the command palette or CLI:

```
ext install open-southeners.tusk-php
```

The extension bundles the language server binary — no additional setup required.

## Zed

> [!NOTE]
> The Zed extension isn't in Zed's extension registry yet. Until it is, install it as a
> [dev extension](https://zed.dev/docs/extensions/developing-extensions) from
> [Tusk-PHP/zed](https://github.com/Tusk-PHP/zed). It downloads the correct binary for your
> platform automatically.

Keep Zed's built-in **PHP** extension installed. It provides syntax highlighting, PHPDoc highlighting, and other language assets. Install **Tusk PHP** alongside it, then set Tusk PHP as the only PHP language server to avoid collisions with the other servers that extension bundles:

```json
{
  "languages": {
    "PHP": {
      "language_servers": ["tusk-php"]
    }
  }
}
```

Use Zed's `lsp: restart language servers` action after changing settings or reinstalling the dev extension.

Zed-specific Tusk PHP settings can be passed through `lsp.tusk-php`:

```json
{
  "lsp": {
    "tusk-php": {
      "binary": {
        "path": "/absolute/path/to/tusk-php",
        "arguments": ["--transport", "stdio"]
      },
      "initialization_options": {
        "phpVersion": "8.6",
        "framework": "auto",
        "diagnosticsEnabled": true,
        "phpstanEnabled": true,
        "phpstanPath": "",
        "phpstanLevel": "",
        "phpstanConfig": "",
        "pintEnabled": true,
        "pintPath": "",
        "pintConfig": "",
        "maxIndexFiles": 0,
        "excludePaths": ["vendor", "node_modules", ".git", "storage", "var/cache"]
      }
    }
  }
}
```

For local language-server development, build the binary with `make build` and
set `lsp.tusk-php.binary.path` to the absolute path of `build/tusk-php`; Zed
will use that binary instead of downloading the release artifact. See
[CONTRIBUTING.md](../CONTRIBUTING.md#testing-with-zed) for the full local Zed
testing workflow.

The Zed extension doesn't add its own commands. Copy namespace, move to namespace and
copy reference are offered as code actions by the language server, in Zed's code-action
menu (`editor: toggle code actions`). `Restart Server` maps to Zed's built-in
`lsp: restart language servers` action.

## Neovim

[Install the binary](installation.md), then add to your config:

```lua
require('lspconfig.configs').php_lsp = {
  default_config = {
    cmd = { 'tusk-php', '--transport', 'stdio' },
    filetypes = { 'php', 'twig' },
    root_dir = require('lspconfig.util').root_pattern('composer.json', '.git'),
  }
}
require('lspconfig').php_lsp.setup({})
```

## Other Editors

Any LSP client works. The server uses **stdio** with JSON-RPC 2.0:

```bash
tusk-php --transport stdio
```

In a Symfony project, start it for Twig templates (`.twig`, language id `twig`) too: they get
completion, hover and go to definition for the variables your PHP passes them.

## Several folders in one window

Open several folders in one window (a VS Code multi-root workspace, or any client that sends `workspaceFolders`) and each is a project of its own, with its own Composer autoloading, PHP version, framework and `.tusk-php.json`. Settings from the editor apply to all of them. Folders you add or remove while the editor runs are indexed or dropped without a restart.

- A file is answered from the folder it is in. When one folder is inside another, such as a package of a monorepo, the innermost answers.
- Workspace symbol search and the coverage view cover every folder.
- **Go to definition, find references, code lens counts and renames, of a file too, stay inside that folder.** With a monorepo and one of its packages both open, renaming a class from a file of the package changes the package only and misses the uses elsewhere in the monorepo. To rename across the monorepo, rename from a file outside the package, or open only the monorepo's root.
- Folders are indexed one after the other, starting with one that has a file open where possible. Each keeps its own index, so memory grows with every folder: count on about 80 MB for a second Laravel app.

`tusk-php mcp` and `tusk-php check` still work on one project at a time.

## Installing the binary

Neovim and other editors need the `tusk-php` binary on your `PATH`; see
[Installation](installation.md).
