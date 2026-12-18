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
  // base on: the step that made a file, from the story; a clash comes back with its files to decide
  const story = fake('story', `echo '{"steps":[{"id":"sha256:01","role":"read"},{"id":"sha256:02","role":"made","cmd":"Rscript R/eda.R"}]}'`);
  assert.deepStrictEqual(await v.madeBy(story, dir, 'fig/a.png', process.env), { id: 'sha256:02', cmd: 'Rscript R/eda.R' });
  assert.strictEqual(await v.madeBy(fake('nostory', `echo '{"steps":[]}'`), dir, 'x', process.env), null);
  const clash = fake('clash', `case "$*" in *--take*) echo "based on sha256:02: 2 file(s), commit abc";; *) echo "recorder base-on: 1 file(s) here differ from what the steps of sha256:02 recorded; nothing was written. Choose per step:" >&2; echo "  R/eda.R  (step sha256:02, Rscript R/eda.R)" >&2; echo "      --take R/eda.R   bring the step's version" >&2; echo "      --keep R/eda.R   keep this one" >&2; exit 1;; esac`);
  const c1 = await v.baseOn(clash, dir, 'sha256:02', { env: process.env });
  assert.deepStrictEqual(c1.clashes, ['R/eda.R']);
  assert.match(c1.error, /differ from what the steps/);
  assert.deepStrictEqual(await v.baseOn(clash, dir, 'sha256:02', { env: process.env, take: c1.clashes }), { said: 'based on sha256:02: 2 file(s), commit abc' });
  // a clash path with a space comes back whole (kton-review F2 on #694: R projects have such names)
  const spaced = fake('spaced', `echo "recorder base-on: 1 file(s) here differ from what the steps of sha256:02 recorded; nothing was written. Choose per step:" >&2; echo "  data/my in.csv  (step sha256:02, Rscript R/eda.R)" >&2; echo "      --take data/my in.csv   bring the step's version" >&2; echo "      --keep data/my in.csv   keep this one" >&2; exit 1`);
  assert.deepStrictEqual((await v.baseOn(spaced, dir, 'sha256:02', { env: process.env })).clashes, ['data/my in.csv']);
  // a refusal comes back as {error}, never a throw
  const refusing = fake('refusing', `echo '{"code":"recorder.reproduce.sign","reason":"nothing was run"}'; exit 2`);
  const a = await v.recordOn(refusing, dir, process.env);
  assert.strictEqual(a.error, 'nothing was run');
  // reproduce --unpublished: the container replay of a recording never published, through the cockpit (what kton-repro
  // did); the arguments as the verb takes them, the folder and the verdict read off what it says, its exit code kept
  const argsFile = path.join(dir, 'args');
  const unpub = fake('unpub', `printf '%s\\n' "$@" > '${argsFile}'
echo "recorder reproduce: res/out.txt (sha256 sha256:2ed26) in /tmp/repro/20261216-210214-out.txt"
echo "  1 files from the store, 2 calls"
echo "= res/out.txt: different, e8f253209d30 instead of sha256:2ed26"
echo "  other number of lines (3 instead of 2)"
echo "cockpit: recorder reproduce --unpublished: not reproduced: res/out.txt" >&2
exit 1`);
  let streamed = '';
  const u = await v.reproduceUnpublished(unpub, { watch: 'http://127.0.0.1:8397', project: '/p', target: '/p/res/out.txt', sha: 'sha256:2ed26', env: process.env }, (t) => { streamed += t; });
  assert.deepStrictEqual(fs.readFileSync(argsFile, 'utf8').trim().split('\n'),
    ['recorder', 'reproduce', '--unpublished', '-watch', 'http://127.0.0.1:8397', '-project', '/p', '-path', '/p/res/out.txt', '-sha', 'sha256:2ed26']);
  assert.deepStrictEqual(u, { code: 1, dir: '/tmp/repro/20261216-210214-out.txt', verdict: 'res/out.txt: different, e8f253209d30 instead of sha256:2ed26', noImage: false });
  assert.match(streamed, /1 files from the store/, 'what it says goes to the log as it comes');
  const same = fake('same', `echo "recorder reproduce: a.csv (sha256 sha256:aa) in /tmp/r1"; echo "= a.csv: reproduziert, dieselben Bytes ✓"`);
  assert.deepStrictEqual(await v.reproduceUnpublished(same, { watch: 'w', project: '/p', target: '/p/a.csv', sha: 's', env: process.env }),
    { code: 0, dir: '/tmp/r1', verdict: 'a.csv: reproduziert, dieselben Bytes ✓', noImage: false });
  // a plan with lost inputs prints no folder and no verdict line: the last line said is the verdict
  assert.deepStrictEqual(v.unpublishedSaid(['cockpit: recorder reproduce --unpublished: not reproduced: x cannot be made, missing: in.txt', '']),
    { dir: '', verdict: 'cockpit: recorder reproduce --unpublished: not reproduced: x cannot be made, missing: in.txt', noImage: false });
  // no image named for a call (kton names none of its own): the verb runs nothing and says which flag or variable
  const noImageSaid = ['recorder reproduce: res/out.txt (sha256 sha256:2ed26) in /tmp/r2', '  1 files from the store, 2 calls',
    '  → sh up                                    not run: no image named (-image-r or KTON_REPRO_IMAGE_R)',
    '= res/out.txt: not produced, no image named: give -image-r or KTON_REPRO_IMAGE_R',
    'cockpit: recorder reproduce --unpublished: not reproduced: res/out.txt: no image named: give -image-r or KTON_REPRO_IMAGE_R', ''];
  assert.deepStrictEqual(v.unpublishedSaid(noImageSaid),
    { dir: '/tmp/r2', verdict: 'res/out.txt: not produced, no image named: give -image-r or KTON_REPRO_IMAGE_R', noImage: true });
  assert.strictEqual(v.unpublishedSaid(['= res/out.txt: not produced', '']).noImage, false, 'not produced for another reason is no "no image"');

  // the extension: with no image named it reproduces from the recipe, as when docker is down; any other failure of
  // the container replay is shown, not covered by the recipe
  const { shown, config } = require('./testvscode').install();
  const ext = require('./extension')._test;
  const said = [];
  ext.setOut({ appendLine: (l) => said.push(l), append: () => {}, show: () => {} });
  const asked = [];
  const http = require('http');
  const server = http.createServer((req, res) => {
    asked.push(req.url.split('?')[0]);
    if (req.url.startsWith('/api/reproplan')) { res.end('{}'); return; }
    res.statusCode = 404; res.end('{}'); // no recipe: the recipe path ends in "no recipe for", which is what is checked
  });
  await new Promise((ok) => server.listen(0, '127.0.0.1', ok));
  config.viewerUrl = `http://127.0.0.1:${server.address().port}/`;
  const verdictFile = path.join(dir, 'verdict');
  config.cockpitPath = fake('cockpit', `case "$1 $2" in
  "version --json") echo '{"cockpit":"test","features":["recorder.reproduce.unpublished"]}';;
  *) echo "recorder reproduce: res/out.txt (sha256 sha256:2ed26) in /tmp/r2"; cat '${verdictFile}'; exit 1;;
esac`);
  const dockerDir = fs.mkdtempSync(path.join(os.tmpdir(), 'recorderverbs-docker-'));
  const dockerState = path.join(dir, 'docker-down');
  fs.writeFileSync(path.join(dockerDir, 'docker'), `#!/bin/sh
[ -e '${dockerState}' ] && exit 1
echo 27.0
`, { mode: 0o755 });
  const oldPath = process.env.PATH;
  process.env.PATH = dockerDir + path.delimiter + oldPath;
  const tryOnce = async (verdict, dockerDown) => {
    asked.length = 0; shown.errors.length = 0; shown.warnings.length = 0; said.length = 0;
    fs.writeFileSync(verdictFile, verdict + '\n');
    if (dockerDown) fs.writeFileSync(dockerState, ''); else fs.rmSync(dockerState, { force: true });
    await ext.reproduce('/p', '/p/res/out.txt', 'sha256:2ed26');
    await new Promise((ok) => setTimeout(ok, 10));
    return { recipe: asked.includes('/api/recipe'), errors: shown.errors.slice(), warnings: shown.warnings.slice() };
  };
  const down = await tryOnce('= res/out.txt: same', true);
  assert.ok(down.recipe && down.errors.includes('kton: no recipe for /p/res/out.txt'), 'docker down: the recipe ' + JSON.stringify(down));
  const none = await tryOnce('= res/out.txt: not produced, no image named: give -image-r or KTON_REPRO_IMAGE_R', false);
  assert.ok(none.recipe && none.errors.includes('kton: no recipe for /p/res/out.txt'), 'no image named: the recipe, as when docker is down ' + JSON.stringify(none));
  assert.ok(said.some((l) => /no image named: give -image-r or KTON_REPRO_IMAGE_R; reproducing it from its recipe instead/.test(l)), said.join('\n'));
  assert.deepStrictEqual(none.warnings, [], 'no warning about the container replay when the recipe takes over');
  const differs = await tryOnce('= res/out.txt: different, e8f253209d30 instead of sha256:2ed26', false);
  assert.ok(!differs.recipe, 'a replay that ran and differs is not covered by the recipe ' + JSON.stringify(differs));
  assert.deepStrictEqual(differs.warnings, ['kton: res/out.txt: different, e8f253209d30 instead of sha256:2ed26']);
  process.env.PATH = oldPath;
  server.close();
  fs.rmSync(dockerDir, { recursive: true, force: true });
  fs.rmSync(dir, { recursive: true, force: true });
  console.log('recorderverbs: ok');
})().catch((e) => { console.error(e); process.exit(1); });

