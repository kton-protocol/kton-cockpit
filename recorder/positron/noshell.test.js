// node recorder/positron/noshell.test.js
// The extension runs no shell and no interpreter (MH 18.12., no scripts): the story's publish, the local
// reproduction of a lineage (reprolocal.js) and the recipe's reproduction through `cockpit recorder r` each call the program
// itself with its arguments. Every child process is watched here (execFile and spawn): none is a shell or
// python3, none has the shell option, and each replaced call has the argv it should.
'use strict';
const { test } = require('node:test');
const assert = require('assert');
const cp = require('child_process');
const crypto = require('crypto');
const fs = require('fs');
const http = require('http');
const os = require('os');
const path = require('path');

const seen = [];
const realExecFile = cp.execFile, realSpawn = cp.spawn;
cp.execFile = function (file, args, opts, ...rest) { seen.push({ via: 'execFile', file, args: [...(args || [])], opts: opts || {} }); return realExecFile.call(this, file, args, opts, ...rest); };
cp.spawn = function (file, args, opts) { seen.push({ via: 'spawn', file, args: [...(args || [])], opts: opts || {} }); return realSpawn.call(this, file, args, opts); };

const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'kton-noshell-'));
process.env.HOME = path.join(dir, 'home'); // the extension's caches (repro folders) go here, not to the user's home
fs.mkdirSync(process.env.HOME);
const { shown, config, terminals } = require('./testvscode').install();
const ext = require('./extension')._test;
const said = [];
ext.setOut({ appendLine: (l) => said.push(l), append: (t) => said.push(t), show: () => {} });
const reprolocal = require('./reprolocal');

const SHELLS = /^(sh|bash|dash|zsh|python3?|node|Rscript|perl)$/;
const noShell = (what) => {
  for (const x of seen) {
    assert.ok(!SHELLS.test(path.basename(x.file)), `${what}: ${x.via} of ${x.file} ${JSON.stringify(x.args)}`);
    assert.ok(!x.opts.shell, `${what}: the shell option on ${x.file}`);
    assert.ok(!x.args.includes('-c'), `${what}: -c in ${x.file} ${JSON.stringify(x.args)}`);
  }
};
const exe = (name, body) => { const p = path.join(dir, name); fs.writeFileSync(p, '#!/bin/sh\n' + body, { mode: 0o755 }); return p; };
const sha = (s) => crypto.createHash('sha256').update(s).digest('hex');
const until = async (f) => { for (let i = 0; i < 200 && !f(); i++) await new Promise((ok) => setTimeout(ok, 25)); };

const cockpit = exe('cockpit', `case "$1" in
  version) echo '{"cockpit":"test","features":["say.batch"]}';;
  publish) echo '{"fotonId":"sha256:ab12"}';;
  recorder) echo "recorder $*";;
  *) echo '{}';;
esac
`);

