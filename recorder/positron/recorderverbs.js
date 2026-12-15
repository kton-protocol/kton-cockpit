// The recorder's verbs in the cockpit (`cockpit recorder …`, recorder/recordermod), and whether the cockpit
// this extension calls has them. A cockpit built with the recorder module lists its feature words in
// `version --json` (recorder.reproduce, recorder.record); one without them (the stock cockpit, or an older
// one) keeps the extension's own ways: reprolocal.js for a local reproduction, the recorded-folder list alone
// for recording. Asked once per cockpit path (MH 15.12., ui-design: keep this extension, on the recorder verbs,
// the old setup still working).
'use strict';
const { execFile } = require('child_process');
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
      : state === 'differs' ? `differs: ${(s.differs || []).join(', ')}`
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

module.exports = { features, has, recordOn, reproduce, asResult, madeBy, baseOn };
