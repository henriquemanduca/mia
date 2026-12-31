# `mia` Technical & CLI Specification

`mia` is a Linux command-line tool written in Go for storing and retrieving plain-text memories (documentation, decisions, and findings) organized by project and globally, backed by an external **PocketBase v0.23+** server over HTTP REST.

It is designed primarily for **AI agents and automations**: 100% non-interactive, deterministic exit codes, token-efficient progressive disclosure, compact Markdown/plain-text default output, structured `--json` output, and clean error messages on `stderr`.

---

## 1. Architecture

```text
cmd/mia/main.go        # Signal handling, app wiring, exit code return
internal/
  domain/              # Pure models, validation rules, typed exit-code errors
  config/              # XDG config.yaml (0600), .mia.yaml discovery, scope resolver
  pocketbase/          # Pure net/http PocketBase v0.23+ client, auth, filters, setup
  output/              # Compact Markdown/text, --json, --raw, snippet extraction
  cli/                 # Cobra commands, non-interactive input helpers, tests
schema/pb_schema.json  # PocketBase v0.23+ importable collections snapshot
```

Design principles:
- Manual constructor injection (`New*`), zero `init()` functions, zero mutable global state.
- Minimal dependencies: `github.com/spf13/cobra`, `gopkg.in/yaml.v3`, Go standard library (`net/http`, `encoding/json`, etc.).
- Every outbound HTTP request has a bounded timeout (default `15s`, configurable via `--timeout`).

---

## 2. PocketBase v0.23+ Schema

All three collections use single-tenant shared access rules requiring any authenticated user in the `users` collection:

```text
listRule   = "@request.auth.id != '' && @request.auth.collectionName = 'users'"
viewRule   = "@request.auth.id != '' && @request.auth.collectionName = 'users'"
createRule = "@request.auth.id != '' && @request.auth.collectionName = 'users'"
updateRule = "@request.auth.id != '' && @request.auth.collectionName = 'users'"
deleteRule = "@request.auth.id != '' && @request.auth.collectionName = 'users'"
```

Superuser (`_superusers`) credentials are used **only** during `mia setup` and are never persisted to disk.

### Collection: `projects` (`id: "pbc_miaprojects"`)

| Field | Type | Constraints | Notes |
| --- | --- | --- | --- |
| `id` | system | PK | PocketBase generated ID |
| `slug` | `text` | required, min 1, max 64, `^[a-z0-9]+(?:-[a-z0-9]+)*$` | Unique index `idx_projects_slug` |
| `name` | `text` | optional, max 120 | Human-readable display name |
| `description` | `text` | optional, max 1000 | Optional project summary |
| `created` | `autodate` | `onCreate: true, onUpdate: false` | RFC3339 normalized on output |
| `updated` | `autodate` | `onCreate: true, onUpdate: true` | RFC3339 normalized on output |

### Collection: `memories` (`id: "pbc_miamemories"`)

| Field | Type | Constraints | Notes |
| --- | --- | --- | --- |
| `id` | system | PK | PocketBase generated ID |
| `project` | `relation` | optional, `collectionId: "pbc_miaprojects"`, `maxSelect: 1`, `cascadeDelete: false` | Empty string `""` denotes a global memory |
| `title` | `text` | required, min 1, max 255 | Short descriptive title |
| `content` | `text` | required, max `1048576` (1 MiB) | Explicit max overrides PocketBase's 5000-char default |
| `tags` | `json` | optional, `maxSize: 65536` | Normalized string array |
| `created` | `autodate` | `onCreate: true, onUpdate: false` | RFC3339 normalized on output |
| `updated` | `autodate` | `onCreate: true, onUpdate: true` | RFC3339 normalized on output |

Indexes:
- `CREATE INDEX idx_memories_project_updated ON memories (project, updated)`
- `CREATE INDEX idx_memories_updated ON memories (updated)`

### Collection: `attachments` (`id: "pbc_miaattachments"`)

