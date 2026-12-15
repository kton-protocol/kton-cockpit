// node recorder/positron/recorderverbs.test.js
'use strict';
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const v = require('./recorderverbs');

const r = v.asResult({
  foton: 'sha256:aa', into: '/tmp/x', answer: '1 of 4 steps reproduced',
  steps: [
    { id: 'sha256:01', cmd: 'sh R/derive.sh', result: 'same' },
    { id: 'sha256:02', cmd: 'nmfe75 run1.mod run1.lst', result: 'could-not-run', tool: 'nmfe75' },
    { id: 'sha256:03', cmd: 'sh R/fit.sh', result: 'differs', differs: ['out/fit.csv'], recorded: { 'out/fit.csv': 'sha256:ff' } },
    { id: 'sha256:04', cmd: 'sh R/plot.sh', result: 'skipped', reason: 'rests on a step that differs' },
  ],
}, { name: 'reproduce-1', target: 'out/plot.png', startedAt: 's', finishedAt: 'f' });
assert.deepStrictEqual(r.steps.map((s) => s.state), ['reproduces', 'failed', 'differs', 'failed']);
assert.deepStrictEqual(r.summary, { n: 4, reproduces: 1, differs: 1, failed: 2 });
assert.deepStrictEqual(r.steps[2].outputs, [{ path: 'out/fit.csv', same: false, reproduced: true, recorded: 'sha256:ff', reproducedPath: path.join('/tmp/x', 'out/fit.csv') }],
  'the files that differ, with what Compare opens: the recorded hash and the rerun file');
assert.match(r.steps[1].detail, /nmfe75 is not here/);
assert.match(r.steps[3].detail, /^skipped: rests on/);
assert.strictEqual(r.steps[0].original.foton, 'sha256:01');
assert.strictEqual(r.folder, '/tmp/x');
assert.strictEqual(r.steps[0].detail, 'the same bytes');
// a NONMEM step the same only after the project's normaliser says so, not "the same bytes"
const rn = v.asResult({ foton: 'sha256:aa', into: '/tmp/x', steps: [{ id: 'sha256:05', cmd: 'nmfe75 run5.ctl run5.lst', result: 'same',
  normalized: ['model/run5.lst'], normalizer: 'tools/nonmem/normalize-nonmem.sh' }] }, { name: 'n', target: 't', startedAt: 's', finishedAt: 'f' });
assert.strictEqual(rn.steps[0].state, 'reproduces');
assert.strictEqual(rn.steps[0].detail, 'the same after tools/nonmem/normalize-nonmem.sh: model/run5.lst');

// the feature check: a cockpit whose version --json lists the words has them; one that fails or lists none has not
const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'recorderverbs-'));
const fake = (name, body) => { const p = path.join(dir, name); fs.writeFileSync(p, '#!/bin/sh\n' + body + '\n', { mode: 0o755 }); return p; };
const withRecorder = fake('with', `echo '{"cockpit":"v0.5.32","features":["say.batch","recorder.reproduce","recorder.record"]}'`);
const stock = fake('stock', `echo '{"cockpit":"v0.5.31","features":["say.batch"]}'`);
const old = fake('old', 'echo "flag provided but not defined: -json" >&2; exit 2');
(async () => {
  assert.strictEqual(await v.has(withRecorder, 'recorder.reproduce'), true);
  assert.strictEqual(await v.has(stock, 'recorder.reproduce'), false, 'the stock cockpit: the old way');
  assert.strictEqual(await v.has(old, 'recorder.record'), false, 'an old cockpit: the old way');
  // a refusal comes back as {error}, never a throw
  const refusing = fake('refusing', `echo '{"code":"recorder.reproduce.sign","reason":"nothing was run"}'; exit 2`);
  const a = await v.recordOn(refusing, dir, process.env);
  assert.strictEqual(a.error, 'nothing was run');
  fs.rmSync(dir, { recursive: true, force: true });
  console.log('recorderverbs: ok');
})().catch((e) => { console.error(e); process.exit(1); });
