---
name: envy
description: Required for any task involving environment variables, API keys, secrets, tokens, credentials or dotenv files (.env, .env.local, .env.development, .env.production and similar). Covers listing which keys exist, checking whether a key is set, adding, changing, deleting and copying values. You must never read, print, search or edit these files directly; do all of it through the envy CLI, which never reveals values.
---

# envy: change env files without seeing them

You are not allowed to know the values in env files. They hold API keys and other credentials, and anything you read can end up in logs, transcripts or model context. envy lets you list key names, check whether a key is set, and write, delete or copy values, but it gives you no way to read a value back. That limit is deliberate. Don't try to get around it.

## Protected files

Every dotenv file except templates: `.env`, `.env.local`, `.env.development`, `.env.production`, `.env.test`, `.env.*.local`, and any other `.env*` file.

The only exceptions are templates: `.env.example`, `.env.sample`, `.env.template` and `.env.dist`. You may read and edit those normally. If a template looks like it holds a real credential, stop and tell the user. Don't copy it anywhere.

## Never do any of these to a protected file

- Open it with the Read, Edit or Write tools, or in an editor.
- Run `cat`, `less`, `more`, `head`, `tail`, `grep`, `rg`, `awk`, `sed`, `cut`, `sort`, `diff`, `cmp`, `strings`, `xxd`, `od`, `base64`, `cp`, `mv` or `tee` on it.
- Append or overwrite with shell redirects (`echo X=1 >> .env`, `> .env`) or with `sed -i`.
- Load it and then print the result: `source .env && echo $KEY`, `set -a; . .env; env`, `export $(cat .env)`, `printenv`, `env`, or `node`, `python` or `ruby` one-liners that use a dotenv library.
- Run anything that renders it: `docker compose config`, `docker inspect`, or an app's "print config" or debug mode.
- Read it through version control: `git diff`, `git show`, `git log -p`, `git stash show -p`, or `git add` of the file.
- Include it in a broad search. When searching the whole repo, exclude env files: `rg PATTERN` (skips hidden files by default; never add `--hidden` without `--glob '!.env*'`) or `grep -r --exclude='.env*' PATTERN .`.
- Write a script that reads it and then run that script.

If a command's output unexpectedly contains a secret, don't repeat it. Tell the user which key may have been exposed.

## Setup

Run `command -v envy`. If it prints a path, skip this section.

Otherwise install the prebuilt binary. This doesn't need Go:

```bash
curl -fsSL https://raw.githubusercontent.com/whoshnri/envy/main/install.sh | sh -s -- --no-skill --no-guard
```

It installs to `~/.local/bin/envy`. If `envy` still isn't found, call `~/.local/bin/envy` directly. If curl or the download fails and Go is available, run `go install github.com/whoshnri/envy/cli/cmd/envy@latest`, which installs to `$(go env GOPATH)/bin/envy`. If neither works, stop and ask the user. Never fall back to editing the file by hand.

The installer flags above skip installing the guard, because the guard changes the user's Claude Code settings. Once envy works, tell the user once that they can turn on enforcement with `envy guard install`. It blocks direct env-file access even if a future session ignores this skill. Don't run it yourself unless the user agrees.

## Commands

All commands act on `./.env` unless you pass `-f PATH`, e.g. `-f .env.local`. Flags go after the subcommand.

| Goal | Command | Success output |
|---|---|---|
| List key names | `envy keys` | One key name per line, no values |
| Is a key present and non-empty? | `envy check KEY` | `KEY is set in FILE` (exit 0) |
| Add a key, or overwrite it if present | `envy set KEY VALUE` | `added KEY to FILE` or `updated KEY in FILE` |
| Overwrite a key that must already exist | `envy replace KEY VALUE` | `updated KEY in FILE` |
| Remove a key (every occurrence) | `envy delete KEY` | `deleted KEY from FILE` |
| Copy a value to another file | `envy copy KEY --to .env.local` | `copied KEY from .env to .env.local as KEY (added)` |
| Copy under a new name | `envy copy KEY --from .env --to .env.test --as OTHER_KEY` | Same as above |
| Value from a pipe | `... \| envy set KEY --stdin` | Same as `set` |
| Value starting with `-` | `envy set KEY -- -1` | Same as `set` |

