# 0011. Run the opencode hook modules in Pi through one adapter

**Date**: 2026-12-16
**Status**: Accepted
**Deciders**: Alexandro Cu (spec owner)

---

## Context

devexp's guards exist twice already: shell scripts for Claude Code (which Kimi runs through `hooks/kimi/adapter.sh`) and ESM modules for opencode. Pi runs hooks as JS/TS extensions in its own Node process, and its `tool_call` event can block a call. Its built-in tool names (`bash`, `read`, `write`, `edit`) are opencode's; its argument names are not (`path` where opencode has `filePath`, `edits[].newText` where opencode has `newString`).

## Decision

Pi runs the opencode modules unchanged, composed by one entry, `hooks/pi/devexp-extension.js`, installed as `<root>/extensions/devexp.js` with the modules in `<root>/extensions/devexp/` — the opencode plugin's layout. The entry adapts `tool_call` to `tool.execute.before` (a throw blocks the call with its message) and a successful `write`/`edit` `tool_result` to `file.edited`, reshaping Pi's arguments first, and fails closed exactly as `devexp-plugin.js` does. The opencode plugin installer is parameterised by a plugin kind, so Pi uses its ownership, symlink and removal rules.

## Consequences

### Positive
- One set of guard logic for two CLIs; a fix to a module fixes both.
- No process spawn per tool call.
- The install and removal code is the opencode code, not a copy.
- Verified on Pi 1.10.0: every security guard blocks in a real session, and a missing `hooks.json` blocks every call.

### Negative
- The adapter must track Pi's tool schemas; a new argument form (Pi already accepts `edits` as a JSON string) needs adapter support or a guard can be bypassed.
- `pi --no-extensions` turns every guard off for that session.
- On-save output reaches the terminal, not the model, as under opencode.

### Neutral
- A hook is on for Pi exactly when it is on for opencode, unless a `pi` registry block turns it off with a reason.

## Alternatives Considered

### Alternative 1: A shell adapter over the Claude Code scripts, as for Kimi
**Why not chosen**: A shell spawn per tool call adds latency inside the agent loop and a second failure mode.

### Alternative 2: A fresh TypeScript port of the guards
**Why not chosen**: Doubles the guard logic that has to stay in step.

## Implementation Notes

From the [Pi install target spec](../../specs/pi-target.md), decision D5 (S-4.5 as amended). `hooks/pi/devexp-extension.js` and its test, `cli/internal/hooks/pi.go`, `installPlugin` / `pluginKind` in `cli/internal/hooks/opencode.go`.
