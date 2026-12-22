---
type: object
cluster: runtime
universe: live
status: verified
verified_at: 2026-12-22
verified_commit: a53f05e
entity: internal/pocketbase/auth.go
description: PocketBase JWT user session, expiry decoding, auto-refresh, and headless re-login state.
---

# AuthSession

An authenticated PocketBase user session (`domain.AuthSession`) and its unverified JWT claim view (`pocketbase.JWTClaims`) used for expiry checks, proactive refresh, and headless re-authentication.

## Why this shape

PocketBase JWTs carry `exp`, `collectionId`, and `refreshable` in their payload. Decoding those claims locally avoids an extra network roundtrip on every CLI invocation while enabling proactive refresh (`< 24h` remaining) and headless re-login (`MIA_EMAIL` + `MIA_PASSWORD`) without ever saving passwords or overwriting `MIA_TOKEN` env overrides on disk.

## Shape

- Domain model: `domain.AuthSession` (`Token`, `UserID`, `Email`, `ExpiresAt`) — `internal/domain/models.go:116-121`
- Claims parser: `JWTClaims`, `ParseJWTClaims`, `ParseJWTExpiry` (base64url decode of payload segment, no signature verification) — `internal/pocketbase/auth.go:24-73`
- Operations: `AuthWithPassword` (`users` or `_superusers`), `AuthRefresh` (uses JWT `collectionId` claim, falls back to `"users"`), `EnsureAuth` (auto-refresh when `tokenSource == "config"`, refreshable, and within `refreshWindow`) — `internal/pocketbase/auth.go:76-188`
- Token persistence hook: `onTokenUpdate` callback wired in `App.newClient` (skipped when `tokenSource == "env"`) — `internal/cli/app.go:159-178`, `internal/pocketbase/auth.go:195-199`

## Connected to

- **owns:** none
- **owned-by:** [PBClient](pb-client.md)
- **joins:** [Config](config.md) (loads/saves JWT), [AppError](app-error.md) (`ExitAuth = 3`)
- **looks-like-but-is-not:** PocketBase file download token (`GetFileToken` in `internal/pocketbase/attachments.go:386-398`), which is a short-lived ephemeral token for `/api/files/...`, never persisted

## If you change this

- **Hits:** `internal/pocketbase/auth.go`, `internal/pocketbase/client.go` (`doJSONWithRetry` 401 retry), `internal/cli/app.go` (`newClient`, `newAuthenticatedClient`), `internal/cli/auth.go`, `internal/output/formatter.go` (`AuthStatusView`)
- **Does not hit:** [Memory](../core/memory.md), [Project](../core/project.md), or [Scope](../core/scope.md)

## Surfaces

| Surface | Role |
| --- | --- |
| `mia auth login / refresh / status / logout` | manages session directly (`internal/cli/auth.go`) |
| Every authenticated command | calls `App.newAuthenticatedClient` → `Client.EnsureAuth` (`internal/cli/app.go:189-203`) |

## See

- Source: [internal/pocketbase/auth.go](../../../internal/pocketbase/auth.go)
- Spec: [docs/spec.md](../../../docs/spec.md)
