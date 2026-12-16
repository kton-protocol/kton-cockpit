// Addresses of ktonwatch as the browser or a webview sees them. In desktop VS Code / Positron
// vscode.env.asExternalUri gives a local address back unchanged; behind a proxy (code-server,
// remote setups) it gives the proxy's address for the port, e.g. http://host/proxy/8378/, and
// drops the path and query of what it was given. So only the origin is passed through it, and
// the viewer's own path, the page's path and its query are put back on afterwards.
'use strict';

// external: the address of `rest` (a path relative to the viewer, query included) under the
// viewer `viewer`, as the outside sees it. toExternal maps an address string to the external
// address string (a promise or a value).
async function external(toExternal, viewer, rest) {
  const v = new URL(viewer);
  const ext = new URL(String(await toExternal(v.origin + '/')));
  const base = ext.origin + ext.pathname.replace(/\/?$/, '/');
  return base + v.pathname.replace(/^\/+/, '').replace(/([^/])$/, '$1/') + String(rest || '').replace(/^\/+/, '');
}

// sep: what goes between `url` and one more query parameter: '?' when it has no query yet.
const sep = (url) => (!String(url).includes('?') ? '?' : /[?&]$/.test(String(url)) ? '' : '&');

module.exports = { external, sep };
