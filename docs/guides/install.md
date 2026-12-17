# Installing and Managing devexp

## Quick install (no clone)

The `devexp` CLI binary bundles every agent, skill, hook, and the MCP registry, so you can install it directly from a [GitHub Release](https://github.com/alexandrocuma/devexp-toolkit/releases) — no `git clone`, no local Go toolchain:

```bash
curl -fsSL https://raw.githubusercontent.com/alexandrocuma/devexp-toolkit/main/scripts/remote-install.sh | bash
```

This detects your OS/architecture, downloads the matching release binary into `~/.local/bin/devexp`, and runs `devexp install`. Useful overrides:

```bash
curl -fsSL .../remote-install.sh | DEVEXP_VERSION=v1.2.3 bash   # install a specific tag
curl -fsSL .../remote-install.sh | DEVEXP_SKIP_RUN=1 bash       # download only, don't run install
curl -fsSL .../remote-install.sh | DEVEXP_INSTALL_DIR=/opt/bin bash  # put the binary somewhere else (absolute path)
```

The script refuses to run, before downloading anything, when `DEVEXP_INSTALL_DIR` is unset and `HOME` is unset, empty or not an absolute path (the default `~/.local/bin` would otherwise land in `/` or under the current directory), or when `DEVEXP_INSTALL_DIR` itself is relative. An absolute `DEVEXP_INSTALL_DIR` works without `HOME`, but `devexp install`, which runs next, still needs one — combine it with `DEVEXP_SKIP_RUN=1` in that case.

You can also grab a binary manually from the [Releases page](https://github.com/alexandrocuma/devexp-toolkit/releases) — pick the archive matching your OS/arch (`devexp-toolkit_<os>_<arch>.tar.gz`), extract it, and run `./devexp install`. Run `devexp --version` any time to confirm what's installed.

> **How it finds its assets:** `devexp` never uses a directory it finds on disk — not the one the binary is in, and not the one you run it from. A release binary uses only `DEVEXP_DIR` or the assets bundled in it. A binary built from a clone (what `./install.sh` builds into `bin/devexp`, or `go run`) uses `DEVEXP_DIR` or the clone it was compiled from, wherever it is run or copied to, and reads agents/skills/hooks/MCPs live from there — so local edits never need a rebuild. A directory counts as a devexp-toolkit checkout only with the `.devexp-toolkit` marker file at its root plus `agents/`, `skills/` and `mcps/`; the marker identifies a checkout, while the rules above decide which one may be used. It uses that clone only while it can be verified as yours: on macOS and Linux the clone, and every directory and file under its `agents/`, `skills/`, `mcps/` and `hooks/` (plus `.devexp-toolkit`, `devexp.config.json` and `uninstall.sh`), must be owned by you, must not be symlinks, and must not be writable by others. Group write is accepted only when the group is your own private group (your primary group, named like your user), which covers clones made with the umask `002` default of distributions that give each user a private group. The directory holding the clone must be owned by you or root and follow the same write rule, unless it is sticky like `/tmp`. If the clone a binary was built from lacks the marker (pull to get it), has moved (rebuild with `rm bin/devexp && ./install.sh`), or can't be verified as yours (fix what the warning names — e.g. `chmod -R o-w` the clone, and `g-w` if its group is shared — or set `DEVEXP_DIR`), `devexp install` warns and uses the bundled assets. Before installing anything, it prints `Asset root: <dir> (<how it was chosen>)`. Agents and skills are *copied* into the CLI's config directory, so re-run the installer to pick up edits to them; Claude Code hooks are registered by absolute path into the repo, so edits to a registered hook script apply immediately. A standalone downloaded binary instead uses the copies baked in at release time, extracted to `<user cache dir>/devexp/assets` and re-extracted when the binary's version changes. A dev build that falls back to its bundled assets uses `<user cache dir>/devexp/assets-dev` instead and re-extracts on every run. Each extraction goes into a fresh directory that replaces the previous one atomically, so an interrupted or concurrent run never leaves hooks pointing at a partial copy. The previous copy is kept for an hour, so hooks that started just before the switch finish normally, and a later run removes it (`cli/internal/repo/repo.go`, `extractEmbedded`, `sweepStale`). With no absolute user cache dir (`HOME`, or `XDG_CACHE_HOME` on Linux, unset or relative) it refuses to extract rather than fall back to a temp directory. When `DEVEXP_DIR` or a dev build's own checkout qualifies, it wins over the embedded copies.

---

## install.sh (from a clone)

If you're contributing to the toolkit — editing agents, skills, or hooks — clone the repo and use `install.sh`. `install.sh` is now a thin wrapper: if `bin/devexp` doesn't exist yet it stages the embedded assets and builds the `devexp` Go CLI from `cli/` (requires a local Go toolchain), then execs `devexp install` with whatever flags you pass through (`install.sh:7-22`). Because `devexp` prefers live files on disk over its embedded copies, asset edits never need a rebuild — only changes to the Go code under `cli/` do (see [Updating](#updating)).

The installer is CLI-agnostic. It detects which AI coding CLI(s) are installed and, when more than one is present, asks which to target (`cli/cmd/targets.go`). Supported CLIs: **Claude Code**, **opencode**, **Kimi Code CLI** and **Pi**. Kimi Code and Pi install MCP servers, agents, skills and hooks — see [Kimi Code CLI](#kimi-code-cli) and [Pi](#pi) below.

```bash
./install.sh                         # interactive wizard
./install.sh --dry-run               # preview what would be installed, no changes made (-n)
./install.sh --reinstall-mcps        # remove registry MCPs then re-add them (forces a config refresh)
./install.sh --mcps-only             # only register MCP servers
./install.sh --agents-only           # only install agents
./install.sh --skills-only           # only install skills
./install.sh --agents-only --model sonnet   # rewrite agents' model: lines (see below)
./install.sh --target claude             # install only for Claude Code, no prompt
./install.sh --target claude,opencode    # repeatable, or comma-separated
```

Passing any of `--dry-run`, `--reinstall-mcps`, `--mcps-only`, `--agents-only`, `--skills-only` or `--target` skips the interactive wizard. With none of them the wizard runs — but only where there is a terminal to answer it (`chooseInstallMode` in `cli/cmd/install.go`). With no terminal and no flags, a bare `devexp install` says so and installs everything for every detected CLI rather than dying at the first prompt, which is what makes `curl … | bash` work (`scripts/remote-install.sh` runs a bare `devexp install` with stdin still on the pipe).

`--model` overrides the `model` value from `devexp.config.json` (`cli/cmd/install.go:118-120`). It does **not** skip the wizard — the wizard has no model prompt (`cli/cmd/wizard.go`) — so combine it with one of the flags above for a non-interactive run. It accepts a short alias (`sonnet`, `opus`, `haiku`, `gpt4o`, `deepseek`, `kimi`, …), resolved to a provider-prefixed ID such as `anthropic/claude-sonnet-4-6`, or any other string used verbatim (`modelMap` / `resolveModel` in `cli/internal/agents/installer.go`). The value only **replaces an existing `model:` frontmatter line**; agents without one — most of them (only `dep-audit`, `docs-sync` and `runbook` declare `model:` today) — get no model line, for both CLIs.

**Behavior:**
- Refuses to run when `HOME` is unset, empty or not an absolute path, because every destination below is built from it and would otherwise land under the current directory. `install.sh` checks before it builds `bin/devexp` (a build would put Go's caches under the clone), and `devexp install` checks again as its first step, before it resolves assets, opens the wizard, registers MCPs or writes/backs up anything (`targetHome` in `cli/cmd/paths.go`, checked first in `runInstall`)
- Detects `claude`, `opencode` and `kimi` in PATH, and stops with an error when none is found (`cli/cmd/targets.go`). Which targets it then installs for:
  - `--target <ids>` — exactly those, no prompt. Ids are `claude`, `opencode` and `kimi`; the flag is repeatable and comma-separated, and an unknown id is an error listing the valid ones
  - no `--target`, more than one CLI detected, **and a terminal** — a checklist, all preselected, so any combination can be picked. Deselecting everything is an error, never "install for all"
  - anything else — every detected CLI. This is what makes a non-interactive run work: without a terminal there is no one to answer a prompt
  - asking for a CLI that was not detected is an error naming it, never a silent fall back to another
- The wizard's agent, MCP and hook checklists all start fully ticked. Unticking everything in one of them installs **none** of that kind — it is not read as "install them all" — while the other checklists are unaffected; the `Done` row shows the live count (`0 / 34 selected`) before you confirm (`MultiSelect` in `cli/internal/ui/prompts.go`, the resolvers in `cli/cmd/registry.go`). The target checklist is the exception: an empty pick there is an error, because installing for no CLI installs nothing at all
- **Claude Code**: copies agents to `~/.claude/agents/`, skill directories to `~/.claude/skills/`, registers MCPs via `claude mcp add`, and registers enabled hooks in `~/.claude/settings.json` (`cli/cmd/install_claude.go`)
- **opencode**: transforms agent frontmatter (model aliases, tool mapping, adds `mode: subagent`) and installs to `~/.config/opencode/agents/`; each skill's `SKILL.md` goes to `~/.config/opencode/commands/<name>.md`; MCPs are written to the `mcp` key of `~/.config/opencode/config.json` (a `config.json` that isn't strict JSON — including one with comments or trailing commas, which opencode itself accepts — or whose top level or `mcp` isn't an object is left untouched: the MCP step is skipped with a warning naming the file and the servers to add by hand, and agents, skills and hooks still install. With `--mcps-only` it is an error); the hook plugin goes to `~/.config/opencode/plugins/` — the entry `devexp.js` plus `devexp/` holding the selected modules, `utils.js`, `package.json` and the `hooks.json` selection (`cli/cmd/install_opencode.go`, `cli/internal/hooks/opencode.go`). With every hook disabled no plugin is installed
- **Kimi Code CLI**: merges MCPs into the `mcpServers` key of `$KIMI_CODE_HOME/mcp.json`, resolving `${VAR}` first because Kimi expands nothing; entries devexp did not write are never touched, an unchanged file is not rewritten, and an `mcp.json` devexp cannot parse is left alone with a warning. Agents, skills and hooks are installed too (`cli/cmd/install_kimi.go`, `cli/internal/mcp/kimi.go`, `cli/internal/hooks/kimi_install.go`)
- **Pi**: merges MCPs into the `mcpServers` key of `$PI_CODING_AGENT_DIR/mcp.json` (default `~/.pi/agent`) by the same rules, writing resolved values escaped so Pi never expands or runs them; agents, skills and the hooks extension are installed too (`cli/cmd/install_pi.go`, `cli/internal/mcp/pi.go`, `cli/internal/hooks/pi.go`)
- Backs up existing agents and skills before overwriting — **Claude Code target only**; the opencode install has no backup step (`backupExisting` / `backupExistingDirs` are called only from `cli/cmd/install_claude.go`)
- The install script is **idempotent** — safe to run multiple times

---

## Updating

Re-running the installer is how you update devexp — there's no separate "upgrade" command.

- **Binary install**: re-run the `remote-install.sh` one-liner from [Quick install](#quick-install-no-clone). It downloads the latest release binary, overwrites `~/.local/bin/devexp`, and runs `devexp install` again.
- **Clone install**: `git pull && ./install.sh` re-runs `devexp install` against the updated assets, which are read live from the clone (`cli/internal/repo/repo.go`). It does **not** rebuild the CLI — `install.sh` builds only when `bin/devexp` is missing (`install.sh:7`). If the pull changed Go code under `cli/`, rebuild explicitly: `git pull && rm bin/devexp && ./install.sh`. Updating to the release that installs the opencode hook plugin (#108) needs this rebuild.

### What gets overwritten vs. preserved

- **Agents and skills** are overwritten with the versions shipped in the new release, each file atomically. An installed agent file, opencode command, skill directory, or file or directory inside a skill that is a **symlink** (for example to your own customised copy in a dotfiles repo) is left untouched, with a warning: devexp never writes through it or replaces it. Its name stays in the manifest. Replace the link with a regular file to get the release's copy (#124). Before overwriting, the Claude Code install backs up your existing `~/.claude/agents/*.md` and `~/.claude/skills/<name>/` directories into a timestamped `~/.claude/.devexp-backup-<timestamp>/` folder (`cli/cmd/backup.go`, `cli/cmd/paths.go`). The opencode install makes **no backup** of `~/.config/opencode/agents/` or `commands/` (`cli/cmd/install_opencode.go`).
- **MCP server registrations** are *not* refreshed automatically — pass `--reinstall-mcps` if an MCP's config (command, args, env) changed in the new release.
- **Hooks**:
  - Claude Code: new hooks in `hooks/registry.json` are added to `settings.json`; hooks already registered are left as-is, including ones disabled since. There are two exceptions, the matcher and the command string. Install enforces the registry's matcher on devexp's own handlers (`registerHook`). An enabled hook registered under any other matcher is brought to the registry's, whether the registry changed it since (as when `secret-guard` went from `Read` to `Read|Bash`), you changed it by hand, or its entry has no `matcher` at all (which matches every tool). An entry holding only that hook's command takes the new matcher in place and keeps its other fields; a `matcher` key it didn't have is written before `hooks`. From an entry it shares with other commands, the handler moves out, fields and all, into an entry of its own, so the other commands keep their matcher. A hook already registered under the registry's matcher is left alone, even if its command also appears in another entry, and a disabled hook keeps whatever matcher it has. **To run a devexp hook under a matcher of your own**, disable it (`hooks.disabled` in `devexp.config.json`), remove devexp's entry for it from `settings.json` (install leaves a disabled hook's entry in place), and register your own command for it, for example a wrapper script or the script with `"args": []`: devexp treats either as yours. Another spelling of one of this repo/cache dir's own scripts is rewritten in place to the form devexp writes, which is quoted only when the path needs it. That covers the bare path, the path in double quotes and a single-quoted path that needs no quoting. If the event already holds the registered command, the other spelling is removed instead, so the script doesn't run twice (see [Hook commands](#hook-commands-claude-code)). Nothing else in `settings.json` changes (see [What install and uninstall change in settings.json](#what-install-and-uninstall-change-in-settingsjson)).
  - opencode: the plugin files are copied again and rewritten only when their bytes changed. Only the selected modules are copied, and a module disabled since the last run is removed.

### Stale-file cleanup

`devexp install` removes files that a previous run installed but that are no longer part of the current version:

- **Agents and skills**: devexp tracks what it installed in `~/.claude/.devexp-manifest.json` (and `~/.config/opencode/.devexp-manifest.json` for opencode). On each run, anything from the previous manifest that isn't part of this run's install set is removed from disk and dropped from the manifest. An entry left on disk behind a symlinked directory (below), or because it couldn't be checked or removed, stays recorded once, however often the manifest lists it, so a later run can finish the job; every other entry kept below is dropped.
  - Only a bare name devexp installs is ever removed: no path separators, no `..`, no control characters, not empty or `.`. Agents are recorded as `<name>.md`; Claude Code skill directories and opencode commands as `<name>` (a command's file is `<name>.md`). Any other manifest entry is kept, with a warning naming it exactly as recorded, so a corrupted or hand-edited manifest can't delete anything outside `agents/`, `skills/` or `commands/`, or the directory itself.
  - An entry is removed only under the exact name devexp recorded. The directory is read once, and an entry that isn't listed there byte for byte is dropped from the manifest. If it is on disk under a spelling that differs only in case or Unicode normalization, which a case-insensitive filesystem such as default APFS resolves to the same file, it is kept with a warning: that file is someone else's, for example your own `Retired-Agent.md` after devexp's `retired-agent.md` was removed. A file you create under the exact recorded name can't be told apart from devexp's; move it aside before re-running if the name was devexp's.
  - An entry is removed only when it is still what devexp installs there: a regular file, or a real directory for a Claude Code skill. A symlink is never removed (nor what it points at), and neither is a file where a skill directory was, or a directory where an agent file was. Each is kept with a warning, as is an entry that can't be checked (for example, permission denied) (`removeStale` in `cli/cmd/backup.go`).
  - **`agents/`, `skills/` or `commands/` is a symlink, or behind one** (for example managed from dotfiles, linked to a source checkout, or under a linked `~/.claude`, `~/.config` or `~/.config/opencode`) (#128):
    - devexp installs through it, as for `plugins/` below.
    - It never removes anything through it. The output says `"<dir>" is a symlink — devexp never removes files through it; remove these by hand: …`, or `"<dir>" is behind a symlink (it resolves to "<real dir>") — …`, listing each stale entry it would otherwise have removed. `--dry-run` prints the same line.
    - Those entries stay recorded in the manifest, so a run after the link is replaced with a real directory removes them.
    - "Behind a symlink" means the directory, resolved, is not `<resolved HOME>/<its path under HOME>`. HOME is resolved on both sides, so a symlink above it (macOS `/var` → `/private/var`, a linked `/home`) doesn't count. Every target is built from `HOME`; devexp reads no other config-directory variable.
    - Removals go through a handle on the directory that was checked (`os.Root`), so a directory swapped for a symlink while devexp runs can't redirect them. A swap between the check and opening the directory is detected, and nothing is removed from it that run.
  - A stale entry that names something this run installed is never removed: the same name apart from case (for example `DEV-AGENT.md` after a rename to `dev-agent.md`, which a case-insensitive filesystem such as default APFS treats as the same file), or the same file on disk (a hard link). It is kept with a warning. A variant that differs only in Unicode normalization isn't on disk under its exact name, so it isn't removed either.
  - Entry names and paths in these lines are printed quoted, so nothing from the manifest reaches the terminal raw. An entry already gone from disk is skipped silently.
  - **One-time caveat**: if you're upgrading from a devexp version that predates manifests, the first run after upgrading has no prior manifest to diff against — it just records a baseline. Stale-file cleanup takes effect starting with the *second* run after upgrading.
- **opencode plugin files**: the opencode manifest's `plugins` key lists every plugin file installed (`devexp.js` first, then `devexp/…`).
  - A plugin file this run doesn't install is removed, and `devexp/` is removed once empty. That covers files from the previous list, plus the devexp files recognised on disk if the manifest was lost.
  - Only `devexp.js` and file names devexp installs directly in `devexp/` are ever removed. Any other path in the manifest is kept with a warning.
  - **`plugins/` is a symlink to a directory, or behind one** (for example managed from dotfiles, or under a linked `~/.config` or `~/.config/opencode`; "behind" as for agents above):
    - devexp installs through it, writing files atomically inside the link target.
    - It never removes anything through it: not stale plugin files, not the plugin when every hook is disabled, not legacy flat files, not an empty `devexp/`.
    - The output says `plugins/ is a symlink — devexp never removes files through it; remove these by hand: …` (or `is behind a symlink (it resolves to …)`). Those files stay recorded in the manifest, so a run after the link is replaced with a directory cleans them up.
  - **`plugins/devexp/` is a symlink**, or `plugins/` is a dangling link or doesn't point at a directory: the install stops with an error before writing or removing anything. A `devexp/` link may point at a source checkout. Replace the link with a real directory.
  - Removing the whole plugin is all-or-nothing. If `devexp.js` has to stay, `devexp/` stays too, and the output says why. It has to stay when it is a symlink, can't be deleted, or isn't recognised as devexp's: not recorded in the manifest and without the devexp header (for example after an editor added `// @ts-check` above it). Removing only `devexp/` would leave an entry that blocks every opencode tool call.
  - Files are written atomically. A `devexp.js` recorded in the manifest is repaired on re-install even if it was damaged; one that isn't recorded and isn't a devexp entry is never replaced.
- **Legacy opencode flat install** (clones from before v0.1.0 copied every hook file flat into `plugins/` and registered `plugins/devexp-plugin.js` in `config.json`). Cleaned up only after the new plugin installed successfully, so a refused install leaves the old one working. Through a symlinked `plugins/` the matching files are listed to remove by hand instead:
  - A file in `plugins/` is removed only when its name is one of the 9 legacy file names **and** its content starts with that file's devexp header. A same-named file without the header is kept, with a warning.
  - `plugins/package.json` is removed only alongside such a match and only if it is exactly `{ "type": "module" }`.
  - The `config.json` `plugin` entry is removed only when it is exactly `<HOME>/.config/opencode/plugins/devexp-plugin.js`. The key goes when the array ends up empty, and every other byte of `config.json` is kept. A symlinked or read-only `config.json` is left untouched, with a warning to remove the entry by hand (`CleanLegacyOpencode` in `cli/internal/hooks/opencode.go`).
- **Hooks (Claude Code)**: devexp checks every registered hook command that runs a script directly in the devexp repo/cache directory's `hooks/claude-code/`, in a form devexp writes: the plain path, the path as one single-quoted word, or the bare path an earlier install from that directory wrote before quoting (#135). If that script no longer exists (because the hook was removed from `hooks/registry.json`), the dangling entry is removed from `settings.json` (`isStaleDevexpHook`). The same goes for a command in that form naming a missing script directly under `<root>/hooks/claude-code/` of **another** devexp install root — a checkout or asset cache you installed from earlier — recognised by the root's own `hooks/registry.json` (a non-empty JSON array of hooks, each with a `name`), since a removed script's name is in no registry (`isOrphanedDevexpHook`, #150). A directory without such a registry is the user's, so a registration whose whole root has been deleted can't be recognised and is left alone. Any other command under that directory is the user's and stays even when what it names doesn't exist: one with arguments (`<dir>/hooks/x.sh --flag`), in another directory (`<dir>/bin/tool`, `<dir>/hooks/claude-code/sub/x.sh`), double-quoted, chained, or using a variable (#138). A devexp hook registered from a *different* install root (e.g. a release-binary install later replaced by a clone install) is also removed as a duplicate, matched by registry script name directly under a `hooks/claude-code/` path segment (`pruneForeignDevexpHooks` in `cli/internal/hooks/installer.go`); so is a devexp entry registered as a relative path by an earlier install. Only the two command forms devexp writes count (see [Hook commands](#hook-commands-claude-code)): a plain path, or exactly one single-quoted absolute path. A command with arguments, variables (`$CLAUDE_PROJECT_DIR/…`), `~`, double quotes, other quoting or other shell syntax, or one under a directory like `my-hooks/claude-code/`, is the user's (`commandPath` and `isManagedScriptPath`; `uninstall.sh` uses the same rules). Other user-authored hooks are never touched.

### Behavior change: disabling now removes

Previously, disabling an agent or skill in `devexp.config.json` only skipped *updating* it — the old copy stayed on disk. Now a disabled agent/skill is excluded from the install set entirely, so it's treated as stale and **removed** on the next run. If you need a copy, recover it from the backup directory described above.

### Hook commands (Claude Code)

Claude Code runs a hook's `command` through a shell (`sh -c` on macOS and Linux). devexp registers each hook as the absolute path of its script in the repo or asset-cache dir (`hookCommand` in `cli/internal/hooks/installer.go`):

- A path with no shell syntax is registered as-is, exactly as earlier releases wrote it.
- A path with whitespace or any of `` $ ~ ' " ` \ ; & | < > ( ) * ? [ ] { } ! # `` (a clone under `~/My Projects/`, say) is registered as one POSIX single-quoted word, each `'` written as `'\''`. The shell runs that path and nothing else, with no expansion.

Before #135 such a path was registered unquoted. The shell split or expanded it, so the hook didn't run (Claude Code treats that as a non-blocking error, so a guard failed open) or a different program ran. On the next `devexp install` from the same repo/cache dir, each registration of one of that dir's registry scripts is brought to the registered form, disabled hooks included (`requoteDevexpHooks`). Only these exact spellings of the script's path count:

- the bare path, as earlier releases wrote it;
- the path in double quotes (`"<dir>/hooks/claude-code/<script>"`, the natural hand fix), only when the path has no `$`, backquote, `\` or `"`, so the double quotes are literal;
- a single-quoted path that needs no quoting, which becomes the plain path.

Each is rewritten in place (event, matcher and position kept). If the event already holds the registered command, for example after an older devexp re-added the bare path, the spelling is removed instead, and an entry left with no commands goes too, so the script never runs twice. `uninstall.sh` from that dir removes the bare and double-quoted spellings along with the registered forms.

Everything else stays the user's. That includes a double-quoted path holding `$`, backquote or `\` (the shell expands those inside double quotes), arguments, other directories and other scripts. An unquoted entry from a *different* root can't be told apart from a user command that takes arguments, so it is left alone. An install or uninstall from its own root fixes it.

### What install and uninstall change in settings.json

devexp owns only the hook handlers it registers: `{"type": "command", "command": "<script path>"}`, in an entry with the hook's `matcher`. Install and `uninstall.sh` add, re-quote or remove those and nothing else (`cli/internal/hooks/settings.go`, the python step in `uninstall.sh`):

- **Other handlers and entries keep every field** Claude Code reads, whether devexp knows it or not: `timeout`, `async`, `asyncRewake`, `shell`, `if`, `statusMessage`, `once`, an `http` hook's `url`, `headers` and `allowedEnvVars`, an `mcp_tool` or `prompt` hook's own fields, and any field a later Claude Code adds. Their fields, key order and values are kept, and a user's entry without a `matcher` doesn't gain one (devexp's own entries do: see [What gets overwritten vs. preserved](#what-gets-overwritten-vs-preserved)). When devexp re-quotes one of its own commands, only that `command` value changes; the handler's other fields stay.
- **A handler with `args`, or of a type other than `command`, is the user's**, whatever path it names. With `args`, Claude Code spawns `command` directly without a shell, so devexp never matches, re-quotes, prunes or removes it, and doesn't count it as the hook's registration.
- **Removing devexp's handlers** drops an entry only when that leaves it with no handlers, and an event only when that leaves it with no entries. An entry with `"hooks": []` or an event with `[]` that was already empty stays.
- **Only the value of the top-level `hooks` key is rewritten.** Outside it, every byte of the file is kept: other keys, their formatting and order, line endings (LF or CRLF) and the trailing newline. Inside it, what is kept is content, not bytes: every handler's and entry's fields, their order and their values. When devexp writes, the whole `hooks` value is written anew:
  - it is re-indented to the indentation of the line its key is on (two spaces, four, tabs), or compact in a compact file, so a handler you wrote on one line is spread over several;
  - its lines end like the file's first line (CRLF or LF);
  - keys are re-encoded, so an escaped key such as `"comm\u0061nd"` becomes `"command"`;
  - install keeps string values' escapes and number spellings as they were (including numbers a float can't hold, such as `1e400`); `uninstall.sh` writes them as python's `json` does (`\u00e9` becomes `é`, `2.50` becomes `2.5`).

  A file without `hooks` gains the key after its last member; a new file is written as earlier releases wrote it. Events devexp adds go after the existing ones, sorted. Nothing is written when there's nothing to change. The file is saved atomically, and a symlinked `settings.json` keeps its link (see [How devexp saves files](#how-devexp-saves-files)).
- **A `settings.json` devexp can't edit without losing something is left untouched.** That's invalid JSON, a top level that isn't an object, a `hooks` that isn't an object, an event that isn't an array, or an entry or handler that isn't an object. `devexp install` stops with an error naming the file, and no hooks are registered, where earlier releases replaced the whole file with just the hooks. `uninstall.sh` skips the step with a message, and also for a file holding `NaN`, `Infinity` or a number a float can't hold (python would write `1e400` back as `Infinity`, which isn't JSON), or nested more than 500 levels deep (#150). That limit is explicit, so the result is the same on every python version. Python's `json` raises `RecursionError` near 1,000 levels on 3.9-3.11 (and when 3.12 re-indents) but not on 3.13+, so 500 leaves room on all of them. `devexp install` (Go's `encoding/json`) reads up to 10,000 levels, so a file nested 501-10,000 deep is edited by install but skipped by uninstall. Skipping is safe: the file is left byte for byte, and the message says to remove devexp's hooks or servers from it by hand. Both also check that the rewritten file decodes to the original with only `hooks` changed, and write nothing otherwise.

### How devexp saves files

Every file devexp edits or installs is saved the same way (`WriteFileAtomic` in `cli/internal/fsutil/atomic.go`; `write_atomic` in both python steps of `uninstall.sh`, #124): `settings.json`, the opencode `config.json`, both `.devexp-manifest.json` files, the opencode plugin files, and agent, skill and command files.

- **Atomic.** The new contents go to a temp file in the same directory as the file being replaced, which is fsynced, given that file's permission bits and renamed over it. A new file gets its default mode (0644) minus your umask, as a plain write would, so under `umask 077` a new `config.json` holding MCP tokens is 0600. An interrupted or failed save leaves the old file or the new one, never a partial one, and removes the temp file.
- **Symlinks.** A symlinked `settings.json`, `config.json` or manifest (dotfiles) is followed to the file it finally points at, and that file is replaced; the link, and every link in a chain, stays a link. Earlier releases wrote through the link without the temp file, and a plain rename would have turned the link into a regular file.
- **Refused, file left as it is, with an error or warning naming it:**
  - a dangling link (nothing is created where it points);
  - a link loop;
  - a path, or link target, that is a directory or another non-regular file;
  - a file you can't write (a rename would still replace a read-only file in a writable directory);
  - a directory where no temp file can be created;
  - a rename the file system refuses, such as a bind-mounted file (`EXDEV`/`EBUSY`).
- **Where the symlink rule differs.** Some paths keep their earlier, stricter rules:
  - The steps that *remove* devexp's entries from opencode's `config.json` leave a symlinked `config.json` untouched, with a warning to edit it by hand. That covers the legacy plugin entry and `uninstall.sh`'s MCP step.
  - `devexp uninstall` does the same for a symlinked manifest.
  - An installed agent, command or skill entry that is itself a symlink is never written (see [What gets overwritten vs. preserved](#what-gets-overwritten-vs-preserved)).
  - Plugin files must not be symlinks at all (see [Stale-file cleanup](#stale-file-cleanup)).
- **Replacing makes a new file**, so what belonged to the old one doesn't carry over:
  - ownership: the saved file belongs to the user running devexp;
  - a hard link: the other name keeps the old contents;
  - extended attributes and ACLs;
  - the setuid, setgid and sticky bits: only the permission bits are kept.
- The symlink checks and the write are separate steps, so a link created at the path between them is followed like any other. Only a program running as you can do that.

### Previewing an update

```bash
./install.sh --dry-run   # or: devexp install --dry-run
```

Shows every add, update, and removal devexp would make — including stale-file and stale-hook cleanup — without touching any files.

### Scoping an update

`--agents-only`, `--skills-only`, and `--mcps-only` limit *both* the install and the stale-file cleanup to that category — e.g. `--agents-only` won't touch your skills manifest or remove stale skills.

---

## uninstall.sh

```bash
./uninstall.sh          # interactive (prompts for confirmation)
./uninstall.sh --yes    # non-interactive
```

**Behavior:**
- Refuses to run (nothing is read or removed, exit 1) when `HOME` is unset, empty or not an absolute path — every path it removes from is built from `HOME`
- Detects which CLIs have devexp agents installed — plus a Kimi or Pi install, by its manifest — and asks which to remove from only when more than one is found. The prompt lists the CLIs actually detected and takes comma-separated numbers, or `a` for all; `--yes`/`-y`, in any argument position, skips it and removes from every one of them
- Removes agents from the appropriate directory for each CLI
- Never removes an agent or skill through an `agents/` or `skills/` directory that is a symlink or behind one (resolved from `HOME`, as in [Stale-file cleanup](#stale-file-cleanup)), and never removes one that is itself a symlink. Before the confirmation it lists them instead: `<dir> is a symlink — devexp never removes files through it; remove these by hand:` (or `<dir> is behind a symlink (it resolves to <real dir>) — …`) followed by the paths, and `<path> is a symlink — left untouched (devexp never removes one)`. A symlinked entry is reported as a symlink even inside a symlinked directory (#128)
  - Each entry is checked again right before it is removed, because the confirmation can wait indefinitely: one that has become a symlink, or whose directory has, is left untouched with `<path> changed since the preview … — left untouched`
  - `Removed N item(s)` counts only what was actually removed; a failed `rm` is reported as `could not remove <path>`
- Skills (`~/.claude/skills/`) are only removed if uninstalling from all CLIs that use them
- **Claude Code hooks** are removed from `settings.json` by an embedded python step, with the install's rules: a registry script under a `hooks/claude-code/` path segment, as a plain path or one single-quoted absolute path, from any install root; a script in that form that is gone from `<root>/hooks/claude-code/` of any devexp install root (this repo or another, recognised by its `hooks/registry.json`, #150); plus this repo's own scripts spelled as the bare path or, when the path has no `$`, backquote, `\` or `"`, the path in double quotes ([Hook commands](#hook-commands-claude-code)). The file is saved atomically and through a symlink ([How devexp saves files](#how-devexp-saves-files)); a file it can't save, or one nested more than 500 levels deep, is skipped with a message and the uninstall carries on. Everything else is left in place, with every field and every byte outside `hooks` ([What install and uninstall change in settings.json](#what-install-and-uninstall-change-in-settingsjson)).
- **opencode hook plugin**: an install with only the plugin (no agents) is detected too. The plugin (`plugins/devexp.js` + `plugins/devexp/`) and a legacy flat install are removed by the hidden `devexp uninstall --target opencode`, with exactly the rules of [Stale-file cleanup](#stale-file-cleanup): only devexp-owned files, nothing through a symlinked `plugins/`, a refusal (nothing removed) for a symlinked `devexp/` or a dangling `plugins/` link, all-or-nothing on `devexp.js` + `devexp/`, and the legacy `config.json` entry spliced out byte for byte. It runs before the MCP servers are removed from `config.json`.
  - The preview before the confirmation is that command's `--dry-run`.
  - It needs a `devexp` binary that has the command, looked up in this order: `DEVEXP_BIN` (set when you choose Remove in `devexp install`), `bin/devexp` in the clone, `devexp` on `PATH`. Without one, the plugin is left in place with a warning and the uninstall still completes. In a clone with an older binary, rebuild it: `rm bin/devexp && ./install.sh`.
  - Afterwards the opencode manifest's `plugins` key lists only the files that had to stay (for example behind a symlinked `plugins/`), so a later run can finish the job. A manifest that is missing, can't be read or is a symlink is left as it is.
  - The command refuses to run (nothing is removed) when `HOME` is unset, empty or not an absolute path.
- **opencode MCP servers** are removed from `config.json` by an embedded python step, which never fails the uninstall:
  - a malformed or unexpected `config.json` is skipped with a message;
  - a symlinked `config.json` is left untouched, with a warning to remove the servers by hand;
  - one nested more than 500 levels deep is skipped with a message (#150);
  - one that can't be written (a read-only file or directory) is left as it was, with a warning, and the remaining steps still run;
  - otherwise only the removed servers' members are cut out of the `mcp` object, with the comma and whitespace that joined each one to a neighbour. Every other byte stays, including key order, indentation, CRLF line endings, escapes, number spellings and the other servers (#124). The edit is saved atomically, keeping the file's mode, and only when the result reads as the original minus those servers.
- If either python step fails in some other way, `uninstall.sh` prints a warning and carries on instead of stopping.

- **Kimi Code CLI**: the whole install — agents, skills, `mcp.json` entries, the `config.toml` hooks block, the copied hook scripts and the manifest — is removed by the hidden `devexp uninstall --target kimi`, because nothing in that root identifies devexp's files except the manifest. It is found the same way as the opencode command (`DEVEXP_BIN`, then `bin/devexp`, then `PATH`), previewed with its `--dry-run`, and its absence leaves the Kimi install in place with a warning while the rest of the uninstall completes.
- **Pi**: the same, through `devexp uninstall --target pi`: agents, skills, `mcp.json` entries, the hooks extension (`extensions/devexp.js` and `extensions/devexp/`, together or not at all) and the manifest. Your own agents, extensions and MCP entries in that root are left alone.
  - Each step reuses the installer's own function, so removal cannot drift from installation: the hooks block goes **before** the scripts it points at (a registered command whose script is missing is a silent allow), skills go before agents, and an `mcp.json` entry is removed only while its fingerprint still matches what devexp recorded — one you have edited since stays, and stops being tracked.
  - The same symlink rules as everywhere else: nothing is removed through a `$KIMI/agents` or `$KIMI/skills` that is a symlink or behind one, and an entry that is itself a symlink is left alone. Note that the guard resolves from the Kimi root's *parent*, not from `HOME`, so it still works with a `$KIMI_CODE_HOME` outside your home directory.
  - What could not be removed stays in the manifest so a later run can finish; the manifest itself is deleted only once nothing of devexp's is left, and never when it is a symlink.
  - **Kept on purpose**, and said so at the end of the run: `$KIMI/.devexp-backup-*` (your pre-install copies) and `~/.claude/agent-memory` (shared with Claude Code).

> `uninstall.sh` predates the Go CLI and doesn't fully match it — e.g. it never removes opencode skills from `~/.config/opencode/commands/` or the Claude Code and opencode `.devexp-manifest.json` files (the Kimi and Pi ones are removed). See [Known gaps](../architecture/overview.md#known-gaps).

---

## CLI Installation Paths

`$KIMI` below is `$KIMI_CODE_HOME`, or `~/.kimi-code` when that is unset (`kimiTargetPaths` in `cli/cmd/paths.go`). `$PI` is `$PI_CODING_AGENT_DIR` (a leading `~` expanded, as Pi does), or `~/.pi/agent` when that is unset (`piTargetPaths`). For both, MCP servers, agents, skills and hooks are all installed under that one root.

| Component | Claude Code | opencode | Kimi Code CLI | Pi |
|-----------|-------------|----------|---------------|----|
| Agents | `~/.claude/agents/` | `~/.config/opencode/agents/` (transformed) | `$KIMI/agents/` (transformed) | `$PI/agents/<name>.md` (transformed) |
| Skills | `~/.claude/skills/` | `~/.config/opencode/commands/` (flat `.md`, `name:` stripped) | `$KIMI/skills/<name>/` (with supporting files) | `$PI/skills/<name>/` (with supporting files) |
| Hooks | `~/.claude/settings.json` (shell scripts) | `~/.config/opencode/plugins/devexp.js` + `devexp/` (selected modules, `utils.js`, `package.json`, `hooks.json`) | marked `[[hooks]]` block in `$KIMI/config.toml`, running `$KIMI/hooks/kimi/adapter.sh` + the copied guards | `$PI/extensions/devexp.js` + `devexp/` — the opencode modules, run by a Pi extension entry |
| MCPs | via `claude mcp add` | `mcp` key of `~/.config/opencode/config.json` | `mcpServers` key of `$KIMI/mcp.json` | `mcpServers` key of `$PI/mcp.json` |
| `CLAUDE.md` / `AGENTS.md` | `~/.claude/CLAUDE.md` | `~/.config/opencode/AGENTS.md` (or project root) | Kimi reads `AGENTS.md`, never `CLAUDE.md` | Pi reads both, so a project's `CLAUDE.md` index works as is |
| Agent tools | All Claude tools | `read/write/edit/bash/glob/grep/webfetch/websearch` only | Own tool names (`FetchURL`, `TodoList`, …) | Pi's built-ins: `read/write/edit/bash/grep/find/ls` |
| `Agent`, `Skill`, `Task*` tools | Supported | No opencode equivalent — dropped at transform | `Agent` and `Skill` as-is; `WebFetch`→`FetchURL`; all four `Task*` and `TodoWrite`→`TodoList`; anything else dropped and named in the output | `Skill`→`read` (Pi loads a skill by reading it); `Glob`→`find`; `Agent`, the web tools and `Task*` dropped and named in the output |

### Kimi Code CLI

Kimi Code CLI `0.31.0` or newer on `PATH` is detected and can be selected, in the wizard or with `--target kimi`. It installs **MCP servers, agents, skills and hooks** — everything devexp ships, and `./uninstall.sh` removes all of it again ([uninstall.sh](#uninstallsh)). Each of `--mcps-only`, `--agents-only` and `--skills-only` installs exactly its own kind, and each of them skips hooks, as for the other two targets.

Three things differ from the Claude Code install for agents and skills, all because of how Kimi reads what it is given:

- **A custom agent body replaces Kimi's whole system prompt**, where Claude Code appends to it. Every installed agent therefore ends with Kimi's `${base_prompt}` marker, which brings back the tool guidance, `AGENTS.md`, the working-directory listing and the skills catalog.
- **A tool name Kimi does not have is dropped silently**, with nothing written to its log — so devexp names every dropped name at install time. `TaskList` is mapped rather than passed through: Kimi has a tool of that exact name which lists background tasks, not todos.
- **A skill's canonical command is `/skill:<name>`.** Bare `/<name>` also resolves, but only `/skill:<name>` appears in Kimi's command listings.

`color`, `memory` and `model` are dropped from agent front matter, since Kimi ignores them. `--model` is **ignored** with a warning — the install continues, and only the flag has no effect, because Kimi has no per-agent model.

An installed agent holds two shapes of path, and both are deliberate. References to other **agents** are repointed at the Kimi install: `~/.kimi-code/agents/<name>.md` when `$KIMI_CODE_HOME` is unset, and the absolute path when it is set, since a custom root has no tilde form. The tilde form is preferred where it exists because it puts nothing derived from your environment into a file a model reads. References to **`~/.claude/agent-memory`** are left exactly as they are, so a Kimi session and a Claude Code session share one atlas and one set of per-project notes rather than keeping two that drift apart. Seeing both forms in the same file is not a mistake.

> **Measured about Kimi 2.0.1, and useful to know when writing your own agents:** `~/` is expanded in the path argument of `Read`, `Write`, `Edit`, `Glob` and `Grep`, against `HOME` as Kimi sees it. Expansion happens *before* Kimi's absolute-path test, so `~/…` also clears the guard that refuses a **relative** path to a file outside the workspace — `~/.kimi-code/agents/x.md` is readable from a project directory where `../.kimi-code/agents/x.md` is refused with "not an absolute path". Separately, paths that look like secrets (`.env`, `id_rsa`, `credentials`, …) are blocked outright whatever form they take.


**MCP servers** go into the `mcpServers` object of `$KIMI/mcp.json`, which Kimi has no command to edit — devexp merges into the file directly (`cli/internal/mcp/kimi.go`):

- **`${VAR}` is resolved at install time.** Kimi expands nothing when it reads *this file* — not `${VAR}`, not `$VAR`, not `~` — so a placeholder left in it would be spawned literally. (That is about `mcp.json` only. Paths a *tool* is given are a different code path, and `~/` is expanded there — see the callout above.)
- **Your own entries and keys are left exactly as they are.** devexp records a fingerprint of each entry it writes in the manifest, and rewrites or removes only entries that still match it. An entry you wrote — including one that happens to be identical to devexp's, which is never adopted — or one of devexp's you have since edited, is skipped and said to be; `--reinstall-mcps` is how you hand it back.
- **An entry devexp wrote is removed only when it is no longer installed** — when you deselect that MCP, when it leaves the registry, or when the registry makes it project-scoped, which devexp never writes to Kimi's user file — the way a stale agent file is removed. An MCP that is still selected but cannot be configured on this run, because a `required_env` variable is unset in this shell or this clone, keeps its entry and keeps its notice: "I cannot configure this now" is not "this is no longer installed".
- **Nothing is written when nothing changed**, so a second install reports `already configured` and leaves the file byte-identical.
- **Every entry is checked against Kimi's schema before the file is replaced** — including for a JSON `null` in a field, which Kimi refuses and Go would otherwise read as an empty value — and a file devexp cannot parse is refused untouched with a warning, the rest of the install carrying on. Both matter more here than elsewhere: Kimi rejects the *whole file* if a single entry is invalid, leaving you with no MCP servers at all and only a line in `$KIMI/logs/kimi-code.log` to say why. `mcp.json` is strict JSON — unlike opencode's `config.json` it is not JSONC, so a comment in it is a file Kimi cannot read either.
- A new `mcp.json` is created `0600` (entries hold resolved values from `mcps/.env`); an existing one keeps its mode, and a symlinked one keeps the link.
- `kimi doctor` validates `config.toml` and `tui.toml` only — it never checks `mcp.json`. To verify, start `kimi` and run `/mcp`.
- Kimi merges three layers, later winning: `$KIMI/mcp.json`, then `<git-root>/.mcp.json`, then `<cwd>/.kimi-code/mcp.json`. devexp writes only the first, so a project file can override a devexp entry.

**Hooks** are the guards devexp ships for Claude Code, run through an adapter and registered as a marked `[[hooks]]` block in `$KIMI/config.toml` (`cli/internal/hooks/kimi_install.go`, `kimi_config.go`, `hooks/kimi/adapter.sh`):

- **The scripts are copied into `$KIMI/hooks/`**, not run out of the checkout. Kimi holds a plain shell command, and a command it cannot run is read as an **allow** — so a moved or deleted clone would silently disarm every guard. `kimi/adapter.sh`, the selected guards and `claude-code/scan-budget.sh` (which each guard sources from its own directory) all land there, and are copied *before* anything is registered.
- **Only the guards Kimi can honour are installed.** A `PostToolUse` hook's result is never read, and `permissionDecision: "ask"` is run as an allow, so the on-save hooks, the graphify hooks and `large-file-guard` are off for Kimi — each with its reason printed on the run that would otherwise have installed it. What is installed today: `secret-guard`, `dangerous-cmd-guard` and `secret-in-write-guard`.
- **Your own `[[hooks]]` are left alone**, as are your providers, models, keys, comments and key order: only the lines between devexp's two marker comments are rewritten. A `config.toml` devexp cannot parse, or whose markers are unbalanced, is refused untouched.
- **Kimi drops comments when it rewrites `config.toml`** — which it does on login — so devexp's markers disappear. When there are no markers at all, devexp recognises its own entries and re-marks them, rather than appending a second copy of every hook. It recognises them by the **whole command it renders, out of its own hooks directory** (`bash '<hooks>/kimi/adapter.sh' '<hooks>/claude-code/<guard>.sh'`, and nothing else), so an entry of yours with a different root, a different guard, an extra argument or a wrapper of your own is left exactly as it is. What it does match, it **takes over and deletes**, and it names every command it took over — a line you wrote by hand that is byte for byte what devexp renders cannot be told from a previous install's.
- **A run that has nothing to write still checks the file.** A hook of yours that Kimi rejects, or a stray bare key that has bound itself to devexp's last entry, makes Kimi drop every hook in the file; re-running the installer is what most people do when the guards go quiet, so that run reports what it found even though it changes nothing.
- **An entry Kimi's schema would reject is never written.** One invalid entry makes Kimi drop the *whole* hooks section, yours included, behind a warning nobody reads; a hook already in the file that Kimi rejects is left as it is and warned about.
- `hooks.disabled` in `devexp.config.json`, and the wizard's hook selection, both apply. A hook you switch off has its script removed as well as its registration.

Two `kimi` binaries exist. Kimi Code CLI answers `kimi --version` with a bare version such as `2.0.1`; the legacy Python kimi-cli (config in `~/.kimi/`) answers `kimi, version <x>` and is **not supported** — their version numbers overlap, so devexp goes by the format, not the number. An older Kimi Code is skipped with the minimum named, and a `kimi` that answers with anything else is skipped rather than guessed at.

`$KIMI_CODE_HOME` must be an absolute path, and may be neither `/` nor your home directory itself; a value devexp will not install into is an error (`resolveKimiHome` in `cli/cmd/paths.go`).

> `--target kimi` and `--model kimi` are unrelated: the first picks the Kimi Code CLI to install *for*, the second picks a Moonshot model for the agents' front matter (and is itself ignored when the target is Kimi, which has no per-agent model).

> **`.devexp-manifest.json`**: devexp writes `~/.claude/.devexp-manifest.json`, `~/.config/opencode/.devexp-manifest.json`, `$KIMI/.devexp-manifest.json` and `$PI/.devexp-manifest.json` to track which agent/skill files (and, for opencode, plugin files; for Kimi, which `mcp.json` entries and which hook scripts; for Pi, which `mcp.json` entries and which extension files) it installed, so future updates can detect and remove what the toolkit no longer ships (see [Updating](#updating)). These are managed automatically — don't hand-edit them.

> **Kimi Code CLI users — feature subset:**
> Everything devexp ships installs for Kimi, but Kimi honours less of what those
> assets ask for than Claude Code does. The installer prints the four that change
> what you do next (`warnKimiFeatureSubset`, `cli/cmd/install_kimi.go`); this is the
> whole list.
>
> **Agents**
> - **An agent's body replaces Kimi's entire system prompt**, where Claude Code
>   appends to it. Every installed agent therefore ends with `${base_prompt}`, which
>   puts back the tool guidance, `AGENTS.md`, the working-directory listing and the
>   skills catalog. An agent you write yourself and do not end that way loses them.
> - **A tool name Kimi does not have is dropped silently** — nothing is written to
>   its log — so devexp names every dropped name at install time instead.
> - **No per-agent model and no terminal colour.** `model`, `color` and `memory` are
>   dropped from front matter; `--model` is ignored with a warning rather than
>   failing the run. (The `memory:` *field* is dropped because Kimi has no
>   equivalent — the `~/.claude/agent-memory` *directory* is a different thing
>   and is shared with Claude Code untouched; see **Sharing with Claude Code**
>   below.)
>
> **Skills**
> - **`allowed-tools` is ignored. There is no per-skill tool restriction at all** —
>   a skill that declares a narrow tool list still runs with everything the session
>   has. Do not rely on it as a boundary under Kimi.
> - **The canonical command is `/skill:<name>`.** Bare `/<name>` also resolves, but
>   only `/skill:<name>` appears in Kimi's command listings, so that is the form to
>   document and to type.
>
> **Hooks**
> - **Hooks fail open.** A hook that times out, cannot spawn, whose script is
>   missing, or that exits with anything other than 0 or 2 is read as an *allow*.
>   A guard you believe is protecting you may not be. (This is why the scripts are
>   copied into `$KIMI/hooks/` rather than run from the clone: a moved checkout
>   would disarm every one of them silently.)
> - **One invalid `[[hooks]]` entry disables every hook in the file**, yours
>   included, behind a log line nobody reads.
> - **The hooks Kimi cannot honour are off, each with its reason printed**: a
>   `PostToolUse` result is never read and `permissionDecision: "ask"` runs as an
>   allow, so the on-save hooks, the `graphify-*` hooks and `large-file-guard` are
>   not installed for Kimi.
>
> **MCP servers**
> - **A project file can shadow a devexp entry.** Kimi merges `$KIMI/mcp.json`,
>   then `<git-root>/.mcp.json`, then `<cwd>/.kimi-code/mcp.json`, later winning.
>   devexp writes only the first, so a project `.mcp.json` silently takes over a
>   server devexp configured.
>
> **Checking your work**
> - **`kimi doctor` validates `config.toml` and `tui.toml` only.** It cannot check
>   `mcp.json` and it cannot check skills, so a green `doctor` says nothing about
>   either. Start `kimi` and run `/mcp` to verify MCP servers.
> - **`~` is expanded before the outside-workspace check**, so `~/…` reaches files a
>   relative path to the same place is refused for. Paths that look like secrets are
>   blocked whatever form they take.
>
> **Sharing with Claude Code**
> - **Agent memory is shared, not missing.** `~/.claude/agent-memory` is left
>   untouched in installed agents, so a Kimi session and a Claude Code session use
>   one atlas and one set of per-project notes. It survives an uninstall, by design.
>
> **Claude Code is still the fullest experience**, but the gap is narrower than for
> opencode: every asset kind installs, and the losses above are Kimi's own limits
> rather than anything devexp declines to ship.

> **opencode users — feature subset:**
> The following features are unavailable under opencode and are dropped at install time (the installer prints a one-line warning, `cli/cmd/install_opencode.go`):
> multi-agent orchestration tools (`Agent`, `Skill`, `Task*`), persistent agent memory, and terminal colors. Hooks are installed for opencode, including the advisory lint/format/test-on-save hooks, and the three `graphify-*` hooks are on by default there (turn them off with `hooks.disabled`).
> Skills that rely on agent spawning — including the `/deliver` and `/improve` orchestrators — will run in degraded mode.
> **Claude Code is recommended for the full experience.**

### Pi

Pi (`@earendil-works/pi-coding-agent`) `0.99.0` or newer on `PATH` — the first release with built-in MCP — is detected and can be selected, in the wizard or with `--target pi` (alias `pi-coding-agent`). Like Kimi, it installs **MCP servers, agents, skills and hooks** into one root, records them in `$PI/.devexp-manifest.json`, and `./uninstall.sh` removes all of it again. Each `--*-only` flag installs its own kind and skips hooks. A `pi` that answers `--version` with anything but a version, or an older one, is skipped with the reason named.

**Orca** is not a target: it launches Claude Code or Pi in a worktree and loads none of devexp's assets itself, so a Pi worker Orca starts gets everything below.

**Skills** go to `$PI/skills/<name>/`, supporting files included. Pi implements the Agent Skills specification, so devexp checks every `SKILL.md` against it first (`CheckPiSkill`, `cli/internal/skills/pi.go`) — a `description` present and at most 1024 characters, a name that matches its directory in lowercase letters, digits and single hyphens — and does not install one that fails, saying which and why. Run one as `/skill:<name>`. References to `~/.claude/agents/<name>.md` are repointed at the Pi copies (`~/.pi/agent/agents/…` on the default root, the absolute path on a custom one); `~/.claude/agent-memory` is left as it is, shared with Claude Code.

**Agents** go to `$PI/agents/<name>.md` with front matter rebuilt for the convention Pi subagent extensions read: `name`, `description`, `tools` (Pi tool names, comma-separated) and `model`. Pi has **no built-in subagents**. devexp's skills never need one — they read an agent's file and follow it in the session — and delegation works once an extension that registers a `subagent` tool is installed, such as the example Pi ships in `examples/extensions/subagent`. devexp does not install one; the run says when it finds none in `$PI/extensions/`. `model:` is written only when you pass `--model` (or set `model` in `devexp.config.json`), so which model a Pi subagent runs on otherwise stays with your own Pi setup.

**MCP servers** are merged into `$PI/mcp.json` by Kimi's rules — your entries and keys untouched, devexp's own recorded by fingerprint, pruned when deselected, nothing written when nothing changed, a file devexp cannot parse refused untouched (`cli/internal/mcp/pi.go`). Two things are Pi's own:

- **Pi expands values in `env` and `headers`**: `$NAME` and `${NAME}` are environment references, and a value that starts with `!` is *run as a shell command*. devexp resolves every value at install time, so it writes them escaped (`$` as `$$`, a leading `!` as `$!`) and Pi reads them back literally. A token that happens to contain `$` or start with `!` is never rewritten or executed.
- **The legacy `sse` transport is rejected by Pi**, so an `sse` registry entry is skipped with the reason. One invalid entry costs Pi that server only, not the file; one of yours that Pi rejects is reported and left alone.

If `settings.json` turns off Pi's built-in MCP extension (`"-builtin:mcp"`), the install says so: the servers are written but will not load until it is on again. Check with `pi mcp list`.

**Hooks** run as a Pi extension: `$PI/extensions/devexp.js` (`hooks/pi/devexp-extension.js`) plus `$PI/extensions/devexp/` holding the selected **opencode** modules, `utils.js`, `package.json` and `hooks.json`. Pi loads the entry and never the directory on its own — it has no index file, and its `package.json` has no `pi` key. The entry adapts Pi's events to the opencode hook contract:

- `tool_call` runs each module's `tool.execute.before`; the first one that throws **blocks the call** with its message, as under opencode. Pi's `read`/`write`/`edit` paths are resolved the way Pi resolves them (`~` expanded, a leading `@` dropped, relative to the session) before a guard sees them, and an `edit`'s new text is scanned in every form Pi accepts.
- `tool_result` of a successful `write` or `edit` runs the on-save hooks, queued and advisory, as under opencode.
- It **fails closed** like the opencode entry: a missing or empty `hooks.json`, or a security guard that will not load, blocks every tool call until devexp is re-installed.

A hook is installed for Pi exactly when it is for opencode; a `pi` block in `hooks/registry.json` with `"enabled": false` and a `"reason"` switches one off for Pi alone. Install and removal follow the opencode plugin's rules (`cli/internal/hooks/pi.go`): a `devexp.js` that is not devexp's is never overwritten, and the entry and its directory are removed together or not at all.

`$PI_CODING_AGENT_DIR` must be an absolute path once a leading `~` is expanded, and may be neither `/` nor your home directory; a value devexp will not install into is an error (`resolvePiHome`).

> **Pi users — feature subset:**
> Everything devexp ships installs for Pi. The installer prints the items that change
> what you do next (`warnPiFeatureSubset`, `cli/cmd/install_pi.go`); this is the whole list.
>
> - **No built-in delegation.** Agents can be delegated to only through a subagent
>   extension. Without one, skills still read and follow them in the session.
> - **`allowed-tools` is ignored** — Pi applies no per-skill tool restriction. Do not
>   rely on it as a boundary under Pi.
> - **The guards run only while the extension loads.** `pi --no-extensions` (`-ne`)
>   turns them off for that session.
> - **On-save output goes to the terminal, not to the model**, as under opencode.
> - **Tool restrictions in an agent hold only under delegation.** A subagent extension
>   passes `tools` as `--tools`, which replaces the child's tool set; an agent read and
>   followed in the main session runs with whatever that session has.
> - **Project resources need trust.** Pi loads `.pi/` skills, extensions and
>   `mcp.json` only after you grant project trust; devexp installs per user only.
> - **Agent memory is shared, not missing.** `~/.claude/agent-memory` is used as is,
>   so Pi and Claude Code keep one atlas.
