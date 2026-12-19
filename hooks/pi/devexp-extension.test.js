/**
 * Tests for devexp-extension.js — the Pi entry that runs devexp's opencode
 * hook modules.
 * Run: node hooks/pi/devexp-extension.test.js
 *
 * Each case builds the installed layout in a temp dir and imports the entry
 * from there, as Pi would:
 *
 *   <tmp>/package.json               {"type":"module"} so Node loads the entry as ESM
 *   <tmp>/extensions/devexp.js       copy of devexp-extension.js
 *   <tmp>/extensions/devexp/         selected modules, utils.js, package.json,
 *                                    probe modules and hooks.json
 *
 * and drives it through a stub of Pi's extension API that records the
 * handlers it subscribes and lets each case fire tool_call / tool_result.
 */
import { copyFileSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'fs';
import { homedir, tmpdir } from 'os';
import { dirname, join } from 'path';
import { fileURLToPath, pathToFileURL } from 'url';

import { editText, resolvePiPath, toOpencode } from './devexp-extension.js';

const HERE = dirname(fileURLToPath(import.meta.url));
const OPENCODE = join(HERE, '..', 'opencode');

let pass = 0;
let fail = 0;
function check(name, ok, detail = '') {
  if (ok) { pass++; return; }
  fail++;
  console.log(`FAIL ${name}${detail ? ` — ${detail}` : ''}`);
}

// Strings the guards look for, assembled here so this file never holds them.
const FAKE_KEY = 'AK' + 'IA' + 'Z3Q7K2M9WXR4TB6P';
const FORCE_PUSH = 'git push --' + 'force origin main';

const GUARDS = [
  { name: 'secret-guard', module: 'secret-guard.js', export: 'secretGuard', failClosed: true },
  { name: 'dangerous-cmd-guard', module: 'dangerous-cmd-guard.js', export: 'dangerousCmdGuard', failClosed: true },
  { name: 'secret-in-write-guard', module: 'secret-in-write-guard.js', export: 'secretInWriteGuard', failClosed: true },
];

let seq = 0;
/** Builds an installed layout and returns the loaded entry plus a Pi stub. */
async function install({ selection, copy = GUARDS.map((g) => g.module), extra = {} }) {
  const root = mkdtempSync(join(tmpdir(), 'devexp-pi-'));
  const ext = join(root, 'extensions');
  const dir = join(ext, 'devexp');
  mkdirSync(dir, { recursive: true });
  writeFileSync(join(root, 'package.json'), '{ "type": "module" }\n');
  copyFileSync(join(HERE, 'devexp-extension.js'), join(ext, 'devexp.js'));
  for (const f of ['utils.js', 'package.json', ...copy]) copyFileSync(join(OPENCODE, f), join(dir, f));
  for (const [name, content] of Object.entries(extra)) writeFileSync(join(dir, name), content);
  if (selection !== undefined) writeFileSync(join(dir, 'hooks.json'), typeof selection === 'string' ? selection : JSON.stringify(selection));

  const handlers = {};
  const pi = { on: (event, fn) => { handlers[event] = fn; } };
  // A query string defeats the ESM cache, so each case loads its own copy.
  const mod = await import(pathToFileURL(join(ext, 'devexp.js')).href + `?case=${seq++}`);
  const errors = [];
  const origError = console.error;
  console.error = (...a) => errors.push(a.join(' '));
  try {
    await mod.default(pi);
  } finally {
    console.error = origError;
  }
  return {
    root,
    errors,
    call: (toolName, input, cwd = root) => handlers.tool_call({ toolName, input, toolCallId: 'c1' }, { cwd }),
    result: (toolName, input, isError = false, cwd = root) =>
      handlers.tool_result({ toolName, input, isError, content: [] }, { cwd }),
    handlers,
    cleanup: () => rmSync(root, { recursive: true, force: true }),
  };
}

// ── Pure mapping ──────────────────────────────────────────────────────────────

check('resolvePiPath: relative against cwd', resolvePiPath('a/b.txt', '/w') === '/w/a/b.txt');
check('resolvePiPath: absolute kept', resolvePiPath('/x/y', '/w') === '/x/y');
check('resolvePiPath: ~ expanded', resolvePiPath('~/.env', '/w') === join(homedir(), '.env'));
check('resolvePiPath: leading @ dropped', resolvePiPath('@src/x.js', '/w') === '/w/src/x.js');
check('resolvePiPath: unicode space folded', resolvePiPath('my\u00A0file', '/w') === '/w/my file');
check('resolvePiPath: empty stays empty', resolvePiPath('', '/w') === '' && resolvePiPath(undefined, '/w') === '');

check('editText: edits array', editText({ edits: [{ oldText: 'a', newText: 'b' }, { oldText: 'c', newText: 'd' }] }) === 'b\nd');
check('editText: edits as JSON string', editText({ edits: JSON.stringify([{ oldText: 'a', newText: 'x' }]) }) === 'x');
check('editText: a single edit object', editText({ edits: { oldText: 'a', newText: 'y' } }) === 'y');
check('editText: a non-JSON string is scanned as is', editText({ edits: 'raw text' }) === 'raw text');
check('editText: legacy top-level newText', editText({ newText: 'z' }) === 'z');

{
  const m = toOpencode('read', { path: '.env' }, '/w');
  check('toOpencode: read → filePath', m.tool === 'read' && m.args.filePath === '/w/.env');
  const w = toOpencode('write', { path: 'f', content: 'c' }, '/w');
  check('toOpencode: write → filePath + content', w.tool === 'write' && w.args.filePath === '/w/f' && w.args.content === 'c');
  const e = toOpencode('edit', { path: 'f', edits: [{ oldText: 'a', newText: 'n' }] }, '/w');
  check('toOpencode: edit → newString', e.tool === 'edit' && e.args.newString === 'n');
  check('toOpencode: find → glob', toOpencode('find', { pattern: '*.js' }, '/w').tool === 'glob');
  check('toOpencode: bash', toOpencode('bash', { command: 'ls' }, '/w').args.command === 'ls');
  const other = toOpencode('custom_tool', { a: 1 }, '/w');
  check('toOpencode: unknown tools pass through', other.tool === 'custom_tool' && other.args.a === 1);
  check('toOpencode: missing input is safe', toOpencode('bash', undefined, '/w').args.command === '');
}

// ── The real guards, through Pi's events ──────────────────────────────────────

{
  const t = await install({ selection: GUARDS });
  const env = await t.call('read', { path: '.env' });
  check('secret-guard blocks reading .env', env?.block === true && /secret-guard/.test(env.reason), JSON.stringify(env));
  check('a block does not end the session', env?.terminate === undefined);
  const push = await t.call('bash', { command: FORCE_PUSH });
  check('dangerous-cmd-guard blocks a force push', push?.block === true && /dangerous-cmd-guard/.test(push.reason), JSON.stringify(push));
  const write = await t.call('write', { path: 'leak.txt', content: `key = ${FAKE_KEY}\n` });
  check('secret-in-write-guard blocks a write', write?.block === true && /secret-in-write-guard/.test(write.reason), JSON.stringify(write));
  const edit = await t.call('edit', { path: 'x.py', edits: JSON.stringify([{ oldText: 'a', newText: `k='${FAKE_KEY}'` }]) });
  check('secret-in-write-guard blocks an edit sent as a JSON string', edit?.block === true, JSON.stringify(edit));
  const ok = await t.call('bash', { command: 'echo fine' });
  check('an ordinary call is allowed', ok === undefined, JSON.stringify(ok));
  const okWrite = await t.call('write', { path: 'ok.py', content: 'x = 1\n' });
  check('an ordinary write is allowed', okWrite === undefined, JSON.stringify(okWrite));
  t.cleanup();
}

// ── Failing closed ────────────────────────────────────────────────────────────

{
  const t = await install({ selection: undefined });
  const r = await t.call('bash', { command: 'echo fine' });
  check('no hooks.json blocks every call', r?.block === true && /misconfigured/.test(r.reason), JSON.stringify(r));
  t.cleanup();
}
{
  const t = await install({ selection: '[]' });
  const r = await t.call('read', { path: 'README.md' });
  check('an empty hooks.json blocks every call', r?.block === true, JSON.stringify(r));
  t.cleanup();
}
{
  const t = await install({ selection: [GUARDS[0]], copy: [] });
  const r = await t.call('bash', { command: 'echo fine' });
  check('a security guard that fails to load blocks every call', r?.block === true && /failed to load/.test(r.reason), JSON.stringify(r));
  t.cleanup();
}
{
  const t = await install({
    selection: [{ name: 'lint-on-save', module: 'lint-on-save.js', export: 'lintOnSave' }],
    copy: [],
  });
  const r = await t.call('bash', { command: 'echo fine' });
  check('an advisory module that fails to load is skipped, not blocking', r === undefined, JSON.stringify(r));
  check('…and the skip is logged', t.errors.some((e) => /lint-on-save/.test(e)), JSON.stringify(t.errors));
  t.cleanup();
}
{
  const t = await install({ selection: [{ name: 'x', module: '../escape.js', export: 'x' }], copy: [] });
  check('a module path outside devexp/ is refused (logged)', t.errors.some((e) => /not a bare file name/.test(e)));
  const t2 = await install({ selection: [{ name: 'secret-guard', module: '../escape.js', export: 'secretGuard' }], copy: [] });
  const r = await t2.call('bash', { command: 'echo fine' });
  check('…and for a guard it blocks', r?.block === true, JSON.stringify(r));
  t.cleanup();
  t2.cleanup();
}
{
  const t = await install({ selection: [42], copy: [] });
  const r = await t.call('bash', { command: 'echo fine' });
  check('an entry that is not a hook entry blocks', r?.block === true, JSON.stringify(r));
  t.cleanup();
}

// ── On-save handlers through tool_result ──────────────────────────────────────

{
  const probe = `export async function probe() {
  return { 'file.edited': async (e) => { (globalThis.__devexpEdited ??= []).push(e.file); } };
}
export async function thrower() {
  return { 'file.edited': async () => { throw new Error('boom'); } };
}
`;
  globalThis.__devexpEdited = [];
  const t = await install({
    selection: [
      { name: 'thrower', module: 'probe.js', export: 'thrower' },
      { name: 'probe', module: 'probe.js', export: 'probe' },
    ],
    copy: [],
    extra: { 'probe.js': probe },
  });
  const origError = console.error;
  console.error = () => {};
  const ret = await t.result('write', { path: 'src/a.js', content: 'x' });
  await t.result('edit', { path: '/abs/b.js', edits: [] });
  await t.result('write', { path: 'failed.js' }, true);
  await t.result('read', { path: 'c.js' });
  // The handlers run after the event returns; give the queue its turns.
  for (let i = 0; i < 20 && globalThis.__devexpEdited.length < 2; i++) await new Promise((r) => setTimeout(r, 10));
  console.error = origError;
  check('tool_result never changes the result', ret === undefined);
  check('a write and an edit reach file.edited, as absolute paths, in order',
    JSON.stringify(globalThis.__devexpEdited) === JSON.stringify([join(t.root, 'src/a.js'), '/abs/b.js']),
    JSON.stringify(globalThis.__devexpEdited));
  check('a handler that throws does not stop the next one', globalThis.__devexpEdited.length === 2);
  t.cleanup();
}

console.log(`\n${pass} passed, ${fail} failed`);
process.exit(fail === 0 ? 0 : 1);
