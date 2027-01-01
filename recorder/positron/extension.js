// kton recorder for Positron.
//
//  - writes where each executed piece of R code came from (file, lines, Quarto chunk) next to
//    the recorder's logs; ktonwatch attaches it to the command by time (S6)
//  - a status bar switch: recording on/off for every R session at once (a PAUSED file the shim
//    and ktonrec look at), without restarting anything
//  - a "kton" side bar: the projects and their files (results, what came in, intermediates)
//  - a file's story as an editor tab, step by step from the start up to where kton already has
//    it; the person describes each step, then reproduces it or publishes it from there
//  - the big view (ktonwatch's viewer, started if it is not running) in the browser or a panel
//  - a doctor badge in the status bar: `cockpit doctor` for the cockpit repository of the file
//    in front, ready / not ready / failing at a glance, the steps in its tooltip
//  - `cockpit publish` runs in a visible terminal; a reproduction runs the recipe in an empty
//    directory
//
// It runs in the remote (WSL) extension host, where R, the logs and ktonwatch live.
const vscode = require('vscode');
const nr = require('./newrun');
const fs = require('fs');
const os = require('os');
const path = require('path');
const http = require('http');
const crypto = require('crypto');
const { spawn, execFile } = require('child_process');
const verbs = require('./recorderverbs');
const si = require('./improvesignin');
const words = require('./words');
const runsteps = require('./runsteps');
const storystate = require('./storystate');
const tokenfile = require('./tokenfile');

const cfg = () => vscode.workspace.getConfiguration('kton.recorder');
const graphView = () => cfg().get('graphView') || 'pmx';
const home = os.homedir();

function traceDir() {
  const configured = cfg().get('traceDir');
  if (configured) return configured;
  const cache = process.env.XDG_CACHE_HOME || path.join(home, '.cache');
  return path.join(cache, 'kton-cockpit', 'trace');
}
const pauseFile = () => path.join(traceDir(), 'PAUSED');
const viewerUrl = () => (cfg().get('viewerUrl') || 'http://127.0.0.1:8378/').replace(/\/?$/, '/');
// the viewer's address (or `rest` under it) as the browser and webviews see it, behind a proxy too (externalurl.js)
const externalViewer = (rest) => require('./externalurl').external(
  (u) => vscode.env.asExternalUri(vscode.Uri.parse(u)).then((x) => x.toString(true)), viewerUrl(), rest || '');
const bin = (name) => cfg().get(name + 'Path') || path.join(home, '.local', 'bin', name);
// improveCmd: a cockpit-improve command, in a cockpit with the improve module (features: improve.backend; asked once
// per cockpit path, again when the setting changes) as `cockpit improve <cmd>` for the module's commands and plain
// `cockpit <verb>` for core verbs (say …); else as before: the separate cockpit-improve, or for an improve-mode
// repository the configured cockpit (fallback). See improvesignin.js.
const improveCmd = async (args, fallback = bin('cockpit-improve')) => si.improveCmd(await verbs.features(bin('cockpit')), bin('cockpit'), fallback, args);

// The improve backend (repo.mode "improve", kton-cockpit-improve) keeps the person's sign-in itself:
// `cockpit-improve login` ("kton: Sign in to improve" runs it) writes it to a store of its own, and every
// cockpit-improve command reads it from there. This extension handles no improve token; IMPROVE_* variables
// the person set pass through in process.env untouched.
// cfgFile: the repository's shared cockpit configuration (ADR-016: under .kton/, its presence marks the root)
const cfgFile = (repo) => path.join(repo, '.kton', 'cockpit.config.json');
function repoMode(repo) {
  try { return (JSON.parse(fs.readFileSync(cfgFile(repo), 'utf8')).repo || {}).mode || ''; } catch (e) { return ''; }
}
// R under the recorder: `cockpit recorder r -- <args>` (it replaced kton-R): the cockpit sets the shim and R's hooks, keeps
// what the caller set (KTON_TRACE_HASH for a reproduction) and becomes R ($KTON_R, else R)
const recordedR = (...args) => [bin('cockpit'), 'recorder', 'r', '--', ...args];

let out;      // output channel
let status;   // status bar item
let panel;    // the observations panel
let doctor;   // the doctor badge

// ------------------------------------------------------------------ origins (S6)
function origin(e) {
  const meta = (e.attribution && e.attribution.metadata) || {};
  const loc = meta.codeLocation;
  const o = {
    ts_ns: Date.now() * 1e6, kind: e.attribution ? e.attribution.source : '',
    language: e.languageId || '', session: e.sessionId || '', execution: e.executionId || '', code: e.code || ''
  };
  if (loc && loc.uri) {
    o.file = loc.uri.fsPath || loc.uri.path;
    const s = loc.range && loc.range.start, en = loc.range && loc.range.end;
    // Positron sends 0:0–0:0 for a Quarto cell: no lines, ktonwatch finds the chunk by its code
    if (s && en && (s.line || en.line || s.character || en.character)) { o.start_line = s.line + 1; o.end_line = en.line + 1; }
  }
  return o;
}

// ------------------------------------------------------------------ recording switch
// Two switches (MH 18.11.: "more control over what is watched"): the global pause (a file the shims
// and ktonrec look at), and the folders ktonwatch records (/api/watched; the shim hashes under them
// when KTON_TRACE_HASH is "@~/.cache/kton-cockpit/watched"). Without a folder list everything is recorded.
const recording = () => !fs.existsSync(pauseFile());
let watched = { set: false, folders: [], keep: [] };
async function readWatched() {
  try { watched = (await getJSON(viewerUrl() + 'api/watched', 3000)) || watched; } catch (e) { /* ktonwatch not up: keep the last */ }
  showStatus();
}
const inFolder = (p, d) => p === d || p.startsWith(d + '/');
const isWatched = (p) => !watched.set || watched.folders.some((d) => inFolder(p, d));
// the folder the person is in: the workspace folder of the active editor, else the first one
function currentFolder() {
  const ed = vscode.window.activeTextEditor;
  const ws = (ed && ed.document.uri.scheme === 'file' && vscode.workspace.getWorkspaceFolder(ed.document.uri)) || (vscode.workspace.workspaceFolders || [])[0];
  return ws ? ws.uri.fsPath : null;
}
function showStatus() {
  const on = recording(), here = currentFolder(), name = here ? path.basename(here) : '';
  const recHere = !here || isWatched(here);
  status.text = !on ? '$(circle-slash) kton off' : recHere ? '$(record) kton' : '$(circle-outline) kton: not here';
  status.tooltip = !on ? 'kton is paused: nothing is recorded (click: choose)'
    : recHere ? `kton is recording${here ? ' ' + name : ''}${watched.set ? '' : ' (every folder: no list of recorded folders yet)'} (click: choose)`
      : `kton does not record ${name}: it is in none of the recorded folders (click: record it)`;
  status.backgroundColor = on ? undefined : new vscode.ThemeColor('statusBarItem.warningBackground');
}
async function setFolder(folder, on) {
  if (!folder) { vscode.window.showWarningMessage('kton: no folder open'); return; }
  if (on && !watched.set) {
    const a = await vscode.window.showInformationMessage(`From now on kton records only the folders you choose, starting with ${path.basename(folder)}. Until now it recorded everywhere.`, { modal: true }, 'Record only chosen folders');
    if (a !== 'Record only chosen folders') return;
  }
  try { watched = await sendJSON('POST', viewerUrl() + 'api/watched', { folder, on }); }
  catch (e) { vscode.window.showErrorMessage(`kton: ${e.message}`); return; }
  showStatus();
  vscode.window.setStatusBarMessage(`kton: ${on ? 'recording' : 'no longer recording'} ${path.basename(folder)} (from the next R session or terminal on)`, 5000);
  if (on) await admitRecorder(folder);
}
// freshInto: a new, empty folder for one `cockpit recorder reproduce` (it refuses a folder that is not empty;
// a name repeats: per minute by default, and reprolocal.js keeps its folder under it) (kton-review #644)
function freshInto(name) {
  const root = path.join(home, '.cache', 'kton-cockpit', 'repro-local');
  fs.mkdirSync(root, { recursive: true });
  return fs.mkdtempSync(path.join(root, name + '-'));
}
// admitRecorder: a cockpit with the recorder's verbs is asked to turn the recorder on in the folder's cockpit
// repository (`cockpit recorder record on`: publish then signs what a result is based on). A cockpit without
// them, or a folder that is no cockpit repository, keeps recording as before: the folder list alone.
async function admitRecorder(folder) {
  if (!fs.existsSync(cfgFile(folder))) return;
  if (!(await verbs.has(bin('cockpit'), 'recorder.record'))) return;
  const a = await verbs.recordOn(bin('cockpit'), folder, process.env);
  if (a.error) { out.appendLine(`kton: cockpit recorder record on in ${folder}: ${a.error}`); vscode.window.showWarningMessage(`kton: the recorder is not on for publishing in ${path.basename(folder)}: ${String(a.error).replace(/[.\s]+$/, '')}. Run cockpit recorder doctor there for the fix.`); return; }
  if (!a.already) vscode.window.showInformationMessage(`kton: ${a.says || 'recorder admitted'}`);
}
async function recordingMenu() {
  await readWatched();
  const here = currentFolder(), on = recording();
  const items = [];
  if (here && watched.set && !isWatched(here)) items.push({ label: `$(record) Record ${path.basename(here)}`, run: () => setFolder(here, true) });
  if (here && watched.set && watched.folders.includes(here)) items.push({ label: `$(circle-outline) Stop recording ${path.basename(here)}`, run: () => setFolder(here, false) });
  if (here && !watched.set) items.push({ label: `$(filter) Record only ${path.basename(here)} (and folders you add later)`, run: () => setFolder(here, true) });
  items.push(on ? { label: '$(debug-pause) Pause all recording', run: toggleRecording } : { label: '$(record) Resume recording', run: toggleRecording });
  for (const d of watched.folders) items.push({ label: `$(close) Stop recording ${d}`, description: 'recorded folder', run: () => setFolder(d, false) });
  const pick = await vscode.window.showQuickPick(items, { placeHolder: watched.set ? `Recorded folders: ${watched.folders.length}` : 'kton records every folder' });
  if (pick) await pick.run();
}
function toggleRecording() {
  fs.mkdirSync(traceDir(), { recursive: true });
  if (recording()) fs.writeFileSync(pauseFile(), `paused ${new Date().toISOString()}\n`);
  else fs.rmSync(pauseFile(), { force: true });
  showStatus();
  vscode.window.setStatusBarMessage(recording() ? 'kton: recording' : 'kton: recording paused', 3000);
}

// ------------------------------------------------------------------ the doctor badge
// The cockpit repository a file belongs to: the nearest directory above it with a
// .kton/cockpit.config.json (ADR-016), at most up to the workspace folder it is in.
function cockpitRepoOf(file) {
  if (!file) return null;
  const ws = vscode.workspace.getWorkspaceFolder(vscode.Uri.file(file));
  const stop = ws ? ws.uri.fsPath : path.parse(file).root;
  for (let d = path.dirname(file); ; d = path.dirname(d)) {
    if (fs.existsSync(cfgFile(d))) return d;
    if (d === stop || d === path.dirname(d)) return null;
  }
}
// What `cockpit doctor` said: ready or not, and its numbered steps; `!` marks the blocking ones.
function parseDoctor(text, code) {
  const r = { state: code === 0 ? 'unknown' : 'failed', steps: [], text };
  for (const l of text.split('\n')) {
    if (/^ready:/.test(l)) r.state = 'ready';
    else if (/^not ready:/.test(l)) r.state = 'not-ready';
    const m = l.match(/^\s*(!?)\s*\d+\.\s+(.*)$/);
    if (m) r.steps.push({ must: m[1] === '!', text: m[2] });
  }
  if (code !== 0) r.error = text.trim().split('\n').pop();
  return r;
}
// `cockpit doctor --json` (kton-cockpit SPEC §6): {ready, steps:[{must,text}], fields}; exit 3 is
// "ran, not ready". null when the cockpit is older and does not know --json.
function parseDoctorJSON(stdout, code) {
  let j;
  try { j = JSON.parse(stdout); } catch (e) { return null; }
  if (!j || typeof j.ready !== 'boolean' || (code !== 0 && code !== 3)) return null;
  return { state: j.ready ? 'ready' : 'not-ready', steps: (j.steps || []).map((x) => ({ must: !!x.must, text: String(x.text || '') })) };
}
const doctorRun = async (repo, args) => {
  return new Promise((resolve) => execFile(bin('cockpit'), ['doctor', ...args], { cwd: repo, timeout: 15000 }, (err, stdout, stderr) =>
    resolve({ stdout: String(stdout || ''), stderr: String(stderr || ''), code: err ? (typeof err.code === 'number' ? err.code : 1) : 0 })));
};
let doctorRepo = null, doctorLast = null;
async function runDoctor(force) {
  const ed = vscode.window.activeTextEditor;
  const file = ed && ed.document.uri.scheme === 'file' ? ed.document.uri.fsPath : null;
  const repo = cockpitRepoOf(file) || (vscode.workspace.workspaceFolders || []).map((f) => f.uri.fsPath)
    .find((w) => fs.existsSync(cfgFile(w))) || null;
  if (!repo) { doctorRepo = null; doctor.hide(); return; }
  if (repo === doctorRepo && !force) return;
  doctorRepo = repo;
  const j = await doctorRun(repo, ['--json']);
  let d = parseDoctorJSON(j.stdout, j.code);
  if (!d) { const r = await doctorRun(repo, []); d = parseDoctor(r.stdout + r.stderr, r.code === 3 ? 0 : r.code); }
  if (repo !== doctorRepo) return; // another file came to the front meanwhile
  doctorLast = Object.assign(d, { repo });
  const must = d.steps.filter((s) => s.must).length;
  doctor.text = d.state === 'ready' ? '🩺 $(check)' : d.state === 'not-ready' ? `🩺 $(warning) ${must}` : '🩺 $(error)';
  doctor.backgroundColor = d.state === 'ready' ? undefined : new vscode.ThemeColor(d.state === 'not-ready' ? 'statusBarItem.warningBackground' : 'statusBarItem.errorBackground');
  const tip = new vscode.MarkdownString();
  tip.appendMarkdown(`**cockpit doctor** · ${path.basename(repo)}\n\n`);
  tip.appendMarkdown(d.state === 'ready' ? 'ready: publish · say · ask' : d.state === 'not-ready' ? 'not ready: the verbs fail or mislead until the steps marked ! are done'
    : d.state === 'failed' ? 'doctor failed: ' + (d.error || '') : 'doctor said neither ready nor not ready');
  if (d.steps.length) tip.appendMarkdown('\n\n' + d.steps.map((s, i) => `${s.must ? '**!**' : '·'} ${i + 1}. ${s.text.replace(/\n/g, ' ')}`).join('\n\n'));
  tip.appendMarkdown('\n\n*Click: the full report*');
  doctor.tooltip = tip;
  doctor.show();
}
async function showDoctor() {
  if (!doctorLast) return;
  const r = await doctorRun(doctorLast.repo, []); // the report as a person reads it
  out.clear();
  out.appendLine(`$ (${doctorLast.repo}) cockpit doctor`);
  out.append(r.stdout + r.stderr);
  out.show(true);
  runDoctor(true); // and look again: the report may be older than the last change
}

// ------------------------------------------------------------------ ktonwatch
function getJSON(url, timeout) {
  return new Promise((resolve, reject) => {
    const req = http.get(url, { timeout: timeout || 2000 }, (res) => {
      let b = ''; res.on('data', (c) => b += c);
      res.on('end', () => res.statusCode === 200 ? resolve(JSON.parse(b)) : reject(new Error(`${res.statusCode} ${url}`)));
    });
    req.on('timeout', () => req.destroy(new Error('timeout')));
    req.on('error', reject);
  });
}
// a JSON body to ktonwatch (PUT/POST)
function sendJSON(method, url, body, timeout) {
  return new Promise((resolve, reject) => {
    const data = JSON.stringify(body);
    const req = http.request(url, { method, timeout: timeout || 5000, headers: { 'Content-Type': 'application/json', 'Content-Length': Buffer.byteLength(data) } }, (res) => {
      let b = ''; res.on('data', (c) => b += c);
      res.on('end', () => res.statusCode === 200 ? resolve(b ? JSON.parse(b) : null) : reject(new Error(`${res.statusCode} ${b.trim()}`)));
    });
    req.on('timeout', () => req.destroy(new Error('timeout')));
    req.on('error', reject);
    req.end(data);
  });
}

// ------------------------------------------------------------------ notes: drafts of description and rationale
// Kept by ktonwatch (/api/notes), so the story and the MCP tools (Claude drafting for the person)
// see the same drafts. Earlier extensions kept them in this window's globalState: moved over once.
const noteOf = (v) => (typeof v === 'string' ? { description: v } : v || {});
async function notesFor(sessions) {
  const q = [...sessions, 'hand'].map((s) => 'prefix=' + encodeURIComponent(s + '/')).join('&');
  return (await getJSON(`${viewerUrl()}api/notes?${q}`, 5000).catch(() => ({}))) || {};
}
const keepSession = (id, on) => sendJSON('POST', viewerUrl() + 'api/keep', { id, on });
const putNote = (key, note) => sendJSON('PUT', viewerUrl() + 'api/notes', Object.assign({ key, by: 'you' }, noteOf(note)));
async function moveOldNotes(context) {
  if (context.globalState.get('kton.notesMoved')) return;
  const old = context.globalState.get('kton.notes', {});
  if (!Object.keys(old).length) { await context.globalState.update('kton.notesMoved', true); return; }
  if (!(await ensureService())) return; // next time
  const have = (await getJSON(viewerUrl() + 'api/notes', 5000).catch(() => null));
  if (!have) return;
  let moved = 0;
  for (const [k, v] of Object.entries(old)) {
    const n = noteOf(v);
    if (have[k] || !(n.description || n.rationale)) continue;
    try { await putNote(k, n); moved++; } catch (e) { out.appendLine(`kton: note ${k} not moved: ${e.message}`); return; }
  }
  await context.globalState.update('kton.notesMoved', true);
  if (moved) out.appendLine(`kton: ${moved} notes moved to ktonwatch (/api/notes)`);
}

async function ensureService() {
  try { await getJSON(viewerUrl() + 'api/config'); return true; } catch (e) { /* not running */ }
  const exe = bin('ktonwatch');
  if (!fs.existsSync(exe)) { vscode.window.showErrorMessage(`kton: ${exe} is missing (cockpit recorder install puts it in place)`); return false; }
  // detached: the service outlives this window; the next one finds it running
  // only what had data in the last three days: all of the logs can take gigabytes (11.11.)
  // pruned daily (MH 18.11.): older than 14 days goes, unless kept, with notes, or published from
  const p = spawn(exe, ['serve', '-max-age', '72h', '-prune-every', '24h'], { detached: true, stdio: 'ignore' });
  p.unref();
  out.appendLine(`ktonwatch serve started (pid ${p.pid})`);
  for (let i = 0; i < 20; i++) {
    await new Promise((r) => setTimeout(r, 250));
    try { await getJSON(viewerUrl() + 'api/config'); return true; } catch (e) { /* not yet */ }
  }
  vscode.window.showErrorMessage('kton: ktonwatch serve does not answer');
  return false;
}

