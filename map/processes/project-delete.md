---
type: process
status: verified
verified_at: 2026-12-22
verified_commit: a53f05e
consumes: [../objects/core/project.md, ../objects/core/memory.md, ../objects/runtime/pb-client.md]
produces: [../objects/core/project.md, ../objects/core/memory.md]
description: Guard project deletion against linked memories and bulk-delete or orphan memories via /api/batch with sequential fallback.
---

# project-delete

Safely deletes a project while preventing accidental loss of linked memories, accelerating bulk cleanup through PocketBase's optional Batch API.

## Input → Movement → Output

Input is a project `<slug>` and optional mutually exclusive `--force` or `--orphan` flags. The command resolves the project, counts linked memories, blocks with `ExitConflict` (`5`) if any exist without a strategy flag, otherwise deletes (`--force`) or detaches to global (`--orphan`) all linked memories in chunks using `/api/batch` (falling back sequentially if Batch API is disabled), and finally deletes the project record. Output is a confirmation `ActionResult`.

## Why this shape

`memories.project` uses `cascadeDelete: false` in `pb_schema.json`, so PocketBase refuses to silently wipe memories when a project is deleted. PocketBase's `/api/batch` is disabled by default in fresh servers; `doBatch` detects `403`/`404`/`405`, flips `Client.batchDisabled` atomically, and falls back to sequential requests transparently.

## Steps

1. Reject `--force` + `--orphan` together with `ExitUsage` (`2`) (`internal/cli/project.go:157-159`).
2. Look up project by slug (`GetProjectBySlug`, `skipTotal=1`) and count linked memories (`CountProjectMemories`) (`internal/cli/project.go:164-171`, `internal/pocketbase/projects.go:114-180`).
3. If `count > 0`:
   - neither flag → return `ExitConflict` (`5`) with hint (`internal/cli/project.go:188-192`).
   - `--force` → `DeleteProjectMemories` (cascades to each memory's attachments in PocketBase) (`internal/pocketbase/projects.go:189-247`).
   - `--orphan` → `OrphanProjectMemories` (patches `project = ""` on each memory) (`internal/pocketbase/projects.go:250-310`).
4. Both bulk helpers attempt chunked `doBatch` (`POST /api/batch`) and fall back sequentially if `batchDisabled` or `403`/`404`/`405` (`internal/pocketbase/batch.go:33-117`).
5. Delete the project via `DeleteProject` (`DELETE /api/collections/projects/records/{id}`) and emit `ActionResult` (`internal/cli/project.go:195-198`, `internal/pocketbase/projects.go:183-186`).

## If you change this

- **Hits:** `internal/cli/project.go`, `internal/pocketbase/projects.go`, `internal/pocketbase/batch.go`, [PBSchema](../objects/surfaces/pb-schema.md) (`cascadeDelete: false`)
- **Does not hit:** [Config](../objects/runtime/config.md) (`.mia.yaml` in local repos is not automatically deleted)

## Surfaces

| Surface | Role |
| --- | --- |
| `mia project delete <slug> [--force \| --orphan]` | CLI entry (`internal/cli/project.go:147-205`) |
| `docker-compose.yaml` | documents optional PocketBase Batch API setting |

## See

- Objects: [Project](../objects/core/project.md), [Memory](../objects/core/memory.md), [PBClient](../objects/runtime/pb-client.md), [AppError](../objects/runtime/app-error.md)
- Source: [internal/cli/project.go](../../internal/cli/project.go)
