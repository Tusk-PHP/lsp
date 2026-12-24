# AI agents (MCP)

Back to the [README](../README.md).

`tusk-php mcp` exposes the project's indexed intelligence — symbols, native diagnostics, container bindings, live database schema, and framework routes/models — to AI coding agents over the [Model Context Protocol](https://modelcontextprotocol.io). It is a subcommand of the same `tusk-php` binary the editor already uses; there is no separate binary or extra download.

There's nothing to launch manually. The agent spawns `tusk-php mcp` itself over **stdio** using the command and arguments in your config, and shuts it down when it disconnects. It indexes the project at `--root` (defaults to the current working directory). Like the language server, it keeps the index of the project's Composer dependencies on disk between runs, so a restart reads back the `vendor` files that haven't changed instead of parsing them again; `--cache-dir <dir>` keeps it somewhere else and `--cache-dir=` keeps none ([details](command-line.md#the-language-server)).

## Claude Code

Install the binary first ([Homebrew](installation.md#macos-and-linux) on macOS and Linux, [winget](installation.md#windows) on Windows), then the [Tusk PHP plugin](https://github.com/Tusk-PHP/claude-plugin), which adds the MCP server, Tusk as Claude Code's PHP language server, and a skill that tells Claude when to use the tools:

```
/plugin marketplace add Tusk-PHP/claude-plugin
/plugin install tusk-php@tusk
```

The plugin runs `tusk-php` from your `PATH` and indexes the project Claude Code was opened in. If Anthropic's `php-lsp` plugin is enabled too, disable it (`/plugin disable php-lsp`): both handle `.php` files, and Claude Code uses only the first one registered.

Or, without the plugin, register only the MCP server for the current project (writes a project-scoped `.mcp.json`):

```bash
claude mcp add tusk-php --scope project -- tusk-php mcp --root "$(pwd)"
```

Or add it by hand to `.mcp.json` in the project root:

```json
{
  "mcpServers": {
    "tusk-php": {
      "command": "tusk-php",
      "args": ["mcp", "--root", "."]
    }
  }
}
```

Run `/mcp` inside Claude Code to confirm the `tusk-php` server is connected and its tools are listed.

## Codex

Add the server to `~/.codex/config.toml`:

```toml
[mcp_servers.tusk-php]
command = "tusk-php"
args = ["mcp", "--root", "/absolute/path/to/your/php-project"]
```

## Other Agents (Cursor, Windsurf, generic MCP clients)

Any client that launches stdio MCP servers uses the same shape — a command plus arguments:

```json
{
  "mcpServers": {
    "tusk-php": {
      "command": "tusk-php",
      "args": ["mcp", "--root", "/absolute/path/to/your/php-project"]
    }
  }
}
```

If the binary is not on your `PATH`, use its absolute path as `command`.

## What the agent gets

Framework-specific tools appear only when that framework is detected:

| Tool | Purpose |
|------|---------|
| `php_project_summary` | Project metadata: framework, indexed file count, live-schema availability |
| `php_find_symbol` | Find symbols by exact name, name prefix, or FQN prefix |
| `php_explain_symbol` | Explain a symbol by FQN — members, inheritance, interfaces |
| `php_find_references` | Find references to a symbol by FQN |
| `php_diagnostics` | Native in-process diagnostics for one file or the whole project (excludes PHPStan/Pint) |
| `php_coverage` | Test coverage from your last Clover report: a file's uncovered lines and untested methods, or project totals and the least covered files. Doesn't run tests. |
| `php_container_bindings` | Resolved DI bindings (interface→concrete, singletons, tags); optionally a class's constructor injection |
| `db_list_tables`, `db_describe_table`, `db_find_column` | Query the live database schema snapshot |
| `laravel_routes`, `laravel_route_to_controller`, `laravel_model_schema` | Laravel route and Eloquent model intelligence |
| `symfony_routes`, `symfony_route_to_controller` | Symfony route intelligence |
| `tusk_reindex` | Rebuild the workspace snapshot on demand |

`laravel_model_schema` lists the members your project declares for a model, its base classes and traits included: columns, casts, accessors, relations, scopes and methods. Those inherited from Laravel and other packages, several hundred for most models, are only counted in `inheritedMemberCount`; pass `includeInherited: true` to list them too.

Every `range` in a tool result (references, diagnostics, routes, symbols) is zero-based, and its `character` counts bytes (UTF-8) from the start of the line, not characters, so a column after `é` or an emoji is larger than the number of characters before it.

Answers follow the files on disk without a restart or `tusk_reindex`. Before each tool call and resource read, the server compares the size and modification time of the project's PHP files (outside `excludePaths`), `composer.json`, `composer.lock`, `vendor/composer/installed.json` (in the `vendor-dir` `composer.json` names, if any) and `.tusk-php.json` with what it last indexed. Changed, new and deleted PHP files are re-indexed, a changed PHP version or extension list in `composer.json` or `.tusk-php.json` swaps the builtins, and after `composer install`, `update`, `require` or `remove` the whole snapshot is rebuilt. A `.tusk-php.json` that can't be read fails the call with the reason. A PHP file that can't be read (for example one without read permission) doesn't: the call answers from everything else, the server logs the file, and tries it again on the next call.

The server also exposes the same data as readable JSON resources: `project-summary`, `php-symbols`, and `db-schema-compact`, plus `laravel-routes` / `laravel-models` or `symfony-routes` depending on the detected framework.

## Limiting what the agent reads

`php_find_references` and `php_diagnostics` read your source files. Two settings in `.tusk-php.json` decide which files they may read. Both take paths relative to the project root:

```json
{
  "ai": {
    "denyPaths": [".env", "vendor", "storage"],
    "allowedRoots": ["app", "src"]
  }
}
```

- `ai.denyPaths` lists files and directories the tools never read. The default is `[".env", "vendor", "storage"]`, and setting it replaces the default. `vendor` also covers the folder `config.vendor-dir` in `composer.json` names.
- `ai.allowedRoots`, when set, limits the tools to files under these directories. It is empty by default, which allows the whole project except `denyPaths`.

A reference to a symbol declared in a denied file, or a diagnostics request for one, gets an error saying the path is outside the allowed roots or inside a denied path.
