# Tusk PHP documentation

Tusk PHP is a PHP language server: one small Go binary that gives your editor
completion, navigation, refactoring and checks for plain PHP, with framework
knowledge for Laravel, Symfony and Magento 2 on top. The same binary serves AI
agents over MCP and checks a project from the command line.

- **[Installation](installation.md)**: the editor extensions, and the binary for macOS, Linux, Windows and Nix.
- **[Editor setup](editors.md)**: VS Code, Zed, Neovim and any other LSP client.
- **[Configuration](configuration.md)**: every setting, in your editor or in `.tusk-php.json`.
- **[Checks](checks.md)**: every built-in check, with an example of what it reports.
- **[Diagnostics](diagnostics.md)**: PHPStan and Pint, severities, and ignoring a finding.
- **[PHP support](php-support.md)**: the PHP versions and PHPDoc types it understands.
- **[Command line](command-line.md)**: `tusk-php check` for the terminal and CI.
- **[AI agents](ai-agents.md)**: the MCP server for Claude Code (with its plugin), Codex, Cursor and others.
- **[Compatibility](compatibility.md)**: what stays the same from 1.0.0 on, and what may change in a minor release.

How the numbers in the README are measured is in [Benchmarks](../bench/README.md).
