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
