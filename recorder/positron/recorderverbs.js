// The recorder's verbs in the cockpit (`cockpit recorder …`, recorder/recordermod), and whether the cockpit
// this extension calls has them. A cockpit built with the recorder module lists its feature words in
// `version --json` (recorder.reproduce, recorder.record); one without them (the stock cockpit, or an older
// one) keeps the extension's own ways: reprolocal.js for a local reproduction, the recorded-folder list alone
// for recording. Asked once per cockpit path (MH 15.12., ui-design: keep this extension, on the recorder verbs,
// the old setup still working).
'use strict';
const { execFile, spawn } = require('child_process');
const path = require('path');

const asked = new Map();

// features: the feature words `version --json` lists; [] when it cannot be read (an old cockpit is "no").
function features(cockpit) {
  if (!asked.has(cockpit)) {
    asked.set(cockpit, new Promise((resolve) => execFile(cockpit, ['version', '--json'], { timeout: 15000 }, (err, stdout) => {
      if (err) { asked.delete(cockpit); return resolve([]); } // a failure (a cold start's timeout) is asked again next time
      try {
        const v = JSON.parse(String(stdout));
        resolve(Array.isArray(v.features) ? v.features.filter((f) => typeof f === 'string') : []);
      } catch (e) { asked.delete(cockpit); resolve([]); }
    })));
  }
  return asked.get(cockpit);
}

const has = async (cockpit, word) => (await features(cockpit)).includes(word);
// forget: ask again on the next call (the cockpit path setting changed, or a new cockpit was installed)
const forget = () => asked.clear();

// run: the cockpit's JSON answer, or its refusal ({error}) — the last line of what it said, never a throw.
function run(cockpit, args, o) {
  return new Promise((resolve) => execFile(cockpit, args, { cwd: o.cwd, env: o.env, timeout: o.timeout || 0, maxBuffer: 64 << 20 }, (err, stdout, stderr) => {
    let a = null;
    try { a = JSON.parse(String(stdout)); } catch (e) { /* not an answer */ }
    if (!err && a) return resolve(a);
    const said = String(stderr || '').trim().split('\n').pop() || (err && err.message) || 'no answer';
    resolve({ error: a && a.reason ? a.reason : said, refusal: a });
  }));
}

// recordOn: `cockpit recorder record on --json` in repo: {admitted, already, says} or {error}.
const recordOn = (cockpit, repo, env) => run(cockpit, ['recorder', 'record', 'on', '--json'], { cwd: repo, env, timeout: 30000 });

// reproduce: `cockpit recorder reproduce <foton> --into <into> --json`, as the story's reproduction result.
async function reproduce(cockpit, o) {
  const startedAt = new Date().toISOString().replace(/\.\d+Z$/, 'Z');
  const a = await run(cockpit, ['recorder', 'reproduce', o.foton, '--into', o.into, '--json'], { cwd: o.repo, env: o.env });
  if (a.error) return { error: a.error };
  return asResult(a, { name: o.name, target: o.target, startedAt, finishedAt: new Date().toISOString().replace(/\.\d+Z$/, 'Z') });
}

// reproduceUnpublished: `cockpit recorder reproduce --unpublished` for one version (sha) of a file (target) a
// recording of project never published: each recorded call again in a container of its own, the plan from the
// ktonwatch at watch, the inputs from the recorder's CAS (ADR-033 section 10; what kton-repro did). What it says
// goes to onText as it comes; the answer is its exit code, the folder it ran in, its verdict line, and noImage
// when it ran nothing because no image was named for a call (kton names none of its own: -image-r/-image-nonmem
// or KTON_REPRO_IMAGE_R/KTON_REPRO_IMAGE_NONMEM).
function reproduceUnpublished(cockpit, o, onText) {
  const args = ['recorder', 'reproduce', '--unpublished', '-watch', o.watch, '-project', o.project, '-path', o.target, '-sha', o.sha];
  return new Promise((resolve) => {
    let said = '';
    const p = spawn(cockpit, args, { env: o.env });
    const take = (d) => { const t = d.toString(); if (onText) onText(t); said += t; };
    p.stdout.on('data', take); p.stderr.on('data', take);
    p.on('error', (e) => take(`cockpit: ${e.message}\n`));
    p.on('close', (code) => resolve({ code, ...unpublishedSaid(said.split('\n')) }));
  });
}

