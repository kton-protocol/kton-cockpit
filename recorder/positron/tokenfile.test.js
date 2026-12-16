// node recorder/positron/tokenfile.test.js
'use strict';
const assert = require('assert');
const path = require('path');
const t = require('./tokenfile');

const home = '/home/someone';
const none = () => false;
const only = (...files) => (f) => files.includes(f);

// the same file ktonwatch writes (ktonmcp.TokenFile): <user config folder>/kton-cockpit/mcp-token
assert.strictEqual(t.tokenFile({}, home, 'linux', none), path.join(home, '.config', 'kton-cockpit', 'mcp-token'));
assert.strictEqual(t.tokenFile({ XDG_CONFIG_HOME: '/cfg' }, home, 'linux', none), '/cfg/kton-cockpit/mcp-token');
assert.strictEqual(t.tokenFile({ XDG_CONFIG_HOME: 'rel' }, home, 'linux', none), path.join(home, '.config', 'kton-cockpit', 'mcp-token'), 'a relative XDG_CONFIG_HOME is not used, as in Go');
assert.strictEqual(t.tokenFile({}, home, 'darwin', none), path.join(home, 'Library', 'Application Support', 'kton-cockpit', 'mcp-token'));

// a person's existing token: the old file is read while the new one is not there
const old = path.join(home, '.config', 'kton', 'mcp-token');
const now = path.join(home, '.config', 'kton-cockpit', 'mcp-token');
assert.strictEqual(t.oldTokenFile(home), old);
assert.strictEqual(t.tokenFile({}, home, 'linux', only(old)), old, 'the old token still works');
assert.strictEqual(t.tokenFile({}, home, 'linux', only(old, now)), now, 'the new file wins');
assert.strictEqual(t.tokenFile({}, home, 'linux', only(now)), now);
// an empty or truncated old file is no token (ktonwatch makes a new one in the new place), as in Go
assert.strictEqual(t.tokenFile({}, home, 'linux', only(old), none), now, 'a short old file is not read');
{
  const fs = require('fs'), os = require('os');
  const d = fs.mkdtempSync(path.join(os.tmpdir(), 'tokenfile-'));
  const f = path.join(d, 'mcp-token');
  fs.writeFileSync(f, '\n');
  assert.strictEqual(t.holdsToken(f), false, 'an empty file holds no token');
  fs.writeFileSync(f, 'a'.repeat(31) + '\n');
  assert.strictEqual(t.holdsToken(f), false, '31 characters are no token');
  fs.writeFileSync(f, 'a'.repeat(32) + '\n');
  assert.strictEqual(t.holdsToken(f), true);
  assert.strictEqual(t.holdsToken(path.join(d, 'missing')), false);
  fs.rmSync(d, { recursive: true });
}

console.log('tokenfile ok');
