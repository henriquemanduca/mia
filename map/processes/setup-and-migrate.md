---
type: process
status: verified
verified_at: 2026-12-22
verified_commit: a53f05e
consumes: [../objects/surfaces/pb-schema.md, ../objects/runtime/pb-client.md, ../objects/runtime/config.md]
produces: [../objects/surfaces/pb-schema.md, ../objects/runtime/config.md]
description: Authenticate as PocketBase superuser, idempotently create or migrate collections, and optionally create a user or save URL.
---

# setup-and-migrate

Bootstraps a fresh PocketBase instance or migrates an existing one idempotently to the canonical `mia` schema (`projects`, `memories`, `attachments`).

## Input → Movement → Output

Input is a PocketBase URL, superuser credentials (`--email`, `--password` / `--password-stdin` / `MIA_SUPERUSER_*`), and optional `--create-user` / `--save-url` flags. `Client.Setup` authenticates transiently against `_superusers`, ensures `projects`, `memories`, and `attachments` in dependency order (creating missing ones or merging missing fields/rules/indexes into existing ones while preserving field IDs and custom fields), optionally creates a `users` record, and saves only the server URL if `--save-url` is set. Output is a `domain.SetupReport` (`verified`, `exists`, `created`, or `updated` per collection).

## Why this shape

Superuser credentials are never saved to `config.yaml` and are passed only as `explicitToken` (`authModeExplicitToken`) so normal user tokens remain isolated. `mergeCollectionSchema` preserves existing PocketBase field IDs and extra user-defined fields so re-running `mia setup` on an upgraded binary is safe and idempotent.

## Steps

1. Read superuser email/password (`ReadPassword` with `MIA_SUPERUSER_PASSWORD` fallback) and construct an unauthenticated `PBClient` (`internal/cli/setup.go:13-99`, `internal/cli/input.go:103-127`).
2. Authenticate against `_superusers` via `AuthWithPassword(ctx, "_superusers", ...)` (`internal/pocketbase/setup.go:159-170`, `internal/pocketbase/auth.go:76-112`).
3. Ensure `projects`, then resolve its actual `collectionId` to build `CanonicalCollectionsWithIDs` for `memories`, then resolve `memories`'s `collectionId` for `attachments` (`internal/pocketbase/setup.go:75-156`, `172-215`).
4. For each collection, `ensureCollection` fetches existing raw JSON (`GET /api/collections/{name}`), creates if `404` (`POST /api/collections`), or diffs via `mergeCollectionSchema` and patches only when needed (`PATCH /api/collections/{id}`) (`internal/pocketbase/setup.go:245-432`).
5. Optionally create a regular user in `users` (`--create-user`) and/or save `url` to `config.yaml` (`--save-url`) without saving superuser credentials (`internal/pocketbase/setup.go:217-237`, `internal/cli/setup.go:75-91`).

## If you change this

- **Hits:** `internal/pocketbase/setup.go`, `schema/pb_schema.json` (must stay in lockstep), `internal/cli/setup.go`, `internal/domain/models.go` (`SetupReport`, `CollectionStatus`), `internal/output/formatter.go` (`WriteSetupReport`)
- **Does not hit:** [Scope](../objects/core/scope.md) or [AuthSession](../objects/runtime/auth-session.md) (user token refresh)

## Surfaces

| Surface | Role |
| --- | --- |
| `mia setup` | one-time bootstrap and idempotent schema migration (`internal/cli/setup.go`) |
| `schema/pb_schema.json` | manual Admin UI import equivalent |

## See

- Objects: [PBSchema](../objects/surfaces/pb-schema.md), [PBClient](../objects/runtime/pb-client.md), [Config](../objects/runtime/config.md)
- Source: [internal/pocketbase/setup.go](../../internal/pocketbase/setup.go)
