/**
 * devexp-extension.js — entry point for devexp Pi hooks
 *
 * A Pi extension that runs devexp's opencode hook modules, unchanged, by
 * adapting Pi's events to the opencode hook contract. Installed layout:
 *
 *   <extensions>/devexp.js              this file
 *   <extensions>/devexp/hooks.json      the selection, in registry order
 *   <extensions>/devexp/<module>.js     the hook modules, plus utils.js and package.json
 *
 * Pi loads <extensions>/devexp.js and calls its default export with its
 * extension API. It does not load devexp/ on its own: that directory has no
 * index file, and its package.json has no "pi" key.
 *
 * hooks.json has the shape devexp-plugin.js reads — a non-empty JSON array of
 *
 *   { "name": "secret-guard", "module": "secret-guard.js",
 *     "export": "secretGuard", "failClosed": true }
 *
 * and the same rules: `module` must be a bare `.js` file name that resolves
 * inside devexp/.
 *
 * Failure handling — a security guard must never fail open silently:
 *   - hooks.json missing, invalid, not an array, or empty → every tool call is
 *     blocked until devexp is re-installed.
 *   - an entry that is not an object with a string `name` → blocking stub.
 *   - a module that fails to import or initialise is skipped with a logged
 *     error, unless it is fail-closed (`failClosed`, `fail_closed`, or one of
 *     the built-in security guards) — then every tool call is blocked.
 *
 * Runtime:
 *   - `tool_call` → each module's `tool.execute.before`, in selection order.
 *     The first throw blocks the call, and its message is the reason the
 *     model sees — as a thrown error is under opencode. The call is blocked,
 *     not the session: the agent goes on, as it does under every other CLI.
 *   - Pi's tool names and inputs are reshaped into opencode's first
 *     (toOpencode): `read`/`write`/`edit` take `path`, which becomes an
 *     absolute `filePath`; an edit's `edits[].newText` become `newString`;
 *     Pi's `find` is opencode's `glob`.
 *   - `tool_result` of a `write` or `edit` that succeeded → the modules'
 *     `file.edited` handlers with `{ file }`, queued one edit at a time and
 *     run after the event returns, so a linter or test run never holds the
 *     agent. They are advisory: errors are logged, the result is untouched.
 *
 * Tests: node hooks/pi/devexp-extension.test.js
 */

import { readFileSync } from 'fs';
import { homedir } from 'os';
import { isAbsolute, join, resolve } from 'path';

// Defense in depth, as in devexp-plugin.js: these guards fail closed even if
// the failClosed flag was dropped between the registry and hooks.json.
const SECURITY_GUARDS = new Set(['secret-guard', 'secret-in-write-guard', 'dangerous-cmd-guard']);

const MODULE_FILE = /^[A-Za-z0-9][A-Za-z0-9._-]*\.js$/;

// Unicode spaces Pi folds to a plain space before it resolves a path.
const UNICODE_SPACES = /[\u00A0\u2000-\u200A\u202F\u205F\u3000]/g;

/**
 * resolvePiPath — a Pi tool's `path` as the absolute path Pi itself opens:
 * Unicode spaces folded, a leading `@` dropped, `~` expanded against the home
 * directory, and anything relative resolved against the session cwd.
 */
export function resolvePiPath(p, cwd) {
  if (typeof p !== 'string' || p === '') return '';
  let s = p.replace(UNICODE_SPACES, ' ');
  if (s.startsWith('@')) s = s.slice(1);
  if (s === '~') return homedir();
  if (s.startsWith('~/')) s = join(homedir(), s.slice(2));
  if (isAbsolute(s)) return resolve(s);
  return resolve(typeof cwd === 'string' && cwd !== '' ? cwd : process.cwd(), s);
}

/**
 * editText — the text a Pi edit call writes: every `edits[].newText`, one per
 * line. Pi accepts `edits` as an array, a single object, or a JSON string of
 * either (some models send one), and older calls as top-level oldText/newText;
 * all are read here so no form slips past the guard. A string that is not
 * JSON is scanned as it is, which can only make the guard stricter.
 */
export function editText(input) {
  if (!input || typeof input !== 'object') return '';
  let edits = input.edits;
  if (typeof edits === 'string') {
    try {
      edits = JSON.parse(edits);
    } catch {
      return edits;
    }
  }
  if (edits && !Array.isArray(edits) && typeof edits === 'object') edits = [edits];
  const parts = [];
  if (Array.isArray(edits)) {
    for (const e of edits) {
      if (e && typeof e.newText === 'string') parts.push(e.newText);
    }
  }
  if (typeof input.newText === 'string') parts.push(input.newText);
  return parts.join('\n');
}

/**
 * toOpencode — one Pi tool call as the opencode hook modules expect it:
 * `{ tool, args }`. A tool the modules do not know is passed through under
 * its own name with its own input, so a module that ignores it ignores it.
 */
