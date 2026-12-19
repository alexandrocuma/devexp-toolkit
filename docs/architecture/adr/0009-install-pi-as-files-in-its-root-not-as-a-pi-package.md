# 0009. Install Pi as files in its root, not as a Pi package

**Date**: 2026-12-16
**Status**: Accepted
**Deciders**: Alexandro Cu (spec owner)

---

## Context

Pi can take customisations two ways: as files in its agent directory (`$PI_CODING_AGENT_DIR`, default `~/.pi/agent`), or as a Pi package installed with `pi install npm:…` / `git:…`. A package bundles extensions, skills, prompt templates and themes. devexp ships four asset kinds — skills, agents, hooks and MCP servers — and every other target is installed by the devexp CLI with a manifest that records ownership, a backup of what it would overwrite, per-asset selection, and an uninstall.

## Decision

The Pi target writes files into the Pi root, like the Kimi target: skills to `skills/`, agents to `agents/`, the hooks extension to `extensions/`, and MCP servers merged into `mcp.json`, all recorded in `<root>/.devexp-manifest.json` and removed by `devexp uninstall --target pi`.

## Consequences

### Positive
- Selection (`devexp.config.json`, the wizard), backups, stale-file removal and uninstall work for Pi exactly as for the other targets.
- One install path per target: agents and MCP servers, which a Pi package cannot carry, go the same way as skills and hooks.

### Negative
- Users who manage Pi through `pi install` / `pi list` do not see devexp there.
- An update reaches Pi only through `./install.sh` (or a new binary), not `pi update`.

### Neutral
- Pi loads the files without project trust, because they are in the user-level root.

## Alternatives Considered

### Alternative 1: Ship devexp as a Pi package
**Why not chosen**: Packages carry skills, extensions, prompts and themes only, so agents and MCP servers would still need the installer — two install paths for one target, and the manifest and uninstall would not cover the package half.

## Implementation Notes

From the [Pi install target spec](../../specs/pi-target.md), decision D2. `cli/cmd/install_pi.go`, `cli/cmd/uninstall_pi.go`; paths in `piTargetPaths` (`cli/cmd/paths.go`).
