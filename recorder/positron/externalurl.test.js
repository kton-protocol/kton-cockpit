// node recorder/positron/externalurl.test.js
'use strict';
const assert = require('assert');
const { external, sep } = require('./externalurl');

const same = (u) => u; // desktop VS Code / Positron: a local address comes back unchanged
// a proxy that keeps only the port, as code-server does: path and query are lost
const proxy = (u) => { const x = new URL(u); return `http://127.0.0.1:8080/proxy/${x.port}/`; };
const proxyNoSlash = (u) => `https://ide.example/proxy/${new URL(u).port}`;
const page = 'web/viewers/graph/?graph=..%2Fkton%2Fgraph.json&focus=sha256%3Aab';

(async () => {
  assert.strictEqual(await external(same, 'http://127.0.0.1:8378/', page), 'http://127.0.0.1:8378/' + page);
  assert.strictEqual(await external(same, 'http://127.0.0.1:8378', page), 'http://127.0.0.1:8378/' + page);
  assert.strictEqual(await external(same, 'http://127.0.0.1:8378/', ''), 'http://127.0.0.1:8378/');
  assert.strictEqual(await external(proxy, 'http://127.0.0.1:8397/', page), 'http://127.0.0.1:8080/proxy/8397/' + page);
  assert.strictEqual(await external(proxy, 'http://127.0.0.1:8397/', ''), 'http://127.0.0.1:8080/proxy/8397/');
  assert.strictEqual(await external(proxyNoSlash, 'http://127.0.0.1:8397/', '/api/x?a=1'), 'https://ide.example/proxy/8397/api/x?a=1');
  // a viewer under a path of its own keeps it, in front of the page
  assert.strictEqual(await external(proxy, 'http://127.0.0.1:8397/watch', page), 'http://127.0.0.1:8080/proxy/8397/watch/' + page);
  assert.strictEqual(await external(same, 'http://127.0.0.1:8397/watch/', page), 'http://127.0.0.1:8397/watch/' + page);
  // only the origin is handed to asExternalUri
  const seen = [];
  await external((u) => { seen.push(u); return Promise.resolve(u); }, 'http://127.0.0.1:8397/watch/', page);
  assert.deepStrictEqual(seen, ['http://127.0.0.1:8397/']);

  assert.strictEqual(sep('http://h/proxy/8397/'), '?');
  assert.strictEqual(sep('http://h/web/viewers/graph/?a=1'), '&');
  assert.strictEqual(sep('http://h/web/viewers/graph/?'), '');
  assert.strictEqual(sep('http://h/web/viewers/graph/?a=1&'), '');
  console.log('ok externalurl');
})().catch((e) => { console.error(e); process.exit(1); });
