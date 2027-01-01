// node recorder/positron/storystate.test.js
// The editor's story says what `cockpit recorder story` says in the terminal (beta run 16.12., run 4): a step
// checked in with `cockpit recorder check-in` shows as in kton with its words, not as "1 new step" again, and the
// story of a file ktonwatch has no recording of (a run `cockpit improve nmfe75` published) opens from kton.
'use strict';
const assert = require('assert');
const fs = require('fs');
const http = require('http');
const os = require('os');
const path = require('path');
const ss = require('./storystate');
const crypto = require('crypto');
const sha = (t) => 'sha256:' + crypto.createHash('sha256').update(t).digest('hex');

const ID = 'sha256:b4ac0384ce391989e6e18798678d9cfef79ade4659aedc02864b98ddd03599ba';
const RUN = 'sha256:76448b5becb3ff32d0aed49a6877cee2f1528dde92155df815612b4ad023b539';
const DESC = 'Checks the delivery and builds the NONMEM dataset nm_data.csv';
const WHY = "Pre-dose concentrations are kept and flagged, as the data order asks; it's <documented>";

// ---- storystate.js on its own
{
  const steps = [{ session: 's1', task: 't1', writes: ['work/nm_data.csv'] }, { session: 's2', task: 't1', writes: ['work/other.csv'] }, { hand: true, writes: ['work/nm_data.csv'] }];
  const ci = { checkedIn: [{ id: ID, command: 'Rscript qc.R', path: 'work/nm_data.csv' }], new: [] };
  const made = { [ID]: { id: ID, cmd: 'Rscript qc.R', description: [DESC], rationale: [WHY] } };
  // ktonwatch's paths are relative to its project; the CLI's to the repository: here the same folder
  const r = ss.fromCheckIn(steps, '/p', '/p', ci, made);
  assert.deepStrictEqual(r.done, { 's1/t1': true }, 'the checked-in step, not the other, not the hand line');
  assert.strictEqual(r.plan['s1/t1'].action, 'exists');
  assert.deepStrictEqual(r.plan['s1/t1'].description, { value: DESC });
  assert.deepStrictEqual(r.plan['s1/t1'].rationale, { value: WHY });
  // a project folder below the repository: work/ is part of the repository's path
  const below = ss.fromCheckIn([{ session: 's1', task: 't1', writes: ['nm_data.csv'] }], '/p/work', '/p', ci, made);
  assert.deepStrictEqual(below.done, { 's1/t1': true });
  assert.deepStrictEqual(ss.fromCheckIn(steps, '/p', '/p', { checkedIn: [] }, {}), { done: {}, plan: {} });
  // a step the story took from kton's record (nobody recorded it here, or the story starts behind it) is in kton,
  // also when check-in's list does not reach up to it
  const held = ss.fromCheckIn([{ session: 'kton', task: ID, writes: ['a.csv'], published: { foton: ID, cmd: 'Rscript qc.R' } }, steps[1]], '/p', '/p', { checkedIn: [] }, {});
  assert.deepStrictEqual(held, { done: { ['kton/' + ID]: true }, plan: { ['kton/' + ID]: { action: 'exists', text: `checked in as ${short(ID)} (Rscript qc.R)`, foton: ID } } });
  // a reproduction stands under the files it is about: one step run again (no target), a lineage, everything
  const made1 = { tree: 'one', steps: [{ outputs: [{ path: 'compare.csv' }] }] };
  const line = { tree: 'line', target: 'fit.csv', steps: [{ outputs: [{ path: 'compare.csv' }] }] };
  const every = { tree: 'every', target: 'all', steps: [] };
  const trees = (rel) => ss.reproductionsFor([made1, line, every], rel).map((r) => r.tree).join();
  assert.strictEqual(trees('compare.csv'), 'one,every');
  assert.strictEqual(trees('fit.csv'), 'line,every');
  assert.strictEqual(trees('summary.csv'), 'every');
  // merged with improve's preview: a step improve's preview calls new is in kton when the CLI says it is checked in
  const merged = ss.mergePlan({ 's1/t1': { action: 'root', text: 'new root step' }, 's2/t1': { action: 'child', text: 'x' } }, r);
  assert.strictEqual(merged['s1/t1'].action, 'exists');
  assert.strictEqual(merged['s2/t1'].action, 'child');
  assert.deepStrictEqual(ss.mergePlan({ error: 'no preview' }, r), r.plan, 'no preview: the CLI alone');
  const p = { a: { action: 'exists', text: 'improve ST-1' } };
  assert.strictEqual(ss.mergePlan(p, { plan: { a: { action: 'exists', text: 'cli' } } }).a.text, 'improve ST-1', "improve's own entry stays");
  assert.strictEqual(ss.mergePlan(null, { plan: {} }), null);
  // the bytes, not the name: qc.R ran twice, run 1 wrote v1, run 2 wrote v2 (the file now), only v2 is checked
  // in: only run 2 is checked in, with its own record (kton-review F1 on #788)
  const tdir = fs.mkdtempSync(path.join(os.tmpdir(), 'kton-storystate-bytes-'));
  fs.writeFileSync(path.join(tdir, 'nm_data.csv'), 'v2\n');
  const twice = [{ session: 's', task: 'qc-run1', writes: ['nm_data.csv'], hashes: [sha('v1\n')] },
    { session: 's', task: 'qc-run2', writes: ['nm_data.csv'], hashes: [sha('v2\n')] }];
  const v2 = ss.fromCheckIn(twice, tdir, tdir, { checkedIn: [{ id: RUN, command: 'Rscript qc.R', path: 'nm_data.csv' }] }, { [RUN]: { id: RUN, cmd: 'Rscript qc.R', description: ['v2'] } });
  assert.deepStrictEqual(v2.done, { 's/qc-run2': true }, 'only the run that wrote the bytes checked in');
  assert.deepStrictEqual(Object.keys(v2.plan), ['s/qc-run2']);
  fs.rmSync(tdir, { recursive: true, force: true });
  // the roles of the CLI story: made, upstream (it made an input further up the chain), read
  const roles = ss.cliStoryHtml({ path: 'gof.txt', hash: RUN, steps: [{ id: 'sha256:aa', role: 'made', cmd: 'Rscript gof.R' },
    { id: 'sha256:bb', role: 'upstream', cmd: 'Rscript qc.R' }, { id: 'sha256:cc', role: 'read', cmd: 'quarto render' }] }, 'x');
  assert.ok(roles.includes('made by <code>Rscript gof.R') && roles.includes('upstream: made an input, by <code>Rscript qc.R') &&
    roles.includes('read by <code>quarto render') && !roles.includes('read by <code>Rscript qc.R'), roles);
  const html = ss.cliStoryHtml({ path: 'run1.lst', hash: RUN, steps: [{ id: RUN, role: 'made', cmd: 'nmfe75 run1.mod run1.lst', description: ['<b>run1</b>'], rationale: [WHY], inputs: [{ path: 'nm_data.csv', hash: 'h', hereHash: 'h', used: ID }] }] }, 'no recording');
  const whose = (owner) => ss.cliStoryHtml({ path: 'a', hash: RUN, steps: [{ id: RUN, role: 'made', cmd: 'x', owner }] }, 'x').includes('Step of</span> user-a');
  assert.ok(whose({ id: '7', name: 'user-a', mine: false }) && whose({ id: 'user-a', mine: false }) && !whose({ name: 'user-a', mine: true }) && !whose(undefined), 'whose step it is, when it is a colleague\'s');
  assert.ok(html.includes('&lt;b&gt;run1&lt;/b&gt;') && !html.includes('<b>run1'), 'escaped');
  assert.ok(html.includes('it&#39;s &lt;documented&gt;') && html.includes('nm_data.csv') && html.includes('(same here)'), html);
}

