---
type: object
cluster: surfaces
universe: live
status: verified
verified_at: 2026-12-22
verified_commit: a53f05e
entity: schema/pb_schema.json
description: PocketBase collections snapshot and setup schema for projects, memories, and attachments.
---

# PBSchema

The PocketBase collection schema defining `projects` (`pbc_miaprojects`), `memories` (`pbc_miamemories`), and `attachments` (`pbc_miaattachments`), maintained in two places: the importable JSON snapshot (`schema/pb_schema.json`) and the Go canonical definitions in `internal/pocketbase/setup.go`.

## Why this shape

Users can bootstrap PocketBase either by importing `schema/pb_schema.json` in the Admin UI or by running `mia setup` (which creates missing collections and idempotently patches existing ones while preserving existing field IDs and custom user fields). Single-tenant access rules restrict all three collections to authenticated `users` records.

## Shape

- Snapshot file: `projects` (`pbc_miaprojects`, unique `idx_projects_slug`), `memories` (`pbc_miamemories`, `content` max `1048576`, `cascadeDelete: false` on `project`), `attachments` (`pbc_miaattachments`, `file` `protected: true` max `26214400`, `cascadeDelete: true` on `memory`, unique `idx_attachments_memory_filename`) — `schema/pb_schema.json:1-183`
- Go canonical mirror: `authRule`, `CanonicalCollections`, `CanonicalCollectionsWithIDs`, `mergeCollectionSchema` — `internal/pocketbase/setup.go:16`, `69-156`, `330-432`
- Runtime container: `Dockerfile` builds PocketBase `PB_VERSION=0.43.3` (`Dockerfile:3`); `docs/spec.md` still refers to `v0.23+` in prose (drift: `Dockerfile` and `README.md` are authoritative for target version)

## Connected to

- **owns:** none (schema definition for remote DB)
- **owned-by:** none
- **joins:** [Project](../core/project.md), [Memory](../core/memory.md), [Attachment](../core/attachment.md), [PBClient](../runtime/pb-client.md) (`Setup`)
- **looks-like-but-is-not:** `internal/domain/validate.go` (client-side Go validation limits; must stay aligned with `pb_schema.json` and `setup.go` field constraints)

## If you change this

- **Hits:** `schema/pb_schema.json`, `internal/pocketbase/setup.go` (`CanonicalCollectionsWithIDs` must stay in lockstep with the JSON snapshot), `internal/domain/validate.go` (limits/regexes), `internal/pocketbase/{projects,memories,attachments}.go`
- **Does not hit:** [Config](../runtime/config.md) or [Scope](../core/scope.md)

## Surfaces

| Surface | Role |
| --- | --- |
| PocketBase Admin UI | imports `schema/pb_schema.json` directly |
| `mia setup` | applies `CanonicalCollectionsWithIDs` idempotently via superuser API (`internal/cli/setup.go`) |

## See

- Source: [schema/pb_schema.json](../../../schema/pb_schema.json)
- Spec: [docs/spec.md](../../../docs/spec.md)
