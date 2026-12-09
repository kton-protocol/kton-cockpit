// The block draws a run act's tooltip (the host sends it with the act): "Stops if this window closes." above the command line, or just the line.
import { test } from "node:test";
import assert from "node:assert/strict";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Any = any;
const esc = (s: string) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c] as string);

async function draw(acts: unknown[]): Promise<string> {
  const m: Any = await import(pathToFileURL(join(process.cwd(), "media", "workbench", "viewers/rows/rows.js")).href);
  const el: Any = { innerHTML: "", clientWidth: 0, querySelectorAll: () => [], querySelector: () => null };
  const rows = [{ t: { value: "x" } }];
  m.mount(el, { use: { options: { columns: ["t"] }, acts }, kit: { esc }, request: async () => ({ head: { vars: ["t"] }, results: { bindings: rows } }), intent: async () => ({}), setState: () => undefined });
  await new Promise((r) => setTimeout(r, 10));
  return el.innerHTML as string;
}

test("run act tooltip: the block's act button carries the tip the host sent, escaped, newline kept", async () => {
  const html = await draw([{ intent: "run", label: "Render", ray: "render", fields: {}, tip: "Stops if this window closes.\nCLI: cockpit workflow run render" }, { intent: "run", label: "Plain", ray: "plain", fields: {} }]);
  assert.match(html, /data-testid="act-run" data-tip="Stops if this window closes\.\nCLI: cockpit workflow run render">Render<\/button>/);
  assert.match(html, /data-testid="act-run">Plain<\/button>/, "no tip, no attribute");
  const escaped = await draw([{ intent: "run", label: "R", ray: "r", fields: {}, tip: 'CLI: cockpit workflow run r --bind "x=<y>"' }]);
  assert.match(escaped, /data-tip="CLI: cockpit workflow run r --bind &quot;x=&lt;y&gt;&quot;"/);
});
