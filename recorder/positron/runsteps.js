// The publish lines' steps, each run as one call of the cockpit with its arguments: execFile, no shell, no
// interpreter (MH 18.12., no scripts: before this, bash ran the lines and python3 read the publish's answer).
// A step is {kind, exe, args, stdin?}; a step about the foton the publish before it made ({about: true}) gives
// its arguments and stdin from that foton id (args(foton), stdin(foton)), and without a foton it is skipped
// (none: 'skip') or fails with its reason (none: 'fail', noneSays). env(e) changes the environment of one call;
// mayFail: its exit code stops nothing. Comments ({kind: 'comment', text}) are shown, not run.
// Without vscode, so it can be run and tested with node; extension.js shows what it says in a terminal.
'use strict';
const cp = require('child_process');

const sq = (s) => "'" + String(s).replace(/'/g, "'\\''") + "'";
// shown: a call as a person reads it (the program quoted as before, an argument quoted where it needs it); only shown
const shown = (exe, args) => [JSON.stringify(exe), ...args.map((a) => (/^[A-Za-z0-9_\-./=:,+@%]+$/.test(a) ? a : sq(a)))].join(' ');

// fotonOf: the foton id in a publish's JSON answer, '' when it has none
function fotonOf(answer) {
  try { const j = JSON.parse(answer); return j && typeof j.fotonId === 'string' ? j.fotonId : ''; } catch (e) { return ''; }
}

// callOf: the call a step makes after a publish that answered `answer`: {exe, args, stdin, env} or {skip} or {fail}
function callOf(st, answer) {
  if (!st.about) return st;
  const foton = fotonOf(answer);
  if (!foton) return st.none === 'fail' ? { fail: st.noneSays || 'no foton from the publish before it' } : { skip: true };
  return { ...st, args: st.args(foton), stdin: st.stdin ? st.stdin(foton) : undefined };
}

// call: one execFile of the step's program with its arguments (no shell); what it says goes to say as it comes.
// {code, stdout}: code 0, the exit code, or 127 when it could not be started.
function call(c, o) {
  return new Promise((resolve) => {
    const env = c.env ? c.env({ ...o.env }) : o.env;
    const child = (o.execFile || cp.execFile)(c.exe, c.args, { cwd: o.cwd, env, maxBuffer: 64 << 20 }, (err, stdout) => {
      if (err && typeof err.code !== 'number' && !err.signal) o.say(err.message + '\n');
      resolve({ code: !err ? 0 : typeof err.code === 'number' ? err.code : err.signal ? 1 : 127, stdout: String(stdout || '') });
    });
    if (o.onChild) o.onChild(child);
    if (child.stdout) child.stdout.on('data', (d) => o.say(d));
    if (child.stderr) child.stderr.on('data', (d) => o.say(d));
    if (child.stdin) { child.stdin.on('error', () => {}); child.stdin.end(c.stdin || ''); }
  });
}

// checkedIn: how many of the steps to publish were. '' when there are none, or only one (its own lines say it all).
const checkedIn = (steps, done) => {
  const all = steps.filter((x) => x.kind === 'publish').length;
  return all > 1 ? `${done} of ${all} steps checked in` : '';
};

// run: the steps one after the other. o: {cwd, env, say(text), onProgress({i, n, kind, cmd}), stopOnFailure,
// closed(), onChild(child), execFile}. {ok, code, at, n}: ok when every step that ran exited with 0; with
// stopOnFailure the first that did not ends it; 'publish': only a step that was not published does, since the steps
// after it rest on it.
async function run(steps, o) {
  const n = steps.filter((x) => x.kind !== 'comment').length;
  let answer = '', at = 0, failed = null, done = 0;
  for (const st of steps) {
    if (o.closed && o.closed()) return { ok: false, closed: true, at, n };
    if (st.kind === 'comment') { o.say(`$ ${st.text}\n`); continue; }
    at++;
    const c = callOf(st, answer);
    let code = 0;
    if (c.skip) o.say(`kton: ${st.what || st.kind} not run: the publish before it gave no foton\n`);
    else if (c.fail) { o.say(`kton: ${c.fail}\n`); code = 3; }
    else {
      const cmd = shown(c.exe, c.args);
      o.say(`$ ${cmd}${c.stdin ? ' <<\n' + c.stdin : '\n'}`);
      if (o.onProgress) o.onProgress({ i: at, n, kind: st.kind, cmd });
      const r = await call(c, o);
      if (st.kind === 'publish') {
        answer = r.code === 0 ? r.stdout.trim() : '';
        if (r.code === 0) done++;
        // the parent sent with the publish (parentStep, improve): the step is under its parent, but the claim was refused
        try { const j = JSON.parse(answer); if (j && j.parentStepError) o.say(`kton: the step is under its parent in improve, but the parent-step claim was not signed: ${j.parentStepError}\n`); }
        catch (e) { /* not JSON: nothing to read */ }
      }
      code = st.mayFail ? 0 : r.code;
    }
    if (code !== 0) {
      if (o.stopOnFailure === true || (o.stopOnFailure === 'publish' && st.kind === 'publish')) {
        const sum = checkedIn(steps, done);
        o.say(`kton: stopped, that line exited with ${code}${sum ? `; ${sum}` : ''}\n`);
        return { ok: false, code, at, n };
      }
      o.say(`kton: that line exited with ${code}\n`);
      failed = failed || { code, at };
    }
  }
  const sum = checkedIn(steps, done);
  o.say(failed ? `kton: not complete, see the lines that failed above${sum ? `; ${sum}` : ''}\n` : 'kton: done\n');
  return failed ? { ok: false, ...failed, n } : { ok: true, at, n };
}

module.exports = { run, call, callOf, fotonOf, shown };
