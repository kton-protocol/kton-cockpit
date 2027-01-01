// node recorder/positron/runsteps.test.js
// stopOnFailure (publishImprove): the first step that fails ends the run and no later step is started; without
// it (git mode, as the typed lines did) the later steps still run. From kton-review #894 F1.
'use strict';
const { test } = require('node:test');
const assert = require('assert');
const runsteps = require('./runsteps');

// a stand-in execFile: each call exits with the next of codes, nothing is started
const fakeExec = (codes, calls) => (exe, args, opts, cb) => {
  calls.push([exe, ...args]);
  const code = codes[calls.length - 1];
  setImmediate(() => cb(code ? Object.assign(new Error('exit ' + code), { code }) : null, ''));
  return { stdout: null, stderr: null, stdin: null };
};
const steps = [
  { kind: 'publish', exe: 'cockpit', args: ['publish', '{}'] },
  { kind: 'say', exe: 'cockpit', args: ['say', '--batch', '-'], stdin: 'x' },
];

// git: a part of a story was signed, and the terminal said done (found in real use)
const pub = (i) => ({ kind: 'publish', exe: 'cockpit', args: ['publish', String(i)] });
const say = { kind: 'say', exe: 'cockpit', args: ['say'] };
const runOf = async (list, codes, stopOnFailure) => {
  const calls = [];
  let said = '';
  const r = await runsteps.run(list, { cwd: '.', env: {}, say: (t) => { said += t; }, stopOnFailure, execFile: fakeExec(codes, calls) });
  return { r, said, calls: calls.length };
};

test('a step that is not published ends the run, and what was checked in is said', { timeout: 10000 }, async () => {
  const x = await runOf([pub(1), say, pub(2), say, pub(3)], [0, 0, 2], 'publish');
  assert.strictEqual(x.calls, 3, 'the steps after the failed one are not signed');
  assert.deepStrictEqual({ ok: x.r.ok, code: x.r.code, at: x.r.at }, { ok: false, code: 2, at: 3 });
  assert.match(x.said, /kton: stopped, that line exited with 2; 1 of 3 steps checked in\n$/);
});

test('words that fail do not end it, but it is not done', { timeout: 10000 }, async () => {
  const x = await runOf([pub(1), say, pub(2)], [0, 1, 0], 'publish');
  assert.strictEqual(x.calls, 3);
  assert.strictEqual(x.r.ok, false);
  assert.match(x.said, /kton: not complete, see the lines that failed above; 2 of 2 steps checked in\n$/);
  assert.doesNotMatch(x.said, /kton: done/);
});

test('all went well: done', { timeout: 10000 }, async () => {
  const x = await runOf([pub(1), say], [0, 0], 'publish');
  assert.ok(x.r.ok);
  assert.match(x.said, /kton: done\n$/);
});

test('stopOnFailure: a failing first step stops the run', { timeout: 10000 }, async () => {
  const calls = [];
  let said = '';
  const r = await runsteps.run(steps, { cwd: '.', env: {}, say: (t) => { said += t; }, stopOnFailure: true, execFile: fakeExec([1, 0], calls) });
  assert.strictEqual(calls.length, 1, 'the second step was started: ' + JSON.stringify(calls));
  assert.deepStrictEqual({ ok: r.ok, code: r.code, at: r.at }, { ok: false, code: 1, at: 1 });
  assert.match(said, /stopped, that line exited with 1/);
  assert.doesNotMatch(said, /kton: done/);
});

test('without stopOnFailure the later steps still run', { timeout: 10000 }, async () => {
  const calls = [];
  let said = '';
  const r = await runsteps.run(steps, { cwd: '.', env: {}, say: (t) => { said += t; }, execFile: fakeExec([1, 0], calls) });
  assert.deepStrictEqual(calls, [['cockpit', 'publish', '{}'], ['cockpit', 'say', '--batch', '-']]);
  assert.deepStrictEqual({ ok: r.ok, code: r.code, at: r.at }, { ok: false, code: 1, at: 1 });
  assert.match(said, /kton: that line exited with 1/);
});
