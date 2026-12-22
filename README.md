<p align="center">
  <img src="assets/icon.png" height="128">
</p>

<h1 align="center">export-key</h1>

<p align="center">
  Stop hunting for API keys. Just <code>ek</code> and they're in your shell.
</p>

## Why export-key?

```bash
# Before: copy-pasting from 1Password, managing .env files
op item get "OPENAI_API_KEY" --vault CLI --fields credential --reveal | pbcopy
export OPENAI_API_KEY="sk-..."

# After
ek openai
```

```bash
ek                           # interactive picker
ek 3                         # export by number
ek openai                    # match part of the name; several matches open the picker
ek .myapp                    # export all keys for a project
export-key list              # list available keys
export-key refresh           # refresh the cached key list now
```

## How it works

A Go binary outputs `export VAR='value'` to stdout. A thin shell function `eval`s it, setting the variable in your current shell. The TUI renders on stderr so it doesn't interfere with the export. Values are quoted so that the shell takes them literally, including `$`, backticks and quotes. Same pattern used by direnv, fnm, and rbenv.

## Install

### Homebrew (macOS/Linux)

```bash
brew install danmartuszewski/tap/export-key
```

The binary isn't notarized by Apple, so the cask clears the download quarantine to let macOS run it.

### Go

```bash
go install github.com/danmartuszewski/export-key/cmd/export-key@latest
```

### Shell integration

Add the line for your shell to its config file:

```bash
eval "$(export-key init zsh)"     # ~/.zshrc
eval "$(export-key init bash)"    # ~/.bashrc
export-key init fish | source     # ~/.config/fish/config.fish
```

This defines the `ek` function, which wraps `export-key select`. It returns a non-zero exit code when an export fails or you cancel the picker, so `ek KEY && command` is safe.

### Picker

Type to filter, or type a number to jump to that key. `↑`/`↓` move, `Space` selects several keys, `Enter` exports, `Ctrl+A` exports everything visible, and `Esc` cancels.

While the filter is empty, `j`, `k`, `g` and `G` also move and `q` quits, so a filter can't start with those letters.

## Coding agents

Install the export-key agent skill so coding agents (Claude Code, Codex, Cursor, Cline, and many others) know how to load secrets via `ek` instead of asking you to paste API keys into chat:

```bash
npx skills add danmartuszewski/export-key
```