// a timeout: a broken refusal must fail here, not hang the run (kton-review #894)
test('no shell, no interpreter: publish, local reproduction, recorder r', { timeout: 60000 }, async () => {
  let server = null;
  try {
    // 1 the story's publish in a git repository: a terminal the extension drives, each line an execFile of the cockpit
    config.cockpitPath = cockpit;
    config['cockpit-improvePath'] = cockpit;
    const repo = path.join(dir, 'repo');
    fs.mkdirSync(path.join(repo, '.kton'), { recursive: true });
    fs.writeFileSync(path.join(repo, '.kton', 'cockpit.config.json'), JSON.stringify({ repo: { mode: 'git' } }));
    const req = { inputs: ['qc.R'], outputs: ['nm_data.csv'], cmd: 'Rscript qc.R' };
    const sq = (s) => "'" + String(s).replace(/'/g, "'\\''") + "'";
    const text = ['# Story of nm_data.csv', 'cockpit publish ' + sq(JSON.stringify(req)), 'cockpit claim describes ' + sq(JSON.stringify("it's QC")),
      'cockpit model-claims'].join('\n');
    seen.length = 0;
    const r = await ext.publish(repo, text);
    assert.deepStrictEqual(r, { ok: true, inTerminal: true });
    const t = terminals.find((x) => x.name === 'kton cockpit');
    assert.ok(t.creationOptions.pty && !t.creationOptions.shellPath && t.sent.length === 0, 'no shell in the terminal, nothing typed');
    await until(() => t.written.includes('kton: done'));
    assert.ok(t.written.includes('kton: done'), t.written);
    const calls = seen.filter((x) => x.file === cockpit && x.args[0] !== 'version').map((x) => ({ via: x.via, args: x.args, cwd: x.opts.cwd }));
    assert.deepStrictEqual(calls, [
      { via: 'execFile', args: ['publish', JSON.stringify(req)], cwd: repo },
      { via: 'execFile', args: ['say', '--batch', '-'], cwd: repo },
      { via: 'execFile', args: ['model-claims', 'sha256:ab12'], cwd: repo },
    ]);
    assert.ok(t.written.includes(`$ ${JSON.stringify(cockpit)} publish '${JSON.stringify(req)}'`), 'the person sees the call: ' + t.written);
    assert.ok(t.written.includes('{"template":"describes","subject":"sha256:ab12","fields":{"value":"it\'s QC"}}'), 'and the say request: ' + t.written);
    noShell('publish');

    // 2 a lineage reproduced locally (reprolocal.js): each recorded call as its program and arguments, the NONMEM
    // normaliser as the program it is; a call that needs a shell is not run, and says so
    const project = path.join(dir, 'project');
    fs.mkdirSync(path.join(project, 'tools', 'nonmem'), { recursive: true });
    fs.writeFileSync(path.join(project, 'tools', 'nonmem', 'normalize-nonmem.sh'), "#!/bin/sh\nsed 's/ at .*//' \"$1\" > \"$2\"\n", { mode: 0o644 }); // not executable: our copy is made so
    fs.writeFileSync(path.join(project, 'run1.lst'), 'OFV 104.561 at 11:00\n');
    const write = exe('writeit', 'printf "%s\\n" "$2" > "$1"\n');
    const files = [
      { path: path.join(project, 'out.txt'), sha256: sha('hello world\n'), produced_by: { session: 's1', task: 't' } },
      { path: path.join(project, 'run1.lst'), sha256: sha('OFV 104.561 at 11:00\n'), produced_by: { session: 's2', task: 't' } },
      { path: path.join(project, 'piped.txt'), sha256: sha('x\n'), produced_by: { session: 's3', task: 't' } },
    ];
    const drafts = {
      s1: { cmd: `${write} out.txt 'hello world'`, outputs: [{ path: 'out.txt', use: true }] },
      s2: { cmd: `${write} run1.lst "OFV 104.561 at 12:00"`, outputs: [{ path: 'run1.lst', use: true }] },
      s3: { cmd: `${write} piped.txt x | tee y`, outputs: [{ path: 'piped.txt', use: true }] },
    };
    let scripts = [{ path: path.join(project, 'a.R') }];
    server = http.createServer((q, res) => {
      const u = new URL(q.url, 'http://x');
      if (u.pathname === '/api/story') return res.end(JSON.stringify({ repo: project, steps: ['s1', 's2', 's3'].map((s) => ({ session: s, task: 't', writes: ['x'] })) }));
      if (u.pathname === '/api/files') return res.end(JSON.stringify(files));
      if (u.pathname === '/api/draft') return res.end(JSON.stringify({ inputs: [], ...drafts[u.searchParams.get('session')] }));
      if (u.pathname === '/api/recipe') return res.end(JSON.stringify({ sources: [], steps: [], verdict: { kind: 'scripts', scripts } }));
      res.statusCode = 404; res.end('{}');
    });
    await new Promise((ok) => server.listen(0, '127.0.0.1', ok));
    const viewer = `http://127.0.0.1:${server.address().port}/`;
    seen.length = 0;
    const rr = await reprolocal.reproduce({ viewer, project, target: path.join(project, 'out.txt'), sum: sha('hello world\n'), name: 'r1',
      workRoot: path.join(dir, 'work'), resultDir: path.join(dir, 'results') });
    const work = path.join(dir, 'work', 'r1');
    assert.deepStrictEqual(rr.steps.map((s) => s.state), ['reproduces', 'reproduces', 'failed'], JSON.stringify(rr.steps, null, 1));
    assert.strictEqual(rr.steps[1].outputs[0].how, 'normaliser', 'the listing is the same once normalised');
    assert.match(rr.steps[2].detail, /needs a shell \(\|\)/);
    const runs = seen.map((x) => ({ via: x.via, file: x.file, args: x.args, cwd: x.opts.cwd }));
    const norm = path.join(work, 'tools', 'nonmem', 'normalize-nonmem.sh');
    assert.deepStrictEqual(runs.map((x) => [x.via, x.file, x.args.length]), [['execFile', write, 2], ['execFile', write, 2], ['execFile', norm, 2], ['execFile', norm, 2]]);
    assert.deepStrictEqual(runs[0].args, ['out.txt', 'hello world']);
    assert.deepStrictEqual(runs[1].args, ['run1.lst', 'OFV 104.561 at 12:00']);
    assert.strictEqual(runs[0].cwd, work);
    assert.strictEqual(runs[3].args[0], path.join(work, 'run1.lst'));
    noShell('reprolocal');

    // a normaliser without a #! line cannot run as a program: not run, the listing differs, and the step says why
    // in the words `cockpit recorder reproduce` uses (reproenv.go), not a silent byte comparison
    fs.writeFileSync(path.join(project, 'tools', 'nonmem', 'normalize-nonmem.sh'), "sed 's/ at .*//' \"$1\" > \"$2\"\n", { mode: 0o644 });
    seen.length = 0;
    const rn = await reprolocal.reproduce({ viewer, project, target: path.join(project, 'out.txt'), sum: sha('hello world\n'), name: 'r2',
      workRoot: path.join(dir, 'work'), resultDir: path.join(dir, 'results') });
    assert.strictEqual(rn.steps[1].state, 'differs');
    assert.match(rn.steps[1].detail, /the normaliser tools\/nonmem\/normalize-nonmem\.sh has no #! line, so it cannot run as a program/);
    assert.match(rn.steps[1].outputs[0].normalizerError, /no #! line/);
    assert.ok(!seen.some((x) => x.file.endsWith('normalize-nonmem.sh')), 'not run');
    noShell('reprolocal without #!');

    // the reading of a recorded call: what the recorder writes (toolcall.ShellJoin) comes back as its argv
    assert.deepStrictEqual(reprolocal.argvOf("nmfe75 'run 1.ctl' run1.lst"), { argv: ['nmfe75', 'run 1.ctl', 'run1.lst'], env: {} });
    assert.deepStrictEqual(reprolocal.argvOf("Rscript -e 'cat('\\''it'\\''s'\\'')'"), { argv: ['Rscript', '-e', "cat('it's')"], env: {} });
    assert.deepStrictEqual(reprolocal.argvOf('OMP_NUM_THREADS=1 Rscript "a b.R" x\\ y'), { argv: ['Rscript', 'a b.R', 'x y'], env: { OMP_NUM_THREADS: '1' } });
    for (const c of ['Rscript a.R > log', 'a && b', 'echo $HOME', 'echo "$HOME"', 'ls *.R', 'a; b', 'cd x\nb', 'x # c', "open 'quote"]) {
      assert.match(reprolocal.argvOf(c).error || '', /needs a shell/, c);
    }
    assert.match(reprolocal.argvOf('A=1').error, /no program/);

    // 3 the recipe reproduced through the cockpit's recorder r (it replaced kton-R): the configured cockpit itself
    // with recorder r -- and the arguments, no sh in front, the reproduction's hash folder in its environment
    config.viewerUrl = viewer;
    seen.length = 0;
    await ext.reproduce(project, path.join(project, 'out.txt'), sha('hello world\n'));
    const k = seen.filter((x) => x.file === cockpit && x.args[0] === 'recorder');
    assert.strictEqual(k.length, 1, JSON.stringify(seen.map((x) => [x.via, x.file, x.args])));
    assert.strictEqual(k[0].via, 'execFile');
    assert.deepStrictEqual(k[0].args, ['recorder', 'r', '--', '--no-save', '-q', '-f', 'a.R']);
    assert.ok(k[0].opts.cwd.startsWith(path.join(process.env.HOME, '.cache', 'kton-cockpit', 'repro')), k[0].opts.cwd);
    assert.strictEqual(k[0].opts.env.KTON_TRACE_HASH, k[0].opts.cwd);
    assert.ok(said.some((l) => l.includes('recorder r -- --no-save -q -f a.R')), 'what recorder r said is shown: ' + said.join(''));
    noShell('recorder r');
    // a script goes again with its arguments, in the folder it was started in; a name in the project is the copy's
    scripts = [{ path: path.join(project, 'a.R'), dir: path.join(project, 'sub'), args: ['run 1', path.join(project, 'in.csv'), '--out=' + path.join(project, 'o'), `out='${project}/o.csv'`, `dirs=c("${project}", "${project}/b")`, project + '-old/x', '/else' + project] },
      { path: path.join(project, 'a.R'), dir: '/elsewhere', args: [] }];
    seen.length = 0;
    await ext.reproduce(project, path.join(project, 'out.txt'), sha('hello world\n'));
    const w = seen.filter((x) => x.file === cockpit && x.args[0] === 'recorder');
    const copy = w[1].opts.cwd;
    assert.ok(copy.startsWith(path.join(process.env.HOME, '.cache', 'kton-cockpit', 'repro')), copy);
    assert.strictEqual(w[0].opts.cwd, path.join(copy, 'sub'));
    assert.deepStrictEqual(w[0].args.slice(3), ['--no-save', '-q', '-f', path.join('..', 'a.R'), '--args', 'run 1', path.join(copy, 'in.csv'), '--out=' + path.join(copy, 'o'), `out='${copy}/o.csv'`, `dirs=c("${copy}", "${copy}/b")`, project + '-old/x', '/else' + project]);
    assert.deepStrictEqual(w[1].args.slice(3), ['--no-save', '-q', '-f', 'a.R']);
    assert.ok(said.some((l) => l.includes('a.R was started in /elsewhere, outside the project')), said.join(''));
    assert.deepStrictEqual(shown.errors, []);
  } finally {
    if (server) { server.close(); server.closeAllConnections(); } // an open server would keep a failed run alive
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

// whatever form an argument has, one that names a path in the project never reaches the original
test('an argument of a reproduced script names the copy, not the project', () => {
  const d = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'kton-incopy-')));
  try {
    const p = path.join(d, 'pro ject'), c = path.join(d, 'copy'), link = path.join(d, 'link');
    for (const x of [p, c, p + '-old', path.join(d, 'else')]) fs.mkdirSync(x);
    fs.symlinkSync(p, link);
    const to = (a) => ext.inCopy(a, p, c);
    for (const [form, want] of [
      [(x) => x], [(x) => `${x}/o.csv`], [(x) => `--out=${x}/o.csv`], [(x) => `-o${x}/o.csv`], [(x) => `out='${x}/o.csv'`], [(x) => `out="${x}"`],
      [(x) => `c('${x}/a','${x}/b')`], [(x) => `c(${x}/a, ${x}/b)`], [(x) => `a ${x}/b`], [(x) => `{"out":"${x}/o"}`], [(x) => `[${x}/o]`],
      [(x) => `file://${x}/o.csv`], [(x) => `${x}/a:${x}/b`], [(x) => `<${x}|`],
    ]) assert.strictEqual(to(form(p)), form(c));
    assert.strictEqual(to(link), c);
    const h = os.homedir(), hp = path.join(h, 'a project'); // ~ as R reads it; it need not exist
    for (const form of [(x) => `${x}/o.csv`, (x) => `--out=${x}/o.csv`, (x) => `out='${x}/o.csv'`, (x) => `c("${x}/a", "${x}/b")`])
      assert.strictEqual(ext.inCopy(form('~/a project'), hp, c), form(c));
    for (const a of ['~/else/x', '~', 'a~/b', '/x/~/a project', '~user/a project/x']) assert.strictEqual(ext.inCopy(a, hp, c), a);
    assert.strictEqual(to(`out='${link}/new/o.csv'`), `out='${c}/new/o.csv'`, 'a link to it, a folder not there yet');
    assert.strictEqual(to(`${d}/else/../link/o`), `${c}/o`);
    for (const a of [`${p}-old/x`, `${p}.bak`, `/else${p}`, `${d}/else/x`, 'a/b', '1/2', '', `${p}é/x`]) assert.strictEqual(to(a), a);
    assert.strictEqual(ext.inCopy(`${link}/o`, link, c), `${c}/o`, 'the project opened by its link');
    assert.strictEqual(ext.inCopy(`${p}/o`, link, c), `${c}/o`);
    const inside = path.join(p, 'copy'); // the copy's folder lies in the project: named once
    fs.mkdirSync(inside);
    assert.strictEqual(ext.inCopy(`${p}/o`, p, inside), `${inside}/o`);
    assert.strictEqual(ext.inCopy(`${link}/o`, link, inside), `${inside}/o`);
  } finally { fs.rmSync(d, { recursive: true, force: true }); }
});
