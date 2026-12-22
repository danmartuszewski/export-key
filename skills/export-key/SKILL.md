---
name: export-key
description: Load API keys and secrets from 1Password (or .env files) into the current shell using the `ek` command. Use whenever the user asks you to run a command that needs a secret, token, or API key, or when a command fails because an environment variable is unset. Avoids exposing secret values in chat.
---

# export-key (`ek`)

`ek` exports a secret as an environment variable in the current shell, sourced from 1Password or a configured `.env` file. The user installs and configures it once; you only invoke it.

## When to use

Trigger this skill when:

- The user asks you to run a command that needs a secret, token, or API key.
- A command fails with a missing-env-var or unauthorized error (e.g. `OPENAI_API_KEY not set`, `401 Unauthorized`).
- The user says something like "use my X key" or "load the Y token".

Use `ek` **before** asking the user to paste a value. Never request a secret value in chat.

## Commands

```bash
# Export a single key. Matches any part of the item title, ignoring case, so
# check the "Exported NAME" message: it may be a different key than you need
ek OPENAI_API_KEY

# Export every key tagged with a project
ek .myproject

# Open the interactive picker (when the name is unknown)
ek

# List available keys without exporting anything (prints to stderr)
export-key list 2>&1
```

## Verifying without leaking

Never `echo` or `printenv` a secret directly. Confirm presence only:

```bash
[ -n "$OPENAI_API_KEY" ] && echo "OPENAI_API_KEY is set" || echo "missing"
```

## Same-session rule

`ek` modifies the **current** shell. Run dependent commands in the same shell invocation as `ek`, not in a fresh subshell:

```bash
# Correct — same shell
ek OPENAI_API_KEY && curl -H "Authorization: Bearer $OPENAI_API_KEY" https://api.example.com/v1/whoami
```

If your tooling spawns a fresh shell per command, chain commands with `&&` or run them as a single shell invocation.

## If `ek` is not found

If `command -v export-key` works, your shell probably doesn't read the user's shell config, which is normal for non-interactive shells. Define `ek` first in the same command; this changes no files:

```bash
eval "$(export-key init zsh)" && ek OPENAI_API_KEY && some-command   # or: init bash
```

If `export-key` is missing too, tell the user. Do not install it or modify their shell config without permission. Setup instructions: <https://github.com/danmartuszewski/export-key>.

## If a key is not exported

Without a terminal, `ek` exits non-zero and says why on stderr:

- **No key matches:** if the user says they just added or renamed it, run `export-key refresh` (it updates the cached list of key names, never values) and try once more. Otherwise don't guess at alternative names: tell the user the key wasn't found and ask whether they want to add it to their backend.
- **Several keys match:** run `export-key list 2>&1` and use the number of the right one, e.g. `ek 3`. Ask the user if it isn't clear which one they mean.

In a terminal, `ek` opens an interactive picker in both cases, and exits with 0 if it is cancelled. Check that the variable is set.
