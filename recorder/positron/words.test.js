// node recorder/positron/words.test.js
// The person's words in the story reach the command that signs them, and a refusal is shown, never swallowed
// (regression 16.12.: where the repository did not admit describes/rationale the words became shell comments and
// the story said "Published"). Runs the story's Publish (storyPublish in extension.js) against a stand-in
// ktonwatch and a stand-in cockpit that logs its arguments, in an improve-mode and a git-mode repository.
'use strict';
const assert = require('assert');
const fs = require('fs');
const http = require('http');
const os = require('os');
const path = require('path');
const words = require('./words');

// ---- words.js on its own
{
  const both = words.claimLines({ description: "It's the QC step", rationale: 'needed\nfor run1' }, { describes: true, rationale: true });
  assert.deepStrictEqual(both.refused, []);
  assert.strictEqual(both.lines.length, 2);
  assert.ok(both.lines[0].startsWith('cockpit claim describes '), both.lines[0]);
  const none = words.claimLines({ description: 'd', rationale: 'r' }, { describes: false, rationale: true });
  assert.deepStrictEqual(none.refused, [{ template: 'describes', words: 'd' }], 'a template not admitted: refused, not dropped');
  assert.strictEqual(none.lines.length, 1);
  assert.deepStrictEqual(words.claimLines({}, {}), { lines: [], refused: [] }, 'no words, nothing to refuse');
  assert.deepStrictEqual(words.claimLines('just a description', { describes: true }).lines, [`cockpit claim describes '"just a description"'`]);
  const msg = words.refusal([{ step: 'Rscript qc.R', template: 'describes', words: 'd' }, { step: 'Rscript qc.R', template: 'rationale', words: 'r' }], '/p');
  assert.match(msg, /^nothing was published: /);
  assert.match(msg, /describes and rationale/);
  assert.match(msg, /cockpit recorder record on/);
}

// ---- words.steps: each line one call of the cockpit with its arguments, no shell, no python3
{
  const c = { exe: '/c/cockpit', args: ['improve', 'publish'] }, cs = { exe: '/c/cockpit', args: ['say'] }, mc = { exe: '/c/ci', args: ['model-claims'] };
  const req = { inputs: ['qc.R'], outputs: ['nm_data.csv'], cmd: "Rscript qc.R # it's" };
  const said = { template: 'describes', subject: 'sha256:bb', fields: { value: 'b' } };
  const text = ['# a comment', 'cockpit publish ' + words.sq(JSON.stringify(req)), ...words.claimLines({ description: "It's the QC step", rationale: 'r' }, { describes: true, rationale: true }).lines,
    'cockpit claim based-on ' + words.sq(JSON.stringify({ 'based-on': 'sha256:aa', why: 'w' })), 'cockpit model-claims', 'cockpit say ' + words.sq(JSON.stringify(said))].join('\n');
  const st = words.steps(text, c, cs, mc);
  assert.deepStrictEqual(st.map((x) => x.kind), ['comment', 'publish', 'claim', 'claim', 'claim', 'claim', 'say']);
  assert.deepStrictEqual([st[1].exe, ...st[1].args], ['/c/cockpit', 'improve', 'publish', JSON.stringify(req)], 'the request one argument, apostrophe and all');
  assert.deepStrictEqual([st[2].exe, ...st[2].args('sha256:ff')], ['/c/cockpit', 'say', JSON.stringify({ template: 'describes', subject: 'sha256:ff', fields: { value: "It's the QC step" } })]);
  assert.deepStrictEqual(JSON.parse(st[4].args('sha256:ff')[1]), { template: 'based-on', subject: 'sha256:ff', fields: { 'based-on': 'sha256:aa', why: 'w' } }, 'an object is the fields');
  assert.ok(st[2].none === 'fail' && /no foton to say describes about/.test(st[2].noneSays), 'a claim without a foton fails loudly');
  assert.deepStrictEqual([st[5].exe, ...st[5].args('sha256:ff')], ['/c/ci', 'model-claims', 'sha256:ff']);
  assert.ok(st[5].none === 'skip' && st[5].mayFail, 'model-claims: skipped without a foton, its failure stops nothing');
  assert.deepStrictEqual(st[5].env({ LD_PRELOAD: '/x.so', KTON_TRACE_LOG: '/log', A: '1' }), { KTON_TRACE_LOG: '', A: '1' }, 'not recorded');
  assert.deepStrictEqual([st[6].exe, ...st[6].args], ['/c/cockpit', 'say', JSON.stringify(said)]);
  assert.throws(() => words.steps("cockpit publish '{}' ; rm -rf x", c, cs, mc), /not a quoted argument/, 'shell syntax is refused, not run');
}

