# Agent Guide

## Repository status

This repo is **spec-only** until implementation begins. Do not add Go plugin code,
scaffold packages, or run implementation tasks until an approved plan exists under
`docs/superpowers/plans/` and the user explicitly asks to implement it.

## Documentation map

| Artifact | Path |
|---|---|
| Design spec (authoritative) | `docs/superpowers/specs/2026-06-14-mattermost-socket-mode-design.md` |
| Implementation plan | `docs/superpowers/plans/2026-06-14-level-1-implementation.md` |

The earlier bootstrap file `docs/spec.md` was consolidated into the Superpowers design
spec. Do not search for or recreate `docs/spec.md`.

## Superpowers workflow

Follow this sequence for new design or implementation work:

1. **Brainstorm** (`superpowers:brainstorming`) — refine requirements; get user approval
   on the design before writing the spec.
2. **Design spec** — write or update the approved design under `docs/superpowers/specs/`.
3. **Writing plans** (`superpowers:writing-plans`) — after spec approval, create an
   implementation plan under `docs/superpowers/plans/` using the naming pattern
   `YYYY-MM-DD-<scope>-implementation.md`.
4. **Executing plans** (`superpowers:executing-plans` or `superpowers:subagent-driven-development`)
   — only after the user approves the plan; use an isolated git worktree when the skill
   requires it.

No Go implementation until step 4 is explicitly requested.

## Architecture defaults (Level 1)

The approved Level 1 layout follows **ports and adapters** (*Go with the Domain*):

```
server/
  domain/      # pure types, interfaces, signing — no framework imports
  app/         # application services; orchestrates domain + outbound ports
  ports/       # inbound/outbound port interfaces
  adapters/    # Mattermost, KV, HTTP client implementations
  plugin/      # Mattermost plugin lifecycle and composition root
```

Dependency rule: `domain` must not import `app`, `ports`, `adapters`, or `plugin`.
`app` depends on `domain` and port interfaces only. Adapters implement ports.

## Design spec freshness

Before invoking `superpowers:writing-plans`, or after any context compaction or user mention
that the design spec was edited, **re-read the design spec from disk**:

`docs/superpowers/specs/2026-06-14-mattermost-socket-mode-design.md`

Treat the on-disk file as authoritative over session memory, compaction summaries, or prior
turns. Do not draft or revise implementation plans from a stale mental model of the spec.

## Design spec self-review checklist

Before asking the user to review a design spec edit, verify:

- Every referenced domain type is defined with its fields.
- Update/mutation commands list which fields are mutable vs immutable.
- Non-obvious HTTP status mappings (e.g. `ErrNotFound` → 403) include a security rationale.