// unpublishedSaid: the folder (`recorder reproduce: <file> (sha256 …) in <dir>`) and the verdict (the last `= ` line,
// else the last line said) of what reproduce --unpublished printed, and whether that verdict is "no image named".
function unpublishedSaid(lines) {
  const dir = (lines.find((l) => l.startsWith('recorder reproduce: ') && l.includes(' in ')) || '').split(' in ').pop().trim();
  const verdict = (lines.filter((l) => l.startsWith('= ')).pop() || lines.filter((l) => l.trim()).pop() || '').replace(/^= /, '');
  return { dir, verdict, noImage: /: not produced, no image named/.test(verdict) };
}

// asResult turns the recorder's answer ({foton, into, answer, steps:[{id, cmd, result, differs, tool, reason}]})
// into the result the story shows for a reproduction (reprolocal.js's shape): same → reproduces, differs →
// differs (the files named), could-not-run and skipped → failed with the reason.
function asResult(a, o) {
  const steps = (a.steps || []).map((s, k) => {
    const state = s.result === 'same' ? 'reproduces' : s.result === 'differs' ? 'differs' : 'failed';
    // recorded and reproducedPath: what the story's Compare opens side by side (as reprolocal.js gives them)
    const outputs = (s.differs || []).map((p) => ({ path: p, same: false, reproduced: true, recorded: (s.recorded || {})[p] || '',
      reproducedPath: a.into ? path.join(a.into, p) : undefined }));
    const normalized = s.normalized || [];
    const detail = state === 'reproduces' ? (normalized.length ? `the same after ${s.normalizer}: ${normalized.join(', ')}` : 'the same bytes')
      : state === 'differs' ? `differs: ${(s.differs || []).join(', ')}${s.reason ? ' · ' + s.reason : ''}`
        : s.result === 'skipped' ? `skipped: ${s.reason || 'a step it rests on did not reproduce'}`
          : `the step did not run: ${s.tool ? s.tool + ' is not here' : s.reason || 'no reason given'}`;
    return {
      i: k + 1, call: s.cmd, state, outputs, original: { name: 'published', foton: s.id }, detail,
      environment: { recorded: { where: 'as published' }, reproduced: { where: 'local, an empty folder (cockpit recorder reproduce)' } },
    };
  });
  const count = (st) => steps.filter((x) => x.state === st).length;
  return {
    tree: o.name, target: o.target, local: true, via: 'cockpit recorder reproduce', foton: a.foton, answer: a.answer,
    startedAt: o.startedAt, finishedAt: o.finishedAt, folder: a.into, steps,
    summary: { n: steps.length, reproduces: count('reproduces'), differs: count('differs'), failed: count('failed') },
  };
}