// ------------------------------------------------------------------ the panel
async function openObservations() {
  if (!(await ensureService())) return;
  if (panel) { panel.reveal(); return; }
  const src = await externalViewer();
  const originOf = new URL(src).origin;
  panel = vscode.window.createWebviewPanel('ktonObservations', 'kton observations', vscode.ViewColumn.Beside,
    { enableScripts: true, retainContextWhenHidden: true });
  const nonce = crypto.randomBytes(16).toString('hex');
  panel.webview.html = `<!doctype html><html><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; frame-src ${originOf}; script-src 'nonce-${nonce}'; style-src 'unsafe-inline';">
<style>html,body,iframe{margin:0;padding:0;border:0;width:100%;height:100%;overflow:hidden}</style></head>
<body><iframe src="${src}"></iframe>
<script nonce="${nonce}">
  const vscode = acquireVsCodeApi();
  // the viewer posts {kton:true, action, …}; only from the viewer's own origin
  window.addEventListener('message', (e) => { if (e.origin === ${JSON.stringify(originOf)} && e.data && e.data.kton) vscode.postMessage(e.data); });
</script></body></html>`;
  panel.onDidDispose(() => { panel = undefined; });
  panel.webview.onDidReceiveMessage((m) => {
    if (m.action === 'publish') publish(m.repo, m.text);
    else if (m.action === 'reproduce') reproduce(m.project, m.path, m.sha);
  });
}

// ------------------------------------------------------------------ publish: the verb, by hand, visibly
async function publish(repo, text, onProgress = () => {}, hand = []) {
  const calls = (text.match(/^cockpit publish /gm) || []).length;
  const direct = (text.match(/^cockpit say /gm) || []).length; // words about steps already in kton
  if (!calls && !direct) return { ok: true, nothing: true };
  const says = (text.match(/^cockpit claim /gm) || []).length;
  const ok = await vscode.window.showWarningMessage(
    `Run ${calls} × cockpit publish${says ? ` and ${says} × cockpit say (description, rationale)` : ''} in ${repo}? That signs, commits and pushes.${hand.length ? `\n\nNot signed: ${hand.join('; ')}. What you wrote about a change by hand stays on this machine.` : ''}`, { modal: true }, 'Run');
  if (ok !== 'Run') return { ok: false, cancelled: true };
  const cockpit = bin('cockpit');
  const improve = repoMode(repo) === 'improve';
  // an improve-mode repository runs its lines as improve commands (`cockpit improve publish …` in the beta build)
  const c = improve ? await improveCmd(['publish'], cockpit) : { exe: cockpit, args: ['publish'] };
  const cs = improve ? await improveCmd(['say'], cockpit) : { exe: cockpit, args: ['say'] }; // say: a core verb
  const mc = await improveCmd(['model-claims']);
  // `cockpit claim <template> '<text>'` is ours: a say with that template, its field "value", about the foton
  // the publish before it returned (words.js); each line one call of the cockpit with its arguments, no shell
  let steps;
  try { steps = words.steps(text, c, cs, mc); } catch (e) { vscode.window.showErrorMessage(e.message); return { ok: false, error: e.message }; }
  if (improve) return publishImprove(repo, steps, onProgress);
  // git: one commit per step for the foton and its claims (MH 15.12.): in the publish where the cockpit takes
  // them (publish.claims, kton-cockpit #671), else as one say batch right after it; says about a foton already
  // in kton in a row, as one batch too
  const inPublish = await verbs.has(cockpit, 'publish.claims');
  const modelClaims = steps.find((x) => x.what === 'model-claims');
  const withHeading = inPublish && (await verbs.has(cockpit, 'publish.heading'));
  const gitSteps = verbs.commands(verbs.groupLines(text, inPublish, withHeading), cockpit)
    .map((x) => (x.kind === 'model-claims' ? modelClaims : x)).filter(Boolean);
  // the person sees each call and what it says in the "kton cockpit" terminal. A step that is not published ends it:
  // the ones after it rest on it, and a part of a story would be signed. Words that fail do not
  stepsTerminal('kton cockpit', repo, gitSteps, 'publish', onProgress);
  return { ok: true, inTerminal: true }; // the terminal runs on its own; the story looks again
}

// publishImprove runs the lines for a repository in improve mode, one after the other, in a terminal this
// extension drives, which shows each command and its output and stops at the first failure. cockpit-improve
// reads the person's sign-in itself (`cockpit-improve login`); a person not signed in is asked to sign in first.
async function publishImprove(repo, steps, onProgress = () => {}) {
  if (!(await improveReady(repo, 'publish'))) return { ok: false, error: 'not signed in to improve' };
  const r = await stepsTerminal('kton cockpit (improve)', repo, steps, true, onProgress);
  if (r.ok) return { ok: true };
  if (r.closed) return { ok: false, error: 'the terminal was closed' };
  return { ok: false, error: `line ${r.at} of ${r.n} exited with ${r.code} (see the terminal "kton cockpit (improve)")` };
}

// stepsTerminal runs the steps (runsteps.js: each an execFile of the cockpit, no shell) in a terminal of that name
// this extension drives: it shows each call and what it says; closing it stops the call that runs. With
// stopOnFailure the first failing step ends it ('publish': the first step not published). The answer: runsteps' {ok, code, at, n} or {closed}.
function stepsTerminal(name, repo, steps, stopOnFailure, onProgress = () => {}) {
  for (const t of vscode.window.terminals) if (t.name === name) t.dispose();
  let finish;
  const finished = new Promise((r) => { finish = r; });
  const out = new vscode.EventEmitter();
  const say = (x) => out.fire(String(x).replace(/\r?\n/g, '\r\n'));
  let closed = false, child = null;
  const runAll = async () => {
    say(`cd ${repo}\n`);
    const r = await runsteps.run(steps, { cwd: repo, env: process.env, say, onProgress, stopOnFailure, closed: () => closed,
      onChild: (ch) => { child = ch; ch.on('close', () => { if (child === ch) child = null; }); } });
    finish(r);
  };
  const pty = { onDidWrite: out.event, open: () => { runAll(); }, close: () => { closed = true; if (child) child.kill(); finish({ ok: false, closed: true }); } };
  const term = vscode.window.createTerminal({ name, pty });
  term.show();
  return finished;
}

// ------------------------------------------------------------------ reproduce
const sha256File = (p) => new Promise((resolve) => {
  const h = crypto.createHash('sha256'), s = fs.createReadStream(p);
  s.on('data', (c) => h.update(c)); s.on('end', () => resolve(h.digest('hex'))); s.on('error', () => resolve(null));
});
// run: a program with its arguments (the cockpit's recorder r): execFile, no shell; resolves to the exit code
const run = (args, cwd, env) => new Promise((resolve) => {
  out.appendLine(`$ (${cwd}) ${args.join(' ')}`);
  const p = execFile(args[0], args.slice(1), { cwd, env, maxBuffer: Infinity }, (err) => {
    if (err && typeof err.code !== 'number' && !err.signal) out.appendLine(err.message);
    resolve(!err ? 0 : typeof err.code === 'number' ? err.code : err.signal ? 1 : 127);
  });
  p.stdout.on('data', (d) => out.append(d.toString()));
  p.stderr.on('data', (d) => out.append(d.toString()));
  p.stdin.end();
});

// Only what the recipe starts from goes into an empty directory, and the recipe runs there.
// Same bytes: the recipe is complete. Different or missing: something was not recorded, or the
// computation is not deterministic.
// In containers when the cockpit has `recorder reproduce --unpublished` and docker is there: each recorded call in
// a lean image of its own, inputs from the CAS, NONMEM runs with a known key put in place instead of computed.
const dockerUp = () => new Promise((resolve) => execFile('docker', ['version', '--format', '{{.Server.Version}}'], { timeout: 8000 }, (err) => resolve(!err)));

async function reproduceInContainers(project, target, sum) {
  const cockpit = bin('cockpit');
  if (!(await verbs.has(cockpit, 'recorder.reproduce.unpublished')) || !(await dockerUp())) return false;
  // containers replay recorded tool calls (Rscript, nmfe, quarto …); a file a console command
  // made has none, and is reproduced from its recipe instead
  const q = `project=${encodeURIComponent(project)}&path=${encodeURIComponent(target)}&sha=${encodeURIComponent(sum)}`;
  try { await getJSON(`${viewerUrl()}api/reproplan?${q}`, 10000); } catch (e) {
    if (!/^404 /.test(e.message)) { // ktonwatch failed: say so, do not quietly take the other path
      vscode.window.showErrorMessage(`kton: no reproduction plan: ${e.message}`);
      return true;
    }
    out.appendLine(`\nkton: no recorded tool call wrote ${path.relative(project, target)}; reproducing it from its recipe instead`);
    return false;
  }
  out.show(true);
  out.appendLine(`\n=== Reproduction in containers: ${path.relative(project, target)}`);
  // the configured ktonwatch, not the verb's default
  const r = await vscode.window.withProgress({ location: vscode.ProgressLocation.Notification, title: `kton: reproducing ${path.basename(target)} in containers` },
    () => verbs.reproduceUnpublished(cockpit, { watch: viewerUrl().replace(/\/+$/, ''), project, target, sha: sum, env: process.env }, (t) => out.append(t)));
  // no image named for a call (kton names none of its own): as when docker is down, the recipe instead
  if (r.code !== 0 && r.noImage) {
    out.appendLine(`kton: ${r.verdict}; reproducing it from its recipe instead`);
    return false;
  }
  const show = r.code === 0 ? vscode.window.showInformationMessage : vscode.window.showWarningMessage;
  show(`kton: ${r.verdict}`, ...(r.dir ? ['Open folder'] : []), 'Log').then((pick) => {
    if (pick === 'Open folder') vscode.commands.executeCommand('revealFileInOS', vscode.Uri.file(r.dir));
    if (pick === 'Log') out.show();
  });
  return true;
}

// Base a new step on this file's step (MH 15.12.): like a child step in improve, what the step read comes here
// and what it wrote does not; the person changes it and reruns, and the rerun is based on that step. Also for a
// file a colleague's work brought (cockpit recorder story finds its published step).
async function baseOnFile(uri) {
  const file = uri && uri.fsPath ? uri.fsPath : (vscode.window.activeTextEditor && vscode.window.activeTextEditor.document.uri.fsPath);
  const ws = file && vscode.workspace.getWorkspaceFolder(vscode.Uri.file(file));
  if (!ws) { vscode.window.showWarningMessage('kton: base on works on a file in the open folder'); return; }
  const cockpit = bin('cockpit'), repo = ws.uri.fsPath, rel = path.relative(repo, file);
  if (!(await verbs.has(cockpit, 'recorder.baseon'))) { vscode.window.showWarningMessage('kton: this cockpit cannot base on a step yet (it has no recorder.baseon): update it'); return; }
  const step = await verbs.madeBy(cockpit, repo, rel, process.env);
  if (!step) { vscode.window.showWarningMessage(`kton: no published step made ${rel}`); return; }
  const go = await vscode.window.showInformationMessage(`Base a new step on ${step.cmd || step.id.slice(0, 19)}? What it read comes here, what it wrote does not; change it and rerun.`, { modal: true }, 'Base on');
  if (go !== 'Base on') return;
  let r = await verbs.baseOn(cockpit, repo, step.id, { env: process.env });
  if (r.error && r.clashes.length) {
    const pick = await vscode.window.showQuickPick([
      { label: 'Take theirs', description: 'the step\'s versions; checkout --remove gives yours back', take: true },
      { label: 'Keep mine', description: 'leave these files, and their steps, as they are here', take: false }],
    { title: `${r.clashes.length} file(s) here differ from what the step read: ${r.clashes.join(', ')}` });
    if (!pick) return;
    r = await verbs.baseOn(cockpit, repo, step.id, { env: process.env, [pick.take ? 'take' : 'keep']: r.clashes });
  }
  if (r.error) { vscode.window.showErrorMessage(`kton: ${r.error}`); return; }
  vscode.window.showInformationMessage(`kton: ${r.said}`);
}

// an argument that names a path in the project names the copy's instead: a reproduction must not write over the
// original. In doubt it is the copy's: only a name that goes on (/project-old, /else/project) is another path.
const NAME = /[\p{L}\p{N}_.-]/u;
function inCopy(arg, project, dir) {
  const real = realPath(project);
  // R reads ~ as the home folder, where the shell left it: --out=~/project/o.csv, or in quotes
  const long = arg.replace(/(?<![\p{L}\p{N}_.\/~-])~(?=\/)/gu, () => home);
  if (long !== arg) { const to = inCopy(long, project, dir); return to === long ? arg : to; }
  for (const root of new Set([project, real])) {
    let to = '', at = 0;
    for (let i = arg.indexOf(root); i >= 0; i = arg.indexOf(root, i + root.length)) {
      const before = arg.slice(at, i), after = arg[i + root.length];
      const other = NAME.test(before.slice(-1)) && !/(^|[^\p{L}\p{N}_.-])-[A-Za-z]$/u.test(before); // -o/project/x is an option's
      if (arg.startsWith(dir, i) || other || (after !== undefined && NAME.test(after))) continue;
      to += before + dir; at = i + root.length;
    }
    arg = to + arg.slice(at);
  }
  // the project by another name: a link to it, or a path with ..
  return arg.replace(/(?<![\p{L}\p{N}_.-])\/[^\s'"`(),;:=]+/gu, (p) => {
    const r = realPath(p);
    return p.startsWith(dir) ? p : r === real ? dir : r.startsWith(real + path.sep) && !r.startsWith(realPath(dir)) ? dir + r.slice(real.length) : p;
  });
}
// realPath: p without links, also when its last parts do not exist yet
function realPath(p) {
  p = path.resolve(p);
  try { return fs.realpathSync(p); } catch { return path.dirname(p) === p ? p : path.join(realPath(path.dirname(p)), path.basename(p)); }
}

async function reproduce(project, target, sum) {
  if (await reproduceInContainers(project, target, sum)) return;
  out.show(true);
  let r;
  try {
    r = await getJSON(`${viewerUrl()}api/recipe?project=${encodeURIComponent(project)}&path=${encodeURIComponent(target)}&sha=${encodeURIComponent(sum)}`);
  } catch (e) { vscode.window.showErrorMessage('kton: no recipe for ' + target); return; }
  const rel = (p) => path.relative(project, p);
  const inside = (p) => !rel(p).startsWith('..') && !path.isAbsolute(rel(p));
  const stamp = new Date().toISOString().replace(/[:.]/g, '-');
  const dir = path.join(home, '.cache', 'kton-cockpit', 'repro', `${stamp}-${path.basename(target)}`);
  fs.mkdirSync(dir, { recursive: true });
  out.appendLine(`\n=== Reproduction of ${rel(target)} (sha256 ${sum.slice(0, 12)}) in ${dir}`);
  const notes = [];
  for (const s of r.sources || []) {
    if (!inside(s.path)) { notes.push(`${s.path} is outside and is read from there`); continue; }
    const to = path.join(dir, rel(s.path));
    fs.mkdirSync(path.dirname(to), { recursive: true });
    try { fs.copyFileSync(s.path, to); } catch (e) { notes.push(`${rel(s.path)} is missing: ${e.message}`); continue; }
    if (s.now !== 'same') notes.push(`${rel(s.path)} has other content today than at the time`);
  }
  // the directories the recipe writes into exist in the original too
  for (const st of r.steps || []) for (const o of st.outputs || []) if (inside(o.path)) fs.mkdirSync(path.join(dir, path.dirname(rel(o.path))), { recursive: true });
  for (const n of notes) out.appendLine('  note: ' + n);
  const env = Object.assign({}, process.env, { KTON_TRACE_HASH: dir });
  const v = r.verdict || {};
  const t0 = Date.now();
  await vscode.window.withProgress({ location: vscode.ProgressLocation.Notification, title: `kton: reproducing ${path.basename(target)}` }, async () => {
    if ((v.kind === 'scripts' || v.kind === 'scripts-with-gaps') && (v.scripts || []).length) {
      for (const s of v.scripts) {                       // the scripts you know, one after the other
        const from = s.dir && inside(s.dir) ? s.dir : project;   // the folder it was started in, here in the copy
        if (s.dir && !inside(s.dir)) { notes.push(`${rel(s.path)} was started in ${s.dir}, outside the project; here it starts in the copy`); out.appendLine('  note: ' + notes[notes.length - 1]); }
        const cwd = path.join(dir, rel(from));
        fs.mkdirSync(cwd, { recursive: true });
        const args = (s.args || []).map((a) => inCopy(a, project, dir));
        const code = await run(recordedR('--no-save', '-q', '-f', inside(s.path) ? path.relative(from, s.path) : s.path, ...(args.length ? ['--args', ...args] : [])), cwd, env);
        if (code !== 0) { out.appendLine(`  ${rel(s.path)} exited with ${code}`); break; }
      }
    } else {                                              // the steps as recorded, as one script
      const script = r.script.replace(`setwd(${JSON.stringify(project)})`, `setwd(${JSON.stringify(dir)})`);
      fs.writeFileSync(path.join(dir, 'kton-recipe.R'), script);
      await run(recordedR('--no-save', '-q', '-f', 'kton-recipe.R'), dir, env);
    }
  });
  const got = await sha256File(path.join(dir, rel(target)));
  // every step's outputs, not only the target: the story shows which step gave the same bytes
  const steps = [];
  for (const st of r.steps || []) {
    const outputs = [];
    for (const o of st.outputs || []) {
      if (!inside(o.path)) continue;
      const g = await sha256File(path.join(dir, rel(o.path)));
      outputs.push({ path: o.path, recorded: o.sha256, reproduced: g || '', same: g === o.sha256 });
    }
    steps.push({ session: st.session, task: st.id, outputs });
  }
  const result = { project, target, recorded: sum, reproduced: got || '', same: got === sum, when: new Date().toISOString(), dir,
    seconds: Math.round((Date.now() - t0) / 1000), notes, verdict: v.kind, steps };
  fs.writeFileSync(path.join(dir, 'kton-repro.json'), JSON.stringify(result, null, 1));
  for (const s of steps) for (const o of s.outputs) if (!o.same) out.appendLine(`  ${rel(o.path)}: ${o.reproduced ? 'different bytes' : 'not produced'}`);
  const msg = got === null ? `not produced: the recipe did not write ${rel(target)}`
    : got === sum ? `reproduced ✓ the same bytes (sha256 ${sum.slice(0, 12)})`
    : `different: ${got.slice(0, 12)} instead of ${sum.slice(0, 12)}`;
  out.appendLine(`=== ${rel(target)}: ${msg}`);
  // not awaited: whoever called (the story) refreshes now, not when the message is closed
  const show = got === sum ? vscode.window.showInformationMessage : vscode.window.showWarningMessage;
  show(`kton: ${rel(target)} ${msg}`, 'Open folder', 'Log').then((pick) => {
    if (pick === 'Open folder') vscode.commands.executeCommand('revealFileInOS', vscode.Uri.file(dir));
    if (pick === 'Log') out.show();
  });
}

