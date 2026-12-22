---
type: process
status: verified
verified_at: 2026-12-22
verified_commit: a53f05e
consumes: [../objects/core/attachment.md, ../objects/core/memory.md, ../objects/runtime/pb-client.md]
produces: [../objects/core/attachment.md]
description: Pre-validate local files, upload or --replace via multipart, and download protected blobs using ephemeral file tokens.
---

# attachment-transfer

Handles uploading local files as protected PocketBase attachments and downloading them back safely to disk or `--stdout`.

## Input → Movement → Output

Input is one or more local file paths (on upload) or an attachment ID / `--memory <mem_id>` (on download). Uploads validate every file locally (size ≤ 25 MiB, safe basename, relative `source_path`, MIME detection) before sending multipart requests, supporting in-place `--replace` (`PATCH`) to preserve attachment IDs. Downloads request a short-lived `/api/files/token`, pre-check destination overwrite conflicts unless `--force`, and write atomically via temp file + rename (or stream raw bytes to `--stdout`). Output is `domain.Attachment` metadata or `domain.DownloadResult` files on disk.

## Why this shape

Pre-validating all local files before creating a memory or uploading avoids half-failed state; when a remote upload still fails after `mia add` created the memory, the memory is kept and the error prints its ID with a retry hint. Protected files require `POST /api/files/token` because PocketBase does not accept the user auth JWT directly on `/api/files/...` downloads.

## Steps

1. Prepare and validate local files via `prepareAttachments` (`ResolveSourcePath` relative to `.mia.yaml` or `cwd`, `detectMimeType`, `ValidateFilename`, `ValidateAttachmentSize`) (`internal/cli/attachment.go:40-163`).
2. Upload each prepared file via `uploadPreparedAttachment`: if `--replace`, look up existing record with `FindAttachmentByFilename` and call `ReplaceAttachment` (`PATCH` multipart, preserving ID); otherwise `CreateAttachment` (`POST` multipart; duplicate filename returns `ExitConflict`) (`internal/cli/attachment.go:165-199`, `internal/pocketbase/attachments.go:84-227`).
3. For downloads (`mia attachment get`), resolve destination paths (`resolveSingleDownloadPath`) and pre-check existing files (failing with `ExitConflict` unless `--force`) before network transfer (`internal/cli/attachment.go:324-492`).
4. Fetch ephemeral token via `GetFileToken` (`POST /api/files/token`) (`internal/pocketbase/attachments.go:386-398`).
5. Stream `/api/files/{collectionId}/{recordId}/{storedFile}?token=<tok>` via `DownloadAttachment` into `downloadToFileAtomic` (or directly to `app.Out` for `--stdout`) (`internal/pocketbase/attachments.go:401-426`, `internal/cli/attachment.go:494-523`).

## If you change this

- **Hits:** `internal/cli/attachment.go`, `internal/cli/memory.go` (`--attach` / `--replace`), `internal/pocketbase/attachments.go`, `internal/domain/validate.go`, `internal/output/formatter.go`
- **Does not hit:** [Project](../objects/core/project.md) or [Scope](../objects/core/scope.md)

## Surfaces

| Surface | Role |
| --- | --- |
| `mia attachment add/list/get/update/delete` (`att`, `file`) | direct attachment commands (`internal/cli/attachment.go`) |
| `mia add --attach`, `mia update --attach --replace` | inline attachment uploads (`internal/cli/memory.go`) |

## See

- Objects: [Attachment](../objects/core/attachment.md), [Memory](../objects/core/memory.md), [PBClient](../objects/runtime/pb-client.md), [PBSchema](../objects/surfaces/pb-schema.md)
- Source: [internal/cli/attachment.go](../../internal/cli/attachment.go)
