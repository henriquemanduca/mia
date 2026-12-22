---
type: object
cluster: core
universe: live
status: verified
verified_at: 2026-12-22
verified_commit: a53f05e
entity: internal/domain/models.go
description: Plain-text memory record scoped to a project or global, with tags and optional attachments.
---

# Memory

A durable plain-text note stored in PocketBase (`memories` collection / `domain.Memory`), either bound to one project or global (`ProjectID == ""`).

## Why this shape

`Content` is a `*string` (not `string`) so progressive-disclosure queries (`mia list`, `mia search`) can omit `content` on the wire via PocketBase's `fields` parameter and serialize JSON without an empty body field. `AttachmentCount` is separated from `Attachments` for the same reason: list views show counts without expanding attachment metadata.

## Shape

- Model: `domain.Memory` (`ID`, `ProjectID`, `ProjectSlug`, `Title`, `Content *string`, `Tags []string`, `AttachmentCount`, `Attachments []Attachment`, `Created`, `Updated`, `Snippet`) — `internal/domain/models.go:73-85`
- Helpers: `ScopeLabel()` returns `ProjectSlug`, `"global"`, or `ProjectID` — `internal/domain/models.go:88-96`; `ContentValue()` dereferences `Content` safely — `internal/domain/models.go:99-104`
- Validation limits: `MaxTitleRunes = 255`, `MaxContentBytes = 1048576` (1 MiB), `MaxTagLength = 64`, `tagRegex = ^[a-z0-9][a-z0-9._:/-]*$` — `internal/domain/validate.go:11-36`, `56-77`, `167-194`
- Wire mapping: `pbMemoryRecord.toDomain(includeContent, includeAttachments)` — `internal/pocketbase/memories.go:22-78`

## Connected to

- **owns:** [Attachment](attachment.md) (cascade delete in PocketBase)
- **owned-by:** [Project](project.md) (optional relation; `project = ""` means global)
- **joins:** [Scope](scope.md) (filters reads/writes), [PBClient](../runtime/pb-client.md), [Formatter](../surfaces/formatter.md)
- **looks-like-but-is-not:** [Attachment](attachment.md) (binary/file payload linked to a memory, not inline text)

## If you change this

- **Hits:** `internal/domain/validate.go`, `internal/pocketbase/memories.go` (`pbMemoryRecord`, `fields` projection), `internal/pocketbase/filter.go` (`BuildMemoryFilter`), `internal/output/formatter.go` (`WriteMemory*`), `internal/cli/memory.go`, [PBSchema](../surfaces/pb-schema.md)
- **Does not hit:** [Config](../runtime/config.md) or [AuthSession](../runtime/auth-session.md)

## Surfaces

| Surface | Role |
| --- | --- |
| `mia add / get / list / search / update / delete` | reads and writes (`internal/cli/memory.go`) |
| PocketBase `memories` (`pbc_miamemories`) | persisted storage (`schema/pb_schema.json:52-104`) |
| `SKILL.md` (`~/.agents/skills/mia/SKILL.md`) | external agent workflow contract |

## See

- Source: [internal/domain/models.go](../../../internal/domain/models.go)
- Spec: [docs/spec.md](../../../docs/spec.md)
