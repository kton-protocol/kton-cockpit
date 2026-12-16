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
const Module = require('module');
const { execFileSync } = require('child_process');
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

// ---- a stand-in vscode: what the extension shows, the terminals it opens, its settings
const shown = { errors: [], warnings: [] };
const config = {};
const terminals = [];
class EventEmitter { constructor() { this.l = []; this.event = (f) => { this.l.push(f); return { dispose() {} }; }; } fire(x) { this.l.forEach((f) => f(x)); } }
const stub = {
  workspace: { getConfiguration: () => ({ get: (k) => config[k] }), workspaceFolders: [], onDidChangeConfiguration: () => ({ dispose() {} }) },
  window: {
    showErrorMessage: async (m) => { shown.errors.push(m); },
    showWarningMessage: async (m) => { shown.warnings.push(m); return 'Run'; },
    showInformationMessage: async () => undefined,
    terminals,
    createTerminal: (o) => {
      const t = { name: o.name, creationOptions: o, sent: [], written: '', show() {}, sendText(x) { this.sent.push(x); }, dispose() {} };
      terminals.push(t);
      if (o.pty) { o.pty.onDidWrite((d) => { t.written += d; }); o.pty.open(); }
      return t;
    },
  },
  EventEmitter,
};
const vscode = new Proxy(stub, { get: (o, k) => (k in o ? o[k] : function () {}) });
const load = Module._load;
Module._load = function (req, ...rest) { return req === 'vscode' ? vscode : load.call(this, req, ...rest); };
const ext = require('./extension')._test;
const said = [];
ext.setOut({ appendLine: (l) => said.push(l), append: () => {}, show: () => {} });

// ---- a stand-in ktonwatch: the draft of the recorded step; session "gone" has none
const server = http.createServer((req, res) => {
  const u = new URL(req.url, 'http://x');
  if (u.pathname === '/api/draft' && u.searchParams.get('session') !== 'gone') {
    res.end(JSON.stringify({ cmd: 'Rscript qc.R', inputs: [{ path: 'qc.R', use: true }], outputs: [{ path: 'nm_data.csv', use: true }] }));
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
    // terminal runs (run here with bash against the stand-in)
    config.cockpitPath = gitCockpit;
    reset();
    const gr = repoWith('git-ok', 'git', ['reproduces', 'describes', 'rationale']);
    r = await publishOf(gr, [step('s1', 'Rscript qc.R')]);
    assert.deepStrictEqual(r, { ok: true, inTerminal: true });
    const t = terminals.find((x) => x.name === 'kton cockpit');
    execFileSync('/bin/bash', ['-c', t.sent.join('\n')], { cwd: gr, stdio: 'pipe' });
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

    console.log('words: ok');
  } catch (e) {
    console.error(e);
    process.exitCode = 1;
  } finally {
    server.close();
    fs.rmSync(dir, { recursive: true, force: true });
  }
});
