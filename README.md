# envy

A toolkit that lets AI agents change `.env` files without ever seeing their values. It is built for agents, not people. It deliberately has no command that reads a value, so an agent can list key names and write values but can never read an API key back. The skill in `skill/envy` tells agents to use it, and forbids every other way of opening env files.

```
cli/     Go CLI (module github.com/whoshnri/envy/cli)
skill/   Agent skill that teaches models to use (and install) the CLI
```

## CLI

```bash
cd cli && go build -o envy ./cmd/envy      # or: go install github.com/whoshnri/envy/cli/cmd/envy@latest

envy set     KEY VALUE   # add, or update if present
envy replace KEY VALUE   # update; exit 3 if the key does not exist
envy keys                # list key names only
echo "$SECRET" | envy set KEY --stdin
envy set KEY VALUE -f .env.local --timeout 10s
```

envy never prints values, including in error messages.

## How it works

- **Streaming rewrite.** The file is read one entry at a time with `bufio`. Untouched lines are copied byte for byte, and on an edited line only the value is replaced. Comments, ordering, `export`, inline comments, CRLF line endings and multi-line quoted values are all preserved. Memory use stays at about one line no matter how large the file is.
- **Locking.** A `flock(2)` on a sidecar `.env.envy.lock` serializes envy processes. The kernel releases it if a process crashes, and envy deletes the file on release (checking the inode first, so the delete can't race another process).
- **Atomic write.** Output goes to a temp file in the same directory, which is fsynced and then `rename`d over the original. Readers never see a half-written file, and the original's mode and owner are kept.
- **External-writer check.** If something outside envy (an editor, say) changes the file between read and rename, envy aborts with exit 4 and writes nothing.