| Field | Type | Constraints | Notes |
| --- | --- | --- | --- |
| `id` | system | PK | PocketBase generated ID |
| `memory` | `relation` | required, `collectionId: "pbc_miamemories"`, `maxSelect: 1`, `cascadeDelete: true` | Deleting a memory deletes linked attachments and files |
| `file` | `file` | required, `maxSelect: 1`, `maxSize: 26214400` (25 MiB), `protected: true` | Any MIME type allowed; downloads require short-lived file token |
| `filename` | `text` | required, min 1, max 255 | Safe basename (unique per memory) |
| `source_path` | `text` | optional, max 1024 | Relative path from `.mia.yaml` root (or `cwd`); empty if outside |
| `description` | `text` | optional, max 500 | Optional short note describing the attachment |
| `size` | `number` | optional, `min: 0`, `onlyInt: true` | Byte size (optional so 0-byte files are valid) |
| `mime_type` | `text` | optional, max 255 | Detected MIME type |
| `created` | `autodate` | `onCreate: true, onUpdate: false` | RFC3339 normalized on output |
| `updated` | `autodate` | `onCreate: true, onUpdate: true` | RFC3339 normalized on output |

Indexes:
- `CREATE UNIQUE INDEX idx_attachments_memory_filename ON attachments (memory, filename)`
- `CREATE INDEX idx_attachments_memory_created ON attachments (memory, created)`

---

## 3. REST Endpoints Used

| Operation | Method & Path |
| --- | --- |
| Superuser login (`setup` only) | `POST /api/collections/_superusers/auth-with-password` |
| User login | `POST /api/collections/users/auth-with-password` |
| User token refresh | `POST /api/collections/users/auth-refresh` |
| Get / create / migrate collection (`setup`) | `GET /api/collections/{name}`, `POST /api/collections`, `PATCH /api/collections/{id}` |
| Create user (`setup --create-user`) | `POST /api/collections/users/records` |
| Project CRUD | `GET/POST /api/collections/projects/records`, `GET/PATCH/DELETE /api/collections/projects/records/{id}` |
| Memory CRUD | `GET/POST /api/collections/memories/records`, `GET/PATCH/DELETE /api/collections/memories/records/{id}` |
| Attachment CRUD | `GET/POST /api/collections/attachments/records` (multipart on create), `GET/PATCH/DELETE /api/collections/attachments/records/{id}` (multipart on `--replace`, JSON on metadata update) |
| Protected file token & download | `POST /api/files/token`, `GET /api/files/{collectionId}/{recordId}/{filename}?token=<tok>` |
| Batch mutations (optional) | `POST /api/batch` (used for bulk delete/orphan when enabled; falls back sequentially on `403`/`404`/`405`) |

Queries that do not need total counts (`GetProjectBySlug`, `GetMemories`, `DeleteProjectMemories`, `OrphanProjectMemories`) send `skipTotal=1` to skip the extra `COUNT(DISTINCT id)` SQL query.

Timestamps returned by PocketBase (`"2006-01-02 15:04:05.000Z"`) are parsed and normalized to RFC3339 UTC.

The `Authorization` header sends the raw JWT token (matching PocketBase API conventions).

---

## 4. Configuration & Authentication

### Global Config File

Path precedence:
1. `--config <path>`
2. `MIA_CONFIG`
3. `$XDG_CONFIG_HOME/mia/config.yaml`
4. `~/.config/mia/config.yaml`

Schema (written atomically with directory mode `0700` and file mode `0600`):

```yaml
url: https://pb.example.com
token: <jwt>
email: agent@example.com
user_id: <id>
write_output: compact # optional: "compact" (default) or "full"
```

Passwords are **never** written to disk.

### Environment Variables

| Variable | Purpose |
| --- | --- |
| `MIA_CONFIG` | Override config file path |
| `MIA_URL` | Override PocketBase server URL |
| `MIA_TOKEN` | Override JWT token (bypasses disk write on refresh) |
| `MIA_PROJECT` | Override active project slug |
| `MIA_WRITE_OUTPUT` | Override write command text output mode (`compact` or `full`) |
| `MIA_EMAIL` | Default login email / headless re-auth email |
| `MIA_PASSWORD` | Headless login / re-auth password (never saved) |
| `MIA_SUPERUSER_EMAIL` | Superuser email for `mia setup` |
| `MIA_SUPERUSER_PASSWORD` | Superuser password for `mia setup` |

### Token Lifecycle & Auto-Refresh

1. When using a token from `config.yaml` and its `exp` claim is valid with `< 24h` remaining, `mia` calls `POST /api/collections/users/auth-refresh` automatically and persists the refreshed JWT back to `config.yaml`.
2. If the token is missing or expired (or PocketBase returns `401`):
   - If both `MIA_EMAIL` and `MIA_PASSWORD` are set, `mia` performs headless re-login once and retries the request (saving the new JWT only when not using `MIA_TOKEN`).
   - Otherwise, `mia` fails with **Exit Code `3`** and a hint to run `mia auth login`.