// ---- in the extension: the story view of a step checked in on the CLI, and of a file without a recording
const { config, panels, shown } = require('./testvscode').install();
const ext = require('./extension')._test;
ext.setOut({ appendLine: () => {}, append: () => {}, show: () => {} });

const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'kton-storystate-'));
const repo = path.join(dir, 'pk-study');
fs.mkdirSync(path.join(repo, '.kton'), { recursive: true });
fs.writeFileSync(path.join(repo, '.kton', 'cockpit.config.json'), JSON.stringify({ repo: { mode: 'improve' }, claims: { allowedTemplates: ['describes', 'rationale'] } }));
for (const f of ['nm_data.csv', 'run1.lst']) fs.writeFileSync(path.join(repo, f), f + '\n');

// the cockpit the extension runs: improve's preview calls the data step a new root step (it does not know the
// CLI's check-in); check-in and story say what kton holds
const cockpit = path.join(dir, 'cockpit');
const storyJSON = (file, id, cmd, d, r) => JSON.stringify({ path: file, hash: 'sha256:x', steps: [{ id, role: 'made', cmd, description: [d], rationale: r ? [r] : [], inputs: [] }] });
const asked = path.join(dir, 'asked');
const chain = { file: 'fit.csv', new: [], checkedIn: [{ id: RUN, path: 'run1.lst' }, { id: ID, path: 'nm_data.csv' }, { id: 'sha256:f1', path: 'fit.csv' }] };
const made = (id, role) => ({ id, role, cmd: 'c', description: ['d ' + id], inputs: [] });
fs.writeFileSync(cockpit, `#!/bin/sh
echo "$*" >> '${asked}'
case "$*" in
  "version --json") echo '{"features":["improve.backend","improve.login","recorder.story","recorder.checkin"]}';;
  "improve whoami --json") echo '{"signedIn":true}';;
  *"fit.R a"*) [ "$(printf %s "$*" | grep -o '"cmd"' | wc -l)" -eq 2 ] && echo '[{"action":"root","text":"plan 1 of 2"},{"action":"root","text":"plan 2 of 2"}]';;
  "improve plan --json"*) echo '[{"action":"root","text":"new root step"}]';;
  "recorder check-in nm_data.csv --json") echo '${JSON.stringify({ file: 'nm_data.csv', new: [], checkedIn: [{ id: ID, command: 'Rscript qc.R', path: 'nm_data.csv' }] })}';;
  "recorder story nm_data.csv --json") echo '${storyJSON('nm_data.csv', ID, 'Rscript qc.R', DESC, WHY).replace(/'/g, "'\\''")}';;
  "recorder story run1.lst --json") echo '${storyJSON('run1.lst', RUN, 'nmfe75 run1.mod run1.lst', 'run1 - base: 1-cmt oral')}';;
  "recorder check-in fit.csv --json") echo '${JSON.stringify(chain)}';;
  "recorder story fit.csv --json") echo '${JSON.stringify({ path: 'fit.csv', steps: [made('sha256:f1', 'made'), made(RUN, 'upstream')] })}';;
  *) echo '{}';;
esac
`, { mode: 0o755 });
config.cockpitPath = cockpit;

