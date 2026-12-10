// The jobs block (media/workbench/viewers/jobs): the markup for a model and what the person picked: marks and words, the badge, the path line at a narrow
// width, the filter, the empty state, the detail with and without a result, escaping. Layout (narrow/wide) is CSS and is checked in the e2e.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { jobsFixture } from "./jobs-fixture.js";
import { jobsModel, type JobsModel } from "../src/jobs/model.js";
import type { RunRow } from "../src/jobs/tree.js";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Any = any;
const viewer = (): Promise<Any> => import(pathToFileURL(join(process.cwd(), "media", "workbench", "viewers", "jobs", "jobs.js")).href);
const esc = (s: unknown) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c] as string);
const NOW = Date.parse("2026-12-10T12:00:00Z");
const ORIGIN = { kind: "act", package: "p1", composition: "c1", part: "a", act: "render", identity: "qa" };
const HEX = "b".repeat(64);
const run = (id: string, state: string, extra: Record<string, unknown> = {}): RunRow => ({ id, state, origin: ORIGIN, start: "2026-12-10T11:58:00Z", ...extra }) as RunRow;
const model = (runs: RunRow[], options: Record<string, unknown> = { root: "p1/c1" }): JobsModel => jobsModel({ loaded: jobsFixture(), runs, options, defaultRoot: "p1/c1", now: NOW, me: "qa", mine: () => true }) as JobsModel;
const st = (over: Record<string, unknown> = {}) => ({ node: null, job: null, kinds: null, unfolded: false, filterOpen: false, ...over });

test("every state is a mark and a word, never colour alone", async () => {
  const v = await viewer();
  const all = ["running", "queued", "done", "failed", "cancelled", "waiting"].map((s) => v.mark(s));
  assert.ok(all.every((m: string) => /^<svg class="jobs-mark jobs-mark-\w+"/.test(m) && m.includes('aria-hidden="true"')), "an inline icon (the webview has no icon font), hidden from a reader because the word follows");
  const m = model([run("r1", "running"), run("r2", "failed", { error: "x" }), run("r3", "queued"), run("r4", "cancelled", { error: "window closed" }), run("r5", "succeeded")]);
  const out = v.html(m, st({ node: m.nodes.find((n) => n.name === "a")?.id }), {}, esc).html as string;
  for (const [state, word] of [["running", "running"], ["failed", "failed"], ["queued", "queued"], ["cancelled", "cancelled"], ["done", "done"]]) {
    assert.match(out, new RegExp(`data-state="${state}"[^>]*><span class="jobs-l1"><svg class="jobs-mark jobs-mark-${state}"[^>]*>.*?</svg><span class="jobs-state">${word}</span>`), `${state}: the mark, then the word`);
  }
});

test("the tree: a badge with the mark, count and word on a node with jobs; nothing on one without; the picked node is marked", async () => {
  const v = await viewer();
  const m = model([run("r1", "failed", { error: "x" }), run("r2", "running")]);
  const a = m.nodes.find((n) => n.name === "a")?.id;
  const out = v.html(m, st({ node: a }), {}, esc).html as string;
  assert.match(out, /data-node="[^"]*\/a"[^>]*><span class="jobs-name">a<\/span><span class="jobs-badge" data-testid="jobs-badge" data-state="failed"[^>]*>.*?<span class="jobs-count">1<\/span><span class="jobs-word">failed<\/span>/s);
  const b = /data-node="[^"]*\/b"[^>]*>.*?<\/button>/s.exec(out)?.[0] ?? "";
  assert.ok(b && !b.includes("jobs-badge"), "a node with no jobs has no badge");
  assert.match(out, /class="jobs-node picked"[^>]*data-node="[^"]*\/a"|data-node="[^"]*\/a"[^>]*aria-current="true"/);
  assert.match(out, /<p class="jobs-header" data-testid="jobs-header">1 failed · 1 running<\/p>/);
});

test("narrow: a picked node folds the tree into the path line 'c1 › a ▾' (a click unfolds it); nothing picked has no path line", async () => {
  const v = await viewer();
  const m = model([run("r1", "running")]);
  const none = v.html(m, st(), {}, esc).html as string;
  assert.ok(!none.includes("jobs-pathline") && !none.includes(" data-picked"), "nothing picked: the tree, no path line");
  const picked = v.html(m, st({ node: m.nodes.find((n) => n.name === "a")?.id }), {}, esc).html as string;
  assert.match(picked, /<button type="button" class="jobs-pathline ghost" data-testid="jobs-path" aria-expanded="false">c1 › a <span aria-hidden="true">▾<\/span><\/button>/);
  assert.match(picked, /<section class="jobs" data-jobs data-testid="jobs-block" data-picked>/);
  const unfolded = v.html(m, st({ node: m.nodes.find((n) => n.name === "a")?.id, unfolded: true }), {}, esc).html as string;
  assert.match(unfolded, /data-picked data-unfolded/);
  assert.match(unfolded, /aria-expanded="true">c1 › a <span aria-hidden="true">▴/);
});