// a deviating output of a reproduction: the recorded bytes beside the reproduced ones. The
// recorded version is the project's file if it still has those bytes, else the CAS's copy;
// it is copied into the reproduction folder, so the diff never opens the CAS itself.
const casFile = (sum) => path.join(process.env.XDG_CACHE_HOME || path.join(home, '.cache'), 'kton-cockpit', 'cas', 'sha256', sum.slice(0, 2), sum);
async function diffReproduced(project, m) {
  const rel = path.relative(project, m.path);
  if (rel.startsWith('..') || path.isAbsolute(rel)) { vscode.window.showWarningMessage(`kton: ${m.path} is not in the project`); return; }
  const reproduced = path.join(m.dir, rel);
  let recorded = null;
  if ((await sha256File(m.path)) === m.recorded) recorded = m.path;
  else if (fs.existsSync(casFile(m.recorded))) recorded = casFile(m.recorded);
  if (!recorded) { vscode.window.showWarningMessage(`kton: the recorded ${rel} (${m.recorded.slice(0, 12)}) is not kept, nothing to compare with`); return; }
  if (!fs.existsSync(reproduced)) { vscode.window.showWarningMessage(`kton: the reproduction did not produce ${rel}`); return; }
  const left = path.join(m.dir, '.kton-recorded', rel);
  fs.mkdirSync(path.dirname(left), { recursive: true });
  fs.rmSync(left, { force: true }); // a copy from the CAS is read-only: a second diff copies anew
  fs.copyFileSync(recorded, left);
  vscode.commands.executeCommand('vscode.diff', vscode.Uri.file(left), vscode.Uri.file(reproduced),
    `${path.basename(rel)}: recorded ↔ reproduced`);
}

// ------------------------------------------------------------------ the side bar
// Projects → Results / Received / Intermediates → files. A file that a recorded step wrote
// opens its story; one that only came in opens in the editor.
const reproRoot = () => path.join(home, '.cache', 'kton-cockpit', 'repro');
const GROUPS = [['result', 'Results', 'files that came about and that nothing read afterwards'],
  ['source', 'Received', 'files that came from outside: raw data, scripts, drives'],
  ['intermediate', 'Intermediates', 'came about and were processed further']];
const NOW = { same: '', changed: 'different today', gone: 'deleted' };

