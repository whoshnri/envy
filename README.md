# envy

A toolkit that lets AI agents change `.env` files without ever seeing their values. It is built for agents, not people. It deliberately has no command that reads a value, so an agent can list key names, check whether a key is set, and write, delete or copy values, but can never read an API key back.

envy has three parts:

| Part | What it does |
|---|---|
| **CLI** (`envy`) | Edits env files safely and never prints values. |
| **Skill** (`SKILL.md`) | Tells the agent to use envy and never open env files any other way. |
| **Guard** (`envy guard`) | A Claude Code hook plus deny rules that *enforce* that, blocking direct reads even when an agent ignores the skill. |

```
cli/          Go CLI (module github.com/whoshnri/envy/cli)
skill/envy/   Agent skill, installed into the agent's skills folder
install.sh    Installer for Linux and macOS
install.ps1   Installer for Windows
```

## Installation

### Quick install (recommended, no Go needed)

**Linux and macOS:**

```bash
curl -fsSL https://raw.githubusercontent.com/whoshnri/envy/main/install.sh | sh
```

**Windows (PowerShell):**

```powershell
irm https://raw.githubusercontent.com/whoshnri/envy/main/install.ps1 | iex
```

The installer:

1. Downloads the prebuilt `envy` for your OS and CPU from the latest GitHub release.
2. Checks it against the release's `checksums.txt`, and refuses to install on a mismatch.
3. Installs it to `~/.local/bin/envy`, or `%LOCALAPPDATA%\Programs\envy` on Windows, where it is also added to your PATH.
4. Installs the skill to `~/.claude/skills/envy/SKILL.md`.
5. Runs `envy guard install`, which adds the hook and deny rules to `~/.claude/settings.json`. A backup is saved as `settings.json.bak`.

Options for `install.sh` go after `sh -s --`, e.g. `curl -fsSL .../install.sh | sh -s -- --project --no-guard`:

| Option | Effect |
|---|---|
| `--project` | Install the skill and guard into `./.claude/` (the current project) instead of `~/.claude/` |
| `--no-skill` | Skip the skill |
| `--no-guard` | Skip the guard |
| `--version v0.2.0` | Install a specific release instead of the latest |
| `--bin-dir DIR` | Install the binary somewhere else (or set `ENVY_BIN_DIR`) |

If `~/.local/bin` isn't on your PATH, the installer prints the line to add to your shell profile.

**Supported platforms:** Linux, macOS and Windows, on amd64 and arm64.

### Manual install

**CLI with Go** (Go 1.22+):

```bash
go install github.com/whoshnri/envy/cli/cmd/envy@latest
```

This installs to `$(go env GOPATH)/bin`, usually `~/go/bin`. Add that folder to your PATH if needed: `export PATH="$PATH:$(go env GOPATH)/bin"`. Pin a version with `@cli/v0.2.0`; the `cli/` prefix is there because the module lives in `cli/`.

