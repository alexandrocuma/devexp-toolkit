# 0010. Ship no subagent extension for Pi

**Date**: 2026-12-16
**Status**: Accepted
**Deciders**: Alexandro Cu (spec owner)

---

## Context

Pi has no built-in subagents. Delegation comes from an extension that registers a `subagent` tool — Pi ships one as an example (`examples/extensions/subagent`), and users run it or their own variant, often tuned for their models (which model a subagent runs on, how work is split). devexp's agents are useful without delegation: its skills read an agent's file and follow it in the current session and never delegate by agent name (`agents/README.md`).

## Decision

devexp installs agent files in the convention those extensions read (`name`, `description`, `tools`, `model` in `<root>/agents/<name>.md`) and installs no subagent extension. When no extension in `<root>/extensions/` registers a `subagent` tool, the install says delegation is unavailable and names Pi's example.

## Consequences

### Positive
- No collision with an extension the user already runs: two `subagent` tools in one session, or devexp overwriting a tuned one.
- Model routing stays the user's (see ADR-0012); devexp does not become the owner of how subagents run.
- Verified on Pi 1.10.0: a devexp agent is delegated to through the stock example with its mapped tools.

### Negative
- A user with no extension gets no delegation until they add one.
- The detection reads only `<root>/extensions/`; an extension from a Pi package is not seen, so the notice can appear when delegation in fact works.

### Neutral
- Agent tool restrictions apply only under delegation, where the extension passes them as `--tools`.

## Alternatives Considered

### Alternative 1: Vendor Pi's example subagent extension (MIT) and install it
**Why not chosen**: It collides with extensions users already run and puts a second subagent tool in the session; it would also make devexp decide model routing, which the spec rules out.

## Implementation Notes

From the [Pi install target spec](../../specs/pi-target.md), decision D4. `cli/internal/agents/pi.go` (`transformForPi`), `hasSubagentExtension` in `cli/cmd/install_pi.go`.
