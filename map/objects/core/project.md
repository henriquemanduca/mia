---
type: object
cluster: core
universe: live
status: verified
verified_at: 2026-12-22
verified_commit: a53f05e
entity: internal/domain/models.go
description: Project namespace record identified by a unique slug in PocketBase.
---

# Project

A named namespace for project-scoped memories (`projects` collection / `domain.Project`), addressed externally by its unique lowercase `slug` and linked internally by PocketBase record `id`.

## Why this shape

Users and `.mia.yaml` reference human-readable slugs (`my-app`), while PocketBase relations store opaque record IDs (`pbc_miaprojects`). `MemoryCount` is an optional `*int` so list queries stay cheap while `mia project get` can report exact counts. `cascadeDelete: false` on `memories.project` prevents accidental mass deletion.

## Shape

- Model: `domain.Project` (`ID`, `Slug`, `Name`, `Description`, `Created`, `Updated`, `MemoryCount *int`) — `internal/domain/models.go:38-46`
- Validation: `MaxSlugLength = 64`, `slugRegex = ^[a-z0-9]+(?:-[a-z0-9]+)*$`, `MaxNameRunes = 120`, `MaxDescriptionRunes = 1000` — `internal/domain/validate.go:11-36`, `39-53`, `80-93`
- Wire & CRUD: `pbProjectRecord.toDomain()`, `GetProjectBySlug`, `CountProjectMemories`, `DeleteProjectMemories`, `OrphanProjectMemories` — `internal/pocketbase/projects.go:28-310`

## Connected to

- **owns:** [Memory](memory.md) (non-cascading relation; deletion requires `--force` or `--orphan`)
- **owned-by:** none (top-level tenant record)
- **joins:** [Scope](scope.md) (resolved via slug), [Config](../runtime/config.md) (`.mia.yaml` stores `project: <slug>`), [PBSchema](../surfaces/pb-schema.md)
- **looks-like-but-is-not:** `.mia.yaml` (`config.ProjectFile`) — the local directory binding file, not the remote PocketBase record

## If you change this

- **Hits:** `internal/domain/validate.go`, `internal/config/project_file.go` (slug validation), `internal/pocketbase/projects.go`, `internal/cli/project.go`, `internal/cli/init.go`, `internal/output/formatter.go` (`WriteProject*`), [PBSchema](../surfaces/pb-schema.md)
- **Does not hit:** [Attachment](attachment.md) (attachments belong to memories, never directly to projects)

## Surfaces

| Surface | Role |
| --- | --- |
| `mia project create/list/get/update/delete` | reads and writes (`internal/cli/project.go`) |
| `mia init <slug>` | validates/creates project and writes `.mia.yaml` (`internal/cli/init.go`) |
| PocketBase `projects` (`pbc_miaprojects`) | persisted storage (`schema/pb_schema.json:2-51`) |

## See

- Source: [internal/domain/models.go](../../../internal/domain/models.go)
- Spec: [docs/spec.md](../../../docs/spec.md)