export function toOpencode(toolName, input, cwd) {
  const args = input && typeof input === 'object' ? input : {};
  switch (toolName) {
    case 'bash':
      return { tool: 'bash', args: { command: typeof args.command === 'string' ? args.command : '' } };
    case 'read':
      return { tool: 'read', args: { filePath: resolvePiPath(args.path, cwd) } };
    case 'write':
      return { tool: 'write', args: { filePath: resolvePiPath(args.path, cwd), content: typeof args.content === 'string' ? args.content : '' } };
    case 'edit':
      return { tool: 'edit', args: { filePath: resolvePiPath(args.path, cwd), newString: editText(args) } };
    case 'grep':
      return { tool: 'grep', args: { pattern: args.pattern, path: args.path } };
    case 'find':
      return { tool: 'glob', args: { pattern: args.pattern, path: args.path } };
    default:
      return { tool: toolName, args: { ...args } };
  }
}

const misconfigured = (why) =>
  `[devexp] Pi extension is misconfigured (${why}) — re-run devexp install. Blocking to be safe.`;

const blockAll = (message) => ({
  'tool.execute.before': async () => {
    throw new Error(message);
  },
});

/**
 * loadModules — the selected hook modules from dir, by devexp-plugin.js's
 * rules. Returns [{ name, hooks }]; a module that must fail closed and could
 * not load is replaced by a stub that blocks every tool call.
 */
export async function loadModules(dir, ctx) {
  let entries;
  try {
    entries = JSON.parse(readFileSync(new URL('hooks.json', dir), 'utf8'));
  } catch {
    entries = null;
  }
  if (!Array.isArray(entries) || entries.length === 0) {
    return [{ name: 'devexp', hooks: blockAll(misconfigured('devexp/hooks.json unreadable')) }];
  }

  const loaded = [];
  for (const [i, entry] of entries.entries()) {
    const isEntry = entry !== null && typeof entry === 'object' && !Array.isArray(entry) &&
      typeof entry.name === 'string' && entry.name !== '';
    if (!isEntry) {
      loaded.push({ name: `entry ${i}`, hooks: blockAll(misconfigured(`devexp/hooks.json entry ${i} is not a hook entry`)) });
      continue;
    }

    const { name } = entry;
    const failClosed = entry.failClosed === true || entry.fail_closed === true || SECURITY_GUARDS.has(name);
    try {
      const file = entry.module;
      if (typeof file !== 'string' || !MODULE_FILE.test(file)) {
        throw new Error(`module ${JSON.stringify(file)} is not a bare file name inside devexp/`);
      }
      const url = new URL(file, dir);
      if (url.protocol !== 'file:' || !url.href.startsWith(dir.href)) {
        throw new Error(`module ${JSON.stringify(file)} resolves outside devexp/`);
      }
      const mod = await import(url.href);
      const factory = mod[entry.export];
      if (typeof factory !== 'function') throw new Error(`export ${entry.export} is not a function`);
      loaded.push({ name, hooks: (await factory(ctx)) ?? {} });
    } catch (err) {
      if (failClosed) {
        loaded.push({
          name,
          hooks: blockAll(
            `[devexp ${name}] internal error — the guard failed to load, so it did not run. ` +
            `Blocking to be safe: ${err?.message ?? err}`
          ),
        });
      } else {
        console.error(`[devexp ${name}] failed to load; skipped: ${err?.message ?? err}`);
      }
    }
  }
  return loaded;
}

/**
 * register — subscribes the loaded modules to a Pi extension API. Split from
 * the default export so a test can hand it modules and a stub API.
 */
export function register(pi, loaded, state) {
  pi.on('tool_call', async (event, ctx) => {
    if (typeof ctx?.cwd === 'string' && ctx.cwd !== '') state.cwd = ctx.cwd;
    const { tool, args } = toOpencode(event?.toolName, event?.input, state.cwd);
    const input = { tool, callID: event?.toolCallId };
    const output = { args };
    for (const m of loaded) {
      const before = m.hooks['tool.execute.before'];
      if (typeof before !== 'function') continue;
      try {
        await before(input, output);
      } catch (err) {
        return { block: true, reason: String(err?.message ?? err) };
      }
    }
    return undefined;
  });

  // Edits are handled one at a time, in order, off Pi's result path.
  let fileEdits = Promise.resolve();

  pi.on('tool_result', async (event, ctx) => {
    if (typeof ctx?.cwd === 'string' && ctx.cwd !== '') state.cwd = ctx.cwd;
    if (event?.isError) return undefined;
    if (event?.toolName !== 'write' && event?.toolName !== 'edit') return undefined;
    const file = resolvePiPath(event?.input?.path, state.cwd);
    if (!file) return undefined;
    const handlers = loaded.filter((m) => typeof m.hooks['file.edited'] === 'function');
    if (handlers.length === 0) return undefined;

    fileEdits = fileEdits
      .then(() => new Promise((done) => setImmediate(done)))
      .then(async () => {
        for (const m of handlers) {
          try {
            await m.hooks['file.edited']({ file });
          } catch (e) {
            console.error(`[devexp ${m.name}] file.edited failed: ${e?.message ?? e}`);
          }
        }
      })
      .catch(() => {});
    return undefined;
  });
}

export default async function devexp(pi) {
  const dir = new URL('./devexp/', import.meta.url);
  const state = { cwd: process.cwd() };
  // The modules read ctx.directory only to resolve a relative edited path;
  // every path this entry hands them is already absolute, so it is the
  // session cwd as last seen.
  const ctx = {
    get directory() {
      return state.cwd;
    },
  };
  const loaded = await loadModules(dir, ctx);
  register(pi, loaded, state);
}