// ------------------------------------------------------------------ publish lines, one commit per step
// (MH 15.12.: a step's foton and every claim about it in one commit, the words in the message; kton-cockpit #671)
const unsq = (s) => (/^'[\s\S]*'$/.test(s) ? s.slice(1, -1).replace(/'\\''/g, "'") : s);

// groupLines reads the publish text the story editor writes (cockpit publish '<json>', then cockpit claim
// <template> '<json>' about the foton that publish makes, cockpit say '<json>' about a foton already in kton,
// cockpit model-claims, comments) into items: a publish with its claims, the says in a row as one batch, the
// rest as they are. inPublish (the cockpit has publish.claims) puts a publish's claims into its request.
function groupLines(text, inPublish, withHeading) {
  const out = [];
  let cur = null;
  for (const line of String(text).split('\n')) {
    if (line.startsWith('cockpit publish ')) {
      cur = { kind: 'publish', req: JSON.parse(unsq(line.slice('cockpit publish '.length))), claims: [] };
      out.push(cur);
    } else if (line.startsWith('cockpit claim ') && cur) {
      const [, template, t] = line.match(/^cockpit claim (\S+) (.*)$/s);
      const v = JSON.parse(unsq(t));
      cur.claims.push({ template, fields: v && typeof v === 'object' ? v : { value: v } });
    } else if (line.startsWith('cockpit say ')) {
      const req = JSON.parse(unsq(line.slice('cockpit say '.length)));
      const last = out[out.length - 1];
      if (last && last.kind === 'says') last.reqs.push(req);
      else out.push({ kind: 'says', reqs: [req] });
      cur = null;
    } else if (line === 'cockpit model-claims') out.push({ kind: 'model-claims' });
    else if (line.trim()) out.push({ kind: 'comment', line });
  }
  // the commit subject (MH 15.12.: files: / kton: and the step's description, else its command): only a cockpit
  // that says publish.heading gets the field (it refuses unknown fields); without it the cockpit heads the
  // commits with the first claim, which is describes where there is one
  if (inPublish) for (const x of out) if (x.kind === 'publish') {
    const d = x.claims.find((c) => c.template === 'describes');
    const words = d && typeof d.fields.value === 'string' ? d.fields.value.trim() : '';
    if (withHeading && (words || x.req.cmd)) x.req.heading = words || x.req.cmd;
    if (x.claims.length) { x.req.claims = x.claims; x.claims = []; }
  }
  return out;
}

// sayLines: a say batch's stdin, one request per line
const sayLines = (reqs) => reqs.map((r) => JSON.stringify(r)).join('\n') + '\n';

// commands turns the items into calls of cockpit (its path) for runsteps.js: argv, no shell. A publish's claims
// that are not in its request are one say batch about the foton it made (on stdin), none when it made none.
function commands(items, cockpit) {
  const steps = [];
  for (const x of items) {
    if (x.kind === 'publish') {
      steps.push({ kind: 'publish', exe: cockpit, args: ['publish', JSON.stringify(x.req)] });
      const claims = x.claims;
      if (claims.length) steps.push({ kind: 'claim', what: 'say --batch', about: true, none: 'skip', exe: cockpit, args: () => ['say', '--batch', '-'],
        stdin: (foton) => sayLines(claims.map((c) => ({ template: c.template, subject: foton, fields: c.fields }))) });
    } else if (x.kind === 'says') steps.push({ kind: 'say', exe: cockpit, args: ['say', '--batch', '-'], stdin: sayLines(x.reqs) });
    else if (x.kind === 'comment') steps.push({ kind: 'comment', text: x.line });
    else steps.push({ kind: x.kind });
  }
  return steps;
}

// madeBy: the published step that made rel, as `cockpit recorder story <rel> --json` says ({id, cmd}), also for a
// file a check-out brought (no recording of it here); null when none did.
async function madeBy(cockpit, repo, rel, env) {
  const a = await run(cockpit, ['recorder', 'story', rel, '--json'], { cwd: repo, env, timeout: 120000 });
  const m = !a.error && (a.steps || []).find((s) => s.role === 'made');
  return m ? { id: m.id, cmd: m.cmd || '' } : null;
}

// baseOn: `cockpit recorder base-on <foton> [--take P]… [--keep P]…` in repo (MH 15.12.): {said} when it is done,
// or {error, clashes} when files here differ from what the step read (the paths, to decide per step).
function baseOn(cockpit, repo, foton, o) {
  const args = ['recorder', 'base-on', foton];
  for (const p of o.take || []) args.push('--take', p);
  for (const p of o.keep || []) args.push('--keep', p);
  return new Promise((resolve) => execFile(cockpit, args, { cwd: repo, env: o.env, timeout: 600000, maxBuffer: 16 << 20 }, (err, stdout, stderr) => {
    const said = (String(stdout) + String(stderr)).trim();
    if (!err) return resolve({ said: said.split('\n').pop() });
    const clashes = [...said.matchAll(/^\s*--take (.+?)   bring the step's version$/gm)].map((m) => m[1]); // a path may hold spaces (kton-review F2 #694)
    resolve({ error: clashes.length ? said.split('\n')[0] : said.split('\n').pop() || err.message, clashes });
  }));
}

// checkIn: `cockpit recorder check-in <rel> --json` in repo, writing nothing: {new, checkedIn, …} or {error}.
const checkIn = (cockpit, repo, rel, env) => run(cockpit, ['recorder', 'check-in', rel, '--json'], { cwd: repo, env, timeout: 120000 });
// story: `cockpit recorder story <rel> --json` in repo: {path, hash, steps} or {error}.
const story = (cockpit, repo, rel, env) => run(cockpit, ['recorder', 'story', rel, '--json'], { cwd: repo, env, timeout: 120000 });

module.exports = { features, has, forget, recordOn, reproduce, reproduceUnpublished, unpublishedSaid, asResult, groupLines, commands, madeBy, baseOn, checkIn, story };
