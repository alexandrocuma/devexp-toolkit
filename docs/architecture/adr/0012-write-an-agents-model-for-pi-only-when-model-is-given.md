# 0012. Write an agent's model for Pi only when --model is given

**Date**: 2026-12-16
**Status**: Accepted
**Deciders**: Alexandro Cu (spec owner)

---

## Context

Pi subagent extensions read `model:` from an agent's front matter and pass it as `--model`. Which model a subagent should use is a property of the user's Pi setup, not of devexp: a local server may tell interactive work from agent work by model name, and an extension may assign the agent model itself. devexp's `--model` flag (and `model` in `devexp.config.json`) is the existing way to choose a model at install time.

## Decision

The Pi install writes `model:` into every agent only when `--model` or the config's `model` is set, passing the value through as given. Otherwise it writes none, and the user's Pi configuration decides.

## Consequences

### Positive
- A user's routing (for example, agents on one model ID and the main chat on another) is never overridden by an install.
- `--model` still works for anyone who wants one model for every devexp agent.

### Negative
- Without `--model` and without routing in the user's setup, a subagent runs on the session's default model.

### Neutral
- The value is not translated: Pi model IDs are `provider/id`, unlike the aliases the Claude Code target resolves.

## Alternatives Considered

### Alternative 1: Always write the configured default model
**Why not chosen**: Overrides the user's routing on every install.

### Alternative 2: Never write a model, as for Kimi
**Why not chosen**: Pi's subagent convention honours `model`, so dropping it would remove a working feature.

## Implementation Notes

From the [Pi install target spec](../../specs/pi-target.md), decision D9. `transformForPi` in `cli/internal/agents/pi.go`.
