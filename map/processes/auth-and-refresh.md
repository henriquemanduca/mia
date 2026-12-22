---
type: process
status: verified
verified_at: 2026-12-22
verified_commit: a53f05e
consumes: [../objects/runtime/config.md, ../objects/runtime/auth-session.md]
produces: [../objects/runtime/auth-session.md, ../objects/runtime/config.md]
description: Load JWT, proactively refresh near-expiry config tokens, and retry 401 via headless env credentials.
---

# auth-and-refresh

Ensures every authenticated CLI command holds a valid PocketBase JWT without prompting or writing passwords to disk.

## Input → Movement → Output

Input is `GlobalOptions` (`--config`, `--url`) plus environment variables (`MIA_TOKEN`, `MIA_EMAIL`, `MIA_PASSWORD`) and `config.yaml`. `App.newAuthenticatedClient` merges precedence, constructs `PBClient`, validates/refreshes the JWT locally via `EnsureAuth`, and arms single-shot 401 headless retry on every JSON or multipart call. Output is an authenticated `PBClient` and, when a config-sourced token was refreshed or re-issued, an atomically rewritten `config.yaml` (`0600`).

## Why this shape

Short-lived CLI invocations cannot keep background refresh loops, and `MIA_TOKEN` overrides in CI must never clobber a developer's `config.yaml`. Checking `exp` locally avoids an extra network call on every command while still recovering automatically from expired or revoked tokens when `MIA_EMAIL`/`MIA_PASSWORD` are configured.

## Steps

1. Merge `--config`, `MIA_CONFIG`, XDG `config.yaml`, `MIA_URL`, `--url`, `MIA_TOKEN`, `MIA_EMAIL`, and `MIA_PASSWORD` via `Store.Effective` (`internal/config/config.go:167-209`).
2. Wire `PBClient` with `WithToken`, `WithEnvCredentials`, and `WithTokenUpdater` (`internal/cli/app.go:159-187`).
3. Call `Client.EnsureAuth(ctx)` (`internal/cli/app.go:189-203`, `internal/pocketbase/auth.go:147-188`):
   - Missing or expired token → `loginWithEnvCredentials` if `MIA_EMAIL` + `MIA_PASSWORD` are set, else `ExitAuth` (`3`).
   - `tokenSource == "config"` + refreshable + `< 24h` to expiry → `AuthRefresh` (`POST /api/collections/{collectionId}/auth-refresh`) and persist via `onTokenUpdate`.
4. During HTTP execution (`doRawJSONWithRetry` / `doMultipartWithRetry`), if PocketBase returns `401` with `allowReauth == true` and env credentials exist, call `loginWithEnvCredentials` once and retry the request (`internal/pocketbase/client.go:283-287`, `323-399`).
5. Never write to `config.yaml` when `tokenSource == "env"` (`internal/pocketbase/auth.go:195-199`).

## If you change this

- **Hits:** `internal/pocketbase/auth.go`, `internal/pocketbase/client.go` (retry paths), `internal/config/config.go` (`Effective`, `Save`), `internal/cli/app.go`, `internal/cli/auth.go`
- **Does not hit:** [PBSchema](../objects/surfaces/pb-schema.md) or [Scope](../objects/core/scope.md)

## Surfaces

| Surface | Role |
| --- | --- |
| `mia auth login / refresh / status / logout` | explicit session management (`internal/cli/auth.go`) |
| All authenticated commands | run `App.newAuthenticatedClient` before any PocketBase call |

## See

- Objects: [Config](../objects/runtime/config.md), [AuthSession](../objects/runtime/auth-session.md), [PBClient](../objects/runtime/pb-client.md), [AppError](../objects/runtime/app-error.md)
- Source: [internal/pocketbase/auth.go](../../internal/pocketbase/auth.go)
