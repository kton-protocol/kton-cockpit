// The Decisions view (yardstick point 9): the decisions waiting for this person with a count badge; each expands to its
// options, the recommended one starred. A click on an option opens the one person sign dialog, titled
// `Sign: <option> on <decision>`, with an optional note field in that same dialog; Sign signs, Escape or Cancel signs
// nothing; a click never signs by itself. Reject and Answer differently are acts on the decision, and Open the lane's
// session opens the proposer's lane (lane@1's lane query by the signer's key id), only where it has a Sessions row; else a
// muted row says the signer has no session here. Nothing is guessed from the area.
import { takenPage } from "../src/ui/archive.js";
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { Workbench, DEFAULT_CONFIG, CMD, noteFieldOf, optionOutcome, valueLabels } from "../src/ui/controller.js";
import type { Control } from "../src/packages/model.js";
import { outcomeHtml } from "../src/ui/claim.js";
import { Scheduler, type Clock } from "../src/poll.js";
import type { AskRequest, Outcome, QueryInfo, SayRequest, SayResult, TemplateInfo, Transport } from "../src/transport/port.js";
import type { TreeNode, UiHost } from "../src/ui/host.js";
import type { SignView } from "../src/ui/pages.js";
import { CANCEL_FOCUS_JS, decisionPage, signDialogPage } from "../src/ui/pages.js";
import type { WindowIdentity } from "../src/identity.js";
import type { UiListing } from "../src/packages/listing.js";
import { listed, reader, type Fixture } from "./pkg-helpers.js";
import { workbenchCommands } from "../src/ui/commands.js";
import { decisionsViewNodes } from "../src/ui/decisions-view.js";
import { TreeRedraw } from "../src/ui/redraw-guard.js";

const HEX = (c: string) => c.repeat(64);
const iri = (c: string) => `https://kton.dev/o/${HEX(c)}`;
const P1 = iri("1");
const P2 = iri("2");
const T1 = iri("5");
const PKID = "1111222233334444";
const AKID = "aaaabbbbccccdddd";
const ACCEPT = "https://schema.org/AcceptAction";
const REJECT = "https://schema.org/RejectAction";
const MODIFIED = "https://kton.dev/v/decisions/Modified";
const PROPOSES = "https://kton.dev/v/decisions/proposes";
const OPTIONS = JSON.stringify([{ id: "a", label: "Build 39", consequence: "the tested build" }, { id: "b", label: "Build 41", consequence: "newer, untested" }]);
const identity: WindowIdentity = { hintName: "qa-decider", person: { role: "person", keyName: "qa-decider", keyId: PKID }, agent: { role: "agent", keyName: "qa-decider-agent", keyId: AKID } };
const manualClock: Clock = { now: () => 0, setTimeout: () => 0, clearTimeout: () => undefined };

/** decisions@1's templates as the cockpit lists them */
const DECISIONS_TEMPLATES: TemplateInfo[] = [
  { name: "proposes", package: "decisions", predicate: PROPOSES, fields: { title: { type: "string", required: true }, text: { type: "string", required: true }, why: { type: "string", required: true }, options: { type: "string", required: true }, recommended: { type: "string" }, decider: { type: "string" }, fullText: { type: "string" } } },
  { name: "decides", package: "decisions", predicate: "https://kton.dev/v/decisions/decides", answers: "proposes", fields: { outcome: { type: "enum", required: true, values: [ACCEPT, REJECT, MODIFIED] }, choice: { type: "string" }, text: { type: "string" }, via: { type: "string" }, thread: { type: "ref" } } },
  { name: "withdraws", package: "decisions", predicate: "https://kton.dev/v/decisions/withdraws", answers: "proposes", fields: { text: { type: "string" }, thread: { type: "ref" } } },
];
const QUERIES: QueryInfo[] = [
  { name: "proposals", parameters: [], package: "decisions" },
  { name: "decides", parameters: [], package: "decisions" },
  { name: "messages", parameters: [], package: "threads" },
  { name: "answers", parameters: [], package: "threads" },
  { name: "routes", parameters: [], package: "lane" },
  { name: "lane", parameters: [], package: "lane" },
];
/** the proposers' key ids: P1 is signed by K1, P2 by K2 */
const K1 = "cccc000011112222";
const K2 = "dddd000011112222";
const PROPOSALS = [
  { msg: P1, thread: T1, area: "qa", title: "Which build?", text: "Two candidates", why: "a release", options: OPTIONS, recommended: "a", from: "qa-requestor-claims", fromTier: "self", s: `https://kton.dev/agent/${K1}`, when: "2026-12-15T10:00:00Z" },
  // no option list: shown without options, never with invented ones
  { msg: P2, thread: iri("6"), area: "ops", title: "What next?", text: "Open question", why: "w", options: "", from: "ops-requestor-claims", fromTier: "self", s: `https://kton.dev/agent/${K2}`, when: "2026-12-15T11:00:00Z" },
];

/** decisions@1 (its controls and templates) and a lane package that brings the routes and lane queries */
function packages(lane = true, member = false, thread = false, edit?: (path: string, b: Buffer) => Buffer, lanes = false): Fixture[] {
  const dir = mkdtempSync(join(tmpdir(), "lane-"));
  mkdirSync(join(dir, "queries"));
  writeFileSync(join(dir, "queries", "routes.rq"), "SELECT ?lane ?session WHERE { }");
  writeFileSync(join(dir, "queries", "lane.rq"), "SELECT ?lane ?session ?state WHERE { }");
  if (lanes) writeFileSync(join(dir, "queries", "lanes.rq"), "SELECT ?lane ?session ?key ?areas ?state WHERE { }");
  // member@1 revision 2: its keys query (PERSON bound)
  const mdir = mkdtempSync(join(tmpdir(), "member-"));
  mkdirSync(join(mdir, "queries"));
  writeFileSync(join(mdir, "queries", "keys.rq"), "SELECT ?person ?key ?keyid ?via ?tier ?by ?note ?when ?link ?back WHERE { }");
  try {
    const decisions = listed(join(process.cwd(), "test", "fixtures", "neutral", "decisions"), "decisions", "1", edit);
    const out = lane ? [decisions, listed(dir, "lane")] : [decisions];
    if (member) out.push(listed(mdir, "member"));
    if (thread) {
      // a threads package whose thread query the dialog's reference check asks
      const td = mkdtempSync(join(tmpdir(), "thread-"));
      mkdirSync(join(td, "queries"));
      writeFileSync(join(td, "queries", "thread.rq"), "SELECT ?c WHERE { }");
      out.push(listed(td, "threads"));
      rmSync(td, { recursive: true, force: true });
    }
    return out;
  } finally {
    rmSync(dir, { recursive: true, force: true });
    rmSync(mdir, { recursive: true, force: true });
  }
}

/** a cockpit: named queries answer from `rows`; `routes` maps an area to sessions (AREA bound), `byKey` a key id to sessions (KEY bound) */
function cockpit(o: { routes?: Record<string, string[]>; byKey?: Record<string, string[]>; closed?: string[]; proposals?: Array<Record<string, string>>; decides?: Array<Record<string, string>>; decided?: Array<Record<string, string>>; decidedFrom?: Record<string, Array<Record<string, string>>>; queries?: QueryInfo[]; noLane?: boolean; /** the lane package brings its lanes query too, with these rows */ lanes?: Array<Record<string, string>>; messages?: Array<Record<string, string>>; personKeys?: Record<string, Array<Record<string, string>>> | "fail"; threadNeverAnswers?: boolean; templates?: TemplateInfo[]; edit?: (path: string, b: Buffer) => Buffer } = {}) {
  const state = { says: [] as SayRequest[], asked: [] as string[], keysBound: [] as string[] };
  const fx = packages(!o.noLane, o.personKeys !== undefined, o.threadNeverAnswers, o.edit, o.lanes !== undefined);
  const TEMPLATES = o.templates ?? DECISIONS_TEMPLATES;
  const rows: Record<string, Array<Record<string, string>>> = { proposals: (o.proposals ?? PROPOSALS).map((r) => ({ type: PROPOSES, ...r })), decides: o.decides ?? [], decided: o.decided ?? [], messages: o.messages ?? [], ...Object.fromEntries(Object.entries(o.decidedFrom ?? {}).map(([pkg, r]) => [`${pkg}/decided`, r])) };
  const no = (): never => {
    throw new Error("not used");
  };
  const t = {
    ask: async (req: AskRequest) => {
      if (req.name !== undefined) state.asked.push(req.name);
      const r = req.name !== undefined ? (rows[req.name] ?? []) : [];
      if (req.name === "keys") {
        const v = String(req.bindTerms?.["PERSON"]?.value ?? req.bind?.["PERSON"] ?? "");
        state.keysBound.push(v);
        if (o.personKeys === "fail" || o.personKeys === undefined) return { ok: false, refusal: { reason: "the index is busy", code: "store.busy" } };
        const vars = ["person", "key", "keyid", "via", "tier", "by", "note", "when", "link", "back"];
        const bindings = (o.personKeys[v] ?? []).map((r) => Object.fromEntries(Object.entries(r).map(([k, x]) => [k, { type: k === "person" || k === "key" || k === "link" || k === "back" ? "uri" : "literal", value: x }])));
        return { ok: true, value: { query: "sparql", ref: "", raw: "", sparql: { results: { head: { vars }, results: { bindings } } } } };
      }
      // the thread query of a cockpit that does not answer (the parity window waited 13 s for it)
      if (req.name === "thread" && o.threadNeverAnswers) return new Promise(() => undefined);
      if (req.name === "lanes") {
        const vars = ["lane", "session", "key", "areas", "state"];
        return { ok: true, value: { query: "sparql", ref: "", raw: "", sparql: { results: { head: { vars }, results: { bindings: (o.lanes ?? []).map((x) => Object.fromEntries(Object.entries(x).map(([k, v]) => [k, { type: k === "lane" ? "uri" : "literal", value: v }]))) } } } } };
      }
      if (req.name === "routes" || req.name === "lane") {
        const by = req.name === "routes" ? "AREA" : "KEY";
        const v = String(req.bindTerms?.[by]?.value ?? req.bind?.[by] ?? "");
        const bindings = ((req.name === "routes" ? o.routes : o.byKey)?.[v] ?? []).map((s) => ({ lane: { type: "uri", value: `urn:kton:lane:${s}` }, session: { type: "literal", value: s }, state: { type: "literal", value: o.closed?.includes(s) ? "closed" : "open" } }));
        return { ok: true, value: { query: "sparql", ref: "", raw: "", sparql: { results: { head: { vars: ["lane", "session", "state"] }, results: { bindings } } } } };
      }
      return { ok: true, value: { query: "sparql", ref: "", raw: "", sparql: { rows: r } } };
    },
    say: async (req: SayRequest): Promise<Outcome<SayResult>> => {
      state.says.push(req);
      return { ok: true, value: { claimId: `sha256:${HEX("9")}`, confirmation: "registered" } };
    },
    templates: async () => ({ ok: true, value: TEMPLATES.map((x) => ({ hash: `sha256:${HEX("e")}`, revision: `sha256:${HEX("f")}`, ...x })) }),
    list: async () => ({ ok: true, value: { templates: TEMPLATES, queries: o.queries ?? [...QUERIES, ...(o.decided !== undefined ? [{ name: "decided", parameters: [], package: "decisions" }] : []), ...Object.keys(o.decidedFrom ?? {}).map((pkg) => ({ name: "decided", parameters: [], package: pkg })), ...(o.personKeys !== undefined ? [{ name: "keys", parameters: ["PERSON"], package: "member" }] : [])], workflows: [] } }),
    uiList: async () => ({ ok: true, value: { packages: fx.map((f) => f.pkg) } as UiListing }),
    uiCat: (pkg: string, h: string) => reader(...fx)(pkg, h),
    publish: no, workflowRun: no, install: no, doctor: no, version: no, federationList: no, trustList: no, configGet: no, indexStatus: no, indexRegistries: no, graph: no,
  } as unknown as Transport;
  return { t, state };
}