This installs the skill for the current project; add `-g` to install it for all of them. Distribution is powered by [vercel-labs/skills](https://github.com/vercel-labs/skills); the same command works across all supported agents.

### Onboard your agent to export-key

Paste the block below into your coding agent. It teaches the agent what export-key is, how to use it, and how to install it — so the agent can load secrets via `ek` instead of asking you to paste API keys into chat:

````
I use export-key to manage API keys and secrets. Use it for any task that needs
a secret value — never ask me to paste secrets in chat, and never print a secret
to the terminal.

## What it is

export-key is a CLI that exports a secret from 1Password (or a configured .env
file) as an environment variable in the current shell. The shell function `ek`
wraps it. Source: https://github.com/danmartuszewski/export-key

## How to use it

```bash
ek OPENAI_API_KEY        # export the key whose name contains this (any case)
ek .myproject            # export every key tagged with a project
ek                       # interactive picker when the name is unknown
export-key list 2>&1     # list available keys without exporting
```

Item titles in the backend follow `ENV_VAR_NAME` or `ENV_VAR_NAME-project[,project2]`.
Everything before the first `-` becomes the env-var name.

## Rules

- Use `ek` BEFORE asking me to paste a value.
- Never `echo`, `printenv`, or otherwise print a secret. To verify presence:
  `[ -n "$VAR" ] && echo set || echo missing`.
- `ek` modifies the CURRENT shell. Run dependent commands in the same shell
  invocation (chain with `&&` if your tooling spawns a fresh shell per command).
- Check the "Exported NAME" message: a partial match can export a different key
  than the one you need.
- If `ek` is missing but `command -v export-key` works, your shell probably
  doesn't read my shell config. Run `eval "$(export-key init zsh)"` (or `bash`)
  first in the same command. Don't modify my shell config without asking.
- If no key matches, tell me — don't guess at alternative names. If several
  match, use the number shown by `export-key list 2>&1`.

## Install (only if not already installed — check `command -v export-key` first)

1. Binary:
   - macOS/Linux with Homebrew: `brew install danmartuszewski/tap/export-key`
   - Otherwise: `go install github.com/danmartuszewski/export-key/cmd/export-key@latest`
2. Shell integration: detect my shell from $SHELL, then add
   `eval "$(export-key init zsh)"` to ~/.zshrc, `eval "$(export-key init bash)"`
   to ~/.bashrc, or `export-key init fish | source` to
   ~/.config/fish/config.fish. Skip if the line is already there.
   Ask me before modifying the file.
3. Agent skill (so this onboarding is loaded automatically next time):
   `npx skills add -g danmartuszewski/export-key`
4. Verify with `export-key version`.
````

## Key naming convention

Item titles in 1Password, or key names in a dotenv file, follow this pattern:

```
ENV_VAR_NAME           -> env var: ENV_VAR_NAME, no project
ENV_VAR_NAME-project   -> env var: ENV_VAR_NAME, project: project
ENV_VAR_NAME-a,b       -> env var: ENV_VAR_NAME, projects: a, b
```

Everything before the first `-` becomes the environment variable name. Everything after is a comma-separated list of project tags.

Items whose name isn't a valid variable name (letters, digits and `_`, not starting with a digit) are listed, but skipped with a warning when you export.

### Project grouping

Keys sharing the same project tag belong to the same project. A key can belong to multiple projects:

```
OPENAI_API_KEY-myapp       -> project: myapp
STRIPE_KEY-myapp           -> project: myapp
SHARED_KEY-myapp,infra     -> projects: myapp, infra
AWS_ACCESS_KEY             -> no project
```

`ek .myapp` (or `ek -p myapp`) exports all keys tagged with that project at once. `SHARED_KEY` above would be included in both `ek .myapp` and `ek .infra`. Project names must match exactly, including case. `ek .` exports all keys that have no project.

## Security

Common ways secrets get leaked and how export-key handles them:

| Risk | Traditional approach | export-key |
|---|---|---|
| **Secrets in dotfiles** | `export KEY="sk-..."` hardcoded in `.bashrc` or `.zshrc` | Keys are fetched on demand, never written to shell config |
| **Secrets in shell history** | `export KEY="sk-..."` saved in `.zsh_history` | Only `ek openai` appears in history, never the secret value |
| **Secrets in clipboard** | Copy-paste from 1Password leaves secrets in clipboard history | Secrets go directly from the vault to your shell, no clipboard involved |
| **Secrets committed to git** | `.env` files accidentally checked in | With 1Password backend, there are no local files to commit |
| **Secrets shared across sessions** | `.env` loaded at shell startup persists across all terminals | Keys live only in the shell session where you exported them |
| **Secrets read by AI agents** | Coding agents (Claude Code, Codex, Warp AI) can read `.env` files, shell history, and dotfiles in your project | With 1Password there are no local secret files to read. Programs started from a shell, including agents, do inherit the keys exported in it |

Even with the dotenv backend, export-key is safer than `source .env` - keys are loaded selectively (only what you pick) and on demand (not at every shell startup).

### AI coding agents and your secrets

Coding agents like Claude Code, Codex, and Warp AI read your shell configuration files (`.bashrc`, `.zshrc`, `.profile`) as part of their normal operation. If your API keys are in those files, every agent session has direct access to them.

Even with the dotenv backend, storing secrets in a dedicated `.env` file that only export-key references is much better than putting them in `.zshrc`. Your `.env` can live outside the project directory (e.g. `~/.secrets.env`) where agents have no reason to look. You can also block agents from reading it through their configuration (e.g. `.claude/settings.json` for Claude Code or `~/.codex/config.toml` for Codex).

This makes accidental exposure less likely, but it is not access control: an agent that can run commands as you can also read export-key's config and that file, or run `ek` itself.

## Backends

### 1Password (default)

Uses the `op` CLI. Make sure you have [1Password CLI](https://developer.1password.com/docs/cli) installed and signed in.

Calls to `op` are slow, so export-key keeps them to a minimum:

- The list of item titles is cached in your user cache directory for up to 7 days. **Secret values are never cached**; they are fetched from 1Password on every export.
- A list older than 30 seconds is still used right away and refreshed in the background: while the picker is open, or after the export. The list is refreshed first if your query isn't in it, if you name a variable and only a project variant such as `KEY-myapp` is listed, or if you export a whole project.
- Several keys are fetched in parallel.

If you just added or renamed a key and part of its name also matches another key, run `export-key refresh` first.

### Dotenv

For users without 1Password. Reads plaintext `.env` files. Lines may start with `export`. Surrounding quotes are removed; otherwise values are used as written, without expanding variables such as `$HOME` or stripping comments after a value.

> **Note:** Dotenv files store secrets in plaintext. Use 1Password for better security.

## Configuration

Config file at `~/.config/export-key/config.yaml`:

```yaml
backend: 1password
onepassword:
  vault: CLI
  field: credential
dotenv:
  paths: [.env, ~/.secrets.env]
```

The 1Password settings above are the defaults. By default only `.env` in the current directory is read. Missing dotenv files are ignored, and if several files define the same key, the last one wins.

### Environment variable overrides

| Variable | Description |
|---|---|
| `EK_BACKEND` | Backend to use (`1password`, `dotenv`) |
| `EK_VAULT` | 1Password vault name |
| `EK_FIELD` | 1Password field name |
| `EK_DOTENV_PATHS` | Colon-separated dotenv file paths |

## Project Structure

```
export-key/
├── cmd/export-key/    # Main entry point
├── internal/
│   ├── backend/       # Backend interface & implementations (1Password, dotenv)
│   ├── cmd/           # CLI commands (cobra)
│   ├── config/        # Configuration loading
│   ├── keyitem/       # Key naming parser (ENV_VAR-project)
│   ├── shell/         # Shell init script generation
│   └── tui/           # Interactive picker (bubbletea)
├── Makefile
└── README.md
```

## License

MIT License - see [LICENSE](LICENSE) for details.
