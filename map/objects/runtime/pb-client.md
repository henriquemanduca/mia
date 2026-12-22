---
type: object
cluster: runtime
universe: live
status: verified
verified_at: 2026-12-22
verified_commit: a53f05e
entity: internal/pocketbase/client.go
description: net/http PocketBase REST client with bounded timeouts, filters, batching, and CRUD methods.
---

# PBClient

The pure `net/http` PocketBase REST API client (`pocketbase.Client`) handling auth headers, 401 headless retry, filter escaping, `/api/batch` with sequential fallback, and all collection CRUD.

## Why this shape

Zero external HTTP SDK dependencies keep the binary small and error mapping deterministic (`mapHTTPStatus` maps PocketBase JSON errors directly to `domain.AppError` exit codes `2..6`). Functional options (`WithHTTPClient`, `WithClock`, `WithTokenUpdater`, `WithRefreshWindow`) make all auth/retry/batch behavior unit-testable with `httptest`.

## Shape

- Struct & defaults: `Client` (`baseURL`, `httpClient`, `timeout`, `token`, `tokenSource`, `envEmail`, `envPassword`, `onTokenUpdate`, `now`, `refreshWindow`, `batchDisabled atomic.Bool`), `DefaultTimeout = 15s`, `DefaultRefreshWindow = 24h`, `pbTimeLayout = "2006-01-02 15:04:05.000Z"` — `internal/pocketbase/client.go:20-41`
- Constructor & options: `NewClient(baseURL, opts...)` validates `http://` or `https://` — `internal/pocketbase/client.go:43-159`
- Query/filter helpers: `EscapeFilterValue`, `EscapeLikeFilterValue` (escapes `\`, `%`, `_`), `TokenizeQuery`, `BuildMemoryFilter` — `internal/pocketbase/filter.go:11-97`
- Batching: `doBatch` posts to `/api/batch` and flips `batchDisabled` on `403`/`404`/`405` so callers fall back sequentially — `internal/pocketbase/batch.go:15-117`
- Resource modules: `projects.go`, `memories.go`, `attachments.go`, `setup.go`, `auth.go`

## Connected to

- **owns:** [AuthSession](auth-session.md) (in-memory token + refresh state)
- **owned-by:** [CLIApp](../surfaces/cli-app.md) (constructed per command invocation)
- **joins:** [Memory](../core/memory.md), [Project](../core/project.md), [Attachment](../core/attachment.md), [AppError](app-error.md), [PBSchema](../surfaces/pb-schema.md)
- **looks-like-but-is-not:** `config.Store` (local filesystem persistence; `PBClient` never reads/writes disk directly, delegating token saves to `onTokenUpdate`)

## If you change this

- **Hits:** `internal/pocketbase/{client,auth,batch,filter,projects,memories,attachments,setup}.go`, `internal/cli/app.go` (`newClient`), `internal/pocketbase/client_test.go`
- **Does not hit:** [Formatter](../surfaces/formatter.md) (except `ExtractSnippet` uses `pocketbase.TokenizeQuery` — `internal/output/formatter.go:11`)

## Surfaces

| Surface | Role |
| --- | --- |
| All network CLI commands | invoke `PBClient` methods via `App.newAuthenticatedClient` or `App.newClient` |
| External PocketBase server (`v0.43+`, `Dockerfile`: `0.43.3`) | REST target over HTTP(S) |

## See

- Source: [internal/pocketbase/client.go](../../../internal/pocketbase/client.go)
- Spec: [docs/spec.md](../../../docs/spec.md)