// ---- runsteps: the steps as execFile of the cockpit (argv, no shell option), the claims about the publish's foton
const runsteps = require('./runsteps');
const fakeExec = (answers) => {
  const calls = [];
  const f = (file, args, opts, cb) => {
    const { EventEmitter } = require('events');
    const ch = new EventEmitter();
    let input = '';
    ch.stdout = new EventEmitter(); ch.stderr = new EventEmitter();
    ch.stdin = { on() {}, end: (x) => { input = x || ''; } };
    const a = answers(file, args);
    setImmediate(() => { calls.push({ file, args, opts, stdin: input }); ch.stdout.emit('data', a.out || ''); cb(a.code ? Object.assign(new Error('exit'), { code: a.code }) : null, a.out || '', ''); });
    return ch;
  };
  return { calls, f };
};
const runOf = async (steps, answers, o = {}) => {
  const fx = fakeExec(answers); let text = '';
  const r = await runsteps.run(steps, { cwd: '/repo', env: { PATH: '/bin', LD_PRELOAD: '/s.so' }, say: (x) => { text += x; }, execFile: fx.f, ...o });
  return { r, calls: fx.calls, text };
};
(async () => {
  const c = { exe: '/c/cockpit', args: ['publish'] }, cs = { exe: '/c/cockpit', args: ['say'] }, mc = { exe: '/c/cockpit', args: ['model-claims'] };
  const text = ['# step', "cockpit publish '{\"cmd\":\"x\"}'", "cockpit claim describes '\"d\"'", 'cockpit model-claims'].join('\n');
  let { r, calls, text: shownText } = await runOf(words.steps(text, c, cs, mc), (f, a) => (a[0] === 'publish' ? { out: '{"fotonId":"sha256:ab"}\n' } : { out: '' }));
  assert.ok(r.ok, JSON.stringify(r));
  assert.deepStrictEqual(calls.map((x) => [x.file, ...x.args]), [['/c/cockpit', 'publish', '{"cmd":"x"}'],
    ['/c/cockpit', 'say', JSON.stringify({ template: 'describes', subject: 'sha256:ab', fields: { value: 'd' } })], ['/c/cockpit', 'model-claims', 'sha256:ab']]);
  for (const x of calls) assert.ok(!x.opts.shell && x.opts.cwd === '/repo', 'no shell: ' + JSON.stringify(x.opts));
  assert.strictEqual(calls[0].opts.env.LD_PRELOAD, '/s.so');
  assert.ok(!('LD_PRELOAD' in calls[2].opts.env) && calls[2].opts.env.KTON_TRACE_LOG === '', 'model-claims not recorded');
  assert.match(shownText, /\$ # step\n\$ "\/c\/cockpit" publish '\{"cmd":"x"\}'\n/, 'the person sees each call: ' + shownText);
  assert.match(shownText, /kton: done/);
  // a refused publish: improve stops there; the claim is not said
  ({ r, calls } = await runOf(words.steps(text, c, cs, mc), () => ({ code: 2 }), { stopOnFailure: true }));
  assert.deepStrictEqual([r.ok, r.code, r.at, r.n, calls.length], [false, 2, 1, 3, 1]);
  // git goes on past a failed line as the typed lines did; a claim without a foton fails, model-claims is skipped
  ({ r, calls, text: shownText } = await runOf(words.steps(text, c, cs, mc), () => ({ code: 2 })));
  assert.deepStrictEqual([r.ok, r.code, r.at, calls.length], [false, 2, 1, 1]);
  assert.match(shownText, /kton: no foton to say describes about/);
  assert.match(shownText, /kton: model-claims not run: the publish before it gave no foton/);
  // the say batch (git without publish.claims): its requests on stdin
  const v = require('./recorderverbs');
  const batch = v.commands(v.groupLines("cockpit publish '{\"cmd\":\"x\"}'\ncockpit claim describes '\"d\"'", false), '/c/cockpit');
  ({ r, calls } = await runOf(batch, (f, a) => (a[0] === 'publish' ? { out: '{"fotonId":"sha256:ab"}' } : {})));
  assert.deepStrictEqual(calls.map((x) => [x.file, ...x.args]), [['/c/cockpit', 'publish', '{"cmd":"x"}'], ['/c/cockpit', 'say', '--batch', '-']]);
  assert.deepStrictEqual(JSON.parse(calls[1].stdin), { template: 'describes', subject: 'sha256:ab', fields: { value: 'd' } });
  assert.strictEqual(calls[0].stdin, '', 'stdin closed for a call that reads none');
  console.log('words: runsteps ok');
})().catch((e) => { console.error(e); process.exitCode = 1; });

// ---- a stand-in vscode: what the extension shows, the terminals it opens, its settings
const { shown, config, terminals } = require('./testvscode').install();
const ext = require('./extension')._test;
const said = [];
ext.setOut({ appendLine: (l) => said.push(l), append: () => {}, show: () => {} });

// ---- a stand-in ktonwatch: the draft of the recorded step; session "gone" has none, "changed" wrote a file that is
// different now, "newdata" read one, "halfgone" wrote two and one is gone, "tidy" left out a work file, "nocmd" has no command, the cockpit refuses "refused"
const server = http.createServer((req, res) => {
  const u = new URL(req.url, 'http://x');
  if (u.pathname === '/api/draft' && u.searchParams.get('session') !== 'gone') {
    const s = u.searchParams.get('session');
    res.end(JSON.stringify({ cmd: s === 'nocmd' ? '' : s === 'refused' ? 'Rscript refuse-me.R' : 'Rscript qc.R', 
      inputs: [{ path: 'qc.R', use: true }, ...(s === 'newdata' ? [{ path: 'pk.csv', use: false, note: 'changed since it was observed', now: 'changed' }] : [])],
      outputs: [s === 'changed' ? { path: 'pk.csv', use: false, note: 'changed since', now: 'changed' } : { path: 'nm_data.csv', use: true },
        ...(s === 'halfgone' ? [{ path: 'fit.txt', use: false, note: 'no longer there', now: 'gone' }] : []),
        ...(s === 'tidy' ? [{ path: 'FDATA', use: false, note: 'a work file of the tool' }] : [])] }));
    return;
  }
  res.statusCode = 404; res.end('{}');
});

// ---- a stand-in cockpit: logs each call's arguments as a JSON array; refuses a publish of the step "refuse-me"
const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'kton-words-'));
const log = path.join(dir, 'calls.log');
const fakeCockpit = (name, features) => {
  const p = path.join(dir, name);
  fs.writeFileSync(p, `#!/bin/sh
python3 -c 'import json,sys; print(json.dumps(sys.argv[1:]))' "$@" >> '${log}'
case "$1 $2" in
  "version --json") echo '{"cockpit":"test","features":${JSON.stringify(features)}}';;
  "improve whoami") echo '{"signedIn":true,"user":"tester"}';;
  "improve publish"|"publish "*)
    case "$*" in *refuse-me*) echo "improve: the server refused the step (HTTP 403)" >&2; exit 2;; esac
    echo '{"fotonId":"sha256:ab12"}';;
  *) echo '{}';;
esac
`, { mode: 0o755 });
  return p;
};
const improveCockpit = fakeCockpit('cockpit-improve-build', ['improve.backend', 'improve.login', 'say.batch']);
const gitCockpit = fakeCockpit('cockpit-git-build', ['say.batch', 'publish.claims', 'publish.heading']);
const calls = () => (fs.existsSync(log) ? fs.readFileSync(log, 'utf8').trim().split('\n').filter(Boolean).map((l) => JSON.parse(l)) : []);
const reset = () => { fs.rmSync(log, { force: true }); shown.errors.length = 0; shown.warnings.length = 0; terminals.length = 0; };