test("the list row: line 1 is state, when and target; line 2 is who, with a muted '· other window'", async () => {
  const v = await viewer();
  const m = model([run("r1", "running")]);
  const mine = v.html(m, st(), {}, esc).html as string;
  assert.match(mine, /<span class="jobs-l1">.*?<span class="jobs-state">running<\/span><span class="jobs-when">2 min<\/span><span class="jobs-target">Render<\/span><\/span><span class="jobs-l2">by qa<\/span>/s);
  assert.ok(!mine.includes("other window"));
  const other = jobsModel({ loaded: jobsFixture(), runs: [run("r1", "running")], options: { root: "p1/c1" }, defaultRoot: "p1/c1", now: NOW, me: "qa", mine: () => false }) as JobsModel;
  assert.match(v.html(other, st(), {}, esc).html as string, /by qa <span class="kton-muted">· other window<\/span>/);
});

test("a cancelled or failed job's reason is on line 2 (and in the tooltip), never in line 1", async () => {
  const v = await viewer();
  const m = model([run("r1", "cancelled", { error: "the serve connection ended" })]);
  const out = v.html(m, st(), {}, esc).html as string;
  assert.match(out, /<span class="jobs-state">cancelled<\/span>/, "line 1 says only the word");
  assert.match(out, /<span class="jobs-l2">by qa <span class="kton-muted">· other window<\/span>|<span class="jobs-l2">by qa · <span class="kton-muted">the serve connection ended<\/span><\/span>/);
  assert.match(out, /title="cancelled: the serve connection ended · 2 min · Render · by qa · the serve connection ended"/);
});

test("the list of a node holds its jobs and those below it; another node's are not in it", async () => {
  const v = await viewer();
  const m = model([run("r1", "running"), run("r2", "running", { origin: { ...ORIGIN, part: "b" } })]);
  const rows = (node: string | undefined) => (v.html(m, st({ node }), {}, esc).html.match(/data-testid="jobs-row"/g) ?? []).length;
  assert.equal(rows(undefined), 2);
  assert.equal(rows(m.nodes.find((n) => n.name === "a")?.id), 1);
});

test("the kinds filter: a Filter button and a box per kind; a kind switched off hides its jobs", async () => {
  const v = await viewer();
  const m = model([run("r1", "running")]);
  const out = v.html(m, st(), {}, esc).html as string;
  assert.match(out, /data-testid="jobs-filter-btn" aria-expanded="false">Filter<\/button>/);
  assert.match(out, /<input type="checkbox" data-kind="ray" checked> Runs/);
  assert.match(out, /<input type="checkbox" data-kind="request" checked> Requests/);
  const off = v.html(m, st({ kinds: ["request"], filterOpen: true }), {}, esc).html as string;
  assert.ok(!off.includes('data-testid="jobs-row"'), "no run is listed with only requests on");
  assert.match(off, /class="jobs-filter open"/);
  assert.match(off, /No jobs from here yet\./);
});

test("empty: 'No jobs from here yet.' and the node's acts as buttons, the first primary, the rest secondary; no counts", async () => {
  const v = await viewer();
  const m = model([]);
  const node = m.nodes.find((n) => n.acts.length >= 2);
  const out = v.html(m, st({ node: node?.id }), {}, esc).html as string;
  assert.match(out, /<p class="jobs-none-text">No jobs from here yet\.<\/p>/);
  assert.match(out, /<button type="button" class="btn primary" data-testid="jobs-act" data-act="0">/);
  assert.match(out, /<button type="button" class="btn secondary" data-testid="jobs-act" data-act="1">/);
  assert.ok(!/jobs-badge/.test(out) && !/\b0 (running|failed)/.test(out), "nothing for a node without jobs, no zero counts");
  assert.match(v.html(m, st({ node: node?.id }), { emptyText: "Nothing runs here." }, esc).html, /Nothing runs here\./);
});