// ktonwatch: it recorded `Rscript qc.R` (nm_data.csv), not the NONMEM run (run1.lst)
const server = http.createServer((req, res) => {
  const u = new URL(req.url, 'http://x');
  const send = (o) => res.end(JSON.stringify(o));
  if (u.pathname === '/api/projects') return send([{ path: repo }]);
  if (u.pathname === '/api/files') return send([{ path: path.join(repo, 'nm_data.csv'), sha256: 'abc', produced_by: 's1/t1' }]);
  if (u.pathname === '/api/config') return send({ web: '' });
  if (u.pathname === '/api/story' && u.searchParams.get('path').endsWith('nm_data.csv')) {
    return send({ repo, target: { path: path.join(repo, 'nm_data.csv') }, gaps: [], steps: [{ session: 's1', task: 't1', where: 'terminal', sentence: 'Rscript qc.R', writes: ['nm_data.csv'], hashes: [sha('nm_data.csv\n')], in_hashes: [], on_path: true }] });
  }
  if (u.pathname === '/api/draft' && u.searchParams.get('session') !== 's1') {
    const r = u.searchParams.get('session') === 'run';
    return send({ cmd: r ? 'Rscript fit.R a' : 'Rscript fit.R b', inputs: [{ path: 'fit.R', use: true }], outputs: [{ path: 'x.csv', use: true }] });
  }
  if (u.pathname === '/api/draft') return send({ cmd: 'Rscript qc.R', inputs: [], outputs: [{ path: 'nm_data.csv', use: true }] });
  if (u.pathname === '/api/notes' || u.pathname === '/api/edits') return send({});
  res.statusCode = 404; res.end('not found');
});

const until = async (f, what) => {
  for (let i = 0; i < 200; i++) { const v = f(); if (v) return v; await new Promise((r) => setTimeout(r, 25)); }
  throw new Error('timed out waiting for ' + what);
};