---

## 5. Project & Scope Resolution

Project resolution precedence (no implicit global default):
1. `--project <slug>`
2. `MIA_PROJECT`
3. Nearest `.mia.yaml` walking upward from the current working directory to filesystem root:
   ```yaml
   project: my-app
   ```

### Write Scope (`mia add`)
- Requires a resolved project **OR** `--global`.
- `--project` and `--global` are mutually exclusive (Exit Code `2`).
- Missing scope fails with Exit Code `2`.

### Read Scope (`mia list`, `mia search`)
- Active project only (default when a project resolves).
- `--include-global`: active project **plus** global memories.
- `--global`: global memories only (`project = ''`).
- `--all`: all memories across all projects and global.
- Mutually exclusive:
  - `--all` cannot be combined with `--project`, `--global`, or `--include-global`.
  - `--global` cannot be combined with `--project` or `--include-global`.
- Missing scope fails with Exit Code `2`.

---

## 6. Filter & Search Semantics

- Values embedded in single-quoted PocketBase filter strings escape `\` -> `\\` and `'` -> `\'`.
- Operands used with `~` (LIKE) filters (search tokens and tags) additionally escape SQLite LIKE metacharacters (`\`, `%`, `_`) before filter string escaping so tokens containing `%` or `_` match literally as substrings.
- Scope filters:
  - Project: `project = '<project_id>'`
  - Global: `project = ''`
  - Project + global: `(project = '<project_id>' || project = '')`
  - All: no scope clause
- Tag filters: tags are normalized (trimmed, lowercased, deduplicated) and validated against `^[a-z0-9][a-z0-9._:/-]*$` (1..64 chars, no quotes, backslashes, spaces, or `%`). Each tag generates `tags ~ '"<tag>"'`.
- Search query: whitespace-split tokens preserving `"quoted phrases"`. Each token `t` generates `(title ~ '<esc>' || content ~ '<esc>' || tags ~ '<esc>' || attachments_via_memory.filename ~ '<esc>' || attachments_via_memory.description ~ '<esc>' || attachments_via_memory.source_path ~ '<esc>')`, combined with `&&`.

---

## 7. Command Reference

Global flags: `--json`, `--url`, `--config`, `--timeout` (default `15s`).

### Setup & Auth
- `mia setup [--url <url>] --email <email> [--password <pw> | --password-stdin] [--create-user --user-email <email> --user-password <pw> [--user-name <name>]] [--save-url]`
- `mia config get` (prints the resolved `config.yaml` path, or `{"config_path":"..."}` with `--json`)
- `mia auth login [--url <url>] [--email <email>] [--password <pw> | --password-stdin]`
- `mia auth refresh`
- `mia auth status`
- `mia auth logout`

### Project Binding & Management
- `mia init <slug> [--create] [--name <name>] [--description <desc>] [--force] [--offline]`
- `mia project create <slug> [--name <name>] [--description <desc>] [--full]` (alias: `proj`)
- `mia project list [--page <n>] [--per-page <n>] [--sort <expr>]`
- `mia project get <slug>`
- `mia project update <slug> [--name <name>] [--description <desc>] [--full]`
- `mia project delete <slug> [--force | --orphan]`
  - Blocks with Exit Code `5` if linked memories exist unless `--force` (delete memories + project) or `--orphan` (set `project = ""` on linked memories, then delete project).

### Memories (root verbs)
- `mia add --title <title> [--content <text> | --file <path|->] [--tag <t>...] [--attach <path>...] [--project <slug> | --global] [--full]`
  - Reads stdin automatically when neither `--content` nor `--file` is set and stdin is not a TTY.
  - Validates all `--attach` files locally before creating the memory; if a remote upload fails after creation, the memory is preserved and the error includes the memory ID and retry hint.
- `mia get <id>... [--raw]`
  - Shows linked attachment metadata in text and JSON output. `--raw` outputs the raw `content` only (single ID required).
- `mia list [--project <slug> | --global | --include-global | --all] [--tag <t>...] [--limit <n>] [--page <n>] [--sort <expr>] [--snippet | --full]`
- `mia search <query> [--project <slug> | --global | --include-global | --all] [--tag <t>...] [--limit <n>] [--page <n>] [--sort <expr>] [--snippet | --full]`
  - Default `list`/`search` omits `content` and attachment details on the wire via PocketBase `fields` parameter (progressive disclosure), displaying only compact file counts (`(1 file)` / `(N files)` in text, `attachment_count` in JSON).
- `mia update <id> [--title <title>] [--content <text> | --file <path|-> | --content-stdin] [--tags <csv>] [--add-tag <t>...] [--remove-tag <t>...] [--attach <path>...] [--replace] [--project <slug> | --global] [--full]`
  - Never auto-reads stdin; only reads stdin when `--file -` or `--content-stdin` is explicitly passed.
  - `--attach` counts as a valid update even without other flags; `--replace` overwrites matching filenames in place.
  - Fails with Exit Code `2` if no update fields are specified.
- `mia delete <id>...` (cascades deletion to linked attachments)
- `mia version`

### Attachments (aliases: `att`, `file`)
- `mia attachment add <mem_id> <path>... [--name <filename>] [--source-path <path>] [--description <desc>] [--replace] [--full]`
  - `--name` and `--source-path` require a single file. Duplicate `filename` fails with Exit Code `5` unless `--replace` is passed (updates in place via `PATCH`, preserving attachment ID).
- `mia attachment list <mem_id> [--page <n>] [--per-page <n>] [--sort <expr>]`
- `mia attachment get [<att_id> | --memory <mem_id>] [-o <file|dir>] [--stdout] [--force]`
  - Single attachment saves to `./<filename>` by default (or `-o <file|dir>`); refuses to overwrite without `--force` (Exit Code `5`). `--stdout` streams raw bytes (cannot be combined with `--memory`, `-o`, `--force`, or `--json`).
  - Batch mode (`--memory <mem_id>`) downloads all attachments into `<dir>/<filename>` (default `.`), pre-checking overwrite conflicts before downloading.
- `mia attachment update <att_id> [--name <filename>] [--source-path <path>] [--description <desc>] [--full]`
  - Edits metadata without re-uploading file bytes (Exit Code `5` on `filename` conflict).
- `mia attachment delete <att_id>...`
  - Deletes one or more attachments (uses `/api/batch` with sequential fallback).

---

## 8. Output Formats

- **Default (text/Markdown)**: compact, low-token representation:
  - Write commands (`add`, `update`, `attachment add/update`, `project create/update`) emit a single-line confirmation by default (`saved memory <id>`, `saved memory <id> (N files)`, `updated memory <id>`, `saved attachment <id>`, `saved N attachments (<id1>, <id2>)`, `updated attachment <id>`, `created project "<slug>"`, `updated project "<slug>"`). Precedence for full text output: `--full` / `--full=false` > `MIA_WRITE_OUTPUT` > `config.yaml` (`write_output: compact|full`) > `compact`.
  - List/search metadata line:
    ```text
    - [mem_id] (proj-slug) Title text [tag1, tag2] 2026-12-20T16:20:00Z
    ```
  - Global memories render scope as `(global)`.
  - `--snippet` appends an indented ~160-char excerpt centered on the first query match.
  - `--full` prints each memory's header + full body separated by `---`.
  - `get <id>` prints a compact Markdown header + `---` + full plain-text content.
- **`--json`**: deterministic `snake_case` JSON on `stdout`. Metadata list/search items omit `content`; write commands always return the full JSON record regardless of `write_output` mode. Errors print `{"error":{"code":"...","message":"...","hint":"..."}}` to `stderr`.
- **`--raw` (`get` single ID)**: writes raw `content` directly to `stdout` without decoration.

---

## 9. Exit Codes

| Code | Meaning |
| --- | --- |
| `0` | Success |
| `1` | Unexpected / general error |
| `2` | Usage or validation error (invalid flags, missing scope, invalid slug/tag/content) |
| `3` | Authentication / authorization error (missing/expired token, invalid login credentials, MFA required, HTTP 401/403) |
| `4` | Resource not found (HTTP 404 or unknown project slug) |
| `5` | Conflict (unique slug violation, project has linked memories, `.mia.yaml` already exists, duplicate attachment filename on same memory, destination file exists on download without `--force`) |
| `6` | Network / server error (connection failure, timeout, HTTP 429 rate limit, HTTP 5xx) |