test("the detail: the answer first, the run id chip, started when and by whom, the act, request → answer links, the one primary 'Open result' only with a result, the CLI footer", async () => {
  const v = await viewer();
  const m = model([run("run-20261210T115800Z-1a2b3c4d5e6f7a8b", "failed", { error: "boom", steps: ["a", "b", "c"], stepCount: 5, result: `sha256:${HEX}` })]);
  const id = m.jobs[0]?.id;
  const out = v.html(m, st({ job: id }), {}, esc).html as string;
  const at = (s: string) => out.indexOf(s);
  assert.match(out, /data-testid="jobs-answer"><svg[^>]*>.*?<\/svg> Render · failed at step 3 of 5: boom<\/p>/s);
  assert.ok(at("jobs-answer") < at("jobs-run-id") && at("jobs-run-id") < at("jobs-open-result") && at("jobs-open-result") < at("jobs-cli"), "answer, chip, result, CLI");
  assert.match(out, /<code class="jobs-chip" data-testid="jobs-run-id" title="run-20261210T115800Z-1a2b3c4d5e6f7a8b">5e6f7a8b<\/code>/);
  assert.match(out, /started \d\d:\d\d \(2 min ago\) by qa · act render/);
  assert.match(out, /<button type="button" class="btn primary" data-testid="jobs-open-result" data-claim="sha256:b{64}">Open result<\/button>/);
  assert.match(out, /CLI: cockpit run status run-20261210T115800Z-1a2b3c4d5e6f7a8b/);
  assert.match(out, /data-testid="jobs-back">&lt; Back<\/button>/);
  assert.ok(!out.includes("jobs-links"), "no request: no links");
  const bare = model([run("run-x", "running")]);
  const none = v.html(bare, st({ job: bare.jobs[0]?.id }), {}, esc).html as string;
  assert.ok(!none.includes("Open result"), "no result: no button");
  assert.equal((out.match(/class="btn primary"/g) ?? []).length, 1, "one primary");
});

test("the detail of a request job: request → answer as Claim-page links", async () => {
  const v = await viewer();
  const m = model([run("run-x", "succeeded")]);
  const job = { ...m.jobs[0], request: `sha256:${"c".repeat(64)}`, answered: `sha256:${"d".repeat(64)}` };
  const withLinks = { ...m, jobs: [job] };
  const out = v.html(withLinks, st({ job: job.id }), {}, esc).html as string;
  assert.match(out, /data-claim="sha256:c{64}">Request cccccccc<\/button> → <button[^>]*data-claim="sha256:d{64}">Answer dddddddd<\/button>/);
});

test("escaping: a name, a reason, a target and a title with markup are text", async () => {
  const v = await viewer();
  const m = model([run("r1", "failed", { error: '<img src=x onerror="alert(1)">' })]);
  const nasty = { ...m, title: "<b>t</b>", nodes: m.nodes.map((n) => (n.name === "a" ? { ...n, name: "<i>a</i>" } : n)), jobs: m.jobs.map((j) => ({ ...j, target: "<script>x</script>" })) };
  const out = v.html(nasty, st({ job: nasty.jobs[0]?.id }), { title: "<u>T</u>" }, esc).html as string;
  assert.ok(!out.includes("<img") && !out.includes("<script>") && !out.includes("<i>a") && !out.includes("<u>T"), "nothing from data becomes markup");
  assert.ok(out.includes("&lt;img src=x onerror=&quot;alert(1)&quot;&gt;"), "the reason is shown as text");
  assert.ok(out.includes("&lt;script&gt;x&lt;/script&gt;"));
});

test("mount: a model that is not ok says why; the viewer reads only options.jobs; the markup has no style attribute (the CSP blocks it)", async () => {
  const v = await viewer();
  const el: Any = { innerHTML: "", querySelectorAll: () => [], querySelector: () => null };
  v.mount(el, { kit: { esc }, use: { key: "u1", options: { jobs: { ok: false, why: "no admitted package x" } } }, intent: async () => ({}) });
  assert.match(el.innerHTML, /No jobs view: no admitted package x\./);
  const m = model([run("r1", "running")]);
  v.mount(el, { kit: { esc }, use: { key: "u2", options: { jobs: m } }, intent: async () => ({}) });
  assert.match(el.innerHTML, /data-testid="jobs-block"/);
  assert.ok(!/\sstyle=/.test(el.innerHTML), "no inline style");
  const source = readFileSync(join(process.cwd(), "media", "workbench", "viewers", "jobs", "jobs.js"), "utf8");
  assert.ok(!/\.style\.|style=|eval\(|new Function/.test(source), "the viewer sets no style and runs no string");
});
