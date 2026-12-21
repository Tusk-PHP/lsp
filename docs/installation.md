# Installation

Back to the [README](../README.md).

The editor extensions bring the server with them. Install the `tusk-php` binary
yourself only for Neovim and other editors, for AI agents, or for `tusk-php check`
in CI.

## VS Code and VSCodium

Install the extension from the [VS Code Marketplace](https://marketplace.visualstudio.com/items?itemName=open-southeners.tusk-php)
or, for VSCodium and other Open VSX editors, from [Open VSX](https://open-vsx.org/extension/open-southeners/tusk-php):

```bash
code --install-extension open-southeners.tusk-php
```

The server is bundled. It also runs in the browser on vscode.dev and over Remote SSH.

## Zed

The Zed extension isn't in Zed's extension registry yet. Until it is, install
[Tusk-PHP/zed](https://github.com/Tusk-PHP/zed) as a
[dev extension](https://zed.dev/docs/extensions/developing-extensions); it downloads
the right binary for your platform. Settings are in [Editor setup](editors.md#zed).

## macOS and Linux

With [Homebrew](https://brew.sh):

```bash
brew install tusk-php/tap/tusk-php
```

`brew upgrade tusk-php` updates it. Without Homebrew, put the latest release into
`~/.local/bin` (make sure it's on your `PATH`):

```bash
OS=$(uname -s | tr '[:upper:]' '[:lower:]'); ARCH=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
mkdir -p ~/.local/bin
curl -fsSL -o ~/.local/bin/tusk-php "https://github.com/Tusk-PHP/lsp/releases/latest/download/tusk-php-$OS-$ARCH"
chmod +x ~/.local/bin/tusk-php
```

## Windows

With [winget](https://learn.microsoft.com/windows/package-manager/winget/):

```powershell
winget install OpenSoutheners.TuskPHP
```

`winget upgrade OpenSoutheners.TuskPHP` updates it. Without winget, put the latest
release into your user's programs folder and add it to your `PATH`, in PowerShell:

```powershell
$dir = "$env:LOCALAPPDATA\Programs\tusk-php"
New-Item -ItemType Directory -Force $dir | Out-Null
Invoke-WebRequest "https://github.com/Tusk-PHP/lsp/releases/latest/download/tusk-php-windows-amd64.exe" -OutFile "$dir\tusk-php.exe"
[Environment]::SetEnvironmentVariable("Path", "$([Environment]::GetEnvironmentVariable('Path', 'User'));$dir", "User")
```

Open a new terminal for the `PATH` change to apply.

## Nix

```bash
nix profile install github:Tusk-PHP/lsp
```

In a flake, add `inputs.tusk-php.url = "github:Tusk-PHP/lsp"` and use its
`packages.${system}.default`.

## Manual download

Every release on [GitHub Releases](https://github.com/Tusk-PHP/lsp/releases/latest)
has binaries for Linux and macOS on amd64 and arm64 and Windows on amd64, with
`checksums.txt` to verify them against.

## From source

With Go 1.27 or later:

```bash
git clone https://github.com/Tusk-PHP/lsp.git tusk-php && cd tusk-php && make install
```

## Next steps

- Connect your editor: [Editor setup](editors.md).
- Give your AI agent the same index: [AI agents](ai-agents.md).
- Check a project from the terminal or CI: [Command line](command-line.md).