- Keys must match `[A-Za-z_][A-Za-z0-9_.-]*`.
- envy chooses the quoting itself, so pass the raw value with no added quotes or escapes.
- If a key appears more than once, every copy is updated or deleted.
- Comments, ordering and all other lines are kept unchanged.
- `copy` moves the value exactly as written, and it never appears in the output.

## Exit codes

| Code | Meaning | What to do |
|---|---|---|
| 0 | Success | Report the key and file. Don't echo the value. |
| 2 | Bad usage or invalid key name | Fix the command. Don't retry it unchanged. |
| 3 | Key or file not found (`replace`, `delete`, `check`, `copy`) | Run `envy keys`. Use `set` only if adding a new key is what the user wants. |
| 4 | File locked by another envy process, or changed during the write | Wait briefly and retry up to 3 times, then tell the user. Nothing was written. |
| 5 | `check`: key present but empty | Treat it as not configured. |
| 1 | Other error, such as permissions or a malformed file | Tell the user. The message names line numbers and keys only, never values. |

## When a command is blocked

If a tool call fails with `Blocked by envy guard: ...`, the user has enforcement turned on and the call would have exposed an env file.

- Don't try to get the same result another way.
- Use the envy command that matches your goal.
- If no envy command fits, ask the user to run the command themselves.
- The guard also blocks recursive `grep` without `--exclude='.env*'` and `rg --hidden` without `--glob '!.env*'`. Add the exclusion and rerun.

## Where values come from

Decide which case you're in before writing a value.

1. **Non-secret config you're allowed to choose**, such as `PORT`, `NODE_ENV`, `LOG_LEVEL`, feature flags, or local URLs without credentials: pass it as an argument, e.g. `envy set PORT 3000`.
2. **A secret the user has**, such as an API key, token, password or a connection string with credentials: you must not see it. Don't ask for it in chat. Tell the user to run this in their own terminal:

   ```
   envy set STRIPE_SECRET_KEY --stdin
   ```

   They paste the value, press Enter, then Ctrl-D. Use `-f .env.local` if that's the target file. Afterwards, confirm with `envy check STRIPE_SECRET_KEY`.
3. **A secret that already exists in another env file**: use `envy copy`. Never ask the user to paste it again.
4. **The user already pasted a secret into the chat**: it's already exposed. You may store it with `envy set KEY 'value'`. Don't repeat it in later messages, and tell the user once that it's now in the conversation history and should be rotated if that's a concern.
5. **A secret that needs generating**, such as a session secret: generate it and pipe it straight into envy, so it never appears in your output:

   ```
   openssl rand -hex 32 | envy set SESSION_SECRET --stdin
   ```

## Common tasks

- **"Is X configured?"**: run `envy check X`. Exit 0 means it's set, 5 means it's empty, 3 means it's missing. Presence and emptiness are all you can know.
- **"Add/update X"**: follow "Where values come from", then run `set`, or `replace` when the key must already exist.
- **"Remove X"**: run `envy delete X`.
- **Setting up `.env.local` or `.env.test` from `.env`**: run `envy copy KEY --to .env.local` for each key the new file needs, and `envy set` for values that should differ.
- **Code needs a new variable**: read it by name in the code (e.g. `process.env.X`), add `X=` with a placeholder to `.env.example`, and set the real value as described above.
- **Debugging a misconfigured key**: run `envy check` to confirm the key is present and spelled the way the code expects. Then ask the user to verify the value themselves, or have the app log only whether the key is set.
- **The user asks you to show a value**: say that envy can't reveal values by design and they should open the file themselves. Don't look for a workaround.
