# envy

A toolkit that lets AI agents change `.env` files without ever seeing their values. It is built for agents, not people. It deliberately has no command that reads a value, so an agent can list key names and write values but can never read an API key back. The skill in `skill/envy` tells agents to use it, and forbids every other way of opening env files.

```
cli/          Go CLI (module github.com/whoshnri/envy/cli)
skill/envy/   Agent skill: SKILL.md, installed into the agent's skills folder
```

## Installation

Setup has two parts, and you need both:

1. **The CLI** (`envy` binary): the tool that edits env files.
2. **The skill** (`SKILL.md`): tells the agent to use envy, and never to open env files any other way.

The skill can install the CLI on its own, so the minimum setup is installing the skill (step 2) on a machine with Go. Installing the CLI yourself first avoids relying on the agent to do it.

### Requirements

- Go 1.27 or newer for `go install`. Older Go versions (1.21+) download the right toolchain automatically unless `GOTOOLCHAIN=local` is set. Check with `go version`.
- Linux or macOS. Windows builds and runs, but its file lock is a simpler fallback (see [How it works](#how-it-works)).

### 1. Install the CLI

```bash
go install github.com/whoshnri/envy/cli/cmd/envy@latest
```

This puts `envy` in `$(go env GOPATH)/bin`, usually `~/go/bin`. If `command -v envy` prints nothing, add that folder to your PATH:

```bash
# bash: ~/.bashrc   zsh: ~/.zshrc
export PATH="$PATH:$(go env GOPATH)/bin"
```

Open a new shell, then check it works:

```bash
command -v envy   # prints the path to envy
envy help         # prints usage
```

Pin a version with `@cli/v0.1.0` in place of `@latest`. The `cli/` prefix is there because the Go module lives in the `cli/` folder.

To build from source instead:

```bash
git clone https://github.com/whoshnri/envy.git
cd envy/cli
go build -o envy ./cmd/envy
install -m 0755 envy ~/.local/bin/envy   # any folder on your PATH
```

### 2. Install the skill

A skill is a folder containing `SKILL.md`, placed in the agent's skills folder. Choose where it applies:

| Scope | Folder | Use when |
|---|---|---|
| Every project on this machine | `~/.claude/skills/envy/` | You want every session protected |
| One project, shared with its team | `<project>/.claude/skills/envy/` | You commit it so every clone gets it |

**Every project (user level):**

```bash
mkdir -p ~/.claude/skills/envy
curl -fsSL https://raw.githubusercontent.com/whoshnri/envy/main/skill/envy/SKILL.md \
  -o ~/.claude/skills/envy/SKILL.md
```

**One project (run from the project root):**

```bash
mkdir -p .claude/skills/envy
curl -fsSL https://raw.githubusercontent.com/whoshnri/envy/main/skill/envy/SKILL.md \
  -o .claude/skills/envy/SKILL.md
git add .claude/skills/envy/SKILL.md
```

**From a clone of this repo:**

```bash
cp -r skill/envy ~/.claude/skills/        # or: cp -r skill/envy <project>/.claude/skills/
```

**Windows (PowerShell):**

```powershell
New-Item -ItemType Directory -Force "$HOME\.claude\skills\envy" | Out-Null
Invoke-WebRequest https://raw.githubusercontent.com/whoshnri/envy/main/skill/envy/SKILL.md `
  -OutFile "$HOME\.claude\skills\envy\SKILL.md"
```

These paths are for Claude Code. Other agents that support `SKILL.md` skills work the same way: copy the `envy` folder into that agent's skills folder.

### 3. Check the setup

1. Start a new agent session. Skills are loaded when a session starts.
2. Type `/envy` to load the skill by hand, or ask a question about env vars, e.g. "which keys are in my .env?". The skill also loads by itself.
3. The agent should run `envy keys` and list key names. It must not open `.env` with a file-read tool or `cat`.

### Updating

```bash
go install github.com/whoshnri/envy/cli/cmd/envy@latest
curl -fsSL https://raw.githubusercontent.com/whoshnri/envy/main/skill/envy/SKILL.md \
  -o ~/.claude/skills/envy/SKILL.md
```

### Uninstalling

```bash
rm "$(go env GOPATH)/bin/envy"
rm -r ~/.claude/skills/envy          # and/or <project>/.claude/skills/envy
```

### Troubleshooting

| Symptom | Fix |
|---|---|
| `envy: command not found` | Add `$(go env GOPATH)/bin` to PATH (step 1), or call it by full path. |
| `go: command not found` | Install Go from https://go.dev/dl/, or build envy on another machine and copy the binary over. |
| `go install` complains about the Go version | Upgrade Go, or unset `GOTOOLCHAIN=local` so Go can fetch the right toolchain. |
| Agent still reads `.env` directly | Check that `SKILL.md` is at `.../skills/envy/SKILL.md` (not `.../skills/SKILL.md`), then start a new session. |
| `file busy or changed underneath` (exit 4) | Another envy process or an editor was writing the file. Nothing was written, so it's safe to retry. |

## CLI reference

```bash
envy set     KEY VALUE          # add, or update if present
envy replace KEY VALUE          # update; exit 3 if the key does not exist
envy keys                       # list key names only
echo "$SECRET" | envy set KEY --stdin
envy set KEY VALUE -f .env.local --timeout 10s
```

Exit codes: `0` ok, `1` error, `2` usage or invalid key, `3` key not found, `4` file busy or changed underneath.

envy never prints values, including in error messages.

## How it works

- **Streaming rewrite.** The file is read one entry at a time with `bufio`. Untouched lines are copied byte for byte, and on an edited line only the value is replaced. Comments, ordering, `export`, inline comments, CRLF line endings and multi-line quoted values are all preserved. Memory use stays at about one line no matter how large the file is.
- **Locking.** A `flock(2)` on a sidecar `.env.envy.lock` serializes envy processes. The kernel releases it if a process crashes, and envy deletes the file on release (checking the inode first, so the delete can't race another process). Windows, which lacks `flock`, uses an exclusively created lock file that counts as stale after 30 seconds.
- **Atomic write.** Output goes to a temp file in the same directory, which is fsynced and then `rename`d over the original. Readers never see a half-written file, and the original's mode and owner are kept.
- **External-writer check.** If something outside envy (an editor, say) changes the file between read and rename, envy aborts with exit 4 and writes nothing.

## License

MIT
