# Agent Guide

## Design spec freshness

Before invoking `superpowers:writing-plans`, or after any context compaction or user mention
that the design spec was edited, **re-read the design spec from disk**:

`docs/superpowers/specs/2026-06-14-mattermost-socket-mode-design.md`

Treat the on-disk file as authoritative over session memory, compaction summaries, or prior
turns. Do not draft or revise implementation plans from a stale mental model of the spec.