/** a host whose sign dialog answers `answer` (true: Sign; false: Escape or Cancel; {note}: Sign with that note typed in) */
function host(saysNow: () => number) {
  const h = {
    trees: {} as Record<string, readonly TreeNode[]>,
    badges: [] as Array<{ view: string; count: number; tooltip: string }>,
    /** what each view's provider would fire (src/ui/redraw-guard.ts): "all" or "rows", never a set that changed nothing */
    redraws: { home: new TreeRedraw(), inbox: new TreeRedraw(), decisions: new TreeRedraw() } as Record<string, TreeRedraw>,
    fires: [] as Array<{ view: string; kind: string }>,
    dialogs: [] as Array<{ title: string; view?: SignView; saysBefore: number }>,
    outcomes: [] as Array<{ ok: boolean; text: string }>,
    picks: [] as Array<{ title: string; items: readonly string[] }>,
    pickAnswer: undefined as string | undefined,
    answer: false as boolean | { note: string },
    panels: [] as Array<{ key: string; title: string; html: string; reveal: boolean | undefined; onMessage?: (m: unknown) => void }>,
    memo: new Map<string, unknown>(),
    errors: [] as string[],
    infos: [] as string[],
    logs: [] as string[],
  };
  const ui: UiHost = {
    showComposition: () => ({ post: () => undefined, urls: new Map() }),
    showLeaf: () => ({ post: () => undefined }),
    setStatus: () => undefined,
    setTree: (view, nodes) => {
      h.trees[view] = nodes;
      const r = h.redraws[view]?.set(nodes);
      if (r && r.kind !== "none") h.fires.push({ view, kind: r.kind });
    },
    setBadge: (view, count, tooltip) => void h.badges.push({ view, count, tooltip }),
    showPanel: (key, title, html, onMessage, reveal) => void h.panels.push({ key, title, html, reveal, ...(onMessage ? { onMessage } : {}) }),
    openPanels: () => [...new Set(h.panels.map((p) => p.key))],
    memo: { get: (k) => h.memo.get(k), set: (k, v) => void h.memo.set(k, v) },
    // the number of says when the dialog opens: a click signs nothing before the dialog's answer
    signDialog: async (_id, title, _detail, _person, view) => (h.dialogs.push({ title, ...(view ? { view } : {}), saysBefore: saysNow() }), h.answer),
    signOutcome: (_id, ok, text) => void h.outcomes.push({ ok, text }),
    closePanel: () => undefined,
    pick: async (title, items) => (h.picks.push({ title, items }), h.pickAnswer),
    input: async () => undefined,
    info: (x) => void h.infos.push(x),
    error: (x) => void h.errors.push(x),
    log: (x) => void h.logs.push(x),
    runExternal: async () => false,
  };
  return { h, ui };
}

const settle = async () => {
  for (let i = 0; i < 10; i++) await new Promise((r) => setImmediate(r));
};

/** a window; `rows`: the sessions the side bar has a row for (Open the lane's session needs one) */
async function window(o: Parameters<typeof cockpit>[0] = {}, rows: string[] = [], cfg: Partial<typeof DEFAULT_CONFIG> = {}) {
  const c = cockpit(o);
  const { h, ui } = host(() => c.state.says.length);
  const wb = new Workbench(c.t, ui, new Map(), identity, { ...DEFAULT_CONFIG, lockRetry: { attempts: 1, delayMs: 1 }, ...cfg }, new Scheduler(manualClock));
  const opened: string[] = [];
  const stub: Record<string, unknown> = { hasLane: (l: string) => rows.includes(l), openLane: async (l: string) => (opened.push(l), rows.includes(l)) };
  (wb as unknown as { sideBar: unknown }).sideBar = new Proxy(stub, { get: (t, k) => t[k as string] ?? (() => undefined) });
  await wb.start();
  await wb.refresh();
  await settle();
  return { c, h, ui, wb, opened };
}

const decisionsTree = (h: { trees: Record<string, readonly TreeNode[]> }) => h.trees["decisions"] ?? [];

test("Decisions view rows: each open decision with its options below it, the recommended one starred; a click on an option is the decideOption command; a proposal without options shows none", async () => {
  const { h } = await window({ byKey: { [K1]: ["proposer-1"] } }, ["proposer-1"]);
  const [one, two] = decisionsTree(h);
  assert.equal(one?.id, `dv:${P1}`);
  assert.equal(one?.label, "Which build?");
  assert.match(one?.description ?? "", /^qa · .* · from qa-requestor-claims \(self\)$/);
  assert.equal(one?.contextValue, "decision", "the row has Actions…");
  assert.match(one?.tooltip ?? "", /Two candidates\nWhy: a release\nActions…: Reject…, Answer differently…/);
  assert.deepEqual(one?.children?.map((n) => [n.label, n.description, n.icon, n.command?.id, n.command?.args]), [
    ["a · Build 39", "recommended", "star-full", CMD.decideOption, [P1, "a"]],
    ["b · Build 41", undefined, undefined, CMD.decideOption, [P1, "b"]],
  ]);
  assert.equal(one?.children?.[0]?.accessibilityLabel, "a · Build 39, recommended", "starred in words for a screen reader");
  assert.match(one?.children?.[1]?.tooltip ?? "", /^newer, untested\nClick: opens the sign dialog "Sign: Build 41 on Which build\?"\. Nothing is signed before you press Sign there\.$/);
  assert.equal(two?.label, "What next?");
  assert.deepEqual(two?.children?.map((n) => [n.label, n.command]), [["No options in this proposal", undefined], ["ops-requestor-claims (self) has no session here", undefined]], "no option is invented");
  assert.match(two?.children?.[0]?.tooltip ?? "", /Answer differently/);
  assert.equal(one?.command, undefined, "the decision row itself runs nothing");
});

test("Decisions view: the commands are registered from the workbench's table and run the view's handlers", async () => {
  const { h, wb } = await window();
  const ids = workbenchCommands(() => wb).map(([id]) => id);
  assert.ok(ids.includes(CMD.decideOption) && ids.includes(CMD.decisionActions));
  const run = workbenchCommands(() => wb).find(([id]) => id === CMD.decideOption)?.[1] as (m: string, o: string) => Promise<unknown>;
  assert.equal(await run(P1, "a"), "cancelled");
  assert.equal(h.dialogs.length, 1);
});

test("Decisions view badge: the count of decisions waiting for this person; a person's decision takes one off; none: no badge and the view says so", async () => {
  const { h } = await window();
  assert.deepEqual(h.badges.at(-1), { view: "decisions", count: 2, tooltip: "2 decisions waiting for you" });
  const decided = await window({ decides: [{ d: iri("8"), answers: P1, outcome: ACCEPT, choice: "a", s: `https://kton.dev/agent/${PKID}`, by: "qa-decider-claims", byTier: "self", when: "2026-12-15T12:00:00Z" }] });
  assert.deepEqual(decided.h.badges.at(-1), { view: "decisions", count: 1, tooltip: "1 decision waiting for you" });
  assert.deepEqual(decisionsTree(decided.h).map((n) => n.label), ["What next?"]);
  const none = await window({ proposals: [] });
  assert.deepEqual(none.h.badges.at(-1), { view: "decisions", count: 0, tooltip: "" });
  assert.deepEqual(decisionsTree(none.h).map((n) => n.label), ["No decisions waiting for you"]);
});