server.listen(0, '127.0.0.1', async () => {
  config.viewerUrl = `http://127.0.0.1:${server.address().port}/`;
  try {
    // nm_data.csv, checked in on the CLI with its words: in kton (✓), its words shown, no "1 new step"
    await ext.openStory({ extensionPath: dir }, repo, { path: path.join(repo, 'nm_data.csv'), sha256: 'abc' });
    const p = panels[panels.length - 1];
    p.handlers.forEach((h) => h({ type: 'ready' }));
    const story = await until(() => p.messages.find((m) => m.type === 'story'), 'the story');
    assert.deepStrictEqual(story.published, { 's1/t1': true }, 'the checked-in step is published, so Check in counts 0 new steps');
    const plan = await until(() => p.messages.find((m) => m.type === 'plan' && m.plan !== 'pending'), 'the plan');
    assert.strictEqual(plan.plan['s1/t1'].action, 'exists', JSON.stringify(plan.plan));
    assert.deepStrictEqual(plan.plan['s1/t1'].description, { value: DESC }, 'the words kton holds, shown under the step');
    assert.deepStrictEqual(plan.plan['s1/t1'].rationale, { value: WHY });

    // run1.lst, published by the nmfe75 call, never recorded by ktonwatch: the story opens from kton
    await ext.openStory({ extensionPath: dir }, repo, { path: path.join(repo, 'run1.lst'), sha256: 'def' });
    const q = panels[panels.length - 1];
    q.handlers.forEach((h) => h({ type: 'ready' }));
    const html = await until(() => (q.webview.html.includes('nmfe75') ? q.webview.html : null), 'the story of run1.lst');
    assert.ok(html.includes('run1 - base: 1-cmt oral') && html.includes(short(RUN)), html);
    assert.ok(!html.includes('No story for'), 'it opens');
    // "Story of this file" opens both: the recorded one, and the one only kton knows (a colleague's, checked out)
    for (const [f, want] of [['run1.lst', 'nmfe75'], ['notes.txt', 'No story for notes.txt'], ['<img src=x>.txt', 'No story for &lt;img src=x&gt;.txt']]) {
      fs.writeFileSync(path.join(repo, f), f + '\n');
      const n = panels.length;
      await ext.storyOfFile({ extensionPath: dir }, { fsPath: path.join(repo, f), toString: () => f });
      assert.strictEqual(panels.length, n + 1, f + ': a story tab opens');
      panels[n].handlers.forEach((h) => h({ type: 'ready' }));
      await until(() => panels[n].webview.html.includes(want), f);
      assert.ok(!/404|http:/.test(panels[n].webview.html), f + ': said in words: ' + panels[n].webview.html);
    }
    // asked again for a file that had no story: the same tab looks again, and shows what there is now
    const old = panels.find((x) => x.webview.html.includes('No story for notes.txt')), tabs = panels.length;
    fs.writeFileSync(cockpit, fs.readFileSync(cockpit, 'utf8').replace('"recorder story run1.lst --json")', '"recorder story notes.txt --json"|"recorder story run1.lst --json")'), { mode: 0o755 });
    await ext.storyOfFile({ extensionPath: dir }, { fsPath: path.join(repo, 'notes.txt'), toString: () => '' });
    assert.ok(panels.length === tabs && /Putting the story together/.test(old.webview.html), 'the old tab looks again: ' + old.webview.html);
    old.handlers.forEach((h) => h({ type: 'ready' }));
    await until(() => old.webview.html.includes('nmfe75'), 'the story notes.txt has now');
    fs.writeFileSync(path.join(dir, 'outside.txt'), 'x');
    await ext.storyOfFile({ extensionPath: dir }, { fsPath: path.join(dir, 'outside.txt'), toString: () => '' });
    assert.ok(/no observations for/.test(shown.warnings.pop()), 'a file in no kton folder: said as before');
    // one story for the file and the steps behind it; only the step it lacks is asked for
    fs.writeFileSync(asked, '');
    const st = { repo, steps: [] };
    Object.defineProperty(st, '_where', { value: { project: repo, file: { path: path.join(repo, 'fit.csv') } } });
    await ext.recorderState(st);
    assert.deepStrictEqual(fs.readFileSync(asked, 'utf8').split('\n').filter((l) => l.startsWith('recorder story')), ['recorder story fit.csv --json', 'recorder story nm_data.csv --json']);
    // two lines of one script run wrote files: ktonwatch gives each the run's draft; improve is asked about the run
    // once and both lines show its answer, and the run is published once
    const both = { repo, steps: ['3', '4', '5'].map((t) => ({ session: t === '5' ? 'other' : 'run', task: t, where: 'script fit.R', sentence: 'line ' + t, writes: [t + '.csv'] })) };
    const plans = await ext.planFor(both);
    assert.deepStrictEqual(Object.fromEntries(Object.entries(plans).map(([k, v]) => [k, v.text])), { 'run/3': 'plan 1 of 2', 'run/4': 'plan 1 of 2', 'other/5': 'plan 2 of 2' });
    const text = await ext.publishText(both, { path: path.join(repo, '4.csv') }, both.steps.map((s) => ({ ...s, note: null })));
    assert.strictEqual(text.split('\n').filter((l) => l.startsWith('cockpit publish ')).length, 2, text);
    console.log('storystate: ok');
  } catch (e) {
    console.error(e);
    process.exitCode = 1;
  } finally {
    server.close();
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

function short(id) { return id.replace(/^sha256:/, '').slice(0, 12); }
