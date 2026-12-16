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

console.log('tokenfile ok');
