// A stand-in for the vscode module, for the node tests that load extension.js (not packed into the VSIX).
// What the extension shows, the terminals and webviews it opens, and its settings are kept for the test to read.
'use strict';
const Module = require('module');

function install() {
  const shown = { errors: [], warnings: [], infos: [] };
  const config = {};
  const terminals = [];
  const panels = [];
  class EventEmitter { constructor() { this.l = []; this.event = (f) => { this.l.push(f); return { dispose() {} }; }; } fire(x) { this.l.forEach((f) => f(x)); } }
  const stub = {
    workspace: { getConfiguration: () => ({ get: (k) => config[k] }), workspaceFolders: [], onDidChangeConfiguration: () => ({ dispose() {} }), getWorkspaceFolder: () => undefined },
    window: {
      showErrorMessage: async (m) => { shown.errors.push(m); },
      showWarningMessage: async (m) => { shown.warnings.push(m); return 'Run'; },
      showInformationMessage: async (m) => { shown.infos.push(m); },
      withProgress: (o, f) => f({ report() {} }),
      terminals,
      createTerminal: (o) => {
        const t = { name: o.name, creationOptions: o, sent: [], written: '', show() {}, sendText(x) { this.sent.push(x); }, dispose() {} };
        terminals.push(t);
        if (o.pty) { o.pty.onDidWrite((d) => { t.written += d; }); o.pty.open(); }
        return t;
      },
      createWebviewPanel: (type, title) => {
        const p = { type, title, messages: [], handlers: [], webview: null, reveal() {}, onDidDispose() {}, onDidChangeViewState() {} };
        p.webview = { html: '', cspSource: 'stub:', asWebviewUri: (u) => u, postMessage: (m) => { p.messages.push(m); return Promise.resolve(true); },
          onDidReceiveMessage: (f) => { p.handlers.push(f); return { dispose() {} }; } };
        panels.push(p);
        return p;
      },
    },
    Uri: { file: (f) => ({ fsPath: f, toString: () => f }), joinPath: (u, ...xs) => ({ fsPath: [u && u.fsPath, ...xs].join('/') }), parse: (u) => ({ toString: () => u }) },
    EventEmitter,
  };
  const vscode = new Proxy(stub, { get: (o, k) => (k in o ? o[k] : function () {}) });
  const load = Module._load;
  Module._load = function (req, ...rest) { return req === 'vscode' ? vscode : load.call(this, req, ...rest); };
  return { shown, config, terminals, panels };
}

module.exports = { install };