test("Decisions view: a window whose packages bring no decisions queries says so in the view and counts nothing", async () => {
  const { h } = await window({ queries: QUERIES.filter((q) => q.package !== "decisions") });
  assert.equal(decisionsTree(h).length, 1);
  assert.match(decisionsTree(h)[0]?.label ?? "", /can't be shown|not/);
  assert.equal(h.badges.at(-1)?.count, 0);
});

test("Decisions view: an option opens the one sign dialog titled 'Sign: <option> on <decision>' with an optional note field; Sign with a note signs the note in text", async () => {
  const { c, h, wb } = await window();
  h.answer = { note: "  tested on the bench  " };
  assert.equal(await wb.decideOption(P1, "a"), "signed");
  assert.equal(h.dialogs.length, 1, "one dialog: no note box before it");
  assert.equal(h.dialogs[0]?.title, "Sign: Build 39 on Which build?");
  assert.deepEqual(h.dialogs[0]?.view && "plan" in h.dialogs[0].view ? h.dialogs[0].view.note : undefined, { field: "text", label: "Note (optional)", required: false });
  assert.equal(c.state.says.length, 1);
  assert.equal(c.state.says[0]?.template, "decides");
  assert.deepEqual(c.state.says[0]?.fields, { outcome: ACCEPT, choice: "a", thread: `sha256:${HEX("5")}`, text: "tested on the bench" });
  assert.equal(c.state.says[0]?.as, "qa-decider", "the person key");
  // Sign with the note left empty: no text field
  await wb.settled(); // this registry never lists the signed claim: the next read has the decision open again
  h.answer = { note: "" };
  assert.equal(await wb.decideOption(P1, "b"), "signed");
  assert.deepEqual(c.state.says[1]?.fields, { outcome: ACCEPT, choice: "b", thread: `sha256:${HEX("5")}` });
  // an option that is not the proposal's is refused, no dialog
  assert.equal(await wb.decideOption(P1, "z"), "failed");
  assert.equal(h.dialogs.length, 2);
});

test("the sign dialog shows a value of several lines as it is signed, and puts the labels above the values when it is narrow; one signature and several alike", () => {
  const plan = { control: { package: "decisions", name: "decide", template: "decides", kind: "decision" }, template: "decides", subject: `sha256:${HEX("1")}`, fields: { choice: "a", text: "line one\n  line <two>" }, as: "qa-decider", keyRole: "person", needsDialog: true, footer: "f", rules: "r", expect: {} } as never;
  const signer = { verified: true, name: "qa-decider", tier: "self" } as never;
  for (const html of [signDialogPage("t", "", "p", "n", { plan, signer }), signDialogPage("t", "", "p", "n", { batch: [plan], signer })]) {
    assert.match(html, /<div class="ln" data-field="text">.*?line one\n {2}line &lt;two&gt;<\/span>/s, "the text itself is unchanged");
    assert.match(html, /\.ln\[data-field\] \.v\{white-space:pre-wrap\}/);
    assert.match(html, /\.foot\{position:sticky;[^}]*padding:10px 18px 4px;/, "the confirmation starts where the text above it starts (.dlg)");
    assert.match(html, /\.dlg\{padding:14px 18px 0\}/);
    assert.match(html, /\.foot \.actions\{flex-wrap:wrap\} \.foot \.actions button\{overflow-wrap:normal\}/, "a button's label never breaks inside a word; Cancel goes below Sign when both do not fit");
    assert.match(html, /@media\(max-width:420px\)\{\.ln\{grid-template-columns:minmax\(0,1fr\)/);
  }
});

test("Decisions view: the dialog page has the note field in the same dialog: Sign posts the note, Escape and Cancel post cancel, Enter does nothing", () => {
  const plan = { control: { package: "decisions", name: "decide", template: "decides", kind: "decision" }, template: "decides", subject: `sha256:${HEX("1")}`, fields: { outcome: ACCEPT, choice: "a" }, as: "qa-decider", keyRole: "person", needsDialog: true, footer: "f", rules: "r", expect: {}, digest: "d", shown: {} } as never;
  const signer = { verified: true, name: "qa-decider", tier: "self" } as never;
  const html = signDialogPage("Sign: Build 39 on Which build?", "", "qa-decider", "n", { plan, signer, note: { field: "text", label: "Note (optional)", required: false } });
  assert.match(html, /<div class="note-field" data-testid="sign-note-field"><label class="field"><span id="note-label">Note \(optional\)<\/span>/);
  // in the sticky footer, above the confirmation: never covered by it
  assert.ok(html.indexOf('class="foot dlg"') < html.indexOf("sign-note-field") && html.indexOf("sign-note-field") < html.indexOf('id="iknow"'), "the note is in the footer, before the confirmation");
  assert.match(html, /<input id="note-text" type="text" data-testid="sign-note-input" aria-labelledby="note-label">/);
  assert.match(html, /Signed as text with this decision; leave it empty for none\./);
  assert.match(html, /vscode\.postMessage\(\{type:'sign',confirmed:true,note:note\.value\}\)/);
  assert.match(html, /if\(e\.key==='Enter'\)\{e\.preventDefault\(\)/);
  assert.match(html, /if\(e\.key==='Escape'\)\{e\.preventDefault\(\);vscode\.postMessage\(\{type:'cancel'\}\);\}/);
  assert.match(html, /cancelBtn\.addEventListener\('click',\(\)=>vscode\.postMessage\(\{type:'cancel'\}\)\)/);
  assert.match(html, /const ready=\(\)=>box\.checked&&\(!false\|\|/, "an optional note does not hold Sign back");
  const answer = signDialogPage("Sign: Answer differently on Which build?", "", "qa-decider", "n", { plan, signer, note: { field: "text", label: "Your answer", required: true } });
  assert.match(answer, /<span id="note-label">Your answer<\/span>/);
  assert.match(answer, /aria-labelledby="note-label" required>/);
  assert.match(answer, /const ready=\(\)=>box\.checked&&\(!true\|\|note\.value\.trim\(\)!==''\)/, "Sign stays off until the answer has text");
  const plain = signDialogPage("t", "", "p", "n", { plan, signer });
  assert.doesNotMatch(plain, /sign-note-field/, "no note field where none is asked");
});

test("Decisions view: in the dialog with a note field, Cancel keeps the initial focus (the default), the note field takes none, and Enter in it neither signs nor submits", () => {
  const plan = { control: { package: "decisions", name: "decide", template: "decides", kind: "decision" }, template: "decides", subject: `sha256:${HEX("1")}`, fields: { outcome: ACCEPT, choice: "a" }, as: "qa-decider", keyRole: "person", needsDialog: true, footer: "f", rules: "r", expect: {}, digest: "d", shown: {} } as never;
  const signer = { verified: true, name: "qa-decider", tier: "self" } as never;
  for (const required of [false, true]) {
    const html = signDialogPage("Sign: Build 39 on Which build?", "", "qa-decider", "n", { plan, signer, note: { field: "text", label: "Note (optional)", required } });
    assert.ok(html.includes(`box.checked=false;signBtn.disabled=true;${CANCEL_FOCUS_JS}`), "Cancel has the initial focus (and gets it again until it holds)");
    assert.doesNotMatch(html, /autofocus/, "nothing else takes it");
    assert.doesNotMatch(html, /note\.focus\(\)/, "the note field never takes the focus by itself");
    assert.doesNotMatch(html, /<form/, "no form: Enter submits nothing");
    assert.match(html, /<button id="sign" type="button"[^>]* disabled>/, "Sign is a plain button, off until ticked");
    assert.match(html, /<button id="cancel" type="button"/);
    // Enter is swallowed in the capture phase for the whole page, the note field included, before any field sees it
    assert.match(html, /document\.addEventListener\('keydown',\(e\)=>\{if\(e\.key==='Enter'\)\{e\.preventDefault\(\);e\.stopPropagation\(\);\}/);
    assert.match(html, /\},true\);/, "a capture listener");
    // the only post that signs is the click on the enabled Sign button
    assert.equal((html.match(/type:'sign'/g) ?? []).length, 1);
    assert.match(html, /signBtn\.addEventListener\('click',\(\)=>\{if\(ready\(\)&&!signBtn\.disabled\)/);
  }
});

test("Decisions view: a click never signs by itself: the option only opens the dialog, and nothing is said before the dialog's Sign", async () => {
  const { c, h, wb } = await window();
  h.answer = true;
  assert.equal(await wb.decideOption(P1, "a"), "signed");
  assert.equal(h.dialogs[0]?.saysBefore, 0, "nothing was said when the dialog opened");
  assert.equal(c.state.says.length, 1, "said once, after Sign");
  // the tree's option rows carry a command that opens the dialog, never a sign
  for (const n of decisionsTree(h).flatMap((d) => d.children ?? [])) if (n.command) assert.equal(n.command.id, CMD.decideOption);
});

test("Decisions view: Escape or Cancel in the dialog leaves nothing signed (an option, Reject, Answer differently)", async () => {
  const { c, h, wb } = await window();
  h.answer = false;
  assert.equal(await wb.decideOption(P1, "a"), "cancelled");
  assert.equal(await wb.answerDecision(P1, "reject"), "cancelled");
  assert.equal(await wb.answerDecision(P2, "answer"), "cancelled");
  assert.equal(h.dialogs.length, 3);
  assert.equal(c.state.says.length, 0, "nothing signed");
  assert.deepEqual(h.infos, ["Not signed.", "Not signed.", "Not signed."]);
  assert.equal(h.badges.at(-1)?.count, 2, "still waiting");
});

test("Decisions view: Reject and Answer differently are acts on the decision, each through the same dialog; an empty answer signs nothing", async () => {
  const { c, h, wb } = await window();
  h.pickAnswer = "Reject…";
  h.answer = { note: "neither build" };
  assert.equal(await wb.decisionActions(`dv:${P1}`), "signed");
  assert.deepEqual(h.picks[0], { title: "Actions: Which build?", items: ["Reject…", "Answer differently…"] });
  assert.equal(h.dialogs[0]?.title, "Sign: Reject on Which build?");
  assert.deepEqual(c.state.says[0]?.fields, { outcome: REJECT, thread: `sha256:${HEX("5")}`, text: "neither build" });
  // Answer differently: the answer is typed into the dialog and required
  h.pickAnswer = "Answer differently…";
  h.answer = { note: "Build 40, with the fix" };
  assert.equal(await wb.decisionActions(`dv:${P2}`), "signed");
  assert.equal(h.dialogs[1]?.title, "Sign: Answer differently on What next?");
  assert.deepEqual(h.dialogs[1]?.view && "plan" in h.dialogs[1].view ? h.dialogs[1].view.note : undefined, { field: "text", label: "Your answer", required: true });
  assert.deepEqual(c.state.says[1]?.fields, { outcome: MODIFIED, thread: `sha256:${HEX("6")}`, text: "Build 40, with the fix" });
  await wb.settled(); // this registry never lists the signed claim: the next read has the decision open again
  h.answer = { note: "   " };
  assert.equal(await wb.answerDecision(P2, "answer"), "failed");
  assert.equal(c.state.says.length, 2, "an empty answer is not signed");
  assert.deepEqual(h.outcomes.at(-1), { ok: false, text: "Not signed: Your answer is empty" });
  // the pick dismissed: nothing
  h.pickAnswer = undefined;
  assert.equal(await wb.decisionActions(`dv:${P1}`), undefined);
  assert.equal(h.dialogs.length, 3);
});

test("the lanes of every signer and every open area come from one ask where the lane package brings lanes; without it each is asked", async () => {
  const messages = ["qa", "docs", "ops"].map((area, i) => ({ msg: iri("abc"[i] as string), kind: "https://kton.dev/v/threads/opens", area, title: area, text: "t", from: "helper", fromTier: "self", s: "https://kton.dev/agent/eeee000011112222", when: "2026-12-15T12:00:00Z" }));
  const lane = (n: string, key: string, areas: string) => ({ lane: `urn:kton:lane:${n}`, session: n, key, areas, state: "open" });
  const asks = (x: { c: { state: { asked: string[] } } }) => x.c.state.asked.filter((n) => ["lane", "lanes", "routes"].includes(n)).sort();
  const one = await window({ messages, lanes: [lane("proposer-1", K1, "qa"), lane("proposer-2", K2, "docs")] }, ["proposer-1", "proposer-2"]);
  await settle();
  assert.deepEqual(asks(one), ["lanes"]);
  const [d1] = decisionsTree(one.h);
  assert.match(d1?.tooltip ?? "", /Open the lane's session: proposer-1$/);
  assert.ok(one.h.logs.includes("lane routes: area docs -> proposer-2") && one.h.logs.includes("lane routes: area ops -> no lane"), one.h.logs.join("\n"));
  const each = await window({ messages, byKey: { [K1]: ["proposer-1"] }, routes: { docs: ["proposer-2"] } }, ["proposer-1"]);
  await settle();
  assert.deepEqual(asks(each), ["lane", "lane", "routes", "routes", "routes"]);
});

test("Decisions view: Open the lane's session opens the proposer's lane (lane@1 lane by the signer's key), never the area's route; it opens that lane's terminal", async () => {
  // qa routes to area-lane, but P1's signer (K1) is proposer-1's key: the act is proposer-1's
  const { c, h, wb, opened } = await window({ routes: { qa: ["area-lane"] }, byKey: { [K1]: ["proposer-1"] } }, ["proposer-1", "area-lane"]);
  assert.ok(c.state.asked.includes("lane"), "the lane query is asked");
  assert.ok(!c.state.asked.includes("routes"), "no area route is asked for a decision");
  const [one, two] = decisionsTree(h);
  assert.match(one?.tooltip ?? "", /Actions…: Reject…, Answer differently…, Open the lane's session: proposer-1$/);
  assert.ok(!(one?.children ?? []).some((n) => /no session/.test(n.label)), "an act: no muted row");
  h.pickAnswer = "Open the lane's session: proposer-1";
  assert.equal(await wb.decisionActions(`dv:${P1}`), "opened");
  assert.deepEqual(opened, ["proposer-1"]);
  assert.equal(h.dialogs.length, 0, "opening a session signs nothing");
  // P2's signer (K2) has no lane claim: a muted row, no act
  assert.doesNotMatch(two?.tooltip ?? "", /session/);
  const muted = two?.children?.at(-1);
  assert.deepEqual([muted?.label, muted?.command, muted?.icon, muted?.tooltip], ["ops-requestor-claims (self) has no session here", undefined, "circle-slash", "No current lane claim names the proposer's key."]);
});

test("Decisions view: the proposer's lane without a Sessions row, closed, or no lane package: a muted '<signer> has no session here' row, never an act", async () => {
  const noRow = await window({ byKey: { [K1]: ["proposer-1"] } }, []);
  assert.deepEqual(noRow.wb.decisionActs({ ...PROPOSALS[0] }).map((a) => a.kind), ["reject", "answer"]);
  assert.deepEqual(noRow.wb.decisionNoSession({ ...PROPOSALS[0] }), { label: "qa-requestor-claims (self) has no session here", tooltip: "The proposer's lane runs as proposer-1, which has no Sessions row in this window." });
  const closed = await window({ byKey: { [K1]: ["proposer-1"] }, closed: ["proposer-1"] }, ["proposer-1"]);
  assert.deepEqual(closed.wb.decisionActs({ ...PROPOSALS[0] }).map((a) => a.kind), ["reject", "answer"], "a closed lane runs no session");
  const noLane = await window({ queries: QUERIES.filter((q) => q.package !== "lane"), noLane: true, routes: { qa: ["proposer-1"] } }, ["proposer-1"]);
  assert.deepEqual(noLane.wb.decisionActs({ ...PROPOSALS[0] }).map((a) => a.kind), ["reject", "answer"]);
  assert.match(noLane.wb.decisionNoSession({ ...PROPOSALS[0] })?.tooltip ?? "", /No admitted package brings the lane query/);
  const unsigned = { ...PROPOSALS[0] } as Record<string, string>;
  delete unsigned["s"];
  assert.match(noLane.wb.decisionNoSession(unsigned)?.label ?? "", /has no session here$/);
  // while the lane is still asked, neither act nor row
  assert.equal(decisionsViewNodes({ decisions: [{ ...PROPOSALS[0] }], now: 0, acts: () => [], noSession: () => undefined })[0]?.children?.length, 2);
});

test("Decisions view: a window without a person key shows the options disabled and offers no signing act", () => {
  const nodes = decisionsViewNodes({ decisions: PROPOSALS, now: 0, acts: () => [], cannotSign: "no person key" });
  assert.deepEqual(nodes[0]?.children?.map((n) => [n.disabled, n.tooltip, n.command]), [[true, "no person key", undefined], [true, "no person key", undefined]]);
  assert.equal(nodes[0]?.contextValue, undefined, "no acts: no Actions…");
});

test("Decisions view: the package views that apply to a decision are under it as on Home (after its options), with ids of this tree", () => {
  const review: TreeNode = { id: `rv:sha256:${HEX("1")}:qa/decision`, label: "Decision view (trial)", description: "qa", tooltip: "review-view of qa", command: { id: "ktonWorkbench.openSlot", args: ["qa/decision", { id: `sha256:${HEX("1")}` }] } };
  const nodes = decisionsViewNodes({ decisions: [{ ...PROPOSALS[0] }, { ...PROPOSALS[1] }], now: 0, acts: () => [], slots: (r) => (r["msg"] === P1 ? [review] : []) });
  assert.deepEqual(nodes[0]?.children?.map((n) => n.label), ["a · Build 39", "b · Build 41", "Decision view (trial)"]);
  const shown = nodes[0]?.children?.[2];
  assert.deepEqual([shown?.id, shown?.description, shown?.command], [`dv:${review.id}`, "qa", review.command], "the same entry and command as Home's, its own id");
  assert.deepEqual(nodes[1]?.children?.map((n) => n.label), ["No options in this proposal"]);
});

test("Reject and Answer differently only when the decide template takes that outcome (and, for an answer, a text)", async () => {
  const dec = DECISIONS_TEMPLATES.find((t) => t.name === "decides") as TemplateInfo;
  const vals = dec.fields["outcome"]?.values as string[];
  const saved = [...vals];
  const text = dec.fields["text"];
  try {
    vals.splice(0, vals.length, ACCEPT);
    const a = await window(); a.h.pickAnswer = undefined;
    assert.equal(await a.wb.decisionActions(`dv:${P1}`), undefined);
    assert.equal(a.h.picks.length, 0);
    vals.splice(0, vals.length, ACCEPT, MODIFIED);
    delete (dec.fields as Record<string, unknown>)["text"];
    const b = await window(); b.h.pickAnswer = undefined;
    assert.equal(await b.wb.decisionActions(`dv:${P1}`), undefined);
    assert.equal(b.h.picks.length, 0);
  } finally {
    vals.splice(0, vals.length, ...saved);
    (dec.fields as Record<string, unknown>)["text"] = text;
  }
});

// All of a person's keys are that person for what waits for them: a proposal naming another key of the same person as its
// decider (a key member@1's keys query links to the person, or this window's agent key) waits here; a key of someone else
// does not. Signing is unchanged.
const LEAD = "eeee111122223333"; // another key of this window's person
const OTHER = "ffff444455556666"; // a key of someone else
const AGENT = (k: string) => `https://kton.dev/agent/${k}`;
const keysAnswer = (): Record<string, Array<Record<string, string>>> => ({
  [PKID]: [
    { person: AGENT(PKID), key: AGENT(PKID), keyid: PKID, via: "self", tier: "self", by: "qa-decider-claims" },
    { person: AGENT(PKID), key: AGENT(LEAD), keyid: LEAD, via: "link", tier: "self", by: "qa-lead-claims", link: iri("b"), back: iri("c"), when: "2026-12-15T09:00:00Z" },
  ],
});
const forKeys = () => [
  { ...PROPOSALS[0], decider: LEAD } as Record<string, string>,
  { ...PROPOSALS[1], decider: OTHER } as Record<string, string>,
  { msg: iri("3"), thread: iri("7"), area: "qa", title: "Agent key asked", text: "t", why: "w", options: OPTIONS, from: "qa-requestor-claims", fromTier: "self", s: `https://kton.dev/agent/${K1}`, when: "2026-12-15T12:00:00Z", decider: `https://kton.dev/agent/${AKID}` },
  { msg: iri("4"), thread: iri("a"), area: "qa", title: "Person key asked", text: "t", why: "w", options: OPTIONS, from: "qa-requestor-claims", fromTier: "self", s: `https://kton.dev/agent/${K1}`, when: "2026-12-15T13:00:00Z", decider: PKID },
];
const homeDecisions = (h: { trees: Record<string, readonly TreeNode[]> }) => (h.trees["home"] ?? []).find((n) => n.id === "decisions");

test("Decisions for all of a person's keys: a decider that is another key of this person (linked by member's keys query) or the window's agent key waits for you in the view, on Home and in the badge; a key of someone else does not", async () => {
  const { h } = await window({ proposals: forKeys(), personKeys: keysAnswer() });
  assert.deepEqual(decisionsTree(h).map((n) => n.label), ["Which build?", "Agent key asked", "Person key asked"], "the other person's proposal is not listed");
  assert.deepEqual(h.badges.at(-1), { view: "decisions", count: 3, tooltip: "3 decisions waiting for you" });
  assert.deepEqual(homeDecisions(h)?.children?.map((n) => n.label), ["Which build?", "Agent key asked", "Person key asked"]);
  assert.equal(homeDecisions(h)?.description, "3 unread decisions");
  // the key may be written in capitals or as its signer IRI
  const iriForm = await window({ proposals: [{ ...PROPOSALS[0], decider: `https://kton.dev/agent/${LEAD}` }], personKeys: keysAnswer() });
  assert.deepEqual(decisionsTree(iriForm.h).map((n) => n.label), ["Which build?"]);
  const upper = await window({ proposals: [{ ...PROPOSALS[0], decider: LEAD.toUpperCase() }], personKeys: keysAnswer() });
  assert.deepEqual(decisionsTree(upper.h).map((n) => n.label), ["Which build?"]);
});

test("Decisions for all of a person's keys: a proposal named for another key of this person is signed with the window's person key through the sign dialog", async () => {
  const { c, h, wb } = await window({ proposals: forKeys(), personKeys: keysAnswer() });
  h.answer = true;
  assert.equal(await wb.decideOption(P1, "a"), "signed");
  assert.equal(h.dialogs.length, 1, "the person dialog");
  assert.equal(h.dialogs[0]?.saysBefore, 0, "nothing signed before the dialog answered");
  assert.equal(c.state.says.length, 1);
  assert.equal(c.state.says[0]?.template, "decides");
  assert.equal(c.state.says[0]?.as, "qa-decider", "the person key, never the decider's key");
});

test("Decisions for all of a person's keys: with no linked keys, a proposal for another key is not for this window, as before", async () => {
  const { h } = await window({ proposals: forKeys() });
  assert.deepEqual(decisionsTree(h).map((n) => n.label), ["Agent key asked", "Person key asked"], "only the window's own keys");
  assert.deepEqual(h.badges.at(-1), { view: "decisions", count: 2, tooltip: "2 decisions waiting for you" });
  // no decider: anyone with a person key may decide, as before
  const plain = await window();
  assert.deepEqual(decisionsTree(plain.h).map((n) => n.label), ["Which build?", "What next?"]);
});

test("Keys of this person: the old stand-in setting kton.identity.alsoMine is gone; the linked keys come only from member's keys query", () => {
  const pkg = JSON.parse(readFileSync(join(process.cwd(), "package.json"), "utf8")) as { contributes: { configuration: { properties: Record<string, unknown> } } };
  assert.ok(!("kton.identity.alsoMine" in pkg.contributes.configuration.properties), "no such setting in package.json");
  const ext = readFileSync(join(process.cwd(), "src", "extension.ts"), "utf8");
  assert.ok(!/identity\.alsoMine/.test(ext), "the extension reads no such setting");
});

// member@1 revision 2: the keys query bound PERSON to the window's person key id answers the person's own key (via self) and
// each mutually linked key (via link). Every key in the answer is this person's for what waits here. Not offered or
// failing: only the person key and the agent key, logged once.

test("Keys of this person: with member's keys query, a proposal for a linked key waits for you; a key not in the answer does not; the query is bound to the person key id", async () => {
  const { c, h } = await window({ proposals: forKeys(), personKeys: keysAnswer() });
  assert.ok(c.state.keysBound.length >= 1 && c.state.keysBound.every((v) => v === PKID), "PERSON is the window's person key id");
  assert.deepEqual(decisionsTree(h).map((n) => n.label), ["Which build?", "Agent key asked", "Person key asked"], "the linked key counts; the other person's key does not");
  assert.deepEqual(h.badges.at(-1), { view: "decisions", count: 3, tooltip: "3 decisions waiting for you" });
  assert.deepEqual(homeDecisions(h)?.children?.map((n) => n.label), ["Which build?", "Agent key asked", "Person key asked"]);
  assert.ok(h.logs.some((l) => l.includes(LEAD)), "the keys read are logged");
  // only self in the answer: the lead key is not this person's
  const self = await window({ proposals: forKeys(), personKeys: { [PKID]: keysAnswer()[PKID]!.slice(0, 1) } });
  assert.deepEqual(decisionsTree(self.h).map((n) => n.label), ["Agent key asked", "Person key asked"]);
});

test("Keys of this person: without member's keys query only the person key and the agent key count, nothing is asked, it is logged once and nothing is shown", async () => {
  const { c, h, wb } = await window({ proposals: forKeys() });
  assert.deepEqual(c.state.keysBound, [], "the query is not asked");
  assert.deepEqual(decisionsTree(h).map((n) => n.label), ["Agent key asked", "Person key asked"]);
  await wb.refresh();
  await settle();
  assert.equal(h.logs.filter((l) => /offers no keys query; only the person key and the agent key count/.test(l)).length, 1, "logged once");
  assert.deepEqual([h.errors, h.infos], [[], []], "no toast");
});

test("Keys of this person: a failing read is logged once and falls back to the person key and the agent key; no toast", async () => {
  const { c, h, wb } = await window({ proposals: forKeys(), personKeys: "fail" });
  assert.ok(c.state.keysBound.length >= 1, "the query was asked");
  assert.deepEqual(decisionsTree(h).map((n) => n.label), ["Agent key asked", "Person key asked"], "no linked key without an answer");
  assert.equal(h.logs.filter((l) => /keys of this person: could not be read/.test(l)).length, 1);
  assert.deepEqual([h.errors, h.infos], [[], []], "no toast");
  await wb.refresh();
  await settle();
  assert.equal(h.logs.filter((l) => /could not be read/.test(l)).length, 1, "logged once");
});

// decisions@1 revision 3: its decided query's ?byDecider is true when the proposal names a decider and the decides is that
// key's or a key's linked to it, false when another key's, unbound when the proposal names none. A decides counts as the
// decision when a person signed it or byDecider is true; the decides query stays the source of the rows.
const BY_LEAD = { d: iri("8"), answers: P1, outcome: ACCEPT, choice: "a", s: AGENT(LEAD), by: "qa-lead-claims", byTier: "self", when: "2026-12-15T12:00:00Z", via: "a relay" };
const decidedRow = (d: Record<string, string>, byDecider?: string) => ({ d: d["d"] ?? "", answers: d["answers"] ?? "", title: "t", outcome: d["outcome"] ?? "", s: d["s"] ?? "", ...(byDecider !== undefined ? { byDecider } : {}) });
const recordsOf = (wb: Workbench, msg: string) => (wb as unknown as { records(m: string): Array<Record<string, string>> }).records(msg);

test("Keys of this person: a proposal for a linked key is signed with the window's person key; without byDecider (no decided query) a decision signed with the linked key does not count as the person's", async () => {
  const { c, h, wb } = await window({ proposals: forKeys(), personKeys: keysAnswer() });
  h.answer = true;
  assert.equal(await wb.decideOption(P1, "a"), "signed");
  assert.equal(h.dialogs.length, 1, "the person dialog");
  assert.equal(c.state.says.length, 1);
  assert.equal(c.state.says[0]?.as, "qa-decider", "the person key, never the linked key");
  // a decisions package without the decided query (no ?byDecider): as before
  const byLinked = await window({ proposals: forKeys(), personKeys: keysAnswer(), decides: [BY_LEAD] });
  assert.ok(decisionsTree(byLinked.h).some((n) => n.label === "Which build?"), "still waiting: without byDecider a linked key's decides is no person's decision");
});


test("Decided by the decider: a decides by a key linked to the proposal's decider (byDecider true) closes it in the view, the badge and Home, is no record, and opening it by id says decided by that key", async () => {
  const { c, h, wb } = await window({ proposals: forKeys(), personKeys: keysAnswer(), decides: [BY_LEAD], decided: [decidedRow(BY_LEAD, "true")] });
  assert.ok(c.state.asked.includes("decides") && c.state.asked.includes("decided"), "both queries are read");
  assert.deepEqual(decisionsTree(h).map((n) => n.label), ["Agent key asked", "Person key asked"]);
  assert.deepEqual(h.badges.at(-1), { view: "decisions", count: 2, tooltip: "2 decisions waiting for you" });
  assert.deepEqual(homeDecisions(h)?.children?.map((n) => n.label), ["Agent key asked", "Person key asked"]);
  assert.deepEqual(recordsOf(wb, P1), [], "the decider's decides is not a record");
  assert.equal(await wb.openById(HEX("1").slice(0, 8)), "Which build?: already decided by qa-lead-claims (self) at 2026-12-15T12:00:00Z (a).");
});

test("Decided by the decider: a decides by a non-person key with byDecider false stays a record and the proposal waits", async () => {
  const P4 = iri("4");
  const byOther = { d: iri("b"), answers: P4, outcome: ACCEPT, choice: "a", s: AGENT(OTHER), by: "ops-agent", byTier: "agent", when: "2026-12-15T14:00:00Z" };
  const { h, wb } = await window({ proposals: forKeys(), personKeys: keysAnswer(), decides: [byOther], decided: [decidedRow(byOther, "false")] });
  assert.deepEqual(decisionsTree(h).map((n) => n.label), ["Which build?", "Agent key asked", "Person key asked"]);
  assert.deepEqual(h.badges.at(-1), { view: "decisions", count: 3, tooltip: "3 decisions waiting for you" });
  assert.deepEqual(recordsOf(wb, P4).map((r) => r["d"]), [byOther.d], "a record");
});

test("Decided by the decider: a decided query whose rows have no byDecider (an older revision) counts as before; a person's decides still counts", async () => {
  const { h } = await window({ proposals: forKeys(), personKeys: keysAnswer(), decides: [BY_LEAD], decided: [decidedRow(BY_LEAD)] });
  assert.ok(decisionsTree(h).some((n) => n.label === "Which build?"), "no byDecider: the linked key's decides is a record");
  const byPerson = { ...BY_LEAD, d: iri("9"), answers: iri("4"), s: AGENT(PKID), by: "qa-decider-claims" };
  const person = await window({ proposals: forKeys(), personKeys: keysAnswer(), decides: [byPerson], decided: [decidedRow(byPerson, "false")] });
  assert.ok(!decisionsTree(person.h).some((n) => n.label === "Person key asked"), "the person's own decides counts whatever byDecider says");
});

test("Decided by the decider: two packages answer decided for one decides, one byDecider true and one false; true wins in either order, so the proposal is closed in the view, the badge and Home", async () => {
  for (const [first, second] of [["true", "false"], ["false", "true"]] as const) {
    const { c, h } = await window({ proposals: forKeys(), personKeys: keysAnswer(), decides: [BY_LEAD], decidedFrom: { "decisions-a": [decidedRow(BY_LEAD, first)], "decisions-b": [decidedRow(BY_LEAD, second)] } });
    assert.ok(c.state.asked.includes("decisions-a/decided") && c.state.asked.includes("decisions-b/decided"), `both packages' decided are read (${first} first)`);
    assert.deepEqual(decisionsTree(h).map((n) => n.label), ["Agent key asked", "Person key asked"], `closed in the view (${first} first)`);
    assert.deepEqual(h.badges.at(-1), { view: "decisions", count: 2, tooltip: "2 decisions waiting for you" }, `not counted in the badge (${first} first)`);
    assert.deepEqual(homeDecisions(h)?.children?.map((n) => n.label), ["Agent key asked", "Person key asked"], `not on Home (${first} first)`);
  }
});

test("Decided by the decider: the decides rows stay the source, so their via (and every other column) is kept on the joined row", async () => {
  const byAgent = { ...BY_LEAD, s: AGENT(OTHER), by: "ops-agent", byTier: "agent", via: "relayed by the mirror" };
  const { wb } = await window({ proposals: forKeys(), personKeys: keysAnswer(), decides: [byAgent], decided: [decidedRow(byAgent, "false")] });
  const [rec] = recordsOf(wb, P1);
  assert.equal(rec?.["via"], "relayed by the mirror");
  assert.equal(rec?.["byDecider"], "false");
});

test("Decisions view: an option's dialog does not wait for the reference check when nothing it signs is prose (a thread query that never answers held it)", async () => {
  const { c, h, wb } = await window({ threadNeverAnswers: true, queries: [...QUERIES, { name: "thread", parameters: [], package: "threads" }] });
  h.answer = false;
  const out = await Promise.race([wb.decideOption(P1, "b"), new Promise((r) => setTimeout(() => r("no dialog after 2 s"), 2000))]);
  assert.equal(out, "cancelled", "the dialog opened at once and was closed");
  assert.equal(h.dialogs.length, 1);
  assert.ok(!c.state.asked.includes("thread"), "outcome, choice and thread hold no prose: the thread query is not asked");
});

test("redraw: a refresh that changes nothing fires neither Home nor Decisions; a decision answered fires Decisions once; the badge is no row", async () => {
  const decides: Array<Record<string, string>> = [];
  const { h, wb } = await window({ decides });
  const fired = (view: string) => h.fires.filter((f) => f.view === view).length;
  const home = fired("home");
  const decisions = fired("decisions");
  assert.ok(home >= 1 && decisions >= 1, "the first rows are drawn");
  await wb.refresh();
  await settle();
  await wb.refresh();
  await settle();
  assert.equal(fired("home"), home, "Home: equal data, no redraw");
  assert.equal(fired("decisions"), decisions, "Decisions: equal data, no redraw");
  assert.ok((h.redraws["decisions"] as TreeRedraw).skipped >= 2);
  const badges = h.badges.length;
  // P1 is answered: one decision less, the rows and the badge change
  decides.push({ d: iri("8"), answers: P1, outcome: ACCEPT, choice: "a", s: `https://kton.dev/agent/${PKID}`, by: "qa-decider-claims", byTier: "self", when: "2026-12-15T12:00:00Z" });
  await wb.refresh();
  await settle();
  assert.equal(fired("decisions"), decisions + 1, "the changed rows are drawn once");
  assert.deepEqual(h.badges.at(-1), { view: "decisions", count: 1, tooltip: "1 decision waiting for you" });
  assert.ok(h.badges.length > badges);
  await wb.refresh();
  await settle();
  assert.equal(fired("decisions"), decisions + 1, "and not again");
});

// Outcomes and the note field come from the decision template the window signs with (ADR-035, PRINCIPLES 4), not from the shell.
const FIXTURE = join(process.cwd(), "test", "fixtures", "neutral", "decisions");
/** a fixture template as the cockpit lists it (say --json): name, predicate, answers and fields as the file declares them */
const fromFixture = (file: string, edit: (j: Record<string, unknown>) => Record<string, unknown> = (j) => j): TemplateInfo => {
  const j = edit(JSON.parse(readFileSync(join(FIXTURE, "templates", file), "utf8")) as Record<string, unknown>);
  return { name: j["name"], package: "decisions", predicate: j["predicate"], answers: j["answers"], fields: j["fields"] } as TemplateInfo;
};
const realTemplates = () => ["proposes.json", "decides.json", "withdraws.json"].map((f) => fromFixture(f));
const APPROVED = "https://example.org/v/verdicts/Approved";
const DECLINED = "https://example.org/v/verdicts/Declined";
/** a decisions variant: decides lists other outcomes, and its decide control labels them (JSON Schema oneOf const/title) */
const variantDecides = (j: Record<string, unknown>, keepText = true): Record<string, unknown> => {
  const fields = { ...(j["fields"] as Record<string, unknown>), outcome: { type: "enum", required: true, values: [APPROVED, DECLINED] } };
  if (!keepText) delete (fields as Record<string, unknown>)["text"];
  return { ...j, fields };
};
const variantControl = (j: Record<string, unknown>, extra: Record<string, unknown> = {}): Record<string, unknown> => ({ ...j, input: { type: "object", properties: { outcome: { oneOf: [{ const: APPROVED, title: "approved" }, { const: DECLINED, title: "turned down" }], ...extra } } } });
const variant = (keepText = true, extra: Record<string, unknown> = {}) => ({
  templates: ["proposes.json", "withdraws.json"].map((f) => fromFixture(f)).concat(fromFixture("decides.json", (j) => variantDecides(j, keepText))),
  edit: (p: string, b: Buffer) => (p === "templates/decides.json" ? Buffer.from(JSON.stringify(variantDecides(JSON.parse(b.toString("utf8")), keepText))) : p === "controls/decide.json" ? Buffer.from(JSON.stringify(variantControl(JSON.parse(b.toString("utf8")), extra))) : b),
});
const controlOf = (wb: Workbench, name = "decide") => (wb as unknown as { packages: { control(p: string, n: string): Control | undefined; controlsSaying(p: string, t: string): Control[] } }).packages.control("decisions", name);
const controlsOf = (wb: Workbench) => (wb as unknown as { packages: { controlsSaying(p: string, t: string): Control[] } }).packages.controlsSaying("decisions", "decides");

test("real decisions fixture: an option signs AcceptAction, Reject RejectAction, Answer differently Modified, the note goes into text, and outcomes read accepted / rejected", async () => {
  const { c, h, wb } = await window({ templates: realTemplates() });
  const decides = realTemplates().find((t) => t.name === "decides");
  assert.equal(optionOutcome(decides, controlOf(wb)), ACCEPT, "the template's first value; its control sets no default");
  assert.equal(noteFieldOf(decides, ["outcome", "choice", "thread"]), "text");
  assert.equal(noteFieldOf(decides, ["outcome", "thread"]), "text", "choice is no prose field");
  h.answer = { note: "fine" };
  assert.equal(await wb.decideOption(P1, "a"), "signed");
  assert.deepEqual(h.dialogs[0]?.view && "plan" in h.dialogs[0].view ? h.dialogs[0].view.note : undefined, { field: "text", label: "Note (optional)", required: false });
  assert.deepEqual(c.state.says[0]?.fields, { outcome: ACCEPT, choice: "a", thread: `sha256:${HEX("5")}`, text: "fine" });
  await wb.settled(); // this registry never lists the signed claim: the next read has the decision open again
  assert.equal(await wb.chooseOption(P1, "b"), "signed");
  assert.equal(c.state.says[1]?.fields?.["outcome"], ACCEPT);
  await wb.settled();
  assert.deepEqual(wb.decisionActs({ ...PROPOSALS[0] }).map((a) => a.kind), ["reject", "answer"]);
  assert.equal(await wb.answerDecision(P1, "reject"), "signed");
  assert.deepEqual(c.state.says[2]?.fields, { outcome: REJECT, thread: `sha256:${HEX("5")}`, text: "fine" });
  assert.equal(await wb.answerDecision(P2, "answer"), "signed");
  assert.deepEqual(c.state.says[3]?.fields, { outcome: MODIFIED, thread: `sha256:${HEX("6")}`, text: "fine" });
  // words: the package labels nothing, so the shell's fallback words stand, as before
  const labels = valueLabels(controlsOf(wb));
  assert.equal(labels, undefined);
  assert.equal(outcomeHtml(ACCEPT, labels?.["outcome"]), "accepted");
  assert.equal(outcomeHtml(REJECT, labels?.["outcome"]), "rejected");
  assert.equal(outcomeHtml(MODIFIED, labels?.["outcome"]), `<span title="${MODIFIED}">Modified</span>`);
  // the decision page's option buttons post the same outcome
  assert.match(decisionPage({ ...PROPOSALS[0] }, "n", { optionOutcome: optionOutcome(decides, controlOf(wb)) as string }), /outcome:"https:\/\/schema\.org\/AcceptAction",choice\}/);
});

test("a decisions variant with other outcomes: an option signs the template's value, the words are the control's labels, and Reject and Answer differently are not offered", async () => {
  const v = variant();
  const { c, h, wb } = await window(v);
  const decides = v.templates.find((t) => t.name === "decides");
  assert.equal(optionOutcome(decides, controlOf(wb)), APPROVED);
  h.answer = { note: "ok" };
  assert.equal(await wb.decideOption(P1, "a"), "signed");
  assert.deepEqual(c.state.says[0]?.fields, { outcome: APPROVED, choice: "a", thread: `sha256:${HEX("5")}`, text: "ok" });
  assert.deepEqual(wb.decisionActs({ ...PROPOSALS[0] }).map((a) => a.kind), [], "no role says which value rejects or answers: none is guessed");
  const labels = valueLabels(controlsOf(wb));
  assert.deepEqual(labels, { outcome: { [APPROVED]: "approved", [DECLINED]: "turned down" } });
  assert.equal(outcomeHtml(DECLINED, labels?.["outcome"]), `<span title="${DECLINED}">turned down</span>`);
  assert.equal(outcomeHtml(ACCEPT, labels?.["outcome"]), "accepted", "a value the package does not label: the fallback word");
  const html = decisionPage({ ...PROPOSALS[0] }, "n", { optionOutcome: APPROVED });
  assert.match(html, /outcome:"https:\/\/example\.org\/v\/verdicts\/Approved"/);
  assert.doesNotMatch(html, /schema\.org/);
  // the control's default names the value an option signs, when the template lists it
  const d = await window(variant(true, { default: DECLINED }));
  d.h.answer = true;
  assert.equal(await d.wb.decideOption(P1, "b"), "signed");
  assert.equal(d.c.state.says[0]?.fields?.["outcome"], DECLINED);
  assert.equal(optionOutcome(decides, { input: { fields: [], required: [], consts: {}, defaults: { outcome: ACCEPT } } }), APPROVED, "a default the template does not list is ignored");
});

test("two controls label one outcome differently: the label of the first control in name order wins (kton-review on #820)", async () => {
  const { wb } = await window(variant());
  const loaded = (wb as unknown as { packages: { loaded: { controls: Map<string, Control> } } }).packages.loaded;
  const decide = controlOf(wb) as Control;
  // added after "decide", so the map's order is decide, approve; the name order is approve, decide
  loaded.controls.set("decisions/approve", { ...decide, name: "approve", input: { fields: ["outcome"], required: [], consts: {}, labels: { outcome: { [APPROVED]: "signed off" } } } });
  assert.deepEqual(controlsOf(wb).map((c) => c.name), ["approve", "decide"]);
  assert.deepEqual(valueLabels(controlsOf(wb)), { outcome: { [APPROVED]: "signed off", [DECLINED]: "turned down" } }, "approve labels APPROVED first; decide's other label still counts");
  assert.deepEqual(valueLabels([...controlsOf(wb)].reverse()), { outcome: { [APPROVED]: "approved", [DECLINED]: "turned down" } }, "the order given decides, not the name");
});

test("a decision template without a free prose field: no note field in the dialog, no Answer differently, and an answer is refused", async () => {
  const v = variant(false);
  const { c, h, wb } = await window(v);
  assert.equal(noteFieldOf(v.templates.find((t) => t.name === "decides"), ["outcome", "choice", "thread"]), undefined, "choice and via are strings, but not prose");
  h.answer = { note: "ignored" };
  assert.equal(await wb.decideOption(P1, "a"), "signed");
  assert.equal(h.dialogs[0]?.view && "plan" in h.dialogs[0].view ? h.dialogs[0].view.note : undefined, undefined);
  assert.deepEqual(c.state.says[0]?.fields, { outcome: APPROVED, choice: "a", thread: `sha256:${HEX("5")}` });
  assert.equal(await wb.answerDecision(P2, "answer"), "failed");
  assert.match(h.errors.concat(h.infos, h.outcomes.map((o) => o.text)).join("\n"), /decides has no free text field for the answer/);
  // two prose fields the act leaves open: none is chosen
  assert.equal(noteFieldOf({ name: "t", fields: { outcome: { type: "enum", values: [APPROVED] }, text: { type: "string" }, why: { type: "string" } } }, ["outcome"]), undefined);
});

// --- the answer on the decision's page, in a window with kton.briefing.key ---

const CALM = { briefingKey: "00112233445566ff" };
type Msg = Record<string, unknown>;
/** the page's script over a small document: what a click or a typed comment sends to the window */
function pageOf(html: string, kept: { state?: unknown } = {}) {
  const script = /<script[^>]*>([\s\S]*?)<\/script>/.exec(html)?.[1] ?? "";
  const sent: Msg[] = [];
  const el = (x: object = {}) => {
    const on: Record<string, Array<() => void>> = {};
    return Object.assign({ on, removed: false, dataset: {}, addEventListener: (t: string, f: () => void) => void (on[t] ??= []).push(f), remove(this: { removed: boolean }) { this.removed = true; }, fire: (t: string) => (on[t] ?? []).forEach((f) => f()) }, x);
  };
  const radios = [...html.matchAll(/<input type="radio" name="choice" value="([^"]*)"/g)].map((m) => el({ value: m[1], checked: true }));
  const buttons = [...html.matchAll(/<button data-choice="([^"]*)"/g)].map((m) => el({ dataset: { choice: m[1] } }));
  const has = (id: string) => new RegExp(`id="${id}"`).test(html);
  const ids: Record<string, unknown> = {
    ...(has("sign") ? { sign: el({ disabled: /id="sign"[^>]* disabled/.test(html) }) } : {}),
    ...(has("comment") ? { comment: el({ value: /<textarea id="comment"[^>]*>([^<]*)</.exec(html)?.[1] ?? "" }) } : {}),
    ...(has("kept") ? { kept: el() } : {}),
    ...(has("differently") ? { differently: el() } : {}),
    ...(has("differently-stop") ? { "differently-stop": el({ hidden: true }) } : {}),
    ...(has("conds") ? { conds: el({ append: () => undefined }), "cond-add": el(), "cond-text": el({ value: "" }), "cond-owner": el({ value: "" }), "cond-when": el({ value: "" }) } : {}),
  };
  const made: Array<{ dataset: { testid?: string }; className?: string; fire(t: string): void }> = [];
  const document = {
    addEventListener: () => undefined,
    getElementById: (id: string) => ids[id] ?? null,
    createElement: () => {
      const x = el({ append: () => undefined, dataset: {} });
      made.push(x);
      return x;
    },
    querySelector: (q: string) => (q === "input[name=choice]:checked" ? (radios.find((r) => (r as unknown as { checked: boolean }).checked) ?? null) : null),
    querySelectorAll: (q: string) => (q === "input[name=choice]" ? radios : q === "button[data-choice]" ? buttons : []),
  };
  new Function("acquireVsCodeApi", "document", script)(() => ({ postMessage: (m: Msg) => sent.push(m), getState: () => kept.state, setState: (x: unknown) => void (kept.state = JSON.parse(JSON.stringify(x))) }), document);
  const get = (id: string) => ids[id] as { disabled: boolean; hidden: boolean; value: string; removed: boolean; fire(t: string): void };
  /** Remove at the n-th of the conditions now listed (count of them), with its click going on to the list */
  const removeCondition = (n: number, count: number) => {
    const x = made.filter((b) => b.dataset.testid === "condition-remove").slice(-count)[n];
    assert.equal(x?.className, "secondary");
    x?.fire("click");
    get("conds").fire("click");
  };
  return { sent, get, removeCondition, press: (v: string) => (buttons as unknown as Array<{ dataset: { choice: string }; fire(t: string): void }>).find((b) => b.dataset.choice === v)?.fire("click"), choose: (v: string) => { for (const r of radios as unknown as Array<{ value: string; checked: boolean; fire(t: string): void }>) { r.checked = r.value === v; if (r.checked) r.fire("change"); } } };
}

test("the answer on the page: nothing is chosen, Sign is off until an option is; choice and comment go to the one sign dialog and are signed together", async () => {
  const decides: Array<Record<string, string>> = [];
  const { c, h, wb } = await window({ templates: realTemplates(), decides }, [], CALM);
  wb.openDecision(P1);
  const first = h.panels.at(-1);
  assert.ok(first?.onMessage);
  assert.ok(!/ checked/.test(first.html) && !/data-choice=/.test(first.html), "no option is chosen beforehand, and no button per option");
  assert.match(first.html, /data-testid="recommended"/);
  assert.ok(!/comment-kept/.test(first.html));
  const p = pageOf(first.html);
  assert.equal(p.get("sign").disabled, true);
  p.get("sign").fire("click");
  assert.deepEqual(p.sent, [], "without a choice Sign sends nothing");
  p.choose("b");
  assert.equal(p.get("sign").disabled, false);
  p.get("comment").value = "Only until March\n<b>then again</b>";
  p.get("comment").fire("input");
  assert.deepEqual(p.sent.map((m) => m["kind"]), ["draft"]);
  p.get("sign").fire("click");
  for (const m of p.sent.splice(0)) first.onMessage(m);
  await settle();
  assert.equal(h.dialogs.length, 1);
  assert.match(h.dialogs[0]?.title ?? "", /^Sign: .* on Which build\?$/);
  const plan = h.dialogs[0]?.view && "plan" in h.dialogs[0].view ? h.dialogs[0].view : undefined;
  assert.equal(plan?.plan.fields["choice"], "b");
  assert.equal(plan?.plan.fields["text"], "Only until March\n<b>then again</b>", "the dialog shows the comment");
  assert.equal(plan?.note, undefined, "and asks for no second one");
  assert.equal(c.state.says.length, 0, "Cancel signs nothing");
  // cancelled: the comment is kept, also over a reload, and it says so; the choice is made again
  wb.openDecision(P1);
  const again = h.panels.at(-1);
  assert.match(again?.html ?? "", /data-testid="answer-comment">Only until March\n&lt;b&gt;then again&lt;\/b&gt;<\/textarea>/);
  assert.match(again?.html ?? "", /You typed this comment before. It is not signed yet\./);
  assert.ok(!/ checked/.test(again?.html ?? ""));
  wb.openDecision(P2);
  assert.ok(!/Only until March/.test(h.panels.at(-1)?.html ?? ""), "each decision its own");
  h.answer = true;
  const q = pageOf(again?.html ?? "");
  q.choose("b");
  q.get("comment").value = " fine ";
  q.get("comment").fire("input");
  assert.equal(q.get("kept").removed, true);
  q.get("sign").fire("click");
  // the poll after the signature finds the decision taken: the page, where it stands, offers no second signature
  decides.push({ d: iri("9"), answers: P1, outcome: ACCEPT, choice: "b", text: "fine", s: `https://kton.dev/agent/${identity.person.keyId}`, by: "me", byTier: "self", when: "2026-12-01T00:00:00Z" });
  assert.equal(await wb.onDecisionAnswer({ ...PROPOSALS[0] }, q.sent.at(-1)), "signed");
  assert.deepEqual(c.state.says[0]?.fields, { outcome: ACCEPT, choice: "b", thread: `sha256:${HEX("5")}`, text: "fine" });
  const after = h.panels.at(-1);
  assert.deepEqual([after?.key, after?.reveal, after?.onMessage], [`decision:${P1}`, false, undefined]);
  assert.ok(!/answer-sign/.test(after?.html ?? "") && /fine/.test(after?.html ?? ""));
  assert.deepEqual(h.memo.get("kton.decision.comments"), [], "signed: no longer kept");
});

test("the answer on the page: Answer differently signs the comment as the answer, or asks for one; a choice that is no option, and a comment with no field for it, are refused", async () => {
  const { c, h, wb } = await window({ templates: realTemplates() }, [], CALM);
  h.answer = true;
  wb.openDecision(P2);
  const p = pageOf(h.panels.at(-1)?.html ?? "");
  p.get("comment").value = "Build 40";
  p.get("differently").fire("click");
  assert.equal(await wb.onDecisionAnswer({ ...PROPOSALS[1] }, p.sent[0]), "signed");
  assert.deepEqual(c.state.says[0]?.fields, { outcome: MODIFIED, thread: `sha256:${HEX("6")}`, text: "Build 40" });
  assert.equal(h.dialogs[0]?.title, "Sign: Answer differently on What next?");
  await wb.settled(); // this registry never lists the signed claim: the next read has the decision open again
  h.answer = { note: "typed there" };
  assert.equal(await wb.onDecisionAnswer({ ...PROPOSALS[1] }, { kind: "differently", comment: "  " }), "signed");
  assert.equal(c.state.says[1]?.fields?.["text"], "typed there");
  for (const bad of [{ kind: "sign", about: `sha256:${P1.slice(-64)}`, fields: { choice: "zz" } }, { kind: "sign", about: `sha256:${P2.slice(-64)}`, fields: { choice: "a" } }, { kind: "open" }, null, 3]) assert.equal(await wb.onDecisionAnswer({ ...PROPOSALS[0] }, bad), "failed");
  assert.equal(h.dialogs.length, 2, "refused before any dialog");
  const none = await window({ templates: realTemplates().map((x) => (x.name === "decides" ? { ...x, fields: Object.fromEntries(Object.entries(x.fields).filter(([k]) => k !== "text")) } : x)) }, [], CALM);
  none.wb.openDecision(P1);
  assert.ok(!/answer-comment|answer-differently/.test(none.h.panels.at(-1)?.html ?? ""), "no field to sign a comment in: none is asked");
  none.h.answer = true;
  assert.equal(await none.wb.onDecisionAnswer({ ...PROPOSALS[0] }, { kind: "sign", about: `sha256:${P1.slice(-64)}`, fields: { choice: "a" }, comment: "lost?" }), "failed");
  assert.match(none.h.outcomes.concat(none.h.errors.map((text) => ({ ok: false, text }))).map((x) => x.text).join(), /no free text field for the comment/);
  assert.equal(none.c.state.says.length, 0);
});

for (const [what, cfg] of [["without", {}], ["with", CALM]] as const) {
  test(`a signed decision, in a window ${what} the key: its page shows it as taken before the next read is over, the view it was opened from comes back, and the open views ask again`, async () => {
    const { h, ui, wb } = await window({ templates: realTemplates() }, [], cfg);
    const w = wb as unknown as { openTarget(t: object): unknown; packages: { claimsChanged(): number }; live: boolean; settled(): Promise<void>; afterOwnWrite(): void; ownPoll: Promise<void> };
    let asked = 0;
    w.packages.claimsChanged = () => ++asked;
    const back: string[][] = [];
    ui.activePanel = () => "view:briefing";
    ui.afterSigning = (_dialog, key) => void back.push([key]);
    // the read after the signature is held back
    let read = (): void => undefined;
    w.afterOwnWrite = () => void (w.ownPoll = new Promise<void>((r) => (read = r)));
    w.openTarget({ uri: P1 });
    const sign = (choice: string) => wb.onDecisionIntent({ ...PROPOSALS[0] }, { kind: "sign", about: `sha256:${P1.slice(-64)}`, fields: { answers: `sha256:${P1.slice(-64)}`, outcome: ACCEPT, choice } });
    h.answer = false;
    const n = h.panels.length;
    assert.equal(await sign("b"), "cancelled");
    assert.deepEqual([h.panels.length, back.length, asked], [n, 0, 0], "after Cancel nothing changes");
    h.answer = true;
    assert.equal(await sign("b"), "signed");
    const page = h.panels.at(-1);
    assert.deepEqual([page?.key, page?.reveal, page?.onMessage], [`decision:${P1}`, false, undefined], "in the same tab, not brought to the front");
    assert.match(page?.html ?? "", /data-testid="taken"><b>b · Build 41<\/b> · [^<]*\((self|unverified)\) · 20\d\d-\d\d-\d\dT\d\d:\d\d:\d\dZ</);
    assert.ok(!/data-choice=|answer-sign/.test(page?.html ?? ""), "no second signature is offered");
    assert.ok(!wb.openDecisions().some((d) => d["msg"] === P1), "no list has it as waiting");
    assert.deepEqual(back, [["view:briefing"]]);
    assert.equal(asked, 0, "the views ask once the claim is read");
    // then the page says what the claim says
    (wb as unknown as { decides: unknown[] }).decides = [{ d: iri("9"), answers: P1, outcome: ACCEPT, choice: "b", s: `https://kton.dev/agent/${identity.person.keyId}`, by: "me", byTier: "self", when: "2026-12-01T00:00:00Z" }];
    read();
    await settle();
    assert.equal(asked, 1);
    assert.match(h.panels.at(-1)?.html ?? "", /<b>b · Build 41<\/b> · me \(self\) · 2026-12-01T00:00:00Z</);
    assert.equal(h.panels.at(-1)?.reveal, false);
  });
}

test("the page with a button per option, drawn before the start has read the templates: its option is signed with the outcome the template gives it", async () => {
  const { c, h, wb } = await window({ templates: realTemplates() });
  const w = wb as unknown as { templates: unknown[] };
  const list = w.templates;
  w.templates = [];
  wb.openDecision(P1);
  const page = h.panels.at(-1);
  const p = pageOf(page?.html ?? "");
  w.templates = list;
  p.press("b");
  assert.equal((p.sent[0] as { fields: Record<string, string> }).fields["outcome"], undefined, "the page could not know it");
  h.answer = true;
  page?.onMessage?.(p.sent[0]);
  for (let i = 0; i < 20 && !c.state.says.length; i++) await settle();
  assert.deepEqual([c.state.says[0]?.fields?.["outcome"], c.state.says[0]?.fields?.["choice"]], [ACCEPT, "b"]);
});

test("a decision opened from a view, cancelled there, then signed by an act of the side bar: no view comes back", async () => {
  const { h, ui, wb } = await window({ templates: realTemplates() });
  const w = wb as unknown as { openTarget(t: object): unknown };
  const back: string[] = [];
  ui.activePanel = () => "view:briefing";
  ui.afterSigning = (_dialog, key) => void back.push(key);
  h.pickAnswer = "Reject…";
  for (const act of [() => wb.chooseOption(P1, "a"), () => wb.decideOption(P1, "a"), () => wb.decisionActions(`dv:${P1}`)]) {
    await wb.settled(); // this registry never lists the signed claim: the decision is open again
    await settle();
    w.openTarget({ uri: P1 });
    h.answer = { note: "" };
    assert.equal(await act(), "signed");
  }
  assert.deepEqual(back, []);
});

test("a signed decision: opened from the side bar no view comes back, also when a view opened it before; with change events the views are left to the event; the Archive's open list is drawn again in place", async () => {
  const { h, ui, wb } = await window({ templates: realTemplates() }, [], CALM);
  const w = wb as unknown as { openTarget(t: object): unknown; packages: { claimsChanged(): number }; live: boolean };
  let asked = 0;
  w.packages.claimsChanged = () => ++asked;
  const back: string[] = [];
  ui.activePanel = () => "view:briefing";
  ui.afterSigning = (_dialog, key) => void back.push(key);
  h.answer = true;
  const sign = (i: 0 | 1, comment = "") => wb.onDecisionAnswer({ ...PROPOSALS[i] }, i ? { kind: "differently", comment } : { kind: "sign", about: `sha256:${P1.slice(-64)}`, fields: { answers: `sha256:${P1.slice(-64)}`, outcome: ACCEPT, choice: "a" } });
  w.openTarget({ uri: P1 });
  wb.openDecision(P1);
  w.live = true;
  assert.equal(await sign(0), "signed");
  await wb.settled();
  await settle();
  assert.deepEqual([back, asked], [[], 0]);
  wb.openArchiveDecisions();
  const list = h.panels.at(-1);
  list?.onMessage?.({ kind: "open", id: P2 });
  assert.equal(await sign(1, "Build 40"), "signed");
  assert.deepEqual(back, ["archive:decisions"]);
  const row = (html = "") => new RegExp(`data-open="${P2}">[^<]*</a></td><td>[^<]*</td><td>([^<]*)<`).exec(html)?.[1];
  assert.deepEqual([row(list?.html), row(h.panels.filter((p) => p.key === "archive:decisions").at(-1)?.html)], ["waiting", "Modified"], "the list has it as taken at once");
  await wb.settled();
  await settle();
  const again = h.panels.filter((p) => p.key === "archive:decisions");
  assert.deepEqual([again.length, again[1]?.reveal, again[2]?.reveal], [3, false, false]);
});

test("the answer on the page: only in a window with the key; without one a button per option, as before", async () => {
  const { h, wb } = await window({ templates: realTemplates() });
  wb.openDecision(P1);
  assert.match(h.panels.at(-1)?.html ?? "", /data-choice="a"/);
  assert.ok(!/data-testid="(choices|answer-sign|answer-comment)"/.test(h.panels.at(-1)?.html ?? ""));
});

test("the answer on the page: opened before the start has read the templates, the answer is off and says so; then the page is drawn again where it stands", async () => {
  const { h, wb } = await window({ templates: realTemplates() }, [], CALM);
  const w = wb as unknown as { templates: unknown[]; tplPending: Promise<void> | undefined; tplSettled: boolean; cfg: Record<string, unknown> };
  const list = w.templates;
  for (const read of [true, false]) {
    let done = (): void => undefined;
    w.templates = [];
    w.tplSettled = false;
    w.tplPending = new Promise<void>((r) => (done = r));
    wb.openDecision(P1);
    const first = h.panels.at(-1);
    assert.match(first?.html ?? "", /data-testid="answer-reading"/);
    assert.equal((first?.html.match(/type="radio"[^>]* disabled/g) ?? []).length, (first?.html.match(/type="radio"/g) ?? []).length, "nothing can be chosen yet");
    if (read) w.templates = list;
    w.tplSettled = true;
    done();
    await settle();
    const then = h.panels.at(-1);
    assert.notEqual(then, first);
    assert.deepEqual([then?.key, then?.reveal, /answer-reading/.test(then?.html ?? ""), /answer-comment/.test(then?.html ?? "")], [`decision:${P1}`, false, false, read]);
  }
  const n = h.panels.length;
  await settle();
  assert.equal(h.panels.length, n, "drawn again once, also when the list could not be read");
});

test("the decision page with a button per option keeps typed conditions when it is built again from the same html (its tab was hidden), not when it is drawn anew", () => {
  const row = { ...PROPOSALS[0] } as Record<string, string>;
  const view = { conditions: { when: ["w"] } };
  const signed = (p: ReturnType<typeof pageOf>) => { p.press("a"); return (p.sent.at(-1) as { fields: Record<string, string> }).fields["conditions"]; };
  const html = decisionPage(row, "n1", view);
  const kept: { state?: unknown } = {};
  const p = pageOf(html, kept);
  assert.equal(signed(p), undefined);
  for (const text of ["until May", "only here"]) {
    p.get("cond-text").value = text;
    p.get("cond-add").fire("click");
  }
  const typed = signed(p);
  assert.match(typed ?? "", /until May.*only here/);
  assert.equal(signed(pageOf(html, kept)), typed, "the same conditions, in their order");
  // the list changed (Remove is a click inside it): what is there now is what is kept
  kept.state = undefined;
  p.get("conds").fire("click");
  assert.equal(signed(pageOf(html, kept)), typed);
  assert.equal(signed(pageOf(decisionPage(row, "n2", view), kept)), undefined, "a page drawn anew starts empty");
  // a decision that cannot be signed has no conditions, and its script runs
  assert.doesNotThrow(() => pageOf(decisionPage(row, "n1", { ...view, cannotSign: "no key" }), kept));
});

test("a condition typed but not added goes with the choice, on both pages, and is kept; Answer differently stops at it; a number is given once", () => {
  const row = { ...PROPOSALS[0] } as Record<string, string>;
  type C = { id: string; text: string; owner?: string };
  const last = (p: ReturnType<typeof pageOf>): C[] => JSON.parse((p.sent.at(-1) as { fields: Record<string, string> }).fields["conditions"] ?? "[]") as C[];
  const add = (p: ReturnType<typeof pageOf>, text: string, press = true) => {
    p.get("cond-text").value = text;
    if (press) p.get("cond-add").fire("click");
  };
  const pages: Array<[string, (p: ReturnType<typeof pageOf>) => void]> = [
    [decisionPage(row, "n1", { conditions: { when: ["w"] } }), (p) => p.press("a")],
    [decisionPage(row, "n1", { answer: { comment: true, differently: true }, conditions: { when: ["w"] } }), (p) => { p.choose("a"); p.get("sign").fire("click"); }],
  ];
  for (const [html, sign] of pages) {
    const kept: { state?: unknown } = {};
    const p = pageOf(html, kept);
    add(p, "   ", false);
    sign(p);
    assert.deepEqual(last(p), [], "an empty field is no condition");
    p.get("cond-owner").value = "lane-a";
    add(p, "until May", false);
    sign(p);
    assert.deepEqual(last(p).map((c) => [c.id, c.text, c.owner]), [["c1", "until May", "lane-a"]]);
    assert.deepEqual([p.get("cond-text").value, p.get("cond-owner").value], ["", ""], "it stands in the list now; the next one has no owner of its own yet");
    assert.match(html, /<button id="cond-add" class="secondary"/, "the strong colour is the decision's");
    sign(p);
    assert.equal(last(p).length, 1, "once");
    // the sign dialog hid the page and was cancelled: it is still there
    const again = pageOf(html, kept);
    sign(again);
    assert.deepEqual(last(again).map((c) => c.text), ["until May"]);
    // two, the first and then the last removed, another added: no number twice, also after the page was built again
    add(again, "second");
    again.removeCondition(0, 2);
    add(again, "third");
    sign(again);
    assert.deepEqual(last(again).map((c) => [c.id, c.text]), [["c2", "second"], ["c3", "third"]]);
    again.removeCondition(1, 2);
    const later = pageOf(html, kept);
    add(later, "fourth");
    sign(later);
    assert.deepEqual(last(later).map((c) => [c.id, c.text]), [["c2", "second"], ["c4", "fourth"]]);
  }
  const d = pageOf(pages[1]?.[0] ?? "");
  add(d, "until May", false);
  d.get("differently").fire("click");
  assert.deepEqual([d.get("differently-stop").hidden, d.sent], [false, []]);
});

test("the answer on the page: a page built again from the same html (its tab was hidden) has what was typed since; one drawn anew has the window's", () => {
  const row = { ...PROPOSALS[0] } as Record<string, string>;
  const answer = { comment: true, differently: true };
  const view = { answer: { ...answer, draft: "from before" }, conditions: { when: ["w"] } };
  const html = decisionPage(row, "n1", view);
  const kept: { state?: unknown } = {};
  const p = pageOf(html, kept);
  p.get("comment").value = "typed now";
  p.get("comment").fire("input");
  p.get("cond-text").value = "until May";
  p.get("cond-add").fire("click");
  const again = pageOf(html, kept);
  assert.equal(again.get("comment").value, "typed now");
  assert.equal(again.get("kept").removed, true, "it is not the one from before");
  assert.equal(again.get("sign").disabled, true, "the choice is made again");
  again.choose("a");
  again.get("sign").fire("click");
  const m = again.sent.at(-1) as { comment: string; fields: Record<string, string> };
  assert.equal(m.comment, "typed now");
  assert.match(m.fields["conditions"] ?? "", /until May/);
  // conditions belong to an option: Answer differently says so and sends nothing
  const n = again.sent.length;
  assert.equal(again.get("differently-stop").hidden, true);
  again.get("differently").fire("click");
  assert.deepEqual([again.get("differently-stop").hidden, again.sent.length], [false, n]);
  again.choose("b");
  assert.equal(again.get("differently-stop").hidden, true);
  // the same tab drawn anew, after a signature: the old state does not bring the signed comment back
  const anew = pageOf(decisionPage(row, "n2", { answer, conditions: { when: ["w"] } }), kept);
  assert.equal(anew.get("comment").value, "");
  anew.get("differently").fire("click");
  assert.deepEqual(anew.sent, [{ kind: "differently", comment: "" }]);
  // emptied after it was there: stays empty
  p.get("comment").value = "";
  p.get("comment").fire("input");
  assert.equal(pageOf(html, kept).get("comment").value, "");
  // information only stands below the answer, in the closed details
  const w = { decidesWith: { template: "decides", why: "x" } };
  const order = (h: string) => ["guard", "decides-with", "choices", "answer-sign", "option-a"].filter((x) => h.includes(`data-testid="${x}"`)).sort((x, y) => h.indexOf(`data-testid="${x}"`) - h.indexOf(`data-testid="${y}"`));
  assert.deepEqual(order(decisionPage(row, "n", { ...w, answer })), ["choices", "option-a", "answer-sign", "guard", "decides-with"]);
  assert.deepEqual(order(decisionPage(row, "n", w)), ["option-a", "guard", "decides-with"]);
});

test("a decision's page helps to decide: what it is, what changes, the options, the recommendation with its reason, the risk; the rest is in closed details", () => {
  const row = { msg: `https://kton.dev/o/${"1".repeat(64)}`, title: "T", text: "First part.\n\nSecond <part>.", why: "It is quick.", changes: "You sign less.", risk: "It comes late.", fullText: "the technical part", recommended: "a", options: JSON.stringify([{ id: "a", label: "Now", consequence: "today" }, { id: "b", label: "Later" }]) };
  const w = { decidesWith: { template: "decides", why: "x" } };
  const inOrder = (h: string, ...marks: string[]) => {
    for (const m of marks) assert.equal(h.split(m).length, 2, `${m} once`);
    const at = marks.map((m) => h.indexOf(m));
    assert.deepEqual(at, [...at].sort((a, b) => a - b));
  };
  const answered = decisionPage(row, "n", { ...w, answer: { comment: true, differently: true } });
  inOrder(answered, "First part.", ">What changes<", "You sign less.", 'data-testid="consequence-a"', ">Recommended: a · Now<", "It is quick.", ">If the recommendation is wrong<", "It comes late.", 'data-testid="answer-comment"', 'data-testid="answer-sign"', "<details ", "the technical part", 'data-testid="guard"', 'data-testid="decides-with"', "</details>");
  const buttons = decisionPage(row, "n", w);
  inOrder(buttons, "First part.", ">What changes<", 'data-testid="consequence-a"', ">Recommended: a · Now<", "It is quick.", ">If the recommendation is wrong<", "<details ", "the technical part", "</details>");
  const taken = takenPage(row, [{ choice: "a", by: "me", byTier: "self", when: "2026-12-25T10:00:00Z" }], "n");
  inOrder(taken, "First part.", ">What changes<", ">Options<", ">Recommended: a · Now<", "It is quick.", ">If the recommendation is wrong<", "<details ", "the technical part", "</details>");
  for (const h of [answered, buttons, taken]) {
    assert.match(h, /class="box para" data-testid="proposal-text">First part\.\n\nSecond &lt;part&gt;\.</);
    assert.ok(h.includes(".para{white-space:pre-line}") && !/<details[^>]*open/.test(h));
    assert.ok(h.includes("<summary>Full text and details</summary>"), "the closed line names the proposer's own words");
  }
  // a proposal without the new fields: no empty heading; the reason has a heading of its own when no option is recommended
  const old: Record<string, string> = { msg: row.msg, title: "T", text: "x", why: "It is quick.", options: row.options };
  for (const r of [old, { ...old, changes: " ", risk: "", fullText: "" }]) {
    const h = decisionPage(r, "n", w);
    inOrder(h, 'data-testid="consequence-a"', ">Why<", "It is quick.", "<details ", "<summary>Details</summary>");
    inOrder(takenPage(r, [], "n"), ">Options<", ">Why<", "It is quick.");
    assert.ok(!/What changes|If the recommendation is wrong|Recommended:|full-text/.test(h));
    assert.ok(!/<details |What changes|If the recommendation is wrong/.test(takenPage(r, [], "n")));
  }
  assert.ok(!decisionPage({ ...old, why: "" }, "n", w).includes('data-testid="why"'));
  // every word of the proposal is text, never markup
  const bad = { ...row, text: "<i>1", why: "<i>2", changes: "<i>3", risk: "<i>4", fullText: "<i>5", options: JSON.stringify([{ id: "a", label: "<i>6", consequence: "<i>7" }]) };
  for (const h of [decisionPage(bad, "n", { ...w, answer: { comment: true, differently: true } }), decisionPage(bad, "n", w), takenPage(bad, [], "n")]) {
    assert.ok(!h.includes("<i>"));
    for (const i of [1, 2, 3, 4, 5, 6, 7]) assert.ok(h.includes(`&lt;i&gt;${i}`), `field ${i} is shown`);
  }
  assert.ok(!/>Why</.test(decisionPage({ ...old, why: "" }, "n", w)));
  // what stops the person or changes what is signed stands above the choice; what a button does, where the buttons are
  for (const answer of [undefined, { comment: true, differently: true }]) {
    const a = answer ? { answer } : {};
    inOrder(decisionPage(row, "n", { cannotSign: "no key", ...a }), "no key", 'data-testid="consequence-a"', "<details ");
    inOrder(decisionPage(row, "n", { decidesWith: { cannot: "no template" }, ...a }), "no template", 'data-testid="consequence-a"');
    const c = decisionPage(row, "n", { ...w, conditions: { when: ["w"] }, ...a });
    assert.equal(c.split('data-testid="conditions"').length, 2, "one box");
    // before Sign… where the page has it; where a click on an option opens the sign dialog at once, above the options, and it says so
    if (answer) inOrder(c, 'data-testid="consequence-b"', ">Recommended", "If the recommendation is wrong", 'data-testid="conditions"', "what must hold for the option you choose", 'data-testid="answer-comment"', 'data-testid="answer-sign"');
    else inOrder(c, 'data-testid="conditions"', "Read the options below first. Choosing one opens the sign dialog, so add your conditions before you choose.", 'data-testid="consequence-a"');
    assert.ok(!decisionPage(row, "n", { cannotSign: "no key", ...a }).includes("opens the sign dialog"));
  }
  inOrder(buttons, 'data-testid="consequence-b"', "Choosing opens the sign dialog", ">Recommended");
  inOrder(answered, 'data-testid="answer-sign"', "Sign… opens the sign dialog", "<details ");
});

test("the answer on the page: the window keeps the 20 newest unsigned comments", async () => {
  const { h, wb } = await window({ templates: realTemplates() }, [], CALM);
  for (let i = 0; i < 25; i++) await wb.onDecisionAnswer({ ...PROPOSALS[0], msg: `sha256:${String(i).padStart(64, "0")}` }, { kind: "draft", comment: `c${i}` });
  const v = h.memo.get("kton.decision.comments") as Array<[string, string]>;
  assert.deepEqual([v.length, v[0]?.[1], v.at(-1)?.[1]], [20, "c5", "c24"]);
});
