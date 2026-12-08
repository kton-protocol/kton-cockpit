// A time column as an age in the generic rows block (D26): "now", "N min", "N h", "N d"; the local time and the value as given in the tooltip.
import { test } from "node:test";
import assert from "node:assert/strict";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Any = any;
const rows = (): Promise<Any> => import(pathToFileURL(join(process.cwd(), "media", "workbench", "viewers", "rows", "rows.js")).href);
const esc = (s: string) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c] as string);
const NOW = Date.parse("2026-12-08T14:00:00Z");
const ago = (ms: number) => new Date(NOW - ms).toISOString();
const MIN = 60_000;
const H = 60 * MIN;

test("ageOf: now under a minute, N min under an hour, N h under a day, then N d (no weeks), at the boundaries", async () => {
  const { ageOf } = await rows();
  const at = (ms: number) => ageOf(ago(ms), NOW);
  assert.deepEqual([0, 1, 59_999].map(at), ["now", "now", "now"]);
  assert.deepEqual([MIN, 45 * MIN, 59 * MIN + 59_999].map(at), ["1 min", "45 min", "59 min"]);
  assert.deepEqual([H, 3 * H, 24 * H - 1].map(at), ["1 h", "3 h", "23 h"]);
  assert.deepEqual([24 * H, 6 * 24 * H, 7 * 24 * H, 45 * 24 * H].map(at), ["1 d", "6 d", "7 d", "45 d"]);
});

test("ageOf: a time less than a minute ahead (another machine's clock) reads now; a minute or more ahead has no age", async () => {
  const { ageOf, AGE_SKEW_MS } = await rows();
  assert.equal(AGE_SKEW_MS, MIN);
  assert.deepEqual([1, 5_000, 59_999].map((ms) => ageOf(new Date(NOW + ms).toISOString(), NOW)), ["now", "now", "now"]);
  assert.equal(ageOf(new Date(NOW + MIN).toISOString(), NOW), "", "a minute ahead is a future time, shown as given");
});

test("ageOf: a future or unparseable value has no age (it is shown as given)", async () => {
  const { ageOf } = await rows();
  for (const v of [new Date(NOW + MIN).toISOString(), new Date(NOW + 5 * H).toISOString(), "soon", "3", "", "  ", "08.12.2026", undefined, null, 5]) assert.equal(ageOf(v, NOW), "", String(v));
  assert.equal(ageOf(" 2026-12-08T13:59:30Z ", NOW), "now", "a padded time reads");
});

test("ageTitle: the local time dd.mm.yyyy hh:mm, then the value as given", async () => {
  const { ageTitle } = await rows();
  const v = "2026-12-08T13:03:00Z";
  const d = new Date(Date.parse(v));
  const two = (n: number) => String(n).padStart(2, "0");
  assert.equal(ageTitle(v), `${two(d.getDate())}.${two(d.getMonth() + 1)}.${d.getFullYear()} ${two(d.getHours())}:${two(d.getMinutes())} · ${v}`);
  assert.match(ageTitle(v), /^\d\d\.\d\d\.2026 \d\d:\d\d · 2026-12-08T13:03:00Z$/);
});

async function draw(options: Record<string, unknown>, data: Array<Record<string, string>>, width = 0): Promise<string> {
  const m = await rows();
  const cols = [...new Set(data.flatMap((r) => Object.keys(r)))];
  const el: Any = { innerHTML: "", clientWidth: width, querySelectorAll: () => [], querySelector: () => null };
  m.mount(el, { use: { options, acts: [] }, kit: { esc }, request: async () => ({ head: { vars: cols }, results: { bindings: data.map((r) => Object.fromEntries(Object.entries(r).map(([k, v]) => [k, { value: v }]))) } }), intent: async () => ({}), setState: () => {} });
  await new Promise((r) => setTimeout(r, 10));
  return el.innerHTML as string;
}
const real = (ms: number) => new Date(Date.now() - ms).toISOString();

test("rows with age: the column is an age, right-aligned in tabular figures, its header too; the tooltip has the exact time; the query's order stays", async () => {
  const when1 = real(3 * H + MIN);
  const html = await draw({ age: ["when"], cols: ["title", "when"] }, [{ title: "old", when: when1 }, { title: "new", when: real(10 * MIN) }, { title: "odd", when: "soon" }]);
  assert.match(html, /<th scope="col" class="r wb-age" data-head="when">/);
  assert.match(html, /<td data-col="when" class="r wb-age" data-number data-age><span data-tip="\d\d\.\d\d\.\d{4} \d\d:\d\d · [^"]+">3 h<\/span><\/td>/);
  assert.ok(html.includes(`· ${when1}`), "the value as given is in the tooltip");
  assert.match(html, />10 min<\/span>/);
  assert.ok(html.indexOf("old") < html.indexOf("new") && html.indexOf("new") < html.indexOf("odd"), "the order is the query's");
  const odd = html.slice(html.indexOf("odd"));
  assert.match(odd, /<td data-col="when"[^>]*><span>soon<\/span>/, "an unparseable value is shown as given, with no age mark");
  assert.ok(!/data-age[^<]*><span[^>]*>soon/.test(html));
});

test("rows with age: without the option a time column is shown as it is", async () => {
  const when = real(3 * H);
  const html = await draw({ cols: ["title", "when"] }, [{ title: "a", when }]);
  assert.ok(html.includes(when) && !/data-age/.test(html) && !/wb-age/.test(html));
});

test("rows with age: line 2 and the details show the age too (it fits the tiers)", async () => {
  const html = await draw({ age: ["when"], cols: ["title"], line2: ["when|Waiting"], details: ["other|Other"] }, [{ title: "a", when: real(2 * H + MIN), other: "x" }], 700);
  assert.match(html, /<span class="l2l">Waiting<\/span> <span data-tip="[^"]+">2 h<\/span>/);
  const det = await draw({ age: ["when"], cols: ["title"], details: ["when|Waiting"] }, [{ title: "a", when: real(5 * 24 * H + H) }], 700);
  assert.match(det, /<dt>Waiting<\/dt><dd data-col="when" data-detail="when"><span data-tip="[^"]+">5 d<\/span><\/dd>/);
});
