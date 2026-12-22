---
type: object
cluster: core
universe: live
status: verified
verified_at: 2026-12-22
verified_commit: a53f05e
entity: internal/domain/models.go
description: Protected file attachment linked to a single memory with unique filename per memory.
---

# Attachment

A protected file record linked to one memory (`attachments` collection / `domain.Attachment`, CLI aliases `att` and `file`), up to 25 MiB of any MIME type.

## Why this shape

`Filename` (user-facing safe basename, unique per memory) is kept separate from `StoredFile` (`json:"-"`, PocketBase's randomized storage name) and `CollectionID` (`json:"-"`) so users address files deterministically while PocketBase serves protected blobs via `/api/files/{collectionId}/{recordId}/{storedFile}?token=<tok>`. `DownloadResult` models local disk write outcomes separately from remote metadata.

## Shape

- Models: `domain.Attachment` — `internal/domain/models.go:49-61`; `domain.DownloadResult` — `internal/domain/models.go:64-71`
- Validation: `MaxAttachmentBytes = 26214400` (25 MiB), `MaxFilenameRunes = 255` (no `/`, `\`, control chars, `.`, `..`), `MaxSourcePathRunes = 1024` (relative, no `..` traversal), `MaxAttachmentDescriptionRunes = 500` — `internal/domain/validate.go:24-31`, `96-164`
- Wire & transfer: `buildAttachmentMultipart`, `CreateAttachment`, `ReplaceAttachment`, `FindAttachmentByFilename`, `GetFileToken`, `DownloadAttachment` — `internal/pocketbase/attachments.go:84-426`

## Connected to

- **owns:** none
- **owned-by:** [Memory](memory.md) (`cascadeDelete: true` in PocketBase)
- **joins:** [PBClient](../runtime/pb-client.md), [Formatter](../surfaces/formatter.md), [PBSchema](../surfaces/pb-schema.md)
- **looks-like-but-is-not:** `Memory.Content` (inline UTF-8 text limited to 1 MiB vs. binary/any-MIME protected file up to 25 MiB)

## If you change this

- **Hits:** `internal/domain/validate.go`, `internal/pocketbase/attachments.go`, `internal/pocketbase/memories.go` (`attachments_via_memory` expansion/search), `internal/pocketbase/filter.go`, `internal/cli/attachment.go`, `internal/cli/memory.go` (`--attach`, `--replace`), `internal/output/formatter.go`, [PBSchema](../surfaces/pb-schema.md)
- **Does not hit:** [Project](project.md) or [Scope](scope.md) (attachments inherit scope through their parent memory)

## Surfaces

| Surface | Role |
| --- | --- |
| `mia attachment add/list/get/update/delete` (`att`, `file`) | reads and writes (`internal/cli/attachment.go`) |
| `mia add --attach`, `mia update --attach --replace` | writes during memory mutations (`internal/cli/memory.go`) |
| PocketBase `attachments` (`pbc_miaattachments`) | persisted metadata + protected file storage (`schema/pb_schema.json:105-182`) |

## See

- Source: [internal/domain/models.go](../../../internal/domain/models.go)
- Spec: [docs/spec.md](../../../docs/spec.md)
