# System Map — Context & Rules

This folder is an ICM **System map** for the `mia` repository. Its job is to let a cold agent answer *"what is X?"* and *"what else moves if I change X?"* in two hops without slurping the codebase.

## How to walk

1. Start at [AGENTS.md](AGENTS.md) (or the repo root [../AGENTS.md](../AGENTS.md)).
2. Jump to [objects/CONTEXT.md](objects/CONTEXT.md), then the cluster's `_index.md`, then the single card you need.
3. Follow the card's `See` link to the owning source file before editing code.
4. Keep any single load (entry + hub + card + source) under ~8,000 tokens.

## Universes

| Universe | Meaning |
| --- | --- |
| `live` | In force. Implement and cite against these. |
| `leftover` | Still present, no longer the main path. Touch only if that path is in scope. |
| `ghost` | Named or documented, not wired. Do not implement against these. |

## Verification rules

- `status: stub` means frontmatter + heading only; not yet audited against source.
- `status: verified` requires `verified_at` (date), `verified_commit` (short SHA), and exact `path:line` citations in the card body.
- If a comment or doc disagrees with code, the code wins and the card notes the drift.
- Never edit `_index.md` by hand; regenerate with:
  ```bash
  python3 -I map/_tools/index.py objects/core objects/runtime objects/surfaces processes
  ```
- Validate all relative links from the repo root with:
  ```bash
  python3 -I map/_tools/links.py .
  ```

## Current audit progress

- Slice 1 (Catalog & stubs): complete
- Slice 2 (Object cards): complete (11/11 verified at `a53f05e`)
- Slice 3 (Process cards): complete (5/5 verified at `a53f05e`)
- Slice 4 (Change-impact index): complete
- Slice 5 (Re-verify & walk test): complete (`2026-12-22`, commit `a53f05e`)