**CLI from a release archive:** download `envy_<os>_<arch>.tar.gz` (or `.zip` on Windows) from the [releases page](https://github.com/whoshnri/envy/releases), check it against `checksums.txt`, and put `envy` on your PATH.

**Skill:** copy `SKILL.md` into the agent's skills folder.

| Scope | Folder |
|---|---|
| Every project on this machine | `~/.claude/skills/envy/` |
| One project, shared with the team (commit it) | `<project>/.claude/skills/envy/` |

```bash
mkdir -p ~/.claude/skills/envy
curl -fsSL https://raw.githubusercontent.com/whoshnri/envy/main/skill/envy/SKILL.md \
  -o ~/.claude/skills/envy/SKILL.md
```

Other agents that support `SKILL.md` skills work the same way: copy the `envy` folder into that agent's skills folder.

**Guard:**

```bash
envy guard install             # user level: ~/.claude/settings.json
envy guard install --project   # this project: ./.claude/settings.json (commit it)
envy guard print               # show the settings it would add, without writing anything
```

## The guard

The skill asks agents to stay away from env files. The guard makes them. `envy guard install` adds two things to Claude Code's settings:

- **Deny rules** such as `Read(**/.env)` and `Edit(**/.env.local)`. These stop the built-in file tools, including Grep, from opening the common env file names.
- **A PreToolUse hook** that runs `envy guard` before every Bash, Read, Write, Edit, NotebookEdit and Grep call. It blocks:
  - file tools pointed at any `.env*` file, including through a symlink with an innocent name;
  - shell commands that touch an env file other than through `envy`: `cat`, `grep`, `sed`, `cp`, `source`, redirects, `bash -c "..."`, `python -c "..."`, globs like `cat .e*`, and `$(...)` substitutions;
  - recursive `grep` without `--exclude='.env*'`, and `rg --hidden` without `--glob '!.env*'`.

Harmless commands still work: `ls`, `test -f`, `chmod`, `touch`, `git status`, `git check-ignore`, and `echo '.env' >> .gitignore`. So do templates (`.env.example`, `.env.sample`, `.env.template`, `.env.dist`). A blocked agent is told to use envy instead.

Claude Code reloads settings on its own, so the guard protects sessions that are already running.

**Notes:**
- User-level installs write the absolute path of the `envy` binary into the hook. If you move the binary, run `envy guard install` again.
- Project installs write plain `envy guard`, so everyone on the team needs `envy` on their PATH.
- If the binary can't be found, Claude Code treats the hook as failed and lets the call through. The deny rules still apply.
- The guard is a tripwire, not a sandbox. It can't see inside a script the agent wrote earlier and then runs.

`envy guard uninstall` (add `--project` for project settings) removes exactly what `install` added.

## Check the setup

1. Run `envy version`.
2. In an agent session, ask "which keys are in my .env?". The agent should run `envy keys`. You can also type `/envy` to load the skill by hand.
3. Ask the agent to `cat .env`. With the guard installed, the call fails with `Blocked by envy guard`.

## Updating

Run the quick install again; it replaces the binary and skill and leaves the guard settings as they are. With Go: `go install github.com/whoshnri/envy/cli/cmd/envy@latest`.

## Uninstalling

```bash
envy guard uninstall                 # and/or: envy guard uninstall --project
rm ~/.local/bin/envy                 # or "$(go env GOPATH)/bin/envy"
rm -r ~/.claude/skills/envy          # and/or <project>/.claude/skills/envy
```

## Troubleshooting

| Symptom | Fix |
|---|---|
| `envy: command not found` | Add `~/.local/bin` (quick install) or `$(go env GOPATH)/bin` (go install) to your PATH. |
| `checksum mismatch` during install | The download was corrupted or tampered with. Nothing was installed. Retry, or download it by hand from the releases page. |
| Agent still reads `.env` | Check that the skill is at `.../skills/envy/SKILL.md` and that `envy guard install` ran, then run `envy guard print` and compare it with your settings. |
| Guard blocks a command you need | Run it yourself in a terminal. Or add the exclusion the message suggests (for searches). |
| `... is not valid JSON, so it was left unchanged` | Fix the syntax in your Claude Code `settings.json`, then rerun `envy guard install`. |
| `file busy or changed underneath` (exit 4) | Another envy process or an editor was writing the file. Nothing was written, so it's safe to retry. |

## CLI reference

```bash
envy keys                                      # key names only
envy check   KEY                               # exit 0 set, 5 empty, 3 missing
envy set     KEY VALUE                         # add, or update if present
envy replace KEY VALUE                         # update; exit 3 if missing
envy delete  KEY                               # remove every occurrence; exit 3 if missing
envy copy    KEY --to .env.local [--from .env] [--as NEW_KEY]
echo "$SECRET" | envy set KEY --stdin
envy set KEY VALUE -f .env.local --timeout 10s
envy guard install | uninstall | print [--project]
envy version
```

Exit codes: `0` ok, `1` error, `2` usage or invalid key, `3` key or file not found, `4` file busy or changed underneath, `5` key present but empty.

envy never prints values, including in error messages.

## How it works

- **Streaming rewrite.** The file is read one entry at a time with `bufio`. Untouched lines are copied byte for byte, and on an edited line only the value is replaced. Comments, ordering, `export`, inline comments, CRLF line endings and multi-line quoted values are all preserved. Memory use stays at about one line no matter how large the file is.
- **Locking.** A `flock(2)` on a sidecar `.env.envy.lock` serializes envy processes. The kernel releases it if a process crashes, and envy deletes the file on release (checking the inode first, so the delete can't race another process). Windows, which lacks `flock`, uses an exclusively created lock file that counts as stale after 30 seconds.
- **Atomic write.** Output goes to a temp file in the same directory, which is fsynced and then `rename`d over the original. Readers never see a half-written file, and the original's mode and owner are kept.
- **External-writer check.** If something outside envy (an editor, say) changes the file between read and rename, envy aborts with exit 4 and writes nothing.
- **Releases.** Pushing a `cli/v*` tag runs `.github/workflows/release.yml`, which tests and builds every platform, then attaches the archives, `SKILL.md` and `checksums.txt` to the GitHub release.

## License

MIT