// one commit per step (MH 15.12.): a publish's claims go into its request with publish.claims, else into one
// say batch after it; says in a row about a foton in kton are one batch; quoting survives (an apostrophe)
{
  const q = (s) => "'" + String(s).replace(/'/g, "'\\''") + "'";
  const text = [
    '# step one',
    'cockpit publish ' + q(JSON.stringify({ outputs: ['out/a.txt'], cmd: "echo it's" })),
    'cockpit claim describes ' + q(JSON.stringify("it's the first")),
    'cockpit claim rationale ' + q(JSON.stringify('because')),
    'cockpit claim based-on ' + q(JSON.stringify({ 'based-on': 'sha256:aa', why: 'new version' })),
    'cockpit model-claims',
    'cockpit say ' + q(JSON.stringify({ template: 'describes', subject: 'sha256:bb', fields: { value: 'b' } })),
    'cockpit say ' + q(JSON.stringify({ template: 'rationale', subject: 'sha256:bb', fields: { value: 'r' } })),
  ].join('\n');
  const inP = v.groupLines(text, true);
  const pub = inP.find((x) => x.kind === 'publish');
  assert.deepStrictEqual(pub.req.claims, [
    { template: 'describes', fields: { value: "it's the first" } },
    { template: 'rationale', fields: { value: 'because' } },
    { template: 'based-on', fields: { 'based-on': 'sha256:aa', why: 'new version' } },
  ], 'claims in the publish request');
  assert.strictEqual(pub.req.cmd, "echo it's");
  assert.ok(!('heading' in pub.req), 'no heading unless the cockpit says publish.heading (it refuses unknown fields)');
  assert.strictEqual(v.groupLines(text, true, true).find((x) => x.kind === 'publish').req.heading, "it's the first", 'the heading is the description');
  assert.ok(!('heading' in v.groupLines(text, false).find((x) => x.kind === 'publish').req), 'no heading for a cockpit without publish.claims');
  // no description: the command; a rationale or based-on never becomes the heading
  const noDesc = text.split('\n').filter((l) => !l.startsWith('cockpit claim describes')).join('\n');
  assert.strictEqual(v.groupLines(noDesc, true, true).find((x) => x.kind === 'publish').req.heading, "echo it's");
  assert.deepStrictEqual(v.commands(inP, '/opt/cockpit').map((x) => x.kind), ['comment', 'publish', 'model-claims', 'say'], 'no separate claim step with publish.claims');
  const after = v.commands(v.groupLines(text, false), '/opt/cockpit');
  assert.deepStrictEqual(after.map((x) => x.kind), ['comment', 'publish', 'claim', 'model-claims', 'say'], 'one batch after the publish without it');
  // each a call of the cockpit with its arguments (no shell line, no python3): the publish request as one argument
  assert.strictEqual(after[1].exe, '/opt/cockpit');
  assert.deepStrictEqual(after[1].args, ['publish', JSON.stringify(v.groupLines(text, false).find((x) => x.kind === 'publish').req)]);
  assert.ok(!after[1].args[1].includes('claims'), 'the publish request has no claims without the feature');
  // the claims: one say batch about the foton the publish made, its requests on stdin, one per claim
  assert.strictEqual(after[2].exe, '/opt/cockpit');
  assert.ok(after[2].about && after[2].none === 'skip', 'about the publish before it; none without a foton');
  assert.deepStrictEqual(after[2].args('sha256:ff'), ['say', '--batch', '-']);
  const lines = after[2].stdin('sha256:ff').trim().split('\n').map((l) => JSON.parse(l));
  assert.deepStrictEqual(lines.map((l) => [l.template, l.subject]), [['describes', 'sha256:ff'], ['rationale', 'sha256:ff'], ['based-on', 'sha256:ff']]);
  assert.strictEqual(lines[0].fields.value, "it's the first");
  assert.deepStrictEqual(lines[2].fields, { 'based-on': 'sha256:aa', why: 'new version' });
  // says about a foton in kton: one batch, the requests as written
  assert.deepStrictEqual([after[4].exe, ...after[4].args], ['/opt/cockpit', 'say', '--batch', '-']);
  const says = after[4].stdin.trim().split('\n').map((l) => JSON.parse(l));
  assert.deepStrictEqual(says.map((l) => l.template), ['describes', 'rationale']);
  assert.ok(!JSON.stringify(after.map((x) => [x.exe, x.args])).match(/python3|bash|"sh"|-c"/), 'no shell, no interpreter');
}
// a claim line after a say is not about the publish before it (kton-review #679 nit): it belongs to no publish
{
  const q = (s) => "'" + String(s).replace(/'/g, "'\\''") + "'";
  const text = [
    'cockpit publish ' + q(JSON.stringify({ outputs: ['out/a.txt'], cmd: 'x' })),
    'cockpit say ' + q(JSON.stringify({ template: 'describes', subject: 'sha256:bb', fields: { value: 'b' } })),
    'cockpit claim describes ' + q(JSON.stringify('after the say')),
  ].join('\n');
  const pub = v.groupLines(text, true).find((x) => x.kind === 'publish');
  assert.strictEqual(pub.req.claims, undefined, 'a claim after a say went to the publish before it');
}
console.log('recorderverbs: one commit per step ok');
