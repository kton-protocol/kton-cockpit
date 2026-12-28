// The composition frame's page in a VS Code webview: kton-web's viewers/compose/ (frame.js, vendored) with
// a head the host builds and a CSP the host owns (C1.5 v3). The tenant page's own CSP meta is not used.
//
// - scripts: the nonce'd entry (frame.js) and the module imports it makes, which come from the webview's own
//   resource origin (the vendored kit and the viewer trees this host wrote after checking them); plus
//   'wasm-unsafe-eval' (Oxigraph, Go wasm profiles).
// - no network: connect-src 'none'; the bridge (acquireVsCodeApi) is the only way out.
// - img-src data: and blob: (diagram SVG as an <img>, product and content bytes); frame-src blob: (a product
//   PDF). styles only from the resource origin, never 'unsafe-inline' (the Mermaid frame, the one exception,
//   is not in this kton-web pin).

/** the keys of composition panels start with this, the entry (package/file) follows */
export const PANEL = "composition:";

export interface PageUris {
  /** webview.cspSource */
  readonly cspSource: string;
  /** the vendored viewers/compose/frame.js */
  readonly frame: string;
  /** the vendored base/style/compose.css */
  readonly css: string;
  /** the workbench's look (media/workbench/design): its stylesheet, loaded after compose.css, and the frame decorator */
  readonly design?: { readonly css: string; readonly js?: string };
  /** where the sandboxed Mermaid frame is served (H13: 127.0.0.1 through asExternalUri); none: no diagrams */
  readonly mermaidFrame?: string;
  /** the panel's key, kept by VS Code as the tab's state: a window reload brings the tab back with it (a package's view only) */
  readonly restoreKey?: string;
}

export function compositionCsp(nonce: string, cspSource: string, mermaidOrigin?: string): string {
  return [
    "default-src 'none'",
    `script-src 'nonce-${nonce}' ${cspSource} 'wasm-unsafe-eval'`,
    `style-src ${cspSource}`,
    `img-src ${cspSource} data: blob:`,
    `media-src ${cspSource}`,
    `frame-src blob:${mermaidOrigin ? ` ${mermaidOrigin}` : ""}`,
    "font-src 'none'",
    "connect-src 'none'",
    "form-action 'none'",
    "base-uri 'none'",
  ].join("; ");
}

const esc = (s: string) => s.replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c] as string);

/**
 * The key the page left as its tab's state, or undefined for anything else (the state comes back from VS Code's storage).
 */
export function restoredKey(state: unknown): string | undefined {
  const key = (state as { panel?: unknown } | null | undefined)?.panel;
  return typeof key === "string" && key.startsWith(PANEL) && key.length > PANEL.length ? key : undefined;
}

/** The page's bridge may be taken once: this takes it, leaves the key as the state, and hands the same bridge to the frame. */
const keepKey = (key: string): string => `(()=>{const a=acquireVsCodeApi();a.setState({panel:${JSON.stringify(key).replace(/</g, "\\u003c")}});globalThis.acquireVsCodeApi=()=>a})()`;

export function compositionPage(title: string, nonce: string, uris: PageUris): string {
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="${compositionCsp(nonce, uris.cspSource, uris.mermaidFrame ? new URL(uris.mermaidFrame).origin : undefined)}">${uris.mermaidFrame ? `\n<meta name="kton-mermaid-frame" content="${esc(uris.mermaidFrame)}">` : ""}
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${esc(title)}</title>
<link rel="stylesheet" href="${esc(uris.css)}">${uris.design ? `\n<link rel="stylesheet" href="${esc(uris.design.css)}">` : ""}
</head><body><div id="kton-root" data-settled="false">Waiting for the host…</div>
${uris.restoreKey ? `<script nonce="${nonce}">${keepKey(uris.restoreKey)}</script>\n` : ""}<script type="module" nonce="${nonce}" src="${esc(uris.frame)}"></script>${uris.design?.js ? `\n<script type="module" nonce="${nonce}" src="${esc(uris.design.js)}"></script>` : ""}</body></html>`;
}

/**
 * A leaf's CSP (a page viewer in its own frame: graph, render, feed). As the composition frame's, plus what a
 * page needs: its own <style> blocks by nonce, img-src/frame-src blob: for checked bytes (kton-web point d), and
 * connect-src limited to the webview's own resource origin, because the kernel wasm and its manifest are fetched
 * from the vendored kit (runtime/wasm/). No network: nothing else is reachable.
 */
export function leafCsp(nonce: string, cspSource: string): string {
  return [
    "default-src 'none'",
    `script-src 'nonce-${nonce}' ${cspSource} 'wasm-unsafe-eval'`,
    `style-src 'nonce-${nonce}' ${cspSource}`,
    `img-src ${cspSource} data: blob:`,
    `media-src ${cspSource}`,
    "frame-src blob:",
    "font-src 'none'",
    `connect-src ${cspSource}`,
    "form-action 'none'",
    `base-uri ${cspSource}`,
  ].join("; ");
}

/**
 * The viewer's own page (its index.html, vendored and tree-checked), with a head the host owns (C1.5): the
 * page's CSP metas are dropped, the host's is set, <base> points at the viewer's folder, and every <script> and
 * <style> gets the nonce. Inline event handlers are not made to work: the CSP refuses them.
 */
export function leafPage(html: string, nonce: string, cspSource: string, base: string): string {
  // the page never scrolls sideways (DESIGN principle 8): what the viewer parks off-canvas (a side panel slid out
  // by a transform) is clipped by the body instead of widening the frame's document
  const fit = `<style nonce="${nonce}">html{overflow:hidden}body{position:relative;overflow:clip;max-width:100%}</style>\n`;
  const head = `<meta http-equiv="Content-Security-Policy" content="${leafCsp(nonce, cspSource)}">\n<base href="${esc(base)}">\n${fit}`;
  return html
    .replace(/<meta[^>]+http-equiv=["']?Content-Security-Policy["']?[^>]*>/gi, "")
    .replace(/<base\b[^>]*>/gi, "")
    .replace(/<(script|style)\b(?![^>]*\bnonce=)/gi, `<$1 nonce="${nonce}"`)
    .replace(/<head([^>]*)>/i, (_m, a: string) => `<head${a}>\n${head}`);
}