const repoWith = (name, mode, templates) => {
  const r = path.join(dir, name);
  fs.mkdirSync(path.join(r, '.kton'), { recursive: true });
  fs.writeFileSync(path.join(r, '.kton', 'cockpit.config.json'), JSON.stringify({ repo: { mode }, claims: { allowedTemplates: templates } }));
  fs.writeFileSync(path.join(r, 'nm_data.csv'), 'ID,TIME,DV\n1,0,0\n');
  return r;
};
const DESC = "Builds nm_data.csv from the delivery; it's checked against the data order";
const WHY = 'The models need a checked dataset:\npre-dose concentrations are kept and flagged';
const step = (session, sentence) => ({ session, task: 't1', where: 'terminal', sentence, writes: ['nm_data.csv'], note: { description: DESC, rationale: WHY } });
const publishOf = (repo, steps) => ext.storyPublish({ repo, steps }, { path: path.join(repo, 'nm_data.csv'), sha256: 'x' }, steps, () => {});

server.listen(0, '127.0.0.1', async () => {
  config.viewerUrl = `http://127.0.0.1:${server.address().port}/`;
  try {
    // 1 improve, both templates admitted: the words reach `cockpit say` as the claims' values, exactly
    config.cockpitPath = improveCockpit;
    reset();
    const ir = repoWith('improve-ok', 'improve', ['reproduces', 'located-at', 'describes', 'rationale']);
    let r = await publishOf(ir, [step('s1', 'Rscript qc.R')]);
    assert.deepStrictEqual(r, { ok: true }, JSON.stringify(r));
    const says = calls().filter((a) => a[0] === 'say').map((a) => JSON.parse(a[1]));
    assert.deepStrictEqual(says, [
      { template: 'describes', subject: 'sha256:ab12', fields: { value: DESC } },
      { template: 'rationale', subject: 'sha256:ab12', fields: { value: WHY } },
    ], 'the words, byte for byte, about the foton the publish made');
    assert.strictEqual(calls().filter((a) => a[0] === 'improve' && a[1] === 'publish').length, 1);

    // 2 improve, the templates not admitted (what `cockpit improve setup` wrote): refused before anything runs,
    // shown as an error with the fix, and the story gets {ok:false, error} ("Publish stopped: …")
    reset();
    const in_ = repoWith('improve-no-templates', 'improve', ['reproduces', 'located-at']);
    r = await publishOf(in_, [step('s1', 'Rscript qc.R')]);
    assert.strictEqual(r.ok, false);
    assert.match(r.error, /describes and rationale/);
    assert.match(r.error, /cockpit recorder record on/);
    assert.strictEqual(shown.errors.length, 1, 'shown to the person');
    assert.ok(!calls().some((a) => a.includes('publish')), 'nothing published without the words: ' + JSON.stringify(calls()));

    // 3 improve, the cockpit refuses the publish: the refusal is in the terminal and comes back to the story
    // (the draft's cmd is what gets published: a ktonwatch whose draft carries the stand-in's refusal marker)
    reset();
    const refuseServer = http.createServer((req, res) => res.end(JSON.stringify({ cmd: 'Rscript refuse-me.R', inputs: [], outputs: [{ path: 'nm_data.csv', use: true }] })));
    await new Promise((ok) => refuseServer.listen(0, '127.0.0.1', ok));
    config.viewerUrl = `http://127.0.0.1:${refuseServer.address().port}/`;
    r = await publishOf(ir, [step('s1', 'Rscript refuse-me.R')]);
    refuseServer.close();
    config.viewerUrl = `http://127.0.0.1:${server.address().port}/`;
    assert.strictEqual(r.ok, false, 'a refused publish is not "Published"');
    assert.match(r.error, /exited with 2/);
    const term = terminals.find((t) => t.name === 'kton cockpit (improve)');
    assert.ok(term && term.written.includes('the server refused the step (HTTP 403)'), 'the refusal is shown: ' + (term && term.written));
    assert.ok(!calls().some((a) => a[0] === 'say'), 'no words said about a foton that was not made');

    // 4 a step whose draft ktonwatch cannot give: refused, not skipped with its words
    reset();
    r = await publishOf(ir, [step('gone', 'Rscript qc.R')]);
    assert.strictEqual(r.ok, false);
    assert.match(r.error, /draft could not be read from ktonwatch/);
    assert.ok(!calls().some((a) => a.includes('publish')));

    // 5 git, admitted, a cockpit that takes the claims in the publish: the words are in the publish request the
    // terminal runs (the extension's own terminal, which calls the cockpit; nothing is typed into a shell)
    config.cockpitPath = gitCockpit;
    reset();
    const gr = repoWith('git-ok', 'git', ['reproduces', 'describes', 'rationale']);
    r = await publishOf(gr, [step('s1', 'Rscript qc.R')]);
    assert.deepStrictEqual(r, { ok: true, inTerminal: true });
    const t = terminals.find((x) => x.name === 'kton cockpit');
    assert.ok(t && t.creationOptions.pty && !t.creationOptions.shellPath, 'a terminal the extension drives, no shell');
    assert.deepStrictEqual(t.sent, [], 'nothing typed');
    for (let i = 0; i < 200 && !t.written.includes('kton: done'); i++) await new Promise((ok) => setTimeout(ok, 25));
    assert.ok(t.written.includes('kton: done'), t.written);
    const pub = calls().find((a) => a[0] === 'publish');
    assert.ok(pub, 'the terminal ran publish: ' + JSON.stringify(calls()));
    const req = JSON.parse(pub[1]);
    assert.deepStrictEqual(req.claims, [{ template: 'describes', fields: { value: DESC } }, { template: 'rationale', fields: { value: WHY } }]);
    assert.strictEqual(req.heading, DESC, 'the commit is headed by the description');

    // 6 git, not admitted: refused the same way
    reset();
    r = await publishOf(repoWith('git-no-templates', 'git', ['reproduces']), [step('s1', 'Rscript qc.R')]);
    assert.strictEqual(r.ok, false);
    assert.match(r.error, /describes and rationale/);
    assert.strictEqual(terminals.length, 0, 'no terminal, nothing typed');

    // 7 git, a step that cannot be signed: none of the story is, also not the steps that could be
    for (const [session, why] of [['changed', /clean: cannot be published: pk.csv \(changed since\)\. Run the step again/],
      ['newdata', /clean: cannot be published: pk.csv \(changed since it was observed\)/], ['halfgone', /clean: cannot be published: fit.txt \(no longer there\)/],
      ['nocmd', /clean: cannot be published: no command was recorded/]]) {
      reset();
      r = await publishOf(gr, [step('s1', 'Rscript qc.R'), step(session, 'clean'), step('s1', 'Rscript fit.R')]);
      assert.strictEqual(r.ok, false);
      assert.match(r.error, /^nothing was published: /);
      assert.match(r.error, why);
      assert.strictEqual(terminals.length, 0, session + ': nothing was started');
      assert.ok(!calls().some((a) => a[0] === 'publish'));
    }

    // a file the recorder left out for another reason stops nothing
    reset();
    r = await publishOf(gr, [step('tidy', 'nmfe75 run.mod run.lst')]);
    assert.deepStrictEqual(r, { ok: true, inTerminal: true });
    const t7 = terminals.find((x) => x.name === 'kton cockpit');
    for (let i = 0; i < 200 && !/kton: (done|stopped|not complete)/.test(t7.written); i++) await new Promise((ok) => setTimeout(ok, 25));
    assert.match(t7.written, /kton: done/);

    // 8 git, the cockpit refuses a step: the ones after it are not signed, and the terminal does not say done
    reset();
    r = await publishOf(gr, [step('s1', 'Rscript qc.R'), step('refused', 'Rscript refuse-me.R'), step('s1', 'Rscript fit.R')]);
    assert.deepStrictEqual(r, { ok: true, inTerminal: true });
    const t8 = terminals.find((x) => x.name === 'kton cockpit');
    for (let i = 0; i < 200 && !/kton: (done|stopped|not complete)/.test(t8.written); i++) await new Promise((ok) => setTimeout(ok, 25));
    assert.match(t8.written, /kton: stopped, that line exited with 2; 1 of 3 steps checked in/);
    assert.doesNotMatch(t8.written, /kton: done/);
    assert.strictEqual(calls().filter((a) => a[0] === 'publish').length, 2);

    // 9 a change by hand is not signed: the question before the check-in says so, and names it
    reset();
    await publishOf(gr, [{ hand: true, sentence: 'pk.csv was changed by hand', note: { description: DESC } }, step('s1', 'Rscript qc.R')]);
    assert.match(shown.warnings[0], /Not signed: pk.csv was changed by hand\. What you wrote about a change by hand stays on this machine\./);
    reset();
    await publishOf(gr, [step('s1', 'Rscript qc.R')]);
    assert.doesNotMatch(shown.warnings[0], /Not signed/);

    console.log('words: ok');
  } catch (e) {
    console.error(e);
    process.exitCode = 1;
  } finally {
    server.close();
    fs.rmSync(dir, { recursive: true, force: true });
  }
});
