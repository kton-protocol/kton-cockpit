// improvesignin.js: the parts of "kton: Sign in to improve" that need no VS Code, tested by
// improvesignin.test.js. The sign-in itself is cockpit-improve's (`cockpit-improve login`): it keeps
// the person's improve sign-in in a store of its own and reads it by itself in every later command;
// this extension only runs it, shows the code and the link, and shows who is signed in. No token
// ever passes through here.
//
// The CLI contract:
//   cockpit-improve login [--server URL] --json   line 1 {verificationUri, userCode, expiresIn} as soon as the code
//                                                 exists, line 2 {user, name, server, file} when confirmed; exit 1 on
//                                                 failure or timeout
//   cockpit-improve logout [--server URL]         'signed out of <server>' or 'not signed in to <server>'
//   cockpit-improve whoami [--server URL] --json  exit 0 {server, signedIn: true, user, name, expires?, file, how};
//                                                 exit 1 {server, signedIn: false, file, how, error, fix}
'use strict';

// parseLoginLine: one line of `login --json`: the code to enter ({kind: 'code'}), the confirmed sign-in
// ({kind: 'done'}), or null for anything else (talk, a partial line)
function parseLoginLine(line) {
  let j;
  try { j = JSON.parse(String(line).trim()); } catch (e) { return null; }
  if (!j || typeof j !== 'object') return null;
  if (typeof j.verificationUri === 'string' && typeof j.userCode === 'string') {
    return { kind: 'code', verificationUri: j.verificationUri, userCode: j.userCode, expiresIn: Number(j.expiresIn) || 0 };
  }
  if (typeof j.user === 'string' && j.user) {
    return { kind: 'done', user: j.user, name: String(j.name || ''), server: String(j.server || ''), file: String(j.file || '') };
  }
  return null;
}

// lines: a splitter for a child's stdout; feed it chunks, it calls each with every complete line
function lines(each) {
  let buf = '';
  return {
    push(chunk) {
      buf += chunk;
      let k;
      while ((k = buf.indexOf('\n')) >= 0) { const l = buf.slice(0, k); buf = buf.slice(k + 1); each(l.replace(/\r$/, '')); }
    },
    end() { if (buf) { const l = buf; buf = ''; each(l); } },
  };
}

// lastLine: the last non-empty line of a command's output (what an error message shows)
const lastLine = (text) => String(text || '').trim().split('\n').map((l) => l.trim()).filter(Boolean).pop() || '';

// parseWhoami: what `whoami --json` said. state is 'signed-in', 'signed-out', 'missing' (no cockpit-improve
// at that path), 'unsupported' (an older cockpit-improve without whoami: no JSON answer) or 'error'.
function parseWhoami(stdout, code, stderr, spawnError) {
  if (spawnError && spawnError.code === 'ENOENT') return { state: 'missing', error: spawnError.message };
  let j = null;
  try { j = JSON.parse(String(stdout || '').trim()); } catch (e) { j = null; }
  if (!j || typeof j !== 'object' || typeof j.signedIn !== 'boolean') {
    const said = lastLine(stderr) || lastLine(stdout) || (spawnError && spawnError.message) || `exit ${code}`;
    if (/unknown (command|verb|subcommand)|no such command|not a command|usage:/i.test(`${stdout}\n${stderr}`)) return { state: 'unsupported', error: said };
    return { state: code === 0 ? 'unsupported' : 'error', error: said };
  }
  const base = { server: String(j.server || ''), file: String(j.file || ''), how: String(j.how || '') };
  if (j.signedIn && code === 0) {
    return Object.assign(base, { state: 'signed-in', user: String(j.user || ''), name: String(j.name || ''), expires: j.expires ? String(j.expires) : '' });
  }
  return Object.assign(base, { state: 'signed-out', error: String(j.error || ''), fix: String(j.fix || '') });
}

// who: how a signed-in person is named in messages and the status bar
const who = (w) => (w && (w.name || w.user)) || '';

// statusOf: the status bar entry for a whoami answer: {visible, text, tooltip, warning, signedIn}.
// Hidden when there is nothing to say (no cockpit-improve, an older one, or an error that says nothing).
function statusOf(w) {
  if (!w || (w.state !== 'signed-in' && w.state !== 'signed-out')) return { visible: false };
  if (w.state === 'signed-in') {
    const tip = [`Signed in to improve${w.server ? ' at ' + w.server : ''}`];
    if (w.name) tip.push(`as ${w.name}${w.user && w.user !== w.name ? ' (' + w.user + ')' : ''}`);
    else if (w.user) tip.push(`as ${w.user}`);
    if (w.expires) tip.push(`expires ${w.expires}`);
    tip.push('click to sign out');
    return { visible: true, signedIn: true, warning: false, text: `$(account) improve: ${w.user || w.name}`, tooltip: tip.join('\n') };
  }
  const tip = [`Not signed in to improve${w.server ? ' at ' + w.server : ''}`];
  if (w.error) tip.push(w.error);
  tip.push('click to sign in');
  return { visible: true, signedIn: false, warning: true, text: '$(sign-in) Sign in to improve', tooltip: tip.join('\n') };
}

// signedInText: the message after a confirmed sign-in
const signedInText = (d) => `Signed in to improve as ${who(d) || 'you'}${d && d.server ? ' (' + d.server + ')' : ''}`;

// codeText: the notification that carries the code
const codeText = (c, copied) => `kton: to sign in to improve, open the sign-in page and enter the code ${c.userCode}` +
  (copied ? ' (copied to the clipboard)' : '') + (c.expiresIn ? `; it is valid for ${Math.max(1, Math.round(c.expiresIn / 60))} min.` : '.');

// improveCmd: how to run one command the separate improve binary (cockpit-improve) has. A cockpit built with the
// improve module (its `version --json` features list improve.backend) has the module's own commands as
// `cockpit improve <cmd>` and the core verbs (say, show, ask, doctor …) as plain `cockpit <verb>`, reading improve
// repositories itself; otherwise the separate binary runs it (cockpit-improve, or the configured cockpit for an
// improve-mode repository, as before), args unchanged. args[0] is the command.
// {exe, args, label, prefix}: label names it for a person; prefix starts a bash line (prefix + ' ' + the rest).
const MODULE_COMMANDS = new Set(['setup', 'login', 'logout', 'whoami', 'reproduce', 'reconfigure', 'tree', 'rebuild', 'document',
  'publish', 'publish-executed', 'model-claims', 'rename-identity', 'plan']);
function improveCmd(features, cockpit, fallback, args) {
  if (!(features || []).includes('improve.backend')) return { exe: fallback, args: [...args], label: base(fallback), prefix: JSON.stringify(fallback) };
  if (MODULE_COMMANDS.has(args[0])) return { exe: cockpit, args: ['improve', ...args], label: 'cockpit improve', prefix: `${JSON.stringify(cockpit)} improve` };
  return { exe: cockpit, args: [...args], label: 'cockpit', prefix: JSON.stringify(cockpit) }; // a core verb
}
const base = (p) => String(p).split('/').pop();
// signinSupported: a cockpit with the improve module signs in only when it lists improve.login; null: no
// improve module in the cockpit, ask the separate binary (its whoami answers)
function signinSupported(features) {
  const f = features || [];
  return f.includes('improve.backend') ? f.includes('improve.login') : null;
}

module.exports = { MODULE_COMMANDS, improveCmd, signinSupported, parseLoginLine, lines, lastLine, parseWhoami, who, statusOf, signedInText, codeText };
