---
name: mia
description: Store, search, update, and retrieve plain-text project and global memories (ADRs, findings, documentation, conventions) using the mia CLI backed by PocketBase.
---

# `mia` Agent Skill

Use `mia` to persist and recall concise, durable plain-text memories across sessions without bloating context.

## Core Principles

1. **Always use progressive disclosure**:
   - Start with `mia list` or `mia search "<query>"` (metadata only by default — zero body tokens spent).
   - Add `--snippet` when you need a quick ~160-char excerpt around matches.
   - Fetch full text only for relevant IDs with `mia get <id>` (or `mia get <id> --raw` when piping).
   - Write commands (`add`, `update`, `attachment add/update`, `project create/update`) return concise single-line confirmations by default in text mode (`--full` or `write_output: full` restores full output; `--json` always returns the full JSON record).
2. **Be explicit about scope**:
   - Project precedence: `--project <slug>` > `MIA_PROJECT` > nearest `.mia.yaml`.
   - `mia list` and `mia search` only query the active project by default.
   - Add `--include-global` to also include shared cross-project conventions.
   - Add `--global` for global-only memories, or `--all` to search every project and global.
3. **100% non-interactive**:
   - Use `--json` whenever parsing output programmatically.
   - On `mia add`, pass `--content`, `--file <path>`, or pipe stdin.
   - On `mia update`, stdin is **never** auto-read — pass `--content-stdin` or `--file -` explicitly when replacing body from stdin.
4. **Never inspect or print secrets**:
   - `mia auth status` is safe to run; it never prints raw JWTs.

## Common Workflows

### Recall context before starting a task

```bash
mia search "auth jwt" --include-global --snippet
mia get <mem_id>
```

### Record a decision or finding

```bash
mia add --title "ADR: Use atomic config writes" \
  --content "Write temp file with 0600 then rename into config.yaml." \
  --tag adr,config
```

### Record a global cross-project rule

```bash
mia add --global --title "Go error wrapping rule" \
  --content "Always map CLI errors to domain exit codes 0..6." \
  --tag go,convention
```

### Update tags or title without touching content

```bash
mia update <mem_id> --title "Updated title" --add-tag verified --remove-tag draft
```

### Manage file attachments

```bash
# Attach when creating or updating a memory
mia add --title "Architecture diagram" --content "Current v2 layout." --attach docs/arch.pdf
mia update <mem_id> --attach docs/arch.pdf --replace

# Direct attachment commands (aliases: att, file)
mia attachment add <mem_id> path/to/file --description "short note"
mia attachment list <mem_id>
mia attachment get <att_id> -o ./downloads/
mia attachment get <att_id> --stdout
mia attachment get --memory <mem_id> -o ./downloads/ --force
mia attachment update <att_id> --name "new-name.ext" --description "updated"
mia attachment delete <att_id>
```

### Check project binding

```bash
mia project list
mia project get <slug>
mia init <slug> --create
```

## Exit Code Handling

- `0`: success
- `1`: unexpected error
- `2`: invalid flags, missing scope, or validation error — inspect `stderr` and fix the invocation
- `3`: missing/expired auth token — ask user to run `mia auth login` (or ensure `MIA_EMAIL`/`MIA_PASSWORD` are configured)
- `4`: record or project slug not found
- `5`: conflict (e.g., duplicate project slug, project has linked memories — use `--orphan` or `--force` only when explicitly requested, duplicate attachment filename — use `--replace` or `--name`, destination file already exists — use `--force`)
- `6`: PocketBase server unreachable / timeout / 5xx
