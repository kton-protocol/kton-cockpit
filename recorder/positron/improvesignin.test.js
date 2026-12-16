// node recorder/positron/improvesignin.test.js
'use strict';
const assert = require('assert');
const s = require('./improvesignin');

// the two lines of `cockpit-improve login --json`
assert.deepStrictEqual(s.parseLoginLine('{"verificationUri":"https://improve.example/device","userCode":"ABCD-EFGH","expiresIn":900}'),
  { kind: 'code', verificationUri: 'https://improve.example/device', userCode: 'ABCD-EFGH', expiresIn: 900 });
assert.deepStrictEqual(s.parseLoginLine('{"user":"u1","name":"Test Person","server":"https://improve.example","file":"/x/signin.json"}\r'),
  { kind: 'done', user: 'u1', name: 'Test Person', server: 'https://improve.example', file: '/x/signin.json' });
assert.strictEqual(s.parseLoginLine('waiting for the code to be confirmed …'), null, 'talk is no line of the contract');
assert.strictEqual(s.parseLoginLine('{"verificationUri":'), null, 'a partial line');
assert.strictEqual(s.parseLoginLine('{"server":"https://improve.example"}'), null, 'neither a code nor a person');
assert.strictEqual(s.parseLoginLine('null'), null);

// lines come in chunks: split at newlines, the rest at the end
{
  const got = [];
  const l = s.lines((x) => got.push(x));
  l.push('{"verificationUri":"u",'); l.push('"userCode":"C"}\r\n{"user"'); l.push(':"u1"}\nrest');
  assert.deepStrictEqual(got, ['{"verificationUri":"u","userCode":"C"}', '{"user":"u1"}']);
  l.end();
  assert.deepStrictEqual(got.slice(2), ['rest']);
  assert.strictEqual(s.parseLoginLine(got[0]).kind, 'code');
  assert.strictEqual(s.parseLoginLine(got[1]).kind, 'done');
}

assert.strictEqual(s.lastLine('a\nlogin: timed out after 15 min\n\n'), 'login: timed out after 15 min');
assert.strictEqual(s.lastLine(''), '');

// whoami: signed in, with and without expires
{
  const w = s.parseWhoami('{"server":"https://improve.example","signedIn":true,"user":"u1","name":"Test Person","expires":"2026-12-17T10:00:00Z","file":"/x","how":"login"}', 0, '');
  assert.strictEqual(w.state, 'signed-in');
  const st = s.statusOf(w);
  assert.deepStrictEqual([st.visible, st.signedIn, st.warning, st.text], [true, true, false, '$(account) improve: u1']);
  assert.match(st.tooltip, /https:\/\/improve\.example/);
  assert.match(st.tooltip, /Test Person \(u1\)/);
  assert.match(st.tooltip, /expires 2026-12-17T10:00:00Z/);
  assert.match(st.tooltip, /click to sign out$/);
}
{
  const w = s.parseWhoami('{"server":"https://improve.example","signedIn":true,"user":"u1","file":"/x","how":"login"}\n', 0, '');
  const st = s.statusOf(w);
  assert.strictEqual(w.expires, '');
  assert.doesNotMatch(st.tooltip, /expires/, 'no expires in the answer: none in the tooltip');
  assert.match(st.tooltip, /as u1\n/);
  assert.strictEqual(s.who(w), 'u1', 'no name: the user');
  assert.strictEqual(s.signedInText({ user: 'u1', name: 'Test Person', server: 'https://improve.example' }), 'Signed in to improve as Test Person (https://improve.example)');
  assert.strictEqual(s.signedInText({ user: 'u1', server: '' }), 'Signed in to improve as u1');
}
// whoami: not signed in (exit 1 with JSON)
{
  const w = s.parseWhoami('{"server":"https://improve.example","signedIn":false,"file":"/x","how":"login","error":"no sign-in kept for https://improve.example","fix":"cockpit-improve login"}', 1, '');
  assert.strictEqual(w.state, 'signed-out');
  const st = s.statusOf(w);
  assert.deepStrictEqual([st.visible, st.signedIn, st.warning, st.text], [true, false, true, '$(sign-in) Sign in to improve']);
  assert.match(st.tooltip, /Not signed in to improve at https:\/\/improve\.example/);
  assert.match(st.tooltip, /no sign-in kept/);
  assert.match(st.tooltip, /click to sign in$/);
}
// signedIn true but a failing exit is not trusted as signed in
assert.strictEqual(s.parseWhoami('{"server":"s","signedIn":true,"user":"u"}', 1, '').state, 'signed-out');
// an older cockpit-improve without whoami, or none at all: the entry stays hidden
{
  const old = s.parseWhoami('', 2, 'cockpit-improve: unknown command "whoami"\n');
  assert.strictEqual(old.state, 'unsupported');
  assert.match(old.error, /unknown command/);
  assert.strictEqual(s.statusOf(old).visible, false);
  const none = s.parseWhoami('', -2, '', Object.assign(new Error('spawn /x/cockpit-improve ENOENT'), { code: 'ENOENT' }));
  assert.strictEqual(none.state, 'missing');
  assert.strictEqual(s.statusOf(none).visible, false);
  const err = s.parseWhoami('', 1, 'panic: something\n');
  assert.strictEqual(err.state, 'error');
  assert.strictEqual(err.error, 'panic: something');
  assert.strictEqual(s.statusOf(err).visible, false);
}
// the code notification
assert.strictEqual(s.codeText({ userCode: 'ABCD-EFGH', expiresIn: 900 }, true),
  'kton: to sign in to improve, open the sign-in page and enter the code ABCD-EFGH (copied to the clipboard); it is valid for 15 min.');
