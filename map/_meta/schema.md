# System Map Schema

Closed schema for all cards under `map/`.

## Naming

- File names: `kebab-case.md` (e.g. `auth-session.md`, `pb-client.md`).
- Generated indexes: `_index.md` (never hand-edited; built by `map/_tools/index.py`).

## Node types

Only two card types are allowed:

### `type: object` (under `map/objects/<cluster>/`)

Required frontmatter:
- `type: object`
- `cluster`: one of `core`, `runtime`, `surfaces`
- `universe`: `live` | `leftover` | `ghost`
- `status`: `stub` | `verified` | `stale`
- `entity`: repo-relative path to the owning source file
- `description`: one-line summary (rendered by `_tools/index.py`)
- When `status: verified`: also `verified_at` (`YYYY-MM-DD`) and `verified_commit` (short git SHA)

Required sections (from `map/_templates/object.md`):
1. One-sentence definition (stating product name and code/file name if they differ)
2. `## Why this shape`
3. `## Shape` (with `path:line` citations)
4. `## Connected to` (`owns`, `owned-by`, `joins`, `looks-like-but-is-not`)
5. `## If you change this` (`Hits`, `Does not hit` — first-order only)
6. `## Surfaces` (who reads/writes)
7. `## See` (source file + at most one as-built doc)

### `type: process` (under `map/processes/`)

Required frontmatter:
- `type: process`
- `status`: `stub` | `verified` | `stale`
- `consumes`: list of relative `.md` links to object cards
- `produces`: list of relative `.md` links to object cards
- `description`: one-line summary
- When `status: verified`: also `verified_at` and `verified_commit`

Required sections (from `map/_templates/process.md`):
`Input → Movement → Output`, `Why this shape`, `Steps` (with `path:line` citations), `If you change this`, `Surfaces`, `See`.