class Tree {
  constructor() { this.ev = new vscode.EventEmitter(); this.onDidChangeTreeData = this.ev.event; this.files = {}; }
  refresh() { this.files = {}; this.ev.fire(); }
  async filesOf(project) {
    if (!this.files[project]) this.files[project] = await getJSON(`${viewerUrl()}api/files?project=${encodeURIComponent(project)}`, 10000).catch(() => []);
    return this.files[project] || [];
  }
  getTreeItem(e) { return e.item; }
  async sessionsOf(project) {
    const all = (await getJSON(viewerUrl() + 'api/sessions', 10000).catch(() => [])) || [];
    return all.filter((s) => s.project === project);
  }
  async sessionItems(project) {
    return (await this.sessionsOf(project)).map((s) => {
      const when = new Date(s.last_ns / 1e6).toLocaleString(undefined, { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' });
      const it = new vscode.TreeItem(when, vscode.TreeItemCollapsibleState.None);
      it.description = [`${s.tasks} steps`, s.kept ? 'kept' : '', s.closed ? '' : 'running'].filter(Boolean).join(' · ');
      it.tooltip = `session ${s.id}\n${s.kept ? 'Kept: prune leaves it.' : 'Pruned after 14 days unless kept, with notes or published from.'}`;
      it.iconPath = new vscode.ThemeIcon(s.kept ? 'pinned' : s.closed ? 'circle-outline' : 'record');
      it.contextValue = s.closed ? (s.kept ? 'session-kept' : 'session') : 'session-running';
      return { kind: 'session', project, session: s, item: it };
    });
  }
  async getChildren(e) {
    if (!e) {
      if (!(await ensureService())) return [];
      const ps = (await getJSON(viewerUrl() + 'api/projects').catch(() => [])) || [];
      const ws = (vscode.workspace.workspaceFolders || []).map((f) => f.uri.fsPath);
      return ps.filter((p) => !p.path.startsWith(reproRoot() + '/')).map((p) => {
        const mine = ws.some((w) => p.path === w || p.path.startsWith(w + '/') || w.startsWith(p.path + '/'));
        const it = new vscode.TreeItem(path.basename(p.path), mine ? vscode.TreeItemCollapsibleState.Expanded : vscode.TreeItemCollapsibleState.Collapsed);
        it.description = `${p.sessions} sessions`;
        it.tooltip = `${p.path}\n${p.sessions} sessions, ${p.tasks} steps, last ${new Date(p.last_ns / 1e6).toLocaleString()}`;
        it.iconPath = new vscode.ThemeIcon('project');
        it.contextValue = 'project';
        return { kind: 'project', project: p.path, item: it };
      });
    }
    if (e.kind === 'sessions') return this.sessionItems(e.project);
    if (e.kind === 'project') {
      const all = await this.filesOf(e.project);
      const ss = await this.sessionsOf(e.project);
      const sit = new vscode.TreeItem('Sessions', vscode.TreeItemCollapsibleState.Collapsed);
      sit.description = String(ss.length); sit.tooltip = 'the recorded sessions: keep one (prune leaves it), or delete it';
      sit.iconPath = new vscode.ThemeIcon('history');
      return GROUPS.map(([role, label, tip]) => {
        const n = all.filter((f) => f.role === role).length;
        const it = new vscode.TreeItem(label, role === 'result' ? vscode.TreeItemCollapsibleState.Expanded : vscode.TreeItemCollapsibleState.Collapsed);
        it.description = String(n); it.tooltip = tip;
        it.iconPath = new vscode.ThemeIcon(role === 'result' ? 'star-empty' : role === 'source' ? 'arrow-down' : 'debug-step-over');
        return { kind: 'group', project: e.project, role, dir: '', n, item: it };
      }).filter((g) => g.n > 0).concat(ss.length ? [{ kind: 'sessions', project: e.project, item: sit }] : []);
    }
    // a group, or a directory inside one: directories with many files fold away
    const rel = (f) => (f.path.startsWith(e.project + '/') ? f.path.slice(e.project.length + 1) : f.path);
    const here = (await this.filesOf(e.project)).filter((f) => f.role === e.role && rel(f).startsWith(e.dir));
    const byDir = {};
    for (const f of here) {
      const rest = rel(f).slice(e.dir.length), i = rest.indexOf('/');
      const k = i < 0 ? '' : rest.slice(0, i + 1);
      (byDir[k] = byDir[k] || []).push(f);
    }
    const items = [];
    for (const [d, list] of Object.entries(byDir).sort()) {
      if (d && list.length > 3) {
        const it = new vscode.TreeItem(d, vscode.TreeItemCollapsibleState.Collapsed);
        it.description = String(list.length); it.iconPath = vscode.ThemeIcon.Folder;
        items.push({ kind: 'dir', project: e.project, role: e.role, dir: e.dir + d, item: it });
        continue;
      }
      for (const f of list) {
        const it = new vscode.TreeItem(rel(f).slice(e.dir.length), vscode.TreeItemCollapsibleState.None);
        it.resourceUri = vscode.Uri.file(f.path);
        const when = new Date(f.when_ns / 1e6).toLocaleString(undefined, { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' });
        it.description = [NOW[f.now] || '', f.produced_by ? when : ''].filter(Boolean).join(' · ');
        it.tooltip = `${f.path}\nsha256 ${f.sha256.slice(0, 16)}…${f.now === 'changed' ? '\nThe file has other content today.' : f.now === 'gone' ? '\nThe file no longer exists.' : ''}`;
        if (f.produced_by) {
          it.contextValue = 'produced';
          it.command = { command: 'kton.story', title: 'Story', arguments: [{ project: e.project, file: f }] };
        } else {
          it.contextValue = 'received';
          if (f.now !== 'gone') it.command = { command: 'vscode.open', title: 'Open', arguments: [vscode.Uri.file(f.path)] };
        }
        items.push({ kind: 'file', project: e.project, file: f, item: it });
      }
    }
    return items;
  }
}

// the recorded version of a file open in the editor or picked in the explorer
async function recordedFile(uri, said = (m) => vscode.window.showWarningMessage(m)) {
  const file = uri ? uri.fsPath : (vscode.window.activeTextEditor && vscode.window.activeTextEditor.document.uri.fsPath);
  if (!file) return null;
  if (!(await ensureService())) return null;
  const projects = await getJSON(viewerUrl() + 'api/projects').catch(() => []);
  const p = (projects || []).map((x) => x.path).filter((x) => file.startsWith(x + '/')).sort((a, b) => b.length - a.length)[0];
  if (!p) { said('kton: no observations for ' + file); return null; }
  const files = await getJSON(`${viewerUrl()}api/files?project=${encodeURIComponent(p)}`, 10000).catch(() => []);
  const f = (files || []).find((x) => x.path === file && x.produced_by);
  if (!f) { said('kton: no recorded step wrote ' + path.basename(file)); return null; }
  return { project: p, file: f };
}

// storyOfFile: "Story of this file". A file nothing here recorded (a colleague's, checked out) may still have a story in
// kton: openStory then shows that one.
async function storyOfFile(context, uri) {
  let why = '';
  const r = await recordedFile(uri, (m) => { why = m; });
  if (r) return openStory(context, r.project, r.file);
  if (!why) return;
  const file = uri ? uri.fsPath : vscode.window.activeTextEditor.document.uri.fsPath;
  const repo = cockpitRepoOf(file);
  if (!repo) { vscode.window.showWarningMessage(why); return; }
  return openStory(context, repo, { path: file, sha256: await sha256File(file) });
}

// ------------------------------------------------------------------ what kton already has
// A step is in kton when the cockpit knows a producer for every file it wrote (verified records
// only, the cockpit's own rule). Asked per hash, in the repository the story belongs to.
// concurrent asks in one federated repository need cockpit v0.3.0 (SPEC §9.8)
// At most a few at once: with the improve backend every ask first binds to improve (about 5 s),
// and dozens in parallel ran into the time limit, so a story showed nothing as in kton (MH 12.11.).
let asking = 0;
const askWaiting = [];
const askCockpit = async (repo, q) => {
  if (asking >= 4) await new Promise((r) => askWaiting.push(r));
  asking++;
  try {
    return await new Promise((resolve) => {
      execFile(bin('cockpit'), ['ask', JSON.stringify(q)], { cwd: repo, timeout: 60000 }, (err, stdout) => {
        if (err) return resolve(null);
        try { resolve(JSON.parse(stdout)); } catch (e) { resolve(null); }
      });
    });
  } finally {
    asking--;
    const next = askWaiting.shift();
    if (next) next();
  }
};
// the verified records whose output these bytes are
const producersOf = async (repo, sum) => {
  const a = await askCockpit(repo, { query: 'producer', ref: 'sha256:' + sum });
  return (a && a.included) || [];
};
// the input hashes a record names
const recordInputs = async (repo, id) => {
  const a = await askCockpit(repo, { query: 'record', ref: id });
  return new Set(((a && a.record && a.record.inputs) || []).map((i) => String(i.hash || '').replace(/^sha256:/, '')));
};
// A step is in kton when, for each file it wrote, a verified record has those bytes as output AND
// names only inputs this step read with the same bytes: the same computation, not only the same
// result. Same output bytes from other inputs (a changed script whose change did not reach this
// file) are told apart: "same" (the result is in kton, this run of it is not).
async function publishedSteps(story, fresh) {
  // the second: what the CLI story and check-in say (the same published state as `cockpit recorder story` in the terminal)
  const [ps, cli] = await Promise.all([publishedStepsOwn(story, fresh), recorderState(story)]);
  Object.assign(ps.done, cli.done);
  for (const k of Object.keys(cli.done)) delete ps.same[k];
  ps.plan = cli;
  return ps;
}

// recorderState: per story step whether `cockpit recorder check-in <file> --json` counts it checked in, with the
// words `cockpit recorder story` shows for it (storystate.js); nothing without a cockpit that has recorder.checkin.
async function recorderState(story) {
  const none = { done: {}, plan: {} };
  const where = story && story._where;
  const cockpit = bin('cockpit');
  if (!where || !fs.existsSync(cfgFile(story.repo)) || !(await verbs.has(cockpit, 'recorder.checkin'))) return none;
  const rel = path.relative(story.repo, where.file.path);
  const ci = await verbs.checkIn(cockpit, story.repo, rel, process.env);
  if (ci.error) { if (out) out.appendLine(`kton: cockpit recorder check-in ${rel} --json: ${ci.error}`); return none; }
  const made = {};
  const ask = async (p) => {
    const st = await verbs.story(cockpit, story.repo, p, process.env);
    for (const x of (!st.error && st.steps) || []) if (x.role !== 'read') made[x.id] = x;
  };
  // the file's own story holds the steps behind it too, and on improve each story takes seconds; a step it lacks is asked for
  const inKton = ci.checkedIn || [];
  if (inKton.some((c) => c.path === rel)) await ask(rel);
  await Promise.all(inKton.filter((c) => !made[c.id]).map((c) => ask(c.path)));
  return storystate.fromCheckIn(story.steps, where.project, story.repo, ci, made);
}

async function publishedStepsOwn(story, fresh) {
  const done = {}, same = {};
  if (!fs.existsSync(cfgFile(story.repo))) return { done, same };
  // improve: one preview for the whole story says which steps are in improve already, so in kton
  if (repoMode(story.repo) === 'improve') {
    const plan = await planOf(story, fresh);
    if (plan && !plan.error) {
      for (const [key, p] of Object.entries(plan)) if (p.action === 'exists') done[key] = true;
      return { done, same };
    }
  }
  const sums = [...new Set(story.steps.flatMap((s) => s.hashes || []))];
  const producers = {};
  await Promise.all(sums.map(async (h) => { producers[h] = await producersOf(story.repo, h); }));
  const ids = [...new Set(Object.values(producers).flat())];
  const inputs = {};
  await Promise.all(ids.map(async (id) => { inputs[id] = await recordInputs(story.repo, id); }));
  for (const s of story.steps) {
    const outs = s.hashes || [];
    if (!outs.length || !outs.every((h) => producers[h].length)) continue;
    const key = s.session + '/' + s.task;
    if (!s.in_hashes) { done[key] = true; continue; } // an older ktonwatch says nothing about inputs: outputs only, as before
    const read = new Set(s.in_hashes);
    if (outs.every((h) => producers[h].some((id) => [...inputs[id]].every((x) => read.has(x))))) done[key] = true;
    else same[key] = true;
  }
  return { done, same };
}

// ------------------------------------------------------------------ the story, as an editor tab
const stories = new Map(); // path@sha → panel
const notRecorded = new Map(); // path@sha → look again: its tab shows that there is no story, or kton's, which a check-in or check-out since can have changed
// what an assistant may ask about the stories open in this window (kton_current_story): per story its
// file, the story as shown, the step whose note has the focus, and how to show it again
const storyInfo = new Map(); // path@sha → {project, file, story(), focus, refresh}
let activeStory = null;      // the story tab last in front
const sq = (s) => "'" + String(s).replace(/'/g, "'\\''") + "'";

// the person's description and rationale of a line, as shell comments
function noteLines(n) {
  if (!n) return [];
  if (typeof n === 'string') n = { description: n };
  const out_ = [];
  for (const [f, label] of [['description', 'Description'], ['rationale', 'Rationale']]) {
    (n[f] || '').split('\n').filter((l) => l.trim()).forEach((l, i) => out_.push(`#   ${i ? ' '.repeat(label.length + 1) : label + ':'} ${l}`));
  }
  return out_;
}

// the lines handed to publish(): per step the person's words as comments, then the call
// whether the repository allows a claim template (claims.allowedTemplates of its config)
function allowsTemplate(repo, name) {
  try { return (JSON.parse(fs.readFileSync(cfgFile(repo), 'utf8')).claims || {}).allowedTemplates.includes(name); } catch (e) { return false; }
}
// canLink: a based-on claim can be signed here: allowed and its template file there (as cockpit recorder
// doctor checks; kton-review #668 N2)
const canLink = (repo) => allowsTemplate(repo, 'based-on') && fs.existsSync(path.join(repo, '.kton', 'templates', 'based-on.json'));

// ------------------------------------------------------------------ New run (MH 11.11.)
// Copies a run folder that holds one recorded process's files to the next free number beside it,
// with only that process's inputs from the folder, renaming only what points at the run itself
// (newrun.js). The copy is the run's next version: `; based_on:` names the folder copied from,
// which the improve shim and the publish's based-on claim follow. Running it stays the person's.
async function newRun(uri) {
  const folder = uri && uri.fsPath;
  let isDir = false;
  try { isDir = fs.statSync(folder).isDirectory(); } catch (e) { /* gone */ }
  if (!isDir) { vscode.window.showWarningMessage('kton: New run works on a run folder'); return; }
  const repo = cockpitRepoOf(path.join(folder, '.')) || (vscode.workspace.workspaceFolders || []).map((w) => w.uri.fsPath).find((w) => folder.startsWith(w + path.sep)) || path.dirname(folder);
  const rel = path.relative(repo, folder);
  let files = [];
  try { files = await getJSON(`${viewerUrl()}api/files?project=${encodeURIComponent(repo)}`, 20000); } catch (e) { /* no ktonwatch: the folder alone decides */ }
  files = (files || []).map((f) => Object.assign({}, f, { path: path.relative(repo, f.path) }));
  const cmds = {};
  for (const f of files) {
    if (f.produced_by && path.dirname(f.path) === rel) {
      const k = f.produced_by.session + '/' + f.produced_by.task;
      if (!(k in cmds)) {
        const d = await getJSON(`${viewerUrl()}api/draft?session=${encodeURIComponent(f.produced_by.session)}&task=${encodeURIComponent(f.produced_by.task)}`, 10000).catch(() => null);
        cmds[k] = (d && d.cmd) || k;
      }
    }
  }
  const p = nr.plan(rel, files, (s, t) => cmds[s + '/' + t], fs.readdirSync(folder));
  if (!p.ok) { vscode.window.showWarningMessage(`kton: no New run from ${rel}: ${p.reason}`); return; }
  const parentDir = path.dirname(folder), oldName = path.basename(folder);
  const siblings = fs.readdirSync(parentDir).filter((x) => { try { return fs.statSync(path.join(parentDir, x)).isDirectory(); } catch (e) { return false; } });
  const newName = nr.nextName(oldName, siblings);
  if (!newName) { vscode.window.showWarningMessage(`kton: ${oldName} has no run number to count up`); return; }
  const dest = path.join(parentDir, newName);
  if (fs.existsSync(dest)) { vscode.window.showWarningMessage(`kton: ${path.relative(repo, dest)} exists already`); return; }
  fs.mkdirSync(dest);
  const changes = [];
  let open = null;
  for (const input of p.inputs) {
    const src = path.join(repo, input);
    const to = path.join(dest, nr.renameRef(path.basename(input), oldName, newName));
    if (/\.(ctl|mod)$/i.test(input)) {
      const r = nr.renameCtl(fs.readFileSync(src, 'utf8'), oldName, newName);
      fs.writeFileSync(to, r.text);
      changes.push(...r.changes);
      open = open || to;
    } else {
      fs.copyFileSync(src, to);
    }
  }
  // what was done, for the shim and the publish: copied from this folder's control stream
  const ctlOut = open ? path.relative(repo, open) : null;
  if (ctlOut) {
    const from = p.inputs.find((x) => /\.(ctl|mod)$/i.test(x)) || path.join(rel, oldName + '.ctl');
    try { nr.recordDerivation(repo, ctlOut, from); } catch (e) { out.appendLine(`New run: the derivation was not recorded: ${e.message}`); }
  }
  const what = changes.length ? changes.join('; ') : 'nothing renamed';
  out.appendLine(`New run ${path.relative(repo, dest)} from ${rel}${p.call ? ` (${p.call})` : ''}: ${what}`);
  if (open) await vscode.window.showTextDocument(vscode.Uri.file(open));
  vscode.window.showInformationMessage(`kton: ${newName} from ${oldName}. Renamed: ${what}. Edit the model, then run it as usual.`);
}

// basedOnLines: for `nmfe75 <dir>/<run>.ctl …` whose control stream says `; based_on: <parent>`, the
// claim line naming the parent's latest published foton (by its listing's bytes, in the sibling
// folder <parent>/<parent>.lst), or a comment why there is none.
async function basedOnLines(repo, cmd) {
  const f = (cmd || '').split(/\s+/);
  if (!/^nmfe\d*$/.test(path.basename(f[0] || '')) || !f[1]) return [];
  let text = '';
  try { text = fs.readFileSync(path.join(repo, f[1]), 'utf8'); } catch (e) { return []; }
  const m = text.match(/^;\s*based_on:\s*(\S+)/m);
  if (!m || m[1] === '-') return [];
  const parent = m[1];
  const lst = path.join(repo, path.dirname(path.dirname(f[1])), parent, parent + '.lst');
  const sum = await sha256File(lst);
  const ids = sum ? await producersOf(repo, sum) : [];
  if (!ids.length) return [`#   based-on ${parent}: not published yet; publish ${parent}'s lineage first, then this one`];
  const id = ids[ids.length - 1];
  return ['cockpit claim based-on ' + sq(JSON.stringify({ 'based-on': id, why: `developed from ${parent}` }))];
}

// parentStepOf: the first model file's parent as {id, why} for cockpit-improve's parentStep, or null
async function parentStepOf(repo, origins) {
  for (const o of origins || []) {
    const sum = o.from_sha256 || (await sha256File(path.join(repo, o.from)));
    const ids = sum ? await producersOf(repo, sum) : [];
    if (ids.length) return { id: ids[ids.length - 1], why: `developed in pharmpy from ${o.from}${(o.via || []).length ? ': ' + o.via.join(', ') : ''}` };
  }
  return null;
}
// improveTakesParent: whether this cockpit-improve takes parentStep in a publish request (a cockpit with the improve
// module lists improve.publish.parent; the separate binary's publish --help names it); asked once per window
let takesParent = null;
function improveTakesParent() {
  if (takesParent) return takesParent;
  takesParent = (async () => {
    if ((await verbs.features(bin('cockpit'))).includes('improve.backend')) return verbs.has(bin('cockpit'), 'improve.publish.parent');
    const c = await improveCmd(['publish', '--help']);
    return new Promise((resolve) => execFile(c.exe, c.args, { timeout: 15000 }, (err, out, errout) =>
      resolve(/parentStep/.test(String(out || '') + String(errout || '')))));
  })();
  return takesParent;
}

// parentStepLines: per model file a step wrote through pharmpy, the parent-step claim about the step just published,
// naming the published step that made the file the model was read from (by the bytes the session read). skip: the
// parent cockpit-improve already got in the publish request (it signs that claim itself); each other parent gets
// its claim once (kton-review N1 on #236: a step with models from several parents keeps all of them).
async function parentStepLines(repo, origins, skip) {
  const out = [], seen = new Set(skip ? [skip] : []);
  for (const o of origins || []) {
    const sum = o.from_sha256 || (await sha256File(path.join(repo, o.from)));
    const ids = sum ? await producersOf(repo, sum) : [];
    const why = `developed in pharmpy from ${o.from}${(o.via || []).length ? ': ' + o.via.join(', ') : ''}`;
    if (!ids.length) { out.push(`#   parent step: ${o.from} is not published yet; publish its step first, then this one (${why})`); continue; }
    const id = ids[ids.length - 1];
    if (seen.has(id)) continue;
    seen.add(id);
    out.push('cockpit claim parent-step ' + sq(JSON.stringify({ 'parent-step': id, why })));
  }
  return out;
}

// shortCall: a publish line as a few words (the call inside its JSON, or the template of a say)
function shortCall(cmd) {
  const m = /'(\{.*\})'\s*$/.exec(cmd || '');
  try {
    const j = m ? JSON.parse(m[1]) : null;
    if (j && j.cmd) return j.cmd.length > 60 ? j.cmd.slice(0, 57) + '…' : j.cmd;
    if (j && j.template) return j.template;
  } catch (e) { /* not JSON */ }
  return (cmd || '').split(' ').slice(1, 3).join(' ');
}

// previousVersion (git backend, metworx a7e9eda1, MH 17.11.): a step that wrote a file whose committed bytes
// (HEAD: what the last publish committed) differ from this run's and came from a published step is a new
// version of that step, as improve makes it a child of its previous version. The foton that published the
// committed bytes, its call, and the file it was found by; null when there is none.
const gitBytes = (repo, rel) => new Promise((resolve) => execFile('git', ['show', 'HEAD:' + rel], { cwd: repo, encoding: 'buffer', maxBuffer: 512 << 20 },
  (err, out) => resolve(err ? null : crypto.createHash('sha256').update(out).digest('hex'))));
async function previousVersion(repo, outs) {
  const now = outs.find((o) => o.sha256);
  if (now && (await producersOf(repo, now.sha256)).length) return null; // these bytes are in kton already: nothing new
  for (const o of outs) {
    if (!o.path || !o.sha256) continue;
    const before = await gitBytes(repo, o.path);
    if (!before || before === o.sha256) continue;
    const ids = await producersOf(repo, before);
    if (!ids.length) continue;
    const id = ids[ids.length - 1];
    const a = await askCockpit(repo, { query: 'record', ref: id });
    return { id, cmd: (a && a.record && a.record.cmd) || '', path: o.path };
  }
  return null;
}
// gitPlan: per step key, a step that is a new version: {action: 'version', text, previous}
async function gitPlan(story) {
  const out = {};
  for (const s of story.steps) {
    if (s.hand || s.published || !(s.writes || []).length) continue;
    const outs = s.writes.map((w, i) => ({ path: w, sha256: (s.hashes || [])[i] }));
    const prev = await previousVersion(story.repo, outs);
    if (prev) out[s.session + '/' + s.task] = { action: 'version', previous: prev,
      text: `new version of ${prev.cmd || 'the step'}: published based on its previous version (${prev.id.replace(/^sha256:/, '').slice(0, 8)}, which made the committed ${prev.path})` };
  }
  return out;
}

// planOf: the story's improve preview, asked once and shared by the in-kton marks and the preview
// lines; fresh asks again (after a publish).
const plans = new WeakMap();
const backendPlans = new WeakSet(); // git mode: plans cockpit-improve made (it says based-on through model-claims)
function planOf(story, fresh) {
  if (fresh || !plans.has(story)) plans.set(story, planFor(story));
  return plans.get(story);
}

// planFor: for a repository in improve mode, what publishing the story's recorded steps does in improve,
// without writing anything: the same drafts Publish sends, in its order, to `cockpit-improve plan --json`
// (cockpit-improve-backend, MH 12.11.: "child step of EDA v1", "new root step", "already in improve").
// Per step key session/task: {action, text, step?, parent?}; {error} when there is no preview.
async function planFor(story) {
  if (!story || !fs.existsSync(cfgFile(story.repo))) return null;
  const git = repoMode(story.repo) !== 'improve';
  const keys = [], drafts = [];
  for (const s of story.steps) {
    if (s.hand || !(s.writes || []).length) continue;
    const d = await getJSON(`${viewerUrl()}api/draft?session=${encodeURIComponent(s.session)}&task=${encodeURIComponent(s.task)}`, 10000).catch(() => null);
    if (!d) continue;
    const req = { inputs: (d.inputs || []).filter((f) => f.use).map((f) => f.path), outputs: (d.outputs || []).filter((f) => f.use).map((f) => f.path), cmd: d.cmd };
    if (!req.outputs.length) continue;
    // the lines of a script that wrote files have one draft, the run's: asked once, said of each
    const at = drafts.findIndex((x) => JSON.stringify(x) === JSON.stringify(req));
    keys.push([s.session + '/' + s.task, at < 0 ? drafts.push(req) - 1 : at]);
  }
  if (!drafts.length) return {};
  const env = process.env;
  // git mode: cockpit-improve's plan works without improve from v0.3.4 (backend 327595a: 'version' with
  // parent.foton for a re-run); an older one refuses, and the panel's own previous-version check stands in
  const pc = await improveCmd(['plan', '--json', JSON.stringify(drafts)], git ? bin('cockpit-improve') : bin('cockpit'));
  const got = await new Promise((resolve) => execFile(pc.exe, pc.args, { cwd: story.repo, timeout: 60000, env, maxBuffer: 16 << 20 }, (err, stdout, stderr) => {
    if (err) return resolve({ error: (String(stderr || '').trim().split('\n').pop() || err.message) });
    try {
      const out = {};
      const plans = JSON.parse(stdout);
      for (const [key, i] of keys) if (plans[i]) out[key] = plans[i];
      resolve(out);
    } catch (e) { resolve({ error: 'no preview: ' + e.message }); }
  }));
  if (!git) return got;
  if (!got.error) { backendPlans.add(got); return unlinked(story.repo, got); }
  return unlinked(story.repo, await gitPlan(story));
}

// unlinked (storytelling 15.12.): a new version is linked to its previous one by a based-on claim, which this
// repository may not allow (cockpit init does not); then the plan says so instead of promising the link.
function unlinked(repo, plan) {
  if (!plan || plan.error || canLink(repo)) return plan;
  for (const p of Object.values(plan)) {
    if (p && p.action === 'version') {
      p.unlinked = true;
      p.warning = 'new version, but not linked to the previous one: this repository does not allow the based-on template (see cockpit recorder doctor)';
    }
  }
  return plan;
}

// wordsForPublished: a step already in kton (the improve shim publishes each NONMEM run it ran)
// still takes the person's description and rationale: signed about its foton, the latest one
// with the step's output bytes, unless kton holds the same words about it already.
// Words it cannot sign come back in unsaid (the publish is then refused, never run without them).
async function wordsForPublished(repo, s, allowed, unsaid) {
  const w = words.wordsOf(s.note);
  const { refused } = words.claimLines(s.note, allowed);
  unsaid.push(...words.unsaidOf(s.sentence || s.where, refused));
  const want = [['describes', 'description', w.description], ['rationale', 'rationale', w.rationale]]
    .filter(([t, , v]) => v && allowed[t]);
  if (!want.length) return [];
  let id = null;
  for (const h of s.hashes || []) { const ids = await producersOf(repo, h); if (ids.length) { id = ids[ids.length - 1]; break; } }
  if (!id) {
    unsaid.push({ step: s.sentence || s.where, template: want[0][0], why: 'it is in kton, but its record was not found here, so its words cannot be signed (cockpit index, then publish again)' });
    return [];
  }
  const about = await askCockpit(repo, { query: 'about', ref: id });
  const has = new Set(((about && about.claims) || []).map((c) => c.predicate + '\u0000' + ((c.object || {}).value || '')));
  const pred = { describes: 'http://purl.org/dc/terms/description', rationale: 'https://w3id.org/ep-plan#hasRationale' };
  const out = [];
  for (const [t, , v] of want) {
    if (has.has(pred[t] + '\u0000' + v)) continue;
    out.push('cockpit say ' + sq(JSON.stringify({ template: t, subject: id, fields: { value: v } })));
  }
  return out.length ? [`# ${s.where}: ${s.sentence} (already in kton: words only)`, ...out] : [];
}

// publishPlan: the lines handed to publish(), what cannot be signed (unsaid; see words.js: nothing is published then)
// and the changes by hand, which are not recorded and so not signed (hand: their sentences).
async function publishPlan(story, file, steps) {
  const unsaid = [], hand = [], sent = new Set();
  const lines = [`# Story of ${path.relative(story.repo, file.path)}`];
  // a step's description and rationale become signed claims about its foton (templates
  // "describes" and "rationale", as cockpit init writes them) where the repository allows
  // them; elsewhere they stay comments
  const allowed = { describes: allowsTemplate(story.repo, 'describes'), rationale: allowsTemplate(story.repo, 'rationale'), note: allowsTemplate(story.repo, 'note'), basedOn: canLink(story.repo) };
  for (const s of steps) {
    if (s.inKton) { // already in kton (a NONMEM run the improve shim published): only the words
      lines.push(...(await wordsForPublished(story.repo, s, allowed, unsaid)));
      continue;
    }
    if (s.hand) { // not recorded, nothing to publish: the person's words stay with the story
      hand.push(s.sentence || s.where || 'a change by hand');
      lines.push(`# ${s.sentence}`);
      lines.push(...noteLines(s.note));
      continue;
    }
    let why = '';
    const d = await getJSON(`${viewerUrl()}api/draft?session=${encodeURIComponent(s.session)}&task=${encodeURIComponent(s.task)}`, 10000).catch((e) => { why = e.message; return null; });
    if (!d) { // the step would go missing, and its words with it: say so
      unsaid.push({ step: s.sentence || s.where || s.task, template: 'draft', why: `its draft could not be read from ktonwatch (${why || 'no answer'}), so it cannot be published` });
      continue;
    }
    // a later line of a script run that is in these lines already: its draft is the run's
    const same = JSON.stringify([s.session, d.cmd, d.inputs, d.outputs]);
    if (sent.has(same) && !s.note) continue;
    sent.add(same);
    lines.push(`# ${s.where}: ${s.sentence}`);
    lines.push(...noteLines(s.note));
    for (const n of d.notes || []) lines.push(`#   note: ${n}`); // e.g. a sourced script that is not self-contained
    const req = { inputs: (d.inputs || []).filter((f) => f.use).map((f) => f.path), outputs: (d.outputs || []).filter((f) => f.use).map((f) => f.path), cmd: d.cmd };
    // a step declared in the story editor (by hand, or kept from a heuristic) is published as declared, never as
    // recorded (kton-cockpit v0.5.11 publish.declared; kton's nk:declared); a corrected recorded step says so
    // a correction that adds what the recorder never saw (a file, another command) comes back declared=hand from ktonwatch
    if (d.declared) { req.declared = d.declared; lines.push(d.edited ? `#   corrected by hand in the story editor: published as declared (${d.declared})` : `#   declared (${d.declared}): not recorded, so not reproducible from a recording`); }
    else if (d.edited) lines.push('#   narrowed in the story editor: only files the recorder saw');
    // a file of the step that is not as the step met it (ktonwatch's now): the record would leave it out, and nobody
    // would see that. Refused also when the person unticked it, as `cockpit recorder check-in` does
    const lost = [...(d.inputs || []), ...(d.outputs || [])].filter((f) => f.now);
    if (lost.length) {
      const why = 'cannot be published: ' + lost.map((f) => `${f.path} (${f.note || f.now})`).join(', ');
      lines.push('#   ' + why);
      unsaid.push({ step: s.sentence || s.where || s.task, template: 'draft', why: why + (s.session === 'declared' ? '. Pick the files again in the story'
        : '. Run the step again, then check in; to keep a change made by hand, make it in a script that writes a new file') });
      continue;
    }
    if (!req.outputs.length) { // the files it wrote are not there with these bytes any more: nothing to sign
      const why = 'cannot be published: ' + ((d.outputs || []).map((f) => `${f.path}${f.note ? ' (' + f.note + ')' : ''}`).join(', ') || 'no output');
      lines.push('#   ' + why);
      unsaid.push({ step: s.sentence || s.where || s.task, template: 'draft', why });
      continue;
    }
    if (!String(req.cmd || '').trim()) { // publish refuses it, after the steps before it were signed
      lines.push('#   cannot be published: no command was recorded');
      unsaid.push({ step: s.sentence || s.where || s.task, template: 'draft', why: 'cannot be published: no command was recorded for it (correct the step in the story and give its command)' });
      continue;
    }
    // improve mode with a cockpit-improve that takes the parent in the request (cockpit-improve-backend 0e4e17e): it
    // places the improve step under its parent's step while publishing, and signs the parent-step claim itself;
    // otherwise the claim follows the publish (and the improve step is placed by the other rules); a further parent
    // (models from several) gets its claim after the publish either way
    const parentAllowed = allowsTemplate(story.repo, 'parent-step') && (d.derived_from || []).length > 0;
    const ps = parentAllowed && repoMode(story.repo) === 'improve' && (await improveTakesParent()) ? await parentStepOf(story.repo, d.derived_from) : null;
    if (ps) { req.parentStep = ps.id; req.parentWhy = ps.why; }
    lines.push('cockpit publish ' + sq(JSON.stringify(req)));
    // see publish(): a say about the foton just published, one per template; the text as JSON: one line,
    // whatever it holds (the script is sent line by line). Words the repository does not admit: unsaid
    const cl = words.claimLines(s.note, allowed);
    lines.push(...cl.lines);
    unsaid.push(...words.unsaidOf(s.sentence || s.where || req.cmd, cl.refused));
    // what the draft says about the step itself (a sourced script that is not self-contained),
    // signed as a note where the repository allows it; the improve backend puts it on the step
    if (allowed.note) for (const x of (d.notes || []).filter((x) => x.startsWith('not self-contained'))) lines.push('cockpit claim note ' + sq(JSON.stringify(x)));
    // a NONMEM run derived from another (`; based_on: run6`, which "New run" writes): signed as
    // based-on the run it came from, its latest published foton
    if (allowed.basedOn) {
      const b = await basedOnLines(story.repo, d.cmd);
      lines.push(...b);
      // git backend: a new version of a published step (an edited script run again) is based on that step
      const viaBackend = repoMode(story.repo) !== 'improve' && backendPlans.has(await planOf(story));
      if (!viaBackend && !b.some((l) => l.startsWith('cockpit claim based-on')) && repoMode(story.repo) !== 'improve') {
        const outs = await Promise.all(req.outputs.map(async (p) => ({ path: p, sha256: await sha256File(path.join(story.repo, p)) })));
        const prev = await previousVersion(story.repo, outs);
        if (prev) lines.push('cockpit claim based-on ' + sq(JSON.stringify({ 'based-on': prev.id, why: `new version of ${prev.cmd || 'the step'}` })));
      }
    }
    // git mode: what the backend says about the published foton (based-on and parent-step for a new version,
    // base/final and \$PROBLEM for NONMEM; nothing twice), as the nmfe75 wrapper does
    // developed in pharmpy (ktonpharmpy, MH 21.11.): the model file this step wrote came from another model file by
    // modeling calls; the step is a child step of the step that made that file (pmx/parent-step), its latest published foton
    if (parentAllowed) lines.push(...(await parentStepLines(story.repo, d.derived_from, ps && ps.id)));
    if (repoMode(story.repo) !== 'improve') lines.push('cockpit model-claims');
  }
  return { text: lines.join('\n'), unsaid, hand };
}
const publishText = async (story, file, steps) => (await publishPlan(story, file, steps)).text;

// storyPublish: the story's Publish. A step or words that cannot be signed refuse it before anything runs (the story shows
// the reason, "Publish stopped: …"); otherwise publish() runs the lines and its refusal comes back the same way.
async function storyPublish(story, file, steps, onProgress) {
  const plan = await publishPlan(story, file, steps);
  if (plan.unsaid.length) {
    const error = words.refusal(plan.unsaid, story.repo);
    if (out) out.appendLine('kton: publish refused: ' + error);
    vscode.window.showErrorMessage('kton: ' + error);
    return { ok: false, error };
  }
  return publish(story.repo, plan.text, onProgress, plan.hand);
}

// cliStory: `cockpit recorder story <file> --json` in the file's cockpit repository, when it names a step; else null.
async function cliStory(file) {
  const repo = cockpitRepoOf(file);
  const cockpit = bin('cockpit');
  if (!repo || !(await verbs.has(cockpit, 'recorder.story'))) return null;
  const s = await verbs.story(cockpit, repo, path.relative(repo, file), process.env);
  return !s.error && (s.steps || []).length ? s : null;
}

async function openStory(context, project, file) {
  const id = file.path + '@' + file.sha256;
  if (stories.has(id)) {
    stories.get(id).reveal();
    const again = notRecorded.get(id);
    if (again) { notRecorded.delete(id); again(); }
    return;
  }
  if (!(await ensureService())) return;
  const media = vscode.Uri.file(path.join(context.extensionPath, 'media'));
  const p = vscode.window.createWebviewPanel('ktonStory', 'Story: ' + path.basename(file.path), vscode.ViewColumn.Active,
    { enableScripts: true, retainContextWhenHidden: true, localResourceRoots: [media] });
  p.iconPath = vscode.Uri.joinPath(media, 'kton.svg');
  stories.set(id, p);
  p.onDidDispose(() => { stories.delete(id); notRecorded.delete(id); });
  const nonce = crypto.randomBytes(16).toString('hex');
  const w = p.webview;
  const page = `<!doctype html><html lang="en"><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src ${w.cspSource}; script-src 'nonce-${nonce}';">
<meta name="viewport" content="width=device-width, initial-scale=1">
<link rel="stylesheet" href="${w.asWebviewUri(vscode.Uri.joinPath(media, 'story.css'))}"></head>
<body><div id="root"><main><p class="muted">Putting the story together …</p></main></div>
<script nonce="${nonce}" src="${w.asWebviewUri(vscode.Uri.joinPath(media, 'story.js'))}"></script></body></html>`;
  w.html = page;
  let story = null;
  let busy = null; // 'publish' | 'reproduce' while one runs
  const send = async () => {
    try {
      story = await getJSON(`${viewerUrl()}api/story?project=${encodeURIComponent(project)}&path=${encodeURIComponent(file.path)}&sha=${encodeURIComponent(file.sha256)}`, 20000);
      Object.defineProperty(story, '_where', { value: { project, file }, enumerable: false });
    } catch (e) {
      // no recording of it here (a run a `cockpit improve` call published, a colleague's check-out): the story kton
      // holds, as `cockpit recorder story` shows it in the terminal
      const cli = await cliStory(file.path);
      const none = /^404\b/.test(e.message); // ktonwatch answered that it has none; anything else is a fault to name
      w.html = cli ? storystate.cliStoryHtml(cli, none ? '' : `ktonwatch did not give its recording (${e.message})`)
        : `<!doctype html><body style="font-family:sans-serif;padding:20px">No story for ${storystate.esc(path.basename(file.path))}: ${none ? 'no step recorded here wrote it, and kton has none that made or read it as it is now' : storystate.esc(e.message)}</body>`;
      notRecorded.set(id, () => { w.html = page; }); // the page says 'ready', and the story is asked for again
      return;
    }
    // notes are kept per line of the story: session/task, or hand/<file>@<hash>
    const mine = await notesFor(new Set(story.steps.map((s) => s.session)));
    const cockpitRepo = fs.existsSync(cfgFile(story.repo));
    const ps = await publishedSteps(story);
    cliPlan = ps.plan;
    const improve = repoMode(story.repo) === 'improve';
    // the recorded steps the person corrected in the story editor (a mark on their line)
    const eds = await getJSON(`${viewerUrl()}api/edits?project=${encodeURIComponent(project)}`, 5000).catch(() => null);
    const edited = Object.fromEntries(Object.keys((eds && eds.steps) || {}).map((k) => [k, true]));
    w.postMessage({ type: 'story', story, notes: mine, cockpitRepo, improve, edited, published: ps.done, sameResult: ps.same,
      workflowRepros: cockpitRepo ? workflowReproductions(story.repo, path.relative(story.repo, file.path)) : [] });
    sendPlan();
  };
  // what Publish would do in improve, per step: once per opening, not per keystroke (about a second)
  // with what the CLI says is checked in (publishedSteps' plan): a step the preview does not know as published shows as in kton, with its words
  let cliPlan = null;
  const sendPlan = async () => { if (story && fs.existsSync(cfgFile(story.repo))) { w.postMessage({ type: 'plan', plan: 'pending' }); const plan = storystate.mergePlan(await planOf(story), cliPlan); if (plan) w.postMessage({ type: 'plan', plan }); } };
  // back in view: read again, so drafts Claude wrote meanwhile (kton_note) show
  p.onDidChangeViewState((e) => { if (e.webviewPanel.active) activeStory = id; if (e.webviewPanel.visible && story) send(); });
  storyInfo.set(id, { project, file, story: () => story, focus: null, refresh: () => (story ? send() : null) });
  activeStory = id;
  p.onDidDispose(() => { storyInfo.delete(id); if (activeStory === id) activeStory = [...storyInfo.keys()].pop() || null; });
  w.onDidReceiveMessage(async (m) => {
    if (m.type === 'focus') { const i = storyInfo.get(id); if (i) i.focus = m.key; return; }
    if (m.type === 'ready') send();
    else if (m.type === 'note') putNote(m.key, m.note).catch((e) => vscode.window.showWarningMessage(`kton: the note was not kept: ${e.message}`));
    else if (m.type === 'showRendered') {
      // an HTML result as it renders (MH 12.11.): Live Preview (ms-vscode.live-server) beside the story; it only reads the file
      const cmds = await vscode.commands.getCommands(true);
      if (cmds.includes('livePreview.start.preview.atFile')) await vscode.commands.executeCommand('livePreview.start.preview.atFile', vscode.Uri.file(file.path));
      else vscode.window.showInformationMessage('kton: install "Live Preview" (ms-vscode.live-server) in the WSL server to see the rendered page here.');
    }
    else if (m.type === 'rerunStep' && story) {
      if (busy) return;
      busy = 'reproduce';
      w.postMessage({ type: 'busy', what: 'reproduce', text: `Re-running step ${m.i} in improve …` });
      let r;
      try { r = await rerunStep(story.repo, m.tree, m.i, (pr) => w.postMessage({ type: 'busy', what: 'reproduce', text: pr.text })); }
      catch (e) { r = { ok: false, error: e.message }; }
      finally { busy = null; }
      w.postMessage({ type: 'done', what: 'reproduce-workflow', ok: r.ok && r.state !== 'failed', error: r.error || `step ${m.i}: ${r.state || 'not run'}`,
        text: r.state ? `Step ${m.i} re-run: ${r.state}` : '' });
      send();
    }
    else if ((m.type === 'compareFinding' || m.type === 'acceptFinding' || m.type === 'investigateFinding') && story) {
      const r = workflowReproductions(story.repo, path.relative(story.repo, file.path)).find((x) => x.tree === m.tree);
      const st = r && (r.steps || []).find((x) => x.i === m.i);
      const o = st && (st.outputs || []).find((x) => x.path === m.path);
      if (!o) return;
      if (m.type === 'compareFinding') await compareFinding(context, story.repo, r, st, o);
      else if (m.type === 'acceptFinding') { if (await acceptFinding(story.repo, r, st, o)) send(); }
      else { writeDecision(story.repo, r.tree, `${st.i}:${o.path}`, { decision: 'investigate', path: o.path, call: st.call, at: new Date().toISOString() }); await compareFinding(context, story.repo, r, st, o); send(); }
    }
    else if (m.type === 'reproduceWorkflow' && story && repoMode(story.repo) !== 'improve') {
      // git backend: the lineage reproduced locally, in an empty folder (reprolocal.js), shown like improve's
      if (busy) return;
      const d = new Date(), two = (x) => String(x).padStart(2, '0');
      const name = await vscode.window.showInputBox({ title: 'kton: reproduce the workflow locally',
        value: `reproduce-${d.getFullYear()}${two(d.getMonth() + 1)}${two(d.getDate())}-${two(d.getHours())}${two(d.getMinutes())}`,
        prompt: `Every step of ${path.basename(file.path)}'s lineage runs again in an empty folder (NONMEM in its container) and is compared. A name for this reproduction:`,
        validateInput: (v) => (/^[A-Za-z0-9._-]+$/.test(v) ? null : 'letters, digits, . _ - only') });
      if (!name) return;
      busy = 'reproduce';
      w.postMessage({ type: 'busy', what: 'reproduce', text: 'Planning the reproduction …' });
      let r = null, err = '';
      try {
        // a published file, and a cockpit with the recorder's verbs: `cockpit recorder reproduce` reruns what
        // was published; otherwise (recorded only, or an older cockpit) the lineage as recorded (reprolocal.js)
        const ids = (await verbs.has(bin('cockpit'), 'recorder.reproduce')) ? await producersOf(story.repo, String(file.sha256).replace(/^sha256:/, '')) : [];
        if (ids.length) {
          w.postMessage({ type: 'busy', what: 'reproduce', text: `Reproducing what ${path.basename(file.path)} rests on (cockpit recorder reproduce) …` });
          r = await verbs.reproduce(bin('cockpit'), { repo: story.repo, foton: ids[ids.length - 1], name, target: path.relative(story.repo, file.path),
            into: freshInto(name), env: process.env });
          if (r.error) throw new Error(r.error);
        } else {
          r = await require('./reprolocal').reproduce({ viewer: viewerUrl(), project, target: file.path, sum: file.sha256, name,
            onProgress: (x) => { const c = String(x.call || ''); w.postMessage({ type: 'busy', what: 'reproduce', text: `Reproducing ${x.i} of ${x.n}: ${c.length > 70 ? c.slice(0, 67) + '…' : c} — ${x.state}` }); } });
        }
        // each step's foton, so an accepted difference is said about it
        for (const st of r.steps) {
          const h = (st.outputs[0] || {}).recorded;
          const ids = h ? await producersOf(story.repo, String(h).replace(/^sha256:/, '')) : [];
          if (ids.length) st.original = { ...st.original, foton: ids[ids.length - 1] };
        }
        fs.writeFileSync(path.join(reproDir(story.repo), name + '.json'), JSON.stringify(r, null, 2) + '\n');
      } catch (e) { err = e.message; }
      finally { busy = null; }
      const sum = r && r.summary;
      w.postMessage({ type: 'done', what: 'reproduce-workflow', ok: !!sum && !sum.failed, error: err || (sum ? '' : 'no result'),
        text: sum ? `Reproduced locally (${name}): ${sum.reproduces} reproduce, ${sum.differs} differ, ${sum.failed} failed` : '' });
      send();
    }
    else if (m.type === 'reproduceWorkflow' && story) {
      if (busy) return;
      busy = 'reproduce';
      w.postMessage({ type: 'busy', what: 'reproduce', text: 'Reproduce in improve …' });
      let r;
      try { r = await reproduceWorkflow(story.repo, file.path, (pr) => w.postMessage({ type: 'busy', what: 'reproduce', text: pr.text })); }
      catch (e) { r = { ok: false, error: e.message }; }
      finally { busy = null; }
      // a run with failed steps ends with exit 2 and still has its result: the story shows it, as a warning
      const sum = r.result && r.result.summary;
      const text = sum ? `Reproduced in improve (tree ${r.result.tree}): ${sum.reproduces || 0} reproduce, ${sum.differs || 0} differ, ${sum.failed || 0} failed` : '';
      w.postMessage({ type: 'done', what: 'reproduce-workflow', cancelled: r.cancelled,
        ok: sum ? !sum.failed : !!r.ok, error: sum ? text : r.error, text });
      send();
    }
    else if (m.type === 'reproduce') { // the result belongs in the story
      if (busy) return;
      busy = 'reproduce';
      w.postMessage({ type: 'busy', what: 'reproduce', text: 'Reproducing in an empty folder …' });
      try { await reproduce(project, file.path, file.sha256); w.postMessage({ type: 'done', what: 'reproduce', ok: true }); }
      catch (e) { w.postMessage({ type: 'done', what: 'reproduce', ok: false, error: e.message }); }
      finally { busy = null; }
      send();
    }
    // ---- the story editor (MH 20./21.11.): correct a recorded step, or declare one by hand; ktonwatch keeps both
    // (/api/edits, /api/declared), and every reader of a step's draft sees the corrected step
    else if (m.type === 'draft') {
      const d = await getJSON(`${viewerUrl()}api/draft?session=${encodeURIComponent(m.session)}&task=${encodeURIComponent(m.task)}`, 10000).catch((e) => ({ error: e.message }));
      w.postMessage({ type: 'draft', key: m.session + '/' + m.task, draft: d });
    }
    else if (m.type === 'pick' && story) {
      // files of the repository only, as repository-relative paths (publish takes nothing else)
      const got = await vscode.window.showOpenDialog({ defaultUri: vscode.Uri.file(story.repo), canSelectMany: true, canSelectFiles: true, canSelectFolders: false,
        openLabel: m.field === 'outputs' ? 'Use as outputs' : 'Use as inputs', title: `kton: ${m.field === 'outputs' ? 'what the step made' : 'what the step used'}` });
      if (!got) return;
      const inside = [], outside = [];
      for (const u of got) { const r = path.relative(story.repo, u.fsPath); (r && !r.startsWith('..') && !path.isAbsolute(r) ? inside : outside).push(r.split(path.sep).join('/')); }
      if (outside.length) vscode.window.showWarningMessage(`kton: not in ${path.basename(story.repo)}, left out: ${outside.length} file(s)`);
      w.postMessage({ type: 'picked', field: m.field, paths: inside });
    }
    else if (m.type === 'saveEdit' || m.type === 'resetEdit') {
      const body = m.type === 'resetEdit' ? { key: m.key } : { key: m.key, inputs: m.inputs, outputs: m.outputs, cmd: m.cmd, by: 'you' };
      try { await sendJSON('PUT', `${viewerUrl()}api/edits`, body); } catch (e) { vscode.window.showWarningMessage(`kton: the correction was not kept: ${e.message}`); }
      send();
    }
    else if (m.type === 'declare' && story) {
      const declared = /^heuristic:[A-Za-z0-9][A-Za-z0-9._-]*$/.test(m.declared || '') ? m.declared : 'hand';
      try { await sendJSON('POST', `${viewerUrl()}api/declared`, { id: m.id || undefined, project, declared, inputs: m.inputs, outputs: m.outputs, cmd: m.cmd, by: 'you' }); }
      catch (e) { vscode.window.showWarningMessage(`kton: the step was not kept: ${e.message}`); }
      send();
    }
    // a workspace heuristic (ktonwatch heuristics.go): pick a registered one, or register a script; its proposals go to
    // the story, where the person checks each in the editor before keeping it as a declared step
    else if (m.type === 'heuristics' && story) {
      const have = await getJSON(`${viewerUrl()}api/heuristics`, 5000).catch(() => ({}));
      const REG = '$(add) Register a script…';
      const pick = await vscode.window.showQuickPick([...Object.keys(have || {}).map((n) => ({ label: n, description: have[n] })), { label: REG, description: 'a script that reads the workspace and proposes steps' }],
        { title: 'kton: reconstruct steps nobody recorded', placeHolder: 'a heuristic' });
      if (!pick) return;
      let name = pick.label;
      if (name === REG) {
        const f = await vscode.window.showOpenDialog({ canSelectMany: false, openLabel: 'Register', title: 'kton: the heuristic script (an executable; JSON in, proposals out)' });
        if (!f) return;
        name = await vscode.window.showInputBox({ title: 'kton: a name for it', value: path.basename(f[0].fsPath).replace(/\.[^.]*$/, ''), validateInput: (v) => (/^[A-Za-z0-9][A-Za-z0-9._-]*$/.test(v) ? null : 'letters, digits, . _ - only') });
        if (!name) return;
        try { await sendJSON('PUT', `${viewerUrl()}api/heuristics`, { name, path: f[0].fsPath }); }
        catch (e) { vscode.window.showWarningMessage(`kton: not registered: ${e.message}`); return; }
      }
      w.postMessage({ type: 'busy', what: 'heuristic', text: `Reconstructing with ${name} …` });
      let props = null, err = '';
      try { props = await sendJSON('POST', `${viewerUrl()}api/heuristics/run`, { project, name }, 90000); } catch (e) { err = e.message; }
      w.postMessage({ type: 'proposals', name, proposals: props || [], error: err });
    }
    else if (m.type === 'undeclare') {
      const ok = await vscode.window.showWarningMessage('Remove this step you declared? The files stay as they are.', { modal: true }, 'Remove');
      if (ok !== 'Remove') return;
      try { await sendJSON('DELETE', `${viewerUrl()}api/declared?id=${encodeURIComponent(m.id)}`, {}); } catch (e) { vscode.window.showWarningMessage(`kton: not removed: ${e.message}`); }
      send();
    }
    // an R value the person marks to keep (MH 21.11.: hashes always, saved only when marked): saveRDS runs in the R
    // console, visibly, so the recorder records it as a step that wrote the file; ktonwatch keeps hash → file
    else if (m.type === 'saveValue' && story) {
      if (!/^[A-Za-z.][A-Za-z0-9._]*$/.test(m.name || '') || !/^md5:[0-9a-f]{32}$/.test(m.hash || '')) return;
      const rel = `objects/${m.name}-${m.hash.slice(4, 12)}.rds`;
      const code = `dir.create("objects", showWarnings = FALSE); saveRDS(${m.name}, ${JSON.stringify(rel)})`;
      let positron = null;
      try { positron = require('positron'); } catch (e) { /* plain VS Code */ }
      if (positron && positron.runtime && positron.runtime.executeCode) {
        try { await positron.runtime.executeCode('r', code, true); }
        catch (e) { vscode.window.showWarningMessage(`kton: the R console did not run it: ${e.message}`); return; }
      } else {
        await vscode.env.clipboard.writeText(code);
        vscode.window.showInformationMessage(`kton: run this in the R session that holds ${m.name} (copied): ${code}`);
      }
      // the value is what the R recorder hashed; the file is what saveRDS wrote from it
      sendJSON('POST', `${viewerUrl()}api/values/saved`, { hash: m.hash, name: m.name, path: path.join(story.repo, rel), project }).catch(() => {});
      setTimeout(send, 3000);
    }
    else if (m.type === 'diff') diffReproduced(project, m);
    else if (m.type === 'inkton' && story) openInKton(project, story.repo, file.sha256, path.basename(file.path));
    else if (m.type === 'save') {
      const to = await vscode.window.showSaveDialog({ defaultUri: vscode.Uri.file(path.join(story ? story.repo : project, path.basename(file.path) + '.story.md')), filters: { Markdown: ['md'] } });
      if (to) { fs.writeFileSync(to.fsPath, m.markdown); vscode.window.showTextDocument(to); }
    } else if (m.type === 'publish' && story) {
      if (busy) return; // a second click while one runs: ignored, no second publish
      busy = 'publish';
      w.postMessage({ type: 'busy', what: 'publish', text: 'Preparing the publish …' });
      // the sessions published from are kept: prune leaves them (MH 18.11.)
      for (const sid of new Set((m.steps || []).map((x) => x.session).filter(Boolean))) keepSession(sid, true).catch(() => {});
      let r;
      try {
        r = await storyPublish(story, file, m.steps, (pr) => w.postMessage({ type: 'busy', what: 'publish',
          text: `Publishing ${pr.i} of ${pr.n}: ${pr.kind === 'publish' ? 'step' : 'words'} ${shortCall(pr.cmd)} …` }));
      } catch (e) { r = { ok: false, error: e.message }; }
      finally { busy = null; }
      w.postMessage({ type: 'done', what: 'publish', ...(r || { ok: true }) });
      const look = async () => { if (stories.has(id)) { const ps = await publishedSteps(story, true); cliPlan = ps.plan; w.postMessage({ type: 'published', published: ps.done, sameResult: ps.same }); sendPlan(); } };
      // improve: the lines have run (all, or up to the one that stopped): the story shows what is in kton now
      if (r && !r.inTerminal && !r.nothing && !r.cancelled) await look();
      // git: the typed terminal does the work; look again a few times so the story catches up
      if (r && r.inTerminal) for (const ms of [5000, 15000, 40000]) setTimeout(look, ms);
    }
  });
}

// ------------------------------------------------------------------ the file in kton (kton-web)
// kton-web's graph viewer, in the editor beside the story, in its editor profile (?view=extension):
// the graph, each step's command, description and rationale, inputs and outputs without hashes,
// and the file actions below. Its records come as a portion of the cockpit's store around the file
// (?select=, expandable on click), joined by file hash with the project's recorded graph
// (?graph=): recorded only, signed only, both. ktonwatch serves all of it from one origin: kton-web
// (/web/), the recorded graph (/kton/graph.json) and the cockpit's data handler
// (/kton/reg/<id>/data/select: through its index, with the trust tiers). kton-web verifies every
// record itself. A second file of the same project re-centres the tab instead of reloading it.
const ktonPanels = new Map(); // repo → {panel, project, selection}
const FILE_ACTIONS = [
  { id: 'open', label: 'Open', on: 'both' },
  { id: 'story', label: 'Story', on: 'output' },
  { id: 'today', label: 'Compare with today', on: 'both' },
  { id: 'copy', label: 'Copy into my project', on: 'both' },
];
const panelOf = (project) => [...ktonPanels.values()].find((x) => !project || x.project === project);
async function openInKton(project, repo, sum, name, opts) {
  opts = opts || {};
  if (!(await ensureService())) return;
  const shown = ktonPanels.get(repo);
  if (shown && shown.project === project) { // the viewer finds the file, asking the store if it must
    shown.panel.reveal(vscode.ViewColumn.Beside);
    shown.panel.title = `kton: ${name || path.basename(repo)}`;
    shown.panel.webview.postMessage({ type: 'set', state: { focus: 'sha256:' + sum } });
    return shown;
  }
  // a repository the MCP tools admitted (an explore repository): its signed records only, nothing recorded
  const p0 = opts.registry ? null : ((await getJSON(viewerUrl() + 'api/projects').catch(() => [])) || []).find((x) => x.path === project);
  const reg = opts.registry || (p0 && p0.registry);
  // relative to the viewer page (web/viewers/graph/): behind a proxy the viewer is not at the host's root
  const g = '../../../kton/graph.json?project=' + encodeURIComponent(project);
  const q = (reg ? 'select=' + encodeURIComponent(`../../../kton/reg/${reg}/data/select`) + '&' : '') +
    (opts.registry ? '' : 'graph=' + encodeURIComponent(g) + '&') + 'focus=' + encodeURIComponent('sha256:' + sum) + '&mode=anc&view=' + encodeURIComponent(graphView()) +
    '&sketch=pmx'; // the pmx configuration: its marks, relations and questions, for every view (kton-web ADR-001 step 5)
  const src = await externalViewer('web/viewers/graph/?' + q);
  const originOf = new URL(src).origin;
  let panel = shown && shown.panel;
  if (!panel) {
    panel = vscode.window.createWebviewPanel('ktonGraph', 'kton', vscode.ViewColumn.Beside, { enableScripts: true, retainContextWhenHidden: true });
    panel.onDidDispose(() => ktonPanels.delete(repo));
    panel.webview.onDidReceiveMessage((m) => {
      // the viewer reports every change of state: keep what the person selected (kton_selection)
      if (m.type === 'kton:state' && m.state && ktonPanels.get(repo)) ktonPanels.get(repo).selection = m.state.selection || [];
      ktonIntent(project, m);
    });
  } else panel.reveal(vscode.ViewColumn.Beside);
  const entry = { panel, project, selection: [] };
  ktonPanels.set(repo, entry);
  panel.title = `kton: ${name || path.basename(repo)}`;
  const nonce = crypto.randomBytes(16).toString('hex');
  // the viewer takes messages from its own origin and from ?host=, the webview's, which only the
  // webview knows: so the iframe's address is completed in here
  panel.webview.html = `<!doctype html><html><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; frame-src ${originOf}; script-src 'nonce-${nonce}'; style-src 'unsafe-inline';">
<style>html,body,iframe{margin:0;padding:0;border:0;width:100%;height:100%;overflow:hidden}</style></head>
<body><iframe id="kweb"></iframe>
<script nonce="${nonce}">
  const vscode = acquireVsCodeApi(), viewer = ${JSON.stringify(originOf)}, frame = document.getElementById('kweb');
  // until the viewer is ready, what the extension sends waits
  let ready = false; const waiting = [];
  const post = (state) => frame.contentWindow.postMessage({type: 'kton:set', state}, viewer);
  const set = (state) => ready ? post(state) : waiting.push(state);
  frame.src = ${JSON.stringify(src + require('./externalurl').sep(src))} + 'host=' + encodeURIComponent(window.origin);
  window.addEventListener('message', (e) => {
    if (e.origin === viewer && e.data && e.data.type === 'kton:ready') {
      ready = true;
      post({view: {actions: ${JSON.stringify(FILE_ACTIONS)}, select: {multi: true}}});              // the editor's file actions; multi-select
      while (waiting.length) post(waiting.shift());
    } else if (e.origin === viewer && e.data && /^kton:/.test(e.data.type || '')) vscode.postMessage(e.data); // intents, state, refusals
    else if (e.data && e.data.type === 'set') set(e.data.state);                                     // from the extension
  });
</script></body></html>`;
  if (!reg) vscode.window.setStatusBarMessage('kton: no cockpit repository for this project: only what was recorded is shown', 5000);
  return entry;
}

// what the viewer asks the editor to do (kton-web core/host.js): {type:'kton:intent', intent:{type:'act',
// action, file:{name, hash, role}, node}} for a file action; a link comes as an intent with a uri
async function ktonIntent(project, m) {
  if (m.type === 'kton:refused') { vscode.window.setStatusBarMessage(`kton: the viewer cannot ${m.what || 'do that'}${m.why ? ': ' + m.why : ''}`, 6000); return; }
  if (m.type !== 'kton:intent' || !m.intent) return;
  const it = m.intent;
  if (!(it.type === 'act' && it.file && it.file.hash)) { if (it.uri) vscode.env.openExternal(vscode.Uri.parse(it.uri)); return; }
  const sum = String(it.file.hash).replace(/^sha256:/, '');
  // the file of this project with these bytes, as recorded; else one by its name
  const files = (await getJSON(`${viewerUrl()}api/files?project=${encodeURIComponent(project)}`, 10000).catch(() => [])) || [];
  const f = files.find((x) => x.sha256 === sum) || files.find((x) => x.path === path.join(project, it.file.name || ''));
  const onDisk = f && fs.existsSync(f.path) && (await sha256File(f.path)) === sum;
  const kept = fs.existsSync(casFile(sum)) ? casFile(sum) : null;
  // the recorded bytes as a file the editor can show, named like the original
  const recordedCopy = () => {
    const to = path.join(reproRoot(), '.kton-recorded', sum.slice(0, 12), path.basename(it.file.name || sum));
    fs.mkdirSync(path.dirname(to), { recursive: true });
    if (!fs.existsSync(to)) fs.copyFileSync(kept, to);
    return to;
  };
  switch (it.action) {
    case 'open':
      if (onDisk) return vscode.commands.executeCommand('vscode.open', vscode.Uri.file(f.path));
      if (kept) { vscode.commands.executeCommand('vscode.open', vscode.Uri.file(recordedCopy())); vscode.window.setStatusBarMessage('kton: the recorded version (the file has other bytes today, or is elsewhere)', 5000); return; }
      return vscode.window.showWarningMessage(`kton: ${it.file.name} with these bytes is not here, and no copy is kept`);
    case 'story':
      if (f && f.produced_by) return openStory(extContext, project, f);
      return vscode.window.showWarningMessage(`kton: no recorded step of this project wrote ${it.file.name}`);
    case 'copy': {
      const r = await copyIntoProject(project, sum, it.file.name, it.file.name);
      if (!r.ok && r.message !== 'declined') vscode.window.showWarningMessage('kton: ' + r.message);
      return;
    }
    case 'today': {
      const now = f && fs.existsSync(f.path) ? f.path : null;
      if (!now) return vscode.window.showWarningMessage(`kton: ${it.file.name} is not in this project today`);
      if (onDisk) return vscode.window.setStatusBarMessage(`kton: ${it.file.name} has the same bytes today`, 5000);
      if (!kept) return vscode.window.showWarningMessage(`kton: the version in the graph (${sum.slice(0, 12)}) is not kept, nothing to compare with`);
      return vscode.commands.executeCommand('vscode.diff', vscode.Uri.file(recordedCopy()), vscode.Uri.file(now), `${path.basename(now)}: in the graph ↔ today`);
    }
  }
}

// ------------------------------------------------------------------ Claude
// The Claude extension in Positron is Claude Code: it reads Claude Code's MCP configuration. This
// adds ktonwatch's MCP tools there, in a visible terminal; the token is read from its file by the
// shell, so it does not show on screen.
function connectClaude() {
  const tokenFile = tokenfile.tokenFile(process.env, home, process.platform, fs.existsSync, tokenfile.holdsToken);
  if (!fs.existsSync(tokenFile)) { vscode.window.showErrorMessage(`kton: no ${tokenFile} yet: ktonwatch serve makes it (restart it, or open the kton side bar)`); return; }
  if (tokenFile === tokenfile.oldTokenFile(home)) out.appendLine(`kton: the token is read from ${tokenFile}, where it was kept before; its place is now ${tokenfile.newTokenFile(process.env, home, process.platform)}`);
  const url = viewerUrl() + 'mcp';
  const term = vscode.window.createTerminal({ name: 'kton: connect Claude', shellPath: '/bin/bash' });
  term.show();
  term.sendText('claude mcp remove kton --scope user >/dev/null 2>&1; ' +
    `claude mcp add --scope user --transport http kton ${url} --header "Authorization: Bearer $(cat ${tokenFile})" && ` +
    'echo && echo "kton is connected: start a new Claude conversation, then ask e.g. \"which of my recorded steps have no description?\""');
}

// the cockpit repository a project is in (cockpitRepoOf takes a file and starts in its folder)
const repoOfProject = (project) => cockpitRepoOf(path.join(project, '.kton-probe'));

// ------------------------------------------------------------------ copy a file over
// The bytes of a file by its hash: kept in the CAS, or a file of a recorded project with these
// bytes, or the file a record of the repository's federation names (another analyst's script or
// dataset) in that source's folder. Always checked against the hash.
async function findBytes(project, sum) {
  if (fs.existsSync(casFile(sum)) && (await sha256File(casFile(sum))) === sum) return { file: casFile(sum), from: 'the recorder\'s copy' };
  for (const p of (await getJSON(viewerUrl() + 'api/projects').catch(() => [])) || []) {
    const files = (await getJSON(`${viewerUrl()}api/files?project=${encodeURIComponent(p.path)}`, 10000).catch(() => [])) || [];
    for (const f of files) if (f.sha256 === sum && fs.existsSync(f.path) && (await sha256File(f.path)) === sum) return { file: f.path, from: f.path };
  }
  // the target's repository first, then those of the other recorded projects: each asks kton
  // through its own federation and trust tiers
  const repos = [...new Set([repoOfProject(project),
    ...((await getJSON(viewerUrl() + 'api/projects').catch(() => [])) || []).map((p) => repoOfProject(p.path))].filter(Boolean))];
  for (const repo of repos) {
    const found = await findInRepo(repo, sum);
    if (found) return found;
  }
  return null;
}
async function findInRepo(repo, sum) {
  let cfg = {};
  try { cfg = JSON.parse(fs.readFileSync(cfgFile(repo), 'utf8')); } catch (e) { return null; }
  const dirs = [repo, ...(((cfg.federation || {}).sources) || []).filter((x) => x.kind === 'dir' && x.path).map((x) => path.isAbsolute(x.path) ? x.path : path.join(repo, x.path))];
  const ids = new Set();
  for (const q of ['producer', 'uses']) {
    const a = await askCockpit(repo, { query: q, ref: 'sha256:' + sum });
    for (const id of (a && a.included) || []) ids.add(id);
  }
  for (const id of ids) {
    const a = await askCockpit(repo, { query: 'record', ref: id });
    const rec = (a && a.record) || {};
    for (const f of [...(rec.inputs || []), ...(rec.outputs || [])]) {
      if (String(f.hash || '').replace(/^sha256:/, '') !== sum || !f.path) continue;
      for (const d of dirs) {
        const cand = path.join(d, f.path);
        if (fs.existsSync(cand) && (await sha256File(cand)) === sum) return { file: cand, from: cand };
      }
    }
  }
  return null;
}
async function copyIntoProject(project, sum, name, to) {
  const target = path.join(project, to || name || sum.slice(0, 12));
  const rel = path.relative(project, target);
  if (rel.startsWith('..') || path.isAbsolute(rel)) return { ok: false, message: `${to} is not inside the project` };
  const src = await findBytes(project, sum);
  if (!src) return { ok: false, message: `no copy of ${name || sum.slice(0, 12)} (sha256 ${sum.slice(0, 12)}) is reachable here: not kept, not in a recorded project, not in a federated source's folder` };
  const exists = fs.existsSync(target);
  if (exists && (await sha256File(target)) === sum) return { ok: true, message: `${rel} has these bytes already` };
  const pick = await vscode.window.showInformationMessage(
    `Copy ${name || 'the file'} (sha256 ${sum.slice(0, 12)}) from ${src.from} into ${path.basename(project)}/${rel}?` +
    (exists ? ` ${rel} exists with other content and will be replaced.` : ''), { modal: true }, exists ? 'Replace' : 'Copy');
  if (!pick) return { ok: false, message: 'declined' };
  fs.mkdirSync(path.dirname(target), { recursive: true });
  fs.copyFileSync(src.file, target);
  fs.chmodSync(target, 0o644); // a copy from the CAS is read-only
  vscode.window.setStatusBarMessage(`kton: copied into ${rel}`, 5000);
  return { ok: true, message: `copied into ${rel} (from ${src.from})`, data: { path: target } };
}

// ------------------------------------------------------------------ the assistant's requests (ktonwatch /api/ui/events)
// What an assistant asks through the MCP tools and only the editor can do. One subscription per
// window, again after ktonwatch restarts; each event is answered (POST /api/ui/answer).
async function uiDo(context, ev) {
  const a = ev.args || {};
  switch (ev.action) {
    case 'open_story': {
      const files = (await getJSON(`${viewerUrl()}api/files?project=${encodeURIComponent(a.project)}`, 10000).catch(() => [])) || [];
      const f = files.find((x) => x.path === a.path && x.sha256 === a.sha256 && x.produced_by);
      if (!f) return { ok: false, message: `no recorded step wrote ${path.relative(a.project, a.path)} with these bytes` };
      await openStory(context, a.project, f);
      return { ok: true, message: `opened the story of ${path.relative(a.project, a.path)}` };
    }
    case 'open_graph': {
      const repo = repoOfProject(a.project) || a.project;
      const e = await openInKton(a.project, repo, a.sha256, a.title || (a.path ? path.basename(a.path) : a.sha256.slice(0, 12)), { registry: a.registry });
      return e ? { ok: true, message: 'the graph shows it' } : { ok: false, message: 'the graph could not be opened' };
    }
    case 'select': {
      let e = panelOf(a.project);
      if (!e) {
        const first = (a.selection || [])[0];
        if (!first) return { ok: true, message: 'no graph open, nothing to clear' };
        e = await openInKton(a.project, repoOfProject(a.project) || a.project, first.replace(/^sha256:/, ''), 'selection');
        if (!e) return { ok: false, message: 'the graph could not be opened' };
      }
      e.panel.reveal(vscode.ViewColumn.Beside);
      e.panel.webview.postMessage({ type: 'set', state: { view: { select: { multi: true } }, selection: a.selection || [] } });
      return { ok: true, message: `${(a.selection || []).length} selected` };
    }
    case 'current_story': {
      // the story in front: what the person is looking at, with the drafts as they stand now
      const info = storyInfo.get(activeStory);
      const st = info && info.story();
      if (!st) return { ok: false, message: 'no story is open in Positron' };
      const notes = await notesFor(new Set(st.steps.map((x) => x.session)));
      const ps = await publishedSteps(st).catch(() => ({ done: {}, same: {} }));
      const key = (x) => (x.hand ? null : `${x.session}/${x.task}`);
      const steps = st.steps.map((x) => {
        const k = key(x), n = (k && notes[k]) || {};
        return { key: k, when: x.when_ns, where: x.where, code: x.code, sentence: x.sentence, on_path: !!x.on_path, hand: !!x.hand,
          reads: x.reads || [], writes: x.writes || [], in_kton: !!(k && (ps.done || {})[k]), same_result: !!(k && (ps.same || {})[k]),
          // a step already in kton: its words are changed in the story (Publish says them), not drafted by an assistant
          locked: !!(k && (ps.done || {})[k]),
          description: (typeof n === 'string' ? n : n.description) || '', rationale: (typeof n === 'string' ? '' : n.rationale) || '' };
      });
      return { ok: true, message: `the story of ${path.relative(info.project, info.file.path)} is open (${steps.length} steps)`,
        data: { project: info.project, path: info.file.path, sha256: info.file.sha256, repo: st.repo, focus: info.focus, steps } };
    }
    case 'step_in_kton': {
      // the panel's own check (publishedSteps), so the MCP's kton_note follows the same rule as the story:
      // the open story that has the step, else a story of that one step from its draft
      const key = String(a.key || '');
      const [sess, task] = key.split('/');
      for (const i of storyInfo.values()) {
        const st = i.story();
        if (st && st.steps.some((x) => `${x.session}/${x.task}` === key)) {
          const ps = await publishedSteps(st);
          return { ok: true, message: 'checked in the open story', data: { key, in_kton: !!ps.done[key] } };
        }
      }
      const sessions = (await getJSON(viewerUrl() + 'api/sessions').catch(() => [])) || [];
      const list = Array.isArray(sessions) ? sessions : (sessions.sessions || []);
      const se = list.find((x) => x.id === sess);
      const repo = se && repoOfProject(se.project);
      if (!repo) return { ok: true, message: 'not in a cockpit repository', data: { key, in_kton: false } };
      const d = await getJSON(`${viewerUrl()}api/draft?session=${encodeURIComponent(sess)}&task=${encodeURIComponent(task)}`, 10000).catch(() => null);
      const outs = ((d && d.outputs) || []).filter((f) => f.use);
      if (!outs.length) return { ok: true, message: 'the step wrote nothing to publish', data: { key, in_kton: false } };
      const one = { repo, steps: [{ session: sess, task, writes: outs.map((f) => f.path), hashes: outs.map((f) => f.sha256).filter(Boolean) }] };
      const ps = await publishedSteps(one, true);
      return { ok: true, message: 'checked', data: { key, in_kton: !!ps.done[key] } };
    }
    case 'notes_changed': {
      // a draft was written (kton_note): the open stories show it at once
      for (const i of storyInfo.values()) i.refresh();
      return { ok: true, message: `${storyInfo.size} open stor${storyInfo.size === 1 ? 'y' : 'ies'} refreshed` };
    }
    case 'get_selection': {
      const e = panelOf(a.project);
      if (!e) return { ok: false, message: 'no graph is open' };
      return { ok: true, message: `${(e.selection || []).length} step(s) selected`, data: { project: e.project, selection: e.selection || [] } };
    }
    case 'copy':
      return copyIntoProject(a.project, a.sha256, a.name, a.to);
  }
  return { ok: false, message: 'unknown action ' + ev.action };
}
function listenUI(context) {
  let stopped = false, req, pending = false;
  // one reconnect at a time: a stream that ends can report both 'end'/'error' on the response and
  // 'error' on the request, and two subscriptions would carry out every request twice
  const again = (ms) => { if (pending || stopped) return; pending = true; setTimeout(() => { pending = false; connect(); }, ms); };
  const connect = () => {
    if (stopped) return;
    // this window says what it is: an assistant's request about a project goes to the window that has it
    // open, and Positron's before another editor's (MH 12.11., mh4)
    const q = new URLSearchParams({ app: vscode.env.appName || '' });
    for (const f of vscode.workspace.workspaceFolders || []) q.append('folder', f.uri.fsPath);
    req = http.get(viewerUrl() + 'api/ui/events?' + q.toString(), (res) => {
      if (res.statusCode !== 200) { res.resume(); return again(10000); }
      let buf = '';
      res.on('data', (c) => {
        buf += c;
        let i;
        while ((i = buf.indexOf('\n\n')) >= 0) {
          const chunk = buf.slice(0, i); buf = buf.slice(i + 2);
          const line = chunk.split('\n').find((l) => l.startsWith('data: '));
          if (!line) continue;
          let ev; try { ev = JSON.parse(line.slice(6)); } catch (e) { continue; }
          uiDo(context, ev).catch((e) => ({ ok: false, message: String(e.message || e) }))
            .then((ans) => sendJSON('POST', viewerUrl() + 'api/ui/answer', Object.assign({ id: ev.id }, ans)).catch(() => { /* another window answered */ }));
        }
      });
      res.on('end', () => again(3000));
      res.on('error', () => again(3000));
    });
    req.on('error', () => again(10000));
  };
  connect();
  context.subscriptions.push({ dispose: () => { stopped = true; if (req) req.destroy(); } },
    // other folders open: subscribe again with them (the old stream ends and reconnects)
    vscode.workspace.onDidChangeWorkspaceFolders(() => { if (req) req.destroy(); }));
}

async function openInBrowser() {
  if (!(await ensureService())) return;
  vscode.env.openExternal(vscode.Uri.parse(await externalViewer()));
}

// ------------------------------------------------------------------ activation
let extContext; // for what opens a story from outside one (the viewer's actions)
// ------------------------------------------------------------------ reproduce the workflow in improve
// MH 12.11.: Reproduce a file's whole lineage (or everything published) in improve, in a NEW tree the
// person names; the original tree stays untouched. Every step runs again in improve on the outputs the
// reproduction made upstream (an independent re-run: a difference upstream shows downstream, traced back
// to where it began). cockpit-improve does the work (contract with cockpit-improve-backend, 12.11.):
//   cockpit-improve reproduce --workflow <file>|--all --tree <name> [--plan] --json
// prints JSON lines on stdout: {event:"plan", steps}, {event:"step", i, n, call, state, step, original, …},
// {event:"result", …}; the result is kept in .kton/local/improve/reproduce/<tree>.json (ADR-016). Exit 0 all reproduce,
// 1 something differs, 2 could not run. cockpit-improve acts as the person signed in with `cockpit-improve login`
// ("kton: Sign in to improve"), reading that sign-in itself.
function improveTree(repo) {
  try { return ((JSON.parse(fs.readFileSync(cfgFile(repo), 'utf8')).repo || {}).improve || {}).tree || 'kton'; } catch (e) { return 'kton'; }
}
const reproDir = (repo) => path.join(repo, '.kton', 'local', 'improve', 'reproduce');
// jsonLines: the JSON objects among a command's output lines (other lines are the command's talk)
function jsonLines(text) {
  const out = [];
  for (const l of String(text).split('\n')) {
    const t = l.trim();
    if (!t.startsWith('{')) continue;
    try { out.push(JSON.parse(t)); } catch (e) { /* not JSON */ }
  }
  return out;
}
const stepsOf = (ev) => (Array.isArray(ev.steps) ? ev.steps.length : Number(ev.steps) || 0);
function reproArgs(repo, target, all, tree, plan) {
  return ['reproduce', ...(all ? ['--all'] : ['--workflow', path.relative(repo, target)]), '--tree', tree, ...(plan ? ['--plan'] : []), '--json'];
}
// runReproduce: cockpit-improve reproduce in a visible terminal, its JSON lines turned into progress
async function runReproduce(repo, args, env, onProgress) {
  for (const t of vscode.window.terminals) if (t.name === 'kton reproduce (improve)') t.dispose();
  const outE = new vscode.EventEmitter();
  const say = (x) => outE.fire(String(x).replace(/\r?\n/g, '\r\n'));
  let finish, child = null;
  const finished = new Promise((r) => { finish = r; });
  const events = [];
  const rc = await improveCmd(args, bin('cockpit'));
  const runIt = () => {
    say(`cd ${repo}\n$ ${rc.label} ${args.join(' ')}\n`);
    child = spawn(rc.exe, rc.args, { cwd: repo, env });
    let buf = '';
    child.stdout.on('data', (dat) => {
      buf += dat;
      let k;
      while ((k = buf.indexOf('\n')) >= 0) {
        const line = buf.slice(0, k); buf = buf.slice(k + 1);
        const ev = jsonLines(line)[0];
        if (!ev) { say(line + '\n'); continue; }
        events.push(ev);
        if (ev.event === 'step') {
          say(`[${ev.i}/${ev.n || '?'}] ${ev.state}: ${ev.call || ''}\n`);
          const call = String(ev.call || ''); onProgress({ text: `Reproducing ${ev.i} of ${ev.n || '?'}: ${call.length > 70 ? call.slice(0, 67) + '…' : call} — ${ev.state}` });
        } else if (ev.event === 'plan') say(`${stepsOf(ev)} steps\n`);
        else if (ev.event === 'error') say(`refused: ${ev.message || ev.code}\n`);
      }
    });
    child.stderr.on('data', (dat) => say(dat));
    child.on('error', (e) => { say(e.message + '\n'); finish({ code: 2, error: e.message }); });
    child.on('close', (code) => finish({ code }));
  };
  const pty = { onDidWrite: outE.event, open: () => runIt(), close: () => { if (child) child.kill(); finish({ code: 2, error: 'the terminal was closed' }); } };
  vscode.window.createTerminal({ name: 'kton reproduce (improve)', pty }).show(true);
  return { end: await finished, events };
}
// rerunStep: one step of a kept reproduction again (cockpit-improve reproduce --resume <tree> --step <i>)
async function rerunStep(repo, tree, i, onProgress = () => {}) {
  if (!(await improveReady(repo, 'reproduce'))) return { ok: false, error: 'not signed in to improve' };
  const env = process.env;
  const { end, events } = await runReproduce(repo, ['reproduce', '--resume', tree, '--step', String(i), '--json'], env, onProgress);
  const refused = events.find((e) => e.event === 'error');
  const last = events.filter((e) => e.event === 'step' && e.i === i).pop();
  return { ok: !refused && end.code !== 2 || !!last, state: last && last.state, error: end.error || (refused && (refused.message || refused.code)) || '' };
}
async function reproduceWorkflow(repo, target, onProgress = () => {}) {
  if (!(await improveReady(repo, 'reproduce'))) return { ok: false, error: 'not signed in to improve' };
  const rel = path.relative(repo, target);
  const which = await vscode.window.showQuickPick([
    { label: `The lineage of ${rel}`, description: 'every step it depends on', all: false },
    { label: 'All published steps', description: 'the whole tree', all: true },
  ], { title: 'kton: reproduce in improve', placeHolder: 'What should be reproduced?' });
  if (!which) return { ok: false, cancelled: true };
  const d = new Date(), two = (x) => String(x).padStart(2, '0');
  const proposal = `${improveTree(repo)}-reproduce-${d.getFullYear()}${two(d.getMonth() + 1)}${two(d.getDate())}-${two(d.getHours())}${two(d.getMinutes())}`;
  const tree = await vscode.window.showInputBox({
    title: 'kton: reproduce in improve', value: proposal,
    prompt: `A NEW tree in improve for the reproduction. The original tree "${improveTree(repo)}" stays untouched.`,
    validateInput: (v) => (!/^[A-Za-z0-9._-]+$/.test(v) ? 'letters, digits, . _ - only'
      : v === improveTree(repo) ? 'that is the original tree; name a new one'
      : fs.existsSync(path.join(reproDir(repo), v + '.json')) ? 'a reproduction with this name exists already' : null),
  });
  if (!tree) return { ok: false, cancelled: true };
  const env = process.env;
  onProgress({ text: 'Planning the reproduction …' });
  const pc = await improveCmd(reproArgs(repo, target, which.all, tree, true), bin('cockpit'));
  const plan = await new Promise((resolve) => execFile(pc.exe, pc.args, { cwd: repo, env, timeout: 120000, maxBuffer: 16 << 20 },
    (err, stdout, stderr) => resolve({ err, events: jsonLines(stdout), stderr: String(stderr || '') })));
  const pe = plan.events.find((e) => e.event === 'plan');
  const perr = plan.events.find((e) => e.event === 'error');
  if (perr) return { ok: false, error: perr.message || perr.code || 'refused' };
  if (!pe) return { ok: false, error: 'no plan: ' + ((plan.stderr.trim().split('\n').pop()) || (plan.err && plan.err.message) || 'no answer') };
  const n = stepsOf(pe);
  const ok = await vscode.window.showWarningMessage(
    `Reproduce ${n} step${n === 1 ? '' : 's'} (${which.all ? 'everything published' : 'the lineage of ' + rel}) in improve, in the new tree "${tree}"? ` +
    'Each step runs again in improve on the reproduced upstream outputs; NONMEM takes about a minute per run.', { modal: true }, 'Reproduce');
  if (ok !== 'Reproduce') return { ok: false, cancelled: true };
  // visible, like publishing: the command's own output in a terminal, the steps in the story
  const { end, events } = await runReproduce(repo, reproArgs(repo, target, which.all, tree, false), env, onProgress);
  let result = null;
  try { result = JSON.parse(fs.readFileSync(path.join(reproDir(repo), tree + '.json'), 'utf8')); } catch (e) { result = events.filter((e2) => e2.event === 'result').pop() || null; }
  if (result && !result.steps) result.steps = events.filter((e2) => e2.event === 'step');
  if (result) { result.tree = result.tree || tree; result.target = result.target || (which.all ? '' : rel); }
  const refused = events.find((e2) => e2.event === 'error');
  if (result && Array.isArray(result.steps) && result.steps.length && end.code === 2 && !refused) end.code = 1; // some steps failed: a result all the same
  return { ok: end.code === 0 || end.code === 1, code: end.code,
    error: end.error || (refused && (refused.message || refused.code)) || (end.code === 2 ? 'could not run (see the terminal "kton reproduce (improve)")' : ''), result };
}
// ------------------------------------------------------------------ a reproduction's findings
// MH 12.11.: a 'differs' is a finding, not a failure. The person sees both versions (images side by side
// with a pixel-diff overlay, text and tables in the diff editor) and decides per finding: accept it as an
// environment difference with a reason (a note about the step, and kept beside the result), or
// investigate. The recorded bytes come from the recorder's content store (or a file with those bytes);
// the reproduced ones from the result (reproducedPath, written by cockpit-improve).
const decisionsFile = (repo, tree) => path.join(reproDir(repo), `${tree}.decisions.json`);
function readDecisions(repo, tree) {
  try { return JSON.parse(fs.readFileSync(decisionsFile(repo, tree), 'utf8')) || {}; } catch (e) { return {}; }
}
function writeDecision(repo, tree, key, d) {
  const all = readDecisions(repo, tree);
  all[key] = d;
  fs.mkdirSync(reproDir(repo), { recursive: true });
  fs.writeFileSync(decisionsFile(repo, tree), JSON.stringify(all, null, 2) + '\n');
  return all;
}
const bare = (h) => String(h || '').replace(/^sha256:/, '');
const isImage = (p) => /\.(png|jpe?g|gif|svg|webp)$/i.test(p);
async function findingFiles(repo, o) {
  const rec = bare(o.recorded) ? await findBytes(repo, bare(o.recorded)) : null;
  const repFile = o.reproducedPath ? path.resolve(repo, o.reproducedPath) : null;
  return { recorded: rec && rec.file, reproduced: repFile && fs.existsSync(repFile) ? repFile : null };
}
// compareFinding: both versions of one differing output, side by side
async function compareFinding(context, repo, r, step, o) {
  const f = await findingFiles(repo, o);
  const miss = [!f.recorded && 'the recorded bytes are not on this machine', !f.reproduced && "improve's reproduced bytes are not here yet (no reproducedPath)"].filter(Boolean);
  if (miss.length) { vscode.window.showWarningMessage(`kton: cannot compare ${o.path}: ${miss.join('; ')}`); return; }
  const title = `${path.basename(o.path)}: recorded ↔ reproduced (${r.tree})`;
  if (!isImage(o.path)) { // text, tables, NONMEM listings: the diff editor
    // NONMEM's files: what the normaliser compared (its ignored parts gone), or the raw files
    const n = o.normalized;
    if (n && n.recorded && n.reproduced && fs.existsSync(path.resolve(repo, n.recorded)) && fs.existsSync(path.resolve(repo, n.reproduced))) {
      const pick = await vscode.window.showQuickPick([
        { label: 'Normalised', description: "what was compared: the normaliser's ignored parts (dates, times, paths) left out", norm: true },
        { label: 'Raw files', description: 'the files as they are', norm: false }], { title: `kton: compare ${o.path}` });
      if (!pick) return;
      if (pick.norm) {
        await vscode.commands.executeCommand('vscode.diff', vscode.Uri.file(path.resolve(repo, n.recorded)), vscode.Uri.file(path.resolve(repo, n.reproduced)), title + ' — normalised');
        return;
      }
    }
    await vscode.commands.executeCommand('vscode.diff', vscode.Uri.file(f.recorded), vscode.Uri.file(f.reproduced), title);
    return;
  }
  const p = vscode.window.createWebviewPanel('ktonFinding', title, vscode.ViewColumn.Beside,
    { enableScripts: true, localResourceRoots: [vscode.Uri.file(path.dirname(f.recorded)), vscode.Uri.file(path.dirname(f.reproduced))] });
  const w = p.webview, nonce = crypto.randomBytes(16).toString('hex');
  const env = step.environment || {};
  const envLine = (e) => (e ? Object.entries(e).map(([k, v]) => `${k} ${v}`).join(', ') : 'not known');
  const esc = (x) => String(x).replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));
  w.html = `<!doctype html><html><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src ${w.cspSource}; style-src 'unsafe-inline'; script-src 'nonce-${nonce}';">
<style>body{font-family:var(--vscode-font-family);color:var(--vscode-foreground);padding:8px}.row{display:flex;gap:12px}.col{flex:1;min-width:0}
img,canvas{max-width:100%;border:1px solid var(--vscode-panel-border,#8884)}.muted{opacity:.7;font-size:.9em}h3{margin:4px 0}</style></head><body>
<h3>${esc(o.path)}</h3><div class="muted">${esc(step.call || '')} · tree ${esc(r.tree)}</div>
<div class="row"><div class="col"><b>recorded</b><div class="muted">${esc(envLine(env.recorded))}</div><img id="a" src="${w.asWebviewUri(vscode.Uri.file(f.recorded))}"></div>
<div class="col"><b>reproduced in improve</b><div class="muted">${esc(envLine(env.reproduced))}</div><img id="b" src="${w.asWebviewUri(vscode.Uri.file(f.reproduced))}"></div></div>
<p><label><input type="checkbox" id="ov"> pixel difference</label> <span id="stat" class="muted"></span></p><canvas id="d" style="display:none"></canvas>
<script nonce="${nonce}">
const a=document.getElementById('a'), b=document.getElementById('b'), d=document.getElementById('d'), stat=document.getElementById('stat');
function diff(){ if(!a.complete||!b.complete) return;
  const W=Math.max(a.naturalWidth,b.naturalWidth), H=Math.max(a.naturalHeight,b.naturalHeight); d.width=W; d.height=H;
  const c=d.getContext('2d'), t=document.createElement('canvas'); t.width=W; t.height=H; const tc=t.getContext('2d');
  c.drawImage(a,0,0); const A=c.getImageData(0,0,W,H); tc.drawImage(b,0,0); const B=tc.getImageData(0,0,W,H);
  let n=0; for(let i=0;i<A.data.length;i+=4){ const dd=Math.abs(A.data[i]-B.data[i])+Math.abs(A.data[i+1]-B.data[i+1])+Math.abs(A.data[i+2]-B.data[i+2]);
    if(dd>0){ n++; A.data[i]=255;A.data[i+1]=0;A.data[i+2]=0;A.data[i+3]=255; } else { A.data[i+3]=60; } }
  c.putImageData(A,0,0);
  stat.textContent = (a.naturalWidth!==b.naturalWidth||a.naturalHeight!==b.naturalHeight ? 'sizes differ: '+a.naturalWidth+'×'+a.naturalHeight+' vs '+b.naturalWidth+'×'+b.naturalHeight+'; ' : '') + n+' of '+(W*H)+' pixels differ ('+(100*n/(W*H)).toFixed(2)+' %)'; }
a.onload=b.onload=diff; diff();
document.getElementById('ov').onchange=(e)=>{ d.style.display=e.target.checked?'block':'none'; };
</script></body></html>`;
}
// acceptFinding: the person accepts a difference as one of the environment, with a reason; a note about
// the reproduced step (else the original), signed by the cockpit where the repository allows notes
async function acceptFinding(repo, r, step, o) {
  const reason = await vscode.window.showInputBox({ title: `kton: accept the difference in ${o.path}`,
    prompt: 'Why is this difference acceptable? (e.g. R 4.4 in improve vs 4.3 locally: anti-aliasing of the plot)', validateInput: (v) => (v.trim() ? null : 'a reason, please') });
  if (!reason) return null;
  const d = { decision: 'accepted', reason: reason.trim(), path: o.path, call: step.call, at: new Date().toISOString() };
  const subject = (step.step && step.step.foton) || (step.original && step.original.foton);
  if (subject && allowsTemplate(repo, 'note')) {
    const env = process.env;
    const text = `Reproduce ${r.tree}: ${o.path} differs; accepted as an environment difference: ${d.reason}`;
    const said = await new Promise((resolve) => execFile(bin('cockpit'), ['say', JSON.stringify({ template: 'note', subject, fields: { value: text } })], { cwd: repo, env, timeout: 120000 },
      (err, stdout, stderr) => resolve(err ? { error: (String(stderr).trim().split('\n').pop() || err.message) } : { ok: true })));
    if (said.ok) d.note = { subject, text }; else d.noteError = said.error;
  } else d.noteError = subject ? 'the repository does not allow the template note' : 'no foton to say it about';
  writeDecision(repo, r.tree, `${step.i}:${o.path}`, d);
  if (d.noteError) vscode.window.showWarningMessage(`kton: accepted and kept beside the result, but not said: ${d.noteError}`);
  return d;
}

// workflowReproductions: the reproductions kept for this file (its lineage) or for everything, newest first
function workflowReproductions(repo, rel) {
  let names = [];
  try { names = fs.readdirSync(reproDir(repo)).filter((n) => n.endsWith('.json') && !n.endsWith('.decisions.json')); } catch (e) { return []; }
  const out = [];
  for (const n of names) {
    try {
      const r = JSON.parse(fs.readFileSync(path.join(reproDir(repo), n), 'utf8'));
      if (!r || !Array.isArray(r.steps)) continue; // a single-foton report of `reproduce <file>`, not a workflow
      r.tree = r.tree || n.replace(/\.json$/, '');
      r.decisions = readDecisions(repo, r.tree);
      if (storystate.reproductionsFor([r], rel).length) out.push({ r, at: fs.statSync(path.join(reproDir(repo), n)).mtimeMs });
    } catch (e) { /* not ours */ }
  }
  return out.sort((a, b) => b.at - a.at).map((x) => x.r);
}

// ------------------------------------------------------------------ the improve sign-in
// "kton: Sign in to improve" runs `cockpit-improve login --json` (a device code: the person opens the page and
// enters the code); cockpit-improve keeps the sign-in in a store of its own and every later cockpit-improve
// command reads it from there, terminals included (no variable, no token file). The status bar entry shows who
// is signed in, from a cheap `cockpit-improve whoami --json`. All three run in the improve project's root, so
// that --server defaults to its repo.server. The pure parts are in improvesignin.js.
let signin;                 // the status bar entry
let signinRepo = null;      // the improve project it is about
let signinLast = null;      // the last whoami answer
let signinQuiet = false;    // "no cockpit-improve with whoami" was logged
let signingIn = null;       // the running login, one at a time
// improveRepo: the improve project in front (the active file's cockpit repository), else the first workspace folder in improve mode
function improveRepo() {
  const ed = vscode.window.activeTextEditor;
  const here = ed && ed.document.uri.scheme === 'file' ? cockpitRepoOf(ed.document.uri.fsPath) : null;
  if (here && repoMode(here) === 'improve') return here;
  return (vscode.workspace.workspaceFolders || []).map((w) => w.uri.fsPath).find((d) => repoMode(d) === 'improve') || null;
}
// a cockpit with the improve module and improve.login answers whoami; one with the module but without login has no
// sign-in (unsupported); without the module the separate cockpit-improve is asked (an older one has no whoami)
async function whoami(repo) {
  if (si.signinSupported(await verbs.features(bin('cockpit'))) === false) return { state: 'unsupported', error: `${bin('cockpit')} has the improve module but not improve.login` };
  const c = await improveCmd(['whoami', '--json']);
  return new Promise((resolve) => execFile(c.exe, c.args, { cwd: repo || home, timeout: 15000 },
    (err, stdout, stderr) => resolve(si.parseWhoami(stdout, err ? (typeof err.code === 'number' ? err.code : -1) : 0, stderr, err && typeof err.code === 'string' ? err : null))));
}
async function refreshSignin() {
  if (!signin) return;
  const repo = improveRepo();
  signinRepo = repo;
  if (!repo) { signinLast = null; signin.hide(); return; }
  const w = await whoami(repo);
  if (repo !== signinRepo) return; // another project came to the front meanwhile
  signinLast = w;
  const st = si.statusOf(w);
  if (!st.visible) {
    if (w.state === 'error') out.appendLine(`kton: cockpit-improve whoami: ${w.error}`);
    else if (!signinQuiet) {
      signinQuiet = true;
      out.appendLine(`kton: no improve sign-in entry: ${w.state === 'missing' ? 'no cockpit-improve and no cockpit with the improve module' : 'this build cannot sign in to improve (no whoami)'}${w.error ? ': ' + w.error : ''}`);
    }
    signin.hide();
    return;
  }
  signin.text = st.text;
  signin.tooltip = st.tooltip;
  signin.backgroundColor = st.warning ? new vscode.ThemeColor('statusBarItem.warningBackground') : undefined;
  signin.show();
}
async function signinClicked() {
  const w = signinLast;
  if (!w || w.state !== 'signed-in') return improveSignIn();
  const a = await vscode.window.showInformationMessage(`kton: signed in to improve as ${si.who(w)}${w.server ? ' (' + w.server + ')' : ''}.`, 'Sign out', 'Sign in again');
  if (a === 'Sign out') return improveSignOut();
  if (a === 'Sign in again') return improveSignIn();
}
// improveReady: before publish or reproduce in improve: a person known not to be signed in is asked to sign in
// (false); any other answer (signed in, an older cockpit-improve, an error) leaves it to cockpit-improve (true)
async function improveReady(repo, what) {
  const w = await whoami(repo);
  if (w.state !== 'signed-out') return true;
  const a = await vscode.window.showErrorMessage(`kton: not signed in to improve${w.server ? ' (' + w.server + ')' : ''}. Sign in with "kton: Sign in to improve", then ${what} again.`, 'Sign in to improve');
  if (a === 'Sign in to improve') improveSignIn();
  return false;
}
async function improveSignIn() {
  if (signingIn) { vscode.window.showInformationMessage('kton: a sign-in to improve is already waiting for its code to be entered.'); return signingIn; }
  const repo = improveRepo();
  const cwd = repo || currentFolder() || home;
  const lc = await improveCmd(['login', '--json']);
  out.appendLine(`$ (${cwd}) ${lc.label} login --json`);
  signingIn = vscode.window.withProgress({ location: vscode.ProgressLocation.Notification, title: 'kton: signing in to improve', cancellable: true }, (progress, cancel) => new Promise((resolve) => {
    let child, done = null, cancelled = false, stderr = '';
    try {
      child = spawn(lc.exe, lc.args, { cwd, env: { ...process.env, COCKPIT_IMPROVE_NO_BROWSER: '1' } });
    } catch (e) { resolve({ error: e.message }); return; }
    cancel.onCancellationRequested(() => { cancelled = true; child.kill(); });
    const take = si.lines((line) => {
      const l = si.parseLoginLine(line);
      if (!l) { if (line.trim()) out.appendLine(line); return; }
      if (l.kind === 'code') {
        out.appendLine(`improve sign-in: open ${l.verificationUri} and enter the code ${l.userCode}`);
        progress.report({ message: `enter the code ${l.userCode} on the sign-in page` });
        vscode.env.clipboard.writeText(l.userCode).then(() => true, () => false).then((copied) =>
          vscode.window.showInformationMessage(si.codeText(l, copied), 'Open sign-in page').then((a) => {
            if (a === 'Open sign-in page') vscode.env.openExternal(vscode.Uri.parse(l.verificationUri));
          }));
      } else { done = l; out.appendLine(si.signedInText(l)); }
    });
    child.stdout.on('data', (d) => take.push(String(d)));
    child.stderr.on('data', (d) => { stderr += d; out.append(String(d)); });
    child.on('error', (e) => resolve({ error: e.code === 'ENOENT' ? `${lc.exe} is not there (install the cockpit, or set kton.recorder.cockpitPath / kton.recorder.cockpit-improvePath)` : e.message }));
    child.on('close', (code) => { take.end(); resolve({ code, done, cancelled, stderr }); });
  }));
  let r;
  try { r = await signingIn; } finally { signingIn = null; }
  if (r.error) vscode.window.showErrorMessage(`kton: sign-in to improve failed: ${r.error}`);
  else if (r.cancelled) vscode.window.setStatusBarMessage('kton: sign-in to improve cancelled', 5000);
  else if (r.code !== 0 || !r.done) vscode.window.showErrorMessage(`kton: sign-in to improve failed: ${si.lastLine(r.stderr) || lc.label + ' login exited with ' + r.code}`);
  else {
    vscode.window.showInformationMessage(si.signedInText(r.done));
    doctorRepo = null;
    runDoctor(true);
  }
  refreshSignin();
  return r;
}
async function improveSignOut() {
  const repo = improveRepo();
  const cwd = repo || currentFolder() || home;
  const oc = await improveCmd(['logout']);
  out.appendLine(`$ (${cwd}) ${oc.label} logout`);
  const r = await new Promise((resolve) => execFile(oc.exe, oc.args, { cwd, timeout: 30000 },
    (err, stdout, stderr) => resolve({ err, stdout: String(stdout || ''), stderr: String(stderr || '') })));
  out.append(r.stdout + r.stderr);
  if (r.err) vscode.window.showErrorMessage(`kton: sign-out of improve failed: ${si.lastLine(r.stderr) || si.lastLine(r.stdout) || r.err.message}`);
  else vscode.window.showInformationMessage(`kton: ${si.lastLine(r.stdout) || 'signed out of improve'}`);
  doctorRepo = null;
  runDoctor(true);
  refreshSignin();
}

function activate(context) {
  extContext = context;
  out = vscode.window.createOutputChannel('kton');
  status = vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Left, 100);
  status.command = 'kton.recordingMenu';
  showStatus(); status.show();
  readWatched();
  const sync = setInterval(showStatus, 3000); // another window may have switched it
  const syncW = setInterval(readWatched, 30000);
  context.subscriptions.push({ dispose: () => clearInterval(syncW) }, vscode.window.onDidChangeActiveTextEditor(showStatus));
  context.subscriptions.push(out, status, { dispose: () => clearInterval(sync) });
  // older versions handed terminals an improve token file; cockpit-improve reads its own sign-in now
  context.environmentVariableCollection.delete('IMPROVE_ACCESS_TOKEN_FILE');
  doctor = vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Left, 99);
  doctor.command = 'kton.doctor';
  const cfgWatch = vscode.workspace.createFileSystemWatcher('**/.kton/{cockpit.config.json,keys/**/*.pub,templates/*,local/identity.json}');
  signin = vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Left, 98);
  signin.command = 'kton.improveSignInStatus';
  const signinEvery = setInterval(refreshSignin, 5 * 60 * 1000);
  // another cockpit or cockpit-improve: ask its features again (improve module or not) and look again
  context.subscriptions.push(vscode.workspace.onDidChangeConfiguration((e) => {
    if (!e.affectsConfiguration('kton.recorder.cockpitPath') && !e.affectsConfiguration('kton.recorder.cockpit-improvePath')) return;
    verbs.forget(); takesParent = null; signinQuiet = false;
    refreshSignin();
  }));
  const again = () => { runDoctor(true); refreshSignin(); };
  context.subscriptions.push(signin, { dispose: () => clearInterval(signinEvery) },
    vscode.commands.registerCommand('kton.improveSignIn', improveSignIn),
    vscode.commands.registerCommand('kton.improveSignOut', improveSignOut),
    vscode.commands.registerCommand('kton.improveSignInStatus', signinClicked),
    vscode.window.onDidChangeActiveTextEditor(() => { if (improveRepo() !== signinRepo) refreshSignin(); }));
  context.subscriptions.push(doctor, cfgWatch, cfgWatch.onDidChange(again), cfgWatch.onDidCreate(again), cfgWatch.onDidDelete(again),
    vscode.window.onDidChangeActiveTextEditor(() => runDoctor(false)),
    vscode.workspace.onDidChangeWorkspaceFolders(again),
    vscode.commands.registerCommand('kton.doctor', showDoctor),
    vscode.commands.registerCommand('kton.connectClaude', connectClaude));
  moveOldNotes(context);
  ensureService().then(() => listenUI(context));
  runDoctor(true);
  refreshSignin();
  context.subscriptions.push(
    vscode.commands.registerCommand('kton.toggleRecording', toggleRecording),
    vscode.commands.registerCommand('kton.recordingMenu', recordingMenu),
    vscode.commands.registerCommand('kton.recordFolder', (uri) => readWatched().then(() => setFolder(uri && uri.fsPath ? uri.fsPath : currentFolder(), true))),
    vscode.commands.registerCommand('kton.stopRecordingFolder', (uri) => readWatched().then(() => setFolder(uri && uri.fsPath ? uri.fsPath : currentFolder(), false))),
    vscode.commands.registerCommand('kton.openObservations', openObservations),
    vscode.commands.registerCommand('kton.baseOn', (x) => baseOnFile(x && x.file ? vscode.Uri.file(x.file.path) : x)),
    vscode.commands.registerCommand('kton.reproduceFile', async (uri) => {
      const r = await recordedFile(uri);
      if (r) reproduce(r.project, r.file.path, r.file.sha256);
    }),
    vscode.commands.registerCommand('kton.newRun', (uri) => newRun(uri)),
    vscode.commands.registerCommand('kton.storyFile', (uri) => storyOfFile(context, uri)));
  const tree = new Tree();
  const view = vscode.window.createTreeView('kton.files', { treeDataProvider: tree, showCollapseAll: true });
  context.subscriptions.push(view, view.onDidChangeVisibility((e) => { if (e.visible) tree.refresh(); }),
    vscode.commands.registerCommand('kton.refresh', () => tree.refresh()),
    vscode.commands.registerCommand('kton.keepSession', (e) => e && e.session && keepSession(e.session.id, true).then(() => tree.refresh(), (x) => vscode.window.showErrorMessage(`kton: ${x.message}`))),
    vscode.commands.registerCommand('kton.unkeepSession', (e) => e && e.session && keepSession(e.session.id, false).then(() => tree.refresh(), (x) => vscode.window.showErrorMessage(`kton: ${x.message}`))),
    vscode.commands.registerCommand('kton.deleteSession', async (e) => {
      if (!e || !e.session) return;
      const a = await vscode.window.showWarningMessage(`Delete the recorded session of ${new Date(e.session.last_ns / 1e6).toLocaleString()} (${e.session.tasks} steps) in ${path.basename(e.project)}? Its log and observations are deleted; what was published stays in kton.`, { modal: true }, 'Delete');
      if (a !== 'Delete') return;
      try { await sendJSON('DELETE', viewerUrl() + 'api/sessions/' + encodeURIComponent(e.session.id), {}); tree.refresh(); }
      catch (x) { vscode.window.showErrorMessage(`kton: ${x.message}`); }
    }),
    vscode.commands.registerCommand('kton.openInBrowser', openInBrowser),
    vscode.commands.registerCommand('kton.story', (e) => e && e.file && openStory(context, e.project, e.file)),
    vscode.commands.registerCommand('kton.reproduceItem', (e) => e && e.file && reproduce(e.project, e.file.path, e.file.sha256)),
    vscode.commands.registerCommand('kton.openFile', (e) => e && e.file && vscode.commands.executeCommand('vscode.open', vscode.Uri.file(e.file.path))));
  ensureService();

  let positron;
  try { positron = require('positron'); } catch (e) { return; } // plain VS Code: no origins
  if (!positron.runtime || !positron.runtime.onDidExecuteCode) return;
  const file = path.join(traceDir(), 'positron-exec.jsonl');
  fs.mkdirSync(traceDir(), { recursive: true });
  context.subscriptions.push(positron.runtime.onDidExecuteCode((e) => {
    if (!recording()) return;
    try { fs.appendFileSync(file, JSON.stringify(origin(e)) + '\n'); } catch (err) { /* never disturb the session */ }
  }));
}

function deactivate() {}
module.exports = { activate, deactivate, _test: { planFor, improveSignIn, improveSignOut, refreshSignin, improveReady, listenUI, findBytes, copyIntoProject, ktonIntent, parseDoctor, parseDoctorJSON, cockpitRepoOf, reproduce, inCopy, publishedSteps, recorderState, cliStory, openStory, storyOfFile, publishText, publishPlan, storyPublish, publish, Tree, uiDo, storyInfo, setActiveStory: (id) => { activeStory = id; }, reproduceWorkflow, workflowReproductions, jsonLines, rerunStep, acceptFinding, findingFiles, readDecisions, setOut: (o) => { out = o; } } };
