# Tech Spec: Pi install target

**Status**: implemented
**Shape**: epic
**Owner**: Alexandro Cu
**Approved by**: Alexandro Cu
**Approved on**: 2026-12-16
**Approved in**: commit "docs(spec): pi-target approved"
**Tickets**: #245 (M1–M6, delivered in one pull request)

## S-1 Overview

devexp installs its agents, skills, hooks and MCP servers for three CLIs: Claude Code, opencode and Kimi Code CLI (`cli/cmd/targets.go`). Pi (`@earendil-works/pi-coding-agent`, 1.10.0 at time of writing) is now a daily driver on the owner's machine, and Orca launches it as a worker next to Claude Code. None of the toolkit reaches a Pi session today. This spec adds `pi` as a fourth target, built the way the Kimi target was: detect it, resolve its root, transform each asset kind into what Pi reads, record ownership in a manifest, and say plainly at install time what Pi does differently.

Problem statement: a developer who runs Pi, directly or through Orca, gets none of devexp's skills, agents, guards or MCP servers, so a Pi session works without the conventions, workflows and safety hooks a Claude Code session in the same repo has.

Most of the toolkit maps onto Pi as it is. Pi implements the Agent Skills specification, reads `mcpServers` from `mcp.json`, reads `CLAUDE.md` as a context file, and lets an extension block a tool call. The gaps are subagents (Pi has none built in) and hooks (Pi runs TypeScript/JavaScript extensions, not shell commands).

## S-2 Goals and Non-Goals

### Goals
- `./install.sh` detects Pi and installs for it, interactively and with `--target pi`, alongside the other targets.
- Every devexp skill is listed by Pi and can be run as `/skill:<name>`.
- devexp's MCP servers appear in `pi mcp list` without disturbing servers the user added.
- devexp's agent files are installed where Pi tooling looks for them, and skills that "read and follow" an agent find the Pi copy.
- The security guards (`secret-guard`, `secret-in-write-guard`, `dangerous-cmd-guard`) block in Pi the commands and writes they block elsewhere, and fail closed.
- `./uninstall.sh` removes exactly what devexp installed for Pi and nothing the user owns.
- The install run names what Pi supports less of, so nobody assumes Claude Code behaviour.

### Non-Goals
- **Orca.** Orca launches CLIs in worktrees and terminals and reads no agents, skills or hooks. It gets the toolkit through the Pi (or Claude Code) it launches.
- Shipping, replacing or editing a Pi subagent extension, or any other extension the user already has (`router`, `orca-*`).
- Choosing models. devexp passes `--model` through and otherwise writes no model; which model a Pi subagent uses stays in the user's Pi configuration.
- Project-level installs into `.pi/`. Like the other targets, devexp installs per user.
- Distributing devexp as a Pi package (`pi install npm:…`). See S-9 D2.
- Prompt templates (`~/.pi/agent/prompts/`). devexp ships none, and skills cover the same need.
- Running `pi update`, `pi install` or any Pi command that changes the user's Pi installation.

## S-3 Architecture

The Pi target is a fourth branch of the existing install pipeline, a sibling of `doInstallKimi`:

```text
install.sh → devexp CLI → detectTargets()            (cli/cmd/targets.go: + targetPi)
                       → selectTargets()            (pure, unchanged rule)
                       → doInstallPi(opts)          (cli/cmd/install_pi.go, new)
                            1. piTargetPaths()      root = $PI_CODING_AGENT_DIR or ~/.pi/agent
                            2. MCP servers   → <root>/mcp.json             (internal/mcp)
                            3. agents        → <root>/agents/<name>.md     (internal/agents)
                            4. skills        → <root>/skills/<name>/       (internal/skills)
                            5. hooks         → <root>/extensions/devexp/   (internal/hooks + hooks/pi/)
                            6. manifest      → <root>/.devexp-manifest.json (deferred save, as Kimi)
                            7. warnPiFeatureSubset()
```

The order (MCP, agents, skills, hooks) and the `--*-only` flag handling match `doInstallKimi`. Each step follows the same failure rules: a refused `mcp.json` costs only the MCP step; a step that fails part-way records what it wrote (`mergeInstalled`) and prunes nothing; stale removal goes through `removeStale` with the root's parent as the guard base.