assert.strictEqual(s.codeText({ userCode: 'C', expiresIn: 0 }, false), 'kton: to sign in to improve, open the sign-in page and enter the code C.');

// which binary runs an improve command: the cockpit with the improve module, else the separate binary
{
  const beta = ['recorder.record', 'improve.backend', 'improve.login', 'improve.publish.parent', 'improve.reproduce'];
  const c = s.improveCmd(beta, '/b/cockpit', '/b/cockpit-improve', ['login', '--json']);
  assert.deepStrictEqual([c.exe, c.args, c.label, c.prefix], ['/b/cockpit', ['improve', 'login', '--json'], 'cockpit improve', '"/b/cockpit" improve']);
  const old = s.improveCmd(['recorder.record'], '/b/cockpit', '/b/cockpit-improve', ['login', '--json']);
  assert.deepStrictEqual([old.exe, old.args, old.label, old.prefix], ['/b/cockpit-improve', ['login', '--json'], 'cockpit-improve', '"/b/cockpit-improve"']);
  assert.strictEqual(s.improveCmd([], '/b/cockpit', '/b/cockpit', ['plan']).exe, '/b/cockpit', 'an improve-mode repository keeps its configured cockpit');
  assert.strictEqual(s.improveCmd(undefined, '/b/cockpit', '/b/ci', ['x']).exe, '/b/ci', 'features unknown: the separate binary');
  const args = ['reproduce', '--json'];
  s.improveCmd(beta, '/b/cockpit', '/b/ci', args);
  assert.deepStrictEqual(args, ['reproduce', '--json'], 'the caller\'s args are not changed');
  // core verbs of the beta cockpit: plain `cockpit <verb>`; with the separate binary as before
  const say = s.improveCmd(beta, '/b/cockpit', '/b/cockpit-improve', ['say', '{}']);
  assert.deepStrictEqual([say.exe, say.args, say.label, say.prefix], ['/b/cockpit', ['say', '{}'], 'cockpit', '"/b/cockpit"']);
  const show = s.improveCmd(beta, '/b/cockpit', '/b/cockpit-improve', ['show', '127.0.0.1:1']);
  assert.deepStrictEqual([show.exe, show.args], ['/b/cockpit', ['show', '127.0.0.1:1']]);
  const oldSay = s.improveCmd([], '/b/cockpit', '/b/cockpit-improve', ['say', '{}']);
  assert.deepStrictEqual([oldSay.exe, oldSay.args, oldSay.prefix], ['/b/cockpit-improve', ['say', '{}'], '"/b/cockpit-improve"']);
  for (const m of ['publish', 'model-claims', 'plan', 'reproduce', 'whoami', 'logout']) {
    assert.deepStrictEqual(s.improveCmd(beta, '/b/cockpit', '/b/ci', [m]).args, ['improve', m], m + ' is a module command');
  }
  assert.strictEqual(s.signinSupported(beta), true);
  assert.strictEqual(s.signinSupported(['improve.backend']), false, 'the improve module without login: no entry');
  assert.strictEqual(s.signinSupported(['recorder.record']), null, 'no improve module: ask cockpit-improve whoami');
}

console.log('improvesignin: ok');
