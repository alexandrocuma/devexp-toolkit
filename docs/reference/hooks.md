# Hooks Reference

## How Hooks Work

Hooks intercept tool calls automatically — no user action required. Some are safety guards that block or ask; others (`lint-on-save`, `format-on-save`, `test-on-save`, `comment-refs-on-save`, `graphify-grep-nudge`) are advisory and never block. Each hook has an implementation per CLI, and the installer installs all three: the Claude Code scripts (`cli/cmd/install_claude.go`), the opencode plugin (`cli/cmd/install_opencode.go`), and — for the guards Kimi can honour — the same Claude Code scripts behind an adapter (`cli/cmd/install_kimi.go`).

**Claude Code** hooks are shell scripts registered in `~/.claude/settings.json` under `PreToolUse` or `PostToolUse` events. devexp edits only its own handlers there; your hooks keep every field ([install guide](../guides/install.md#what-install-and-uninstall-change-in-settingsjson)). Claude Code calls the script with a JSON payload on stdin and reads the response:

- **Hard block** — print reason to stderr, `exit 2`. Claude stops the tool call entirely.
- **Soft block (ask)** — output `{"hookSpecificOutput": {"permissionDecision": "ask"}}` to stdout, `exit 0`. Claude pauses and asks the user.
- **Allow** — `exit 0` with no output.

**opencode** hooks are JS modules composed into a single plugin. The installer copies `hooks/opencode/devexp-plugin.js` to `~/.config/opencode/plugins/devexp.js`, the only file opencode loads, and puts the selected modules, `utils.js`, `package.json` and the `hooks.json` selection in `plugins/devexp/`, a subdirectory opencode's loader never scans (`cli/internal/hooks/opencode.go`). Handlers receive `(input, output)` and:

- **Block** — `throw new Error("reason")`. opencode stops the tool call.
- **Allow** — return without throwing.

**Kimi Code CLI** runs the *same* Claude Code scripts, through `hooks/kimi/adapter.sh`, registered as a marked `[[hooks]]` block in `$KIMI_CODE_HOME/config.toml`. The scripts are **copied** into `$KIMI_CODE_HOME/hooks/` rather than run from the checkout, because Kimi reads a command it cannot run as an *allow* (`cli/internal/hooks/kimi_install.go`). The adapter translates Kimi's envelope into Claude Code's and is fail-closed: anything it cannot carry out faithfully ends at `exit 2`. **Kimi's envelope is snake_case at the top level and nowhere else** — `runMatchedHooks` runs `toHookInputData` (a one-level `camelToSnake`) over the whole payload before `runHook` spawns the command, so `tool_name` and `tool_input` already read the way the guards want, while `tool_input` keeps the tool's own argument names. What is left for the adapter is the nested rename (a tool's `path` → `file_path`) and `ReadMediaFile` → `Read`; it applies `camelToSnake` at the top level too, which is a no-op on what Kimi sends and covers an envelope that ever arrives unconverted. Three of Kimi's traits shape what may be installed at all:

- `permissionDecision: "ask"` falls through to Kimi's allow, so the adapter turns an ask into a block, and a hook whose *only* verdict is an ask (`large-file-guard`) is off for Kimi entirely.
- A `PostToolUse` hook's result is never waited for or read, so every on-save hook is off for Kimi.
- A hook that times out, cannot start, or exits anything but 0 or 2 is an **allow**. That is why the registration carries a timeout above the guards' own 44-second scan-budget ceiling, and why `scan-budget.sh` is copied next to the guards that source it.

**Pi** runs the *opencode* modules, unchanged, through one extension entry: `hooks/pi/devexp-extension.js`, installed as `$PI_CODING_AGENT_DIR/extensions/devexp.js` with the modules in `extensions/devexp/` (`cli/internal/hooks/pi.go`). Pi loads only the entry — the directory has no index file and its `package.json` no `pi` key. The entry adapts Pi's events to the opencode contract:

- `tool_call` → each module's `tool.execute.before`; the first throw returns `{ block: true, reason }`, so Pi blocks the call and the model sees the reason, as under opencode. Pi's tool inputs are reshaped first (`toOpencode`): `read`/`write`/`edit` take `path`, resolved the way Pi resolves it (`~`, a leading `@`, the session cwd) into an absolute `filePath`; an edit's `edits[].newText` — in any form Pi accepts — becomes `newString`; Pi's `find` is opencode's `glob`.
- `tool_result` of a successful `write` or `edit` → the `file.edited` handlers, queued and advisory, as under opencode.
- It fails closed exactly as `devexp-plugin.js` does: no usable `hooks.json`, or a security guard that will not load, blocks every tool call.

A hook is on for Pi exactly when it is on for opencode; a `pi` block with `"enabled": false` and a `"reason"` turns one off for Pi alone.

---

## File Structure

```
hooks/
  registry.json               # Source of truth — one entry per hook
  claude-code/                # One .sh file per hook + tests
  └── scan-budget.sh           # Shared: the wall-clock scan budget the fail-closed guards run under, and the proof of work they allow on
  └── comment-refs.sh          # Shared: the language-agnostic comment-reference scanner, also run by CI over the whole repo
  └── secret-guard.sh
  └── secret-in-write-guard.sh
  └── dangerous-cmd-guard.sh
  └── large-file-guard.sh
  └── lint-on-save.sh
  └── format-on-save.sh
  └── test-on-save.sh
  └── comment-refs-on-save.sh
  └── graphify-read-guard.sh
  └── graphify-session-sentinel.sh
  └── graphify-grep-nudge.sh
  └── secret-guard.test.sh     # Hook tests (*.test.sh), run by CI
  └── dangerous-cmd-guard.test.sh
  └── fail-closed.test.sh      # Guards fail closed / advisory hooks fail open but loud
  └── scan-budget.test.sh      # The scan budget: forced hits block, ordinary input is untouched
  └── interpreter-proof.test.sh # A guard allows only against proof its own scan ran
  └── comment-refs.test.sh     # The scanner across five languages, and what it deliberately does not report
  kimi/                       # The Kimi Code CLI adapter for the Claude Code guards
  └── adapter.sh              # Translates Kimi's envelope, runs the guard, fail-closed on anything ambiguous
  └── adapter.test.sh         # The translation, the verdict mapping and every fail-closed path
  └── runner.test.sh          # The acceptance criteria, through a simulation of Kimi's own runHook
  pi/                         # The Pi extension entry that runs the opencode modules
  └── devexp-extension.js     # Adapts tool_call / tool_result to the opencode contract; fail-closed
  └── devexp-extension.test.js # The mapping, the real guards through a stub Pi API, every fail-closed path
  └── package.json            # {"type":"module"} for Node; never installed
  opencode/                   # One .js module per hook + shared utils + entry point + tests
  └── utils.js                # Shared helpers: scanBudgetMs/startScanBudget, findRoot, which, runLinter, runCommand (async spawn), countLines
  └── secret-guard.js
  └── secret-in-write-guard.js
  └── dangerous-cmd-guard.js
  └── large-file-guard.js
  └── lint-on-save.js
  └── format-on-save.js
  └── test-on-save.js
  └── comment-refs-on-save.js
  └── graphify-read-guard.js
  └── graphify-session-sentinel.js
  └── graphify-grep-nudge.js
  └── secret-guard.test.js     # Hook tests (*.test.js), run by CI
  └── dangerous-cmd-guard.test.js
  └── scan-budget.test.js     # The scan budget, and both twins agreeing on the same input
  └── comment-refs-on-save.test.js # The JS twin of the scanner, case for case with the shell side
  └── devexp-plugin.js        # Entry point — composes the modules listed in devexp/hooks.json
  └── devexp-plugin.test.js   # Entry tests: selection, failure isolation, fail-closed stubs, event adapter
  └── package.json            # { "type": "module" } — required for ESM
```

---

## Registry Format

`hooks/registry.json` is the source of truth. Each entry:

```json
{
  "name": "hook-name",
  "description": "What this hook does",
  "claude_code": {
    "event":   "PreToolUse",
    "matcher": "Bash",
    "script":  "hooks/claude-code/hook-name.sh",
    "timeout": 45
  },
  "opencode": {
    "event":       "tool.execute.before",
    "module":      "hooks/opencode/hook-name.js",
    "export":      "hookName",
    "fail_closed": true
  },
  "enabled": true
}
```

| Field | Description |
|-------|-------------|
| `name` | Unique hook identifier — used in `devexp.config.json` `hooks.disabled` list |
| `claude_code.event` | `PreToolUse` or `PostToolUse` |
| `claude_code.matcher` | Tool-name matcher (e.g. `"Bash"`, `"Write\|Edit"`). A plain `\|`-separated list matches those exact names, so `Edit` doesn't match `MultiEdit` or `NotebookEdit`; a pattern with other regex characters is an unanchored regex |
| `claude_code.script` | Path to the shell script, relative to repo root |
| `claude_code.timeout` | Optional hook timeout **in seconds**, written into the registration. Set on the guards that enforce a [scan budget](#the-scan-budget), above that budget. Omit for everything else, and an install leaves whatever timeout is registered alone |
| `opencode.event` | `tool.execute.before` or `file.edited` |
| `opencode.module` | Path to the JS module, relative to repo root (`hooks/opencode/<hook-name>.js`) |
| `opencode.export` | Name of the module's factory export — the lowerCamel hook name (`hookName`) |
| `opencode.fail_closed` | `true` for security guards: if the module fails to import or initialise, the plugin blocks every tool call instead of running without it. Omit for advisory hooks |
| `claude_code.enabled` | Optional Claude Code-only override of `enabled`; absent (nil) = follow `enabled` (#150) |
| `opencode.enabled` | Optional opencode-only override of `enabled`; absent (nil) = follow `enabled`. The `graphify-*` hooks set `true` |
| `kimi.event` | A Kimi hook event; every devexp hook uses `PreToolUse`. An event outside Kimi's list makes the entry invalid, and one invalid entry makes Kimi drop the whole hooks section |
| `kimi.matcher` | An **anchored** JS regex over the tool name (`^(Read\|Bash)$`). Kimi's test is unanchored, so a bare `Read` would also fire for `ReadMediaFile` |
| `kimi.script` | The Claude Code script to run behind the adapter, relative to repo root |
| `kimi.timeout` | Seconds, 1..600. Kimi's own default is 30, *below* the guards' scan-budget ceiling, and a timed-out hook does not block — so devexp supplies 45 when the block omits one |
| `kimi.enabled` | Optional Kimi-only override of `enabled`; `false` for every hook Kimi cannot honour |
| `kimi.reason` | Why a `kimi.enabled: false` block is off, in the installer's own words — printed on the run that would otherwise have installed it |
| `pi.enabled` | Optional Pi-only override. Without a `pi` block a hook follows opencode's selection, because Pi runs the opencode module |
| `pi.reason` | Why a `pi.enabled: false` block is off — printed on the run that would otherwise have installed it |
| `enabled` | Set to `false` to skip this hook for all users (targets without their own `enabled` override) |

Every key other than `name`, `description` and `enabled` whose value is an object is an **install-target block**, keyed by target id: `claude_code` for Claude Code, `opencode` for opencode, `kimi` for Kimi Code CLI, `pi` for Pi (optional — see above). The Go installer parses them all into `Hook.Targets` (`map[string]hooks.TargetSpec` in `cli/internal/hooks/installer.go`), so a new target is a new sibling block, not a new Go type. Target blocks share one field vocabulary: `event`, `matcher` and `timeout` (Claude Code), `script` (command-based targets), `module` + `export` (JS-plugin targets), `fail_closed`, and the optional per-target `enabled`. Each install asks `EnabledFor(<target>)`: the target block's own `enabled` when set, else the top-level `enabled` (Claude Code too, since #150; before it, Claude Code read only the top-level `enabled`).

---

## Hook Catalog

| Hook | Event | Matcher | What it does |
|------|-------|---------|--------------|
| `secret-guard` | PreToolUse | `Read\|Bash` | Hard-blocks reads of `.env*`, `.pem`, `.key`, private key files |
| `secret-in-write-guard` | PreToolUse | `Write\|Edit\|MultiEdit\|NotebookEdit` | Hard-blocks writing content that contains secret patterns (Anthropic, OpenAI incl. older `sk-service-` keys, AWS, GitHub and Slack tokens, private key blocks), but not placeholders (see "lets through on purpose" below); in opencode it scans `write`, `edit` and the lines `apply_patch` adds |
| `dangerous-cmd-guard` | PreToolUse | `Bash` | Hard-blocks `rm -rf /`, unanchored wildcard deletes in sensitive dirs (`/tmp/*`, `~/.claude/.../*`), fork bombs, `DROP DATABASE`, `git push --force`, `git reset --hard`, `git clean`, `DROP/TRUNCATE TABLE`, but not a mention of one in text that never runs ([what it matches](#what-dangerous-cmd-guard-matches)) |
| `large-file-guard` | PreToolUse | `Write` | Asks for confirmation before overwriting a file with >500 lines |
| `lint-on-save` | PostToolUse | `Write\|Edit` | Runs the project linter on edited source files (JS/TS → biome/eslint, Python → ruff/flake8, Go → go vet, Ruby → rubocop) |
| `format-on-save` | PostToolUse | `Write\|Edit` | Runs the project formatter in-place (JS/TS → biome/prettier, Python → ruff/black, Go → gofmt, Ruby → rubocop). In opencode it rewrites the file after the edit tool computed its diff, so the reported diff can differ from the file on disk |
| `test-on-save` | PostToolUse | `Write\|Edit` | Runs the associated test file after editing a source file — skips silently if no test file found |
| `comment-refs-on-save` *(disabled)* | PostToolUse | `Write\|Edit` | Reports comments that cite an issue number, URL or tracker id — the rule being that a comment is self-contained. Language-agnostic: an extension→comment-syntax table rather than a per-language linter, so it covers the shell and JS hooks as well as `cli/`. Shares `hooks/claude-code/comment-refs.sh` with the repo's own `lint` CI job, which blocks on the same findings |
| `graphify-read-guard` *(disabled)* | PreToolUse | `Read\|Glob` | Gates source reads/globs behind a tapering `graphify query` cadence (5 → 3 → 1 queries to unlock, ~6 reads per cycle) — pairs with the [`graphify`](../../skills/graphify/SKILL.md) skill |
| `graphify-session-sentinel` *(disabled)* | PostToolUse | `Bash` | Tracks `graphify query/path/explain` usage toward `graphify-read-guard`'s tapering gate |
| `graphify-grep-nudge` *(disabled)* | PreToolUse | `Bash\|Grep` | Soft-nudges toward `graphify query` (via `additionalContext`, never a block) when grep-like commands or the `Grep` tool run |

`comment-refs-on-save` ships with `enabled: false` for a different reason from the `graphify-*` set: it enforces a **house style**, not a safety property or a tool integration. Plenty of projects deliberately keep an issue number in a comment, and none of the hooks beside it imposes a style opinion — so it is opt-in, and devexp's own repo opts in through its CI rather than through the hook.

The three `graphify-*` hooks ship with `enabled: false` — they're an **optional set** for projects that adopt the `graphify` skill and maintain a `graphify-out/` knowledge graph. All three self-gate on `graphify-out/graph.json` existing, so flipping them on is harmless even if a project hasn't built a graph yet (they simply no-op). Enable them in a fork by setting `"enabled": true` in `hooks/registry.json`. `devexp.config.json` can't enable them: it supports only `hooks.disabled` (`cli/internal/config/config.go`), and the installer skips any hook not enabled for its target (`EnabledFor`: the target block's `enabled`, else the top-level one) before it looks at config (`cli/internal/hooks/installer.go`). The install wizard lists only enabled hooks (`listHookNames` in `cli/cmd/registry.go`).

**`graphify-out/` is committed here, and `graphify-read-guard` is off because of it.** `graph.json` and `manifest.json` are tracked so a clone — or a new ticket [worktree](../guides/worktree-per-ticket.md), which starts empty of ignored files — has the map without paying a full extraction to rebuild it; `manifest.json` keys are relative, so the cache still matches after a move, and a code-only `--update` re-extracts without any LLM call. The catch is that `graphify-read-guard`'s only precondition is `existsSync('graphify-out/graph.json')` — `if (!isSource || inGraphify || !graphExists) return;` — and it never checks that the `graphify` CLI is on PATH. `./install.sh` ships the graphify *skill*, not the CLI, so with a graph committed and the guard enabled a contributor without `graphify` installed is blocked on their first source-file read with no way to clear it. Its `opencode.enabled` is therefore `false`, which is also what its own registry description always claimed ("Ships disabled"). `graphify-grep-nudge` and `graphify-session-sentinel` stay on: neither can block — one only adds `additionalContext`, the other only increments counters.

**What `secret-in-write-guard` lets through on purpose** (#143). A value that is only a placeholder is allowed even when it starts with a vendor prefix: a documented example key ID, a `your-…` phrase, or a body made of one repeated character. The whole matched value has to be the placeholder, and every position in the text is still checked, so a real key next to a placeholder or joined to one still blocks. A value wrapped in `<…>` never matched any pattern, and is now tested. Long snake_case names that happen to contain a GitHub prefix are allowed, because GitHub tokens are matched by their documented shapes. A private-key header is blocked only when key material follows it closely, before any `END` or `BEGIN` line, so a header quoted in documentation or code, or a template with an elided body, is allowed, whatever comes later in the file. Key-like text on the header's own line or just after it, such as a long identifier or a fingerprint, still blocks. A real PEM block still blocks, including escaped, concatenated, encrypted and PGP-armored ones.

**What `secret-in-write-guard` doesn't see** — it scans only the new text of a write, edit or patch, never the file text around it. A secret completed across text already in the file and an edit isn't seen. In opencode, `apply_patch` context lines are matched against the file loosely and written from the patch's own text, and those lines aren't scanned. A private-key body wrapped far narrower than the usual PEM line width, written in pieces across several edits, or starting far from its header, isn't recognized as key material. Its patterns run in time linear in the length of the write, and the scan runs under a [budget](#the-scan-budget) that blocks the write if it is exceeded. The guard catches a secret written in one piece; it doesn't replace a secret scanner on the repository.

**How `graphify-read-guard` paces itself** — rather than a flat "queried in the last N hours" timer (which re-arms mid-session and creates friction, or "gate once" which under-uses the graph), it runs a tapering cadence sourced from a small JSON state file (`graphify-out/.graphify_session`, shared with `graphify-session-sentinel`):

1. **Fresh session** → blocks Read/Glob until `graphify query` has run **5** times
2. Unlocks a budget of **~6** reads
3. Budget exhausted → re-arms, but now needs only **3** queries to unlock
4. Subsequent re-arms taper to a steady-state floor of **1** query per ~6-read cycle

This front-loads grounding when the agent knows least about the codebase, and eases off once it's shown sustained engagement with the graph — without ever resetting on a wall-clock timer or permanently locking out repo reads. `graphify-grep-nudge` covers the gap for `grep`/`rg`/`find`/etc. (Bash) and the built-in `Grep` tool — since those are often legitimately faster for precise lookups, it only nudges via `additionalContext`, it never blocks.

### What `dangerous-cmd-guard` matches

The patterns in the catalog row above run against the command after the guard blanks out text that can't run (#100). A runbook `echo`, a commit message or an issue body that names a destructive command is a mention, not an invocation. Both implementations share these rules: `maskInert` in `hooks/opencode/dangerous-cmd-guard.js` and `scan_text` in `hooks/claude-code/dangerous-cmd-guard.sh`.

**Blanked (never runs):**

- every argument of `echo`, and of `printf` without `-v`
- the message of `git commit`/`git tag` (`-m`, `-am`, `-m…`, `--message[=]`)
- the `--body`/`-b`, `--title`/`-t`, `--notes`/`-n` and `--comment`/`-c` value of `gh issue|pr|release create|comment|edit|review|close|merge`
- a heredoc body fed to `cat`, `head`, `tail`, `wc`, `grep`, `egrep`, `fgrep`, `tr`, `cut` or `nl`, or read as a body by `git commit|tag -F -` or `gh … --body-file -`, when the delimiter is quoted or the body has no `$(`/backtick
- a `#` comment

These apply only when the command's output can't reach anything that runs it. It must not be redirected anywhere but `/dev/null`, `/dev/stdout`, `/dev/stderr`, `/dev/tty`, `&1` or `&2`, and every later stage of its pipeline must be one of the text filters above or a body reader. Assignments, reserved words (`{`, `!`, `if`, `then`, `else`, `elif`, `while`, `until`, `do`, `time`) and option-free `sudo`, `env`, `command`, `builtin`, `exec` and `time` prefixes are skipped to find the command. A `$(…)` or backtick inside a blanked argument still runs, so it is checked like any other command.

**Always scanned:**

- every other command and argument, including the strings passed to `bash -c`, `sh -c`, `eval`, `ssh host "…"` and `psql -c "…"`
- a `$(…)` or backtick anywhere else (command position, assignment, another command's argument)
- process substitutions
- heredocs fed to anything else
- `echo …` piped to a shell or `tee`, or redirected into a file

**Scanned whole, like before #100:** if the guard can't be sure what runs, nothing is blanked. That happens when:

- a quote, `$(`, backtick, subshell or heredoc is unterminated
- the command has a `case` statement, a function (`f() {…}`), `alias`, `unalias`, `function`, `hash`, `enable`, `coproc`, a bare `exec` (fd redirection), `$((…))`, a `${…}` holding quotes, parentheses, braces or backslashes, or a backtick body with a backslash
- a `(` sits inside or right after a word (arrays, extglob, zsh `=(…)` and glob qualifiers)
- a subshell, `}`, `fi` or `done` is followed by a pipe or redirect
- a heredoc is still pending when a nested command ends
- any word names a shell or interpreter that could run text read back from a file, the clipboard, git or GitHub (`sh`, `bash`, `zsh`, …, `eval`, `source`, `xargs`, `ssh`, `su`, `script`, `python`, `perl`, `ruby`, `node`, `php`, `awk`, `sed`, `osascript`, …)
- the command word is `.`, a path, or not a plain literal (`$SHELL`, `"$x"`, `$(…)`)
- subshells, `$(…)`, backticks or process substitutions are nested more than 100 levels deep
- the parser raises for any other reason

**Where a target ends.** Before matching, a trailing backslash plus newline is joined, so a command continued across lines matches as one line. The targets are `/`, the home directory, `/tmp` and `~/.claude`, plus the `--force`, `--force-with-lease` and `-f` flags.

A target ends at whitespace or end of line. It also ends at a character that ends the word or can change what it expands to:

- a character that closes the word or starts a redirect: `'`, `"`, a backtick, `(`, `)`, `;`, `&`, `|`, `<` or `>`
- the start of an expansion: `$`, `{`, `*`, `?` or `[`, or an extglob `@(`, `+(` or `!(`

An expansion right after a target can leave the target itself. It may be empty, or split the word apart (bash splits an unquoted expansion; zsh expands `~` after parameters). It may also be a glob that matches the directory or everything in it, a brace expansion with an empty alternative, or a zsh subscript or glob qualifier. So `rm -rf ~/$dir`, `rm -f /tmp/$name`, `rm -rf /*` and `rm -rf ~/?*` block, just as `rm -rf "/tmp/"$name` already did.

A `:` after a target is a plain character in both shells, so `-v /tmp:/data` doesn't match. It changes a word only right after an unbraced parameter name, as a zsh modifier, so `rm -rf $HOME:h` blocks.

**The trade-off.** A protected directory followed directly by *any* expansion blocks, even when a literal follows the expansion (`rm -f /tmp/$name.log`, `rm -f /tmp/{a,b}.log`). To delete something under a protected directory by variable, put a literal component right after the directory: `rm -f /tmp/.myapp-$name.log`.

The root and home targets may also start with a quote (`rm -rf "/"`). So `sh -c 'rm -rf /'`, `eval "git push --force"`, `$(rm -rf ~)` and `git push -f&& …` block.

The home directory is recognised as `$HOME` (also zsh `$~HOME`, `$=HOME` and `$^HOME`), `${HOME}` with any operator, subscript, flags or modifier (`${HOME:-…}`, `${HOME[@]}`, `${=HOME}`, `${(L)HOME}`), `~`, or `~name` (any user's home). A trailing `/` is allowed after every spelling.

Every character not listed above continues the target: letters, digits, `/`, `.`, `-`, `_`, `:`, `=`, `,`, `%`, `^`, `#`, `~`, `]`, `}` and `\`; `@`, `+` and `!` when no `(` follows; and any non-ASCII character (except that the opencode module counts non-ASCII spaces as whitespace). So `rm -rf ./build`, `rm -rf ~/projects/$x`, `rm -f /tmp/.deliver-$id-*`, `rm -rf $HOMEDIR`, `rm -rf ${HOME}x` and `git push --follow-tags` don't match.

**Which `rm`.** The `rm -rf` and wildcard-delete rules need `rm` as a word of its own. It must not end a longer word or option (`--rm`, `terraform`), except after a positional parameter that may be empty (`$1rm`). It may still be an argument of another command (`xargs rm`, `find … -exec rm`, `sudo rm`, `/bin/rm`, `\rm`), so a wrapper can't hide it. In the wildcard-delete rule, `rm` may be followed by whitespace, a quote, an expansion (`$…`, a backtick), a brace or glob character, or a redirect (`<`, `>`, `&>`), because the shell still runs `rm` with what comes after. So `rm$IFS-f /tmp/*`, `rm>/dev/null -f /tmp/*` and `{sudo,rm} -f /tmp/*` block, while `rm.sh /tmp/$x` doesn't. (The `rm -rf` rule needs whitespace after `rm`, as before.)

**Which command.** The wildcard-delete rule also needs the target in the same simple command as that `rm`. Its scan stops at `;`, `|`, and a `&` that isn't part of a redirect (`2>&1` and `&>` don't stop it). So `docker run --rm -v /tmp:/tmp img`, `rm -rf dist && cp -r out /tmp/$(date +%s)` and `rm -f a && ls /tmp/*` don't match, while `make || rm -rf /tmp/$x` does.

A `;` or `&` can also be data: inside quotes, after a backslash, or inside `$(…)`, backticks, `${…}`, `$[…]`, `$'…'` or a process substitution (`<(…)`, `>(…)`, zsh `=(…)`). So once a quote, backslash, backtick, `$(`, `${`, `$[`, `<(`, `>(` or `=(` appears between `rm` and the first `;` or `&`, the scan runs on to the next `|`, as it did before this change. `rm -rf "a;b" /tmp/*` blocks. The cost is an over-block when quoting comes before a real separator (`rm -f "$x" && cp out /tmp/$y` blocks). A `|` still ends the scan even inside quotes, as it always has; that limit is tracked separately.

**One line at a time.** Both implementations decide line by line: the Claude Code hook greps each line, and the opencode module splits the text at newlines before it tests its rules. A pattern that starts on one line and ends on a later one is not a match, unless the lines were joined by a backslash continuation. Within a line, a carriage return counts as whitespace. NUL characters are dropped before matching.

**Time on long commands (#146).** Both implementations take time linear in the command's length, so a crafted command can't stall a guarded tool call. A crafted 1 MB line takes at most about 300 ms in the opencode module and a few seconds in the Claude Code hook, most of it in the Python step (about 2.5 s for a 1 MB pipeline with BSD `grep`). Before, a 0.5 MB pipeline took over a minute there.

The opencode rules are not copies of the grep patterns, because JavaScript's regex engine backtracks. Each rule is written in an equivalent form that doesn't backtrack:

- `rm` flags are split at their first `r` or `f`.
- A "prefix, then any text, then suffix" rule tries only the first prefix in each segment and searches for the suffix once, left to right. For the wildcard-delete rule a segment is one simple command, found by the same redirect-aware scan as the grep pattern `([^|;&]|[<>]&|&>)*`, or the text up to the next `|` once a quote or substitution opens before that end (`commandEndQuoted`).
- The `.claude…/*` scan reads from a single table built right to left.

The test suites run the same cases against both. The opencode suite also times crafted 100 KB and 1 MB lines, and the Claude Code suite times a 400 KB pipeline.

In `dangerous-cmd-guard.sh`, all parsing happens in the `python3 -I` step, where the tool input is data on stdin. `grep` reads the result from a here-string, so no pipe writer is killed by SIGPIPE when `grep -q` exits early. Any interpreter or `grep` error blocks, and so does an interpreter or `grep` that answers without doing the work — see [Proof of Work](#proof-of-work).

---

## The Scan Budget

Every guard marked `fail_closed` — `secret-guard`, `secret-in-write-guard`,
`dangerous-cmd-guard` — scans under a wall-clock budget and **blocks** when it is
exceeded (#162).

**Why.** Claude Code does not block a tool call when a **command** hook times
out: *"A timed-out `command`, `http`, or `mcp_tool` hook doesn't block the tool
call. The call continues through the normal permission flow, so don't count on a
stalled hook to act as a gate."* Its default timeout for such a hook is **600
seconds**, and no hook field expresses "block on timeout". So without a budget a
guard that is slow on some input fails **open**: the call goes ahead unscanned
after a long wait. (The Agent SDK's in-process *callback* hooks do block on
timeout — a different mechanism, and not what devexp registers.) opencode is the
other way round: it puts no timeout on a plugin hook and runs it in its server
process, so a slow scan stalls the session and a hook that never returns hangs
the call for good.

**The budget.** `DEVEXP_SCAN_BUDGET_MS`, default **15000 ms**, ceiling
**44000 ms**, per guard invocation. Both twins read the variable and carry the
same default and ceiling (`DEVEXP_SCAN_BUDGET_DEFAULT_MS` and
`DEVEXP_SCAN_BUDGET_MAX_MS` in `hooks/claude-code/scan-budget.sh`,
`SCAN_BUDGET_DEFAULT_MS` and `SCAN_BUDGET_MAX_MS` in `hooks/opencode/utils.js`);
the test suites pin them to each other and to the registry.

Only a plain **ASCII** non-negative integer counts, with surrounding spaces
trimmed — anything else falls back to the default, so a typo can neither widen
the budget nor disable the guard. (Python's `str.isdigit()` is not that test: it
accepts a non-ASCII decimal digit such as `U+0663` and a digit-like character
such as `U+00B2`, which is why the shell side spells it `[0-9]` like the JS
side's `\d`.) `0` means "already over budget" and blocks immediately; it is the
test seam, not a setting to use.

**A value above the ceiling is clamped, not honoured**, with a one-line notice
on stderr (once per process). `DEVEXP_SCAN_BUDGET_CEILING_MS` may *lower* the
ceiling and never raise it — the worst an ambient value can do is make a guard
block sooner — which is what lets the suites watch a clamped budget bite without
waiting 44 seconds for one. A budget at or above the registered hook timeout
would reinstate the bug this exists to prevent: Claude Code would cancel the
guard first, and a cancelled command hook does not block the tool call. The
ceiling sits just under the registered 45 s, and `scan-budget.test.sh` and the Go
registry test both fail if a timeout ever drops to or below it. opencode has no
such timeout, but shares the ceiling: a ten-minute budget there is a tool call
that can stall for ten minutes.

15 s is sized from the worst cases measured on the crafted inputs the timing
tests use — about 1 s for a 2 MB write through `secret-in-write-guard`, about
1.7 s for a 1 MB command through `dangerous-cmd-guard`, under 0.1 s for ordinary
input — and sits above the ceilings those suites already accept as "not slow"
(8 s for a 2 MB write, 15 s for a 400 KB pipeline), so a much slower machine
still never trips it.

**The hook timeout.** Each of these guards sets `claude_code.timeout: 45` in the
registry — three times the default budget, and just above the ceiling — so the
guard's own exit 2 always lands before Claude Code cancels it. The installer writes the field into the registration and
brings an existing one to the registry's value, so a machine installed before
this existed stops running on the 600 s default at its next install.

**How it is enforced.**

| | Claude Code | opencode |
|---|---|---|
| Mechanism | `scan-budget.sh` re-runs the guard under a `python3` watchdog in a session of its own and `SIGKILL`s the process group at the deadline | a deadline started at handler entry, checked as the scan runs; the check throws a `ScanBudgetError`, which is how `tool.execute.before` refuses a call |
| Covers | the whole hook run — reading the envelope, `json.load`, the regex work and every `grep` | the scan, at the granularity of one unit of work: one pattern, one rule against one line, one token, and the masking pass `dangerous-cmd-guard` runs first |
| Cost | one extra `python3` **and** one extra `bash` — the guard is re-run as a child, not `exec`'d — so roughly **+60 to +85 ms** per guarded tool call on current hardware, about double a guard's run (median of 30 warmed runs against `origin/main`, same machine: `dangerous-cmd-guard` 66 → 129 ms, `secret-guard` 46 → 130 ms, `secret-in-write-guard` 46 → 130 ms; one Bash tool call, two guards in parallel, 66 → 130 ms. An independent run on the same head measured 69 → 144, 50 → 135 and 50 → 137 ms) | **under 0.05 ms** of clock reads on any input the guards accept — counted, not timed, and a floor rather than the whole cost (below) |
| On a hit | exit 2 with a message naming the budget | a thrown block with the same message |

**How often the opencode side looks at the clock, and what that costs.** Count
the reads rather than timing them: on a 250 ms scan, end-to-end timing cannot
resolve the difference at all — paired runs of the pre-#162 handlers against the
current ones swing between −3% and +12% from run to run, which is GC and JIT
variance, not the budget. The counts are deterministic and reproduce exactly:

| Input | Clock reads, sampled | At ~22 ns each |
|---|---|---|
| an 800k-token command | 145 (134 of them the masking pass) | 0.003 ms of a 277 ms scan |
| a 200k-line command | 2,025 | 0.045 ms of a 183 ms scan |
| `ls -la` | 13 | 0.0003 ms |

That is the row above — and it is a **floor**, not the whole of it: what is
counted is the clock reads, not the per-unit branch that decides whether to read
the clock, the sampling counter it tests, or the deadline object each handler
builds. Those are cheap enough to sit under end-to-end noise, which is exactly
why they cannot be quoted as a measured number here.

Checking at *every* token instead is what costs something real: 800k reads is about 18 ms on that command, and measured against the
sampled code it came out at **6 to 10%** where the token loop dominates (a
200k-line command 187 → 206 ms, a 200k-token read 33.4 → 35.3 ms) — unsample the
masking pass as well and an 800k-token command costs about **45%** more. So
there is one rule rather than a choice per guard: check every unit where units
are few and each is expensive (the 11 regexes of a write), and sample every 1024
where units are many and each is cheap (a token, a line of a command that may
hold hundreds of thousands). The masking pass is sampled by position, every
65536 characters of the parse and nodes of the walk. Either way the overshoot is
one unit of work.

A single regex call cannot be interrupted from inside JavaScript, so the opencode
side gives up at the first check after the budget rather than mid-pattern. That
side has no fail-open path to begin with: the outcome there is a refused call,
never one that proceeds unscanned. A spent budget throws a distinct
`ScanBudgetError` so that `maskInert`'s catch — which turns anything the parser
refuses into "scan the whole command" — lets it past instead of swallowing it.

The shell twin also blocks on any child status that is neither allow (0) nor
block (2), and when the watchdog itself cannot run — a guard whose decision
cannot be read must not be taken for "allowed". The same goes for the window
before the budget exists: each guard opens with a prologue trap, because an
`if ! . …` cannot floor it (under `set -e` bash leaves the script where the `.`
failed, and for a missing, unreadable or unparsable file it then reports 0 to an
EXIT trap, which reads as *allow*). Reaching that trap at all is a block. The
marker that tells the budgeted run apart travels in **argv**, not the
environment, so an ambient variable — a settings `env` entry, a shell profile, a
CI image — cannot switch the budget off. A second marker, a depth counter, *is*
read from the environment, because the only thing it can do is block: if the
argv marker ever stopped being recognised, each budgeted run would start a
watchdog of its own and the guard would fork without bound (a watchdog kills
only its own child's process group, and every level makes a new session). At the
limit the guard stops with an internal error instead of multiplying.

**Where the twins differ.** The Claude Code budget starts before the guard can
tell which tool it was handed and covers process startup; the opencode budget
starts once the module has seen a tool it scans. With a real budget that makes no
difference; with a budget of a millisecond or two it does, which is why the
parity tests use a zero budget or the real one.

---

### Latency is a contributor's obligation

A budget hit **blocks**, so guard latency is not a comfort property. A guard
that grows slower does not make the session slower — past the budget it starts
**denying legitimate tool calls**, with a message about a budget the user did
not set and cannot see the cause of.

That matters most to the thing contributors most often want to do here: widen a
pattern set. Every pattern added to `secret-guard`,
`secret-in-write-guard` or `dangerous-cmd-guard` spends budget that nobody
re-measures by hand.

So it is measured on every run. `hooks/claude-code/scan-latency.test.sh` and
`hooks/opencode/scan-latency.test.js` drive each fail-closed guard on the worst
realistic inputs — a 2 MB write, a 400 KB pipeline, a 1 MB command line, and the
ordinary small call every session pays constantly — and fail when a guard
consumes more than **half** its budget.

Half, not all, is the whole design. Failing at the budget would mean the first
signal of a too-slow guard is a user's blocked tool call; failing at half means
it is a red build naming the guard, with 2x of real budget still in hand. The
suites print the percentage consumed on every run, pass or fail, so growth is
visible as a trend well before it is a failure.

Two consequences when you touch a guard:

- **Widening a pattern set requires re-running these suites** and reading the
  percentages, not just the pass/fail. A jump from 7% to 30% passes and is still
  the story.
- **Do not raise `DEVEXP_SCAN_BUDGET_DEFAULT_MS` to make this pass.** The
  ceiling exists because a budget at or above the hook `timeout` reinstates the
  bug the budget prevents — Claude Code cancels the guard first, and a cancelled
  command hook does not block. If a guard genuinely needs more room, that is a
  decision about the guard, made deliberately.

The two suites measure their own runtimes and are not comparable to each other:
a Claude Code hook is a fresh process per tool call and really does pay bash and
python3 startup every time, while the opencode plugin loads once and runs
in-process thereafter.


## Proof of Work

**A guard exits 0 only against proof that its own scanning code ran** (#168).

The Claude Code guards parse and match in a program they run through an
interpreter found on `PATH`, and the shell can read only that program's exit
status. So anything on `PATH` that reported success without doing the work — a
wrapper, a shim, a broken virtualenv, a stand-in that does nothing — read as
"the scan found nothing", and the tool call went through unscanned. The budget
widened it: the watchdog runs through the same interpreter, so a stand-in
answered before the guard had read the envelope at all.

Two things now have to report back, because either can be replaced on its own:

| | What it proves | Channel |
|---|---|---|
| The guard's own scan | the scanning program ran to the end and has a verdict | the first line of the output the guard already captures; `devexp_scan_result` blocks when it is missing and strips it before the verdict is read |
| The budget watchdog | it started the guarded run and has its status in hand | a descriptor opened for it alone (`DEVEXP_SCAN_BUDGET_PROOF_FD`), so the guarded run never inherits it and the guard's stdout still passes through untouched; exit 0 without it blocks |

Both tokens are minted per invocation, so nothing can carry one in advance —
not a guess at the shape, and not a real token captured from an earlier
invocation, which belongs to a run that is over and is refused by the next one.
Neither token is something a program produces on the way past either: silence,
an empty line, a generic success message, an echo of the guard's input or of its
arguments, a crash part-way through the scan, and a wrapper that runs some other
program all arrive without the token, and all of them block. Each token is
matched whole, so a marker with anything around it is not one.

The watchdog's descriptor reaches the watchdog and nothing else, which is a
property of `close_fds` on its `Popen` and is spelled out there rather than
inherited from a default. It matters because the guard reads that channel to
end-of-file: anything the guarded run leaves behind that held the descriptor
would keep the guard waiting past its budget and past the hook timeout — the
#162 fail-open, reached by another road. Both halves are pinned by tests.

The channel is a duplicate of the guard's own stdout, so a caller that provides
none — a harness, a wrapper — would once have ended the guard mid-prologue with
a raw shell error. The guard asks first, quietly, and sends the guarded run's
stdout to `/dev/null` when there is nowhere else for it to go, so a missing
stdout costs nothing but that output.

What this does **not** stop is a program written to imitate the protocol on
purpose: the program that produces the proof is the one under suspicion, so
there is no channel it cannot see. The property is *the scanning code ran*, not
*the interpreter is honest*. Pinning an absolute interpreter path is not the
answer either — it breaks the virtualenvs and version managers people actually
use.

**`grep` is proved the same way** in `dangerous-cmd-guard`, where `matches`
reads its exit status and nothing else. v0.9.1 made a grep *error* (a status
above 1) block, but "no match" was still believed, so a `grep` that answered "no
match" to everything would have reported every command as clean.

Before the patterns run, the guard asks three questions whose answers it knows,
against a subject made up on the spot: a hit, a miss, and a case-insensitive
hit. Three things make them worth anything.

**They go through `devexp_grep`**, the one place a pattern is handed to grep —
the same `-q`, the same `-e`, the same here-string that every real check uses. A
question asked in some other mode certifies a code path the guard never takes: a
grep honest under `-c` and blind under `-q` passes such a check and then reports
every blocked pattern as clean, which is what a first version of this did. The
suite fails if a second `grep` invocation appears anywhere in the guards or the
helper, because the funnel is what the probes rest on.

**They use the same regular-expression vocabulary as the patterns.** Sharing the
call shape is not sharing the dialect. `\s`, `\b` and `\S` are GNU extensions:
a strict-POSIX or busybox-style grep reads them as literals and quietly
under-matches every pattern that uses one — no error, no match, and by accident
rather than design. A grep that answered all three probes and refused `\s` let
through every dangerous command tested. So each probe pattern now carries `\s`,
`\b`, `\S`, a POSIX class, a bracket range, a literal brace, alternation, a
group, `+`, `*`, `?` and both anchors. The suite reads the real patterns and the
probe patterns out of the guard and fails when a construct appears in the first
and in none of the second, so adding a pattern that uses something new is
visible there rather than on somebody's PATH. A dropped `-E` fails the probes
directly, whatever a given grep does with a basic regular expression that
contains `(`.

**The subject is two lines and the answer is on the second**, because a grep
that only ever reads the first line of its input would otherwise pass every
probe and then miss any dangerous command that is not on line 1.

Each probe is the only one that catches something, so none is decoration:
removing any of the three lets one of the suite's stand-ins through.

So the claim is bounded, and this is its shape: **a grep that answers wrongly in
the mode or the dialect the checks use is caught** — never matching, always
matching, blind or always-true under `-q`, blind under `-i`, dropping `-E`,
refusing a construct the patterns use, reading only the first line, erroring, or
returning a status that carries no information. What is not caught is a grep
that answers every probe correctly and then lies about one particular pattern:
that is the same class as an interpreter built to imitate the protocol, and it
is deliberate, not accidental.

**Cost:** no new process except the three `grep` probes, and no new interpreter
start. Measured against v0.9.3 on one machine, 40 paired runs per case:
`secret-guard` and `secret-in-write-guard` **+1 ms** (132 → 133 ms),
`dangerous-cmd-guard` **+6 ms** (128.8 → 134.7 ms), one Bash tool call running
two guards at once **+3 ms** (186.9 → 189.5 ms). Timed on their own the three
probes are 4.9 ms of `grep` against the 2.0 ms the single count-mode question
cost.

That is the median. The distribution has a tail this machine shows in v0.9.3
too: a run occasionally costs ~50 ms more than the rest, and two more
short-lived processes make hitting it likelier — 2 runs in 40 became 14, and for
the two-guard call 1 in 40 became 17. Bare `grep` spawns are not bimodal, so the
tail belongs to the environment rather than to the probes; what the probes do is
buy more tickets in it. Against the +60 to +85 ms the budget itself costs, and
against a guard that reports every command clean, that is the trade this makes.

**opencode needs none of this.** Its three `fail_closed` guards are in-process
JavaScript: no child process, no interpreter resolved from `PATH`, and a refusal
is a thrown error rather than an exit status someone else can produce. The two
twins therefore differ here on purpose, and `interpreter-proof.test.sh` covers
the shell side alone.

---

## CLI Compatibility

| | Claude Code | opencode | Kimi Code CLI | Pi |
|---|---|---|---|---|
| Hook scripts | `hooks/claude-code/*.sh` (one per hook) | `hooks/opencode/*.js` (one module per hook) | the same `hooks/claude-code/*.sh`, behind `hooks/kimi/adapter.sh` | the same `hooks/opencode/*.js`, behind `hooks/pi/devexp-extension.js` |
| Entry point | Each script registered separately in `settings.json` | `devexp-plugin.js` composes the modules listed in `devexp/hooks.json`; file events arrive through `event` → `file.edited` | Each command registered separately in the marked `[[hooks]]` block of `config.toml` | `devexp-extension.js` composes the modules listed in `devexp/hooks.json`; `tool_call` → `tool.execute.before`, `tool_result` of a write/edit → `file.edited` |
| Installed by `./install.sh` | Yes — enabled hooks, into `~/.claude/settings.json` | Yes — selected modules, into `~/.config/opencode/plugins/` (`devexp.js` + `devexp/`) | Yes — the adapter, the selected guards and `scan-budget.sh` copied into `$KIMI_CODE_HOME/hooks/`, then registered in `config.toml` | Yes — selected modules, into `$PI_CODING_AGENT_DIR/extensions/` (`devexp.js` + `devexp/`) |
| Runs from | the install root (clone or user cache) | the installed plugin directory | a **copy** under the Kimi root — a command Kimi cannot run is an allow | the installed extension directory |
| Selection | `claude_code.enabled` if set, else `enabled`, minus `hooks.disabled` / wizard deselection | `opencode.enabled` if set, else `enabled`, minus `hooks.disabled` / wizard deselection — so the `graphify-*` hooks are on (turn them off with `hooks.disabled`) | `kimi.enabled` if set, else `enabled`, minus `hooks.disabled` / wizard deselection; a hook with no `kimi` block is simply absent | `pi.enabled` if set, else opencode's selection, minus `hooks.disabled` / wizard deselection |
| Hook disabled after install | Stays registered in `settings.json` | Removed on the next install | Removed on the next install, registration and copied script alike | Removed on the next install |
| Block mechanism | `exit 2` + stderr | `throw new Error(...)` | `exit 2` + stderr (trimmed, and shown as the reason) | the module's `throw`, returned to Pi as `{ block: true, reason }` |
| Confirm/ask | `permissionDecision: "ask"` JSON output | Not supported — hard block instead | Not supported — Kimi runs an ask as an allow, so the adapter hard-blocks instead | Not supported — hard block, as under opencode |
| Timeout behaviour | A timed-out hook does not block | n/a | A timed-out, unstartable or oddly-exiting hook is an **allow**; the registration's timeout clears the scan-budget ceiling | n/a — the modules run in Pi's process; `pi -ne` (no extensions) turns them all off |

---

## Adding a New Hook

1. Create `hooks/claude-code/<hook-name>.sh`:
   ```bash
   #!/usr/bin/env bash
   set -euo pipefail
   input=$(cat)
   # hard block: echo "reason" >&2; exit 2
   # soft block: python3 -I -c "import json; print(json.dumps({'hookSpecificOutput': {'permissionDecision': 'ask'}}))"
   # tool values go in as data, never into program text — see docs/development/hook-authoring-guide.md
   exit 0
   ```

2. Create `hooks/opencode/<hook-name>.js`:
   ```js
   export async function myHookName(_ctx) {
     return {
       'tool.execute.before': async (input, output) => {
         // throw new Error('reason') to block
       },
     };
   }
   ```

3. Add the entry to `hooks/registry.json`, including the opencode mapping — `opencode.module`, `opencode.export`, and `opencode.fail_closed: true` for security guards. `devexp-plugin.js` is never edited per hook.

   Decide the **Kimi** block in the same commit. Either a `kimi` block with an `event`, an **anchored** `matcher`, the `script` and a `timeout` above the scan budget — or `kimi.enabled: false` with a `reason` saying what Kimi does that makes the hook meaningless there. An on-save hook and an ask-only hook are always the second kind. No block at all means the hook is simply absent for Kimi, which says nothing to the user; a block with a reason says it on the run that would have installed it.

   A **security guard** also takes a [scan budget](#the-scan-budget): source `scan-budget.sh` and call `devexp_scan_budget <hook-name> "$@"` at the top of the `.sh` (copy the block from an existing guard, including its fail-closed load), start a budget in the `.js` handler and check it at every unit of the scan, and give the registry entry a `claude_code.timeout` above the budget. `scan-budget.test.sh` fails if a `fail_closed` guard has no such timeout.

   It also owes a [proof of work](#proof-of-work): pass `"$DEVEXP_SCAN_PROOF"` to its scanning program, have that program write the token as the first line of its output once the scan is over, and hand the output to `devexp_scan_result <hook-name>` before reading the verdict out of `devexp_scanned`. `interpreter-proof.test.sh` fails if a `fail_closed` guard skips it.

4. Add mirrored tests (`<hook-name>.test.sh` / `<hook-name>.test.js`), a `check` line in `hooks/claude-code/fail-closed.test.sh`, a case in `hooks/kimi/runner.test.sh` if Kimi installs it, and update this catalog, the file tree above and the hook counts — see [workflows → Add a hook](../guides/workflows.md#add-a-hook).

5. `chmod +x hooks/claude-code/<hook-name>.sh` and run `./install.sh`.

Full guide: [`docs/development/hook-authoring-guide.md`](../development/hook-authoring-guide.md)