It builds on: `cli/cmd/targets.go`, `cli/cmd/install.go`, `cli/cmd/paths.go`, `cli/cmd/wizard.go`, `cli/cmd/uninstall.go`, `internal/manifest`, `internal/removeguard`, `internal/mcp` (Kimi's `mcpServers` merge), `internal/agents` and `internal/skills` (Kimi's transforms), and the opencode hook modules in `hooks/opencode/`.

## S-4 Components

### S-4.1 Target detection, paths and uninstall
- `targetPi` (`"pi"`, label `Pi`), accepted by `--target pi`, in `allTargets` after `kimi`, offered by the wizard.
- `detectPi()`: `pi` on PATH, `pi --version` parsed, at least **0.99.0** (the release that made MCP built in). An older Pi is reported as found but skipped, the way `kimiDetection.notice()` does it.
- Also reads `<root>/settings.json` (read-only) and adds a notice when `extensions` contains `-builtin:mcp`, since the MCP servers devexp installs would then never load.
- `piTargetPaths()`: root from `$PI_CODING_AGENT_DIR` (Pi's own override, with a leading `~` expanded as Pi expands it), else `~/.pi/agent`; refuses a root devexp must not write to, as `kimiTargetPaths` does; also gives the backup dir and the reference form of the agents dir used in rewritten text.
- `doUninstallPi()`: removes the manifest-owned agents, skills, the extension (`extensions/devexp.js` and `extensions/devexp/`, together or not at all) and the owned `mcp.json` entries, then the manifest.

### S-4.2 MCP servers
- Merges the selected registry servers into `<root>/mcp.json` under `mcpServers`, with `$schema` left as the user has it.
- Ownership comes from the manifest: devexp adds, updates and removes only entries it recorded. An entry with the same name that devexp does not own is left alone and reported.
- A file devexp cannot parse without losing content is refused (`mcp.ConfigRefusedError`), as Kimi's merge does.
- Values are resolved at install time exactly as the Kimi MCP step resolves them, and the merge is Kimi's own code, shared through a per-CLI dialect. Pi, unlike Kimi, expands `$NAME`/`${NAME}` in `env` and `headers` and runs a value that starts with `!`, so every value there is written escaped (`$`→`$$`, a leading `!`→`$!`) and Pi reads it back literally.
- An MCP whose name Pi refuses (anything but letters, digits, `_` and `-`) or whose transport is `sse`, which Pi rejects, is skipped with the reason.

### S-4.3 Skills
- Copies each enabled skill directory to `<root>/skills/<name>/`, supporting files included.
- Validates against Pi's Agent Skills rules: `name` matches the directory, lowercase letters, digits and single hyphens, at most 64 characters; `description` present, at most 1024 characters. A skill that fails is reported at install time, not dropped silently.
- Rewrites references to installed Claude Code agents (`~/.claude/agents/<name>.md`) to the Pi copies, the same rewrite Kimi does. References to `~/.claude/agent-memory/` are left alone: agent memory stays shared across CLIs.
- `allowed-tools` is copied unchanged. Pi parses it and ignores it, so the warning in S-4.6 says so.

### S-4.4 Agents
- Writes each enabled agent to `<root>/agents/<name>.md` with front matter rebuilt through a YAML parser, as `transformForKimi` does: `name`, `description`, and `tools` when the source restricts them.
- Maps Claude Code tool names to Pi's built-in tools: `Read→read`, `Bash→bash`, `Edit→edit`, `Write→write`, `Grep→grep`, `Glob→find`, `LS→ls`, and `Skill→read`, because Pi loads a skill by reading its `SKILL.md`. `mcp__…` names pass through, since `--tools` accepts them. Every other name (`WebFetch`, `WebSearch`, `Agent`, task and todo tools) is dropped and reported at install time. An agent with no tool restriction gets no `tools` key.
- Writes `model:` only when `--model` or the config's `model` is set. Otherwise it writes none, so the user's own Pi configuration decides.
- devexp's skills read agent files and follow them in the current context; they never delegate by agent name (repo rule). So the installed agents work with no subagent extension. When no extension in `<root>/extensions/` registers a `subagent` tool, the install says delegation is unavailable. It does not install one.
- `color`, `memory` and other Claude-only keys are dropped, so nobody reads an installed file and assumes they work.

### S-4.5 Hooks extension
- Installs a Pi extension in the opencode plugin's layout: the entry `<root>/extensions/devexp.js`, from `hooks/pi/devexp-extension.js`, plus `<root>/extensions/devexp/` holding the selected opencode hook modules, `utils.js`, `package.json` and a `hooks.json` selection in the same shape `devexp-plugin.js` reads. Pi loads top-level `extensions/*.js` and never `extensions/devexp/`, which has no index file and whose `package.json` has no `pi` key. The opencode installer is parameterised by a plugin kind, so its ownership, symlink and all-or-nothing removal rules apply to Pi unchanged.
- The adapter maps Pi's events onto the opencode module contract:
  - `tool_call` → each module's `tool.execute.before` handler, in selection order. A thrown error becomes `{ block: true, reason }`. `terminate` is not set: the call is blocked and the model sees the reason and goes on, as it does under every other CLI.
  - `tool_result` of a successful `write` or `edit` → the `file.edited` handlers (lint, format, test on save), queued and advisory, as in opencode.
  - Pi's tool inputs are reshaped into the argument names the modules read, confirmed against Pi 1.10's tool schemas: `bash {command}`; `read {path}`, `write {path, content}` and `edit {path, edits[{oldText, newText}]}`, with `path` resolved as Pi resolves it (`~`, a leading `@`, the session cwd) into an absolute `filePath`, and every `newText` — in any form Pi accepts, including a JSON string — joined into `newString`; Pi's `find` is opencode's `glob`.
- The adapter keeps every failure rule of `devexp-plugin.js`: a missing, invalid or empty `hooks.json` blocks every tool call; a fail-closed module that will not load blocks every tool call; other modules are skipped with a logged error. The installer never writes an empty selection; with every hook off it installs no extension at all.
- Every hook needs an `opencode.module` already (repo rule), so the registry needs no new per-hook block. A hook is enabled for Pi when it is enabled for opencode, unless `pi.enabled` in its registry entry says otherwise.

### S-4.6 Install-time notice and docs
- `warnPiFeatureSubset()`, modelled on `warnKimiFeatureSubset()`, printed only for the steps that ran:
  - skills run as `/skill:<name>`, and `allowed-tools` is ignored;
  - agents are delegated only through a subagent extension; without one, skills still read and follow them;
  - the guards protect only while the extension loads: `pi --no-extensions` (`-ne`) turns them off;
  - project resources under `.pi/` load only after Pi's project trust is granted.
- `docs/guides/install.md` gets a "Pi" section with the full list. `README.md`, `CLAUDE.md`, `docs/reference/*` and `docs/guides/release.md` get the fourth target and the updated counts.

## S-5 Data Model

- **Manifest** `<root>/.devexp-manifest.json`: the same `manifest` struct the other targets use (`MCPs` map of owned server names, `Agents` and `Skills` lists, and `Plugins` for the extension files, as opencode records its plugin). It is the only ownership record, saved in a `defer` so a failing step still records what it wrote.
- **`mcp.json`**: the user's file. devexp owns only the `mcpServers` entries named in the manifest.
- **`extensions/devexp/hooks.json`**: a non-empty JSON array of `{ name, module, export, failClosed }`, in registry order. It is the opencode selection format unchanged.
- **Backups**: existing files devexp would overwrite go to a timestamped backup dir under the root, as `backupExisting` / `backupExistingDirs` do for Kimi.

## S-6 Interfaces and Contracts

| Boundary | Contract |
|---|---|
| CLI | `--target pi` (alias `pi-coding-agent`); `--model`, `--agents-only`, `--skills-only`, `--mcps-only`, `--dry-run`, `--reinstall-mcps` behave as for Kimi |
| Env | `PI_CODING_AGENT_DIR` selects the root; unset means `~/.pi/agent` |
| Detection | `pi --version` prints a semver; below 0.99.0 means skipped with a notice |
| Skill file | Agent Skills `SKILL.md`; Pi warns on violations, devexp reports them first |
| Agent file | YAML front matter `name`, `description`, optional `tools` (comma list of Pi tool names) and `model`; the convention of Pi's example subagent extension, which the owner's extension also follows |
| Extension | `extensions/devexp.js` exports one default async function `(pi) => void` that subscribes to `tool_call` and `tool_result`; nothing else in `extensions/devexp/` is loaded by Pi |
| Hook module | unchanged opencode contract: a named export returning `{ 'tool.execute.before'?, 'file.edited'? }` |
| Uninstall | `./uninstall.sh` removes manifest-owned items for Pi; with no manifest it removes nothing and says so |

## S-7 Cross-cutting Concerns

### S-7.1 Security
- The three security guards are fail-closed in Pi exactly as in opencode: a guard that cannot load blocks every tool call rather than letting one through. This is the property the adapter's tests must pin.
- The extension runs in every Pi session with the user's privileges, so it imports only from its own directory. Module names in `hooks.json` are checked against the same `^[A-Za-z0-9][A-Za-z0-9._-]*\.js$` rule and must resolve inside `extensions/devexp/`.
- The installer writes only under the resolved root. Removal goes through `removeguard`, so a symlinked path out of the root is never deleted.
- Users must know `pi -ne` bypasses the guards. The notice in S-4.6 says it.

### S-7.2 Observability
- The install summary lists only the paths a step actually wrote to, quoted, as the Kimi summary does.
- Dropped tool names, rejected skills and found-but-skipped Pi installs are reported at install time, the only moment anyone sees them.
- After installing, `pi mcp list` shows devexp's servers, and `/skill:devxp` resolves. The install guide names both as checks.

### S-7.3 Errors and Edge Cases
- Pi not on PATH, or too old: not offered; `--target pi` fails with the reason, and there is no quiet fallback to another CLI.
- `mcp.json` unparsable: MCP step skipped with a warning; the rest of the run continues.
- `-builtin:mcp` in settings: servers are installed and a notice says they will not load until it is re-enabled.
- An existing `agents/<name>.md` or `skills/<name>/` devexp does not own: backed up before overwrite, as for Kimi.
- A partial run: what was written is recorded, nothing is pruned, and a re-run finishes the job.
- `extensions/devexp/` exists but is not in the manifest: backed up, then replaced.

## S-8 Milestones

| ID | Milestone | Delivers | Depends on |
|----|-----------|----------|------------|
| M1 | Pi target: detection, paths, manifest, uninstall skeleton, docs stub | S-4.1, S-5 (manifest), S-6 (CLI, env, detection, uninstall), S-4.6 (install.md stub) | — |
| M2 | MCP servers into `mcp.json` | S-4.2 | M1 |
| M3 | Skills with Agent Skills validation and agent-path rewrite | S-4.3 | M1 |
| M4 | Agents with tool map, model passthrough, subagent notice | S-4.4 | M1 |
| M5 | Hooks extension adapter, fail-closed, CI suite | S-4.5, S-7.1 | M1 |
| M6 | Feature-subset notice and docs, counts, release guide | S-4.6, S-7.2 | M2, M3, M4, M5 |

M2 to M5 touch separate packages and can be built in parallel once M1 lands.

## S-9 Decisions

| # | Decision | Rationale | Alternatives considered | Why rejected |
|---|----------|-----------|-------------------------|--------------|
| D1 | Add Pi as a fourth install target, built like Kimi | One pipeline, one manifest model, one uninstall; the Kimi target already solved strict front matter, tool maps, path rewrites and ownership | Document a manual copy into `~/.pi/agent` | No ownership record, no uninstall, drifts on every devexp release |
| D2 | Write files into the Pi root rather than publish a Pi package → ADR-0009 | devexp's selection, manifest, backup and uninstall keep working; agents and MCP servers are not package resources at all | Ship devexp as a Pi package (`pi install`) | Packages carry skills, extensions, prompts and themes only, so agents and MCP would still need the installer; two install paths for one target |
| D3 | Orca is not a target | Orca reads no agents, skills or hooks; it launches Claude Code or Pi, which then load devexp | Add an `orca` target | Nothing to install into; it would be an empty target |
| D4 | Do not ship a subagent extension; install agent files and say when delegation is unavailable → ADR-0010 | devexp skills read and follow agent files in context, so they need no extension; the owner already runs a customised `subagent` extension that a shipped copy would collide with (same tool name) | Vendor Pi's example subagent extension (MIT) | Collides with existing extensions and puts a second subagent tool in the session; turns devexp into the owner of model routing, which is a non-goal |
| D5 | Hooks reuse the opencode JS modules through a Pi adapter → ADR-0011 | The modules are already ESM on Node builtins with tests; Pi runs JS extensions on Node; Pi's tool names (`bash`, `write`, `edit`, `read`) match opencode's; one set of guard logic to keep correct | Shell adapter over the Claude Code hooks (Kimi's approach); a fresh TypeScript port | A shell spawn per tool call adds latency inside the agent loop and a second failure mode; a port doubles the guard logic that must stay in step |
| D6 | Version floor 0.99.0 | First release with built-in MCP; earlier Pi would install servers that never load | No floor; floor at the tested 1.10.0 | No floor gives silent failure; 1.10.0 excludes working versions with no known reason |
| D7 | Skills go to `<root>/skills/`, not `~/.agents/skills/` | The Pi root is Pi's own; `~/.agents/skills` is shared with other Agent Skills clients, so ownership and uninstall would reach CLIs devexp did not target | `~/.agents/skills/` | Installs into CLIs the user did not select |
| D8 | Root from `$PI_CODING_AGENT_DIR`, else `~/.pi/agent` | It is Pi's own override, so devexp writes where that Pi reads | Hard-code `~/.pi/agent`; a devexp-only variable | Writes where a relocated Pi never looks; a second variable the user must keep in sync |
| D9 | Write `model:` only when `--model` is given → ADR-0012 | Model choice belongs to the user's Pi setup (the owner's agents must run on a different model from the orchestrator); `--model` is the existing way to override | Always write the config default; drop model entirely (Kimi) | Overrides the user's routing; Pi's subagent convention does honour `model`, so dropping it loses a working feature |

## S-10 Open Questions

- [x] Should devexp offer an opt-in to install a subagent extension when none is found? **Settled: no.** The install reports it and names Pi's example; D4 stands.
- [x] Is `pi.enabled` per hook needed, or is "enabled for opencode" enough? **Settled:** a `pi` block is optional and read when present (`enabled`, `reason`); no hook has one, so Pi's selection equals opencode's.
- [x] The exact Pi 1.10 input field names for `write` and `edit`. **Settled:** `path` and `content`; `edits[]` of `{oldText, newText}` — see S-4.5.
- [x] Should `install.sh` print the Pi version it detected, as it does for Kimi? **Settled: no.** The premise was wrong — the Kimi target does not print its version either. A version is named only when it disqualifies Pi.

## Amendments

| Date | Section | Change | Reason |
|------|---------|--------|--------|
| 2026-12-16 | S-4.5, S-6, S-4.1 | Extension installed as `extensions/devexp.js` + `extensions/devexp/` (opencode's layout), not `extensions/devexp/index.js`; entry source is `hooks/pi/devexp-extension.js` | Pi loads top-level `extensions/*.js` and ignores a subdirectory with no index, so the opencode installer's layout and its ownership and removal rules could be reused as they are rather than duplicated |
| 2026-12-16 | S-4.5 | A block no longer sets `terminate` | Matches every other CLI, where a blocked call returns its reason to the model and the session goes on; ending the turn would also cut off "confirm with the user first" |
| 2026-12-16 | S-4.5, S-10 | Pi's tool input fields confirmed and listed; edit text read in every form Pi accepts | Q3 answered from Pi 1.10's tool schemas; Pi accepts `edits` as a JSON string, so a guard reading only the array form could be bypassed |
| 2026-12-16 | S-4.2 | `env`/`headers` values written escaped; names Pi refuses and `sse` entries skipped | Pi expands `$NAME` and runs a value starting with `!` (core/resolve-config-value.js); writing a resolved secret unescaped could rewrite it or execute it |
| 2026-12-16 | S-4.4 | `Skill` maps to `read`; `mcp__…` names pass through | Pi loads skills with `read`, so dropping `Skill` reported a loss that is not one; `--tools` accepts MCP names |
| 2026-12-16 | S-4.1 | A leading `~` in `PI_CODING_AGENT_DIR` is expanded | Pi expands it itself (`getAgentDir`); not doing so would install where Pi does not read |
| 2026-12-16 | S-5 | Extension files recorded in the manifest's `Plugins` list, not `Hooks` | The Pi extension is installed by the opencode plugin code, which records `Plugins` |
| 2026-12-16 | S-10 | All four open questions settled | Answered during the build; Q4's premise (Kimi prints its version) was wrong |
