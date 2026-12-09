// Artifact rows: a sha256 in any form a query answers, the row's result as nothing or one line, the image page without inline style.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { artifactImagePage } from "../src/ui/pages.js";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Any = any;
const rows = (): Promise<Any> => import(pathToFileURL(join(process.cwd(), "media", "workbench", "viewers", "rows", "rows.js")).href);
const esc = (s: string) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c] as string);
const HEX = "ab".repeat(32);
const value = (b: { value: string } | undefined) => b?.value ?? "";
const row = (sha: string, extra: Record<string, string> = {}) => Object.fromEntries(Object.entries({ run: "r1", name: "a.png", sha256: sha, ...extra }).map(([k, v]) => [k, { value: v }]));

test("artifactOf: a bare hex, sha256:<hex> and the IRI form all make sha256:<hex>; anything else gives no act", async () => {
  const m = await rows();
  const cols = m.artifactColumns([]);
  for (const v of [HEX, `sha256:${HEX}`, `https://kton.dev/o/${HEX}`, `  sha256:${HEX.toUpperCase()} `]) assert.equal(m.artifactOf(cols, row(v), value)?.sha256, `sha256:${HEX}`, v);
  for (const bad of ["", "sha256:abc", `sha256:https://kton.dev/o/${HEX}`, `https://example.org/o/${HEX}`, `${HEX}0`, "not a hash"]) assert.equal(m.artifactOf(cols, row(bad), value), null, bad);
  // the assertions and mapping refs take the same forms; a bad one leaves the ref out
  const a = m.artifactOf(cols, row(HEX, { assertionsName: "x/a.json", assertionsSha256: `https://kton.dev/o/${"cd".repeat(32)}`, mappingName: "x/m.json", mappingSha256: "nope" }), value);
  assert.deepEqual([a.assertions, a.mapping], [{ name: "x/a.json", sha256: `sha256:${"cd".repeat(32)}` }, undefined]);
});

test("openOutcome: a success says nothing; a refusal is one line 'Refused: <first clause>' with the full text; long text is cut", async () => {
  const m = await rows();
  assert.deepEqual(m.openOutcome({ result: { message: "Opened r1/a.png (sha256:aaaa, 12 bytes, hash checked)" } }), { line: "", full: "" });
  assert.deepEqual(m.openOutcome({ result: { message: "Shown a trace" } }), { line: "", full: "" });
  assert.deepEqual(m.openOutcome({ result: {} }), { line: "", full: "" });
  const full = "r1/a.png does not hash to sha256:aaaaaaaaaaaaaaaaaaa (it is sha256:bbbbbbbbbbbbbbbbbbb…): refused, nothing shown";
  assert.deepEqual(m.openOutcome({ result: { message: full } }), { line: "Refused: r1/a.png does not hash to sha256:aaaaaaaaaaaaaaaaaaa", full });
  assert.deepEqual(m.openOutcome({ refused: { why: "no artifacts folder" } }), { line: "Refused: no artifacts folder", full: "no artifacts folder" });
  assert.equal(m.openOutcome({ result: { message: "x".repeat(300) } }).line.length, "Refused: ".length + 60);
  assert.match(m.openOutcome({ result: { message: "not opened: unit is not a claim id" } }).line, /^Refused: unit is not a claim id$/);
});

async function mounted(answers: Array<Record<string, unknown>>) {
  const m = await rows();
  const handlers: Array<() => void> = [];
  const out: Any = { textContent: "", className: "kton-muted", attrs: {} as Record<string, string>, setAttribute(k: string, v: string) { this.attrs[k] = v; }, removeAttribute(k: string) { delete this.attrs[k]; } };
  const btn = { dataset: { rowArt: "0" }, disabled: false, addEventListener: (_: string, f: (e: Any) => void) => handlers.push(() => f({ stopPropagation: () => undefined })) };
  const el: Any = { innerHTML: "", clientWidth: 0, querySelectorAll: (q: string) => (q === "button[data-row-art]" ? [btn] : []), querySelector: (q: string) => (q === '[data-row-out="0"]' ? out : null) };
  let n = 0;
  m.mount(el, { use: { options: { openArtifact: [], cols: ["name"] }, acts: [] }, kit: { esc }, request: async () => ({ head: { vars: ["run", "name", "sha256"] }, results: { bindings: [{ run: { value: "r1" }, name: { value: "a.png" }, sha256: { value: `https://kton.dev/o/${HEX}` } }] } }), intent: async () => answers[n++], setState: () => {} });
  await new Promise((r) => setTimeout(r, 10));
  const click = async () => { handlers[0]?.(); await new Promise((r) => setTimeout(r, 5)); };
  return { el, out, click };
}

test("a mounted row: the IRI form of the hash opens; a success writes nothing; a refusal is one muted ellipsized line with its title; the next success clears it", async () => {
  const full = "r1/a.png does not hash to sha256:aaaaaaaaaaaaaaaaaaa (it is sha256:bbbbbbbbbbbbbbbbbbb…): refused, nothing shown";
  const { el, out, click } = await mounted([{ result: { message: "Opened r1/a.png" } }, { result: { message: full } }, { result: { message: "Opened r1/a.png" } }]);
  assert.match(el.innerHTML, /data-row-art="0"/, "an IRI-valued sha256 gets its act");
  await click();
  assert.deepEqual([out.textContent, out.attrs["title"]], ["", undefined], "a success adds nothing to the row");
  await click();
  assert.equal(out.textContent, "Refused: r1/a.png does not hash to sha256:aaaaaaaaaaaaaaaaaaa");
  assert.equal(out.attrs["title"], full);
  assert.equal(out.className, "kton-muted wb-refusal");
  assert.ok(!out.textContent.includes("\n"), "one line");
  await click();
  assert.deepEqual([out.textContent, out.attrs["title"], out.className], ["", undefined, "kton-muted"], "the next success clears it");
  const css = readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8");
  assert.match(css, /\.wb-refusal \{[^}]*overflow: hidden;[^}]*text-overflow: ellipsis;[^}]*white-space: nowrap;/);
});

test("artifact image page: no style attribute on the image or anywhere; its rule is in the nonce'd style block", () => {
  const html = artifactImagePage("a.png", "info", "image/png", "AAAA", "NONCE");
  assert.ok(!/ style=/.test(html), "no inline style");
  assert.match(html, /<img class="art-img" data-testid="artifact-image"/);
  const block = /<style nonce="NONCE">([\s\S]*?)<\/style>/.exec(html)?.[1] ?? "";
  assert.match(block, /img\.art-img\{max-width:100%;border:1px solid var\(--vscode-panel-border\)\}/);
  // the page module as a whole: no page builds a style= attribute (the CSP allows only the nonce'd block)
  const src = readFileSync(join(process.cwd(), "src", "ui", "pages.ts"), "utf8");
  assert.ok(!/<[a-z0-9]+[^>]* style=/.test(src), "no tag in pages.ts carries a style attribute");
});
