// The VS Code layer's behaviour, without VS Code: the controller against a fake transport and host.
// Test names start with the flow step of the shell flows (S1–S10) they stand for, where there is one.
import { CachedRead } from "../src/startup-cache.js";
import { createHash } from "node:crypto";
import { test } from "node:test";
import assert from "node:assert/strict";
import { loadBuiltin } from "../src/composition/qm-area.js";
import { Workbench, DEFAULT_CONFIG, SINCE_DAYS, claimSubject, messageLabel } from "../src/ui/controller.js";
import { listed, PKGS, reader } from "./pkg-helpers.js";
import type { TreeNode, UiHost, StatusId, ViewId } from "../src/ui/host.js";
import { rowsOf } from "../src/ui/queries.js";
import { waitingAnswers as kr_wa, waitingSince as kr_ws } from "../src/ui/waiting.js";
import { decisionPage, esc, signDialogPage } from "../src/ui/pages.js";
import { noSurfaces, TreeSurfaces, type Surface } from "../src/ui/surfaces.js";
import type { ActPick, EvidenceItem, EvidencePick } from "../src/ui/evidence.js";
import { REMOVED_NOTE } from "../src/ui/evidence.js";
import { parseSessionTree } from "../src/transport/setup.js";
import { CliTransport } from "../src/transport/cli.js";
import { mkdtempSync, mkdirSync, readFileSync, writeFileSync, chmodSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { AskRequest, AskResult, Outcome, SayRequest, SayResult, TemplateInfo, Transport } from "../src/transport/port.js";
import { TransportError, TransportTimeout } from "../src/transport/port.js";
import type { WindowIdentity } from "../src/identity.js";
import type { UiListing } from "../src/packages/listing.js";
import { Scheduler, type Clock } from "../src/poll.js";
import { workbenchCommands } from "../src/ui/commands.js";
import { CMD } from "../src/ui/controller.js";

/** the Inbox's open messages: an empty Inbox shows one "Nothing open" line, which is no message */
const openIn = (nodes: readonly { readonly id: string }[] | undefined) => (nodes ?? []).filter((n) => n.id !== "empty-inbox");


const HEX = (c: string) => c.repeat(64);
const iri = (c: string) => `https://kton.dev/o/${HEX(c)}`;
const sha = (c: string) => `sha256:${HEX(c)}`;
const P1 = iri("1");
const P2 = iri("6");
const M1 = iri("2");
const M2 = iri("3");
const OPTIONS = JSON.stringify([{ id: "a", label: "Build 39", consequence: "the tested build" }, { id: "b", label: "Build 41", consequence: "newer, untested" }]);

// The query folder holds only display queries; decides and answers come by name from a package.
const queries = new Map([
  ["proposals", "N proposals"],
  ["messages", "N messages"],
]);
/** decisions@1 (revision 2) as the cockpit admits it: its controls and templates (copies of packages/decisions in test/fixtures/neutral) */
const DECISIONS = () => listed(join(process.cwd(), "test", "fixtures", "neutral", "decisions"), "decisions");
/** threads@1 (revision 2) as the cockpit admits it: its reply and end controls and the templates they sign (copies of packages/threads) */
const THREADS = () => listed(join(process.cwd(), "test", "fixtures", "neutral", "threads"), "threads");
const PROPOSES = "https://kton.dev/v/decisions/proposes";
/** decisions@1's templates as the cockpit lists them (revision 2: decides and withdraws answer proposes) */
const DECISION_TEMPLATES: TemplateInfo[] = [
  { name: "proposes", package: "decisions", predicate: PROPOSES, fields: { title: { type: "string", required: true }, text: { type: "string", required: true }, why: { type: "string", required: true }, options: { type: "string", required: true }, recommended: { type: "string" }, decider: { type: "string" }, fullText: { type: "string" } } },
  { name: "decides", package: "decisions", predicate: "https://kton.dev/v/decisions/decides", answers: "proposes", fields: { outcome: { type: "enum", required: true, values: ["https://schema.org/AcceptAction", "https://schema.org/RejectAction", "https://kton.dev/v/decisions/Modified"] }, choice: { type: "string" }, text: { type: "string" }, via: { type: "string" }, thread: { type: "ref" } } },
  { name: "withdraws", package: "decisions", predicate: "https://kton.dev/v/decisions/withdraws", answers: "proposes", fields: { text: { type: "string" }, thread: { type: "ref" } } },
];
const PKID = "1111222233334444"; // the window's person claim key id
const AKID = "aaaabbbbccccdddd"; // its agent claim key id
const agentIri = (kid: string) => `https://kton.dev/agent/${kid}`;

const TEMPLATES: TemplateInfo[] = [
  { name: "decides", fields: { answers: { type: "ref", required: true }, outcome: { type: "enum", required: true, values: ["https://schema.org/AcceptAction", "https://schema.org/RejectAction"] }, choice: { type: "string" } } },
  { name: "done", fields: { answers: { type: "ref" }, outcome: { type: "string", required: true } } },
  { name: "requests", fields: { area: { type: "string", required: true }, title: { type: "string", required: true }, text: { type: "string", required: true }, why: { type: "string" } } },
  { name: "announces", fields: { area: { type: "string", required: true }, title: { type: "string", required: true }, text: { type: "string", required: true }, why: { type: "string", required: true } } },
];

const identity: WindowIdentity = {
  hintName: "qa-decider",
  person: { role: "person", keyName: "qa-decider", keyId: PKID },
  agent: { role: "agent", keyName: "qa-decider-agent", keyId: AKID },
};

class FakeTransport implements Transport {
  says: SayRequest[] = [];
  templateList: TemplateInfo[] = [...TEMPLATES, ...DECISION_TEMPLATES];
  sayError: Error | undefined;
  sayErrors: Error[] = [];
  /** Queued answers for say (refusals, pending); each call takes one before the default answer. */
  sayOutcomes: Outcome<SayResult>[] = [];
  sayCalls = 0;
  askError: Error | undefined;
  answers: Record<string, Array<Record<string, string>>> = {
    "N proposals": [
      { msg: P1, area: "qa", title: "Which build?", text: "Two candidates", why: "seed", options: OPTIONS, recommended: "a", from: "qa-requestor-claims", fromTier: "self", when: "2026-11-18T10:00:00Z" },
      { msg: P2, area: "qa", title: "Agent decided this one", text: "t", why: "seed", options: OPTIONS, from: "qa-requestor-claims", fromTier: "self", when: "2026-11-18T10:30:00Z" },
    ],
    // an agent key's decides about P2: a record, never a decision (review check 7, S4.5)
    "N decides": [{ d: iri("8"), answers: P2, outcome: "https://schema.org/AcceptAction", choice: "a", s: agentIri(AKID), by: "qa-decider-agent-claims", byTier: "agent", when: "2026-11-18T11:00:00Z" }],
    "N messages": [
      { msg: M1, kind: "https://example.org/v/requests", area: "qa", title: "Check the notes", text: "t", from: "qa-requestor-claims", fromTier: "self", when: "2026-11-18T09:00:00Z" },
      { msg: M2, kind: "https://example.org/v/announces", area: "ops", title: "Answered one", text: "t", from: "qa-requestor-claims", fromTier: "self", when: "2026-11-18T08:00:00Z" },
    ],
    "N answers": [{ d: iri("4"), answers: M2, outcome: "done", s: agentIri(PKID), by: "qa-decider-claims", byTier: "self" }],
  };
  asked: AskRequest[] = [];
  /** cockpit #405: the warnings every ask answer carries (the own key is in no trust tier) */
  askWarnings: string[] = [];
  /** `ask kept`: undefined is a cockpit that does not know the query (an older one) */
  kept: import("../src/transport/port.js").KeptAnswer | undefined;
  async ask(req: AskRequest): Promise<Outcome<AskResult>> {
    if (this.askError) throw this.askError;
    this.asked.push(req);
    if (req.query === "kept") {
      if (!this.kept) return { ok: false, refusal: { code: "argument", reason: 'unknown query "kept" (must be one of: record, producer, uses, lineage, reproductions, about, by, scope, ray, sparql, feed)' } };
      return { ok: true, value: { query: "kept", ref: "", raw: "", kept: this.kept } };
    }
    // a named query (from an admitted package) answers under "N <name>", a query text under itself
    const key = req.name !== undefined ? `N ${req.name}` : (req.sparql ?? "");
    // decisions@1 (revision 2) gives every proposals row its type, the predicate of the claim (a row that names one keeps it)
    const rows = key === "N proposals" ? (this.answers[key] ?? []).map((r) => ({ type: PROPOSES, ...r })) : (this.answers[key] ?? []);
    return { ok: true, value: { query: "sparql", ref: "", raw: "", sparql: { rows, ...(this.truncated.has(key) ? { truncated: true } : {}) }, ...(this.askWarnings.length ? { warnings: this.askWarnings } : {}) } };
  }
  /** the answers (by their "N <name>" key) the cockpit cut at its limit: `sparql.truncated` */
  truncated = new Set<string>();
  /** the --expect-* values of every say (SPEC §8.5), kept apart from says so they read as before */
  expects: Array<Pick<SayRequest, "expectTemplate" | "expectRevision" | "expectPredicate">> = [];
  async say(full: SayRequest): Promise<Outcome<SayResult>> {
    const { expectTemplate, expectRevision, expectPredicate, ...req } = full;
    this.expects.push({ ...(expectTemplate ? { expectTemplate } : {}), ...(expectRevision ? { expectRevision } : {}), ...(expectPredicate ? { expectPredicate } : {}) });
    const e = this.sayErrors.shift() ?? this.sayError;
    if (e) throw e;
    this.sayCalls++;
    const queued = this.sayOutcomes.shift();
    if (queued) {
      if (queued.ok) this.says.push(req);
      return queued;
    }
    this.says.push(req);
    return { ok: true, value: { claimId: sha("9"), confirmation: "registered" } };
  }
  /** a cockpit before v0.5.5: say --json lists no hash and no revision */
  legacyListing = false;
  async templates(): Promise<Outcome<TemplateInfo[]>> {
    if (this.legacyListing) return { ok: true, value: this.templateList.map(({ hash: _h, revision: _r, ...t }) => t) };
    return { ok: true, value: this.templateList.map((t) => ({ hash: `sha256:${"e".repeat(64)}`, ...(t.package !== undefined ? { revision: `sha256:${"f".repeat(64)}` } : {}), ...t })) };
  }
  publish(): never { throw new Error("not used"); }
  workflowRun(): never { throw new Error("not used"); }
  install(): never { throw new Error("not used"); }
  /** the named queries the admitted packages bring (`ask --json`): the inbox asks each by name from its package (ADR-035) */
  queryList: import("../src/transport/port.js").QueryInfo[] = [
    { name: "proposals", parameters: [], package: "decisions" },
    { name: "decides", parameters: [], package: "decisions" },
    { name: "messages", parameters: [], package: "threads" },
    { name: "answers", parameters: [], package: "threads" },
  ];
  async list(): Promise<Outcome<import("../src/transport/port.js").Listing>> { return { ok: true, value: { templates: this.templateList, queries: this.queryList, workflows: [] } }; }
  doctor(): never { throw new Error("not used"); }
  version(): never { throw new Error("not used"); }
  /** the admitted packages: decisions@1's controls (ADR-035: a decision signs with its package's control of kind decision) */
  packageFixtures = [DECISIONS()];
  async uiList(): Promise<Outcome<UiListing>> { return { ok: true, value: { packages: this.packageFixtures.map((f) => f.pkg) } }; }
  uiCat(pkg: string, h: string): Promise<Uint8Array> { return reader(...this.packageFixtures)(pkg, h); }
  federationList(): never { throw new Error("not used"); }
  trustList(): never { throw new Error("not used"); }
  /** the folder config `config --json` shows (claims.scopes for compose's about) */
  configValue: Record<string, unknown> = {};
  async configGet(): Promise<Outcome<import("../src/transport/setup.js").ConfigShown>> { return { ok: true, value: { path: "/r/.kton/cockpit.config.json", sessionId: "s", config: this.configValue } }; }
  indexStatus(): never { throw new Error("not used"); }
  indexRegistries(): never { throw new Error("not used"); }
  graph(): never { throw new Error("not used"); }
}

class FakeHost implements UiHost {
  status = new Map<StatusId, string>();
  statusHistory: string[] = [];
  statusCommand = new Map<StatusId, string | undefined>();
  installed = new Set<string>();
  external: string[] = [];
  trees: Record<string, readonly TreeNode[]> = {};
  panels: Array<{ key: string; html: string; onMessage?: (m: unknown) => void }> = [];
  closed: string[] = [];
  repoRoot?: string | undefined;
  signedOpened: Array<{ title: string; name: string; hex: string; text: string; beside?: boolean }> = [];
  compared: Array<{ title: string; working: string; hex: string; text: string; beside?: boolean }> = [];
  async openSigned(a: { title: string; name: string; hex: string; bytes: Buffer; beside: boolean }): Promise<string> { this.signedOpened.push({ title: a.title, name: a.name, hex: a.hex, text: a.bytes.toString(), beside: a.beside }); return "opened"; }
  async compareSigned(a: { title: string; working: string; hex: string; bytes: Buffer; beside: boolean }): Promise<string> { this.compared.push({ title: a.title, working: a.working, hex: a.hex, text: a.bytes.toString(), beside: a.beside }); return "compared"; }
  dialogs: Array<{ id: string; title: string; detail: string }> = [];
  outcomes: Array<{ id?: string; ok: boolean; text: string; close?: true }> = [];
  confirmAnswer = false;
  picks: string[] = [];
  inputs: string[] = [];
  infos: string[] = [];
  errors: string[] = [];
  logs: string[] = [];
  statusTip = new Map<StatusId, string | undefined>();
  statusTone = new Map<StatusId, string | undefined>();
  setStatus(id: StatusId, text: string, tip?: string, command?: string, tone?: "warning"): void { this.status.set(id, text); this.statusTip.set(id, tip); this.statusTone.set(id, tone); this.statusHistory.push(text); this.statusCommand.set(id, command); }
  setTree(view: ViewId, nodes: readonly TreeNode[]): void { this.trees[view] = nodes; }
  reveals: boolean[] = [];
  showPanel(key: string, _t: string, html: string, onMessage?: (m: unknown) => void, reveal = true): void {
    this.panels.push(onMessage ? { key, html, onMessage } : { key, html });
    this.reveals.push(reveal);
  }
  openPanels(): string[] { return [...new Set(this.panels.map((p) => p.key))].filter((k) => !this.closed.includes(k)); }
  closePanel(key: string): void { this.closed.push(key); }
  restored: string[] = [];
  takeRestored(): string[] { return this.restored.splice(0); }
  compositions: Array<{ key: string; onMessage: (m: unknown) => void; posted: unknown[]; viewers: number; restorable?: boolean | undefined }> = [];
  showComposition(key: string, _t: string, viewers: readonly { module: string }[], onMessage: (m: unknown) => void, restorable?: boolean) {
    const c = { key, onMessage, posted: [] as unknown[], viewers: viewers.length, restorable };
    this.compositions.push(c);
    return { post: (m: unknown) => void c.posted.push(m), urls: new Map(viewers.map((v) => [v.module, `served:${v.module}`])) };
  }
  showLeaf(key: string, _t: string, leaf: { viewer: string }, onMessage: (m: unknown) => void) {
    const c = { key, onMessage, posted: [] as unknown[], viewers: 1, leaf: leaf.viewer };
    this.compositions.push(c);
    return { post: (m: unknown) => void c.posted.push(m) };
  }
  signGate?: Promise<void>;
  views: unknown[] = [];
  async signDialog(id: string, title: string, detail: string, _person?: string, view?: unknown): Promise<boolean> { this.dialogs.push({ id, title, detail }); this.views.push(view); if (this.signGate) await this.signGate; return this.confirmAnswer; }
  signOutcome(id: string, ok: boolean, text: string, _note?: unknown, opts?: { close?: boolean }): void { this.outcomes.push({ id, ok, text, ...(opts?.close ? { close: true as const } : {}) }); }
  externalFails?: string;
  async runExternal(ext: string, cmd: string): Promise<boolean> { if (!this.installed.has(ext)) return false; if (this.externalFails) throw new Error(this.externalFails); this.external.push(cmd); return true; }
  preselects: Array<string | undefined> = [];
  async pick(_t?: string, _items?: readonly string[], preselect?: string): Promise<string | undefined> { this.preselects.push(preselect); return this.picks.shift(); }
  async input(): Promise<string | undefined> { this.inputAsked++; return this.inputs.shift(); }
  inputAsked = 0;
  problemLists: Array<import("../src/ui/host.js").ProblemsList> = [];
  showProblems(v: import("../src/ui/host.js").ProblemsList): void { this.problemLists.push(v); }
  panelPosts: Array<{ key: string; msg: Record<string, unknown> }> = [];
  postToPanel(key: string, msg: unknown): void { this.panelPosts.push({ key, msg: msg as Record<string, unknown> }); }
  refPicks: Array<{ title: string; placeholder: string; items: readonly import("../src/ui/refs.js").RefPickItem[] }> = [];
  refChoice: string | undefined;
  refActive: Array<string | undefined> = [];
  async pickReference(title: string, placeholder: string, items: readonly import("../src/ui/refs.js").RefPickItem[], active?: string): Promise<string | undefined> { this.refPicks.push({ title, placeholder, items }); this.refActive.push(active); return this.refChoice; }
  pickedFile: string | undefined;
  files = new Set<string>();
  async pickFile() { return this.pickedFile; }
  async fileExists(p: string) { return this.files.has(p); }
  commitFacts = new Map<string, { sha: string; subject: string; author: string; date: string }>();
  recents = new Map<string, Array<{ sha: string; subject: string; author: string; date: string }> | "ownership">();
  async commitFact(repo: string, sha: string) { return this.commitFacts.get(`${repo}@${sha}`); }
  async recentCommits(repo: string) { const c = this.recents.get(repo); if (c === "ownership") return { why: `${repo} refused`, reason: "ownership" as const }; return c ? { commits: c } : { why: `source not available on this host: ${repo} has no mirror here` }; }
  copied: string[] = [];
  async copyText(t: string): Promise<void> { this.copied.push(t); }
  supportProblems: Array<{ count: number; items: Array<{ kind: string; where: string; message: string }> }> = [];
  setProblems(v: { count: number; items: Array<{ kind: string; where: string; message: string }> }): void { this.supportProblems.push(v); }
  logOpened = 0;
  openLog(): void { this.logOpened++; }
  evidenceQueue: Array<(p: EvidencePick) => readonly EvidenceItem[] | undefined> = [];
  evidenceSeen: EvidencePick[] = [];
  async pickEvidence(p: EvidencePick): Promise<readonly EvidenceItem[] | undefined> { this.evidenceSeen.push(p); return this.evidenceQueue.shift()?.(p); }
  verifyAnswer: "ok" | "no-folder" | { why: string } = "ok";
  verified: Array<{ run: string; name: string; sha256: string }> = [];
  async verifyArtifact(t: { run: string; name: string; sha256: string }): Promise<"ok" | "no-folder" | { why: string }> { this.verified.push(t); return this.verifyAnswer; }
  info(t: string): void { this.infos.push(t); }
  warns: string[] = [];
  warn(t: string): void { this.warns.push(t); }
  error(t: string): void { this.errors.push(t); }
  statusMessages: string[] = [];
  statusSticky: boolean[] = [];
  statusNow = "";
  statusMessage(t: string, o?: { readonly sticky?: boolean; readonly onlyIf?: string }): void {
    if (o?.onlyIf !== undefined && this.statusNow !== o.onlyIf) return;
    this.statusNow = t;
    this.statusMessages.push(t);
    this.statusSticky.push(!!o?.sticky);
  }
  notices: Array<{ text: string; closed: boolean }> = [];
  waitNotice(text: string): { close(): void } {
    const n = { text, closed: false };
    this.notices.push(n);
    return { close: () => void (n.closed = true) };
  }
  log(l: string): void { this.logs.push(l); }
}

const manualClock: Clock = { now: () => 0, setTimeout: () => 0, clearTimeout: () => undefined };

const SURFACES = [
  { name: "core", label: "core", areas: ["qa"], sessions: ["qa-session"] },
  { name: "ops", label: "ops", areas: ["ops", "infra"], sessions: ["ops-session"] },
];

async function setup(cfg: Partial<typeof DEFAULT_CONFIG> = {}, t: Transport = new FakeTransport(), id: WindowIdentity = identity) {
  const h = new FakeHost();
  const wb = new Workbench(t, h, queries, id, { ...DEFAULT_CONFIG, surfaceSource: { surfaces: async () => SURFACES }, lockRetry: { attempts: 3, delayMs: 1 }, ...cfg }, new Scheduler(manualClock));
  await wb.start();
  await wb.refresh();
  return { t: t as FakeTransport, h, wb };
}
const decisionIntent = (choice: string, extra: Record<string, string> = {}) => ({ kind: "sign", about: sha("1"), fields: { answers: sha("1"), outcome: "https://schema.org/AcceptAction", choice, ...extra } });

test("S1.1: status bar shows who the window is, not checked without an identity verb, and test mode; decisions waiting apart from the inbox", async () => {
  const { h } = await setup();
  const s = h.status.get("identity") ?? "";
  assert.equal(s, "as qa-decider · not checked");
  assert.ok(!/qa-requestor/.test(s), "no name comes from a claim's signer");
  assert.equal(h.status.get("mode"), "TEST MODE");
  assert.match(h.status.get("poll") ?? "", /^poll 30 s · 1 open$/);
  // proposals are not inbox messages: their own item, singular/plural, a click shows the Decisions view
  assert.equal(h.status.get("decisions"), "2 unread decisions");
  assert.equal(h.statusCommand.get("decisions"), "ktonWorkbench.decisions.focus");
});

test("S1.3: a signer the view gives no tier for is shown as unknown, never by its label", async () => {
  const t = new FakeTransport();
  t.answers["N messages"] = [{ msg: M1, kind: "https://example.org/v/requests", area: "qa", title: "From outside", text: "t", from: "outsider-claims", when: "x" }];
  const { h, wb } = await setup({}, t);
  assert.match((h.trees["inbox"] ?? [])[0]?.description ?? "", /unknown signer/);
  assert.ok(!/outsider/.test((h.trees["inbox"] ?? [])[0]?.description ?? ""));
  wb.openThread(M1);
  assert.match(h.panels.at(-1)?.html ?? "", /from unknown signer/);
});

test("S1.5: no identity file: reading works, every signing control is disabled and nothing reaches say", async () => {
  const { t, h, wb } = await setup({}, new FakeTransport(), { ...identity, hintName: "" });
  assert.equal(h.status.get("identity"), "no identity file: reading only");
  assert.equal((h.trees["inbox"] ?? []).length, 1, "reading works");
  const opt = (h.trees["home"] ?? [])[0]?.children?.[0]?.children?.[0];
  assert.equal(opt?.disabled, true);
  wb.openDecision(P1);
  assert.match(h.panels.at(-1)?.html ?? "", /data-testid="cannot-sign"[^>]*>This checkout has no identity file/);
  assert.match(h.panels.at(-1)?.html ?? "", /data-choice="a"[^>]* disabled/);
  h.confirmAnswer = true;
  assert.equal(await wb.chooseOption(P1, "a"), "failed");
  assert.equal(h.dialogs.length, 0);
  assert.equal(t.says.length, 0);
});

test("S1.5: after a rebuild (identity file back) the open panels are rendered again, in place, with the new identity", async () => {
  const before = await setup({}, new FakeTransport(), { ...identity, hintName: "" });
  before.wb.openDecision(P1);
  before.wb.stop();
  // the host's panels stay open; the new workbench is told which
  const h = before.h;
  const wb = new Workbench(new FakeTransport(), h, queries, identity, { ...DEFAULT_CONFIG, surfaceSource: { surfaces: async () => SURFACES } }, new Scheduler(manualClock));
  await wb.start(h.openPanels());
  const n = h.panels.length;
  await wb.refresh();
  assert.equal(h.panels.length, n + 1, "rendered again after the first good poll");
  assert.equal(h.panels.at(-1)?.key, `decision:${P1}`);
  assert.ok(!/cannot-sign/.test(h.panels.at(-1)?.html ?? ""), "signing is enabled again");
  assert.equal(h.reveals.at(-1), false, "in place: the focus does not move");
  await wb.refresh();
  assert.equal(h.panels.length, n + 1, "only once");
});

test("S1.7: a missing person or agent key is named, and neither key stands in for the other", async () => {
  const noPerson = await setup({}, new FakeTransport(), { ...identity, person: { role: "person", keyName: "", keyId: "" } });
  assert.match(noPerson.h.status.get("identity") ?? "", /^person key missing · agent key qa-decider-agent · test$/);
  noPerson.h.confirmAnswer = true;
  assert.equal(await noPerson.wb.chooseOption(P1, "a"), "failed");
  assert.match(noPerson.h.errors.at(-1) ?? "", /no person key.*agent key never stands in/);
  assert.equal(noPerson.t.says.length, 0);

  const noAgent = await setup({}, new FakeTransport(), { ...identity, agent: { role: "agent", keyName: "", keyId: "" } });
  assert.match(noAgent.h.status.get("identity") ?? "", /^person key qa-decider · agent key missing · test$/);
  noAgent.h.picks = ["announces"];
  assert.equal(await noAgent.wb.sayCommand(), "failed");
  assert.match(noAgent.h.errors.at(-1) ?? "", /no agent key.*person key never stands in/);
  assert.equal(noAgent.t.says.length, 0);
  noAgent.h.confirmAnswer = true;
  assert.equal(await noAgent.wb.chooseOption(P1, "b"), "signed", "decisions still work with the person key");
  assert.equal(noAgent.t.says[0]?.as, "qa-decider");
});

test("S2.1/S2.2: Home counts decisions and open messages; Inbox leaves out answered ones; a thread shows its claim id", async () => {
  const { h, wb } = await setup();
  const home = h.trees["home"] ?? [];
  assert.equal(home[0]?.description, "2 unread decisions");
  assert.equal(home[0]?.children?.[0]?.command?.id, "ktonWorkbench.openDecision");
  assert.equal(home.find((n) => n.id === "inbox")?.description, "1 unread message");
  assert.equal(home.find((n) => n.id === "answers")?.description, "0", "no answers to wait for");
  assert.deepEqual((h.trees["inbox"] ?? []).map((n) => n.label), ["Check the notes"]);
  wb.openThread(M1);
  assert.match(h.panels.at(-1)?.html ?? "", /data-testid="claim-id">sha256:2{64}</);
});

/** threads@1's posts and closes, as the cockpit lists them (ADR-035: an answer replies on the thread or ends it) */
const THREAD_TEMPLATES: TemplateInfo[] = [
  { name: "posts", package: "threads", predicate: "https://kton.dev/v/threads/posts", fields: { text: { type: "string", required: true }, to: { type: "string" }, kind: { type: "string" }, title: { type: "string" }, cites: { type: "ref" } } },
  { name: "closes", package: "threads", predicate: "https://kton.dev/v/threads/closes", fields: { outcome: { type: "string", required: true }, text: { type: "string" }, ref: { type: "string" } } },
];

test("S2.3/S2.6 (ADR-035 §5): an answer replies on the thread or ends it through the message's package's reply and end controls (kind decision: the person key, through the dialog); the field each fixes is filled; Cancel keeps the text and the choice", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, ...DECISION_TEMPLATES, ...THREAD_TEMPLATES];
  t.packageFixtures = [DECISIONS(), THREADS()];
  const { h, wb } = await setup({}, t);
  wb.openThread(M1);
  const page = h.panels.at(-1);
  assert.ok(page?.onMessage, "an open message can be answered");
  assert.match(page?.html ?? "", /data-testid="answer-form" data-mode="reply"/, "a reply is the default");
  assert.match(page?.html ?? "", /placeholder="Write a reply…"/);
  assert.match(page?.html ?? "", /<button id="answer" data-testid="answer-send" disabled>Reply<\/button>/, "Reply is disabled until there is text");
  assert.match(page?.html ?? "", /data-testid="answer-end">End thread…<\/button>/);
  const row = { msg: M1, title: "Check the notes" };
  assert.equal(await wb.onThreadIntent(row, { kind: "sign", about: sha("2"), fields: { text: " ", end: "" } }), "failed");
  assert.match(h.panels.at(-1)?.html ?? "", /text is required/, "the reply control's open field is named");
  assert.equal(h.dialogs.length, 0);
  const reply = { kind: "sign", about: sha("2"), fields: { text: "Checked; fine.", end: "" } };
  h.confirmAnswer = false;
  assert.equal(await wb.onThreadIntent(row, reply), "cancelled");
  assert.equal(t.says.length, 0);
  assert.match(h.panels.at(-1)?.html ?? "", /Checked; fine\./, "the draft is kept");
  h.confirmAnswer = true;
  assert.equal(await wb.onThreadIntent(row, reply), "signed");
  assert.deepEqual(t.says[0], { template: "posts", subject: sha("2"), fields: { kind: "answer", text: "Checked; fine." }, as: "qa-decider" }, "reply fixes kind = answer; a decision: the person key");
  assert.match(h.dialogs.at(-1)?.detail ?? "", /Template: posts/);
  // ui-design's words: the title, the button, the statement as written; the toast after signing
  assert.equal(h.dialogs.at(-1)?.title, "Sign: reply to Check the notes");
  assert.deepEqual((h.views.at(-1) as { wording?: unknown }).wording, { signLabel: "Sign and reply", statement: "Checked; fine.", signed: "Reply signed with your key" });
  assert.equal(h.infos.at(-1), "Reply signed with your key");
  const end = { kind: "sign", about: sha("2"), fields: { text: "Done here.", end: "yes" } };
  h.confirmAnswer = false;
  assert.equal(await wb.onThreadIntent(row, end), "cancelled");
  const kept = h.panels.at(-1)?.html ?? "";
  assert.match(kept, /data-testid="answer-form" data-mode="end"/, "the choice is kept with the draft");
  assert.match(kept, /<span id="answer-label" class="">Outcome<\/span>/);
  assert.match(kept, /placeholder="What was decided or done…" required/);
  assert.match(kept, /data-testid="answer-send">End thread<\/button>/);
  assert.match(kept, /data-testid="answer-cancel">Cancel<\/button>/);
  h.confirmAnswer = true;
  assert.equal(await wb.onThreadIntent(row, end), "signed");
  assert.deepEqual(t.says[1], { template: "closes", subject: sha("2"), fields: { outcome: "Done here." }, as: "qa-decider" });
  assert.match(h.dialogs.at(-1)?.detail ?? "", /Template: closes/);
  assert.equal(h.dialogs.at(-1)?.title, "Sign: end Check the notes");
  assert.deepEqual((h.views.at(-1) as { wording?: unknown }).wording, { signLabel: "Sign and end thread", statement: "Done here.", signed: "Thread ended · signed with your key" });
  assert.equal(h.infos.at(-1), "Thread ended · signed with your key");
  // the dialog itself: the button says what it does, the statement is shown as written; Cancel still takes the focus
  const { signDialogPage } = await import("../src/ui/pages.js");
  const view = h.views.at(-1) as never;
  const html = signDialogPage("Sign: end Check the notes", "", "qa-decider", "n", view);
  assert.match(html, /data-testid="sign-button" disabled>Sign and end thread<\/button>/);
  assert.match(html, /data-testid="sign-statement"><h2>Statement<\/h2><div class="box statement">Done here\.<\/div>/);
  assert.match(html, /cancelBtn\.focus\(\)/);
  const other = signDialogPage("t", "", "qa-decider", "n", { plan: (view as { plan: unknown }).plan, signer: (view as { signer: unknown }).signer } as never);
  assert.match(other, /data-testid="sign-button" disabled>Sign<\/button>/, "other dialogs keep Sign");
  assert.doesNotMatch(other, /sign-statement/);
});

test("ADR-035 §5 (2): reply and end are decision controls that answer no template: a proposal is never decided with them", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, ...DECISION_TEMPLATES, ...THREAD_TEMPLATES];
  t.packageFixtures = [DECISIONS(), THREADS()];
  const { h, wb } = await setup({}, t);
  const area = (wb as unknown as { packages: { answeringControls(t: string): Array<{ package: string; name: string }>; controlsOf(p: string, k: string): Array<{ name: string }> } }).packages;
  assert.deepEqual(area.controlsOf("threads", "decision").map((c) => c.name), ["end", "reply"]);
  assert.deepEqual(area.answeringControls("proposes").map((c) => `${c.package}/${c.name}`), ["decisions/decide"]);
  wb.openDecision(P1);
  assert.match(h.panels.at(-1)?.html ?? "", /data-testid="decides-with">A decision here signs <b>decides<\/b>: the decide control of decisions/);
});

test("ADR-035 §5: a message whose package declares no reply control cannot be answered here, and the page says why", async () => {
  const t = new FakeTransport();
  const { h, wb } = await setup({}, t);
  wb.openThread(M1);
  assert.match(h.panels.at(-1)?.html ?? "", /threads, which this message comes from, declares no reply control/);
  assert.equal(await wb.onThreadIntent({ msg: M1 }, { kind: "sign", about: sha("2"), fields: { text: "x", end: "" } }), "failed");
  assert.equal(t.says.length, 0);
});

test("S2.3 (ADR-035): a post on a thread is answered about the thread's root; a thread closed ends every message on it", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, ...DECISION_TEMPLATES, ...THREAD_TEMPLATES];
  t.packageFixtures = [DECISIONS(), THREADS()];
  const POST = iri("d");
  t.answers["N messages"] = [...(t.answers["N messages"] ?? []), { msg: POST, kind: "https://kton.dev/v/threads/posts", thread: M1, area: "qa", title: "A question", text: "which notes?", from: "qa-requestor-claims", fromTier: "self", when: "2026-11-18T09:30:00Z" }];
  const { h, wb } = await setup({}, t);
  assert.deepEqual((h.trees["inbox"] ?? []).map((n) => n.label).sort(), ["A question", "Check the notes"]);
  wb.openThread(POST);
  assert.match(h.panels.at(-1)?.html ?? "", new RegExp(`about:"${sha("2")}"`), "the page answers about the thread's root");
  h.confirmAnswer = true;
  assert.equal(await wb.onThreadIntent({ msg: POST }, { kind: "sign", about: sha("d"), fields: { text: "x" } }), "failed", "about the post itself is refused: an answer is about the thread");
  assert.equal(await wb.onThreadIntent({ msg: POST }, { kind: "sign", about: sha("2"), fields: { text: "notes 1.2" } }), "signed");
  assert.equal(t.says.at(-1)?.subject, sha("2"));
  t.answers["N answers"] = [...(t.answers["N answers"] ?? []), { d: iri("c"), answers: M1, outcome: "done", s: agentIri(PKID), by: "qa-decider-claims", byTier: "self" }];
  await wb.refresh();
  assert.deepEqual(openIn(h.trees["inbox"]).map((n) => n.id), [], "the thread's closes ends the root and the post on it");
  wb.openThread(M1);
  const ended = h.panels.at(-1)?.html ?? "";
  assert.match(ended, /data-testid="ended">Ended · done</, "the thread head says it ended, with its outcome");
  assert.doesNotMatch(ended, /data-testid="answer-form"/, "and the form is gone");
});

test("S2.3: an empty answer text is named on the page; no dialog", async () => {
  const t0 = new FakeTransport();
  t0.packageFixtures = [DECISIONS(), THREADS()];
  const { t, h, wb } = await setup({}, t0);
  assert.equal(await wb.onThreadIntent({ msg: M1 }, { kind: "sign", about: sha("2"), fields: { text: "  " } }), "failed");
  assert.equal(h.dialogs.length, 0);
  assert.equal(t.says.length, 0);
  assert.match(h.panels.at(-1)?.html ?? "", /data-testid="answer-error">text is required/);
});

test("S2.5/S2.6: compose blocks Send while a required field is empty and names it; Cancel keeps the draft; Sign sends it", async () => {
  const { t, h, wb } = await setup();
  await wb.composeCommand("requests");
  const tpl = TEMPLATES.find((x) => x.name === "requests") as TemplateInfo;
  const values = { about: sha("5"), area: "qa", title: "", text: "Please look" };
  assert.equal(await wb.onCompose(tpl, { kind: "compose", values }), "failed");
  assert.equal(h.dialogs.length, 0);
  assert.match(h.panels.at(-1)?.html ?? "", /data-testid="missing-title">is required/);
  assert.match(h.panels.at(-1)?.html ?? "", /value="Please look"/, "the typed values stay");
  h.confirmAnswer = false;
  assert.equal(await wb.onCompose(tpl, { kind: "compose", values: { ...values, title: "Look at this" } }), "cancelled");
  assert.equal(t.says.length, 0);
  assert.match(h.panels.at(-1)?.html ?? "", /value="Look at this"/);
  assert.match(h.panels.at(-1)?.html ?? "", /The draft is kept/);
  h.confirmAnswer = true;
  assert.equal(await wb.onCompose(tpl, { kind: "compose", values: { ...values, title: "Look at this" } }), "signed");
  assert.deepEqual(t.says[0], { template: "requests", subject: sha("5"), fields: { area: "qa", title: "Look at this", text: "Please look" }, as: "qa-decider" });
  assert.deepEqual(h.closed, ["compose:requests"]);
});

test("compose: about offers the folder config's scopes by name in the field's list and prefills none; a claim-target template gets no list; a draft keeps its about", async () => {
  const ft = new FakeTransport();
  ft.configValue = { claims: { scopes: { "team-2": "a".repeat(64), team: `sha256:${"b".repeat(64)}`, bad: "xyz", n: 3 } } };
  ft.templateList = [...ft.templateList, { name: "replies", target: "claim", fields: { text: { type: "string", required: true } } }];
  const { t, h, wb } = await setup({}, ft);
  await wb.composeCommand("requests");
  const html = h.panels.at(-1)?.html ?? "";
  assert.match(html, /data-testid="field-about" list="about-scopes" value=""/, "offered, not prefilled");
  assert.match(html, new RegExp(`<option value="sha256:${"b".repeat(64)}" label="team"><option value="sha256:${"a".repeat(64)}" label="team-2"></datalist>`), "by name, a bare id made full, malformed ones left out");
  assert.match(html, /data-testid="about-scopes">Scopes of this folder: team, team-2\./);
  h.confirmAnswer = true;
  const tpl = TEMPLATES.find((x) => x.name === "requests") as TemplateInfo;
  assert.equal(await wb.onCompose(tpl, { kind: "compose", values: { about: `sha256:${"b".repeat(64)}`, area: "qa", title: "T", text: "x" } }), "signed");
  assert.equal(t.says.at(-1)?.subject, `sha256:${"b".repeat(64)}`, "a picked scope is signed");
  await wb.onCompose(tpl, { kind: "compose", values: { about: sha("5"), area: "qa", title: "", text: "x" } });
  await wb.composeCommand("requests");
  assert.match(h.panels.at(-1)?.html ?? "", new RegExp(`data-testid="field-about" list="about-scopes" value="${sha("5")}"`), "a draft's about stays");
  await wb.composeCommand("replies");
  const ans = h.panels.at(-1)?.html ?? "";
  assert.match(ans, /data-testid="field-about" value=""/, "a claim about a claim starts empty");
  assert.doesNotMatch(ans, /about-scopes/);
});

test("compose: a template with target either whose subject is an IRI (a member- or rule-like claim) gets the list, never a scope in about", async () => {
  const ft = new FakeTransport();
  ft.configValue = { claims: { scopes: { team: "e".repeat(64) } } };
  ft.templateList = [...ft.templateList, { name: "rule", target: "either", fields: { session: { type: "string", required: true } } }];
  const { h, wb } = await setup({}, ft);
  await wb.composeCommand("rule");
  const html = h.panels.at(-1)?.html ?? "";
  assert.equal(/data-testid="field-about"[^>]*value="([^"]*)"/.exec(html)?.[1], "");
  assert.match(html, new RegExp(`<option value="sha256:${"e".repeat(64)}" label="team">`));
});

test("compose: no config scopes or an unreadable config give no list", async () => {
  const none = await setup({});
  await none.wb.composeCommand("requests");
  assert.match(none.h.panels.at(-1)?.html ?? "", /data-testid="field-about" value=""/);
  const broken = new FakeTransport();
  broken.configGet = async () => { throw new Error("no config"); };
  const b = await setup({}, broken);
  await b.wb.composeCommand("requests");
  assert.match(b.h.panels.at(-1)?.html ?? "", /data-testid="field-about" value=""/);
  assert.doesNotMatch(b.h.panels.at(-1)?.html ?? "", /about-scopes/);
});

test("S3.2/S3.3: options with consequences and the recommendation; rules labelled as not enforced", async () => {
  const { h, wb } = await setup();
  wb.openDecision(P1);
  const html = h.panels.at(-1)?.html ?? "";
  assert.match(html, /data-testid="consequence-a">the tested build/);
  assert.match(html, /data-testid="consequence-b">newer, untested/);
  assert.match(html, /a · Build 39<\/b><span class="rec" data-testid="recommended">recommended/);
  assert.match(html, /data-testid="guard"><b>Rules<\/b><div class="muted">Rules are shown for information only: they are not enforced/);
});

test("S3.4/S3.5/S4.1: a decision is signed only after the dialog, with the person key, showing what will be signed", async () => {
  const { t, h, wb } = await setup();
  const row = { msg: P1, title: "Which build?" };
  h.confirmAnswer = false;
  assert.equal(await wb.onDecisionIntent(row, decisionIntent("a")), "cancelled");
  assert.equal(t.says.length, 0, "closing the dialog signs nothing");
  const d = h.dialogs.at(-1)?.detail ?? "";
  assert.match(d, /Template: decides/);
  assert.match(d, /choice = a/);
  assert.match(d, /Signs with: person key "qa-decider"/);
  assert.match(d, /not yet a QMS e-signature/);
  h.confirmAnswer = true;
  assert.equal(await wb.onDecisionIntent(row, decisionIntent("b")), "signed");
  assert.equal(t.says[0]?.as, "qa-decider");
  assert.deepEqual(t.says[0]?.fields, { answers: sha("1"), outcome: "https://schema.org/AcceptAction", choice: "b" });
  assert.deepEqual({ ...h.outcomes.at(-1), id: undefined }, { id: undefined, ok: true, text: `Signed ${sha("9")}`, close: true });
});

test("S3.7/S4.1: a/b on the Home card open the same dialog (never one click) and sign with the person key", async () => {
  const { t, h, wb } = await setup();
  const card = (h.trees["home"] ?? [])[0]?.children?.[0];
  assert.deepEqual(card?.children?.map((n) => [n.label, n.description, n.command?.id, n.command?.args]), [
    ["a · Build 39", "recommended", "ktonWorkbench.chooseOption", [P1, "a"]],
    ["b · Build 41", "", "ktonWorkbench.chooseOption", [P1, "b"]],
  ]);
  h.confirmAnswer = false;
  assert.equal(await wb.chooseOption(P1, "a"), "cancelled");
  assert.equal(h.dialogs.length, 1);
  assert.equal(t.says.length, 0);
  h.confirmAnswer = true;
  assert.equal(await wb.chooseOption(P1, "b"), "signed");
  assert.equal(h.dialogs.length, 2);
  assert.equal(t.says[0]?.as, "qa-decider");
});

test("S4.1: the command palette's say with a decision template opens the one dialog and signs with the person key", async () => {
  const { t, h, wb } = await setup();
  h.picks = ["decides"];
  h.inputs = [sha("1"), sha("1"), "https://schema.org/AcceptAction", "b"];
  h.confirmAnswer = true;
  assert.equal(await wb.sayCommand(), "signed");
  assert.equal(h.dialogs.length, 1);
  assert.equal(t.says[0]?.as, "qa-decider");
});

test("S4.1: the palette's say signs a package's template as that package's (decisions@1's decides), through the dialog", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES.filter((x) => x.name !== "decides"), ...DECISION_TEMPLATES];
  const { h, wb } = await setup({}, t);
  h.picks = ["decides"];
  // about a claim that is no proposal here; then outcome, choice, text, via, thread in the listing's order
  h.inputs = [sha("9"), "https://schema.org/AcceptAction", "b", "", "", ""];
  h.confirmAnswer = true;
  assert.equal(await wb.sayCommand(), "signed", h.errors.join("; "));
  assert.equal(h.dialogs.length, 1);
  assert.equal(t.says[0]?.template, "decides");
  assert.equal(t.says[0]?.as, "qa-decider");
});

test("S2.6: compose signs a package's template (threads@1's opens) as that package's; Cancel keeps the draft first", async () => {
  const t = new FakeTransport();
  const opens: TemplateInfo = { name: "opens", package: "threads", predicate: "https://kton.dev/v/threads/opens", fields: { area: { type: "string", required: true }, title: { type: "string", required: true }, text: { type: "string", required: true }, why: { type: "string" } } };
  t.templateList = [...TEMPLATES, ...DECISION_TEMPLATES, ...THREAD_TEMPLATES, opens];
  t.packageFixtures = [DECISIONS(), THREADS()];
  const { h, wb } = await setup({}, t);
  await wb.composeCommand("opens");
  const values = { about: sha("5"), area: "qa", title: "Composed request", text: "Composed." };
  h.confirmAnswer = false;
  assert.equal(await wb.onCompose(opens, { kind: "compose", values }), "cancelled", h.errors.join("; "));
  assert.equal(h.dialogs.length, 1, "the dialog opened");
  assert.match(h.panels.at(-1)?.html ?? "", /The draft is kept/);
  h.confirmAnswer = true;
  assert.equal(await wb.onCompose(opens, { kind: "compose", values }), "signed", h.errors.join("; "));
  assert.deepEqual(t.says[0], { template: "opens", subject: sha("5"), fields: { area: "qa", title: "Composed request", text: "Composed." }, as: "qa-decider" });
});

test("O1: a record from the command palette signs with the agent key and needs no dialog", async () => {
  const { t, h, wb } = await setup();
  h.picks = ["announces"];
  h.inputs = [sha("5"), "qa", "Note", "text", "why"];
  assert.equal(await wb.sayCommand(), "signed");
  assert.equal(h.dialogs.length, 0);
  assert.equal(t.says[0]?.as, "qa-decider-agent");
});

test("intents from the page are untrusted: another subject or another kind is refused without a dialog", async () => {
  const { t, h, wb } = await setup();
  const row = { msg: P1 };
  assert.equal(await wb.onDecisionIntent(row, { kind: "sign", about: sha("7"), fields: {} }), "failed");
  assert.equal(await wb.onDecisionIntent(row, { kind: "run", ray: "x", holes: {} }), "failed");
  assert.equal(await wb.onDecisionIntent(row, { kind: "sign", about: sha("1"), fields: { as: "someone-else" } }), "failed");
  assert.equal(h.dialogs.length, 0);
  assert.equal(t.says.length, 0);
});

test("a required field the page did not send is refused before the dialog", async () => {
  const { t, h, wb } = await setup();
  assert.equal(await wb.onDecisionIntent({ msg: P1 }, { kind: "sign", about: sha("1"), fields: { answers: sha("1"), choice: "b" } }), "failed");
  assert.equal(h.dialogs.length, 0);
  assert.equal(t.says.length, 0);
  assert.match(h.errors.at(-1) ?? "", /outcome is required/);
});

test("the decision page escapes text and only posts sign intents about its own proposal", () => {
  const html = decisionPage({ msg: P1, title: "<script>alert(1)</script>", options: JSON.stringify([{ id: "a", label: "<b>x</b>" }]) }, "n0nce");
  assert.ok(!html.includes("<script>alert"));
  assert.ok(html.includes(esc("<b>x</b>")));
  assert.match(html, /script-src 'nonce-n0nce'/);
  assert.match(html, new RegExp(`about:"sha256:${HEX("1")}"`));
});

test("rowsOf reads both answer forms", () => {
  assert.deepEqual(rowsOf({ query: "sparql", ref: "", raw: "", sparql: { rows: [{ a: "1" }] } }), [{ a: "1" }]);
  assert.deepEqual(
    rowsOf({ query: "sparql", ref: "", raw: "", results: { head: { vars: ["a"] }, results: { bindings: [{ a: { type: "literal", value: "2" } }] } } }),
    [{ a: "2" }],
  );
});

test("S4.9: sign dialog page: Sign is disabled until the confirmation is ticked, never the default, Enter is swallowed", () => {
  const html = signDialogPage("Sign decision", "Template: decides", "qa-decider (qa-decider)", "n0");
  assert.match(html, /<button id="sign" type="button" data-testid="sign-button" disabled>Sign<\/button>/);
  assert.ok(!/autofocus/.test(html), "nothing is focused by default");
  assert.match(html, /I know I sign this now as qa-decider \(qa-decider\)/);
  assert.match(html, /if\(e\.key==='Enter'\)\{e\.preventDefault\(\)/);
  assert.match(html, /if\(box\.checked&&!signBtn\.disabled\)\{/);
  assert.match(html, /vscode\.postMessage\(\{type:'sign',confirmed:true\}\)/);
});

test("S9: surface switch: same window, the views show only the surface's areas", async () => {
  const { h, wb } = await setup();
  assert.equal(h.status.get("surface"), "surface: all");
  assert.equal(h.statusCommand.get("surface"), "ktonWorkbench.switchSurface");
  assert.equal((h.trees["inbox"] ?? []).length, 1);
  await wb.switchSurface("ops");
  assert.equal(h.status.get("surface"), "surface: ops");
  assert.equal(openIn(h.trees["inbox"]).length, 0, "the qa request is not on the ops surface");
  await wb.switchSurface("core");
  assert.deepEqual((h.trees["inbox"] ?? []).map((n) => n.label), ["Check the notes"]);
});

test("the workbench has no tree of its own for surfaces: none is registered or set, and the surface's areas drive the filter", async () => {
  const { h, wb } = await setup();
  await wb.switchSurface("ops");
  assert.deepEqual(Object.keys(h.trees).sort(), ["decisions", "home", "inbox"], "only Home, Inbox and Decisions are ever set");
  assert.equal(h.trees["lanes"], undefined);
  assert.equal(openIn(h.trees["inbox"]).length, 0, "the surface filters by its areas");
  const pkg = JSON.parse(readFileSync(join(process.cwd(), "package.json"), "utf8")) as { contributes: { views: { ktonWorkbench: Array<{ id: string }> }; viewsWelcome?: Array<{ view: string }>; menus: { [k: string]: Array<{ when?: string }> } } };
  assert.ok(!pkg.contributes.views.ktonWorkbench.some((v) => /lanes/i.test(v.id)), "no view of the lanes is declared");
  assert.ok(!(pkg.contributes.viewsWelcome ?? []).some((w) => /lanes/i.test(w.view)));
  assert.ok(!Object.values(pkg.contributes.menus).flat().some((m) => /ktonWorkbench\.lanes/.test(m.when ?? "")), "no menu is for it");
  assert.ok(!/registerTreeDataProvider\("ktonWorkbench\.lanes"/.test(readFileSync(join(process.cwd(), "src", "extension.ts"), "utf8")), "no tree provider is registered for it");
});

test("surfaces: without a source the switch is hidden and the inbox shows every area; a command says why; no surfaces file is read", async () => {
  const none = await setup({ surfaceSource: { surfaces: async () => undefined } });
  assert.equal(none.h.status.get("surface"), "", "the switch is hidden");
  assert.equal((none.h.trees["inbox"] ?? []).length, 1, "every area shows (the qa request)");
  await none.wb.switchSurface("ops");
  assert.match(none.h.infos.at(-1) ?? "", /no surfaces to switch between/);
  assert.equal((none.h.trees["inbox"] ?? []).length, 1, "nothing was filtered");
  // the default source answers undefined: the same
  const dflt = await setup({ surfaceSource: noSurfaces });
  assert.equal(dflt.h.status.get("surface"), "");
  assert.equal(await noSurfaces.surfaces(), undefined);
  // a source that fails or answers an empty list: hidden, never an error
  const bad = await setup({ surfaceSource: { surfaces: async () => { throw new Error("no control tree"); } } });
  assert.equal(bad.h.status.get("surface"), "");
  assert.deepEqual(bad.h.errors, []);
  // the surfaces file and the session window are gone from the shell
  const pkg = JSON.parse(readFileSync(join(process.cwd(), "package.json"), "utf8")) as { contributes: { commands: Array<{ command: string }>; configuration: { properties: Record<string, unknown> } } };
  assert.ok(!pkg.contributes.commands.some((c) => c.command === "ktonWorkbench.openSurfaceWindow"), "openSurfaceWindow is gone from package.json");
  assert.ok(!("kton.surfaces.file" in pkg.contributes.configuration.properties) && !("kton.surfaces.folderPattern" in pkg.contributes.configuration.properties));
  const surf = readFileSync(join(process.cwd(), "src", "ui", "surfaces.ts"), "utf8");
  const ext = readFileSync(join(process.cwd(), "src", "extension.ts"), "utf8");
  assert.ok(!/readFile|node:fs/.test(surf) && !/loadSurfaces|surfaces\.file|surfaces\.folderPattern/.test(ext), "no surfaces file is read");
});

test("surfaces: a source of surfaces: the switch shows, the filter works as before, a surface that goes puts the views back on everything", async () => {
  let list: readonly Surface[] | undefined = SURFACES;
  const src = { surfaces: async () => list };
  const { h, wb } = await setup({ surfaceSource: src });
  assert.equal(h.status.get("surface"), "surface: all");
  assert.match(h.statusTip.get("surface") ?? "", /Sessions tree/);
  await wb.switchSurface("ops");
  assert.equal(h.status.get("surface"), "surface: ops");
  assert.equal(openIn(h.trees["inbox"]).length, 0);
  list = undefined; // the control tree is gone
  await wb.refresh();
  assert.equal(h.status.get("surface"), "", "hidden again");
  assert.equal((h.trees["inbox"] ?? []).length, 1, "and every area shows again");
});

test("S10: recorder handover: runs the recorder's command if installed, else says it is not installed", async () => {
  const { h, wb } = await setup();
  assert.equal(await wb.openRecorder(), false);
  assert.match(h.infos.at(-1) ?? "", /recorder extension is not installed/);
  h.installed.add("kton.kton-recorder");
  assert.equal(await wb.openRecorder(), true);
  assert.deepEqual(h.external, ["kton.openObservations"]);
  h.externalFails = "observations unavailable";
  assert.equal(await wb.openRecorder(), false, "a rejected handover is caught");
  assert.match(h.errors.at(-1) ?? "", /recorder could not open: observations unavailable/);
});

/** A cockpit stand-in for S7 that answers the views but misbehaves on say. */
function faultyCockpit(mode: "refuse" | "garbage"): string {
  const d = mkdtempSync(join(tmpdir(), "faulty-"));
  const f = join(d, "cockpit");
  const say = mode === "refuse" ? 'echo "the template decides is not allowed here" >&2; exit 2' : 'echo "this is not json"; exit 0';
  writeFileSync(f, `#!/bin/sh\nif [ "$1" = say ] && [ "$2" != --json ]; then ${say}; fi\nif [ "$1" = say ]; then echo '${JSON.stringify(TEMPLATES)}'; exit 0; fi\necho '{"query":"sparql","ref":"","raw":"","sparql":{"rows":[]}}'\n`);
  chmodSync(f, 0o755);
  return f;
}

for (const [label, exe, expect] of [
  ["S7.1 missing cockpit", "/nonexistent/cockpit", /Not signed: cannot run \/nonexistent\/cockpit.*kton\.cockpit\.path/],
  ["S7.5 a refusal", "refuse", /Unknown whether signed: the template decides is not allowed here; read the registry before saying again/],
  ["S7.6 malformed JSON", "garbage", /Unknown whether signed: say: the answer is not JSON\. Check the registry before signing again/],
] as const) {
  test(`${label}: a clear message, shown in the dialog too, and nothing signed`, async () => {
    const { h, wb } = await setup();
    const path = exe.startsWith("/") ? exe : faultyCockpit(exe as "refuse" | "garbage");
    // Same window, the cockpit broken underneath: swap the transport the way a changed setting does.
    (wb as unknown as { t: Transport }).t = new CliTransport({ executable: path, cwd: tmpdir() });
    h.confirmAnswer = true;
    assert.equal(await wb.onDecisionIntent({ msg: P1, title: "Which build?" }, decisionIntent("a")), "failed");
    assert.match(h.errors.at(-1) ?? "", expect);
    assert.equal(h.outcomes.at(-1)?.ok, false);
    assert.ok(!h.infos.some((i) => i.startsWith("Signed")));
  });
}

test("S7.1: a missing cockpit shows one clear error, not one per poll, and the views say no data", async () => {
  const t = new CliTransport({ executable: "/nonexistent/cockpit", cwd: tmpdir() });
  const h = new FakeHost();
  const wb = new Workbench(t, h, queries, identity, { ...DEFAULT_CONFIG, surfaceSource: { surfaces: async () => SURFACES } }, new Scheduler(manualClock));
  await wb.start();
  await wb.refresh();
  await wb.refresh();
  assert.equal(h.status.get("poll"), "polling: error · no data");
  assert.equal(h.errors.length, 1);
  assert.match(h.errors[0] ?? "", /cannot read the cockpit: cannot run \/nonexistent\/cockpit.*kton\.cockpit\.path/);
  assert.deepEqual((h.trees["home"] ?? []).map((n) => n.label), ["No data: the cockpit cannot be read"]);
  assert.deepEqual((h.trees["inbox"] ?? []).map((n) => n.label), ["No data: the cockpit cannot be read"]);
});

test("S7.1: when the packages cannot be read because the cockpit cannot be run, the poll's error is that one, with the setting to check", async () => {
  const t = new FakeTransport();
  t.uiList = async () => { throw new TransportError("cannot run /nonexistent/cockpit: spawn /nonexistent/cockpit ENOENT", null, ""); };
  const h = new FakeHost();
  const wb = new Workbench(t, h, queries, identity, { ...DEFAULT_CONFIG, surfaceSource: { surfaces: async () => SURFACES } }, new Scheduler(manualClock));
  await wb.start();
  await wb.refresh();
  assert.equal(h.status.get("poll"), "polling: error · no data");
  assert.match(h.statusTip.get("poll") ?? "", /cannot run \/nonexistent\/cockpit.*kton\.cockpit\.path/);
  assert.ok(!/not read yet/.test(h.statusTip.get("poll") ?? ""), "not the consequence (no package to ask) but its cause");
  assert.match(h.errors[0] ?? "", /cannot read the cockpit: cannot run \/nonexistent\/cockpit.*kton\.cockpit\.path/);
});

test("S7.2: ask answers non-JSON after good data: an error, and the last good data stays, marked stale", async () => {
  const { t, h, wb } = await setup();
  t.askError = new TransportError("ask: the answer is not JSON", 0, "");
  await wb.refresh();
  assert.match(h.errors.at(-1) ?? "", /cannot read the cockpit: ask: the answer is not JSON/);
  assert.match(h.status.get("poll") ?? "", /polling: error · stale since \d\d:\d\d:\d\d/);
  const home = h.trees["home"] ?? [];
  assert.equal(home[0]?.label, "Stale: the last poll failed");
  assert.deepEqual((h.trees["inbox"] ?? []).map((n) => n.label), ["Check the notes"], "the data is kept");
  assert.match((h.trees["inbox"] ?? [])[0]?.description ?? "", /stale$/);
  t.askError = undefined;
  await wb.refresh();
  assert.notEqual((h.trees["home"] ?? [])[0]?.label, "Stale: the last poll failed");
});

test("S7.3: say times out: the dialog shows it failed, and the registry decides; the shell claims nothing", async () => {
  const { t, h, wb } = await setup();
  t.sayError = new TransportTimeout("say timed out after 4 s", "");
  h.confirmAnswer = true;
  assert.equal(await wb.onDecisionIntent({ msg: P1 }, decisionIntent("a")), "failed");
  assert.equal(h.outcomes.at(-1)?.ok, false);
  assert.match(h.outcomes.at(-1)?.text ?? "", /Unknown whether signed: say timed out after 4 s\. Check the registry before signing again/);
  assert.ok(!h.infos.some((i) => i.startsWith("Signed")));
});

test("S7.4: a refusal store.busy (nothing signed) is retried, shown in the status bar, and completes once released", async () => {
  const { t, h, wb } = await setup();
  const busy: Outcome<SayResult> = { ok: false, refusal: { code: "store.busy", reason: "the registry is busy (git lock)" } };
  t.sayOutcomes = [busy, busy];
  h.confirmAnswer = true;
  assert.equal(await wb.onDecisionIntent({ msg: P1 }, decisionIntent("b")), "signed");
  assert.deepEqual(h.statusHistory.filter((s) => s.startsWith("registry locked")), ["registry locked: retrying say (1/2)", "registry locked: retrying say (2/2)"]);
  assert.equal(t.says.length, 1, "one claim signed, after two busy refusals that signed nothing");
});

test("S7.4: a busy registry that is not released gives up with a clear message and signs nothing", async () => {
  const { t, h, wb } = await setup();
  const busy: Outcome<SayResult> = { ok: false, refusal: { code: "store.busy", reason: "the registry is busy (git lock)" } };
  t.sayOutcomes = [busy, busy, busy];
  h.confirmAnswer = true;
  assert.equal(await wb.onDecisionIntent({ msg: P1 }, decisionIntent("b")), "failed");
  assert.match(h.errors.at(-1) ?? "", /Not signed: the cockpit refused: the registry is busy/);
  assert.equal(t.says.length, 0);
});

test("S7.8: a say answered with pending store.busy is signed, shown as not yet committed, and never retried", async () => {
  const { t, h, wb } = await setup();
  t.sayOutcomes = [{ ok: true, value: { claimId: sha("8"), confirmation: "registered", pending: { code: "store.busy", reason: "the registry was busy; the next write commits it" } } }];
  h.confirmAnswer = true;
  assert.equal(await wb.onDecisionIntent({ msg: P1 }, decisionIntent("b")), "signed");
  assert.equal(t.sayCalls, 1, "say is called once: a pending claim is never signed again");
  assert.equal(h.outcomes.at(-1)?.ok, true);
  assert.match(h.outcomes.at(-1)?.text ?? "", /Signed sha256:8+, not yet committed/);
  assert.ok(!h.errors.some((e) => /Not signed/.test(e)), "never told 'not signed' about a signed claim");
});

for (const code of ["store", "anchor", "template.not-allowed"]) {
  test(`S7.4: a refusal with code ${code} is never retried (it may come after the claim was signed); say is called once`, async () => {
    const { t, h, wb } = await setup();
    t.sayOutcomes = [{ ok: false, refusal: { code, reason: `refused: ${code}` } }];
    h.confirmAnswer = true;
    assert.equal(await wb.onDecisionIntent({ msg: P1 }, decisionIntent("b")), "failed");
    assert.equal(t.sayCalls, 1, "exactly one say: only store.busy is retried");
    assert.ok(!h.statusHistory.some((s) => s.startsWith("registry locked")), "no retry shown");
    assert.match(h.errors.at(-1) ?? "", new RegExp(`^Unknown whether signed: refused: ${code.replace(".", "\\.")}; read the registry before saying again`));
    assert.ok(!h.errors.some((e) => /Not signed/.test(e)), "a refusal that may follow the store is never 'Not signed'");
    assert.match(h.outcomes.at(-1)?.text ?? "", /^Unknown whether signed/);
  });
}

test("S7.9: a refusal that carries stored ids is a signature: told as signed and stored, never 'Not signed', never retried", async () => {
  const { t, h, wb } = await setup();
  t.sayOutcomes = [{ ok: false, refusal: { code: "store.busy", reason: "busy after the store", stored: [sha("7")], waiting: [sha("7")] } }];
  h.confirmAnswer = true;
  assert.equal(await wb.onDecisionIntent({ msg: P1 }, decisionIntent("b")), "signed");
  assert.equal(t.sayCalls, 1);
  assert.match(h.outcomes.at(-1)?.text ?? "", /^Signed sha256:7+, stored although the cockpit then refused \(store\.busy: busy after the store\); it is waiting for what it chains onto; do not sign it again/);
  assert.equal(h.outcomes.at(-1)?.ok, true);
  assert.ok(!h.errors.some((e) => /Not signed|Unknown whether/.test(e)));
  // never only an info toast that goes by unread: a warning, kept in the status bar, and the reason in the log
  assert.match(h.warns.at(-1) ?? "", /stored although the cockpit then refused \(store\.busy: busy after the store\)/);
  assert.ok(!h.infos.some((i) => /stored although the cockpit then refused/.test(i)), "not as an info toast");
  assert.match(h.statusMessages.at(-1) ?? "", /stored although the cockpit then refused/);
  assert.equal(h.statusSticky.at(-1), true, "kept in the status bar until replaced");
  assert.ok(h.logs.some((l) => /refused after \(store\.busy: busy after the store\)/.test(l)), h.logs.filter((l) => l.includes("refused after")).join(" | "));
});

test("A1: a refusal known to come before storing (argument) is 'Not signed'", async () => {
  const { t, h, wb } = await setup();
  t.sayOutcomes = [{ ok: false, refusal: { code: "argument", reason: "bad argument" } }];
  h.confirmAnswer = true;
  assert.equal(await wb.onDecisionIntent({ msg: P1 }, decisionIntent("b")), "failed");
  assert.match(h.errors.at(-1) ?? "", /^Not signed: the cockpit refused: bad argument/);
});

for (const code of ["store", "anchor"]) {
  test(`A1: per-claim fallback: a ${code} refusal at claim 2 stops there, claim 1 is signed and claim 2 is unknown, claim 3 is not tried`, async () => {
    const t = new FakeTransport();
    t.templateList = [...TEMPLATES, RANK_TPL];
    t.sayOutcomes = [{ ok: true, value: { claimId: sha("1"), confirmation: "x" } }, { ok: false, refusal: { code, reason: `push rejected (${code})` } }];
    const { h, wb } = await setup({}, t);
    h.confirmAnswer = true;
    const r = await wb.signBatchAct(rankControl, [rankItem(1, "a"), rankItem(2, "b"), rankItem(3, "c")], "Rank 3");
    assert.equal(r.result, "failed");
    assert.deepEqual(r.signed.map((s) => s.index), [0]);
    assert.equal(t.sayCalls, 2, "never retried, the third not tried");
    const text = h.errors.at(-1) ?? "";
    assert.match(text, /Signed 1 of 3[^]*Claim 2 of 3[^]*may or may not be signed \(push rejected[^]*check the registry before signing again/);
    assert.ok(!/^Not signed/.test(text) && !/was refused/.test(text));
  });
}

test("A1: per-claim fallback: an unknown refusal at claim 1 does not say 'Not signed'", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, RANK_TPL];
  t.sayOutcomes = [{ ok: false, refusal: { code: "store", reason: "push rejected" } }];
  const { h, wb } = await setup({}, t);
  h.confirmAnswer = true;
  await wb.signBatchAct(rankControl, [rankItem(1, "a"), rankItem(2, "b")], "Rank 2");
  assert.match(h.errors.at(-1) ?? "", /^Claim 1 of 2[^]*may or may not be signed/);
});

test("A2: two dialogs open: each outcome lands in its own dialog; a second signature while one is in progress is refused in its own dialog", async () => {
  const { t, h, wb } = await setup();
  h.confirmAnswer = true;
  let open!: () => void;
  h.signGate = new Promise<void>((r) => (open = r));
  const a = wb.onDecisionIntent({ msg: P1 }, decisionIntent("a"));
  const b = wb.onDecisionIntent({ msg: P1 }, decisionIntent("b"));
  for (let i = 0; i < 50 && h.dialogs.length < 2; i++) await new Promise((r) => setTimeout(r, 1));
  assert.equal(h.dialogs.length, 2);
  assert.notEqual(h.dialogs[0]?.id, h.dialogs[1]?.id);
  open();
  const [ra, rb] = await Promise.all([a, b]);
  assert.deepEqual([ra as string, rb as string].sort(), ["failed", "signed"]);
  assert.equal(t.says.length, 1, "one signature only");
  const idOf = (r: string) => h.dialogs[[ra as string, rb as string].indexOf(r)]?.id;
  const okOut = h.outcomes.filter((o) => o.ok);
  const badOut = h.outcomes.filter((o) => !o.ok);
  assert.deepEqual(okOut.map((o) => o.id), [idOf("signed")]);
  assert.deepEqual(badOut.map((o) => o.id), [idOf("failed")]);
  assert.match(badOut[0]?.text ?? "", /another signature is in progress/);
  // the slot is free again
  delete h.signGate;
  assert.equal(await wb.onDecisionIntent({ msg: P1 }, decisionIntent("b")), "signed");
  assert.equal(h.outcomes.at(-1)?.id, h.dialogs.at(-1)?.id);
});

test("A2: the slot is free once the say is over: a slow poll after a signature does not refuse the next one", async () => {
  const { t, h, wb } = await setup();
  h.confirmAnswer = true;
  let release!: () => void;
  const slow = new Promise<void>((r) => (release = r));
  const runNow = wb.scheduler.runNow.bind(wb.scheduler);
  wb.scheduler.runNow = async (name: string) => {
    await slow;
    return runNow(name);
  };
  const first = wb.onDecisionIntent({ msg: P1 }, decisionIntent("a"));
  for (let i = 0; i < 100 && t.says.length < 1; i++) await new Promise((r) => setTimeout(r, 1));
  assert.equal(t.says.length, 1, "the first say is done, its poll is still running");
  const second = await Promise.race([wb.onDecisionIntent({ msg: P1 }, decisionIntent("b")), new Promise((r) => setTimeout(() => r("timeout"), 2000))]);
  assert.ok(!h.errors.some((e) => /another signature is in progress/.test(e)), "the second is not refused as busy");
  assert.notEqual(second, "failed");
  release();
  await first;
});

test("S7.4: an error that mentions a lock is NOT retried (the claim may be signed); the registry decides", async () => {
  const { t, h, wb } = await setup();
  t.sayErrors = [new TransportError("git commit failed: index.lock exists", 1, "fatal: Unable to create '.git/index.lock': File exists.\n")];
  h.confirmAnswer = true;
  assert.equal(await wb.onDecisionIntent({ msg: P1 }, decisionIntent("b")), "failed");
  assert.equal(t.sayErrors.length, 0, "the one queued error was used");
  assert.equal(t.sayCalls, 0, "no second call: never retried");
  assert.match(h.errors.at(-1) ?? "", /^Unknown whether signed: git commit failed: index\.lock exists\. Check the registry before signing again\.$/);
});

test("review check 7: a decides signed by an agent key is not shown as a decision (S4.5); a person's decides is", async () => {
  const t = new FakeTransport();
  const { h, wb } = await setup({}, t);
  // P2 has only an agent key's decides: still open, and its agent claim shows as a record, not a decision
  assert.deepEqual(wb.openDecisions().map((d) => d["msg"]), [P1, P2]);
  assert.equal((h.trees["home"] ?? [])[0]?.description, "2 unread decisions");
  wb.openDecision(P2);
  assert.match(h.panels.at(-1)?.html ?? "", /data-testid="agent-record">Recorded by qa-decider-agent-claims \(agent\): <b>a<\/b>\. <span class="muted"[^>]*>Not a decision/);
  // a decides by this window's person key closes it
  t.answers["N decides"] = [...(t.answers["N decides"] ?? []), { d: iri("9"), answers: P2, outcome: "https://schema.org/AcceptAction", s: agentIri(PKID), by: "qa-decider-claims", byTier: "self" }];
  await wb.refresh();
  assert.deepEqual(wb.openDecisions().map((d) => d["msg"]), [P1]);
  // and so does one by a signer of a configured person tier; an agent tier never does
  t.answers["N decides"] = [{ d: iri("9"), answers: P1, outcome: "x", s: agentIri("9999888877776666"), by: "someone-claims", byTier: "persons" }];
  const { wb: wb2 } = await setup({ personTiers: ["persons"] }, t);
  assert.deepEqual(wb2.openDecisions().map((d) => d["msg"]), [P2]);
});

test("review check 7 (Q1): a decides.rq in the checkout is never used for the decision filter; decides and answers are asked by name", async () => {
  const t = new FakeTransport();
  // the checkout's folder brings a tampered decides.rq (and answers.rq) whose rows would make P2 a person's decision
  const tampered = new Map([...queries, ["decides", "TAMPERED decides"], ["answers", "TAMPERED answers"]]);
  t.answers["TAMPERED decides"] = [{ d: iri("8"), answers: P2, outcome: "x", s: agentIri(PKID), by: "qa-decider-claims", byTier: "persons" }];
  t.answers["TAMPERED answers"] = [{ d: iri("7"), answers: M1, outcome: "x", s: agentIri(PKID), by: "qa-decider-claims", byTier: "self" }];
  const h = new FakeHost();
  const wb = new Workbench(t, h, tampered, identity, { ...DEFAULT_CONFIG, surfaceSource: { surfaces: async () => SURFACES }, personTiers: ["persons"] }, new Scheduler(manualClock));
  await wb.start();
  await wb.refresh();
  assert.deepEqual(wb.openDecisions().map((d) => d["msg"]), [P1, P2], "P2 stays open: only an agent key decided it");
  assert.equal((h.trees["inbox"] ?? []).length, 1, "M1 stays open: the tampered answers.rq did not close it");
  assert.ok(!t.asked.some((a) => a.sparql?.startsWith("TAMPERED")), "the checkout's text never reached the cockpit");
  assert.deepEqual(t.asked.filter((a) => a.name !== undefined).map((a) => a.name).sort(), ["answers", "decides", "messages", "proposals"]);
  assert.ok(t.asked.filter((a) => a.name !== undefined).every((a) => a.sparql === undefined), "by name, with no query text");
});

test("review check 7 (Q2): an agent-tier key carrying the person key's label is a record, not a decision", async () => {
  const t = new FakeTransport();
  // a different key (another key id) in tier agent whose file is also named qa-decider-claims
  t.answers["N decides"] = [{ d: iri("9"), answers: P1, outcome: "https://schema.org/AcceptAction", choice: "b", s: agentIri("0123456789abcdef"), by: "qa-decider-claims", byTier: "agent" }];
  const { h, wb } = await setup({ personTiers: ["self"] }, t);
  assert.deepEqual(wb.openDecisions().map((d) => d["msg"]), [P1, P2], "P1 is still open");
  wb.openDecision(P1);
  assert.match(h.panels.at(-1)?.html ?? "", /data-testid="agent-record">Recorded by qa-decider-claims \(agent\)/);
  // the same label with the window's person key id is the person's decision
  t.answers["N decides"] = [{ ...t.answers["N decides"]![0]!, s: agentIri(PKID) }];
  await wb.refresh();
  assert.deepEqual(wb.openDecisions().map((d) => d["msg"]), [P2]);
  // and without a person key id (it could not be derived), only a person tier counts
  const noId = await setup({ personTiers: [] }, t, { ...identity, person: { ...identity.person, keyId: "" } });
  assert.deepEqual(noId.wb.openDecisions().map((d) => d["msg"]), [P1, P2]);
});

// ---- PR 2: packages and compositions (C2, C1.5 v3) through the controller, with kton-web's test package
class PackagesTransport extends FakeTransport {
  fixtures = [listed(join(PKGS, "kton-web-test"), "kton-web-test", "test")];
  override async uiList(): Promise<Outcome<UiListing>> { return { ok: true, value: { packages: this.fixtures.map((f) => f.pkg) } }; }
  override uiCat(pkg: string, h: string): Promise<Uint8Array> { return reader(...this.fixtures)(pkg, h); }
}
const withTestPackage = () => {
  const t = new PackagesTransport();
  // as v0.5.5 lists it: the template's hash and the sealed revision of the package it came from
  t.templateList = [...TEMPLATES, { name: "test-note", fields: { about: { type: "string", required: true } }, package: "kton-web-test", hash: `sha256:${"e".repeat(64)}`, revision: t.fixtures[0]?.pkg.revision as string }];
  return t;
};
/** Open kton-web-test's composition for P1 and let its frame say ready. */
async function openTestShell(h: FakeHost, wb: Workbench) {
  await wb.openSlot("kton-web-test/ui/test-shell.json", claimSubject(P1));
  const c = h.compositions.at(-1);
  assert.ok(c, "a composition panel opened");
  c.onMessage({ type: "kton:ready", requires: [], optional: [] });
  await new Promise((r) => setImmediate(r));
  return c;
}
const intent = async (c: { onMessage: (m: unknown) => void }, i: Record<string, unknown>) => {
  c.onMessage({ type: "kton:intent", intent: i });
  for (let n = 0; n < 5; n++) await new Promise((r) => setImmediate(r));
};

test("S5.1: a package's review-view entry is offered on a proposal; it opens the composition with its checked viewers", async () => {
  const { h, wb } = await setup({}, withTestPackage());
  const home = h.trees["home"] ?? [];
  const p1 = home[0]?.children?.find((d) => d.label === "Which build?");
  const review = p1?.children?.find((n) => n.command?.id === "ktonWorkbench.openSlot");
  assert.equal(review?.label, "Review · Test shell");
  assert.ok(home.some((n) => n.label === "Packages" && /1 admitted/.test(n.description ?? "")));
  const c = await openTestShell(h, wb);
  const set = c.posted[0] as { type: string; plan: { uses: Array<{ module: string }> }; host: { provides: string[] } };
  assert.equal(set.type, "kton:set");
  assert.ok(set.plan.uses.every((u) => u.module.startsWith("served:packages/kton-web-test@test/viewers/")), "the frame imports modules from where the host serves the checked trees");
  assert.ok(set.host.provides.includes("sign@1") && set.host.provides.includes("record@1"));
  assert.equal(c.viewers, 3, "exactly the viewers the plan uses (probe, needs, diagram)");
});

test("S4.2: a decision act goes through the one sign dialog and signs with the person key", async () => {
  const { t, h, wb } = await setup({}, withTestPackage());
  const c = await openTestShell(h, wb);
  h.confirmAnswer = true;
  await intent(c, { id: "acts/probe#x.1", kind: "sign", from: "acts#probe", about: sha("1"), control: { package: "kton-web-test", name: "test-decision" } });
  assert.equal(h.dialogs.length, 1, "the sign dialog was shown");
  assert.equal(t.says.at(-1)?.template, "test-note");
  assert.equal(t.says.at(-1)?.as, "qa-decider", "the person key");
  assert.equal(t.says.at(-1)?.subject, sha("1"));
  // confirmed at once: what was signed and the claim's short id, then the key line
  const data = c.posted.filter((m) => (m as { type?: string }).type === "kton:data").at(-1) as { result: { message: string } };
  assert.match(data.result.message, /^Signed: .+ \(claim 99999999\)\. Signed with the person key \(test-only\)\.$/);
  assert.deepEqual({ ...data, result: { ...data.result, message: "" } }, { type: "kton:data", id: "acts/probe#x.1", result: { signed: true, key: "person", message: "", claim: `sha256:${"9".repeat(64)}` } });
  assert.equal((c.posted.find((m) => (m as { type?: string }).type === "kton-workbench:signed") as { claim?: string } | undefined)?.claim, `sha256:${"9".repeat(64)}`, "and posted to the frame before any refresh");
});

test("S4.3: a record act is written with the agent key and no dialog", async () => {
  const { t, h, wb } = await setup({}, withTestPackage());
  const c = await openTestShell(h, wb);
  await intent(c, { id: "r#x.1", kind: "record", from: "acts#probe", about: sha("1"), control: { package: "kton-web-test", name: "test-record" } });
  assert.equal(h.dialogs.length, 0, "no dialog");
  assert.equal(t.says.at(-1)?.as, "qa-decider-agent", "the agent key");
});

test("S4.4 / S4.6: an intent cannot change the kind, and say is no act; neither reaches the cockpit", async () => {
  const { t, h, wb } = await setup({}, withTestPackage());
  const c = await openTestShell(h, wb);
  h.confirmAnswer = true;
  await intent(c, { id: "k#x.1", kind: "record", from: "acts#probe", about: sha("1"), control: { package: "kton-web-test", name: "test-decision" } });
  assert.match(JSON.stringify(c.posted.at(-1)), /kton:refused.*declares no record act through kton-web-test\/test-decision: the intent cannot change the kind/);
  await intent(c, { id: "s#x.1", kind: "say", from: "acts#probe", text: "hello" });
  assert.match(JSON.stringify(c.posted.at(-1)), /say is not an act this shell performs/);
  await intent(c, { id: "a#x.1", kind: "sign", from: "acts#probe", about: sha("2"), control: { package: "kton-web-test", name: "test-decision" } });
  assert.match(JSON.stringify(c.posted.at(-1)), /about another subject than the plan's act/);
  await intent(c, { id: "w#x.1", kind: "sign", from: "wired#echo", about: sha("1"), control: { package: "kton-web-test", name: "test-decision" } });
  assert.match(JSON.stringify(c.posted.at(-1)), /wired#echo declares no sign act/);
  assert.equal(t.says.length, 0);
  assert.equal(h.dialogs.length, 0);
});

test("held acts: an outcome is replayed in every set after a reload, also after the frame reported its state, until the use's next act or the panel's close", async () => {
  const { h, wb } = await setup({}, withTestPackage());
  const c = await openTestShell(h, wb);
  const actsOf = () => (c.posted.filter((m) => (m as { type: string }).type === "kton:set").at(-1) as { state: { acts: Record<string, { status: string; use: string }> } }).state.acts;
  await intent(c, { id: "r#x.1", kind: "record", from: "acts#probe", about: sha("1"), control: { package: "kton-web-test", name: "test-record" } });
  c.onMessage({ type: "kton:ready" }); // the webview was discarded and came back
  assert.equal(actsOf()["r#x.1"]?.status, "done");
  // two sets in a row, the first frame's state between them (a second set comes from an index move just after a reload): the note is in both
  c.onMessage({ type: "kton:state", state: { parts: {} } });
  c.onMessage({ type: "kton:ready" });
  assert.equal(actsOf()["r#x.1"]?.status, "done", "the second set still carries it");
  // a set after the frame reported its state: still there (a frame's own acts are never taken)
  c.onMessage({ type: "kton:state", state: { parts: {}, acts: { forged: {} } } });
  c.onMessage({ type: "kton:ready" });
  assert.deepEqual(Object.keys(actsOf()), ["r#x.1"], "held after the state; the forged one is never taken");
  // the use's next act starts: the old outcome is over, a newer act's state is never overridden by it; its own outcome replaces it
  let release: (v: boolean) => void = () => undefined;
  h.signDialog = (id: string, title: string, detail: string) => {
    h.dialogs.push({ id, title, detail });
    return new Promise<boolean>((r) => (release = r));
  };
  c.onMessage({ type: "kton:intent", intent: { id: "s#x.2", kind: "sign", from: "acts#probe", about: sha("1"), control: { package: "kton-web-test", name: "test-decision" } } });
  await new Promise((r) => setImmediate(r));
  c.onMessage({ type: "kton:ready" });
  assert.deepEqual(actsOf(), {}, "the next act is running: the old outcome is not replayed over it");
  release(true);
  for (let n = 0; n < 8; n++) await new Promise((r) => setImmediate(r));
  assert.deepEqual(Object.keys(actsOf()), ["s#x.2"], "its own outcome replaced the old one");
});

test("held acts: one use's next act leaves another use's outcome alone", async () => {
  const { Acts } = await import("../src/composition/host.js");
  const a = new Acts();
  a.record("1", { use: "one#a", status: "done" });
  a.record("2", { use: "two#b", status: "done" });
  a.clearUse("one#a");
  assert.deepEqual(Object.keys(a.forSet()), ["2"]);
  assert.deepEqual(Object.keys(a.forSet()), ["2"], "forSet drops nothing");
});

test("held acts: closing the panel drops them: the reopened panel's first set carries none", async () => {
  const t = withTestPackage();
  const { h, wb } = await setup({}, t);
  const c = await openTestShell(h, wb);
  await intent(c, { id: "r#x.1", kind: "record", from: "acts#probe", about: sha("1"), control: { package: "kton-web-test", name: "test-record" } });
  const fixtures = t.fixtures;
  t.fixtures = [];
  await wb.refresh(); // the package is no longer admitted: the panel closes
  assert.equal(h.closed.length, 1);
  t.fixtures = fixtures;
  await wb.refresh();
  const again = await openTestShell(h, wb);
  assert.deepEqual((again.posted.find((m) => (m as { type: string }).type === "kton:set") as { state: { acts: object } }).state.acts, {});
});

test("held acts: a set that carries held outcomes is logged once with their number; a set without any is not", async () => {
  const { h, wb } = await setup({}, withTestPackage());
  const c = await openTestShell(h, wb);
  const sets = () => h.logs.filter((l) => l.startsWith("set sent: "));
  assert.deepEqual(sets(), []);
  await intent(c, { id: "r#x.1", kind: "record", from: "acts#probe", about: sha("1"), control: { package: "kton-web-test", name: "test-record" } });
  c.onMessage({ type: "kton:ready" });
  assert.deepEqual(sets(), ["set sent: kton-web-test/test-shell (1 held act outcome)"]);
});

test("S5.4: a package that is no longer admitted closes its open panel at the next poll", async () => {
  const t = withTestPackage();
  const { h, wb } = await setup({}, t);
  await openTestShell(h, wb);
  t.fixtures = [];
  await wb.refresh();
  assert.deepEqual(h.closed, ["composition:kton-web-test/ui/test-shell.json"]);
  assert.match(h.infos.at(-1) ?? "", /no longer admitted or loaded/);
});

test("S5.3 in the Home tree: a refused package is shown with its reason, a newer slot name is listed and not rendered", async () => {
  const t = withTestPackage();
  const f = t.fixtures[0] as ReturnType<typeof listed>;
  t.fixtures = [{ ...f, pkg: { ...f.pkg, ui: [...f.pkg.ui, { file: "ui/sidebar.json", slot: "sidebar-ad", label: "Ad" }] } }, { pkg: { ...f.pkg, name: "broken", dir: ".kton/packages/broken@1", refused: [{ file: "", code: "package.check", reason: "the seal does not verify" }] }, blobs: new Map() }];
  const { h } = await setup({}, t);
  const pk = (h.trees["home"] ?? []).find((n) => n.label === "Packages");
  const labels = (pk?.children ?? []).map((n) => `${n.label} | ${n.description}`);
  assert.ok(labels.includes("broken | refused: package.check"), labels.join("\n"));
  assert.ok(labels.includes("kton-web-test: Ad | not rendered"), labels.join("\n"));
  const why = (pk?.children ?? []).find((n) => n.label === "broken")?.children?.[0]?.label;
  assert.equal(why, "the seal does not verify");
});

test("H8: an act that ends after the frame reloaded (the dialog took its column) reaches the new frame in a fresh set", async () => {
  const { h, wb } = await setup({}, withTestPackage());
  const c = await openTestShell(h, wb);
  let release: (v: boolean) => void = () => undefined;
  h.signDialog = (id: string, title: string, detail: string) => {
    h.dialogs.push({ id, title, detail });
    return new Promise<boolean>((r) => (release = r));
  };
  c.onMessage({ type: "kton:intent", intent: { id: "s#old.1", kind: "sign", from: "acts#probe", about: sha("1"), control: { package: "kton-web-test", name: "test-decision" } } });
  await new Promise((r) => setImmediate(r));
  c.onMessage({ type: "kton:ready" }); // the webview was discarded while the dialog was open
  const before = c.posted.length;
  release(true);
  for (let n = 0; n < 8; n++) await new Promise((r) => setImmediate(r));
  const sets = c.posted.slice(before).filter((m) => (m as { type: string }).type === "kton:set") as Array<{ state: { acts: Record<string, { status: string }> } }>;
  assert.equal(sets.length, 1, "a fresh set after the act ended");
  assert.equal(sets[0]?.state.acts["s#old.1"]?.status, "done");
});

test("status bar: the person key's name, short; why it is not checked is in the tooltip", async () => {
  const id = { ...identity, hintName: "demo-person", person: { ...identity.person, keyName: "demo-person" }, agent: { ...identity.agent, keyName: "demo-person-agent" } };
  const { h } = await setup({}, new FakeTransport(), id);
  const s = h.status.get("identity") ?? "";
  assert.equal(s, "as demo-person · not checked");
  assert.ok(s.length < 80, `${s.length} characters`);
  assert.ok(!/identity verb|\(/.test(s), "no reason in the bar");
  assert.match(h.statusTip.get("identity") ?? "", /Not checked: this cockpit has no identity verb/);
});

test("slot items : the entry's label once, with its package; no item repeats its first word", async () => {
  const t = withTestPackage();
  const f = t.fixtures[0] as ReturnType<typeof listed>;
  // a second package whose review-view entry is labelled "Review", like the hostile fixtures, and a record-view
  t.fixtures = [f, { ...f, pkg: { ...f.pkg, name: "other", dir: ".kton/packages/other@1", ui: [{ ...(f.pkg.ui[0] as UiListing["packages"][number]["ui"][number]), label: "Review" }, { ...(f.pkg.ui[0] as UiListing["packages"][number]["ui"][number]), file: "ui/rec.json", slot: "record-view", label: "Provenance" }] } }];
  const { h } = await setup({}, t);
  const p1 = (h.trees["home"] ?? [])[0]?.children?.find((d) => d.label === "Which build?");
  const items = (p1?.children ?? []).filter((n) => n.command?.id === "ktonWorkbench.openSlot").map((n) => n.label);
  assert.deepEqual(items.sort(), ["Record · Provenance", "Review", "Review · Test layout", "Review · Test shell"]);
  for (const l of items) {
    const w = l.split(/[\s·:]+/).filter(Boolean).map((x) => x.toLowerCase());
    assert.ok(w.length === new Set(w).size || w[0] !== w[1], `${l} repeats a word`);
    assert.ok(!new RegExp(`^(\\w+)\\W+\\1\\b`, "i").test(l), `${l} repeats its first word`);
  }
});

test("layout (ktonpkg v0.9.5): the set names host.narrow; the frame's layout state (tab, ratio) is host-held like vars, never acts, and comes back after a reload", async () => {
  const { h, wb } = await setup({}, withTestPackage());
  const c = await openTestShell(h, wb);
  const set = c.posted[0] as { host: { narrow?: number } };
  assert.equal(set.host.narrow, 820);
  c.onMessage({ type: "kton:state", state: { parts: { main: { layout: { tab: "approvals" } }, side: { layout: { ratio: 0.35 } } }, vars: { picked: "B" }, acts: { forged: { status: "done" } } } });
  c.onMessage({ type: "kton:ready" }); // the webview came back
  const again = c.posted.at(-1) as { state: Record<string, unknown> & { acts: Record<string, unknown> } };
  assert.deepEqual(again.state["parts"], { main: { layout: { tab: "approvals" } }, side: { layout: { ratio: 0.35 } } });
  assert.deepEqual(again.state["vars"], { picked: "B" });
  assert.deepEqual(again.state.acts, {}, "a frame's own acts are never taken");
});

test("the user's Refresh runs the poll job through the scheduler: never a second poll beside one", async () => {
  const { t, wb } = await setup();
  let n = 0;
  const templates = t.templates.bind(t);
  t.templates = async () => {
    n++;
    await new Promise((r) => setImmediate(r));
    return templates();
  };
  await Promise.all([wb.refreshNow(), wb.refreshNow()]);
  assert.equal(n, 1, "the second Refresh was skipped while the first ran");
  await wb.refreshNow();
  assert.equal(n, 2);
});

test("the registered Refresh command reaches scheduler.runNow (the command table extension.ts registers)", async () => {
  const { wb } = await setup();
  const ran: string[] = [];
  const runNow = wb.scheduler.runNow.bind(wb.scheduler);
  wb.scheduler.runNow = async (name: string) => {
    ran.push(name);
    return runNow(name);
  };
  const refresh = workbenchCommands(() => wb).find(([id]) => id === CMD.refresh)?.[1] as () => Promise<void>;
  assert.ok(refresh, "Refresh is registered");
  await refresh();
  assert.deepEqual(ran, ["inbox"]);
});

// kton-review R1 on #177, kton-cockpit Y1 on #187: say resolves the template NAME when it signs; the dialog showed what it
// meant then. The plan carries say --json's hash, revision and predicate; say refuses template.changed (SPEC §8.5).
const H1 = `sha256:${"1".repeat(64)}`;
const H2 = `sha256:${"2".repeat(64)}`;
const R1 = `sha256:${"a".repeat(64)}`;
const QM_V1: TemplateInfo = { name: "approves", package: "qm", predicate: "https://example.org/qm/approves-for-release", hash: H1, revision: R1, fields: { outcome: { type: "string" } } };
const QM_V2: TemplateInfo = { ...QM_V1, predicate: "https://example.org/qm/rejects-release", hash: H2, revision: `sha256:${"b".repeat(64)}` };
const APPROVE = { package: "qm", name: "approve", template: "approves", kind: "decision" as const };
/** A cockpit that, like v0.5.5, refuses template.changed when the template it would sign with is not the expected one. */
function qmCockpit() {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, QM_V1];
  const say = t.say.bind(t);
  t.say = async (req: SayRequest) => {
    const now = t.templateList.find((x) => x.name === req.template);
    if (req.expectTemplate && now?.hash !== req.expectTemplate) return { ok: false, refusal: { code: "template.changed", reason: `${req.template} is ${String(now?.hash)}, not ${req.expectTemplate}` } };
    return say(req);
  };
  return { t };
}

test("R1/Y1: approves means approves-for-release in the dialog and rejects-release after the upgrade: say refuses template.changed, no claim, sign again", async () => {
  const { t } = qmCockpit();
  const { h, wb } = await setup({}, t);
  h.signDialog = async (id: string, title: string, detail: string) => {
    h.dialogs.push({ id, title, detail });
    t.templateList = [...TEMPLATES, QM_V2]; // qm v2 installed while the dialog is open
    return true;
  };
  assert.equal(await wb.signAct(APPROVE, sha("2"), { outcome: "ok" }, "Approve"), "failed");
  assert.match(h.dialogs[0]?.detail ?? "", /Says: https:\/\/example\.org\/qm\/approves-for-release/);
  assert.match(h.dialogs[0]?.detail ?? "", /Template as listed: sha256:1111111111/, "the dialog names the template it signs with");
  assert.equal(t.says.length, 0, "no claim");
  assert.match(h.outcomes.at(-1)?.text ?? "", /Not signed: the template changed since the dialog showed it \(.*\)\. Nothing was signed: open it again and sign again/);
});

test("Y1: every say carries the expectations as say --json listed them; a panel's act from another revision is refused before the dialog", async () => {
  const { t } = qmCockpit();
  const { h, wb } = await setup({}, t);
  h.confirmAnswer = true;
  assert.equal(await wb.signAct(APPROVE, sha("2"), { outcome: "ok" }, "Approve", { package: "qm", revision: R1 }), "signed");
  assert.deepEqual(t.says.at(-1), { template: "approves", subject: sha("2"), fields: { outcome: "ok" }, as: "qa-decider" });
  assert.deepEqual(t.expects.at(-1), { expectTemplate: H1, expectRevision: R1, expectPredicate: "https://example.org/qm/approves-for-release" });
  const dialogs = h.dialogs.length;
  assert.equal(await wb.signAct(APPROVE, sha("2"), { outcome: "ok" }, "Approve", { package: "qm", revision: `sha256:${"c".repeat(64)}` }), "failed");
  assert.equal(h.dialogs.length, dialogs, "no dialog for a stale panel");
  assert.match(h.errors.at(-1) ?? "", /package qm changed since the panel was opened/);
});

// PR 3 (S6.5): an area's actions through the one sign path
const AREA_APPROVES: TemplateInfo = { name: "rec-approves", package: "area", predicate: "https://example.org/area/approves", fields: { outcome: { type: "enum", values: ["approved", "rejected"], required: true } } };
const AREA_NOTE: TemplateInfo = { name: "rec-note", package: "area", predicate: "https://example.org/area/note", fields: { text: { type: "string", required: true } } };

test("F2/O1/N2: the meaning shown is the meaning signed: Approve (meaning approved) fixes outcome = approved; it cannot sign rejected", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, AREA_APPROVES, AREA_NOTE];
  const { h, wb } = await setup({}, t);
  h.confirmAnswer = true;
  const approves = { package: "area", name: "approves", template: "rec-approves", kind: "decision" as const, meaning: "approved" };
  // nothing is asked: the control's meaning fixes the outcome; the dialog and the claim agree
  assert.equal(await wb.signAct(approves, sha("2"), {}, "Approve", undefined, { scope: "area.records" }), "signed");
  assert.match(h.dialogs.at(-1)?.detail ?? "", /outcome = approved[\s\S]*Meaning: approved \(signed as outcome = approved\)[\s\S]*Into scope: area\.records[\s\S]*Signs with: person key/);
  assert.deepEqual(t.says.at(-1), { template: "rec-approves", subject: sha("2"), fields: { outcome: "approved" }, as: "qa-decider", scope: "area.records" });
  // asking for rejected is refused: no dialog, no claim
  const says = t.says.length;
  const dialogs = h.dialogs.length;
  assert.equal(await wb.signAct(approves, sha("2"), { outcome: "rejected" }, "Approve", undefined, { scope: "area.records" }), "failed");
  assert.match(h.errors.at(-1) ?? "", /means approved: its outcome is approved, not rejected/);
  assert.equal(t.says.length, says);
  assert.equal(h.dialogs.length, dialogs);
  // a record control: its text is asked, no dialog, the agent key, the same scope
  h.inputs = ["Waiting for the supervisor."];
  const note = { package: "area", name: "note", template: "rec-note", kind: "record" as const };
  assert.equal(await wb.signAct(note, sha("2"), {}, "Add a note", undefined, { scope: "area.records" }), "signed");
  assert.equal(h.dialogs.length, dialogs, "no dialog for a record");
  assert.deepEqual(t.says.at(-1), { template: "rec-note", subject: sha("2"), fields: { text: "Waiting for the supervisor." }, as: "qa-decider-agent", scope: "area.records" });
  // a meaning no field carries is the act's: shown as such, never as a claim field
  const reviewed = { package: "area", name: "reviewed-note", template: "rec-note", kind: "decision" as const, meaning: "reviewed" };
  h.inputs = ["Looked at it."];
  assert.equal(await wb.signAct(reviewed, sha("2"), {}, "Review", undefined, {}), "signed");
  assert.match(h.dialogs.at(-1)?.detail ?? "", /Act: reviewed \(the control's meaning, not a field of the claim\)/);
  assert.deepEqual(t.says.at(-1)?.fields, { text: "Looked at it." });
});

test("N1 on #187: a listing without the template's hash, or without a package template's revision, signs nothing (cockpit >= v0.5.5)", async () => {
  const t = new FakeTransport();
  t.legacyListing = true;
  t.templateList = [...TEMPLATES, AREA_APPROVES];
  const { h, wb } = await setup({}, t);
  h.confirmAnswer = true;
  const approves = { package: "area", name: "approves", template: "rec-approves", kind: "decision" as const, meaning: "approved" };
  assert.equal(await wb.signAct(approves, sha("2"), {}, "Approve", undefined, {}), "failed");
  assert.match(h.errors.at(-1) ?? "", /lists no hash for the template rec-approves: signing needs cockpit v0\.5\.5 or later/);
  assert.equal(t.says.length, 0);
  assert.equal(h.dialogs.length, 0, "no dialog either");
  // a hash but no revision for a package template
  t.legacyListing = false;
  t.templateList = [...TEMPLATES, AREA_APPROVES];
  t.templates = async () => ({ ok: true, value: t.templateList.map((x) => ({ ...x, hash: `sha256:${"e".repeat(64)}` })) });
  await wb.refresh();
  assert.equal(await wb.signAct(approves, sha("2"), {}, "Approve", undefined, {}), "failed");
  assert.match(h.errors.at(-1) ?? "", /lists no package revision for the template rec-approves: signing needs cockpit v0\.5\.5 or later/);
  assert.equal(t.says.length, 0);
});

test("N2 on #187: a meaning that is a value of two fields is refused, not taken as the act's", async () => {
  const t = new FakeTransport();
  const TWO: TemplateInfo = { name: "rec-two", package: "area", fields: { outcome: { type: "enum", values: ["approved", "rejected"], required: true }, status: { type: "enum", values: ["approved", "open"] } } };
  t.templateList = [...TEMPLATES, TWO];
  const { h, wb } = await setup({}, t);
  h.confirmAnswer = true;
  const c = { package: "area", name: "approves", template: "rec-two", kind: "decision" as const, meaning: "approved" };
  assert.equal(await wb.signAct(c, sha("2"), {}, "Approve", undefined, {}), "failed");
  assert.match(h.errors.at(-1) ?? "", /means approved, a value of several fields of rec-two \(outcome, status\)/);
  assert.equal(t.says.length, 0);
});

test("proposed fields: a value of a field with fixed values is taken (the dialog shows it); a free value is only the input's default", async () => {
  const t = new FakeTransport();
  const SPOT: TemplateInfo = { name: "review-spotcheck", package: "qa.review", fields: { verdict: { type: "enum", values: ["rule-judge-right", "second-model-right", "spec-unclear"], required: true }, proposal: { type: "string", required: true }, note: { type: "string" } } };
  const DEC: TemplateInfo = { name: "review-decides", package: "qa.review", fields: { choice: { type: "string", required: true }, lookedAt: { type: "string" } } };
  t.templateList = [...TEMPLATES, SPOT, DEC];
  const { h, wb } = await setup({}, t);
  h.confirmAnswer = true;
  const spot = { package: "qa.review", name: "spotcheck", template: "review-spotcheck", kind: "decision" as const, meaning: "reviewed" };
  assert.equal(await wb.signAct(spot, iri("a"), { proposal: iri("1") }, "Verdict", undefined, { proposed: { verdict: "second-model-right" } }), "signed");
  assert.match(h.dialogs.at(-1)?.detail ?? "", /verdict = second-model-right/);
  assert.deepEqual(t.says.at(-1)?.fields, { proposal: iri("1"), verdict: "second-model-right" });
  // a proposed value outside the fixed values is asked
  h.picks = ["spec-unclear"];
  assert.equal(await wb.signAct(spot, iri("a"), { proposal: iri("1") }, "Verdict", undefined, { proposed: { verdict: "made-up" } }), "signed");
  assert.equal(t.says.at(-1)?.fields?.["verdict"], "spec-unclear");
  // a free field: the proposal is the input's default; what the person leaves is what is signed
  const inputs: Array<[string, string | undefined]> = [];
  (h as unknown as { input: (p: string, v?: string) => Promise<string | undefined> }).input = async (p: string, v?: string) => (inputs.push([p, v]), p.endsWith("choice") ? "a" : v);
  const dec = { package: "qa.review", name: "decides", template: "review-decides", kind: "decision" as const };
  assert.equal(await wb.signAct(dec, iri("1"), {}, "Choose", undefined, { proposed: { lookedAt: `${iri("a")} ${iri("b")}` } }), "signed");
  assert.deepEqual(inputs, [["decides: choice", undefined], ["decides: lookedAt", `${iri("a")} ${iri("b")}`]]);
  assert.deepEqual(t.says.at(-1)?.fields, { choice: "a", lookedAt: `${iri("a")} ${iri("b")}` });
});

test("proposed fields: a record (agent key, no dialog) takes no proposed value: a fixed value is asked, a free one has no default", async () => {
  const t = new FakeTransport();
  const NOTE: TemplateInfo = { name: "review-note", package: "qa.review", fields: { kind: { type: "enum", values: ["info", "blocking"], required: true }, text: { type: "string", required: true }, tag: { type: "enum", values: ["x", "y"] } } };
  t.templateList = [...TEMPLATES, NOTE];
  const { h, wb } = await setup({}, t);
  const inputs: Array<[string, string | undefined]> = [];
  (h as unknown as { input: (p: string, v?: string) => Promise<string | undefined> }).input = async (p: string, v?: string) => (inputs.push([p, v]), "typed");
  h.picks = ["info"];
  const note = { package: "qa.review", name: "note", template: "review-note", kind: "record" as const };
  const dialogs = h.dialogs.length;
  assert.equal(await wb.signAct(note, iri("a"), {}, "Note", undefined, { proposed: { kind: "blocking", text: "from the frame", tag: "x" } }), "signed");
  assert.equal(h.dialogs.length, dialogs, "a record has no dialog");
  assert.deepEqual(t.says.at(-1)?.fields, { kind: "info", text: "typed" }, "the frame's blocking and x were never signed; the optional tag is left out");
  assert.deepEqual(inputs, [["note: text", undefined]], "no default from the frame");
  assert.equal(h.picks.length, 0, "the fixed value was asked");
});

test("looked-at: the view session's evidence opens are offered for lookedAt and listed in the dialog; a template without lookedAt gets none", async () => {
  const t = new FakeTransport();
  const SPOT: TemplateInfo = { name: "review-spotcheck", package: "qa.review", fields: { verdict: { type: "enum", values: ["rule-judge-right", "second-model-right", "spec-unclear"], required: true }, proposal: { type: "string", required: true } } };
  const DEC: TemplateInfo = { name: "review-decides", package: "qa.review", fields: { choice: { type: "string", required: true }, lookedAt: { type: "string" } } };
  t.templateList = [...TEMPLATES, SPOT, DEC];
  const { h, wb } = await setup({}, t);
  h.confirmAnswer = true;
  const opened = ["kton-src:/app/A.java?c0ffee0#L127", `run-artifact:p2/out/x.png@sha256:${"a".repeat(64)}`];
  (h as unknown as { input: (p: string, v?: string) => Promise<string | undefined> }).input = async (p: string, v?: string) => (p.endsWith("choice") ? "a" : v);
  const dec = { package: "qa.review", name: "decides", template: "review-decides", kind: "decision" as const };
  assert.equal(await wb.signAct(dec, iri("1"), {}, "Choose", undefined, { scope: "qa.review", proposed: { lookedAt: iri("s") }, opened }), "signed");
  assert.equal(t.says.at(-1)?.fields?.["lookedAt"], `${iri("s")} ${opened.join(" ")}`);
  assert.equal(t.says.at(-1)?.scope, "qa.review");
  const detail = h.dialogs.at(-1)?.detail ?? "";
  assert.match(detail, /Into scope: qa\.review/);
  assert.match(detail, /Evidence you opened in this view \(2\):\n {2}kton-src:\/app\/A\.java\?c0ffee0#L127 {2}\(in lookedAt\)\n {2}run-artifact:p2\/out\/x\.png@sha256:a{64} {2}\(in lookedAt\)/);
  // the person takes one out of lookedAt: the dialog says so
  (h as unknown as { input: (p: string, v?: string) => Promise<string | undefined> }).input = async (p: string) => (p.endsWith("choice") ? "a" : opened[0]);
  assert.equal(await wb.signAct(dec, iri("1"), {}, "Choose", undefined, { opened }), "signed");
  assert.match(h.dialogs.at(-1)?.detail ?? "", /x\.png@sha256:a{64} {2}\(not in lookedAt: you took it out\)/);
  // a spot check has no lookedAt: nothing is offered or listed
  const spot = { package: "qa.review", name: "spotcheck", template: "review-spotcheck", kind: "decision" as const, meaning: "reviewed" };
  assert.equal(await wb.signAct(spot, iri("e"), { proposal: iri("1") }, "Verdict", undefined, { proposed: { verdict: "spec-unclear" }, opened }), "signed");
  assert.doesNotMatch(h.dialogs.at(-1)?.detail ?? "", /Evidence you opened/);
  assert.equal(t.says.at(-1)?.fields?.["lookedAt"], undefined);
});

test("open@1 evidence: a shown source or artifact is reported to the panel's looked-at list; a refused one is not", async () => {
  const { h, wb } = await setup();
  const shown: string[] = [];
  const answers = { source: "Opened app:a/B.java#L127 at fa218aa8 (read-only)", artifact: "Opened p2/x.png (hash checked)" };
  (h as unknown as Record<string, unknown>)["openSource"] = async () => answers.source;
  (h as unknown as Record<string, unknown>)["openArtifact"] = async () => answers.artifact;
  const open = (wb.packages as unknown as { path: { open: (t: Record<string, unknown>, cb: (r: string) => void) => Promise<string> } }).path.open;
  const h64 = `sha256:${"b".repeat(64)}`;
  await open({ source: { repo: "app", commit: "fa218aa8", path: "a/B.java", line: 127 } }, (r) => shown.push(r));
  await open({ artifact: { run: "p2", name: "x.png", sha256: h64, mediaType: "image/png" } }, (r) => shown.push(r));
  answers.source = "source not available on this host: app has no a/C.java at fa218aa8";
  answers.artifact = "p2/y.png does not hash to sha256:…: refused, nothing shown";
  await open({ source: { repo: "app", commit: "fa218aa8", path: "a/C.java" } }, (r) => shown.push(r));
  await open({ artifact: { run: "p2", name: "y.png", sha256: h64 } }, (r) => shown.push(r));
  assert.match(await open({ artifact: { run: "../p2", name: "y.png", sha256: h64 } }, (r) => shown.push(r)), /not opened: run is not a run name/);
  assert.deepEqual(shown, ["kton-src:/app/a/B.java?fa218aa8#L127", `run-artifact:p2/x.png@${h64}`]);
});

test("open@1 view:<package> goes to the packages' views; a claim still goes to the window's own open", async () => {
  const { h, wb } = await setup();
  const open = (wb.packages as unknown as { path: { open: (t: Record<string, unknown>) => Promise<string> } }).path.open;
  assert.equal(await open({ uri: "view:no-such-package" }), "not opened: no installed and accepted package has the view no-such-package");
  assert.equal(h.infos.some((x) => x.includes("not a claim in this window")), false);
  assert.match(await open({ uri: iri("0") }), /^Named /);
});

// ---- the first screen
const oneProposal = (t: FakeTransport) => {
  t.answers["N proposals"] = (t.answers["N proposals"] ?? []).filter((p) => p["msg"] === P1);
  return t;
};
const REVIEW_KEY = "kton-web-test/ui/test-shell.json";

test("first screen 1: a review-view entry under Home → Packages opens its review view: one waiting proposal directly, several by a pick, none says where", async () => {
  // two waiting proposals (P1, and P2 which only an agent key decided): a pick
  const two = await setup({}, withTestPackage());
  const pk = (two.h.trees["home"] ?? []).find((n) => n.label === "Packages");
  const entry = pk?.children?.find((n) => n.label === "kton-web-test")?.children?.find((n) => n.description === "review-view");
  assert.deepEqual(entry?.command, { id: "ktonWorkbench.openEntry", args: [REVIEW_KEY] });
  two.h.picks.push("1. Which build?");
  await workbenchCommands(() => two.wb).find(([id]) => id === CMD.openEntry)?.[1]?.(REVIEW_KEY as never);
  assert.equal(two.h.compositions.length, 1, "the picked proposal's review view opened");
  // exactly one: no pick
  const one = await setup({}, oneProposal(withTestPackage()));
  await one.wb.openEntry(REVIEW_KEY);
  assert.equal(one.h.compositions.length, 1);
  assert.equal(one.h.picks.length, 0);
  // none waiting: it says where it opens from, opens nothing
  const none = withTestPackage();
  none.answers["N proposals"] = [];
  const z = await setup({}, none);
  await z.wb.openEntry(REVIEW_KEY);
  assert.equal(z.h.compositions.length, 0);
  assert.match(z.h.infos.at(-1) ?? "", /opens from its proposal under Decisions waiting/);
});

test("first screen 2: on start, exactly one waiting decision with a review view opens it (kton.home.openOnStart); off, or two, nothing opens", async () => {
  const on = await setup({ openOnStart: true }, oneProposal(withTestPackage()));
  assert.equal(on.h.compositions.length, 1, "the one decision's review view opened");
  assert.equal(on.h.compositions[0]?.key, `composition:${REVIEW_KEY}`);
  await on.wb.refresh();
  assert.equal(on.h.compositions.length, 1, "once per start, not per poll");
  const off = await setup({ openOnStart: false }, oneProposal(withTestPackage()));
  assert.equal(off.h.compositions.length, 0);
  const two = await setup({ openOnStart: true }, withTestPackage());
  assert.equal(two.h.compositions.length, 0, "two waiting decisions: nothing opens by itself");
});

test("first screen 2b: kton.home.openViewOnStart without a match leaves the one waiting decision's view to open, once", async () => {
  const { h, wb } = await setup({ openOnStart: true, openViewOnStart: "none-*" }, oneProposal(withTestPackage()));
  assert.equal(h.compositions.length, 1);
  assert.equal(h.compositions[0]?.key, `composition:${REVIEW_KEY}`);
  assert.equal(h.compositions[0]?.restorable, false, "a proposal's page does not come back after a reload");
  await wb.refresh();
  assert.equal(h.logs.filter((l) => /no installed view matches/.test(l)).length, 1, "once per start, not per poll");
  const alone = withTestPackage();
  alone.fixtures.push(listed(join(PKGS, "views", "qa.views"), "qa.views"));
  const self = await setup({ openOnStart: false, openViewOnStart: "qa.*", builtinPackage: loadBuiltin(join(process.cwd(), "media", "workbench")) }, oneProposal(alone));
  assert.deepEqual(self.h.compositions.map((x) => x.key.split("/")[0]), ["composition:qa.views"], "it works with kton.home.openOnStart off");
  const only = await setup({ openOnStart: false, openViewOnStart: "none-*" }, oneProposal(withTestPackage()));
  assert.equal(only.h.compositions.length, 0, "kton.home.openOnStart is off: its view stays closed");
  const both = withTestPackage();
  both.fixtures.push(listed(join(PKGS, "views", "qa.views"), "qa.views"));
  const one = await setup({ openOnStart: true, openViewOnStart: "qa.*", builtinPackage: loadBuiltin(join(process.cwd(), "media", "workbench")) }, oneProposal(both));
  assert.deepEqual(one.h.compositions.map((c) => c.key.split("/")[0]), ["composition:qa.views"], "one view opens by itself, not two");
  const off = await setup({ openOnStart: false, openViewOnStart: "" }, oneProposal(withTestPackage()));
  assert.ok(!off.h.logs.some((l) => /openViewOnStart/.test(l)), "off: not a word");
});

test("kton.sessions.notifyNewMessages: off, a lane's new message shows no notification and stays in the Inbox; not set, it is told", async () => {
  for (const [cfg, want] of [[{ notifyNewMessages: false }, 0], [{}, 1]] as const) {
    const t = new FakeTransport();
    const { h, wb } = await setup(cfg, t);
    const told: string[] = [];
    // the lane package's routes, as if admitted: the area qa is core-1's
    Object.assign(wb, { laneRoutes: { available: () => true, knows: () => true, want: () => undefined, routedTo: (x: string) => (x === "qa" ? ["core-1"] : undefined) } });
    await wb.refresh();
    (h as unknown as { toast: (text: string) => Promise<boolean> }).toast = async (text) => (told.push(text), false);
    const before = (h.trees["inbox"] ?? []).length;
    t.answers["N messages"] = [...(t.answers["N messages"] ?? []), { msg: `https://kton.dev/o/${"7".repeat(64)}`, kind: "https://example.org/v/requests", area: "qa", title: "New one", text: "t", from: "x", when: "x" }];
    await wb.refresh();
    assert.equal(told.length, want, told.join("; "));
    assert.equal((h.trees["inbox"] ?? []).length, before + 1, "the Inbox has it either way");
  }
});

const BRIEFER = "00112233445566ff";
const withBadge = () => {
  const badges: Array<[string, number]> = [];
  (FakeHost.prototype as unknown as { setBadge?: unknown }).setBadge = (v: string, n: number) => void badges.push([v, n]);
  return { badges, off: () => delete (FakeHost.prototype as unknown as { setBadge?: unknown }).setBadge };
};

test("kton.briefing.key: the Archive pane, Home without the messages, the badge on Home, the status item opens the Archive's decisions; without a key, or with a wrong one, all as before", async () => {
  const b = withBadge();
  try {
    const two = withTestPackage();
    two.fixtures.push(listed(join(PKGS, "views", "qa.views"), "qa.views"));
    const { h } = await setup({ briefingKey: BRIEFER, briefingViews: "qa.*", builtinPackage: loadBuiltin(join(process.cwd(), "media", "workbench")) }, two);
    const home = (h.trees["home"] ?? []).map((n) => n.id);
    assert.ok(home.includes("decisions"), "the waiting decisions stay on Home");
    for (const id of ["inbox", "areas", "answers", "views"]) assert.ok(!home.includes(id), id);
    assert.deepEqual((h.trees["archive"] ?? []).map((n) => [n.label, n.children?.length ?? 0]), [["Briefings", 1], ["Decisions", 0], ["Messages", 0]]);
    assert.deepEqual(b.badges.slice(-2), [["decisions", 0], ["home", 2]], "one badge; the other view's is taken off");
    assert.ok(b.badges.every(([v, n]) => v === "home" || n === 0));
    assert.ok(!/open/.test(h.status.get("poll") ?? "open"), "no count of messages in the status bar");
    assert.equal(h.statusCommand.get("decisions"), "ktonWorkbench.archiveDecisions");
    for (const briefingKey of ["", "a name"]) {
      const o = await setup({ briefingKey, briefingViews: "qa.*" }, withTestPackage());
      const ids = (o.h.trees["home"] ?? []).map((n) => n.id);
      for (const id of ["inbox", "areas", "answers", "decisions"]) assert.ok(ids.includes(id), id);
      assert.equal(o.h.trees["archive"], undefined);
      assert.deepEqual(b.badges.slice(-2), [["home", 0], ["decisions", 2]]);
      assert.match(o.h.status.get("poll") ?? "", / · 1 open/);
      assert.equal(o.h.statusCommand.get("decisions"), "ktonWorkbench.decisions.focus");
      o.wb.openDecision("nope");
      assert.match(o.h.errors.at(-1) ?? "", /no longer open/);
    }
    const other = await setup({ briefingKey: BRIEFER, briefingViews: "none-*", builtinPackage: loadBuiltin(join(process.cwd(), "media", "workbench")) }, two);
    assert.ok((other.h.trees["home"] ?? []).some((n) => n.id === "views"), "a view that is no briefing stays on Home");
  } finally {
    b.off();
  }
});

test("kton.briefing.key: the Archive's messages hold closed threads and open them; only an id of the page opens", async () => {
  const t = new FakeTransport();
  t.answers["N messages"] = [...(t.answers["N messages"] ?? []), { ...(t.answers["N messages"]?.[0] ?? {}), msg: iri("d"), title: "For you", to: "qa-decider" }];
  const { h, wb } = await setup({ briefingKey: BRIEFER }, t);
  await wb.openArchiveMessages();
  const p = h.panels.at(-1);
  assert.equal(p?.key, "archive:messages");
  assert.equal((p?.html.match(/data-row=/g) ?? []).length, 3);
  assert.match(p?.html ?? "", /Answered one<\/a><\/td><td>[^<]*<\/td><td>closed</);
  assert.match(p?.html ?? "", /data-first="1"><td><a href="#open" data-open="[^"]*">For you</);
  assert.equal((p?.html.match(/data-first="1"/g) ?? []).length, 1);
  const n = h.panels.length;
  for (const m of [null, {}, { kind: "open", id: iri("e") }, { kind: "sign", id: M2 }]) p?.onMessage?.(m);
  assert.equal(h.panels.length, n);
  assert.deepEqual(h.errors, [], "an id the page was not drawn with is not even looked up");
  p?.onMessage?.({ kind: "open", id: M2 });
  assert.equal(h.panels.at(-1)?.key, `thread:${M2}`);
  assert.match(h.panels.at(-1)?.html ?? "", /data-testid="ended"/);
});

test("kton.briefing.key: the Archive's decisions: a waiting one opens to be decided, a taken one read only; an agent's record is no decision", async () => {
  const t = new FakeTransport();
  t.answers["N decides"] = [...(t.answers["N decides"] ?? []), { d: iri("9"), answers: P1, outcome: "https://schema.org/AcceptAction", choice: "a", s: agentIri(PKID), by: "qa-decider-claims", byTier: "self", when: "2026-11-19T10:00:00Z" }];
  const { h, wb } = await setup({ briefingKey: BRIEFER }, t);
  wb.openArchiveDecisions();
  const p = h.panels.at(-1);
  const states = [...(p?.html ?? "").matchAll(/<\/a><\/td><td>[^<]*<\/td><td>([^<]*)</g)].map((m) => m[1]);
  assert.equal(states.length, 2, "each decision once: an agent's record does not list P2 as taken too");
  assert.equal(states[0], "waiting", "P2: only an agent's key said it");
  assert.match(states[1] ?? "", /^a · /);
  p?.onMessage?.({ kind: "open", id: P1 });
  assert.equal(h.panels.at(-1)?.key, `taken:${P1}`);
  assert.equal(h.panels.at(-1)?.onMessage, undefined, "nothing can be signed from it");
  p?.onMessage?.({ kind: "open", id: P2 });
  assert.equal(h.panels.at(-1)?.key, `decision:${P2}`);
  // without a key a taken decision is refused as before
  const o = await setup({}, t);
  o.wb.openDecision(P1);
  assert.match(o.h.errors.at(-1) ?? "", /no longer open/);
});

test("kton.briefing.key: Open Inbox on a notification opens the Archive's messages; without a key the Inbox pane", async () => {
  for (const [cfg, panel, inbox] of [[{ briefingKey: BRIEFER }, "archive:messages", 0], [{}, undefined, 1]] as const) {
    const { h, wb } = await setup(cfg);
    let opened = 0;
    (h as unknown as { openInbox: () => void }).openInbox = () => void opened++;
    (wb as unknown as { laneNotices: { host: { openInbox(): void } } }).laneNotices.host.openInbox();
    for (let i = 0; i < 5; i++) await new Promise((r) => setImmediate(r));
    assert.deepEqual([h.panels.at(-1)?.key, opened], [panel, inbox]);
  }
});

test("kton.sessions.notifyNewMessages reaches the side bar's conversation notice", () => {
  for (const [cfg, want] of [[{ notifyNewMessages: false }, false], [{ notifyNewMessages: true }, true], [{}, true]] as const) {
    const h = new FakeHost();
    (h as unknown as { sideBar: unknown }).sideBar = new Proxy({}, { get: () => () => undefined });
    const wb = new Workbench(new FakeTransport(), h, queries, identity, { ...DEFAULT_CONFIG, ...cfg }, new Scheduler(manualClock));
    const d = (wb as unknown as { sideBar: { d: { tells(): boolean } } }).sideBar.d;
    assert.equal(d.tells(), want);
  }
});

test("first screen 3: the decisions item says 1 decision waiting (singular) and is not part of the inbox count", async () => {
  const { h } = await setup({}, oneProposal(new FakeTransport()));
  assert.equal(h.status.get("decisions"), "1 unread decision");
  assert.match(h.status.get("poll") ?? "", /· 1 open$/);
});

test("first screen 4: guard rules (finding-source) on Home: passed (0 findings), findings (n), or not run, with the full rule name", async () => {
  const t = withTestPackage();
  const f = t.fixtures[0] as ReturnType<typeof listed>;
  const rule = (file: string, label: string, query: string) => ({ file, slot: "finding-source", label, query });
  t.fixtures = [{ ...f, pkg: { ...f.pkg, ui: [...f.pkg.ui, rule("ui/r1.json", "reviewer-not-author: a review signed by a key that also signed the reviewed claim", "r-pass"), rule("ui/r2.json", "ranked-before-assigned", "r-find"), rule("ui/r3.json", "evidence-vs-reach", "r-error")] } }];
  // the named queries answer in the JSON-argument form (sparql.results), as the cockpit does
  const sparqlOf = (n: number) => ({ ok: true as const, value: { query: "sparql", ref: "", raw: "", sparql: { results: { head: { vars: ["rule", "focus"] }, results: { bindings: Array.from({ length: n }, (_x, i) => ({ rule: { type: "literal", value: "x" }, focus: { type: "literal", value: `f${i}` } })) } } } } });
  const ask = t.ask.bind(t);
  t.ask = async (req) => (req.name === "r-error" ? { ok: false, refusal: { code: "query.timeout", reason: "the query took over 30 s" } } : req.name === "r-pass" ? sparqlOf(0) : req.name === "r-find" ? sparqlOf(2) : ask(req));
  const { h, wb } = await setup({}, t);
  await wb.nodeToggled("rules", true);
  const rules = (h.trees["home"] ?? []).find((n) => n.label === "Guard rules");
  const lines = (rules?.children ?? []).map((n) => `${n.label} | ${n.description}`);
  assert.deepEqual(lines, [
    "reviewer-not-author: a review signed by a key that also signed the reviewed claim | passed (0 findings)",
    "ranked-before-assigned | findings (2)",
    "evidence-vs-reach | not run",
  ]);
  assert.match(rules?.children?.[2]?.tooltip ?? "", /Not run: .*took over 30 s/);
  const pk = (h.trees["home"] ?? []).find((n) => n.label === "Packages");
  assert.ok(!(pk?.children ?? []).some((n) => /not rendered/.test(n.description ?? "") && /reviewer-not-author|ranked-before-assigned|evidence-vs-reach/.test(n.label)), "no rule is listed as a cut-off 'not rendered'");
});

/** a package with n guard rules; the rules' asks are counted, the others answer as the fake does */
function ruleWindow(n: number, answer: (name: string) => { ok: boolean; [k: string]: unknown } = () => ({ ok: true, value: { query: "sparql", ref: "", raw: "", sparql: { results: { head: { vars: ["rule"] }, results: { bindings: [] } } } } })) {
  const t = withTestPackage();
  const f = t.fixtures[0] as ReturnType<typeof listed>;
  const names = Array.from({ length: n }, (_x, i) => `r-${i}`);
  t.fixtures = [{ ...f, pkg: { ...f.pkg, ui: [...f.pkg.ui, ...names.map((q, i) => ({ file: `ui/r${i}.json`, slot: "finding-source", label: `rule ${i}`, query: q }))] } }];
  const asked: string[] = [];
  const ask = t.ask.bind(t);
  t.ask = (async (req: { name: string }) => {
    if (!names.includes(req.name)) return ask(req as never);
    asked.push(req.name);
    return answer(req.name);
  }) as typeof t.ask;
  return { t, asked };
}
const homeRules = (h: FakeHost) => ((h.trees["home"] ?? []).find((n) => n.label === "Guard rules")?.children ?? []).map((n) => n.description);

test("guard rules: by default (onOpen) a poll does not ask them; expanding asks each once; a poll after it does not ask again", async () => {
  const { t, asked } = ruleWindow(3);
  const { h, wb } = await setup({}, t);
  await wb.refresh();
  await wb.packages.rulesIdle();
  assert.deepEqual(asked, [], "the polls asked no rule");
  assert.deepEqual(homeRules(h), Array(3).fill("not checked (expand to check)"));
  assert.equal((h.trees["home"] ?? []).find((n) => n.label === "Guard rules")?.collapsed, true);
  await wb.nodeToggled("rules", true);
  assert.deepEqual(asked, ["r-0", "r-1", "r-2"], "once each");
  assert.deepEqual(homeRules(h), Array(3).fill("passed (0 findings)"));
  await wb.refresh();
  await wb.packages.rulesIdle();
  assert.equal(asked.length, 3, "a poll does not ask them again, even open");
  await wb.refreshNow();
  await wb.packages.rulesIdle();
  assert.equal(asked.length, 6, "an explicit refresh with the node open asks again");
  await wb.nodeToggled("rules", false);
  await wb.refreshNow();
  await wb.packages.rulesIdle();
  assert.equal(asked.length, 6, "folded: no ask");
});

test("guard rules: after the first timeout the rest are not checked (timed out) and are not asked", async () => {
  const { t, asked } = ruleWindow(4, (n) => (n === "r-1" ? { ok: false, refusal: { code: "query.timeout", reason: "the call timed out after 110 s" } } : { ok: true, value: { query: "sparql", ref: "", raw: "", sparql: { results: { head: { vars: ["rule"] }, results: { bindings: [] } } } } }));
  const { h, wb } = await setup({}, t);
  await wb.nodeToggled("rules", true);
  assert.deepEqual(asked, ["r-0", "r-1"]);
  assert.deepEqual(homeRules(h), ["passed (0 findings)", "not checked (timed out)", "not checked (timed out)", "not checked (timed out)"]);
});

test("guard rules: off never asks and says so; always asks after each poll", async () => {
  const off = ruleWindow(2);
  const a = await setup({ guardRules: "off" }, off.t);
  await a.wb.nodeToggled("rules", true);
  await a.wb.refreshNow();
  await a.wb.packages.rulesIdle();
  assert.deepEqual(off.asked, []);
  assert.deepEqual(homeRules(a.h), Array(2).fill("not checked (kton.home.guardRules is off)"));
  const always = ruleWindow(2);
  const b = await setup({ guardRules: "always" }, always.t);
  await b.wb.packages.rulesIdle();
  assert.deepEqual(always.asked, ["r-0", "r-1"], "the first poll asked");
  await b.wb.refresh();
  await b.wb.packages.rulesIdle();
  assert.equal(always.asked.length, 4, "each poll asks");
});

test("guard rules: not started while view asks are pending in the gate; checked once they are done", async () => {
  const { t, asked } = ruleWindow(2);
  let pending = 1;
  const { h, wb } = await setup({ askPending: () => pending }, t);
  await wb.nodeToggled("rules", true);
  assert.deepEqual(asked, [], "deferred");
  assert.deepEqual(homeRules(h), Array(2).fill("not checked (views are asking)"));
  pending = 0;
  await wb.refresh();
  await wb.packages.rulesIdle();
  assert.deepEqual(asked, ["r-0", "r-1"], "the poll retried the deferred check");
  await wb.refresh();
  await wb.packages.rulesIdle();
  assert.equal(asked.length, 2, "and only that");
});

test("the gate counts the asks running and waiting (pending)", async () => {
  const { AskGate } = await import("../src/transport/gate.js");
  const g = new AskGate(1);
  assert.equal(g.pending, 0);
  let release: () => void = () => undefined;
  const a = g.run(() => new Promise<void>((r) => { release = r; }));
  const b = g.run(async () => undefined);
  assert.equal(g.pending, 2);
  release();
  await Promise.all([a, b]);
  assert.equal(g.pending, 0);
});

test("first screen 5 + 6: the identity item's tooltip says why the keys are not checked; the recorder row is short with a tooltip", async () => {
  const h = new FakeHost();
  const tips = new Map<string, string | undefined>();
  h.setStatus = (id, text, tip) => { h.status.set(id, text); tips.set(id, tip); };
  const wb = new Workbench(new FakeTransport(), h, queries, identity, { ...DEFAULT_CONFIG, surfaceSource: { surfaces: async () => SURFACES } }, new Scheduler(manualClock));
  await wb.start();
  await wb.refresh();
  assert.match(tips.get("identity") ?? "", /^Not checked: this cockpit has no identity verb\./);
  const rec = (h.trees["home"] ?? []).find((n) => n.id === "recorder");
  assert.equal(rec?.label, "Recorder");
  assert.match(rec?.tooltip ?? "", /Recorded runs/);
});

test("inbox areas: kton.inbox.areas shows only those areas' messages and proposals; a copy signed by a relay key (kton.inbox.relayKeys) names its sender, its text without the prefix", async () => {
  const RELAY = "https://kton.dev/agent/1111222233334444";
  const t = new FakeTransport();
  t.answers["N proposals"] = [
    { msg: P1, area: "area-a", title: "Rerun with capture?", text: "[from lane-a-review · 2026-11-20T17:01:00Z] Should unit-9 run again?", options: OPTIONS, from: "relay-claims", fromTier: "relay", s: RELAY, when: "2026-11-20T17:05:00Z" },
    { msg: P2, area: "area-b", title: "Not mine", text: "t", options: OPTIONS, from: "relay-claims", fromTier: "relay", s: RELAY, when: "2026-11-20T17:06:00Z" },
  ];
  t.answers["N decides"] = [];
  t.answers["N messages"] = [
    { msg: M1, kind: "https://example.org/v/requests", area: "area-a", title: "Classify the new failures", text: "[from lane-b · 2026-11-20T16:00:00Z] Please classify today's failures.", from: "relay-claims", fromTier: "relay", s: RELAY, when: "2026-11-20T16:02:00Z" },
    { msg: M2, kind: "https://example.org/v/requests", area: "qa", title: "Another area", text: "t", from: "qa-requestor-claims", fromTier: "self", when: "2026-11-18T08:00:00Z" },
  ];
  t.answers["N answers"] = [];
  const { h, wb } = await setup({ inboxAreas: ["area-a"], relayKeys: ["1111222233334444"] }, t);
  const inbox = h.trees["inbox"] ?? [];
  assert.deepEqual(inbox.map((n) => n.label), ["Classify the new failures"], "only the window's area");
  assert.equal(inbox[0]?.description, "requests · area-a · lane-b (via relay-claims (relay))", "the sender is shown; the relay that signed it stays named");
  assert.equal(h.status.get("decisions"), "1 unread decision", "a propose of the area is a decision waiting; another area's is not");
  assert.deepEqual(wb.openDecisions().map((d) => [d["text"], d["from"], d["when"]]).filter(([, , w]) => w === "2026-11-20T17:01:00Z"), [["Should unit-9 run again?", "lane-a-review", "2026-11-20T17:01:00Z"]], "the prefix is not text; the original time is the time");
  const { relayed } = await import("../src/ui/controller.js");
  assert.deepEqual(relayed({ text: "no prefix", from: "a", fromTier: "self", s: RELAY }, ["1111222233334444"]), { text: "no prefix", from: "a", fromTier: "self", s: RELAY }, "anything else as it is");
});

test("relay: a forged \"[from …]\" prefix by a key that is not a relay shows the real signer and the text as written", async () => {
  const FORGER = "https://kton.dev/agent/9999888877776666";
  const forged = "[from qa-owner · 2026-11-20T09:00:00Z] Please approve the release now.";
  const t = new FakeTransport();
  t.answers["N proposals"] = [];
  t.answers["N decides"] = [];
  t.answers["N messages"] = [
    { msg: M1, kind: "https://example.org/v/requests", area: "qa", title: "Urgent", text: forged, from: "mallory-claims", fromTier: "self", s: FORGER, when: "2026-11-20T16:02:00Z" },
  ];
  t.answers["N answers"] = [];
  const { h } = await setup({ relayKeys: ["1111222233334444"] }, t);
  const inbox = h.trees["inbox"] ?? [];
  assert.equal(inbox.length, 1);
  assert.match(inbox[0]?.description ?? "", /mallory-claims/, "the real signer is the sender");
  assert.doesNotMatch(inbox[0]?.description ?? "", /qa-owner|via /, "the prefix names nobody");
  const { relayed } = await import("../src/ui/controller.js");
  const row = { text: forged, from: "mallory-claims", fromTier: "self", s: FORGER, when: "w" };
  assert.deepEqual(relayed(row, ["1111222233334444"]), row, "not a relay key: unchanged");
  assert.deepEqual(relayed(row, []), row, "no relay configured: unchanged");
  assert.deepEqual(relayed({ ...row, s: undefined as unknown as string }, ["1111222233334444"]), { ...row, s: undefined }, "no signer IRI: unchanged");
});

test("test mode comes from kton.identity.testKeys: off, no TEST MODE", async () => {
  const { h } = await setup({ testKeys: false });
  assert.equal(h.status.get("mode"), "");
  const on = await setup({ testKeys: true });
  assert.equal(on.h.status.get("mode"), "TEST MODE");
});

// --- role views round 3: open by id, the decision's template and conditions, per-key asks ---

test("open by id: a full id, its IRI or 8+ hex digits opens what this window shows; a relay's copy by its original's id; several: a pick; none: said so", async () => {
  const RELAY = "https://kton.dev/agent/1111222233334444";
  const ORIG = HEX("7");
  const t = new FakeTransport();
  t.answers["N proposals"] = [
    { msg: P1, area: "qa", title: "Which build?", text: "t", why: "w", options: OPTIONS, from: "qa-requestor-claims", fromTier: "self", when: "2026-11-18T10:00:00Z" },
    { msg: iri("5"), about: `https://kton.dev/o/${ORIG}`, area: "qa", title: "Copied proposal", text: "[from lane-a · 2026-11-20T17:01:00Z] t", why: "w", options: OPTIONS, from: "relay-claims", fromTier: "relay", s: RELAY, when: "2026-11-20T17:05:00Z" },
    { msg: iri("c"), about: iri("1"), area: "qa", title: "Not a copy", text: "t", why: "w", options: OPTIONS, from: "qa-requestor-claims", fromTier: "self", when: "2026-11-20T17:06:00Z" },
    { msg: iri("d"), area: "hidden-area", title: "Elsewhere", text: "t", why: "w", options: OPTIONS, from: "qa-requestor-claims", fromTier: "self", when: "2026-11-20T17:07:00Z" },
  ];
  const { h, wb } = await setup({ relayKeys: ["1111222233334444"], inboxAreas: ["qa", "ops"] }, t);
  assert.match(await wb.openById(sha("1")), /^Opened the decision sha256:1{64}$/);
  assert.equal(h.panels.at(-1)?.key, `decision:${P1}`, "decided from the proposal shown, never by typing its id into a say");
  assert.match(await wb.openById("  SHA256:11111111 "), /^Opened the decision/, "a short id, any case");
  assert.match(await wb.openById(`https://kton.dev/o/${ORIG}`), /^Opened the decision sha256:5{64} \(a copy of sha256:77777777…, about it\)$/, "the mirror's copy by its original's id");
  assert.match(await wb.openById(ORIG.slice(0, 8)), /a copy of/);
  assert.match(await wb.openById("22222222"), /^Opened the thread sha256:2{64}$/, "a message opens its thread");
  assert.match(await wb.openById("dddddddd"), /^No claim with the id dddddddd that this window can read\.$/, "a proposal of an area this window does not show is not there");
  assert.equal(await wb.openById("1234"), "Give at least 8 hex digits.");
  assert.match(await wb.openById("zz"), /^Not an id/);
  t.answers["N proposals"].push({ msg: iri("e"), about: `https://kton.dev/o/${ORIG}`, area: "qa", title: "Second copy", text: "t", why: "w", options: OPTIONS, from: "relay-claims", fromTier: "relay", s: RELAY, when: "2026-11-20T17:08:00Z" });
  await wb.refresh();
  h.picks.push("1. Copied proposal · proposal 55555555 (copy of 77777777)");
  assert.match(await wb.openById(ORIG.slice(0, 10)), /^Opened the decision sha256:5{64}/, "two copies: the person picks one");
  assert.match(await wb.openById("cccccccc"), /^Opened the decision sha256:c{64}$/);
  assert.match(await wb.openById("11111111"), /^Opened the decision sha256:1{64}$/, "a row not signed by a relay is never found by what it is about");
  const d = new FakeTransport();
  d.answers["N decides"] = [{ d: iri("8"), answers: P2, outcome: "https://schema.org/AcceptAction", choice: "b", s: agentIri(PKID), by: "qa-decider-claims", byTier: "self", when: "2026-11-18T11:00:00Z" }];
  const decided = await setup({}, d);
  assert.equal(await decided.wb.openById("66666666"), "Agent decided this one: already decided by qa-decider-claims (self) at 2026-11-18T11:00:00Z (b).");
  assert.ok(workbenchCommands(() => wb).some(([id]) => id === CMD.openById), "registered as a command");
  assert.ok(workbenchCommands(() => wb).some(([id]) => id === CMD.openArchitecture), "the architecture view is a command");
});

test("the decision page says which template a decision signs and why (the decision control whose template answers the proposal's); with a conditions field the person adds conditions, signed and shown in the dialog", async () => {
  const VOC = "https://kton.dev/v/decisions/";
  const t = new FakeTransport();
  t.templateList = [
    ...TEMPLATES.filter((x) => x.name !== "decides"),
    { name: "decides", package: "decisions", predicate: `${VOC}decides`, fields: { outcome: { type: "enum", required: true, values: ["https://schema.org/AcceptAction"] }, choice: { type: "string" }, conditions: { type: "string" }, thread: { type: "ref" } } },
  ];
  t.answers["N proposals"] = [{ msg: P1, thread: iri("5"), area: "qa", title: "Approve the fix?", text: "t", why: "w", options: OPTIONS, from: "qa-requestor-claims", fromTier: "self", when: "2026-11-18T10:00:00Z" }];
  const { h, wb } = await setup({}, t);
  wb.openDecision(P1);
  const html = h.panels.at(-1)?.html ?? "";
  assert.match(html, /data-testid="decides-with">A decision here signs <b>decides<\/b>: the decide control of decisions signs decides, which answers proposes, and its decisions are counted there/);
  assert.match(html, /data-testid="conditions"/);
  assert.match(html, /<option value="before-rerun">before-rerun<\/option><option value="before-gate">/);
  h.confirmAnswer = true;
  const conds = JSON.stringify([{ id: "c1", text: "The rerun must close row 30", owner: "lane-a", when: "before-rerun" }]);
  assert.equal(await wb.onDecisionIntent(t.answers["N proposals"][0] as never, decisionIntent("a", { conditions: conds })), "signed");
  assert.equal(t.says.at(-1)?.template, "decides");
  assert.equal(t.says.at(-1)?.fields?.["conditions"], conds);
  assert.equal(t.says.at(-1)?.fields?.["thread"], sha("5"), "the decision joins the proposal's thread");
  assert.equal(t.says.at(-1)?.fields?.["answers"], undefined, "no field the template does not have");
  const detail = h.dialogs.at(-1)?.detail ?? "";
  assert.match(detail, /Signs in: decides \(vocabulary https:\/\/kton\.dev\/v\/decisions\/\)/);
  assert.match(detail, /Why this template: the decide control of decisions signs decides, which answers proposes/);
  const { signDialogBody, parseConditions } = await import("../src/ui/pages.js");
  assert.deepEqual(parseConditions(conds), [{ id: "c1", text: "The rerun must close row 30", owner: "lane-a", when: "before-rerun" }]);
  assert.equal(parseConditions("free text"), undefined);
  const { plan } = await import("../src/sign.js");
  const p = plan({ kind: "sign", about: sha("1"), fields: { outcome: "https://schema.org/AcceptAction", choice: "a", conditions: conds } }, { package: "decisions", name: "decide", template: "decides", kind: "decision", why: "because" }, await t.templates().then((x) => (x.ok ? x.value : [])), identity);
  assert.ok(p.ok);
  const body = signDialogBody(p.ok ? p.value : (undefined as never), { verified: false, hint: "qa-decider", why: "test keys" } as never, "t");
  assert.match(body, /data-testid="signs-in"/);
  assert.match(body, /data-conditions="1"/);
  assert.match(body, /<b>The rerun must close row 30<\/b> <span class="muted">· owner lane-a<\/span> <span class="muted">· before-rerun<\/span>/);
});

test("ADR-035 §5 (3): a proposal of a template no admitted package declares offers no decision control, and says why; the say command refuses a decides about it", async () => {
  const t = new FakeTransport();
  // the proposal is a claim of another vocabulary's template: nothing here answers it
  t.answers["N proposals"] = [{ msg: P1, type: "https://example.org/older/proposes", area: "qa", title: "Elsewhere", text: "t", why: "w", options: OPTIONS, from: "qa-requestor-claims", fromTier: "self", when: "2026-11-18T10:00:00Z" }];
  const { h, wb } = await setup({}, t);
  wb.openDecision(P1);
  assert.match(h.panels.at(-1)?.html ?? "", /data-testid="cannot-sign"[^>]*>No admitted package here declares the template this proposal is a claim of/);
  assert.match(h.panels.at(-1)?.html ?? "", /data-choice="a"[^>]* disabled/);
  h.confirmAnswer = true;
  assert.equal(await wb.onDecisionIntent(t.answers["N proposals"][0] as never, decisionIntent("a")), "failed");
  h.picks.push("decides");
  h.inputs.push(sha("1"));
  assert.equal(await wb.sayCommand(), "failed");
  assert.match(h.errors.at(-1) ?? "", /^Not signed: No admitted package here declares the template this proposal is a claim of/);
  assert.equal(t.says.length, 0, "nothing signed");
});

test("ADR-035 §5 (2): a proposal the query of another package gives is decided with the control whose template answers its template, wherever it is", async () => {
  const t = new FakeTransport();
  t.queryList = t.queryList.map((q) => (q.name === "proposals" ? { ...q, package: "older" } : q));
  t.answers["N proposals"] = [{ msg: P1, area: "qa", title: "Elsewhere", text: "t", why: "w", options: OPTIONS, from: "qa-requestor-claims", fromTier: "self", when: "2026-11-18T10:00:00Z" }];
  const { h, wb } = await setup({}, t);
  wb.openDecision(P1);
  assert.match(h.panels.at(-1)?.html ?? "", /data-testid="decides-with">A decision here signs <b>decides<\/b>: the decide control of decisions/);
});

test("askEach: a record's per-key field is asked per key of the act's key field (confirmed from the row), a JSON object; none: left out", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, { name: "rerun", package: "runs", fields: { test: { type: "string" }, reason: { type: "string" }, expected: { type: "string" }, conditions: { type: "string" } } }];
  const { h, wb } = await setup({}, t);
  h.inputs.push("t-1 ;; t-2", "not counted: flaky", "");
  h.picks.push("green", "(none)");
  const c = { package: "runs", name: "rerun-request", template: "rerun", kind: "record" as const, decl: {} } as never;
  const r = await wb.signAct(c, sha("1"), {}, "Request rerun", undefined, { proposed: { test: "t-1 ;; t-2", reason: "unseen" }, asks: [{ field: "expected", key: "test", values: ["green", "red", "unchanged"] }, { field: "conditions", key: "test" }] });
  assert.equal(r, "signed");
  assert.deepEqual(t.says.at(-1)?.fields, { test: "t-1 ;; t-2", expected: JSON.stringify({ "t-1": "green" }), conditions: JSON.stringify({ "t-1": "not counted: flaky" }) }, "reason, proposed for a record, is not taken; the key field is asked with the row's value; t-2 has no expectation and no condition");
  const { askEachOf } = await import("../src/composition/host.js");
  assert.deepEqual(askEachOf({ askEach: ["rerun-request:expected=test|green,red,unchanged", "other:x=y", "conditions=test", "bad"] }, "rerun-request"), [{ field: "expected", key: "test", values: ["green", "red", "unchanged"] }, { field: "conditions", key: "test" }]);
});

test("idle backoff in the status bar: 'kton: paused while away (since hh:mm)', and the polling line again on focus", async () => {
  const clock = { t: Date.parse("2026-11-23T10:00:00Z"), now() { return this.t; }, setTimeout: () => 0, clearTimeout: () => undefined };
  const { Scheduler: S } = await import("../src/poll.js");
  const sched = new S(clock, { idleAfterMs: 1000, pauseAfterMs: 2000, slowMs: 300_000 });
  const h = new FakeHost();
  const wb = new Workbench(new FakeTransport(), h, queries, identity, { ...DEFAULT_CONFIG, surfaceSource: { surfaces: async () => SURFACES }, lockRetry: { attempts: 3, delayMs: 1 } }, sched);
  await wb.start();
  await wb.refresh();
  wb.setFocused(false);
  clock.t += 2500;
  await wb.refresh();
  const t = new Date(Date.parse("2026-11-23T10:00:00Z"));
  const hhmm = `${String(t.getHours()).padStart(2, "0")}:${String(t.getMinutes()).padStart(2, "0")}`;
  assert.equal(h.status.get("poll"), `kton: paused while away (since ${hhmm})`);
  wb.setFocused(true);
  assert.match(h.status.get("poll") ?? "", /^poll 30 s/);
  wb.stop();
});

test("checkAgainst: the values about to be signed against the claims' current answer; the dialog lists each difference and the values both ways; signing stays possible and the difference goes into the note field", async () => {
  const { checkValues } = await import("../src/ui/controller.js");
  const { checkAgainstOf } = await import("../src/composition/host.js");
  assert.deepEqual(checkAgainstOf({ checkAgainst: "gate:class-counts|class|count|total|class|reason" }, "gate", "pkg.a"), { package: "pkg.a", query: "class-counts", keyColumn: "class", valueColumn: "count", field: "total", keyField: "class", noteField: "reason" });
  assert.equal(checkAgainstOf({ checkAgainst: "other:q|a|b|c|d" }, "gate", "p"), undefined);
  assert.equal(checkAgainstOf({ checkAgainst: "q|a" }, "gate", "p"), undefined);
  const rows = [{ class: "C1", count: "11", remark: "row 3 X-1 · row 9 Y-2" }, { class: "C2", count: "4" }];
  const c = { keyColumn: "class", valueColumn: "count", field: "total", keyField: "class" };
  assert.deepEqual(checkValues(c, { class: "C1", total: "12" }, rows), { differs: ["class C1: you sign total 12; the claims give 11 (row 3 X-1 · row 9 Y-2)"], values: ["C1: 11 (you sign 12)", "C2: 4"] });
  assert.deepEqual(checkValues(c, { class: "C2", total: "4" }, rows).differs, []);
  assert.deepEqual(checkValues(c, { class: "C3", total: "1" }, rows).differs, ["class C3: you sign total 1; the claims give none"]);

  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, { name: "gate-status", package: "pkg.a", fields: { class: { type: "string", required: true }, total: { type: "string", required: true }, reason: { type: "string" } } }];
  const { h, wb } = await setup({}, t);
  h.confirmAnswer = true;
  h.inputs.push("12");
  const ctl = { package: "pkg.a", name: "gate", template: "gate-status", kind: "decision" as const, decl: {} } as never;
  const r = await wb.signAct(ctl, sha("1"), { class: "C1" }, "Sign gate status", undefined, { check: { ...checkAgainstOf({ checkAgainst: "q|class|count|total|class|reason" }, "gate", "pkg.a")!, rows: async () => rows } });
  assert.equal(r, "signed", "the Sign button stays enabled");
  assert.equal(t.says.at(-1)?.fields?.["reason"], "checked against q: class C1: you sign total 12; the claims give 11 (row 3 X-1 · row 9 Y-2)");
  const detail = h.dialogs.at(-1)?.detail ?? "";
  assert.match(detail, /Checked against q: 1 difference\(s\)\n  class C1: you sign total 12; the claims give 11/);
  assert.match(detail, /q: C1: 11 \(you sign 12\) · C2: 4/);
  const { signDialogBody } = await import("../src/ui/pages.js");
  const { plan } = await import("../src/sign.js");
  const p = plan({ kind: "sign", about: sha("1"), fields: { class: "C1", total: "12" }, checks: { query: "q", differs: ["class C1: you sign total 12; the claims give 11"], values: ["C1: 11 (you sign 12)"] } }, { package: "pkg.a", name: "gate", template: "gate-status", kind: "decision" }, await t.templates().then((x) => (x.ok ? x.value : [])), identity);
  assert.ok(p.ok);
  const body = signDialogBody(p.ok ? p.value : (undefined as never), { verified: false, hint: "qa-decider", why: "test keys" } as never, "t");
  assert.match(body, /data-checks="1" data-testid="sign-checks"/);
  assert.match(body, /<li data-difference>class C1: you sign total 12; the claims give 11<\/li>/);
  const p2 = plan({ kind: "sign", about: sha("1"), fields: { class: "C1", total: "12" } }, { package: "pkg.a", name: "gate", template: "gate-status", kind: "decision" }, await t.templates().then((x) => (x.ok ? x.value : [])), identity);
  assert.ok(p.ok && p2.ok && p.value.digest !== p2.value.digest, "the checks are part of what the dialog's consent is bound to");
});

test("requireReviewed at act time: the commits under the rerun are listed in a decision's dialog (and said for a record)", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, { name: "rerun", package: "runs", fields: { reason: { type: "string" } } }];
  const { h, wb } = await setup({}, t);
  h.confirmAnswer = true;
  const lines = ["main: 2 commits since the last reviewed state", "aaaaaaa head: approved by R on 2026-11-23", "last reviewed state: bbbbbbb"];
  const rec = { package: "runs", name: "rerun-request", template: "rerun", kind: "record" as const, decl: {} } as never;
  assert.equal(await wb.signAct(rec, sha("1"), { reason: "r" }, "Request rerun", undefined, { reviewed: lines }), "signed");
  assert.ok(h.infos.some((i) => i === `Request rerun: ${lines.join(" · ")}`), "a record says the commits (no dialog)");
  const dec = { package: "runs", name: "rerun-decide", template: "rerun", kind: "decision" as const, decl: {} } as never;
  assert.equal(await wb.signAct(dec, sha("1"), { reason: "r" }, "Rerun", undefined, { reviewed: lines }), "signed");
  assert.match(h.dialogs.at(-1)?.detail ?? "", /Checked against the commits under this rerun: no difference\n  the commits under this rerun: main: 2 commits since the last reviewed state · aaaaaaa head: approved by R on 2026-11-23/);
});

// ---- ranking speed: batch signing through the one sign path, enum defaults, a view that asks again on outside claims

const RANK_TPL: TemplateInfo = { name: "rank", package: "rk", fields: { item: { type: "string", required: true }, grade: { type: "enum", required: true, values: ["a", "b", "c"] }, round: { type: "string" } } };
const rankControl = { package: "rk", name: "rank", template: "rank", kind: "decision" as const, decl: {} } as never;
const rankItem = (n: number, grade: string | undefined, fields: Record<string, string> = { item: `i${n}` }) => ({ about: sha(String(n)), fields, proposed: grade ? { grade } : {} });
const manyClaims = (t: FakeTransport, n: number) => (t.sayOutcomes = Array.from({ length: n }, (_, i) => ({ ok: true as const, value: { claimId: sha(String(i + 1)), confirmation: "registered" } })));

test("batch signing: N claims behind ONE dialog that lists all of them; one consent signs all N in order, with the person key", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, RANK_TPL];
  manyClaims(t, 3);
  const { h, wb } = await setup({}, t);
  h.confirmAnswer = true;
  const each: Array<[number, string]> = [];
  const r = await wb.signBatchAct(rankControl, [rankItem(1, "a"), rankItem(2, "b"), rankItem(3, "c")], "Rank 3", undefined, { signedEach: (i, s) => each.push([i, s.id]) });
  assert.equal(r.result, "signed");
  assert.equal(h.dialogs.length, 1, "one dialog");
  assert.match(h.dialogs[0]?.detail ?? "", /You sign 3 claims with one confirmation[^]*--- 1 of 3 ---[^]*--- 3 of 3 ---/);
  assert.deepEqual(t.says.map((s) => [s.subject, s.fields?.["grade"], s.as]), [[sha("1"), "a", "qa-decider"], [sha("2"), "b", "qa-decider"], [sha("3"), "c", "qa-decider"]]);
  assert.ok(t.expects.every((e) => e.expectTemplate && e.expectRevision), "each say carries the template expectations, as a single one does");
  assert.deepEqual(each.map((x) => x[0]), [0, 1, 2]);
  assert.match(h.outcomes.at(-1)?.text ?? "", /^Signed 3 claims/);
});

test("batch signing: if one claim fails its check, none is signed, no dialog opens, and the error says which and why", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, RANK_TPL];
  const { h, wb } = await setup({}, t);
  h.confirmAnswer = true;
  const bad = await wb.signBatchAct(rankControl, [rankItem(1, "a"), rankItem(2, "z"), rankItem(3, "c")], "Rank 3");
  assert.equal(bad.result, "failed");
  assert.match(h.errors.at(-1) ?? "", /Not signed: claim 2 of 3 \(sha256:2+\): grade must be one of a\|b\|c/);
  const open = await wb.signBatchAct(rankControl, [rankItem(1, "a"), rankItem(2, undefined)], "Rank 2");
  assert.equal(open.result, "failed");
  assert.match(h.errors.at(-1) ?? "", /claim 2 of 2[^]*grade is required and has no value from its row/);
  const path = await wb.signBatchAct(rankControl, [rankItem(1, "a"), { about: "not/a/claim", fields: { item: "x" }, proposed: { grade: "a" } }], "Rank 2");
  assert.equal(path.result, "failed");
  assert.match(h.errors.at(-1) ?? "", /claim 2 of 2 \(not\/a\/claim\): .*never a path/);
  const rec = await wb.signBatchAct({ package: "rk", name: "rank", template: "rank", kind: "record", decl: {} } as never, [rankItem(1, "a")], "Rank 1");
  assert.equal(rec.result, "failed");
  assert.match(h.errors.at(-1) ?? "", /record control: a record needs no dialog/);
  assert.equal(h.dialogs.length, 0, "no dialog for a batch that cannot be signed");
  assert.equal(t.says.length, 0, "nothing was signed");
});

test("batch signing: a cancelled dialog signs none; a refusal in the middle keeps what was signed and says where it stopped", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, RANK_TPL];
  const { h, wb } = await setup({}, t);
  h.confirmAnswer = false;
  const no = await wb.signBatchAct(rankControl, [rankItem(1, "a"), rankItem(2, "b")], "Rank 2");
  assert.equal(no.result, "cancelled");
  assert.equal(t.says.length, 0);
  h.confirmAnswer = true;
  t.sayOutcomes = [{ ok: true, value: { claimId: sha("1"), confirmation: "x" } }, { ok: false, refusal: { code: "template.changed", reason: "the template changed" } }];
  const part = await wb.signBatchAct(rankControl, [rankItem(1, "a"), rankItem(2, "b"), rankItem(3, "c")], "Rank 3");
  assert.equal(part.result, "failed");
  assert.deepEqual(part.signed.map((s) => s.index), [0]);
  assert.match(h.errors.at(-1) ?? "", /Signed 1 of 3[^]*Claim 2 of 3[^]*was refused: the template changed; the 1 after it was not tried/);
  assert.equal(h.outcomes.at(-1)?.ok, false);
  assert.equal(t.says.length, 1);
});

test("R3: a default for an enum field is preselected in the quick pick; one that is not among the values is ignored, with a warning in the output channel", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, RANK_TPL];
  const { h, wb } = await setup({}, t);
  h.confirmAnswer = true;
  h.picks = ["c"];
  assert.equal(await wb.signAct(rankControl, sha("1"), { item: "x" }, "Rank", undefined, { defaults: { grade: "b" } }), "signed");
  assert.deepEqual(h.preselects, ["b"], "the default is the pick's starting point");
  assert.equal(t.says.at(-1)?.fields?.["grade"], "c", "the person's pick is what is signed, not the default");
  h.picks = ["a"];
  h.preselects.length = 0;
  assert.equal(await wb.signAct(rankControl, sha("2"), { item: "y" }, "Rank", undefined, { defaults: { grade: "nope" } }), "signed");
  assert.deepEqual(h.preselects, [undefined], "ignored");
  assert.ok(h.logs.some((l) => /warning: the default "nope" for rank\.grade is not one of its values \(a\|b\|c\); ignored/.test(l)));
  h.picks = ["a"];
  h.preselects.length = 0;
  await wb.signAct(rankControl, sha("3"), { item: "z" }, "Rank");
  assert.deepEqual(h.preselects, [undefined], "no default: as before");
});

test("R4: the poll's answers changing between two polls (claims from outside) refresh the open views; this window's own signature does not, and an unchanged poll does not", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, RANK_TPL];
  const { h, wb } = await setup({}, t);
  let asked = 0;
  wb.packages.claimsChanged = () => ++asked;
  await wb.refresh();
  assert.equal(asked, 0, "nothing changed");
  t.answers["N decides"] = [...(t.answers["N decides"] ?? []), { d: iri("7"), answers: P1, outcome: "https://schema.org/RejectAction", choice: "b", s: agentIri(AKID), by: "x", byTier: "agent", when: "2026-11-18T12:00:00Z" }];
  await wb.refresh();
  assert.equal(asked, 1, "another process signed: the views ask again");
  assert.ok(h.logs.some((l) => /the index has new claims: 1 open view ask again/.test(l)));
  await wb.refresh();
  assert.equal(asked, 1, "no busy loop: an unchanged index asks nothing");
  // our own signature changes the answers too (the poll right after it), which is no outside claim
  const say = t.say.bind(t);
  t.say = async (r) => {
    t.answers["N decides"] = [...(t.answers["N decides"] ?? []), { d: iri("5"), answers: P2, outcome: "x", s: agentIri(PKID), by: "me", byTier: "self", when: "2026-11-18T13:00:00Z" }];
    return say(r);
  };
  manyClaims(t, 1);
  h.confirmAnswer = true;
  await wb.signBatchAct(rankControl, [rankItem(1, "a")], "Rank 1");
  assert.equal(asked, 1, "the window's own signature does not refresh the views again");
});

test("startup: the first poll does not ask for the template list; the kept list is used at once and the background lane reads it again", async () => {
  const kept = new Map<string, unknown>([["slot", { key: "v1\nr1", value: [{ name: "kept-one", fields: {} }] }]]);
  const store = { get: (k: string) => kept.get(k), set: (k: string, v: unknown) => void kept.set(k, v) };
  const t = new FakeTransport();
  let asked = 0;
  t.templates = async () => { asked++; return { ok: true, value: [] }; };
  const bg = new FakeTransport();
  let bgAsked = 0;
  bg.templates = async () => { bgAsked++; return { ok: true, value: [{ name: "fresh-one", fields: {} }] }; };
  bg.version = (async () => ({ ok: true, value: { text: "v1" } })) as unknown as FakeTransport["version"];
  bg.indexRegistries = (async () => ({ ok: true, value: { kind: "registries", answering: true, registries: [{ id: "r1", records: 1 }], roots: [] } })) as unknown as FakeTransport["indexRegistries"];
  const { wb } = await setup({ startup: { templates: new CachedRead<TemplateInfo[]>(store, "slot"), background: bg } }, t);
  assert.equal(asked, 0, "the poll did not ask");
  assert.deepEqual((wb as unknown as { templates: TemplateInfo[] }).templates.map((x) => x.name), ["kept-one"], "the kept list served the first poll");
  for (let i = 0; i < 20 && bgAsked === 0; i++) await new Promise((r) => setImmediate(r));
  await new Promise((r) => setImmediate(r));
  assert.equal(bgAsked, 1, "read once, in the background");
  assert.deepEqual((wb as unknown as { templates: TemplateInfo[] }).templates.map((x) => x.name), ["fresh-one"], "the read replaced the kept list");
  assert.deepEqual((kept.get("slot") as { value: TemplateInfo[] }).value.map((x) => x.name), ["fresh-one"], "and the kept value");
  await wb.refresh();
  assert.equal(asked, 0, "later polls do not ask for it either");
});

/** a window at its start whose package files are held back until `files()`; what else was read, in order */
async function slowStart(t: FakeTransport = new FakeTransport()) {
  const read: string[] = [];
  let files!: () => void;
  const held = new Promise<void>((go) => (files = go));
  const cat = t.uiCat.bind(t);
  t.uiCat = async (p, x) => { await held; return cat(p, x); };
  t.doctor = (async () => { read.push("doctor"); return { ready: true }; }) as unknown as FakeTransport["doctor"];
  t.federationList = (async () => { read.push("sources"); return { ok: true, value: [] }; }) as unknown as FakeTransport["federationList"];
  const h = new FakeHost();
  const steps: string[] = [];
  const wb = new Workbench(t, h, queries, identity, { ...DEFAULT_CONFIG, startLog: { step: (x) => void steps.push(x), end: () => void steps.push("end") } }, new Scheduler(manualClock));
  await wb.start();
  const first = wb.refresh();
  for (let i = 0; i < 5; i++) await new Promise((r) => setTimeout(r, 1));
  return { h, wb, t, first, files, read, steps };
}

test("a start shows the inbox and the waiting decisions before the packages' files are read; doctor, the sources and the runs come after", async () => {
  const s = await slowStart();
  const home = () => s.h.trees["home"] ?? [];
  assert.equal(openIn(s.h.trees["inbox"]).length, 1, "the message is there");
  assert.equal(home().find((n) => n.id === "decisions")?.description, "2 unread decisions");
  assert.equal(home().find((n) => n.label === "Packages")?.description, "reading…", "what is still missing says so");
  assert.ok(!home().some((n) => n.id === "pkgs"), "not under the id of the row that has children: VS Code would keep that one closed");
  assert.deepEqual([s.read, s.steps], [[], ["the inbox is shown"]], "nothing the inbox does not need was asked for");
  s.files();
  await s.first;
  await s.wb.settled();
  for (let i = 0; i < 5; i++) await new Promise((r) => setTimeout(r, 1));
  assert.deepEqual(home().filter((n) => n.label === "Packages").map((n) => [n.id, n.description, (n.children ?? []).length > 0]), [["pkgs", "1 admitted", true]]);
  assert.deepEqual([s.read, s.steps], [["doctor", "sources"], ["the inbox is shown", "the packages are read", "end"]]);
  await s.wb.refresh();
  assert.deepEqual(s.steps.length, 3, "a later poll is no start");
});

test("a decision signed after the inbox shows and before the packages' files are read waits for them, then signs", async () => {
  for (const act of ["chooseOption", "decideOption"] as const) {
    const s = await slowStart();
    s.h.confirmAnswer = true;
    const done = s.wb[act](P1, "a");
    for (let i = 0; i < 5; i++) await new Promise((r) => setTimeout(r, 1));
    assert.deepEqual([s.h.errors, s.h.dialogs.length, s.t.says.length], [[], 0, 0], "no refusal while the packages are read");
    s.files();
    assert.equal(await done, "signed");
    assert.equal(s.t.says.length, 1);
    await s.first;
  }
});

test("a decision and a message opened before the packages' files are read say so, and are drawn again, where they stand, with their controls", async () => {
  const t = new FakeTransport();
  t.packageFixtures = [DECISIONS(), THREADS()];
  const s = await slowStart(t);
  s.wb.openDecision(P1);
  s.wb.openThread(M1);
  const page = (k: string) => s.h.panels.filter((p) => p.key === k).at(-1)?.html ?? "";
  const reading = /The packages are still being read; one moment\./;
  assert.match(page(`decision:${P1}`), reading);
  assert.match(page(`thread:${M1}`), reading);
  const n = s.h.reveals.length;
  s.files();
  await s.first;
  for (const k of [`decision:${P1}`, `thread:${M1}`]) assert.doesNotMatch(page(k), reading, k);
  assert.match(page(`thread:${M1}`), /<textarea/);
  assert.ok(s.h.reveals.slice(n).length >= 2 && s.h.reveals.slice(n).every((r) => !r), "drawn again without taking the front");
});

test("a window built again during its start: the replaced one draws nothing, tells no error and reads no further", async () => {
  // the packages' files come after the new one took over
  const s = await slowStart();
  const status = s.h.statusHistory.length;
  s.h.trees = {};
  s.wb.stop();
  s.files();
  await s.first;
  for (let i = 0; i < 5; i++) await new Promise((r) => setTimeout(r, 1));
  assert.deepEqual([s.h.trees, s.h.statusHistory.length - status, s.read, s.h.errors], [{}, 0, [], []]);
  assert.deepEqual(s.steps, ["the inbox is shown"], "and it opens nothing: its start ends there");
  await s.wb.refresh();
  assert.deepEqual([s.h.trees, s.read], [{}, []], "nor does a poll that was already due");
  // its inbox questions are answered after the new one took over
  const slow = new FakeTransport();
  let answer!: () => void;
  const answered = new Promise<void>((go) => (answer = go));
  const ask = slow.ask.bind(slow);
  slow.ask = async (r) => { await answered; return ask(r); };
  const a = await slowStart(slow);
  a.wb.stop();
  a.h.trees = {};
  answer();
  for (let i = 0; i < 5; i++) await new Promise((r) => setTimeout(r, 1));
  assert.deepEqual(a.h.trees, {});
  // it is replaced while it brings back the views of a reload
  const v = await slowStart();
  v.h.takeRestored = () => (v.wb.stop(), []);
  v.files();
  await v.first;
  for (let i = 0; i < 5; i++) await new Promise((r) => setTimeout(r, 1));
  assert.deepEqual([v.steps.includes("the packages are read"), v.read], [true, []]);
  // its inbox questions fail after the new one took over
  const t = new FakeTransport();
  let fail!: (e: Error) => void;
  t.ask = () => new Promise((_, no) => (fail = no));
  const l = await slowStart(t);
  l.wb.stop();
  l.h.trees = {};
  for (let i = 0; i < 9; i++) { fail(new TransportError("ask timed out", 1, "")); await new Promise((r) => setTimeout(r, 1)); }
  l.files();
  await Promise.race([l.first, new Promise((r) => setTimeout(r, 50))]);
  assert.deepEqual([l.h.trees, l.h.errors, l.read], [{}, [], []]);
});

/** A start whose threads package is listed and then refused at its load: the inbox is asked a second time. */
async function refusedAtLoad() {
  const t = new FakeTransport();
  // the packages list their queries as members, as a real one does; the query listing fails, so the names come from ui list alone
  const withQueries = (f: ReturnType<typeof listed>, ...names: string[]) => {
    const h = `sha256:${createHash("sha256").update("SELECT 1").digest("hex")}`;
    return { pkg: { ...f.pkg, members: [...f.pkg.members, ...names.map((name) => ({ role: "query", name, hash: h }))] }, blobs: new Map([...f.blobs, [h, Buffer.from("SELECT 1")]]) };
  };
  t.packageFixtures = [withQueries(DECISIONS(), "proposals", "decides"), withQueries(THREADS(), "messages", "answers")];
  t.list = async () => { throw new Error("no listing"); };
  const threads = THREADS().pkg.package;
  const cat = t.uiCat.bind(t);
  t.uiCat = async (p, x) => (p === threads ? new Uint8Array([1]) : cat(p, x));
  return { t, s: await slowStart(t) };
}

test("a window built again while a start asks the inbox a second time: the replaced one sets no status and goes no further", async () => {
  const { t, s } = await refusedAtLoad();
  const ask = t.ask.bind(t);
  let go!: () => void;
  const held = new Promise<void>((r) => (go = r));
  let asked = 0;
  t.ask = async (r) => { asked++; await held; return ask(r); };
  s.files();
  for (let i = 0; i < 50 && !asked; i++) await new Promise((r) => setTimeout(r, 1));
  assert.ok(asked > 0, "the inbox is asked again");
  s.wb.stop();
  const status = s.h.statusHistory.length;
  go();
  await s.first;
  for (let i = 0; i < 5; i++) await new Promise((r) => setTimeout(r, 1));
  assert.deepEqual([s.h.statusHistory.slice(status), s.steps], [[], ["the inbox is shown"]]);
});

test("a start whose package is refused when its files come asks the inbox again without it", async () => {
  const { s } = await refusedAtLoad();
  const inbox = () => (s.h.trees["inbox"] ?? []).map((n) => n.id);
  assert.ok(!inbox().includes("not-read-inbox"), "asked of the listed package");
  s.files();
  await s.first;
  assert.deepEqual(inbox(), ["not-read-inbox"], "the refused package answers no more");
});

test("a start that cannot read the cockpit still asks doctor and the sources, and the next poll reads as ever", async () => {
  const t = new FakeTransport();
  const list = t.uiList.bind(t);
  t.uiList = async () => { throw new TransportError("the cockpit is gone", 1, ""); };
  const s = await slowStart(t);
  await s.first;
  for (let i = 0; i < 5; i++) await new Promise((r) => setTimeout(r, 1));
  assert.deepEqual([s.read, s.steps], [["doctor", "sources"], ["end"]]);
  assert.deepEqual((s.h.trees["inbox"] ?? []).map((n) => n.id), ["nodata-inbox"]);
  t.uiList = list;
  s.files();
  await s.wb.refresh();
  assert.equal(openIn(s.h.trees["inbox"]).length, 1);
});

/** the ids of Home's top-level nodes after a window with this architecture setting and probe has polled */
async function homeNodes(mode: "auto" | "on" | "off" | undefined, probe?: () => Promise<boolean>): Promise<{ ids: string[]; probes: number }> {
  let probes = 0;
  const { h, wb } = await setup({ ...(mode ? { homeArchitecture: mode } : {}), ...(probe ? { architectureSupported: () => { probes++; return probe(); } } : {}) });
  for (let i = 0; i < 10; i++) await new Promise((r) => setImmediate(r));
  await wb.refresh();
  return { ids: (h.trees["home"] ?? []).map((n) => n.id), probes };
}

test("home architecture: auto shows the entry when the cockpit answers index registries, probed once", async () => {
  const r = await homeNodes("auto", async () => true);
  assert.ok(r.ids.includes("architecture"));
  assert.equal(r.probes, 1, "once, though the window polled twice");
});

test("home architecture: auto without support has no entry at all (not a disabled one), whether the probe says no or fails", async () => {
  for (const probe of [async () => false, async () => { throw new Error("unknown command"); }]) {
    const r = await homeNodes("auto", probe);
    assert.ok(!r.ids.includes("architecture"));
    assert.equal(r.probes, 1);
  }
});

test("home architecture: on shows it without a probe, off never shows it, and a window without a probe (auto) shows it", async () => {
  const on = await homeNodes("on", async () => false);
  assert.ok(on.ids.includes("architecture"));
  assert.equal(on.probes, 0);
  const off = await homeNodes("off", async () => true);
  assert.ok(!off.ids.includes("architecture"));
  assert.equal(off.probes, 0);
  assert.ok((await homeNodes(undefined)).ids.includes("architecture"));
});

test("startup: a signature waits for the start's background doctor read; a window built again meanwhile signs nothing ('Not signed', nothing said)", async () => {
  const store = new Map<string, unknown>();
  const kept = { get: (k: string) => store.get(k), set: (k: string, v: unknown) => void store.set(k, v) };
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, RANK_TPL];
  let release!: () => void;
  const doctor = new Promise<void>((r) => (release = r));
  let rebuilt = false;
  let says = 0;
  const say = t.say.bind(t);
  t.say = async (r) => { says++; return say(r); };
  const { h, wb } = await setup({ startup: { templates: new CachedRead<TemplateInfo[]>(kept, "slot"), background: t, key: async () => "k", doctorSettled: () => doctor, superseded: () => rebuilt } }, t);
  h.confirmAnswer = true;
  let done = false;
  const out = wb.signBatchAct(rankControl, [rankItem(1, "a")], "Rank 1").then((o) => { done = true; return o; });
  for (let i = 0; i < 10; i++) await new Promise((r) => setImmediate(r));
  assert.equal(done, false, "the signature waits for the doctor read");
  assert.equal(says, 0);
  rebuilt = true;
  release();
  const o = await out;
  assert.equal(o.result, "failed");
  assert.equal(says, 0, "nothing said by the superseded window");
  assert.match(h.errors.at(-1) ?? "", /^Not signed: the window read its keys again/);
});

test("an option click on a package's decision control whose template requires choice: the choice is decided against the start's template list, never the kept one (signed with choice)", async () => {
  // the kept list is the last start's: the package's decision template was not installed then
  const store = new Map<string, unknown>([["slot", { key: "k", value: TEMPLATES }]]);
  const kept = { get: (k: string) => store.get(k), set: (k: string, v: unknown) => void store.set(k, v) };
  const DEC: TemplateInfo = { name: "review-decides", package: "qa.review", fields: { choice: { type: "string", required: true }, lookedAt: { type: "string" } } };
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, DEC];
  const bg = new FakeTransport();
  bg.templateList = [...TEMPLATES, DEC];
  let release!: () => void;
  const listed = new Promise<void>((r) => (release = r));
  const read = bg.templates.bind(bg);
  bg.templates = async () => { await listed; return read(); };
  const { h, wb } = await setup({ startup: { templates: new CachedRead<TemplateInfo[]>(kept, "slot"), background: bg, key: async () => "k" } }, t);
  (wb.packages as unknown as { decisionControlFor: () => unknown }).decisionControlFor = () => ({ package: "qa.review", name: "decides", template: "review-decides", kind: "decision" });
  h.confirmAnswer = true;
  const statusBefore = h.statusMessages.length;
  const out = wb.chooseOption(P1, "a");
  for (let i = 0; i < 5; i++) await new Promise((r) => setImmediate(r));
  assert.deepEqual(h.statusMessages.slice(statusBefore), ["Preparing the sign dialog…"], "the click says at once that it prepares the dialog");
  release();
  assert.equal(await out, "signed", h.errors.at(-1));
  assert.equal(t.says.at(-1)?.template, "review-decides");
  assert.deepEqual(t.says.at(-1)?.fields, { choice: "a" });
});

test("an option click that cannot sign says why to the person (an error and the status bar), never nothing", async () => {
  const { h, wb } = await setup();
  // the package's control names a template the window does not have
  (wb.packages as unknown as { decisionControlFor: () => unknown }).decisionControlFor = () => ({ package: "qa.review", name: "decides", template: "review-decides", kind: "decision" });
  h.confirmAnswer = true;
  assert.equal(await wb.chooseOption(P1, "a"), "failed");
  assert.match(h.errors.at(-1) ?? "", /^Not signed: qa\.review\/decides signs review-decides, which is not installed here/);
  assert.match(h.statusMessages.at(-1) ?? "", /^Not signed: qa\.review\/decides signs review-decides/);
});

test("a decision click on a slow cockpit: logged and 'Preparing the sign dialog…' at once, each wait over 2 s logged, a notice after 30 s (nothing cancelled), a second click on the option starts nothing", async () => {
  const store = new Map<string, unknown>();
  const kept = { get: (k: string) => store.get(k), set: (k: string, v: unknown) => void store.set(k, v) };
  const t = new FakeTransport();
  let release!: () => void;
  const doctor = new Promise<void>((r) => (release = r));
  const rc = recordingClock();
  const { h, wb } = await setup({ clickClock: rc.clock, startup: { templates: new CachedRead<TemplateInfo[]>(kept, "slot"), background: t, key: async () => "k", doctorSettled: () => doctor } }, t);
  h.confirmAnswer = true;
  const logsBefore = h.logs.length;
  const out = wb.chooseOption(P1, "a");
  assert.match(h.logs[logsBefore] ?? "", /^decision click: .+, option a$/, "logged at once");
  assert.deepEqual(h.statusMessages, ["Preparing the sign dialog…"], "in the status bar at once");
  // a second click on the same option while the first waits: no second plan
  assert.equal(await wb.chooseOption(P1, "a"), "failed");
  assert.match(h.logs.at(-1) ?? "", /^decision click: .+, option a: this option is being prepared already; this click starts nothing$/);
  assert.equal(h.statusMessages.length, 1);
  const fire = (ms: number) => { for (const [k, x] of [...rc.timers]) if (x.ms === ms) { rc.timers.delete(k); x.fn(); } };
  fire(2000);
  assert.match(h.logs.at(-1) ?? "", /^decision click: .+, option a: waiting for the cockpit's template list and doctor report \(2 s\)$/);
  assert.deepEqual(h.errors, []);
  assert.deepEqual(h.statusSticky, [true], "Preparing… stays until the dialog or a refusal replaces it");
  fire(30_000);
  // a notice the window closes again (not an error toast that outlives the dialog)
  assert.deepEqual(h.errors, []);
  assert.deepEqual(h.notices, [{ text: "The cockpit has not answered for 30 s: the sign dialog is not open yet. It opens when the cockpit answers.", closed: false }]);
  // the cockpit answers: the dialog opens (the status message and the notice are cleared) and it signs
  release();
  assert.equal(await out, "signed");
  await wb.settled(); // this registry never lists the signed claim: the next read has the decision open again
  assert.equal(h.dialogs.length, 1, "one dialog for the two clicks");
  assert.equal(h.notices[0]?.closed, true, "the notice closed with the dialog");
  assert.deepEqual(h.statusMessages, ["Preparing the sign dialog…", ""]);
  assert.ok(h.logs.some((l) => /waiting for the cockpit's template list and doctor report \(\d+ s\), over$/.test(l)));
  assert.equal(rc.timers.size, 0, "no timer left");
  // the option is free again
  h.confirmAnswer = false;
  assert.equal(await wb.chooseOption(P1, "a"), "cancelled");
});

// --- change events (SPEC §12.5): the window asks by what an event names; the poll is the fallback ---

/** A clock that records the timers the scheduler sets, so a test sees whether the poll's timer runs. */
function recordingClock() {
  const timers = new Map<number, { fn: () => void; ms: number }>();
  let next = 1;
  const clock: Clock = { now: () => 0, setTimeout: (fn, ms) => (timers.set(next, { fn, ms }), next++), clearTimeout: (h) => void timers.delete(h as number) };
  return { clock, timers };
}
/** A source of events the test drives: `offer` is what events() answers (false: this cockpit has none). */
function fakeEvents(offer: boolean) {
  let l: import("../src/transport/port.js").EventsListener | undefined;
  return {
    src: { events: async (x: import("../src/transport/port.js").EventsListener) => ((l = x), offer) },
    live: (v: boolean) => l?.state?.(v),
    moved: (ev: Partial<import("../src/events.js").IndexMoved>) => l?.moved({ slot: "s1", all: false, scopes: [], ...ev }),
    run: (ev: import("../src/events.js").RunEvent) => l?.run?.(ev),
    pulled: (source: string, newIds = 1) => l?.pulled?.({ source, newIds }),
    pullFailed: (source: string, error: string) => l?.pullFailed?.({ source, error, at: "2026-12-10T08:00:00Z" }),
    get listening() { return l !== undefined; },
  };
}
async function withEvents(offer: boolean, t = new FakeTransport()) {
  const h = new FakeHost();
  const rc = recordingClock();
  const ev = fakeEvents(offer);
  const wb = new Workbench(t, h, queries, identity, { ...DEFAULT_CONFIG, surfaceSource: { surfaces: async () => SURFACES }, lockRetry: { attempts: 3, delayMs: 1 }, events: ev.src }, new Scheduler(rc.clock));
  await wb.start();
  // the poll's first timer (0 ms) fires: the first poll runs and sets its timer at the interval
  for (const [k, x] of [...rc.timers]) {
    rc.timers.delete(k);
    x.fn();
  }
  await new Promise((r) => setImmediate(r));
  await wb.refresh();
  // a start's own ticks count as quiet ones when events are live from the start: every test counts from a fresh read
  (wb as unknown as { quietTicks: number }).quietTicks = 0;
  const asked = { moved: [] as string[], changed: 0 };
  wb.packages.claimsMoved = (e) => (asked.moved.push(e.key ?? "?"), 1);
  wb.packages.claimsChanged = () => ++asked.changed;
  return { t, h, wb, rc, ev, asked };
}
const addDecide = (t: FakeTransport, n: string) => (t.answers["N decides"] = [...(t.answers["N decides"] ?? []), { d: iri(n), answers: P1, outcome: "https://schema.org/RejectAction", choice: "b", s: agentIri(AKID), by: "x", byTier: "agent", when: "2026-11-18T12:00:00Z" }]);

/** fire the poll's timer once, as the clock would, and let the tick finish */
async function tick(rc: ReturnType<typeof recordingClock>): Promise<void> {
  for (const [k, x] of [...rc.timers]) {
    rc.timers.delete(k);
    x.fn();
  }
  for (let i = 0; i < 5; i++) await new Promise((r) => setImmediate(r));
}

test("events: with events live the timed tick reads what is not in the index and not the inbox's queries; an event reads those and asks the views that read what it names", async () => {
  const { t, h, wb, rc, ev, asked } = await withEvents(true);
  assert.ok(ev.listening, "the window asked for the events");
  assert.match(h.status.get("poll") ?? "", /^events/, "events() answered that it delivers");
  assert.ok([...rc.timers.values()].some((x) => x.ms === 30_000), "the poll's timer runs");
  ev.live(true);
  assert.match(h.status.get("poll") ?? "", /^events · 1 open$/);
  let lists = 0;
  let tpls = 0;
  const uiList = t.uiList.bind(t);
  const templates = t.templates.bind(t);
  t.uiList = () => (lists++, uiList());
  t.templates = () => (tpls++, templates());
  // the timed tick: ui list and the template list are read, the inbox's queries are not
  const before = t.asked.length;
  addDecide(t, "5");
  await tick(rc);
  assert.equal(lists, 1, "ui list stays timed");
  assert.equal(tpls, 1, "the template list stays timed");
  assert.equal(t.asked.length, before, "no inbox query on the timer while events are live");
  assert.ok([...rc.timers.values()].some((x) => x.ms === 30_000), "the timer goes on");
  assert.equal(asked.changed, 0);
  // an event reads the inbox again, and asks the views that read what it names
  addDecide(t, "7");
  ev.moved({ key: "k1", graphs: ["urn:kton:view:s1:rest"] });
  await new Promise((r) => setImmediate(r));
  await new Promise((r) => setImmediate(r));
  assert.ok(t.asked.length > before, "the event re-reads the inbox");
  assert.equal(lists, 2, "and the tick it starts reads the rest too");
  assert.deepEqual(asked.moved, ["k1"], "the views ask by what the event names");
  assert.equal(asked.changed, 0, "the answers' digest does not re-ask the views while events come");
  assert.ok(h.logs.some((l) => /the index moved \(1 graphs\): 1 open view ask again/.test(l)));
});

test("events: one key is heard once; an event of all asks every view", async () => {
  const { ev, asked } = await withEvents(true);
  ev.live(true);
  ev.moved({ key: "k1", graphs: ["urn:g"] });
  ev.moved({ key: "k1", graphs: ["urn:g"] });
  ev.moved({ key: "k2", all: true });
  await new Promise((r) => setImmediate(r));
  assert.deepEqual(asked.moved, ["k1", "k2"]);
});

test("events: an event with no graphs is the old meaning: the poll compares the answers and re-asks the views", async () => {
  const { t, h, ev, wb, asked } = await withEvents(true);
  ev.live(true);
  addDecide(t, "7");
  ev.moved({ key: "k3", scopes: [{ seed: "x", label: "study" }] });
  await new Promise((r) => setImmediate(r));
  await wb.scheduler.runNow("inbox");
  assert.deepEqual(asked.moved, [], "no graph to match");
  assert.equal(asked.changed, 1, "the poll saw the answers change");
  assert.equal(h.logs.filter((l) => /^the index moved \(no graphs named\)/.test(l)).length, 1, "the log says an event came");
});

test("events: the connection ending brings the inbox's queries back to every tick; the next start takes them off again", async () => {
  const { t, h, rc, ev } = await withEvents(true);
  ev.live(true);
  ev.live(false);
  const before = t.asked.length;
  await tick(rc);
  assert.ok(t.asked.length > before, "polling as before");
  assert.match(h.status.get("poll") ?? "", /^poll 30 s/);
  ev.live(true);
  assert.match(h.status.get("poll") ?? "", /^events/);
});

test("events: a cockpit without events (events() says false, or a window without a source) polls exactly as before", async () => {
  const { t, h, wb, rc, asked, ev } = await withEvents(false);
  assert.match(h.status.get("poll") ?? "", /^poll 30 s · 1 open$/);
  assert.ok([...rc.timers.values()].some((x) => x.ms === 30_000));
  addDecide(t, "7");
  await wb.refresh();
  assert.equal(asked.changed, 1, "the digest re-asks the views");
  assert.equal(asked.moved.length, 0);
  void ev;
  // no source at all: nothing is asked for
  const { wb: plain, rc: rc2 } = await (async () => {
    const rc2 = recordingClock();
    const wb2 = new Workbench(new FakeTransport(), new FakeHost(), queries, identity, { ...DEFAULT_CONFIG, surfaceSource: { surfaces: async () => SURFACES } }, new Scheduler(rc2.clock));
    await wb2.start();
    for (const [k, x] of [...rc2.timers]) {
      rc2.timers.delete(k);
      x.fn();
    }
    await new Promise((r) => setImmediate(r));
    return { wb: wb2, rc: rc2 };
  })();
  assert.ok([...rc2.timers.values()].some((x) => x.ms === 30_000));
  plain.stop();
});

test("events: a connection that was up before the window listens is live by the answer alone (its state(true) went out earlier): no poll of the inbox, and a named event asks only the views it names", async () => {
  const { t, h, wb, rc, asked, ev } = await withEvents(true); // state(true) is never called
  assert.match(h.status.get("poll") ?? "", /^events/);
  const before = t.asked.length;
  await tick(rc);
  assert.equal(t.asked.length, before, "the timed tick reads no inbox query");
  addDecide(t, "7");
  ev.moved({ key: "k1", graphs: ["urn:kton:view:s1:rest"] });
  await wb.settled();
  for (let i = 0; i < 5; i++) await new Promise((r) => setImmediate(r));
  assert.deepEqual(asked.moved, ["k1"]);
  assert.equal(asked.changed, 0, "the digest does not ask every view again");
  // and the end of that connection still brings the poll back
  ev.live(false);
  assert.match(h.status.get("poll") ?? "", /^poll 30 s/);
  wb.stop();
});

test("events: a source that fails to start leaves the poll", async () => {
  const h = new FakeHost();
  const rc = recordingClock();
  const wb = new Workbench(new FakeTransport(), h, queries, identity, { ...DEFAULT_CONFIG, surfaceSource: { surfaces: async () => SURFACES }, events: { events: () => Promise.reject(new Error("cannot run cockpit")) } }, new Scheduler(rc.clock));
  await wb.start();
  await wb.refresh();
  assert.match(h.status.get("poll") ?? "", /^poll 30 s/);
});

test("events: the act's outcome does not wait for the read after the window's own signature (a slow read, even a cold index, never holds the outcome)", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, RANK_TPL];
  const { h, wb } = await setup({}, t);
  manyClaims(t, 1);
  h.confirmAnswer = true;
  // from here every ask waits until released: the read after the signature is slow
  let release: () => void = () => undefined;
  const gate = new Promise<void>((r) => (release = r));
  const ask = t.ask.bind(t);
  let blocked = 0;
  t.ask = async (req) => {
    blocked++;
    await gate;
    return ask(req);
  };
  const out = await Promise.race([wb.signBatchAct(rankControl, [rankItem(1, "a")], "Rank 1"), new Promise<string>((r) => setTimeout(() => r("waited"), 2000))]);
  assert.notEqual(out, "waited", "the signature returned while the read after it was still waiting");
  assert.equal((out as { result: string }).result, "signed");
  assert.ok(blocked > 0, "the read after the signature did start");
  release();
  await wb.settled();
});

test("events: an event that comes while a read is running is not folded into it: one more full read follows, and it sees the claim", async () => {
  const { t, wb, ev } = await withEvents(true);
  ev.live(true);
  const decides = () => (wb as unknown as { decides: unknown[] }).decides.length;
  const before = decides();
  // the read that is running answers from before the claim, then waits (a slow ask)
  let release: () => void = () => undefined;
  const gate = new Promise<void>((r) => (release = r));
  const ask = t.ask.bind(t);
  let started = 0;
  t.ask = async (req) => {
    const r = await ask(req);
    started++;
    if (started <= 5) await gate;
    return r;
  };
  const running = wb.refreshNow();
  for (let i = 0; i < 5; i++) await new Promise((r) => setImmediate(r));
  assert.ok(started > 0, "the read is running");
  // another process signs; the event comes while the read waits
  addDecide(t, "7");
  ev.moved({ key: "k-during", graphs: ["urn:g"] });
  // an event with the same key later is the same state: dropped; a new key is heard
  ev.moved({ key: "k-during", graphs: ["urn:g"] });
  release();
  await running;
  assert.equal(decides(), before + 1, "the read after the event saw the claim");
});

test("events: the safety net: with events live and none heard for QUIET_TICKS ticks, the tick reads the inbox anyway (one log line); an event or a read starts the count again", async () => {
  const { t, h, wb, rc, ev } = await withEvents(true);
  ev.live(true);
  void wb;
  const before = t.asked.length;
  for (let i = 0; i < 3; i++) await tick(rc);
  assert.equal(t.asked.length, before, "quiet ticks read no inbox query");
  await tick(rc);
  assert.ok(t.asked.length > before, "the 4th quiet tick reads the inbox");
  assert.equal(h.logs.filter((l) => /no change event for 4 ticks/.test(l)).length, 1);
  // the count starts again after a read; an event also starts it again
  const after = t.asked.length;
  for (let i = 0; i < 3; i++) await tick(rc);
  assert.equal(t.asked.length, after);
  ev.moved({ key: "k-quiet", graphs: ["urn:g"] });
  await new Promise((r) => setImmediate(r));
  await new Promise((r) => setImmediate(r));
  const afterEvent = t.asked.length;
  for (let i = 0; i < 3; i++) await tick(rc);
  assert.equal(t.asked.length, afterEvent, "3 ticks after the event: still quiet");
});

test("events: events are live only while a connection that accepted them is up: state(false) puts the inbox back on every tick, state(true) takes it off again", async () => {
  const { t, rc, ev } = await withEvents(true);
  ev.live(true);
  let n = t.asked.length;
  await tick(rc);
  assert.equal(t.asked.length, n, "live: none");
  ev.live(false);
  n = t.asked.length;
  await tick(rc);
  assert.ok(t.asked.length > n, "not live: read on the tick");
  ev.live(true);
  n = t.asked.length;
  await tick(rc);
  assert.equal(t.asked.length, n, "live again: none");
});

test("events: a quiet read of the safety net whose answers changed re-asks the open views (one log line); an unchanged one asks nothing", async () => {
  const { t, h, rc, ev, asked } = await withEvents(true);
  ev.live(true);
  // 4 quiet ticks, the answers unchanged: the inbox is read, no view asks again
  for (let i = 0; i < 4; i++) await tick(rc);
  assert.equal(asked.changed, 0, "unchanged: nothing re-asks");
  assert.ok(!h.logs.some((l) => /quiet read found changed answers/.test(l)));
  // an event is lost: another process signs, no indexMoved comes; the 4th quiet tick finds it
  addDecide(t, "7");
  for (let i = 0; i < 3; i++) await tick(rc);
  assert.equal(asked.changed, 0, "before the 4th tick nothing is read");
  await tick(rc);
  assert.equal(asked.changed, 1, "changed: the open views ask again");
  assert.equal(h.logs.filter((l) => /the quiet read found changed answers \(an event was lost\): 1 open view ask again/.test(l)).length, 1);
});

test("events: a failed quiet read (a garbage answer) is no changed digest: the error and the stale mark stay, no view asks again; the read after it is a plain read", async () => {
  const { t, h, rc, ev, asked } = await withEvents(true);
  ev.live(true);
  for (let i = 0; i < 3; i++) await tick(rc);
  addDecide(t, "7"); // changed answers that the failed read must not report
  t.askError = new TransportError("ask: the answer is not JSON", null, "");
  await tick(rc); // the 4th quiet tick: the net's read, and it fails
  assert.match(h.status.get("poll") ?? "", /^polling: error · stale since \d\d:\d\d:\d\d/);
  assert.equal(asked.changed, 0, "a failed read re-asks nothing");
  assert.ok(!h.logs.some((l) => /quiet read found changed answers/.test(l)));
  // still failing on the next tick: the error and the stale mark stay
  await tick(rc);
  assert.match(h.status.get("poll") ?? "", /^polling: error · stale since/);
  assert.equal(asked.changed, 0);
  // the cockpit answers again: this is no net read, so it is no net report either
  t.askError = undefined;
  await tick(rc);
  assert.match(h.status.get("poll") ?? "", /^events · /);
  assert.ok(!h.logs.some((l) => /quiet read found changed answers/.test(l)), "a recovery read is not the net's");
});

test("warnings: while the latest ask carries the own-key warning the status bar says so (one line, full text in the tooltip, no toast); it clears when an ask comes back without it", async () => {
  const t = new FakeTransport();
  const W = "this checkout's own claims (key abcdef0123456789, .kton/keys/self/me.pub) are left out of every answer here: no trust tier holds its public half";
  const { h, wb } = await setup({}, t);
  assert.equal(h.status.get("warning"), undefined, "no warning, no item");
  t.askWarnings = [W];
  await wb.refresh();
  assert.equal(h.status.get("warning"), "Your own claims are not visible to your queries: key abcdef01 is in no trust tier");
  assert.match(h.statusTip.get("warning") ?? "", /left out of every answer here[\s\S]*cockpit doctor/);
  assert.equal(h.statusTone.get("warning"), "warning", "in the warning colour");
  assert.deepEqual(h.errors, [], "no toast");
  const shown = h.statusHistory.length;
  await wb.refresh();
  assert.equal(h.statusHistory.slice(shown).filter((x) => /Your own claims/.test(x)).length, 0, "the same warning does not set the item again");
  t.askWarnings = [];
  await wb.refresh();
  assert.equal(h.status.get("warning"), "", "an ask without it clears the item");
});

test("identity verb: the status item says who the window is in three states; a failed check is in the warning tone, a missing key keeps the old words", async () => {
  const key = (role: string, id: string, verified = true) => ({ role, tier: "person", keyId: id, verified, facts: verified ? [] : [{ fact: "public", ok: false, why: "public key not found" }] });
  const answer = (name: string, verified: boolean) => ({ ok: true as const, value: { name, own: false, verified, tier: verified ? "person" : "", facts: [], keys: [key("claims", "1a2b3c4d5e6f7a8b"), key("fotons", "9988776655443322", verified)] } });
  const t = Object.assign(new FakeTransport(), { identity: async ({ as }: { as?: string }) => answer(as ?? "", true) });
  const ok = await setup({}, t);
  assert.equal(ok.h.status.get("identity"), "as qa-decider · person");
  assert.equal(ok.h.statusTone.get("identity"), undefined);
  assert.match(ok.h.statusTip.get("identity") ?? "", /^person: qa-decider · tier person · key 1a2b3c4d · verified\nagent: qa-decider-agent · tier person · key 1a2b3c4d · verified/);
  // checked and failed
  const t2 = Object.assign(new FakeTransport(), { identity: async ({ as }: { as?: string }) => answer(as ?? "", false) });
  const bad = await setup({}, t2);
  assert.equal(bad.h.status.get("identity"), "as qa-decider · not verified");
  assert.equal(bad.h.statusTone.get("identity"), "warning");
  assert.match(bad.h.statusTip.get("identity") ?? "", /fotons key: public half missing or wrong \(full text and key: Output › kton workbench\)/);
  // the verb is off: not checked
  const t3 = Object.assign(new FakeTransport(), { identity: async () => ({ ok: false as const, refusal: { code: "verb.disabled", reason: "off" } }) });
  const off = await setup({}, t3);
  assert.equal(off.h.status.get("identity"), "as qa-decider · not checked");
  assert.match(off.h.statusTip.get("identity") ?? "", /identity verb is off/);
});

test("surfaces: only the chosen surface disappears and another stays: the views fall back to all, and the switch stays with the remaining one", async () => {
  let list: readonly Surface[] = SURFACES;
  const { h, wb } = await setup({ surfaceSource: { surfaces: async () => list } });
  await wb.switchSurface("ops");
  assert.equal(h.status.get("surface"), "surface: ops");
  assert.equal(openIn(h.trees["inbox"]).length, 0);
  list = SURFACES.filter((s) => s.name === "core");
  await wb.refresh();
  assert.equal(h.status.get("surface"), "surface: all", "back on everything, the switch still shown");
  assert.equal((h.trees["inbox"] ?? []).length, 1, "every area shows again");
  assert.equal(wb.currentSurface, "all");
  await wb.switchSurface("core");
  assert.equal(h.status.get("surface"), "surface: core", "the remaining surface can be chosen");
  await wb.switchSurface("ops");
  assert.equal(h.status.get("surface"), "surface: core", "the one that is gone cannot");
});

test("surfaces: kton.surfaces.current names a surface the source has: the views start on it; one it does not have: on all", async () => {
  const on = await setup({ initialSurface: "ops" });
  assert.equal(on.h.status.get("surface"), "surface: ops");
  assert.equal(openIn(on.h.trees["inbox"]).length, 0, "the ops filter applies from the first read");
  const off = await setup({ initialSurface: "gone" });
  assert.equal(off.h.status.get("surface"), "surface: all");
  assert.equal((off.h.trees["inbox"] ?? []).length, 1);
});

// the side bar's query trees follow the inbox's reads (a spy stands in for the SideBar the window builds with a host that has slot views)
function treeSpy(wb: unknown) {
  const calls = { reread: 0, moved: [] as string[] };
  (wb as { sideBar: unknown }).sideBar = { reread: () => ++calls.reread, moved: (e: { key?: string }) => (calls.moved.push(e.key ?? "?"), 1), sync: async () => undefined, refresh: async () => undefined, visible: () => undefined };
  return calls;
}

test("query trees (a): a serve change event is matched against the tree's read set", async () => {
  const { wb, ev } = await withEvents(true);
  const tree = treeSpy(wb);
  ev.live(true);
  ev.moved({ key: "k1", graphs: ["urn:kton:view:s1:rest"] });
  await new Promise((r) => setImmediate(r));
  assert.deepEqual(tree.moved, ["k1"]);
  assert.equal(tree.reread, 0, "a named event asks by what it names");
});

test("query trees (b): every timed tick without live events reads them again, as the inbox is read; with live events the quiet tick does not", async () => {
  const { rc, ev, wb } = await withEvents(false);
  const tree = treeSpy(wb);
  // events not delivering (the CLI transport, or stdio without events): every tick
  await tick(rc);
  await tick(rc);
  assert.equal(tree.reread, 2, "once per timed tick");
  // events live: the quiet tick reads nothing for the trees
  ev.live(true);
  const before = tree.reread;
  await tick(rc);
  assert.equal(tree.reread, before);
  // an event that names no graph cannot say which view: the trees read again
  ev.moved({ key: "k9", scopes: [{ seed: "x", label: "study" }] });
  await new Promise((r) => setImmediate(r));
  assert.ok(tree.reread > before);
});

test("query trees (c): the window gaining focus reads them again", async () => {
  const { wb } = await withEvents(true);
  const tree = treeSpy(wb);
  wb.setFocused(false);
  assert.equal(tree.reread, 0);
  wb.setFocused(true);
  assert.equal(tree.reread, 1);
});

test("F1: the timed tick reads the push blocks again (a review signed elsewhere shows without Refresh), on the command line as well as with events", async () => {
  const { wb } = await setup();
  let n = 0;
  wb.packages.refreshPush = async () => void n++;
  await wb.refresh();
  assert.equal(n, 1, "one read of the push blocks per tick");
  await wb.scheduler.runNow("inbox");
  assert.equal(n, 2);
});

// ---- W7 and W2: what waits for the person on Home
const ago = (ms: number) => new Date(Date.now() - ms).toISOString();
const H = 3600_000;
const REQ = (n: string, by: string, over: Record<string, string> = {}) => ({ msg: iri(n), kind: "https://example.org/v/requests", area: "qa", title: `Request ${n}`, text: "t", from: "me", fromTier: "self", s: agentIri(by), when: ago(10 * H), ...over });
const ANS = (n: string, to: string, over: Record<string, string> = {}) => ({ msg: iri(n), kind: "https://example.org/v/announces", answers: iri(to), area: "ops", title: `Answer ${n}`, text: "t", from: "helper", fromTier: "self", s: agentIri("9999888877776666"), when: ago(2 * H), ...over });
const PERSON_ONLY: WindowIdentity = { ...identity, agent: { role: "agent", keyName: "", keyId: "" } };
async function withMessages(rows: Array<Record<string, string>>, cfg: Parameters<typeof setup>[0] = {}, id: WindowIdentity = PERSON_ONLY) {
  const t = new FakeTransport();
  t.answers["N messages"] = rows;
  const w = await setup(cfg, t, id);
  const answers = (w.h.trees["home"] ?? []).find((n) => n.id === "answers");
  return { ...w, answers, labels: (answers?.children ?? []).map((c) => c.label) };
}

test("W7: Decisions waiting: oldest first; each row says area · age · from <signer>; a proposal that names another decider is not listed or counted", async () => {
  const t = new FakeTransport();
  const mk = (n: string, over: Record<string, string>) => ({ msg: iri(n), area: "qa", title: `P${n}`, text: "t", why: "w", options: OPTIONS, from: "qa-requestor-claims", fromTier: "self", when: ago(5 * H), ...over });
  t.answers["N proposals"] = [mk("7", { when: ago(30 * 60_000) }), mk("8", { when: ago(3 * 24 * H), area: "ops" }), mk("9", { when: ago(2 * H), decider: "somebody-else" }), mk("a", { when: ago(2 * H), decider: PKID }), mk("b", { when: ago(5 * H), decider: "qa-decider" })];
  const { h } = await setup({}, t);
  const d = (h.trees["home"] ?? [])[0];
  assert.equal(d?.id, "decisions");
  assert.deepEqual(d?.children?.map((c) => c.label), ["P8", "Pb", "Pa", "P7"], "oldest first; P9 names someone else");
  assert.equal(d?.description, "4 unread decisions", "not counted either");
  assert.equal(h.status.get("decisions"), "4 unread decisions");
  assert.deepEqual(d?.children?.map((c) => c.description), ["ops · 3 d · from qa-requestor-claims (self)", "qa · 5 h · from qa-requestor-claims (self)", "qa · 2 h · from qa-requestor-claims (self)", "qa · 30 min · from qa-requestor-claims (self)"]);
});

test("W7: Decisions waiting: a proposal whose decider is another key of this person (member@1's keys query links it) is listed and counted, in Home and in the status item; one for a key of someone else is not", async () => {
  const lead = "eeee111122223333";
  const t = new FakeTransport();
  const mk = (n: string, over: Record<string, string>) => ({ msg: iri(n), area: "qa", title: `P${n}`, text: "t", why: "w", options: OPTIONS, from: "qa-requestor-claims", fromTier: "self", when: ago(5 * H), ...over });
  t.answers["N proposals"] = [mk("7", { decider: lead, when: ago(3 * H) }), mk("8", { decider: "ffff444455556666", when: ago(2 * H) }), mk("9", { decider: AKID, when: ago(H) })];
  // member@1 revision 2: its keys query answers the person's own key and the linked lead key
  const mdir = mkdtempSync(join(tmpdir(), "member-"));
  mkdirSync(join(mdir, "queries"));
  writeFileSync(join(mdir, "queries", "keys.rq"), "SELECT ?person ?key ?keyid ?via ?tier ?by ?note ?when ?link ?back WHERE { }");
  t.packageFixtures = [DECISIONS(), listed(mdir, "member")];
  t.queryList = [...t.queryList, { name: "keys", parameters: ["PERSON"], package: "member" }];
  const base = t.ask.bind(t);
  const lit = (value: string) => ({ type: "literal", value });
  t.ask = async (req: AskRequest): Promise<Outcome<AskResult>> => {
    if (req.name !== "keys") return base(req);
    t.asked.push(req);
    const bindings = [{ keyid: lit(PKID), via: lit("self") }, { keyid: lit(lead), via: lit("link") }];
    return { ok: true, value: { query: "sparql", ref: "", raw: "", sparql: { results: { head: { vars: ["keyid", "via"] }, results: { bindings } } } } as unknown as AskResult };
  };
  const { h, wb } = await setup({}, t);
  await new Promise((r) => setTimeout(r, 10));
  await wb.refresh();
  const d = (h.trees["home"] ?? [])[0];
  assert.deepEqual(d?.children?.map((c) => c.label), ["P7", "P9"], "P8 names a key of someone else");
  assert.equal(h.status.get("decisions"), "2 unread decisions");
  assert.ok(t.asked.some((a) => a.name === "keys"), "the keys query was asked");
  // without the keys query: only the window's own keys
  const t2 = new FakeTransport();
  t2.answers["N proposals"] = t.answers["N proposals"];
  const before = await setup({}, t2);
  assert.deepEqual((before.h.trees["home"] ?? [])[0]?.children?.map((c) => c.label), ["P9"]);
  assert.equal(before.h.status.get("decisions"), "1 unread decision");
});

test("W2: Answers to your requests: listed oldest first with area · age · from <signer>; click opens the thread; the count is on the header only", async () => {
  const { h, answers, labels } = await withMessages([REQ("a", PKID), ANS("b", "a", { when: ago(2 * H) }), ANS("c", "a", { when: ago(5 * 60_000), title: "Newer answer", area: "qa" })]);
  assert.deepEqual(labels, ["Answer b", "Newer answer"], "oldest first; one key: no key in the label");
  assert.equal(answers?.description, "2");
  assert.deepEqual(answers?.children?.map((c) => c.description), ["ops · 2 h · from helper (self)", "qa · 5 min · from helper (self)"]);
  assert.deepEqual(answers?.children?.[0]?.command, { id: "ktonWorkbench.openThread", args: [iri("b")] });
  assert.equal(h.status.get("decisions"), "2 unread decisions", "the status item stays decisions-only");
  // kton-review 859: an answer without a title (a reply post) is listed by its text's first line
  const untitled = await withMessages([REQ("a", PKID), (({ title: _t, ...r }) => r)(ANS("b", "a", { text: "Merged it.\nDetails below" }))]);
  assert.deepEqual(untitled.labels, ["Merged it."]);
  // order in Home: right after Decisions waiting
  assert.deepEqual((h.trees["home"] ?? []).slice(0, 2).map((n) => n.id), ["decisions", "answers"]);
});

test("W2: nothing waiting says what shows here; answers to somebody else's requests are not listed", async () => {
  const none = await withMessages([]);
  assert.deepEqual(none.answers?.children?.map((c) => c.label), ["No answers waiting. Answers to requests you signed show here."]);
  assert.equal(none.answers?.description, "0");
  const other = await withMessages([REQ("a", "5555666677778888"), ANS("b", "a")]);
  assert.deepEqual(other.labels, ["No answers waiting. Answers to requests you signed show here."]);
});

test("W2: what ends an answer: a claim from the requesting key that answers it, cites it in evidence, closes it or is about it", async () => {
  for (const ref of [{ answers: iri("b") }, { evidence: `${iri("x")} ${iri("b")}` }, { closes: iri("b") }, { about: iri("b") }]) {
    const w = await withMessages([REQ("a", PKID), ANS("b", "a"), { msg: iri("e"), kind: "https://example.org/v/announces", area: "qa", title: "Seen", text: "t", s: agentIri(PKID), when: ago(H), ...ref }]);
    assert.deepEqual(w.labels, ["No answers waiting. Answers to requests you signed show here."], JSON.stringify(ref));
  }
});

test("W2: the person key ends an answer to an agent request; an agent key does not end one to a person request", async () => {
  // the request was signed by the agent key; the person key answers the answer: ended
  const agentReq = await withMessages([REQ("a", AKID), ANS("b", "a"), { ...ANS("e", "b", { area: "qa" }), s: agentIri(PKID) }], {}, identity);
  assert.equal(agentReq.answers?.description, "0");
  // the request was the person's; a claim by the agent key about the answer does not end it
  const personReq = await withMessages([REQ("a", PKID), ANS("b", "a"), { ...ANS("e", "b", { area: "qa" }), s: agentIri(AKID) }], {}, identity);
  assert.deepEqual(personReq.labels, ["Answer b (qa-decider)"]);
  // an agent key ends only answers to agent-key requests: its own request's answer is ended by it
  const agentOwn = await withMessages([REQ("a", AKID), ANS("b", "a"), { ...ANS("e", "b", { area: "qa" }), s: agentIri(AKID) }], {}, identity);
  assert.equal(agentOwn.answers?.description, "0");
  // somebody else's claim never ends it
  const stranger = await withMessages([REQ("a", PKID), ANS("b", "a"), { ...ANS("e", "b", { area: "qa" }), s: agentIri("7777777777777777") }]);
  assert.deepEqual(stranger.labels, ["Answer b"]);
});

test("W2: a newer request without a reference does not end an answer", async () => {
  const newer = await withMessages([REQ("a", PKID), ANS("b", "a"), REQ("n", PKID, { when: ago(60_000), title: "Newer request" })]);
  assert.deepEqual(newer.labels, ["Answer b"]);
});

test("W2 (ADR-035): on a thread, an answer waits until the requesting key says something later on that thread, or the thread is closed", async () => {
  const ROOT = iri("a");
  const root = { ...REQ("a", PKID), kind: "https://kton.dev/v/threads/opens", thread: ROOT };
  const answer = { ...ANS("b", "a", { area: "qa" }), kind: "https://kton.dev/v/threads/posts", thread: ROOT, postKind: "answer" };
  const waiting = await withMessages([root, answer]);
  assert.deepEqual(waiting.labels, ["Answer b"], "the post of kind answer is the thread's answer, whatever its kind is called");
  const later = { ...REQ("c", PKID, { when: ago(H), title: "Thanks" }), kind: "https://kton.dev/v/threads/posts", thread: ROOT };
  assert.equal((await withMessages([root, answer, later])).answers?.description, "0", "the requester posted later on the thread");
  const earlier = { ...later, when: ago(5 * H) };
  assert.deepEqual((await withMessages([root, answer, earlier])).labels, ["Answer b"], "a post before the answer ends nothing");
  const t = new FakeTransport();
  t.answers["N messages"] = [root, answer];
  t.answers["N answers"] = [{ d: iri("f"), answers: ROOT, outcome: "done", s: agentIri(PKID), by: "qa-decider-claims", byTier: "self" }];
  const closed = await setup({}, t, PERSON_ONLY);
  assert.equal((closed.h.trees["home"] ?? []).find((n) => n.id === "answers")?.description, "0", "the thread was closed");
});
test("W2: with both keys the row names the requesting key; with one it does not; an answer this window signed itself is not waiting", async () => {
  const both = await withMessages([REQ("a", PKID), ANS("b", "a"), REQ("c", AKID), ANS("d", "c", { when: ago(H) })], {}, identity);
  assert.deepEqual(both.labels, ["Answer b (qa-decider)", "Answer d (qa-decider-agent)"]);
  const onlyPerson = await withMessages([REQ("a", PKID), ANS("b", "a")]);
  assert.deepEqual(onlyPerson.labels, ["Answer b"]);
  const mine = await withMessages([REQ("a", PKID), ANS("b", "a", { s: agentIri(AKID) })], {}, identity);
  assert.equal(mine.answers?.description, "0");
});

test("W2: Noted opens the sign dialog prefilled (announces, answers=<the answer>, text noted): never a one-click sign", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES.filter((x) => x.name !== "announces"), { name: "announces", fields: { area: { type: "string", required: true }, title: { type: "string", required: true }, text: { type: "string", required: true }, answers: { type: "ref" } }, target: "either" } as TemplateInfo];
  t.answers["N messages"] = [REQ("a", PKID), ANS("b", "a", { title: "Here is the file" })];
  const { h, wb } = await setup({}, t);
  // the row has the Actions… menu (a contextValue the menu keys on)
  const row = ((h.trees["home"] ?? []).find((n) => n.id === "answers")?.children ?? [])[0];
  assert.equal(row?.contextValue, "answer");
  h.picks = ["Noted (opens the sign dialog)"];
  const done = wb.answerActions(row?.id);
  await new Promise((r) => setTimeout(r, 20));
  // the dialog is open, nothing is signed until the person ticks and signs
  assert.equal(t.says.length, 0, "no one-click sign");
  assert.equal(h.dialogs.length, 1, h.errors.join("; "));
  const detail = h.dialogs[0]?.detail ?? "";
  assert.match(detail, /announces/);
  assert.match(detail, /noted/);
  assert.match(detail, new RegExp(iri("b").slice(-20)));
  h.confirmAnswer = false; // the person cancels
  await done;
  assert.equal(t.says.length, 0);
});

test("W2: a Noted on an answer does not ping-pong: it ends the answer for the requester, and is no answer for the answer's signer", async () => {
  // A (person key) requests R; B answers it with X; A notes X with N (an announces answering X)
  const N = { ...ANS("n", "x", { area: "qa", title: "Noted: done", when: ago(60_000), text: "noted" }), s: agentIri(PKID) };
  const rows = [REQ("r", PKID), ANS("x", "r", { title: "done", s: agentIri("9999888877776666") }), N];
  const a = await withMessages(rows);
  assert.deepEqual(a.labels, ["No answers waiting. Answers to requests you signed show here."], "A's list: X is ended by the Noted, and nothing else waits");
  // B's window: B signed X, so N (a Noted of X) must not land in B's list
  const B = "9999888877776666";
  const b = await withMessages(rows, {}, { ...identity, person: { ...identity.person, keyId: B, keyName: "qa-helper" }, agent: { role: "agent", keyName: "", keyId: "" } });
  assert.deepEqual(b.labels, ["No answers waiting. Answers to requests you signed show here."], "B's list stays empty: no 'Noted: done'");
});
test("W7: a decider written as the signer label, the key's name, the person IRI or the identity's name matches this window, in any case; so does the window's agent key (all of a person's keys are that person for what waits)", async () => {
  const t = new FakeTransport();
  const mk = (n: string, decider: string) => ({ msg: iri(n), area: "qa", title: `P${n}`, text: "t", why: "w", options: OPTIONS, from: "x", fromTier: "self", when: ago(H), decider });
  t.answers["N proposals"] = [mk("1", "QA-Decider-Claims (person)"), mk("2", "qa-decider"), mk("3", agentIri(PKID)), mk("4", "someone-else-claims (person)"), mk("5", "qa-decider-agent"), mk("6", "qa-decider-agent-claims (agent)"), mk("7", "somebody, QA-DECIDER-claims")];
  const { h } = await setup({}, t);
  assert.deepEqual((h.trees["home"] ?? [])[0]?.children?.map((c) => c.label).sort(), ["P1", "P2", "P3", "P5", "P6", "P7"]);
});

test("N2: a Noted (an announces with answers=<it> and the text exactly 'noted') is no open item: it is not in the Inbox or its count; the noted message says who noted it, in the Inbox and in the thread; 'noted, thanks' is a normal message", async () => {
  const note = (n: string, to: string, text: string, over: Record<string, string> = {}) => ({ ...ANS(n, to, { area: "qa", title: `Noted: ${n}`, text, when: ago(2 * H), from: "qa-requestor-claims" }), ...over });
  const w = await withMessages([ANS("x", "a", { title: "The file", area: "qa", when: ago(5 * H) }), note("n", "x", "noted"), note("m", "x", "noted, thanks", { title: "Thanks" }), note("k", "x", "Noted")], {}, PERSON_ONLY);
  const inbox = w.h.trees["inbox"] ?? [];
  // the exact text is no open row; a longer text and another case are normal messages
  assert.deepEqual(inbox.map((n) => n.label).sort(), ["Noted: k", "Thanks", "The file"]);
  const home = (w.h.trees["home"] ?? []).find((n) => n.id === "inbox");
  assert.equal(home?.description, "3 unread messages", "the Noted is not counted");
  // the noted message carries the muted note
  const row = inbox.find((n) => n.label === "The file");
  assert.match(row?.description ?? "", / · noted by qa-requestor-claims \(self\) · 2 h$/);
  assert.doesNotMatch(inbox.find((n) => n.label === "Thanks")?.description ?? "", /noted by/);
  // and in its thread
  w.wb.openThread(iri("x"));
  assert.match(w.h.panels.at(-1)?.html ?? "", /data-testid="noted">noted by qa-requestor-claims \(self\) · 2 h</);
  // only an announces counts: the same text as a request is a normal message
  const req = await withMessages([ANS("x", "a", { title: "The file", area: "qa" }), { ...note("n", "x", "noted"), kind: "https://example.org/v/requests", title: "A request" }], {}, PERSON_ONLY);
  assert.ok((req.h.trees["inbox"] ?? []).some((n) => n.label === "A request"));
});

test("W7: the '<key name>-claims' form is pinned: with an identity name that differs from the person key's name, only that form matches", async () => {
  const t = new FakeTransport();
  const mk = (n: string, decider: string) => ({ msg: iri(n), area: "qa", title: `P${n}`, text: "t", why: "w", options: OPTIONS, from: "x", fromTier: "self", when: ago(H), decider });
  t.answers["N proposals"] = [mk("1", "qa-decider-claims (person)"), mk("2", "session-7-claims"), mk("3", "other-claims (person)")];
  // the identity's hint name is "session-7": the key's own name "qa-decider" is the only thing that makes "qa-decider-claims" match
  const w = await setup({}, t, { ...identity, hintName: "session-7" });
  assert.deepEqual((w.h.trees["home"] ?? [])[0]?.children?.map((c) => c.label).sort(), ["P1", "P2"]);
  const onlyKey = await setup({}, t, { ...identity, hintName: "" });
  assert.deepEqual((onlyKey.h.trees["home"] ?? [])[0]?.children?.map((c) => c.label), ["P1"], "with no hint name the key's own signer label is what is left");
});

const ANNOUNCES = (extra: Record<string, unknown> = {}) => ({ name: "announces", fields: { area: { type: "string", required: true }, title: { type: "string", required: true }, text: { type: "string", required: true }, answers: { type: "ref" } }, target: "either", ...extra }) as TemplateInfo;
async function notedWith(templates: TemplateInfo[]) {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES.filter((x) => x.name !== "announces"), ...templates];
  t.answers["N messages"] = [REQ("a", PKID), ANS("b", "a", { title: "Here is the file" })];
  const w = await setup({}, t);
  const row = ((w.h.trees["home"] ?? []).find((n) => n.id === "answers")?.children ?? [])[0];
  w.h.picks = ["Noted (opens the sign dialog)"];
  const done = w.wb.answerActions(row?.id);
  await new Promise((r) => setTimeout(r, 20));
  await done;
  return { ...w, t };
}

test("D1: Noted finds `announces` among the templates the window offers, from any package: a package-named template opens the prefilled dialog", async () => {
  const w = await notedWith([ANNOUNCES({ package: "qa.vocab" })]);
  assert.equal(w.h.dialogs.length, 1, w.h.errors.join("; "));
  assert.match(w.h.dialogs[0]?.detail ?? "", /announces/);
  assert.match(w.h.dialogs[0]?.detail ?? "", /noted/);
  assert.equal(w.t.says.length, 0, "nothing is signed without the person");
  // the clash form <package>/<name> is found too
  const clash = await notedWith([ANNOUNCES({ name: "qa.vocab/announces", package: "qa.vocab" })]);
  assert.equal(clash.h.dialogs.length, 1, clash.h.errors.join("; "));
});

test("D1: several packages offer announces: the first is used, and the log says which", async () => {
  const w = await notedWith([ANNOUNCES({ name: "one/announces", package: "one" }), ANNOUNCES({ name: "two/announces", package: "two" })]);
  assert.equal(w.h.dialogs.length, 1, w.h.errors.join("; "));
  assert.ok(w.h.logs.some((l) => /noted: 2 templates offer announces \(one\/announces from one, two\/announces from two\); signing with one\/announces/.test(l)), w.h.logs.join("\n"));
});

test("D1/ADR-035: a window with no announces template has no Noted act at all: the answer row has no Actions…, its tooltip names none, and nothing is signed", async () => {
  const w = await notedWith([]);
  const row = ((w.h.trees["home"] ?? []).find((n) => n.id === "answers")?.children ?? [])[0];
  assert.equal(row?.contextValue, undefined, "no Actions… on the row");
  assert.doesNotMatch(row?.tooltip ?? "", /Noted/);
  assert.equal(w.h.dialogs.length, 0);
  assert.deepEqual(w.h.errors, [], "nothing to refuse: the act is not there");
  assert.equal(w.t.says.length, 0);
});

test("F1: a message with no area, title or text still has a row, and is counted", async () => {
  const w = await withMessages([REQ("a", PKID), ANS("b", "a"), { msg: iri("u"), kind: "https://example.org/v/announces", s: agentIri("7777777777777777"), from: "x", fromTier: "self", when: ago(2 * H) }]);
  const inbox = w.h.trees["inbox"] ?? [];
  assert.ok(inbox.some((n) => n.label === "(no title)"), "a message with no title keeps its row");
  assert.equal((w.h.trees["home"] ?? []).find((n) => n.id === "inbox")?.description, `${inbox.length} unread messages`);
});
test("D1: only a template that can say a Noted (answers and text) is used: one/announces lacks answers, two/announces has it: the dialog signs two/announces with answers set", async () => {
  const noAnswers = ANNOUNCES({ name: "one/announces", package: "one", fields: { area: { type: "string", required: true }, title: { type: "string", required: true }, text: { type: "string", required: true } } });
  const w = await notedWith([noAnswers, ANNOUNCES({ name: "two/announces", package: "two" })]);
  assert.equal(w.h.dialogs.length, 1, w.h.errors.join("; "));
  assert.match(w.h.dialogs[0]?.detail ?? "", /Template: two\/announces/);
  assert.match(w.h.dialogs[0]?.detail ?? "", new RegExp(iri("b").slice(-20)), "answers is set: the Noted refers to the answer");
});

test("D1: two templates that can answer: the one in the answer's own vocabulary is picked, even when it is listed second", async () => {
  const other = ANNOUNCES({ name: "one/announces", package: "one", predicate: "https://other.example/v/announces" });
  const own = ANNOUNCES({ name: "two/announces", package: "two", predicate: "https://example.org/v/announces" }); // the rows' kind is https://example.org/v/announces
  const w = await notedWith([other, own]);
  assert.equal(w.h.dialogs.length, 1, w.h.errors.join("; "));
  assert.match(w.h.dialogs[0]?.detail ?? "", /Template: two\/announces/);
});

test("D1: an announces template that cannot say a Noted (no answers) is none: no Noted act, and nothing is signed", async () => {
  const noAnswers = ANNOUNCES({ package: "one", fields: { area: { type: "string", required: true }, title: { type: "string", required: true }, text: { type: "string", required: true } } });
  const w = await notedWith([noAnswers]);
  const row = ((w.h.trees["home"] ?? []).find((n) => n.id === "answers")?.children ?? [])[0];
  assert.equal(row?.contextValue, undefined);
  assert.equal(w.h.dialogs.length, 0);
  assert.equal(w.t.says.length, 0);
});


// --- B10: any claim by an id prefix ---

const FIND_ROW = (hexChar: string, extra: Record<string, string> = {}) => ({ c: iri(hexChar), pred: "https://example.org/v/done", tpl: "https://example.org/v/done", s: agentIri(PKID), from: "lab-signer", fromTier: "self", when: new Date(Date.now() - 2 * 86_400_000).toISOString(), scopeLabel: "demo", ...extra });

test("open by id: a proposal for another decider is not called decided; it opens to read only, also in a window without a person key", async () => {
  const { FIND_QUERY } = await import("../src/ui/claim.js");
  const nobody = { ...identity, person: { ...identity.person, keyId: "", keyName: "" } };
  for (const [who, id] of [["another person's window", identity], ["a window without a person key", nobody]] as const) {
    for (const [decider, said] of [["ffff444455556666", "ffff444455556666"], [agentIri("ffff444455556666"), "ffff444455556666"], ["lead-a", "lead-a"]] as const) {
      const t = new FakeTransport();
      t.answers["N proposals"] = [{ msg: iri("a"), area: "qa", title: "For the lead", text: "t", why: "w", options: OPTIONS, from: "x", fromTier: "self", when: "2026-11-18T10:00:00Z", decider }];
      // a claim of the decision template that does not count is no decision
      t.answers["N decides"] = [{ d: iri("8"), answers: iri("a"), outcome: "https://schema.org/AcceptAction", choice: "b", s: agentIri("9999444455556666"), by: "some-agent", byTier: "agent", when: "2026-11-18T11:00:00Z" }];
      t.answers[FIND_QUERY] = [FIND_ROW("a", { title: "For the lead" })];
      const { h, wb } = await setup({}, t, id);
      const said1 = await wb.openById("aaaaaaaa");
      assert.equal(said1, "Read only, for another to decide: For the lead", who);
      assert.equal(h.infos.at(-1), said1);
      const p = h.panels.at(-1);
      assert.equal(p?.key, `claim:${HEX("a")}`, "its Claim page");
      assert.doesNotMatch(p?.html ?? "", /data-choice|data-testid="choose-/, "no choice there");
      assert.ok(p?.html.includes(`data-testid="for-another">This is for <span class="mono">${said}</span> to decide. When this page was opened, this window did not have that key and knew of no decision on it.</div>`), "the page says who decides, and stays");
      wb.stop();
    }
  }
});

test("claim page: the line that a proposal is for another decider stands only on such a one, not on a decided one, the person's own or another claim", async () => {
  const { FIND_QUERY } = await import("../src/ui/claim.js");
  const P = (over: Record<string, string>) => ({ msg: iri("a"), area: "qa", title: "T", text: "t", why: "w", options: OPTIONS, from: "x", fromTier: "self", when: "2026-11-18T10:00:00Z", ...over });
  const D = { d: iri("8"), answers: iri("a"), outcome: "https://schema.org/AcceptAction", choice: "b", s: agentIri("ffff444455556666"), by: "lead", byTier: "agent", byDecider: "true", when: "2026-11-18T11:00:00Z" };
  for (const [what, proposal, decides, line] of [
    ["for another", P({ decider: "ffff444455556666" }), [], true],
    ["for another, decided", P({ decider: "ffff444455556666" }), [D], false],
    ["for the person", P({ decider: PKID }), [], false],
    ["for anyone", P({}), [], false],
    ["another claim", P({ msg: iri("b"), decider: "ffff444455556666" }), [], false],
  ] as const) {
    const t = new FakeTransport();
    t.answers["N proposals"] = [proposal];
    t.answers["N decides"] = [...decides];
    t.answers[FIND_QUERY] = [FIND_ROW("a", { title: "T" })];
    const { h, wb } = await setup({}, t);
    await wb.openClaim(FIND_ROW("a", { title: "T" }));
    const p = h.panels.at(-1);
    assert.equal(p?.key, `claim:${HEX("a")}`, what);
    assert.equal(/data-testid="for-another"/.test(p?.html ?? ""), line, what);
    wb.stop();
  }
});

test("open by id: input forms, under 8 hex digits says so before any ask, and the fallback asks only when nothing shown matches", async () => {
  const { FIND_QUERY } = await import("../src/ui/claim.js");
  const t = new FakeTransport();
  t.answers[FIND_QUERY] = [FIND_ROW("a")];
  t.answers[(await import("../src/ui/claim.js")).FIELDS_QUERY] = [{ p: "https://kton.dev/v/lab/title", o: "A title" }];
  const { h, wb } = await setup({}, t);
  const before = t.asked.length;
  assert.equal(await wb.openById("abc1234"), "Give at least 8 hex digits.");
  assert.equal(await wb.openById("sha256:abc"), "Give at least 8 hex digits.");
  assert.equal(await wb.openById(`https://kton.dev/o/abc`), "Give at least 8 hex digits.");
  assert.equal(t.asked.length, before, "nothing asked");
  // a proposal shown matches: no fallback ask
  await wb.openById("11111111");
  assert.equal(t.asked.length, before, "a shown proposal is found without the search");
  for (const form of ["aaaaaaaa", " sha256:AAAAAAAA ", `https://kton.dev/o/${HEX("a")}`, sha("a")]) {
    t.asked.length = 0;
    assert.match(await wb.openById(form), /^Opened the claim sha256:a{64}$/, form);
    const find = t.asked.filter((a) => a.sparql === FIND_QUERY);
    assert.equal(find.length, 1, "one search");
    assert.deepEqual(find[0]?.bind, { HEX: form.trim().toLowerCase().replace(/^(sha256:|https:\/\/kton\.dev\/o\/)/, "") });
  }
  assert.equal(h.panels.at(-1)?.key, `claim:${HEX("a")}`);
  assert.match(h.panels.at(-1)?.html ?? "", /Claim aaaaaaaa/);
});

test("open by id: several matches are a pick with title, signer, age and 8 hex; none says so without a count; a timeout says so", async () => {
  const { FIND_QUERY } = await import("../src/ui/claim.js");
  const t = new FakeTransport();
  t.answers[FIND_QUERY] = [FIND_ROW("a", { title: "First" }), FIND_ROW("a", { title: "First" }), { ...FIND_ROW("a"), c: `https://kton.dev/o/aaaaaaaa${"b".repeat(56)}`, tpl: "https://example.org/v/proposes", from: "other" }];
  const { h, wb } = await setup({}, t);
  h.picks.push("First · lab-signer · 2 d · aaaaaaaaa");
  assert.match(await wb.openById("aaaaaaaa"), /^Opened the claim sha256:a{64}$/);
  // the pick rows (what the person saw)
  const { pickLabel } = await import("../src/ui/claim.js");
  assert.equal(pickLabel(t.answers[FIND_QUERY]?.[2] ?? {}, Date.now(), 9), "Proposes by other · other · 2 d · aaaaaaaab");
  t.answers[FIND_QUERY] = [];
  assert.equal(await wb.openById("99999999"), "No claim with the id 99999999 that this window can read.");
  assert.ok(!/\d+ (claims|hidden)/.test(h.infos.at(-1) ?? ""), "no count");
  // timeout
  wb.claimSearchTimeoutMs = 5;
  t.ask = () => new Promise(() => {});
  assert.equal(await wb.openById("99999999"), "The search took too long; try a longer id.");
  assert.equal(h.errors.at(-1), "The search took too long; try a longer id.");
});

test("ADR-035: the Claim page says who withdrew a claim as the admitted packages' withdrawals query says: by its proposer it is withdrawn, by another key it is not, and who signed it is said", async () => {
  const { FIND_QUERY, RELATED_QUERY } = await import("../src/ui/claim.js");
  const t = new FakeTransport();
  t.queryList = [...t.queryList, { name: "withdrawals", parameters: [], package: "decisions" }];
  t.answers[FIND_QUERY] = [FIND_ROW("a")];
  // the related query also sees the withdraws (its predicate ends in withdraws): that alone withdraws nothing
  t.answers[RELATED_QUERY] = [{ x: iri("b"), p: "https://kton.dev/v/about", pred: "https://kton.dev/v/decisions/withdraws", s: agentIri(PKID), from: "lab-signer", when: "2026-12-08T09:00:00Z" }];
  const row = (byProposer: string, by: string) => ({ d: iri("b"), answers: iri("a"), s: agentIri(PKID), by, byTier: "self", when: "2026-12-08T09:00:00Z", byProposer, type: "https://kton.dev/v/decisions/withdraws" });
  t.answers["N withdrawals"] = [row("true", "lab-signer")];
  const { h, wb } = await setup({}, t);
  assert.match(await wb.openById("aaaaaaaa"), /^Opened the claim/);
  assert.match(h.panels.at(-1)?.html ?? "", /data-testid="closed">Withdrawn by its proposer, lab-signer · 08\.12\./);
  assert.ok(t.asked.some((q) => q.name === "withdrawals"), "asked by the name its package declares");
  t.answers["N withdrawals"] = [row("false", "other-signer")];
  await wb.openById("aaaaaaaa");
  const html = h.panels.at(-1)?.html ?? "";
  assert.doesNotMatch(html, /data-testid="closed"/, "another key's withdraws withdraws nothing");
  assert.match(html, /data-testid="withdrawal-other">A withdrawal by other-signer, who is not its proposer/);
  t.answers["N withdrawals"] = [];
  await wb.openById("aaaaaaaa");
  assert.doesNotMatch(h.panels.at(-1)?.html ?? "", /Withdrawn|withdrawal-other/, "no withdrawals row: the predicate's name says nothing");
});

test("ADR-035: the Claim page says who closed a claim as the admitted packages' answers query says, whatever the closing template is called", async () => {
  const { FIND_QUERY } = await import("../src/ui/claim.js");
  const t = new FakeTransport();
  t.answers[FIND_QUERY] = [FIND_ROW("a")];
  t.answers["N answers"] = [{ d: iri("c"), answers: iri("a"), outcome: "x", s: agentIri("9999888877776666"), by: "closer-claims", byTier: "self", when: "2026-12-09T09:00:00Z" }];
  const { h, wb } = await setup({}, t);
  await wb.openById("aaaaaaaa");
  assert.match(h.panels.at(-1)?.html ?? "", /data-testid="closed">Closed by closer-claims · 09\.12\./);
});

// --- B11: the signed version of a file, from the Claim page ---

test("Signed files: the signed version opens from .kton/blobs or .kton/local/blobs; never the working copy; a mismatch opens nothing", async () => {
  const { mkdtempSync, mkdirSync, writeFileSync } = await import("node:fs");
  const { tmpdir } = await import("node:os");
  const { join } = await import("node:path");
  const { createHash } = await import("node:crypto");
  const { FIND_QUERY, FIELDS_QUERY } = await import("../src/ui/claim.js");
  const root = mkdtempSync(join(tmpdir(), "signed-"));
  const put = (dir: string, text: string, as?: string): string => {
    const hex = createHash("sha256").update(text).digest("hex");
    const at = join(root, ...dir.split("/"), (as ?? hex).slice(0, 2));
    mkdirSync(at, { recursive: true });
    writeFileSync(join(at, as ?? hex), text);
    return hex;
  };
  const shared = put(".kton/blobs", "signed text\n");
  const local = put(".kton/local/blobs", "local text\n");
  const bad = createHash("sha256").update("expected").digest("hex");
  put(".kton/blobs", "other bytes", bad);
  const gone = createHash("sha256").update("not kept").digest("hex");
  writeFileSync(join(root, "work.txt"), "the working copy differs\n");
  writeFileSync(join(root, "same.txt"), "signed text\n");
  const t = new FakeTransport();
  t.answers[FIND_QUERY] = [FIND_ROW("a")];
  const fields = [shared, local, bad, gone].map((h, i) => ({ p: `https://kton.dev/v/lab/file${i}`, o: `sha256:${h}` }));
  t.answers[FIELDS_QUERY] = [...fields, { p: "https://kton.dev/v/lab/title", o: "T" }];
  const h = new FakeHost();
  h.repoRoot = root;
  const wb = new Workbench(t, h, queries, identity, { ...DEFAULT_CONFIG, surfaceSource: { surfaces: async () => SURFACES }, lockRetry: { attempts: 3, delayMs: 1 } }, new Scheduler(manualClock));
  await wb.start();
  await wb.refresh();
  // this window signed the shared file from work.txt (changed since) and the local one from nowhere it knows
  (wb as unknown as { noteKept(id: string, k: unknown): void }).noteKept(`sha256:${"a".repeat(64)}`, [{ path: "work.txt", hash: `sha256:${shared}`, where: "shared" }, { path: "gone.txt", hash: `sha256:${gone}`, where: "no", why: "larger than claims.keepMaxBytes" }]);
  await wb.openById("aaaaaaaa");
  const html = h.panels.at(-1)?.html ?? "";
  assert.match(html, /<h2>Signed files<\/h2>/);
  assert.match(html, new RegExp(`data-signed="0"[^>]*>work\\.txt</a> · <span[^>]*>signed ${shared.slice(0, 8)}</span> · changed since · <a href="#" data-compare="0"[^>]*>Compare with working copy</a>`));
  assert.match(html, new RegExp(`data-signed="1"[^>]*>File1 file</a> · <span[^>]*>signed ${local.slice(0, 8)}</span>`), "found in local; no path known, so no comparison");
  assert.match(html, new RegExp(`data-testid="signed-name">File2 file</span> · <span[^>]*>signed ${bad.slice(0, 8)}</span> · <span class="warn" data-testid="signed-mismatch">the kept copy does not match its hash; not opened</span>`));
  assert.match(html, new RegExp(`data-testid="signed-name">gone\\.txt</span> · <span[^>]*>signed ${gone.slice(0, 8)}</span> · <span class="muted">not kept: larger than 64 MiB</span>`), "no link, the reason");
  assert.ok(html.indexOf("Signed files") < html.indexOf("All fields"));
  // a page click opens the verified bytes under the designer's tab title
  const msg = h.panels.at(-1)?.onMessage;
  msg?.({ kind: "signed", index: 0 });
  await new Promise((r) => setTimeout(r, 50));
  assert.deepEqual(h.signedOpened.map((o) => [o.title, o.text]), [[`work.txt (signed ${(await import("../src/ui/claim.js")).dayMonth(FIND_ROW("a")["when"])}, ${shared.slice(0, 8)})`, "signed text\n"]], "the signed bytes, not work.txt");
  msg?.({ kind: "signed", index: 1 });
  await new Promise((r) => setTimeout(r, 50));
  assert.equal(h.signedOpened.at(-1)?.text, "local text\n");
  msg?.({ kind: "signed", index: 2 });
  msg?.({ kind: "signed", index: 3 });
  await new Promise((r) => setTimeout(r, 50));
  assert.equal(h.signedOpened.length, 2, "a mismatch and a missing copy open nothing");
  // compare: signed on the left (its bytes), the working file on the right
  msg?.({ kind: "compare", index: 0 });
  await new Promise((r) => setTimeout(r, 50));
  assert.equal(h.compared.length, 1);
  assert.equal(h.compared[0]?.working, join(root, "work.txt"));
  assert.match(h.compared[0]?.title ?? "", /^work\.txt: signed \d\d\.\d\d\. \u2194 working copy$/);
  assert.equal(h.compared[0]?.text, "signed text\n");
  // unchanged since / not in this workspace
  (wb as unknown as { noteKept(id: string, k: unknown): void }).noteKept(`sha256:${"a".repeat(64)}`, [{ path: "same.txt", hash: `sha256:${shared}`, where: "shared" }]);
  await wb.openById("aaaaaaaa");
  assert.match(h.panels.at(-1)?.html ?? "", /· unchanged since(?! · <a)/);
  (wb as unknown as { noteKept(id: string, k: unknown): void }).noteKept(`sha256:${"a".repeat(64)}`, [{ path: "missing.txt", hash: `sha256:${shared}`, where: "shared" }]);
  await wb.openById("aaaaaaaa");
  assert.match(h.panels.at(-1)?.html ?? "", /· not in this workspace/);
});

test("Signed files: with no blob the working file with other bytes is never shown or opened: not here yet", async () => {
  const { mkdtempSync, writeFileSync } = await import("node:fs");
  const { tmpdir } = await import("node:os");
  const { join } = await import("node:path");
  const { FIND_QUERY, FIELDS_QUERY } = await import("../src/ui/claim.js");
  const root = mkdtempSync(join(tmpdir(), "signed-"));
  writeFileSync(join(root, "notes.txt"), "working bytes\n");
  const hex = "7".repeat(64);
  const t = new FakeTransport();
  t.answers[FIND_QUERY] = [FIND_ROW("a")];
  t.templateList = [...TEMPLATES, { name: "lab", predicate: "https://example.org/v/done", target: "either", fields: { attachment: { type: "file" } } }];
  t.answers[FIELDS_QUERY] = [{ p: "https://kton.dev/v/about", o: `sha256:${hex}` }, { p: "https://kton.dev/v/lab/attachment", o: `sha256:${"8".repeat(64)}` }];
  const h = new FakeHost();
  h.repoRoot = root;
  const wb = new Workbench(t, h, queries, identity, { ...DEFAULT_CONFIG, surfaceSource: { surfaces: async () => SURFACES }, lockRetry: { attempts: 3, delayMs: 1 } }, new Scheduler(manualClock));
  await wb.start();
  await wb.refresh();
  (wb as unknown as { noteKept(id: string, k: unknown): void }).noteKept(`sha256:${"a".repeat(64)}`, [{ path: "notes.txt", hash: `sha256:${hex}`, where: "shared" }]);
  await wb.openById("aaaaaaaa");
  const html = h.panels.at(-1)?.html ?? "";
  assert.match(html, /data-testid="signed-name">notes\.txt<\/span> · <span[^>]*>signed 77777777<\/span> · <span class="muted">not on this machine; a pull may bring it<\/span>/);
  assert.match(html, /Attachment file<\/span> · <span[^>]*>signed 88888888<\/span> · <span class="muted">not on this machine; a pull may bring it<\/span>/, "no path known: the field in words, then file");
  assert.doesNotMatch(html, /data-signed=|data-compare=|working bytes/);
  h.panels.at(-1)?.onMessage?.({ kind: "signed", index: 0 });
  h.panels.at(-1)?.onMessage?.({ kind: "compare", index: 0 });
  await new Promise((r) => setTimeout(r, 50));
  assert.equal(h.signedOpened.length + h.compared.length, 0);
});

test("Signed files: a binary kept copy is not opened as text and has no compare", async () => {
  const { mkdtempSync, mkdirSync, writeFileSync } = await import("node:fs");
  const { tmpdir } = await import("node:os");
  const { join } = await import("node:path");
  const { createHash } = await import("node:crypto");
  const { FIND_QUERY, FIELDS_QUERY } = await import("../src/ui/claim.js");
  const root = mkdtempSync(join(tmpdir(), "signed-"));
  const bytes = Buffer.from([0x89, 0x50, 0, 1, 2, 3]);
  const hex = createHash("sha256").update(bytes).digest("hex");
  mkdirSync(join(root, ".kton", "blobs", hex.slice(0, 2)), { recursive: true });
  writeFileSync(join(root, ".kton", "blobs", hex.slice(0, 2), hex), bytes);
  writeFileSync(join(root, "logo.png"), "changed");
  const t = new FakeTransport();
  t.answers[FIND_QUERY] = [FIND_ROW("a")];
  t.answers[FIELDS_QUERY] = [{ p: "https://kton.dev/v/about", o: `sha256:${hex}` }];
  const h = new FakeHost();
  h.repoRoot = root;
  const wb = new Workbench(t, h, queries, identity, { ...DEFAULT_CONFIG, surfaceSource: { surfaces: async () => SURFACES }, lockRetry: { attempts: 3, delayMs: 1 } }, new Scheduler(manualClock));
  await wb.start();
  await wb.refresh();
  (wb as unknown as { noteKept(id: string, k: unknown): void }).noteKept(`sha256:${"a".repeat(64)}`, [{ path: "logo.png", hash: `sha256:${hex}`, where: "shared" }]);
  await wb.openById("aaaaaaaa");
  const html = h.panels.at(-1)?.html ?? "";
  assert.match(html, /logo\.png<\/span> · <span[^>]*>signed [0-9a-f]{8}<\/span> · changed since · <span class="muted" data-testid="signed-binary">binary file, 6 B; not shown as text/);
  assert.doesNotMatch(html, /data-signed=|data-compare=/);
  h.panels.at(-1)?.onMessage?.({ kind: "signed", index: 0 });
  h.panels.at(-1)?.onMessage?.({ kind: "compare", index: 0 });
  await new Promise((r) => setTimeout(r, 50));
  assert.equal(h.signedOpened.length + h.compared.length, 0);
});

test("Signed files: an unreadable subject claim or a string holding a hash is no signed file; a copy kept by another claim shows no path", async () => {
  const { mkdtempSync, mkdirSync, writeFileSync } = await import("node:fs");
  const { tmpdir } = await import("node:os");
  const { join } = await import("node:path");
  const { createHash } = await import("node:crypto");
  const { FIND_QUERY, FIELDS_QUERY } = await import("../src/ui/claim.js");
  const root = mkdtempSync(join(tmpdir(), "signed-"));
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, { name: "notes", predicate: "https://example.org/v/done", target: "claim", fields: { text: { type: "string" }, dataset: { type: "string" } } }];
  t.answers[FIND_QUERY] = [FIND_ROW("a")];
  t.answers[FIELDS_QUERY] = [{ p: "https://kton.dev/v/about", o: iri("c") }, { p: "https://kton.dev/v/lab/dataset", o: `sha256:${"d".repeat(64)}` }, { p: "https://kton.dev/v/lab/text", o: "t" }];
  const h = new FakeHost();
  h.repoRoot = root;
  const wb = new Workbench(t, h, queries, identity, { ...DEFAULT_CONFIG, surfaceSource: { surfaces: async () => SURFACES }, lockRetry: { attempts: 3, delayMs: 1 } }, new Scheduler(manualClock));
  await wb.start();
  await wb.refresh();
  await wb.openById("aaaaaaaa");
  let html = h.panels.at(-1)?.html ?? "";
  assert.doesNotMatch(html, /Signed files|Subject file|Dataset file/);
  assert.match(html, /About: <span[^>]*>cccccccc<\/span> · no claim with this id that this window can read/, "the unreadable About shows its reference line only");
  assert.equal((html.match(/cccccccc/g) ?? []).length >= 1 && !/signed cccccccc/.test(html), true);
  // the same bytes kept for another claim: no path
  const bytes = "licence text\n";
  const hex = createHash("sha256").update(bytes).digest("hex");
  mkdirSync(join(root, ".kton", "blobs", hex.slice(0, 2)), { recursive: true });
  writeFileSync(join(root, ".kton", "blobs", hex.slice(0, 2), hex), bytes);
  t.answers[FIELDS_QUERY] = [{ p: "https://kton.dev/v/lab/dataset", o: `sha256:${hex}` }];
  (wb as unknown as { noteKept(id: string, k: unknown): void }).noteKept(`sha256:${"9".repeat(64)}`, [{ path: "LICENSE", hash: `sha256:${hex}`, where: "shared" }]);
  await wb.openById("aaaaaaaa");
  html = h.panels.at(-1)?.html ?? "";
  assert.match(html, /Dataset file<\/a>/, "the copy is here, so it is shown, without the other claim's path");
  assert.doesNotMatch(html, /LICENSE/);
});

test("a readable reference with no title field reads \"<template in words> by <signer>\"", async () => {
  const { FIND_QUERY, FIELDS_QUERY } = await import("../src/ui/claim.js");
  const t = new FakeTransport();
  t.answers[FIND_QUERY] = [FIND_ROW("a")];
  t.answers[FIELDS_QUERY] = [
    { p: "https://kton.dev/v/lab/answers", o: iri("b"), ref: "true", rtpl: "https://example.org/v/requests", rfrom: "lab-signer" },
    { p: "https://kton.dev/v/lab/evidence", o: iri("c"), ref: "true", rt: "Titled one", rtpl: "https://example.org/v/requests", rfrom: "z" },
  ];
  const { h, wb } = await setup({}, t);
  await wb.openById("aaaaaaaa");
  const html = h.panels.at(-1)?.html ?? "";
  assert.match(html, /Answers: <a[^>]*>Requests by lab-signer<\/a>/);
  assert.match(html, /Evidence: <a[^>]*>Titled one<\/a>/);
  assert.doesNotMatch(html, />claim<\/a>/);
});

test("a co-signed referenced claim and a co-signed answer come back once per binding: listed once, with the signers joined", async () => {
  const { FIND_QUERY, FIELDS_QUERY, RELATED_QUERY } = await import("../src/ui/claim.js");
  const t = new FakeTransport();
  t.answers[FIND_QUERY] = [FIND_ROW("a")];
  const ref = (rfrom: string) => ({ p: "https://kton.dev/v/lab/answers", o: iri("b"), ref: "true", rtpl: "https://example.org/v/requests", rfrom });
  t.answers[FIELDS_QUERY] = [ref("alice"), ref("bob")];
  const ans = (from: string, s: string) => ({ x: iri("c"), p: "https://kton.dev/v/lab/answers", pred: "https://example.org/v/done", s, from });
  t.answers[RELATED_QUERY] = [ans("alice", "https://kton.dev/agent/1111"), ans("bob", "https://kton.dev/agent/2222")];
  const { h, wb } = await setup({}, t);
  await wb.openById("aaaaaaaa");
  const html = h.panels.at(-1)?.html ?? "";
  assert.equal((html.match(/data-testid="reference">Answers:/g) ?? []).length, 1, "one reference line");
  assert.match(html, /Answers: <a[^>]*>Requests by alice, bob<\/a>/);
  assert.equal((html.match(/<td><code>https:\/\/kton\.dev\/v\/lab\/answers<\/code>/g) ?? []).length, 1, "one All fields triple");
  assert.equal((html.match(/Answered by:/g) ?? []).length, 1, "one Answered by line");
  assert.match(html, /Answered by: <a[^>]*>Done by alice, bob<\/a>/);
});

// --- B11 follow-up: `ask kept` gives the rows their path, status and reason ---

async function keptWindow(files: Array<Record<string, unknown>>, record: "local" | "shared" | "none", blobs: Record<string, string> = {}, extraFields: Array<Record<string, string>> = []) {
  const { mkdtempSync, mkdirSync, writeFileSync } = await import("node:fs");
  const { tmpdir } = await import("node:os");
  const { join } = await import("node:path");
  const { createHash } = await import("node:crypto");
  const { FIND_QUERY, FIELDS_QUERY } = await import("../src/ui/claim.js");
  const root = mkdtempSync(join(tmpdir(), "signed-"));
  const hexOfText = (x: string) => createHash("sha256").update(x).digest("hex");
  for (const text of Object.values(blobs)) {
    const hx = hexOfText(text);
    mkdirSync(join(root, ".kton", "blobs", hx.slice(0, 2)), { recursive: true });
    writeFileSync(join(root, ".kton", "blobs", hx.slice(0, 2), hx), text);
  }
  const t = new FakeTransport();
  t.answers[FIND_QUERY] = [FIND_ROW("a")];
  t.answers[FIELDS_QUERY] = extraFields;
  t.kept = { claim: sha("a"), record, files: files as never };
  const h = new FakeHost();
  h.repoRoot = root;
  const wb = new Workbench(t, h, queries, identity, { ...DEFAULT_CONFIG, surfaceSource: { surfaces: async () => SURFACES }, lockRetry: { attempts: 3, delayMs: 1 } }, new Scheduler(manualClock));
  await wb.start();
  await wb.refresh();
  return { t, h, wb, root, hexOfText };
}

test("ask kept: each status mapping, compare only for a changed file the claim carries, and the reasons a copy is not here", async () => {
  const B = { a: "text a", b: "text b", c: "text c", d: "text d" };
  const { createHash } = await import("node:crypto");
  const hx = (x: string) => `sha256:${createHash("sha256").update(x).digest("hex")}`;
  const f = (path: string, hash: string, extra: Record<string, unknown> = {}) => ({ path, hash, size: 1, where: "shared", current: "same", here: true, signed: true, ...extra });
  const { h, wb } = await keptWindow([
    f("same-signed.txt", hx(B.a)),
    f("same-unsigned.txt", hx(B.b), { signed: false }),
    f("changed-signed.txt", hx(B.c), { current: "changed" }),
    f("changed-unsigned.txt", hx(B.d), { current: "changed", signed: false }),
    f("gone.txt", `sha256:${"1".repeat(64)}`, { current: "gone", here: false }),
    f("elsewhere.txt", `sha256:${"2".repeat(64)}`, { where: "local", here: false, current: "" }),
    f("big.bin", `sha256:${"3".repeat(64)}`, { where: "no", why: "larger than claims.keepMaxBytes", here: false, current: "" }),
    f("off.txt", `sha256:${"4".repeat(64)}`, { where: "no", why: "claims.keep is off", here: false, current: "" }),
    f("plain.txt", `sha256:${"5".repeat(64)}`, { here: false, current: "" }),
  ], "shared", B);
  await wb.openById("aaaaaaaa");
  const html = h.panels.at(-1)?.html ?? "";
  const row = (name: string) => new RegExp(`<div class="ref" data-testid="signed-file">(?:<a[^>]*>|<span data-testid="signed-name">)${name.replace(".", "\\.")}</(?:a|span)> · <span[^>]*>signed [0-9a-f]{8}</span>([^]*?)</div>`).exec(html)?.[1] ?? "<none>";
  assert.equal(row("same-signed.txt"), " · unchanged since");
  assert.equal(row("same-unsigned.txt"), "<none>", "a hash the claim does not carry is no signed file: not listed");
  assert.match(row("changed-signed.txt"), /^ · changed since · <a href="#" data-compare="1"[^>]*>Compare with working copy<\/a>$/);
  assert.equal(row("changed-unsigned.txt"), "<none>", "not listed, so no status and no compare");
  assert.match(row("gone.txt"), /^ · not in this workspace · <span class="muted">not on this machine; a pull may bring it<\/span>$/);
  assert.match(row("elsewhere.txt"), /<span class="muted">kept only in another checkout<\/span>/);
  assert.match(row("big.bin"), /not kept: larger than 64 MiB/);
  assert.match(row("off.txt"), /not kept: this repository keeps no copies/);
  assert.match(row("plain.txt"), /not on this machine; a pull may bring it/);
  assert.equal((html.match(/data-compare=/g) ?? []).length, 1);
  assert.equal((html.match(/data-signed=/g) ?? []).length, 2, "only copies that are here are links (the unsigned hashes are not listed)");
});

test("ask kept: the working file is gone but the row says so even for a file not here; the bytes opened are the blob", async () => {
  const { createHash } = await import("node:crypto");
  const { writeFileSync } = await import("node:fs");
  const { join } = await import("node:path");
  const text = "signed bytes";
  const hash = `sha256:${createHash("sha256").update(text).digest("hex")}`;
  const { h, wb, root } = await keptWindow([{ path: "w.txt", hash, size: 1, where: "shared", current: "changed", here: true, signed: true }], "local", { a: text });
  writeFileSync(join(root, "w.txt"), "working bytes");
  await wb.openById("aaaaaaaa");
  h.panels.at(-1)?.onMessage?.({ kind: "signed", index: 0 });
  h.panels.at(-1)?.onMessage?.({ kind: "compare", index: 0 });
  await new Promise((r) => setTimeout(r, 50));
  assert.equal(h.signedOpened[0]?.text, text);
  assert.equal(h.compared[0]?.text, text);
  assert.equal(h.compared[0]?.working, join(root, "w.txt"));
});

test("ask kept: record none falls back to this window's own notes; an unknown-query refusal falls back and is remembered", async () => {
  const none = await keptWindow([], "none", {}, [{ p: "https://kton.dev/v/lab/file", o: `sha256:${"7".repeat(64)}` }]);
  (none.wb as unknown as { noteKept(id: string, k: unknown): void }).noteKept(sha("a"), [{ path: "mine.txt", hash: `sha256:${"7".repeat(64)}`, where: "no", why: "larger than claims.keepMaxBytes" }]);
  await none.wb.openById("aaaaaaaa");
  assert.match(none.h.panels.at(-1)?.html ?? "", /mine\.txt<\/span> · <span[^>]*>signed 77777777<\/span> · <span class="muted">not kept: larger than 64 MiB/);
  // an older cockpit: the query is refused as unknown, the page is as it was, and the query is not asked again
  const old = await keptWindow([], "shared", {}, [{ p: "https://kton.dev/v/lab/file", o: `sha256:${"7".repeat(64)}` }]);
  old.t.kept = undefined;
  (old.wb as unknown as { noteKept(id: string, k: unknown): void }).noteKept(sha("a"), [{ path: "mine.txt", hash: `sha256:${"7".repeat(64)}`, where: "no", why: "claims.keep is off" }]);
  await old.wb.openById("aaaaaaaa");
  assert.match(old.h.panels.at(-1)?.html ?? "", /mine\.txt<\/span>/);
  assert.equal(old.h.errors.length, 0, "never an error on the page");
  await old.wb.openById("aaaaaaaa");
  assert.equal(old.t.asked.filter((a) => a.query === "kept").length, 1, "remembered: asked once");
});

test("ask kept: a path out of the repository is shown as text, never compared or hashed outside the root", async () => {
  const { createHash } = await import("node:crypto");
  const text = "t";
  const hash = `sha256:${createHash("sha256").update(text).digest("hex")}`;
  const { h, wb } = await keptWindow([
    { path: "../outside.txt", hash, where: "shared", current: "changed", here: true, signed: true },
    { path: "/etc/hostname", hash, where: "shared", current: "changed", here: true, signed: true },
  ], "shared", { a: text });
  await wb.openById("aaaaaaaa");
  const html = h.panels.at(-1)?.html ?? "";
  assert.match(html, /\.\.\/outside\.txt/);
  assert.doesNotMatch(html, /data-compare=/);
  h.panels.at(-1)?.onMessage?.({ kind: "compare", index: 0 });
  h.panels.at(-1)?.onMessage?.({ kind: "compare", index: 1 });
  await new Promise((r) => setTimeout(r, 50));
  assert.equal(h.compared.length, 0);
});

test("the Claim page: a co-signed withdrawal counts when the claim's own signer is among its signers, whichever row comes first", async () => {
  const { FIND_QUERY } = await import("../src/ui/claim.js");
  const t = new FakeTransport();
  t.queryList = [...t.queryList, { name: "withdrawals", parameters: [], package: "decisions" }];
  t.answers[FIND_QUERY] = [FIND_ROW("a")];
  const w = (s: string, by: string, byProposer: string) => ({ d: iri("b"), answers: iri("a"), s, by, byTier: "self", when: "2026-12-08T09:00:00Z", byProposer });
  t.answers["N withdrawals"] = [w("https://kton.dev/agent/9999888877776666", "other", "false"), w(agentIri(PKID), "lab-signer", "true")];
  const { h, wb } = await setup({}, t);
  await wb.openById("aaaaaaaa");
  assert.match(h.panels.at(-1)?.html ?? "", /Withdrawn by its proposer, lab-signer/);
});

test("ask kept: a hash the record marks unsigned is not listed from the record, but still shows through the claim's own file field, without the record's path", async () => {
  const { createHash } = await import("node:crypto");
  const text = "claim carries this";
  const hash = `sha256:${createHash("sha256").update(text).digest("hex")}`;
  const { h, wb } = await keptWindow([{ path: "record-path.txt", hash, where: "shared", current: "same", here: true, signed: false }], "shared", { a: text }, [{ p: "https://kton.dev/v/lab/attachment", o: hash }]);
  await wb.openById("aaaaaaaa");
  const html = h.panels.at(-1)?.html ?? "";
  assert.doesNotMatch(html, /record-path\.txt/);
  assert.match(html, /data-signed="0"[^>]*>Attachment file<\/a>/, "found by the claim's own field, named by the field");
  assert.doesNotMatch(html, /data-compare=/);
});

test("ask kept: a compare intent for a row without Compare opens nothing", async () => {
  const { createHash } = await import("node:crypto");
  const text = "t";
  const hash = `sha256:${createHash("sha256").update(text).digest("hex")}`;
  const { h, wb } = await keptWindow([{ path: "same.txt", hash, where: "shared", current: "same", here: true, signed: true }], "shared", { a: text });
  await wb.openById("aaaaaaaa");
  assert.doesNotMatch(h.panels.at(-1)?.html ?? "", /data-compare=/);
  h.panels.at(-1)?.onMessage?.({ kind: "compare", index: 0 });
  await new Promise((r) => setTimeout(r, 50));
  assert.equal(h.compared.length, 0);
});

test("ask kept: a hash that is both in the record and the claim's own field is one signed-file row", async () => {
  const { createHash } = await import("node:crypto");
  const text = "once";
  const hash = `sha256:${createHash("sha256").update(text).digest("hex")}`;
  const { h, wb } = await keptWindow([{ path: "once.txt", hash, where: "shared", current: "same", here: true, signed: true }], "shared", { a: text }, [{ p: "https://kton.dev/v/about", o: hash }]);
  await wb.openById("aaaaaaaa");
  assert.equal(((h.panels.at(-1)?.html ?? "").match(/data-testid="signed-file"/g) ?? []).length, 1);
  assert.match(h.panels.at(-1)?.html ?? "", /once\.txt<\/a>/);
});

test("the signed version opens beside the Claim page from 800 px of page width, else in the same group; a missing or invalid width is the same group", async () => {
  const { createHash } = await import("node:crypto");
  const { writeFileSync } = await import("node:fs");
  const { join } = await import("node:path");
  const text = "signed";
  const hash = `sha256:${createHash("sha256").update(text).digest("hex")}`;
  const { h, wb, root } = await keptWindow([{ path: "w.txt", hash, where: "shared", current: "changed", here: true, signed: true }], "shared", { a: text });
  writeFileSync(join(root, "w.txt"), "working");
  await wb.openById("aaaaaaaa");
  const send = async (kind: string, width?: unknown) => {
    h.panels.at(-1)?.onMessage?.({ kind, index: 0, ...(width !== undefined ? { width } : {}) });
    await new Promise((r) => setTimeout(r, 40));
  };
  for (const [width, beside] of [[799, false], [800, true], [1600, true], [0, false], [undefined, false], ["900", false], [Number.NaN, false], [Number.POSITIVE_INFINITY, false], [-5, false], [null, false]] as const) {
    await send("signed", width);
    await send("compare", width);
    assert.equal(h.signedOpened.at(-1)?.beside, beside, `open at ${String(width)}`);
    assert.equal(h.compared.at(-1)?.beside, beside, `compare at ${String(width)}`);
  }
  assert.equal(h.signedOpened.length, 10);
  assert.equal(h.compared.length, 10);
});

test("W8: the marker's open intent (claimPage) opens the approval's Claim page, read-only", async () => {
  const { FIND_QUERY } = await import("../src/ui/claim.js");
  const t = new FakeTransport();
  t.answers[FIND_QUERY] = [FIND_ROW("a")];
  const { h, wb } = await setup({}, t);
  const out = await (wb as unknown as { openTarget(t: Record<string, unknown>): string | Promise<string> }).openTarget({ uri: iri("a"), claimPage: true });
  assert.match(out, /^Opened the claim sha256:a{64}$/);
  assert.equal(h.panels.at(-1)?.key, `claim:${HEX("a")}`);
  assert.match(await (wb as unknown as { openTarget(t: Record<string, unknown>): string | Promise<string> }).openTarget({ uri: "https://example.org/x", claimPage: true }), /^Not a claim id/);
});

test("transport step 2: with no events (the command line) each poll reads the feed for what came from a federation source", async () => {
  const t = new FakeTransport();
  const { wb } = await setup({}, t);
  const feeds = () => t.asked.filter((a) => a.query === "feed").length;
  const before = feeds();
  assert.ok(before >= 1, "the poll read the feed");
  await wb.refresh();
  assert.ok(feeds() > before, "and again on the next tick");
});

test("transport step 3: the status item's click is the federation command, which opens the architecture view on its data tab", async () => {
  const { CMD } = await import("../src/ui/controller.js");
  assert.equal(CMD.openFederation, "ktonWorkbench.openFederation");
  const calls: Array<string | undefined> = [];
  const fake = { openArchitecture: async (tab?: string) => void calls.push(tab) } as never;
  const run = workbenchCommands(() => fake).find(([id]) => id === CMD.openFederation)?.[1] as () => unknown;
  await run();
  await (workbenchCommands(() => fake).find(([id]) => id === CMD.openArchitecture)?.[1] as () => unknown)();
  assert.deepEqual(calls, ["data", undefined]);
});

// ---- surfaces from the session module's control tree

const NODE_TREE = parseSessionTree({
  root: "local",
  nodes: [
    { node: "local", label: "local", kind: "group" },
    { node: "qa", label: "Quality", parent: "local", kind: "group", attrs: { areas: ["qa"] } },
    { node: "qa-1", label: "one", parent: "qa", kind: "session", session: "qa-1", held: { take: "t", by: "alice", state: "held", node: "qa-1" } },
    { node: "ops", label: "Operations", parent: "local", kind: "group", attrs: { areas: ["ops"] } },
    { node: "any", label: "Any", parent: "local", kind: "group" },
  ],
  problems: [],
});

test("surfaces from the tree: the switch lists the group nodes by label; a surface's areas filter messages and decisions; 'all' and a surface without areas filter nothing", async () => {
  const src = new TreeSurfaces(() => ({ sessionTree: async () => ({ ok: true as const, value: NODE_TREE }) }), () => undefined);
  const { h, wb } = await setup({ surfaceSource: src });
  assert.equal(h.status.get("surface"), "surface: all");
  await wb.switchSurface("Operations");
  assert.equal(h.status.get("surface"), "surface: Operations");
  assert.equal(wb.currentSurface, "ops");
  assert.equal(openIn(h.trees["inbox"]).length, 0, "the qa request is not on the ops surface");
  await wb.switchSurface("qa");
  assert.deepEqual((h.trees["inbox"] ?? []).map((n) => n.label), ["Check the notes"], "a node id names a surface too");
  await wb.switchSurface("Any");
  assert.deepEqual((h.trees["inbox"] ?? []).map((n) => n.label), ["Check the notes"], "no areas: nothing is filtered");
  await wb.switchSurface("all");
  assert.equal(h.status.get("surface"), "surface: all");
  assert.equal(wb.surfaceScope().sessions, undefined);
});

test("surfaces from the tree: the chosen surface's sessions and the holds go to the Sessions tree's scope", async () => {
  const src = new TreeSurfaces(() => ({ sessionTree: async () => ({ ok: true as const, value: NODE_TREE }) }), () => undefined);
  const { wb } = await setup({ surfaceSource: src });
  await wb.switchSurface("qa");
  assert.deepEqual([...(wb.surfaceScope().sessions ?? [])], ["qa-1"]);
  assert.equal(wb.surfaceScope().held.get("qa-1")?.by, "alice");
  assert.equal(wb.surfaceScope().isMe("alice"), false);
  assert.equal(wb.surfaceScope().isMe(identity.hintName), true, "the window's own name reads as you");
});

test("surfaces from the tree: without a tree (a cockpit without it, or only the root) there are no surfaces and the switch is hidden", async () => {
  const none = await setup({ surfaceSource: new TreeSurfaces(() => ({ sessionTree: async () => ({ ok: false as const, refusal: { code: "session.tree.unavailable", reason: "none" } }) }), () => undefined) });
  assert.equal(none.h.status.get("surface"), "");
  const rootOnly = parseSessionTree({ root: "local", nodes: [{ node: "local", label: "local", kind: "group" }], problems: [] });
  const only = await setup({ surfaceSource: new TreeSurfaces(() => ({ sessionTree: async () => ({ ok: true as const, value: rootOnly }) }), () => undefined) });
  assert.equal(only.h.status.get("surface"), "");
});

test("surfaces from the tree: two surfaces with one label are told apart by their node ids", async () => {
  const dup = parseSessionTree({ root: "r", nodes: [{ node: "a", label: "Team", parent: "r", kind: "group", attrs: { areas: ["qa"] } }, { node: "b", label: "Team", parent: "r", kind: "group", attrs: { areas: ["ops"] } }], problems: [] });
  const { h, wb } = await setup({ surfaceSource: new TreeSurfaces(() => ({ sessionTree: async () => ({ ok: true as const, value: dup }) }), () => undefined) });
  await wb.switchSurface("Team (b)");
  assert.equal(h.status.get("surface"), "surface: Team (b)");
  assert.equal(openIn(h.trees["inbox"]).length, 0);
});

test("surfaces from the tree: one failed read keeps the chosen surface; the next good read finds it still chosen", async () => {
  let fail = false;
  const src = new TreeSurfaces(() => ({ sessionTree: async () => { if (fail) throw new Error("timed out"); return { ok: true as const, value: NODE_TREE }; } }), () => undefined);
  const { h, wb } = await setup({ surfaceSource: src });
  await wb.switchSurface("ops");
  assert.equal(h.status.get("surface"), "surface: Operations");
  fail = true;
  await wb.refresh();
  assert.equal(h.status.get("surface"), "surface: Operations", "the switch stays");
  fail = false;
  await wb.refresh();
  assert.equal(wb.currentSurface, "ops");
});

// ---- B12: evidence picked from a run's artifacts (pickArtifact), never typed

const EV_TEMPLATE: TemplateInfo = { name: "proof", package: "runs", fields: { shot: { type: "string", required: true }, claim: { type: "ref" }, lookedAt: { type: "string" }, file: { type: "file" }, when: { type: "date" } } };
const EV_ROWS = [
  { name: "a.png", kind: "screenshot", test: "t-a", sha256: sha("a"), bytes: "2200000", status: "current", claim: `https://kton.dev/o/${"c".repeat(64)}` },
  { name: "trace-1.zip.REMOVED", kind: "run-file", test: "t-a", sha256: sha("e"), bytes: "40", status: "current", claim: `https://kton.dev/o/${"d".repeat(64)}` },
];
const evControl = { package: "runs", name: "proof", template: "proof", kind: "record" as const, decl: {} } as never;
const evPick = (field: string, o: Partial<ActPick> = {}): ActPick => ({ field, many: false, run: "run-1", test: "t-a", rows: async () => EV_ROWS, ...o });
const choose = (label: RegExp) => (p: EvidencePick) => [p.items.find((i) => i.kind === "item" && label.test(i.label)) as EvidenceItem];

async function evSetup() {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, EV_TEMPLATE];
  const { h, wb } = await setup({}, t);
  return { t, h, wb };
}

test("evidence pick: a string field is filled with the artifact's sha256, never an input box; the bytes are checked first; the pick shows the items", async () => {
  const { t, h, wb } = await evSetup();
  h.evidenceQueue.push(choose(/^a\.png/));
  const r = await wb.signAct(evControl, sha("1"), {}, "Prove", undefined, { picks: [evPick("shot")] });
  assert.equal(r, "signed");
  assert.equal(t.says.at(-1)?.fields?.["shot"], sha("a"));
  assert.equal(h.inputAsked, 0, "no input box");
  assert.deepEqual(h.verified, [{ run: "run-1", name: "a.png", sha256: sha("a") }]);
  assert.equal(h.evidenceSeen[0]?.title, "Evidence for shot · run run-1");
  assert.deepEqual(h.evidenceSeen[0]?.items.map((i) => i.label), ["a.png · aaaaaaaa", "Removed", "trace-1.zip.REMOVED · eeeeeeee"]);
});

test("evidence pick: a ref field is filled with the artifact claim's id as sha256:<hex>, not the file's hash", async () => {
  const { t, h, wb } = await evSetup();
  h.evidenceQueue.push(choose(/^a\.png/), choose(/^a\.png/));
  const r = await wb.signAct(evControl, sha("1"), {}, "Prove", undefined, { picks: [evPick("shot"), evPick("claim")] });
  assert.equal(r, "signed");
  assert.equal(t.says.at(-1)?.fields?.["claim"], `sha256:${"c".repeat(64)}`);
  assert.equal(t.says.at(-1)?.fields?.["shot"], sha("a"));
});

test("evidence pick: an optional field's (none) leaves it out; a required field cannot be left empty", async () => {
  const { t, h, wb } = await evSetup();
  h.evidenceQueue.push((p) => [p.items.find((i) => i.kind === "none") as EvidenceItem], choose(/^a\.png/));
  assert.equal(await wb.signAct(evControl, sha("1"), {}, "Prove", undefined, { picks: [evPick("claim"), evPick("shot")] }), "signed");
  assert.equal(t.says.at(-1)?.fields?.["claim"], undefined);
  assert.equal(h.evidenceSeen[0]?.items[0]?.kind, "none");
  assert.notEqual(h.evidenceSeen[1]?.items[0]?.kind, "none", "the required field has no (none)");
});

test("evidence pick: an act without a run refuses; nothing is asked or signed", async () => {
  const { t, h, wb } = await evSetup();
  const r = await wb.signAct(evControl, sha("1"), {}, "Prove", undefined, { picks: [evPick("shot", { run: undefined as never })] });
  assert.equal(r, "cancelled");
  assert.equal(h.errors.at(-1), "This act has no run to pick evidence from.");
  assert.deepEqual([h.evidenceSeen.length, h.inputAsked, t.says.length], [0, 0, 0]);
});

test("evidence pick: bytes that do not match their claim fill nothing and say so; the reason goes to the log", async () => {
  const { t, h, wb } = await evSetup();
  h.verifyAnswer = { why: "run-1/a.png does not hash to sha256:aaaa" };
  h.evidenceQueue.push(choose(/^a\.png/));
  const r = await wb.signAct(evControl, sha("1"), {}, "Prove", undefined, { picks: [evPick("shot")] });
  assert.equal(r, "cancelled");
  assert.equal(h.errors.at(-1), "a.png doesn't match its recorded hash; nothing was filled.");
  assert.ok(h.logs.some((l) => /does not hash to/.test(l)));
  assert.equal(t.says.length, 0);
});

test("evidence pick: a removed trace is refused with its sentence and fills nothing; the pick opens again", async () => {
  const { t, h, wb } = await evSetup();
  h.evidenceQueue.push(choose(/REMOVED/), choose(/^a\.png/));
  assert.equal(await wb.signAct(evControl, sha("1"), {}, "Prove", undefined, { picks: [evPick("shot")] }), "signed");
  assert.deepEqual(h.errors.filter((e) => e === REMOVED_NOTE), [REMOVED_NOTE]);
  assert.equal(h.evidenceSeen.length, 2);
  assert.equal(t.says.at(-1)?.fields?.["shot"], sha("a"));
  assert.equal(h.verified.length, 1, "the removed one was never checked");
});

test("evidence pick: no artifacts folder fills and says so in the plan; a file field and other types are refused, never an input box", async () => {
  const { t, h, wb } = await evSetup();
  h.verifyAnswer = "no-folder";
  h.evidenceQueue.push(choose(/^a\.png/));
  assert.equal(await wb.signAct(evControl, sha("1"), {}, "Prove", undefined, { picks: [evPick("shot")] }), "signed");
  assert.equal(t.says.at(-1)?.fields?.["shot"], sha("a"));
  h.evidenceQueue.push(choose(/^a\.png/));
  assert.equal(await wb.signAct(evControl, sha("1"), {}, "Prove", undefined, { picks: [evPick("file")] }), "cancelled");
  assert.equal(h.errors.at(-1), "Picking a file field isn't supported yet; type its repo path.");
  assert.equal(await wb.signAct(evControl, sha("1"), {}, "Prove", undefined, { picks: [evPick("when")] }), "cancelled");
  assert.equal(h.errors.at(-1), "Picking evidence fills a string or a ref field; when is date.");
  assert.equal(h.inputAsked, 0);
  assert.equal(h.evidenceSeen.length, 1, "the refusals came before any pick");
});

test("evidence pick: a host without the pick refuses rather than turning the field into an input box; a cancelled pick cancels the act", async () => {
  const { t, h, wb } = await evSetup();
  assert.equal(await wb.signAct(evControl, sha("1"), {}, "Prove", undefined, { picks: [evPick("shot")] }), "cancelled");
  assert.equal(h.evidenceSeen.length, 1);
  assert.equal(h.inputAsked, 0);
  assert.equal(t.says.length, 0);
});

test("evidence pick: the picked artifact joins lookedAt where the template has it; the dialog shows its label before the hash and says picked, not opened", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, { name: "decide-ev", package: "runs", fields: { outcome: { type: "enum", values: ["ok"], required: true }, shot: { type: "string", required: true }, lookedAt: { type: "string" } } }];
  const { h, wb } = await setup({}, t);
  h.confirmAnswer = true;
  h.evidenceQueue.push(choose(/^a\.png/));
  h.inputs.push(`run-artifact:run-1/a.png@${sha("a")}`); // lookedAt is confirmed in its input box, the picked reference as its default
  const c = { package: "runs", name: "decide-ev", template: "decide-ev", kind: "decision" as const, meaning: "ok" } as never;
  assert.equal(await wb.signAct(c, sha("1"), {}, "Prove", undefined, { picks: [evPick("shot")] }), "signed");
  const ref = `run-artifact:run-1/a.png@${sha("a")}`;
  assert.equal(t.says.at(-1)?.fields?.["lookedAt"], ref);
  const detail = h.dialogs.at(-1)?.detail ?? "";
  assert.match(detail, new RegExp(`shot = a\\.png · screenshot · run run-1  ${sha("a")}`));
  assert.match(detail, /Evidence you picked, not opened \(1\):\n  run-artifact:run-1\/a\.png@/);
});

test("evidence pick: the dialog's structured body shows the label in normal text before the hash chip, the picked list and its muted note; none of it is in the plan's digest", async () => {
  const { plan } = await import("../src/sign.js");
  const { signDialogBody } = await import("../src/ui/pages.js");
  const tpl: TemplateInfo = { name: "decide-ev", package: "runs", hash: sha("b"), revision: sha("c"), fields: { outcome: { type: "enum", values: ["ok"], required: true }, shot: { type: "string", required: true }, lookedAt: { type: "string" } } };
  const ctl = { package: "runs", name: "decide-ev", template: "decide-ev", kind: "decision" as const, meaning: "ok" };
  const ref = `run-artifact:run-1/a%3Cb.png@${sha("a")}`;
  const intent = { kind: "sign" as const, about: sha("1"), fields: { shot: sha("a"), lookedAt: ref } };
  const bare = plan(intent, ctl, [tpl], identity);
  const withLabel = plan({ ...intent, picked: { labels: { shot: "a<b>.png · screenshot · run run-1" }, refs: [ref], notes: ["not checked against the file: no artifacts folder in this window"] } }, ctl, [tpl], identity);
  assert.ok(bare.ok && withLabel.ok);
  if (!bare.ok || !withLabel.ok) return;
  assert.equal(withLabel.value.digest, bare.value.digest, "the label, the refs and the notes are display only");
  assert.deepEqual(withLabel.value.fields, bare.value.fields);
  const body = signDialogBody(withLabel.value, { verified: false, hint: "qa-decider", why: "test keys" } as never, "t");
  assert.match(body, /<span class="evlabel" data-testid="picked-label">a&lt;b&gt;\.png · screenshot · run run-1<\/span> <span class="mono">/);
  assert.match(body, /data-testid="picked-evidence"><h2>Evidence you picked, not opened/);
  assert.match(body, /<span class="pill warn">picked, not opened<\/span>/);
  assert.match(body, /<div class="muted" data-testid="picked-note">not checked against the file: no artifacts folder in this window<\/div>/);
  assert.match(body, /1 references: the evidence below/, "lookedAt made only of picked references reads as the list below");
  assert.ok(!/picked-evidence/.test(signDialogBody(bare.value, { verified: false, hint: "x", why: "y" } as never, "t")));
});

test("evidence pick: (a) a declared field left (none) never takes the frame's value", async () => {
  const { t, h, wb } = await evSetup();
  h.evidenceQueue.push((p) => [p.items.find((i) => i.kind === "none") as EvidenceItem], choose(/^a\.png/));
  assert.equal(await wb.signAct(evControl, sha("1"), { claim: `sha256:${"f".repeat(64)}` }, "Prove", undefined, { picks: [evPick("claim"), evPick("shot")] }), "signed");
  assert.equal(t.says.at(-1)?.fields?.["claim"], undefined, "the frame's value is not what was picked");
  assert.equal(t.says.at(-1)?.fields?.["shot"], sha("a"));
});

test("evidence pick: (b) a proposal is not an input box's default for a declared field left (none)", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, { name: "decide-ev2", package: "runs", hash: sha("b"), revision: sha("c"), fields: { outcome: { type: "enum", values: ["ok"], required: true }, shot: { type: "string", required: true }, claim: { type: "ref" } } }];
  const { h, wb } = await setup({}, t);
  h.confirmAnswer = true;
  h.evidenceQueue.push((p) => [p.items.find((i) => i.kind === "none") as EvidenceItem], choose(/^a\.png/));
  const c = { package: "runs", name: "decide-ev2", template: "decide-ev2", kind: "decision" as const, meaning: "ok" } as never;
  assert.equal(await wb.signAct(c, sha("1"), {}, "Prove", undefined, { picks: [evPick("claim"), evPick("shot")], proposed: { claim: `sha256:${"8".repeat(64)}` } }), "signed");
  assert.equal(h.inputAsked, 0, "no input box for a declared field");
  assert.equal(t.says.at(-1)?.fields?.["claim"], undefined);
  assert.equal(t.says.at(-1)?.fields?.["shot"], sha("a"));
});

test("evidence pick: (c) a per-key ask never reaches a declared field left (none)", async () => {
  const { t, h, wb } = await evSetup();
  h.evidenceQueue.push((p) => [p.items.find((i) => i.kind === "none") as EvidenceItem], choose(/^a\.png/));
  assert.equal(await wb.signAct(evControl, sha("1"), {}, "Prove", undefined, { picks: [evPick("claim"), evPick("shot")], asks: [{ field: "claim", key: "shot" }] }), "signed");
  assert.equal(h.inputAsked, 0, "no per-key input box for the declared field");
  assert.equal(t.says.at(-1)?.fields?.["claim"], undefined);
  assert.equal(t.says.at(-1)?.fields?.["shot"], sha("a"));
});


// ---- D15: the problems status item and its list

test("problems: the status item shows N workbench problems (singular for one), goes with the last visible one, and hidden ones are not counted", async () => {
  const { h, wb } = await setup();
  assert.equal(h.status.get("problems") ?? "", "");
  wb.problems.report({ key: "a", kind: "tree", where: "p/c", message: 'Side-bar tree "A" not shown: why' });
  assert.equal(h.status.get("problems"), "$(warning) 1 workbench problem");
  assert.equal(h.statusCommand.get("problems"), "ktonWorkbench.showProblems");
  wb.problems.report({ key: "b", kind: "package", where: "q", message: "Package q not loaded: why" });
  assert.equal(h.status.get("problems"), "$(warning) 2 workbench problems");
  wb.problems.hide("a");
  assert.equal(h.status.get("problems"), "$(warning) 1 workbench problem");
  wb.problems.clear("b");
  assert.equal(h.status.get("problems"), "", "the item goes when none is visible");
});

test("problems: the list shows each problem, Enter copies its details and says Details copied, Copy all copies every one, Hide until it changes hides, Open the log opens it", async () => {
  const { h, wb } = await setup();
  wb.problems.report({ key: "a", kind: "tree", where: "p/c", message: "A", lines: ["la"] }, 1000);
  wb.problems.report({ key: "b", kind: "view", where: "q", message: "B", lines: ["lb"] }, 2000);
  wb.showProblems();
  const list = h.problemLists[0];
  assert.deepEqual(list?.view().map((i) => [i.label, i.description]), [["B", "view · q"], ["A", "tree · p/c"]]);
  list?.copy("a");
  await new Promise((r) => setTimeout(r, 5));
  assert.match(h.copied[0] ?? "", /^A\nsource: tree\nwhere: p\/c[\s\S]*log:\n  la$/);
  assert.equal(h.infos.at(-1), "Details copied");
  list?.copyAll();
  await new Promise((r) => setTimeout(r, 5));
  assert.match(h.copied[1] ?? "", /^B\n[\s\S]*\n\nA\n/);
  list?.hide("b");
  assert.deepEqual(list?.view().map((i) => i.key), ["a"]);
  assert.equal(h.status.get("problems"), "$(warning) 1 workbench problem");
  list?.openLog();
  assert.equal(h.logOpened, 1);
});

// ---- D15 PR 2: the index, the templates, the binary, the support file

test("problems: an ask that times out is 'Index not answering' only after it repeats, and the next answered poll clears it; another failure is not the index", async () => {
  const t = new FakeTransport();
  const { h, wb } = await setup({}, t);
  t.askError = new TransportTimeout("ask timed out after 60 s", "");
  await wb.refresh();
  assert.equal(wb.problems.size, 0, "one timeout does not show");
  assert.equal(h.status.get("problems") ?? "", "");
  await wb.refresh();
  const [p] = wb.problems.visible();
  assert.deepEqual([p?.kind, p?.key], ["index", "index"]);
  assert.equal(p?.message, "Index not answering: ask timed out after 60 s");
  assert.equal(h.status.get("problems"), "$(warning) 1 workbench problem");
  t.askError = undefined;
  await wb.refresh();
  assert.equal(wb.problems.size, 0, "an answered ask clears it");
  t.askError = new TransportError("ask: the answer is not JSON", 0, "");
  await wb.refresh();
  await wb.refresh();
  assert.equal(wb.problems.size, 0, "a failure that is no timeout is not 'Index not answering'");
});

test("problems: a binary that cannot serve the checkout has its own message and key, shown at once, and an answered poll clears it", async () => {
  const t = new FakeTransport();
  const { wb } = await setup({}, t);
  t.askError = new Error('claims.allowedModules names the module "session", which this cockpit binary does not link');
  await wb.refresh();
  const [p] = wb.problems.visible();
  assert.deepEqual([p?.kind, p?.key], ["binary", "binary"]);
  assert.equal(p?.message, `This cockpit binary can't serve this checkout: claims.allowedModules names the module "session", which this cockpit binary does not link`);
  t.askError = new TransportTimeout("ask timed out", "");
  await wb.refresh();
  assert.deepEqual(wb.problems.visible().map((x) => x.key), ["binary"], "a poll that answered nothing keeps it; the first timeout is not shown");
  t.askError = undefined;
  await wb.refresh();
  assert.equal(wb.problems.size, 0, "an answered poll clears both");
});

test("problems: a template declared twice by one package, or none listed for an admitted package that declares some, is a problem of that package; the next right listing clears it", async () => {
  const t = new FakeTransport();
  const posts = (n: string): TemplateInfo => ({ name: "posts", package: "threads", revision: sha(n), fields: { text: { type: "string", required: true } } });
  t.templateList = [...TEMPLATES, ...DECISION_TEMPLATES, posts("1"), posts("2")];
  const { wb } = await setup({}, t);
  await wb.refresh();
  const [p] = wb.problems.visible();
  assert.deepEqual([p?.kind, p?.key, p?.where], ["templates", "templates:threads", "threads"]);
  assert.equal(p?.message, `Templates of threads not usable: posts is declared twice (threads@${"1".repeat(8)}, threads@${"2".repeat(8)})`);
  t.templateList = [...TEMPLATES, ...DECISION_TEMPLATES, posts("1")];
  await wb.refresh();
  assert.equal(wb.problems.size, 0, "one version listed: no problem");
  // an admitted package that declares templates and has none listed
  const area = (wb as unknown as { packages: { loaded: unknown } }).packages;
  const real = area.loaded;
  const check = () => (wb as unknown as { checkTemplates(): void }).checkTemplates();
  area.loaded = { packages: { vocab: { templates: { note: {} } }, plain: { templates: {} } } };
  check();
  assert.deepEqual(wb.problems.visible().map((x) => [x.key, x.message]), [["templates:vocab", "Templates of vocab not usable: none listed"]]);
  (wb as unknown as { templates: TemplateInfo[] }).templates = [...TEMPLATES, { name: "note", package: "vocab", revision: sha("3"), fields: {} }];
  check();
  assert.equal(wb.problems.size, 0, "listed: no problem");
  area.loaded = real;
});

test("problems: the support file carries the visible problems: problems: {count, items}, 0 from the start, and the item per problem", async () => {
  const { h, wb } = await setup();
  assert.deepEqual(h.supportProblems[0], { count: 0, items: [] });
  wb.problems.report({ key: "a", kind: "tree", where: "p/c", message: "A" });
  wb.problems.report({ key: "b", kind: "package", where: "q", message: "B", healing: true });
  assert.deepEqual(h.supportProblems.at(-1), { count: 1, items: [{ kind: "tree", where: "p/c", message: "A" }] }, "a healing problem that has not repeated is not counted");
  wb.problems.report({ key: "b", kind: "package", where: "q", message: "B", healing: true });
  assert.equal(h.supportProblems.at(-1)?.count, 2);
});

test("open@1 artifact: a refusal is an error toast with its full text; a success is none", async () => {
  const { h, wb } = await setup();
  const h64 = `sha256:${"b".repeat(64)}`;
  const open = (wb.packages as unknown as { path: { open: (t: Record<string, unknown>, cb: (r: string) => void) => Promise<string> } }).path.open;
  (h as unknown as Record<string, unknown>)["openArtifact"] = async () => "Opened p2/x.png (hash checked)";
  await open({ artifact: { run: "p2", name: "x.png", sha256: h64 } }, () => undefined);
  assert.equal(h.errors.length, 0);
  (h as unknown as Record<string, unknown>)["openArtifact"] = async () => "p2/x.png does not hash to sha256:aaaa: refused, nothing shown";
  await open({ artifact: { run: "p2", name: "x.png", sha256: h64 } }, () => undefined);
  assert.equal(h.errors.at(-1), "p2/x.png does not hash to sha256:aaaa: refused, nothing shown");
  await open({ artifact: { run: "p2", name: "x.png", sha256: "nope" } }, () => undefined);
  assert.match(h.errors.at(-1) ?? "", /^Not opened: sha256 is not sha256:<hex>/);
});

test("problems: a copy the clipboard refuses says 'Could not copy: <reason>', never 'Details copied'; a host with copyResult gets the outcome and the text", async () => {
  const { h, wb } = await setup();
  wb.problems.report({ key: "a", kind: "tree", where: "p/c", message: "A", lines: ["la"] }, 1000);
  wb.showProblems();
  const list = h.problemLists.at(-1);
  const infos = h.infos.length;
  (h as unknown as { copyText: (t: string) => Promise<void> }).copyText = async () => { throw new Error("Write permission denied."); };
  list?.copy("a");
  await new Promise((r) => setTimeout(r, 5));
  assert.equal(h.errors.at(-1), "Could not copy: Write permission denied.");
  assert.equal(h.infos.length, infos, "no 'Details copied'");
  list?.copyAll();
  await new Promise((r) => setTimeout(r, 5));
  assert.equal(h.errors.at(-1), "Could not copy: Write permission denied.", "Copy all too");
  const got: Array<[unknown, string]> = [];
  (h as unknown as Record<string, unknown>)["copyResult"] = (r: unknown, text: string) => got.push([r, text]);
  list?.copy("a");
  await new Promise((r) => setTimeout(r, 5));
  assert.deepEqual(got[0]?.[0], { ok: false, reason: "Write permission denied." });
  assert.match(got[0]?.[1] ?? "", /^A\nsource: tree/, "the text is handed over for Show details");
  (h as unknown as { copyText: (t: string) => Promise<void> }).copyText = async () => undefined;
  list?.copy("a");
  await new Promise((r) => setTimeout(r, 5));
  assert.deepEqual(got[1]?.[0], { ok: true });
  assert.equal(h.infos.length, infos, "with copyResult the host says it, not the controller");
});

// --- A: a package's check on the Claim page (the e2e goes with a fixture package "checks" once the pinned cockpit knows the slot) ---

const CHECK_ENTRY = { package: "checks", revision: "r1", file: "ui/check-things.json", slot: "claim-check", label: "Things", when: { kind: "claim" }, query: "check-things", inputs: { CLAIM: "subject.claim" } };
async function claimWithCheck(answers: Array<Record<string, string>>) {
  const { FIND_QUERY, FIELDS_QUERY } = await import("../src/ui/claim.js");
  const t = new FakeTransport();
  t.answers[FIND_QUERY] = [FIND_ROW("a")];
  t.answers[FIELDS_QUERY] = [{ p: "https://kton.dev/v/lab/unit", o: "u1" }];
  const real = t.ask.bind(t);
  // a named query's answer in the cockpit's results form (the fake's own rows form is for the view queries)
  t.ask = async (req) => req.name === "check-things"
    ? (t.asked.push(req), { ok: true as const, value: { query: "sparql", ref: "", raw: "", results: { head: { vars: ["problem"] }, results: { bindings: answers.map((r) => Object.fromEntries(Object.entries(r).map(([k, v]) => [k, { type: "literal", value: v }]))) } } } as unknown as AskResult })
    : real(req);
  const w = await setup({}, t);
  const area = w.wb.packages as unknown as { loaded: Record<string, unknown>; now: () => number };
  area.loaded = { ...(area.loaded ?? {}), packages: {}, entries: [CHECK_ENTRY], refusals: [] };
  return { ...w, t, area };
}
const settle = () => new Promise((r) => setTimeout(r, 10));
const lastClaim = (h: { panels: Array<{ key: string; html: string; onMessage?: (m: unknown) => void }> }) => h.panels.filter((p) => p.key === `claim:${HEX("a")}`).at(-1);

test("claim checks: the page is shown at once with 'checking…'; the answer redraws it under the field; the ask binds CLAIM as the claim's IRI, 20 s", async () => {
  const { h, wb, t } = await claimWithCheck([{ problem: "wrong-template", label: "Wrong kind", detail: "needs a run", field: "unit", claim: iri("a") }, { problem: "other", claim: iri("b") }]);
  const gate = new Promise<void>((r) => setTimeout(r, 0));
  assert.match(await wb.openById("aaaaaaaa"), /^Opened the claim/);
  assert.match(lastClaim(h)?.html ?? "", /check-running">Things: checking…/, "shown first, checking");
  await gate; await settle();
  const html = lastClaim(h)?.html ?? "";
  assert.match(html, /1 problem found by Things/);
  assert.match(html, /data-field="unit"[\s\S]*⚠ Wrong kind: needs a run/);
  assert.doesNotMatch(html, /check-running/);
  const ask = t.asked.find((a) => a.name === "check-things");
  assert.deepEqual([ask?.bindTerms, ask?.timeoutSeconds], [{ CLAIM: { type: "iri", value: `https://kton.dev/o/${HEX("a")}` } }, 20]);
  assert.equal(h.reveals.at(-1), false, "the redraw does not take focus");
});

test("claim checks: a refused or timed-out check is 'check not run: <why>', never a problem; no entry, no section", async () => {
  const { h, wb, t } = await claimWithCheck([]);
  const real = t.ask.bind(t);
  t.ask = async (req) => { if (req.name === "check-things") throw new TransportTimeout("ask timed out after 20 s", ""); return real(req); };
  await wb.openById("aaaaaaaa"); await settle();
  const html = lastClaim(h)?.html ?? "";
  assert.match(html, /check-not-run" title="ask timed out after 20 s">Things: check not run: ask timed out after 20 s/);
  assert.doesNotMatch(html.replace(/<script[\s\S]*?<\/script>|<style[\s\S]*?<\/style>/g, ""), /check-problem|check-answer/);
  const plain = await claimWithCheck([]);
  (plain.area.loaded as { entries: unknown[] }).entries = [];
  await plain.wb.openById("aaaaaaaa"); await settle();
  assert.doesNotMatch(lastClaim(plain.h)?.html ?? "", /data-testid="checks"/);
  assert.equal(plain.t.asked.filter((a) => a.name === "check-things").length, 0);
});

test("claim checks: reopening within 60 s uses the kept answer; after 60 s it asks again; Check again asks at once, ignoring the cache", async () => {
  const { h, wb, t, area } = await claimWithCheck([{ problem: "p", label: "L1" }]);
  let clock = 1_000_000;
  area.now = () => clock;
  const asks = () => t.asked.filter((a) => a.name === "check-things").length;
  await wb.openById("aaaaaaaa"); await settle();
  assert.equal(asks(), 1);
  clock += 59_000;
  await wb.openById("aaaaaaaa");
  assert.match(h.panels.filter((p) => p.key === `claim:${HEX("a")}`).at(-1)?.html ?? "", /⚠ L1/, "drawn from the kept answer at once");
  await settle();
  assert.equal(asks(), 1, "no new ask");
  clock += 2_000;
  await wb.openById("aaaaaaaa"); await settle();
  assert.equal(asks(), 2, "older than 60 s: asked again");
  lastClaim(h)?.onMessage?.({ kind: "check-again" });
  assert.match(lastClaim(h)?.html ?? "", /check-running/, "running again at once");
  await settle();
  assert.equal(asks(), 3, "Check again ignores the cache");
  assert.match(lastClaim(h)?.html ?? "", /⚠ L1/);
});

test("claim checks: a panel closed meanwhile drops the answer (it is not opened again)", async () => {
  const { h, wb, t } = await claimWithCheck([{ problem: "p" }]);
  let release: () => void = () => undefined;
  const hold = new Promise<void>((r) => { release = r; });
  const real = t.ask.bind(t);
  t.ask = async (req) => { if (req.name === "check-things") await hold; return real(req); };
  await wb.openById("aaaaaaaa");
  const n = h.panels.length;
  h.closePanel(`claim:${HEX("a")}`);
  release(); await settle();
  assert.equal(h.panels.length, n, "nothing drawn after the close");
});

test("claim checks: an older run that answers late (after Check again) is dropped, whatever it says", async () => {
  const { h, wb, t } = await claimWithCheck([{ problem: "p", label: "L1" }]);
  let release: () => void = () => undefined;
  const hold = new Promise<void>((r) => { release = r; });
  const real = t.ask.bind(t);
  let first = true;
  t.ask = async (req) => {
    if (req.name === "check-things" && first) { first = false; await hold; throw new TransportTimeout("ask timed out after 20 s", ""); }
    return real(req);
  };
  await wb.openById("aaaaaaaa");
  lastClaim(h)?.onMessage?.({ kind: "check-again" });
  await settle();
  assert.match(lastClaim(h)?.html ?? "", /⚠ L1/);
  release(); await settle();
  assert.match(lastClaim(h)?.html ?? "", /⚠ L1/, "the late timeout did not overwrite the answer");
  assert.doesNotMatch(lastClaim(h)?.html ?? "", /check-not-run/);
});

test("claim checks: only CLAIM is the claim's IRI; any other input is bound as for every entry (ME = the identity name, a literal)", async () => {
  const { wb, t, area } = await claimWithCheck([]);
  (area.loaded as { entries: unknown[] }).entries = [{ ...CHECK_ENTRY, inputs: { CLAIM: "subject.claim", ME: "identity.name" } }];
  await wb.openById("aaaaaaaa"); await settle();
  const terms = t.asked.find((a) => a.name === "check-things")?.bindTerms as Record<string, { type: string; value: string }> | undefined;
  assert.deepEqual(terms?.["CLAIM"], { type: "iri", value: `https://kton.dev/o/${HEX("a")}` });
  assert.deepEqual(terms?.["ME"], { type: "literal", value: (wb.packages as unknown as { path: { identityName(): string } }).path.identityName() });
});

test("batch retry: the same statements signed again after an unknown outcome ask the cockpit to skip repeats; the first try and another batch do not; the text says how many were already signed", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, RANK_TPL];
  const seen: Array<{ unlessSaid?: boolean } | undefined> = [];
  let mode: "timeout" | "repeats" | "plain" | "oldcockpit" = "timeout";
  (t as unknown as { sayBatch: Transport["sayBatch"] }).sayBatch = async (reqs, opts) => {
    seen.push(opts);
    if (mode === "timeout") throw new TransportTimeout("say/batch timed out after 20 s", "");
    const skipped = mode === "repeats";
    return { ok: true, value: { claims: reqs.map((_, i) => ({ claimId: sha(String(i + 1)), confirmation: "x", ...(skipped && i < 2 ? { skipped: true } : {}) })), ...(opts?.unlessSaid && mode !== "oldcockpit" ? { unlessSaid: true as const } : {}) } };
  };
  const { h, wb } = await setup({}, t);
  h.confirmAnswer = true;
  const items = [rankItem(1, "a"), rankItem(2, "b"), rankItem(3, "c")];
  const first = await wb.signBatchAct(rankControl, items, "Rank 3");
  assert.equal(first.result, "failed");
  assert.match(h.errors.at(-1) ?? "", /^Unknown whether signed: the 3 claims were said in one write/);
  mode = "repeats";
  const retry = await wb.signBatchAct(rankControl, items, "Rank 3");
  assert.equal(retry.result, "signed");
  assert.deepEqual(seen, [undefined, { unlessSaid: true }], "the first try asks for nothing; the retry of the same statements asks to skip repeats");
  assert.match(h.outcomes.at(-1)?.text ?? "", /^Signed 3 claims; 2 of them were already signed and were not signed again/);
  assert.equal(h.outcomes.at(-1)?.close, undefined, "kton-review: repeats are said, so the dialog stays open");
  mode = "plain";
  await wb.signBatchAct(rankControl, items, "Rank 3");
  assert.equal(h.outcomes.at(-1)?.close, true, "kton-review: a plain batch closes");
  assert.equal(seen.at(-1), undefined, "the unknown outcome was settled: a later batch is an ordinary one");
  // another batch after an unknown one is no retry
  mode = "timeout";
  await wb.signBatchAct(rankControl, [rankItem(1, "a"), rankItem(2, "b")], "Rank 2");
  mode = "plain";
  await wb.signBatchAct(rankControl, items, "Rank 3");
  assert.equal(seen.at(-1), undefined, "other statements: not asked to skip");
  // a cockpit that did not take the field: said so
  mode = "timeout";
  await wb.signBatchAct(rankControl, items, "Rank 3");
  mode = "oldcockpit";
  await wb.signBatchAct(rankControl, items, "Rank 3");
  assert.match(h.outcomes.at(-1)?.text ?? "", /this cockpit cannot skip claims it already signed: check the registry for duplicates/);
});

test("a sign that is refused logs its reason as well as the toast (the composition's own line only says to see the sign dialog)", async () => {
  const { t, h, wb } = await setup();
  t.sayOutcomes = [{ ok: false, refusal: { code: "argument", reason: "say takes a sha256 id or an http(s) IRI as its subject, never a path" } }];
  h.confirmAnswer = true;
  assert.equal(await wb.onDecisionIntent({ msg: P1 }, decisionIntent("b")), "failed");
  const toast = h.errors.at(-1) ?? "";
  assert.match(toast, /^Not signed: the cockpit refused: say takes a sha256 id/);
  assert.ok(h.logs.includes(`sign refused: ${toast}`), "the same text is in the log");
});

test("a failed poll logs whether its error was shown: the first time shown, the same error again not shown again, a different one shown", async () => {
  const t = new FakeTransport();
  const { h, wb } = await setup({}, t);
  const failed = () => h.logs.filter((l) => l.startsWith("poll failed: "));
  const before = failed().length;
  t.askError = new Error("cannot run /missing/cockpit");
  await wb.refresh();
  await wb.refresh();
  t.askError = new Error("the answer is not JSON");
  await wb.refresh();
  assert.deepEqual(failed().slice(before), [
    "poll failed: cannot run /missing/cockpit (error shown)",
    "poll failed: cannot run /missing/cockpit (same error, not shown again)",
    "poll failed: the answer is not JSON (error shown)",
  ]);
  assert.equal(h.errors.filter((e) => /The workbench cannot read the cockpit/.test(e)).length, 2, "the toasts follow the log");
});

test("held acts: two acts of one use overlap (a second dialog from the reloaded frame): the older one ending last is not held over the newer", async () => {
  const { h, wb } = await setup({}, withTestPackage());
  const c = await openTestShell(h, wb);
  const actsOf = () => (c.posted.filter((m) => (m as { type: string }).type === "kton:set").at(-1) as { state: { acts: Record<string, { status: string; result?: { message?: string } }> } }).state.acts;
  const releases: Array<(v: boolean) => void> = [];
  h.signDialog = (id: string, title: string, detail: string) => { h.dialogs.push({ id, title, detail }); return new Promise<boolean>((r) => releases.push(r)); };
  const sign = (id: string) => c.onMessage({ type: "kton:intent", intent: { id, kind: "sign", from: "acts#probe", about: sha("1"), control: { package: "kton-web-test", name: "test-decision" } } });
  sign("s#old"); await new Promise((r) => setImmediate(r));
  sign("s#new"); await new Promise((r) => setImmediate(r));
  assert.equal(releases.length, 2, "two dialogs are open");
  releases[1]?.(true); for (let n = 0; n < 8; n++) await new Promise((r) => setImmediate(r));
  releases[0]?.(false); for (let n = 0; n < 8; n++) await new Promise((r) => setImmediate(r));
  c.onMessage({ type: "kton:ready" });
  assert.deepEqual(Object.keys(actsOf()), ["s#new"], "only the newest act's outcome is held");
  assert.match(actsOf()["s#new"]?.result?.message ?? "", /^Signed: /, "the view never says 'Not signed' for a claim that was signed");
});

test("the names \"$me\" stands for: the person's short name (kton.identity.personName) first, then the identity and key names; unset, as before", async () => {
  const names = (wb: Workbench) => (wb.packages as unknown as { path: { identityNames(): string[] } }).path.identityNames();
  const { wb } = await setup({ personName: "river" });
  assert.equal(names(wb)[0], "river", "the short name is first: the note and the first match use it");
  assert.ok(names(wb).includes(`${identity.hintName}-claims`) && names(wb).includes(identity.person.keyName), "the names collected today follow");
  const plain = await setup({});
  assert.notEqual(names(plain.wb)[0], "river");
  assert.equal(names(plain.wb)[0], identity.hintName || names(plain.wb)[0], "unset: the identity's name first, as before");
  assert.ok(!names(plain.wb).includes(""), "no blank name");
});

// ---- D25: references in prose

const later = () => new Promise((r) => setTimeout(r, 15));
const composeMsg = (h: FakeHost) => h.panels.filter((p) => p.key === "compose:requests").at(-1)?.onMessage as (m: unknown) => void;

test("references: Insert reference… on a prose field asks for the pick (title, placeholder, groups), and the full id plus a space goes back at the cursor; other fields have none", async () => {
  const { h, wb } = await setup();
  await wb.composeCommand("requests");
  h.refChoice = hexOfProposal();
  composeMsg(h)({ kind: "insert", field: "text", about: sha("5"), from: 3, to: 5, text: "abcdefg" });
  await later();
  const pick = h.refPicks.at(-1);
  assert.deepEqual([pick?.title, pick?.placeholder], ["Insert a reference", "Type a title or hex"]);
  assert.deepEqual(pick?.items.filter((i) => i.kind === "separator").map((i) => i.label), ["Claims here"], "only the groups that have something");
  const item = pick?.items.find((i) => i.label === "Which build?");
  assert.match(item?.description ?? "", /^proposal/);
  assert.match(item?.detail ?? "", /^sha256 [0-9a-f]{8}$/);
  const post = h.panelPosts.at(-1);
  assert.deepEqual([post?.key, post?.msg["type"], post?.msg["insert"], post?.msg["from"], post?.msg["to"]], ["compose:requests", "insert", `sha256:${hexOfProposal()} `, 3, 5]);
  const before = h.refPicks.length;
  composeMsg(h)({ kind: "insert", field: "title", from: 0, to: 0, text: "" });
  composeMsg(h)({ kind: "insert", field: "about", from: 0, to: 0, text: "" });
  await later();
  assert.equal(h.refPicks.length, before, "title and about are no prose");
  h.refChoice = undefined;
  const posts = h.panelPosts.length;
  composeMsg(h)({ kind: "insert", field: "text", from: 0, to: 0, text: "" });
  await later();
  assert.equal(h.panelPosts.length, posts, "a closed pick inserts nothing");
});

const hexOfProposal = () => P1.replace(/^https:\/\/kton\.dev\/o\//, "").replace(/^sha256:/, "");

test("references: the live check resolves a known, an unknown and a short id against the window, with no ask", async () => {
  const { t, h, wb } = await setup();
  await wb.composeCommand("requests");
  const asked = t.asked.length;
  composeMsg(h)({ kind: "refs", field: "text", about: sha("5"), text: `see ${hexOfProposal()} and ${"e".repeat(64)} and abc1234` });
  await later();
  const post = h.panelPosts.at(-1);
  assert.equal(post?.msg["type"], "refs");
  const html = String(post?.msg["html"]);
  assert.match(html, /data-ref="known"[^>]*>.*Which build\?/);
  assert.match(html, /data-ref="unknown"/);
  assert.match(html, /abc1234 · too short to be an id/);
  assert.equal(t.asked.length, asked, "nothing was asked while typing");
});

test("references: the sign dialog lists the ids of the prose fields under the text; no ids, no section; it never blocks", async () => {
  const { t, h, wb } = await setup();
  const tpl = TEMPLATES.find((x) => x.name === "requests") as TemplateInfo;
  h.confirmAnswer = true;
  const values = { about: sha("5"), area: "qa", title: `a ${"f".repeat(64)} in a title`, text: `cites ${hexOfProposal()} and ${"e".repeat(64)}` };
  assert.equal(await wb.onCompose(tpl, { kind: "compose", values }), "signed");
  const d = h.dialogs.at(-1)?.detail ?? "";
  assert.match(d, /References in this text:\n {2}\[[0-9a-f]{8}\] Which build\? · proposal\n {2}\[eeeeeeee\] not a claim or artifact this window knows\nSigns with:/);
  assert.equal((d.match(/\[ffffffff\]/g) ?? []).length, 0, "the title is no prose field");
  assert.equal(t.says.length, 1, "signed all the same");
  assert.deepEqual(t.says[0]?.fields, { area: "qa", title: values.title, text: values.text }, "the text is signed as written");
  assert.equal(await wb.onCompose(tpl, { kind: "compose", values: { ...values, text: "no ids here" } }), "signed");
  assert.doesNotMatch(h.dialogs.at(-1)?.detail ?? "", /References in this text/);
});

test("references: 'Claims here' is the thread query of the admitted package that brings one (THREAD bound as an IRI, replaced claims left out); else the claims the window shows, also when the query fails", async () => {
  const { h, wb } = await setup();
  const area = wb.packages as unknown as { queryProviders: (n: string) => string[] | undefined; askQuery: (p: string, n: string, terms: Record<string, unknown>, s: number) => Promise<Array<Record<string, string>>> };
  const calls: Array<{ pkg: string; name: string; terms: Record<string, unknown> }> = [];
  area.queryProviders = (n) => (n === "thread" ? ["threads"] : []);
  area.askQuery = async (pkg, name, terms) => {
    calls.push({ pkg, name, terms });
    return [
      { c: `https://kton.dev/o/${"1".repeat(64)}`, kind: "https://example.org/v/opens", title: "Thread root", when: "2026-12-09T08:00:00Z", replaces: "" },
      { c: `https://kton.dev/o/${"2".repeat(64)}`, kind: "https://example.org/v/posts", title: "", text: "first draft", when: "2026-12-09T09:00:00Z", replaces: "" },
      { c: `https://kton.dev/o/${"3".repeat(64)}`, kind: "https://example.org/v/posts", title: "", text: "second draft", when: "2026-12-09T10:00:00Z", replaces: `https://kton.dev/o/${"2".repeat(64)}` },
    ];
  };
  await wb.composeCommand("requests");
  h.refChoice = "3".repeat(64);
  composeMsg(h)({ kind: "insert", field: "text", about: sha("7"), from: 0, to: 0, text: "" });
  await later();
  assert.deepEqual(calls[0]?.terms, { THREAD: { type: "iri", value: `https://kton.dev/o/${"7".repeat(64)}` } });
  const labels = h.refPicks.at(-1)?.items.filter((i) => i.kind === "item").map((i) => i.label);
  assert.deepEqual(labels, ["second draft", "Thread root"], "newest first; the replaced draft is left out; no title: the text");
  assert.equal(h.refPicks.at(-1)?.items.find((i) => i.label === "Thread root")?.description?.startsWith("opens"), true, "the predicate's last segment is the kind for now");
  // the live check afterwards uses what was kept: no second ask
  composeMsg(h)({ kind: "refs", field: "text", about: sha("7"), text: "3".repeat(64) });
  await later();
  assert.equal(calls.length, 1);
  assert.match(String(h.panelPosts.at(-1)?.msg["html"]), /second draft/);
  // the query fails: the claims the window shows, and a log line
  const w2 = await setup();
  const a2 = w2.wb.packages as unknown as typeof area;
  a2.queryProviders = (n) => (n === "thread" ? ["threads"] : []);
  a2.askQuery = async () => { throw new Error("the cockpit refused thread"); };
  await w2.wb.composeCommand("requests");
  w2.h.refChoice = undefined;
  (w2.h.panels.filter((p) => p.key === "compose:requests").at(-1)?.onMessage as (m: unknown) => void)({ kind: "insert", field: "text", about: sha("7"), from: 0, to: 0, text: "" });
  await later();
  assert.ok(w2.h.refPicks.at(-1)?.items.some((i) => i.label === "Which build?"), "the window's own claims");
  assert.ok(w2.h.logs.some((l) => /references: the thread query could not be read/.test(l)));
  // no threads package: no ask at all
  const w3 = await setup();
  let asked = 0;
  (w3.wb.packages as unknown as typeof area).askQuery = async () => { asked++; return []; };
  await w3.wb.composeCommand("requests");
  (w3.h.panels.filter((p) => p.key === "compose:requests").at(-1)?.onMessage as (m: unknown) => void)({ kind: "insert", field: "text", about: sha("7"), from: 0, to: 0, text: "" });
  await later();
  assert.equal(asked, 0);
});

test("references: an opened run artifact is known to the window: 'Opened in this view' in the pick and a known id in the check", async () => {
  const { h, wb } = await setup();
  (h as unknown as Record<string, unknown>)["openArtifact"] = async () => "Opened run-1/trace.zip (hash checked)";
  const open = (wb.packages as unknown as { path: { open: (t: Record<string, unknown>, cb: (r: string) => void) => Promise<string> } }).path.open;
  await open({ artifact: { run: "run-1", name: "shots/trace.zip", sha256: `sha256:${"b".repeat(64)}` } }, () => undefined);
  await wb.composeCommand("requests");
  h.refChoice = "b".repeat(64);
  composeMsg(h)({ kind: "insert", field: "text", from: 0, to: 0, text: "" });
  await later();
  const items = h.refPicks.at(-1)?.items ?? [];
  assert.equal(items[0]?.label, "Opened in this view");
  assert.deepEqual([items[1]?.label, items[1]?.description?.startsWith("trace · run run-1")], ["trace.zip", true]);
  composeMsg(h)({ kind: "refs", field: "text", text: `sha256:${"b".repeat(64)}` });
  await later();
  assert.match(String(h.panelPosts.at(-1)?.msg["html"]), /trace\.zip<\/span> <span class="muted">· trace · run run-1/);
});

// ---- D25: the pick for ref fields

const POSTS: TemplateInfo = { name: "posts", fields: { text: { type: "string", required: true }, cites: { type: "ref" } } };
const postsMsg = (h: FakeHost) => h.panels.filter((p) => p.key === "compose:posts").at(-1)?.onMessage as (m: unknown) => void;

test("references: a ref field gets Pick… (not about, not a prose field); the pick is titled for the field, fills the full id replacing the value, and names the item before the field", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, POSTS];
  const { h, wb } = await setup({}, t);
  await wb.composeCommand("posts");
  const html = h.panels.filter((p) => p.key === "compose:posts").at(-1)?.html ?? "";
  assert.deepEqual([...html.matchAll(/data-pick="([^"]+)"/g)].map((m) => m[1]), ["cites"], "only the ref field");
  assert.match(html, /data-picked-for="cites"/);
  assert.doesNotMatch(html, /data-pick="about"|data-pick="text"/);
  h.refChoice = hexOfProposal();
  postsMsg(h)({ kind: "pick", field: "cites", about: sha("5") });
  await later();
  const pick = h.refPicks.at(-1);
  assert.deepEqual([pick?.title, pick?.placeholder], ["Pick the claim or file for cites", "Type a title or hex"]);
  assert.ok(pick?.items.some((i) => i.label === "Which build?"), "the same items as Insert reference…");
  const fill = h.panelPosts.at(-1);
  assert.deepEqual([fill?.key, fill?.msg["type"], fill?.msg["field"], fill?.msg["value"], fill?.msg["label"]], ["compose:posts", "fill", "cites", `sha256:${hexOfProposal()}`, "Which build?"]);
  // about and prose fields have no Pick…: a message for them is ignored (no pick, no fill)
  const picks = h.refPicks.length;
  const posts = h.panelPosts.length;
  postsMsg(h)({ kind: "pick", field: "about" });
  postsMsg(h)({ kind: "pick", field: "text" });
  await later();
  assert.deepEqual([h.refPicks.length, h.panelPosts.length], [picks, posts]);
  h.refChoice = undefined;
  postsMsg(h)({ kind: "pick", field: "cites", about: sha("5") });
  await later();
  assert.equal(h.panelPosts.length, posts, "a closed pick fills nothing");
});

test("references: the check covers a ref field: one line under it, known or unknown, typed or picked", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, POSTS];
  const { h, wb } = await setup({}, t);
  await wb.composeCommand("posts");
  postsMsg(h)({ kind: "refs", field: "cites", text: `sha256:${hexOfProposal()}` });
  await later();
  assert.match(String(h.panelPosts.at(-1)?.msg["html"]), /data-ref="known"[^>]*>.*Which build\?/);
  postsMsg(h)({ kind: "refs", field: "cites", text: "e".repeat(64) });
  await later();
  assert.match(String(h.panelPosts.at(-1)?.msg["html"]), /data-ref="unknown"/);
  const n = h.panelPosts.length;
  postsMsg(h)({ kind: "refs", field: "about", text: "e".repeat(64) });
  await later();
  assert.equal(h.panelPosts.length, n, "about is not checked here");
});

test("references: what the person opened survives a rebuild of the workbench (the store is the extension's, handed to each instance)", async () => {
  const { OpenedRefs } = await import("../src/ui/refs.js");
  const store = new OpenedRefs();
  const first = await setup({ openedRefs: store });
  (first.h as unknown as Record<string, unknown>)["openArtifact"] = async () => "Opened run-1/trace.zip (hash checked)";
  const open = (first.wb.packages as unknown as { path: { open: (t: Record<string, unknown>, cb: (r: string) => void) => Promise<string> } }).path.open;
  await open({ artifact: { run: "run-1", name: "shots/trace.zip", sha256: `sha256:${"b".repeat(64)}` } }, () => undefined);
  first.wb.stop();
  // a settings change rebuilds the workbench: a new instance with the same store
  const second = await setup({ openedRefs: store });
  await second.wb.composeCommand("requests");
  second.h.refChoice = "b".repeat(64);
  (second.h.panels.filter((p) => p.key === "compose:requests").at(-1)?.onMessage as (m: unknown) => void)({ kind: "insert", field: "text", from: 0, to: 0, text: "" });
  await later();
  const items = second.h.refPicks.at(-1)?.items ?? [];
  assert.deepEqual([items[0]?.label, items[1]?.label], ["Opened in this view", "trace.zip"]);
  // without the store an instance knows only what it opened itself
  const lone = await setup({});
  await lone.wb.composeCommand("requests");
  (lone.h.panels.filter((p) => p.key === "compose:requests").at(-1)?.onMessage as (m: unknown) => void)({ kind: "insert", field: "text", from: 0, to: 0, text: "" });
  await later();
  assert.ok(!(lone.h.refPicks.at(-1)?.items ?? []).some((i) => i.label === "Opened in this view"));
});

// ---- D25 Q2: a commit field is picked (pickCommit), never typed

const CP_TEMPLATE: TemplateInfo = { name: "cp-reviews", package: "cp", fields: { verdict: { type: "string" }, ref: { type: "string", required: true }, text: { type: "string" } } };
const CP_CONTROL = { package: "cp", name: "reviews", template: "cp-reviews", kind: "decision" as const, meaning: "reviewed" } as never;
const CP1 = "a".repeat(40);
const CP2 = "b".repeat(40);
const CP3 = "c".repeat(40);
const cpFact = (sha: string, subject: string, date = "2026-12-01T10:00:00Z") => ({ sha, subject, author: "dev", date });
const cpPick = (o: Partial<NonNullable<ActPick["commit"]>> = {}): ActPick => ({
  field: "ref", many: false, rows: async () => [],
  commit: { repo: "app", commit: CP1, recent: false, free: false, waiting: async () => [{ repo: "app", commit: CP2, title: "wait one", author: "dev", since: "2026-12-02T10:00:00Z", review: "not reviewed" }], repos: () => [{ repo: "app", head: "main" }], ...o },
});
async function cpSetup() {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, CP_TEMPLATE];
  const { h, wb } = await setup({}, t);
  h.commitFacts.set(`app@${CP1}`, cpFact(CP1, "parse lane config"));
  h.confirmAnswer = true;
  return { t, h, wb };
}

test("commit pick: the field is filled with <repo>@<40 hex>, never an input box; a single commit on the row is preselected; the title comes from the field; the dialog says Commit referenced", async () => {
  const { t, h, wb } = await cpSetup();
  h.refChoice = `app@${CP2}`;
  const r = await wb.signAct(CP_CONTROL, sha("1"), {}, "Review", undefined, { picks: [cpPick()] });
  assert.equal(r, "signed");
  assert.equal(t.says.at(-1)?.fields?.["ref"], `app@${CP2}`);
  assert.equal(h.inputAsked, 0, "no input box");
  assert.equal(h.refPicks[0]?.title, "Pick a commit for ref", "a template with no table entry: the generic title");
  assert.equal(h.refPicks[0]?.placeholder, "Type a subject, author or hex");
  assert.deepEqual(h.refPicks[0]?.items.filter((i) => i.kind === "separator").map((i) => i.label), ["On this row", "Waiting for review"]);
  assert.equal(h.refActive[0], `app@${CP1}`, "the one commit of the row is preselected");
  const d = h.dialogs.at(-1)?.detail ?? "";
  assert.match(d, /Commit referenced:\n {2}app@bbbbbbb can't be read on this host/, "the commit is not on this host's mirror (no fact): the warning line, signing stays possible");
});

test("commit pick: a readable commit is a line with its subject; a cancel stops the act; a template of the table titles the pick", async () => {
  const { t, h, wb } = await cpSetup();
  h.commitFacts.set(`app@${CP2}`, cpFact(CP2, "wait one"));
  h.refChoice = `app@${CP2}`;
  assert.equal(await wb.signAct(CP_CONTROL, sha("1"), {}, "Review", undefined, { picks: [cpPick()] }), "signed");
  assert.match(h.dialogs.at(-1)?.detail ?? "", /Commit referenced:\n {2}\[app@bbbbbbb\] wait one/);
  h.refChoice = undefined;
  const before = t.says.length;
  assert.equal(await wb.signAct(CP_CONTROL, sha("1"), {}, "Review", undefined, { picks: [cpPick()] }), "cancelled");
  assert.equal(t.says.length, before, "nothing signed");
});

test("commit pick: |recent adds Recent in <repo> last, a repo with no mirror gets the muted note, |free ends with Type something else… which opens the input box and keeps other text unchecked", async () => {
  const { t, h, wb } = await cpSetup();
  h.recents.set("app", [cpFact(CP3, "recent one", "2026-11-30T10:00:00Z")]);
  h.recents.set("owned", "ownership");
  h.refChoice = "free:";
  h.inputs.push("docs/spec.md");
  const r = await wb.signAct(CP_CONTROL, sha("1"), {}, "Review", undefined, { picks: [cpPick({ recent: true, free: true, repos: () => [{ repo: "app", head: "main" }, { repo: "gone", head: "main" }, { repo: "owned", head: "main" }] })] });
  assert.equal(r, "signed");
  assert.equal(t.says.at(-1)?.fields?.["ref"], "docs/spec.md");
  assert.deepEqual(h.refPicks[0]?.items.filter((i) => i.kind === "separator").map((i) => i.label), ["On this row", "Waiting for review", "Recent in app", "gone: not on this host, so its recent commits aren't listed", "owned: git refuses this repository: owned by another user (safe.directory)"]);
  assert.equal(h.refPicks[0]?.items.at(-1)?.label, "Type something else…");
  assert.equal(h.inputAsked, 1);
  assert.doesNotMatch(h.dialogs.at(-1)?.detail ?? "", /Commit referenced/, "a path is no commit: no line");
});

test("commit pick: Compose Pick on reviews.ref fills the value with its name first and always offers Recent; the live check says what the window can read", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, { name: "reviews", package: "cp", fields: { ref: { type: "string", required: true }, text: { type: "string" } } }];
  // the window's host.json maps one repository for reviews waiting: that is where Compose reads its recent commits from
  const h = new FakeHost();
  (h as unknown as { hostActions: unknown }).hostActions = { config: () => ({ actions: new Map(), sources: new Map(), reviewsWaiting: new Map([["cp/rw", { reviews: "cp/q", repos: [{ lane: "", repo: "app", head: "main" }] }]]) }), exec: async () => ({}), terminal: () => "opened", onChange: () => undefined };
  const wb = new Workbench(t, h, queries, identity, { ...DEFAULT_CONFIG, surfaceSource: { surfaces: async () => SURFACES }, lockRetry: { attempts: 3, delayMs: 1 } }, new Scheduler(manualClock));
  await wb.start();
  await wb.refresh();
  h.recents.set("app", [cpFact(CP3, "recent one")]);
  h.commitFacts.set(`app@${CP3}`, cpFact(CP3, "recent one"));
  await wb.composeCommand("reviews");
  const panel = h.panels.filter((p) => p.key === "compose:reviews").at(-1);
  assert.ok(panel, "the compose page is open");
  assert.match(panel.html, /data-pick="ref"/, "a Pick… button on the commit field");
  h.refChoice = `app@${CP3}`;
  panel.onMessage?.({ kind: "pick", field: "ref" });
  await new Promise((r) => setTimeout(r, 20));
  const fill = h.panelPosts.find((x) => x.msg["type"] === "fill");
  assert.equal(fill?.msg["value"], `app@${CP3}`);
  assert.equal(fill?.msg["label"], "recent one · app@ccccccc");
  assert.equal(h.refPicks[0]?.title, "Commit to review");
  panel.onMessage?.({ kind: "refs", field: "ref", text: `app@${CP3}` });
  panel.onMessage?.({ kind: "refs", field: "ref", text: `app@${"d".repeat(40)}` });
  panel.onMessage?.({ kind: "refs", field: "ref", text: "docs/spec.md" });
  await new Promise((r) => setTimeout(r, 20));
  const lines = h.panelPosts.filter((x) => x.msg["type"] === "refs").map((x) => String(x.msg["html"]));
  assert.equal(lines.length, 3);
  assert.ok(lines.some((l) => /Commit referenced<\/h2>.*recent one/.test(l)), "a readable commit: its subject");
  assert.ok(lines.some((l) => /can't be read on this host/.test(l)), "one this host cannot read: the warning");
  assert.ok(lines.some((l) => l === ""), "other text: no line");
});

test("commit pick: |free offers Pick a file… (the workspace file pick fills the repo-relative path) and the dialog says '<path> · file' for a path that exists", async () => {
  const { t, h, wb } = await cpSetup();
  h.refChoice = "file:";
  h.pickedFile = "docs/spec.md";
  h.files.add("docs/spec.md");
  assert.equal(await wb.signAct(CP_CONTROL, sha("1"), {}, "Review", undefined, { picks: [cpPick({ free: true })] }), "signed");
  assert.equal(t.says.at(-1)?.fields?.["ref"], "docs/spec.md");
  assert.equal(h.inputAsked, 0);
  assert.deepEqual(h.refPicks[0]?.items.slice(-2).map((i) => i.label), ["Pick a file…", "Type something else…"]);
  assert.match(h.dialogs.at(-1)?.detail ?? "", /Commit referenced:\n {2}docs\/spec\.md · file/);
});

test("references: threads@7's ?template is the kind of a claim in 'Claims here' when it is there; empty or missing (threads@6), the predicate's last segment as before", async () => {
  const { h, wb } = await setup();
  const area = wb.packages as unknown as { queryProviders: (n: string) => string[] | undefined; askQuery: (p: string, n: string, terms: Record<string, unknown>, s: number) => Promise<Array<Record<string, string>>> };
  area.queryProviders = (n) => (n === "thread" ? ["threads"] : []);
  area.askQuery = async () => [
    { c: `https://kton.dev/o/${"1".repeat(64)}`, kind: "https://example.org/v/opens", template: "opens", title: "Root", when: "2026-12-09T08:00:00Z", replaces: "" },
    { c: `https://kton.dev/o/${"2".repeat(64)}`, kind: "https://example.org/v/decides", template: "spec-decision", title: "Decided", when: "2026-12-09T09:00:00Z", replaces: "" },
    { c: `https://kton.dev/o/${"3".repeat(64)}`, kind: "https://example.org/v/posts", template: "", title: "Unknown to the index", when: "2026-12-09T10:00:00Z", replaces: "" },
    { c: `https://kton.dev/o/${"4".repeat(64)}`, kind: "", template: "", title: "No kind at all", when: "2026-12-09T11:00:00Z", replaces: "" },
    { c: `https://kton.dev/o/${"5".repeat(64)}`, kind: "https://example.org/v/closes", title: "From threads@6", when: "2026-12-09T12:00:00Z", replaces: "" },
  ];
  await wb.composeCommand("requests");
  h.refChoice = "1".repeat(64);
  composeMsg(h)({ kind: "insert", field: "text", about: sha("7"), from: 0, to: 0, text: "" });
  await later();
  const kinds = new Map(h.refPicks.at(-1)?.items.filter((i) => i.kind === "item").map((i) => [i.label, String(i.description).split(" · ")[0]]));
  assert.equal(kinds.get("Decided"), "spec-decision", "the template, not the predicate's last segment (decides)");
  assert.equal(kinds.get("Root"), "opens");
  assert.equal(kinds.get("Unknown to the index"), "posts", "template empty: the guess from the predicate, as today");
  assert.equal(kinds.get("No kind at all"), "claim", "nothing at all: claim");
  assert.equal(kinds.get("From threads@6"), "closes", "no template column (threads@6): as today");
});

// ---- the job monitor's tree: "kton workbench: print jobs tree" writes it to the output channel

test("print jobs tree: the tree below the root goes to the output channel and the channel opens; an unknown root and no packages say so; the command is registered and contributed", async () => {
  const { jobsFixture } = await import("./jobs-fixture.js");
  const { workbenchCommands } = await import("../src/ui/commands.js");
  const { readFileSync } = await import("node:fs");
  const none = new FakeTransport();
  none.packageFixtures = [];
  const { h, wb } = await setup({}, none);
  await wb.printJobsTree("p1/c1");
  assert.ok(h.logs.every((l) => !l.startsWith("jobs tree")), "no packages loaded here: nothing printed");
  assert.match(h.infos.at(-1) ?? "", /No package is loaded/);
  (wb.packages as unknown as { loaded: unknown }).loaded = { ...jobsFixture(), entries: [], controls: new Map(), refusals: [], versions: [], notAdmitted: [], byHash: new Map() };
  await wb.printJobsTree("p1/c1", 2);
  const printed = h.logs.find((l) => l.startsWith("jobs tree of p1/c1 (depth 2):")) ?? "";
  assert.match(printed, /\n {2}a \[part\] · run render; request Ask \(ask-thing -> ask-thing-result\); run each-ray\n/);
  assert.equal(h.logOpened, 1);
  await wb.printJobsTree("nope");
  assert.match(h.errors.at(-1) ?? "", /No jobs tree: no admitted package nope\./);
  // asked for when not given: the box offers the first package
  h.inputs.push("p1/c3");
  await wb.printJobsTree();
  assert.ok(h.logs.some((l) => l.startsWith("jobs tree of p1/c3")));
  h.inputs.push("");
  const before = h.logs.length;
  await wb.printJobsTree();
  assert.equal(h.logs.length, before, "an empty answer prints nothing");
  const ids = workbenchCommands(() => wb).map(([id]) => id);
  assert.ok(ids.includes("ktonWorkbench.printJobsTree"));
  const pkg = JSON.parse(readFileSync(join(process.cwd(), "package.json"), "utf8")) as { contributes: { commands: Array<{ command: string; title: string }> } };
  assert.equal(pkg.contributes.commands.find((c) => c.command === "ktonWorkbench.printJobsTree")?.title, "kton workbench: print jobs tree");
});

// ---- the job monitor, PR 1: origins, feature gating, the status item

const ACT_ORIGIN = { kind: "act", package: "p1", composition: "c1", part: "a", act: "render", identity: "qa-decider" };
const RUN_ROW = (id: string, state: string, extra: Record<string, unknown> = {}) => ({ id, kind: "workflow", state, start: "2026-12-09T10:00:00Z", origin: ACT_ORIGIN, ...extra });
function runsTransport(o: { available?: boolean; rows?: unknown[]; start?: Record<string, unknown> } = {}) {
  const t = new FakeTransport();
  const calls = { list: 0, started: [] as unknown[], available: 0 };
  const x = t as unknown as Record<string, unknown>;
  if (o.available !== undefined) {
    x["runsAvailable"] = async () => (calls.available++, o.available as boolean);
    x["runList"] = async () => (calls.list++, { ok: true, value: o.rows ?? [] });
  }
  x["workflowRun"] = async (req: unknown) => (calls.started.push(req), { ok: true, value: o.start ?? { runId: "run-20261209T100000Z-abcdef0123456789" } });
  return { t, calls };
}
const startRun = (wb: Workbench, where = { package: "p1", composition: "c1", part: "a", act: "render" }) => (wb.packages as unknown as { startRun: (r: string, h: Record<string, string>, w: typeof where) => Promise<string> }).startRun("render", { source: "x" }, where);

test("jobs: a run act starts with the act's origin and this window's identity; over serve the answer is the id at once and the status item counts it, with the notice that it stops with the window", async () => {
  const { t, calls } = runsTransport({ available: true });
  const { h, wb } = await setup({}, t);
  const msg = await startRun(wb);
  assert.deepEqual(calls.started, [{ workflow: "render", bind: { source: "x" }, origin: ACT_ORIGIN }]);
  assert.equal(msg, "started render · run 23456789 · it stops if this window closes");
  assert.equal(h.status.get("jobs"), "$(sync~spin) 1 job running");
  assert.equal(h.statusCommand.get("jobs"), "ktonWorkbench.showJobs", "a click shows the jobs");
});

test("jobs: on the command line the run ends before it answers: 'ran', no background run, no item", async () => {
  const { t, calls } = runsTransport({ available: true, start: { name: "render", dir: "work/render", runId: "run-x" } });
  const { h, wb } = await setup({}, t);
  assert.equal(await startRun(wb), "ran render");
  assert.equal(calls.started.length, 1);
  assert.ok(!h.status.get("jobs"));
});

test("jobs: the events change the item: running, then done; a failure of a run this window started is announced until the jobs are shown; cancelled is never counted", async () => {
  const { t } = runsTransport({ available: true });
  const { h, wb, ev } = await withEvents(true, t as never);
  await startRun(wb);
  ev.run({ phase: "state", id: "run-20261209T100000Z-abcdef0123456789", kind: "workflow", state: "running" });
  assert.equal(h.status.get("jobs"), "$(sync~spin) 1 job running");
  ev.run({ phase: "finished", id: "run-20261209T100000Z-abcdef0123456789", kind: "workflow", state: "failed", error: "step 2: boom", end: "2026-12-09T10:02:00Z" });
  assert.equal(h.status.get("jobs"), "$(error) 1 job failed");
  assert.ok(!h.statusTone.get("jobs"), "plain colour");
  ev.run({ phase: "started", id: "other", kind: "workflow", state: "running", origin: { ...ACT_ORIGIN, act: "other" } });
  ev.run({ phase: "finished", id: "other", kind: "workflow", state: "cancelled", error: "the serve connection ended" });
  assert.equal(h.status.get("jobs"), "$(error) 1 job failed", "a cancelled run is not counted");
  await wb.showJobs();
  assert.ok(!h.status.get("jobs"), "shown: the news is gone");
});

test("jobs: a cockpit without the feature gets no run call at all (not even at the start), and no item", async () => {
  const { t, calls } = runsTransport({ available: false, rows: [RUN_ROW("r1", "running")] });
  const { h, wb } = await setup({}, t);
  await wb.refresh();
  await wb.refresh();
  assert.equal(calls.list, 0);
  assert.ok(calls.available >= 1, "asked once: the answer is kept");
  assert.equal(calls.available, 1);
  assert.ok(!h.status.get("jobs"));
  // a transport with no run methods at all
  const plain = await setup();
  await plain.wb.refresh();
  assert.ok(!plain.h.status.get("jobs"));
});

test("jobs: the list seeds the item at the start; with no events the poll reads it again every tick; with events live it does not", async () => {
  const rows = [RUN_ROW("r1", "running")];
  const a = runsTransport({ available: true, rows });
  const noEvents = await withEvents(false, a.t as never);
  assert.equal(noEvents.h.status.get("jobs"), "$(sync~spin) 1 job running", "read at the start");
  const before = a.calls.list;
  await noEvents.wb.refresh();
  await noEvents.wb.refresh();
  assert.ok(a.calls.list >= before + 2, "no events: every poll tick reads the run list");
  rows[0] = RUN_ROW("r1", "failed", { error: "x" }) as never;
  const m = runsTransport({ available: true, rows });
  const live = await withEvents(true, m.t as never);
  live.ev.live(true);
  live.ev.run({ phase: "started", id: "r9", kind: "workflow", state: "running", origin: ACT_ORIGIN });
  const seeded = m.calls.list;
  await live.wb.refresh();
  await live.wb.refresh();
  assert.equal(m.calls.list, seeded, "events live and run events heard: the tick does not read the list again");
  // the connection ends: the poll takes over
  live.ev.live(false);
  await live.wb.refresh();
  assert.ok(m.calls.list > seeded);
});

test("jobs: a failure found by the poll's list is announced as one an event named", async () => {
  const rows: unknown[] = [RUN_ROW("run-20261209T100000Z-abcdef0123456789", "running")];
  const { t } = runsTransport({ available: true, rows });
  const { h, wb } = await withEvents(false, t as never);
  await startRun(wb);
  assert.equal(h.status.get("jobs"), "$(sync~spin) 1 job running");
  rows[0] = RUN_ROW("run-20261209T100000Z-abcdef0123456789", "failed", { error: "boom" });
  await wb.refresh();
  assert.equal(h.status.get("jobs"), "$(error) 1 job failed");
});

test("jobs: show jobs opens the jobs view rooted at the package of the newest act run (else every package), and clears the news", async () => {
  const { jobsFixture } = await import("./jobs-fixture.js");
  const { t } = runsTransport({ available: true, rows: [RUN_ROW("run-20261209T100000Z-aaaaaaaa11111111", "failed", { error: "x" })] });
  const { h, wb } = await withEvents(false, t as never);
  (wb.packages as unknown as { loaded: unknown }).loaded = { ...jobsFixture(), entries: [], controls: new Map(), refusals: [], versions: [], notAdmitted: [], byHash: new Map() };
  const opened: string[] = [];
  (wb.packages as unknown as { openJobs: (root: string) => Promise<undefined> }).openJobs = async (root) => void opened.push(root);
  await wb.showJobs();
  assert.deepEqual(opened, ["p1"], "the package the failed run's origin names");
  assert.ok(!h.status.get("jobs"), "the news is gone");
  assert.equal(h.logOpened, 0, "the output channel is not opened any more");
  (wb.packages as unknown as { loaded: unknown }).loaded = { ...jobsFixture(), entries: [], controls: new Map(), refusals: [], versions: [], notAdmitted: [], byHash: new Map() };
  const { t: t2 } = runsTransport({ available: true, rows: [] });
  const second = await withEvents(false, t2 as never);
  (second.wb.packages as unknown as { loaded: unknown }).loaded = (wb.packages as unknown as { loaded: unknown }).loaded;
  const rootsSeen: string[] = [];
  (second.wb.packages as unknown as { openJobs: (root: string) => Promise<undefined> }).openJobs = async (root) => void rootsSeen.push(root);
  await second.wb.showJobs();
  assert.deepEqual(rootsSeen, ["*"], "no run started here: every package");
});

test("jobs: a template with an optional string field origin gets the act's origin as JSON; one without the field, or with a value already given, is left alone", async () => {
  const REQ: TemplateInfo = { name: "ask-thing", package: "p1", fields: { text: { type: "string" }, origin: { type: "string" } } };
  const PLAIN: TemplateInfo = { name: "plain-thing", package: "p1", fields: { text: { type: "string" } } };
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, REQ, PLAIN];
  const { h, wb } = await setup({}, t);
  h.confirmAnswer = true;
  const ctl = (template: string) => ({ package: "p1", name: template, template, kind: "record" as const, decl: {} }) as never;
  await wb.signAct(ctl("ask-thing"), sha("1"), { text: "go" }, "Ask", undefined, { origin: ACT_ORIGIN });
  assert.equal(t.says.at(-1)?.fields?.["origin"], JSON.stringify(ACT_ORIGIN));
  await wb.signAct(ctl("plain-thing"), sha("1"), { text: "go" }, "Ask", undefined, { origin: ACT_ORIGIN });
  assert.equal(t.says.at(-1)?.fields?.["origin"], undefined, "no such field: nothing invented");
  await wb.signAct(ctl("ask-thing"), sha("1"), { text: "go", origin: "mine" }, "Ask", undefined, { origin: ACT_ORIGIN });
  assert.equal(t.says.at(-1)?.fields?.["origin"], "mine", "a value already there stays");
  await wb.signAct(ctl("ask-thing"), sha("1"), { text: "go" }, "Ask");
  assert.equal(t.says.at(-1)?.fields?.["origin"], undefined, "no origin known: nothing");
});

test("jobs: events back after a gap: the list is read once, since the cockpit's first look sends nothing for what changed in the gap (kton-review on #568)", async () => {
  const rows: unknown[] = [];
  const { t, calls } = runsTransport({ available: true, rows });
  const { h, wb, ev } = await withEvents(true, t as never);
  ev.live(true);
  ev.run({ phase: "started", id: "r9", kind: "workflow", state: "running", origin: ACT_ORIGIN });
  assert.equal(h.status.get("jobs"), "$(sync~spin) 1 job running");
  // the connection ends and comes back before a tick; r9 ended in the gap, and serve's first look sends nothing for it
  ev.live(false);
  rows.push(RUN_ROW("r9", "succeeded", { end: "2026-12-09T10:05:00Z" }));
  ev.live(true);
  const before = calls.list;
  await wb.refresh();
  assert.ok(calls.list > before, "events came back: the run list is read once");
  assert.ok(!h.status.get("jobs"), `r9 ended in the gap, the item still says: ${h.status.get("jobs")}`);
  const after = calls.list;
  await wb.refresh();
  assert.equal(calls.list, after, "and only once: events carry it on");
});

test("jobs: the status item's tooltip splits the running count into here and in another window", async () => {
  const { t } = runsTransport({ available: true });
  const { h, wb, ev } = await withEvents(true, t as never);
  await startRun(wb);
  ev.run({ phase: "started", id: "other-window", kind: "workflow", state: "running", origin: { ...ACT_ORIGIN, identity: "qa-decider", act: "other" } });
  assert.equal(h.status.get("jobs"), "$(sync~spin) 2 jobs running");
  assert.match(h.statusTip.get("jobs") ?? "", /^2 jobs running: 1 here, 1 in another window\n/);
  ev.run({ phase: "finished", id: "run-20261209T100000Z-abcdef0123456789", kind: "workflow", state: "succeeded" });
  assert.match(h.statusTip.get("jobs") ?? "", /^1 job running in another window\n/);
});

// ---- git federation sources are pulled by the window (ADR-027: a git source changes only on a pull, serve never pulls)
const GIT_SOURCE = { name: "user-a", kind: "git", url: "file:///x/user-a.git", branch: "master", records: 0, claims: 3, verifiedRecords: 0, verifiedClaims: 3 };
const idle = () => new Promise<void>((r) => setTimeout(r, 15));
type PullAnswer = { ok: true; value: { changed: string[]; ok: string[]; failed: Array<{ source: string; reason: string }>; lines: string[] } } | { ok: false; refusal: { code: string; reason: string } };
const good = (...names: string[]): PullAnswer => ({ ok: true, value: { changed: [], ok: names, failed: [], lines: [] } });
const moved = (...names: string[]): PullAnswer => ({ ok: true, value: { changed: names, ok: names, failed: [], lines: [] } });
const failing = (okNames: string[], ...failed: Array<[string, string]>): PullAnswer => ({ ok: true, value: { changed: [], ok: okNames, failed: failed.map(([source, reason]) => ({ source, reason })), lines: [] } });
/** A transport that lists these sources (kind git, or as given) and answers each federationPull from `answer(name)`; every call is recorded (the name asked, or undefined for all). */
function pulling(kinds: string[], answer: (name: string | undefined, call: number) => PullAnswer | Promise<PullAnswer>) {
  const t = new FakeTransport();
  const o = t as unknown as Record<string, unknown>;
  const calls: Array<string | undefined> = [];
  o["federationList"] = async () => ({ ok: true, value: kinds.map((kind, i) => ({ ...GIT_SOURCE, name: i === 0 ? "user-a" : `user-${String.fromCharCode(98 + i - 1)}`, kind })) });
  o["federationPull"] = async (name?: string) => (calls.push(name), answer(name, calls.length));
  return { t, calls };
}
const jobOf = (wb: unknown) => (wb as { scheduler: { runNow(name: string): Promise<void> } }).scheduler;
const clockOf = (wb: unknown) => wb as { pullClock: () => number };

test("federation pull: a window with a git source pulls at its start and then on its own scheduler job, never two at once; a moved source reads the inbox again", async () => {
  const { t, calls } = pulling(["git"], () => moved("user-a"));
  const { h, wb } = await setup({ federationPullSeconds: 60 }, t);
  await idle();
  assert.equal(calls.length, 1, "pulled at the start, once the setup listing showed a git source");
  assert.ok(h.logs.some((l) => /federation pull: user-a moved \(\d+ ms\); reading the inbox again/.test(l)), h.logs.join("\n"));
  await wb.refresh();
  await idle();
  assert.equal(calls.length, 1, "a poll tick does not pull: the pull is its own job");
  await jobOf(wb).runNow("federation-pull");
  assert.equal(calls.length, 2, "the job pulls again at its interval");
  let release: () => void = () => undefined;
  const slow = pulling(["git"], () => new Promise((r) => { release = () => r(good("user-a")); }));
  const w3 = await setup({ federationPullSeconds: 60 }, slow.t);
  await idle();
  await jobOf(w3.wb).runNow("federation-pull");
  assert.equal(slow.calls.length, 1, "a pull that is still running is not started again");
  release();
});

test("federation pull: never with the setting at 0, never without a git source", async () => {
  const off = pulling(["git"], () => good("user-a"));
  await setup({ federationPullSeconds: 0 }, off.t);
  await idle();
  assert.equal(off.calls.length, 0, "0 is never");
  const dir = pulling(["dir"], () => good());
  const wd = await setup({ federationPullSeconds: 60 }, dir.t);
  await idle();
  await jobOf(wd.wb).runNow("federation-pull");
  assert.equal(dir.calls.length, 0, "a dir source is read in place: nothing to pull");
});

test("federation pull: a source that fails is one quiet problem at the second failure in a row, cleared silently by a good pull; the reason is said once per change; never a toast", async () => {
  const reasons = ["git fetch: fatal: could not read from the remote\nPlease make sure you have the correct access rights", "git fetch: fatal: could not read from the remote\nPlease make sure you have the correct access rights", "git fetch: fatal: the remote hung up"];
  let n = 0;
  const { t, calls } = pulling(["git", "git"], (name) => {
    if (name === "user-a") return good("user-a");
    const i = n++;
    return i < 3 ? failing(["user-a"], ["user-b", reasons[i] as string]) : good("user-a", "user-b");
  });
  const { h, wb } = await setup({ federationPullSeconds: 60 }, t);
  const clock = clockOf(wb);
  let now = 0;
  clock.pullClock = () => now;
  await idle();
  const said = () => h.logs.filter((l) => /can't be pulled/.test(l) && !l.includes("workbench problem"));
  const problem = () => wb.problems.visible().find((p) => p.key === "pull:user-b");
  assert.equal(calls.length, 1, "the start's pull ran (at the real clock): the first failure");
  assert.equal(problem(), undefined, "the first failure is no problem yet");
  assert.equal(said().length, 1, "but the reason is in the output channel");
  // the second failure in a row: the problem, in one clause
  now = Date.now() + 10 * 60_000;
  await jobOf(wb).runNow("federation-pull");
  assert.equal(problem()?.message, "user-b can't be pulled: git fetch: fatal: could not read from the remote");
  assert.equal(problem()?.kind, "source");
  assert.deepEqual(problem()?.lines, [`user-b can't be pulled: ${reasons[1]}`], "the full reason is the problem's detail");
  assert.equal(said().length, 1, "the same reason is not said again");
  // the reason changes: said again; the problem follows it
  now += 20 * 60_000;
  await jobOf(wb).runNow("federation-pull");
  assert.equal(said().length, 2);
  assert.equal(problem()?.message, "user-b can't be pulled: git fetch: fatal: the remote hung up");
  // a good pull: the problem goes, with no word
  now += 20 * 60_000;
  const before = h.logs.length;
  await jobOf(wb).runNow("federation-pull");
  assert.equal(problem(), undefined, "cleared by the next good pull");
  assert.equal(h.logs.slice(before).filter((l) => /can't be pulled|failed/.test(l)).length, 0, "silently");
  assert.deepEqual(h.errors, [], "never a toast");
  assert.deepEqual(h.infos.filter((x) => /pull/i.test(x)), []);
});

test("federation pull: after failures the source's interval doubles up to 15 minutes, the others keep theirs, and a good pull puts it back", async () => {
  let failing_ = true;
  const { t, calls } = pulling(["git", "git"], (name) => (name === "user-a" ? good("user-a") : failing_ ? failing(name === undefined ? ["user-a"] : [], ["user-b", "unreachable"]) : good(...(name === undefined ? ["user-a", "user-b"] : ["user-b"]))));
  const { wb } = await setup({ federationPullSeconds: 60 }, t);
  await idle();
  let now = Date.now() + 5_000_000;
  clockOf(wb).pullClock = () => now;
  const job = jobOf(wb);
  const start = now;
  const log: Array<[number, string]> = [];
  // the start's pull was the first failure in a row; the wait after the 2nd, 3rd, 4th, 5th and 6th: 4, 8, 15 (the cap), 15, 15 minutes (the 1st: 2)
  const waits = [240, 480, 900, 900, 900];
  for (const [i, wait] of waits.entries()) {
    const before = calls.length;
    await job.runNow("federation-pull");
    log.push([now - start, `${calls.slice(before).map((c) => c ?? "all").join(",")}`]);
    // one second before the source is due again: only the others are pulled
    now += wait * 1000 - 1000;
    const mid = calls.length;
    await job.runNow("federation-pull");
    assert.ok(!calls.slice(mid).some((c) => c === undefined || c === "user-b"), `still waiting after failure ${i + 2}: ${JSON.stringify(calls.slice(mid))}`);
    now += 1000;
  }
  assert.ok(log.every(([, c]) => /all|user-b/.test(c)), JSON.stringify(log));
  // a good pull: back to the interval
  failing_ = false;
  await job.runNow("federation-pull");
  const after = calls.length;
  now += 60_000;
  await job.runNow("federation-pull");
  assert.ok(calls.length > after, "the next pull is due after the plain interval again");
});

test("federation pull: when one source failed and another moved, the moved one is still used and the inbox is read again", async () => {
  const { t } = pulling(["git", "git"], () => ({ ok: true, value: { changed: ["user-a"], ok: ["user-a"], failed: [{ source: "user-b", reason: "unreachable" }], lines: [] } }));
  const { h } = await setup({ federationPullSeconds: 60 }, t);
  await idle();
  assert.ok(h.logs.some((l) => /federation pull: user-a moved/.test(l)), h.logs.join("\n"));
  assert.ok(h.logs.some((l) => /federation pull: user-b can't be pulled: unreachable/.test(l)));
});

test("federation pull: a refusal of the whole command is said once and no source is blamed; a refusal for one source is that source's failure", async () => {
  const all = pulling(["git"], () => ({ ok: false, refusal: { code: "federation.pull", reason: "no source to pull" } }));
  const w = await setup({ federationPullSeconds: 60 }, all.t);
  await idle();
  assert.ok(w.h.logs.some((l) => /federation pull: no source to pull/.test(l)));
  assert.equal(w.wb.problems.visible().length, 0);
});

// ---- serve pulls (kton-cockpit #590: initialize's events.pullMs, the feature federation.pull): the window runs no pull of its own and follows the events
function served(sources: Array<{ name: string; pull?: { at: string; ok: boolean; error?: string } }>) {
  const t = new FakeTransport();
  const o = t as unknown as Record<string, unknown>;
  const calls: Array<string | undefined> = [];
  const list = { current: sources };
  o["federationServed"] = async () => true;
  o["federationList"] = async () => ({ ok: true, value: list.current.map((s) => ({ ...GIT_SOURCE, ...s, kind: "git" })) });
  o["federationPull"] = async (name?: string) => (calls.push(name), good("user-a"));
  return { t, calls, list };
}

test("serve pulls: the window runs no pull of its own (not at the start, not on a tick), and a sourcePulled reads the inbox again and says so", async () => {
  const { t, calls } = served([{ name: "user-a" }, { name: "user-b" }]);
  const { h, wb, rc, ev } = await withEvents(true, t);
  await idle();
  await tick(rc);
  assert.equal(calls.length, 0, "no federation pull from the window");
  assert.ok(![...rc.timers.values()].some((x) => /federation-pull/.test(String((x as { name?: string }).name ?? ""))));
  ev.pulled("user-a");
  await idle();
  assert.ok(h.logs.some((l) => /federation pull: user-a moved \(serve\); reading the inbox again/.test(l)), h.logs.join("\n"));
  void wb;
});

test("serve pulls: a failure is one quiet problem once it has lasted a pull interval (serve retries and says a distinct failure once), the reason is said once per change, a sourcePulled or a good listing clears it; never a toast", async () => {
  const s = served([{ name: "user-a" }, { name: "user-b" }]);
  const { h, wb, rc, ev } = await withEvents(true, s.t);
  let now = 1_000_000;
  clockOf(wb).pullClock = () => now;
  await idle();
  const problem = () => wb.problems.visible().find((p) => p.key === "pull:user-b");
  const said = () => h.logs.filter((l) => /can't be pulled/.test(l) && !l.includes("workbench problem"));
  ev.pullFailed("user-b", "git fetch: fatal: nope\nsecond line");
  assert.equal(problem(), undefined, "the first report is no problem yet");
  assert.equal(said().length, 1);
  s.list.current = [{ name: "user-a" }, { name: "user-b", pull: { at: "t", ok: false, error: "git fetch: fatal: nope" } }];
  now += 30_000;
  await tick(rc);
  assert.equal(problem(), undefined, "a poll tick inside the interval");
  ev.pullFailed("user-b", "git fetch: fatal: nope\nsecond line");
  assert.equal(said().length, 1, "the same failure is said once");
  now += 31_000;
  await tick(rc);
  assert.equal(problem()?.message, "user-b can't be pulled: git fetch: fatal: nope", "it has lasted the pull interval: one problem, in one clause");
  assert.deepEqual(problem()?.lines, ["user-b can't be pulled: git fetch: fatal: nope\nsecond line"]);
  ev.pullFailed("user-b", "git fetch: fatal: the remote hung up");
  assert.equal(said().length, 2, "a changed reason is said again");
  assert.equal(problem()?.message, "user-b can't be pulled: git fetch: fatal: the remote hung up", "and the problem follows it");
  // the listing says the last pull was good: the problem goes, silently
  s.list.current = [{ name: "user-a" }, { name: "user-b", pull: { at: "t2", ok: true } }];
  now += 30_000;
  const before = h.logs.length;
  await tick(rc);
  await idle();
  assert.equal(problem(), undefined);
  assert.equal(h.logs.slice(before).filter((l) => /can't be pulled/.test(l)).length, 0, "silently");
  assert.deepEqual(h.errors, [], "never a toast");
  // a second failure cleared by a sourcePulled
  s.list.current = [{ name: "user-a" }, { name: "user-b", pull: { at: "t3", ok: false, error: "unreachable" } }];
  ev.pullFailed("user-b", "unreachable");
  now += 70_000;
  await tick(rc);
  assert.ok(problem());
  ev.pulled("user-b");
  assert.equal(problem(), undefined, "a sourcePulled is a good pull");
});

test("serve pulls: without it (no federation.pull, or pullSeconds 0) the window's own pull is as before", async () => {
  const t = new FakeTransport();
  const o = t as unknown as Record<string, unknown>;
  const calls: Array<string | undefined> = [];
  o["federationList"] = async () => ({ ok: true, value: [{ ...GIT_SOURCE, kind: "git" }] });
  o["federationServed"] = async () => false;
  o["federationPull"] = async (name?: string) => (calls.push(name), moved("user-a"));
  const { h } = await setup({ federationPullSeconds: 60 }, t);
  await idle();
  assert.equal(calls.length, 1, "the window pulled at its start");
  assert.ok(h.logs.some((l) => /federation pull: user-a moved \(\d+ ms\)/.test(l)));
});

test("a say that chained onto another key's head says so with the result: the window's own key muted in the toast, another person's as a warning", async () => {
  const { t, h, wb } = await setup();
  const notes: Array<{ text: string; tone: string } | undefined> = [];
  const closes: Array<boolean | undefined> = [];
  h.signOutcome = (id: string, ok: boolean, text: string, note?: { text: string; tone: string }, opts?: { close?: boolean }) => { h.outcomes.push({ id, ok, text }); notes.push(note); closes.push(opts?.close); };
  const warns: string[] = [];
  const chain = { scope: "branch/master", prev: sha("7"), headSigner: AKID, branch: "master", warning: "scope branch/master: its head was signed by another key" };
  h.confirmAnswer = true;
  t.sayOutcomes.push({ ok: true, value: { claimId: sha("9"), confirmation: "registered", chain } });
  assert.equal(await wb.onDecisionIntent({ msg: P1, title: "Which build?" }, decisionIntent("a")), "signed");
  assert.deepEqual(notes.at(-1), { text: "Signed into branch master, started by your agent key", tone: "muted" });
  assert.equal(closes.at(-1), true, "kton-review: a muted note is still a clean success: the dialog closes");
  assert.equal(h.infos.at(-1), `Signed ${sha("9")}. Signed into branch master, started by your agent key.`);
  // another person's key: named from the trust ring, a warning of its own (no warn on the host: said with info)
  (h as unknown as { warn: (s: string) => void }).warn = (s) => void warns.push(s);
  (t as unknown as { graph: () => Promise<unknown> }).graph = async () => ({ ok: true, value: { records: [], keys: {}, names: { "9999888877776666": "user-a (self)" }, packages: {} } });
  t.sayOutcomes.push({ ok: true, value: { claimId: sha("9"), confirmation: "registered", chain: { ...chain, headSigner: "9999888877776666" } } });
  assert.equal(await wb.onDecisionIntent({ msg: P1, title: "Which build?" }, decisionIntent("b")), "signed");
  assert.deepEqual(notes.at(-1), { text: "Signed into branch master, which user-a started: a branch has one writer", tone: "warning" });
  assert.equal(closes.at(-1), undefined, "kton-review: a warning note stays to be read: the dialog does not close");
  assert.equal(h.infos.at(-1), `Signed ${sha("9")}`);
  assert.deepEqual(warns, ["Signed into branch master, which user-a started: a branch has one writer."]);
  // no headSigner: the result as before
  assert.equal(await wb.onDecisionIntent({ msg: P1, title: "Which build?" }, decisionIntent("a")), "signed");
  assert.equal(notes.at(-1), undefined);
  assert.equal(h.infos.at(-1), `Signed ${sha("9")}`);
});

test("ADR-035: a reply through threads' reply control into a branch another key started gets the same note as any say", async () => {
  const t0 = new FakeTransport();
  t0.templateList = [...TEMPLATES, ...DECISION_TEMPLATES, ...THREAD_TEMPLATES];
  t0.packageFixtures = [DECISIONS(), THREADS()];
  const { t, h, wb } = await setup({}, t0);
  h.confirmAnswer = true;
  const chain = { scope: "branch/master", prev: sha("7"), headSigner: AKID, branch: "master", warning: "scope branch/master: its head was signed by another key" };
  t.sayOutcomes.push({ ok: true, value: { claimId: sha("9"), confirmation: "registered", chain } });
  assert.equal(await wb.onThreadIntent({ msg: M1, title: "Check the notes" }, { kind: "sign", about: sha("2"), fields: { text: "On it.", end: "" } }), "signed");
  assert.equal(h.infos.at(-1), "Reply signed with your key. Signed into branch master, started by your agent key.");
  const warns: string[] = [];
  (h as unknown as { warn: (s: string) => void }).warn = (s) => void warns.push(s);
  (t as unknown as { graph: () => Promise<unknown> }).graph = async () => ({ ok: true, value: { records: [], keys: {}, names: { "9999888877776666": "user-a (self)" }, packages: {} } });
  t.sayOutcomes.push({ ok: true, value: { claimId: sha("9"), confirmation: "registered", chain: { ...chain, headSigner: "9999888877776666" } } });
  assert.equal(await wb.onThreadIntent({ msg: M1, title: "Check the notes" }, { kind: "sign", about: sha("2"), fields: { text: "Done.", end: "yes" } }), "signed");
  assert.deepEqual(warns, ["Signed into branch master, which user-a started: a branch has one writer."]);
});

test("transitional packages: the inbox leaves out a proposal its proposer withdrew (withdrawals query) and a withdrawal brought as a message, by type; another key's withdrawal withdraws nothing", async () => {
  const { withdrawnLeftOut } = await import("../src/ui/controller.js");
  const W = "https://example.org/older/withdraws";
  const props = [{ msg: P1, title: "a" }, { msg: P2, title: "b" }, { msg: iri("c"), title: "c" }];
  const msgs = [{ msg: M1, kind: "https://example.org/v/requests" }, { msg: iri("d"), type: W }, { msg: iri("e"), kind: W }];
  const r = withdrawnLeftOut(props, msgs, [{ d: iri("f"), answers: P1, byProposer: "true" }, { d: iri("9"), answers: P2, byProposer: "false" }, { d: iri("8"), answers: iri("c"), byProposer: "" }]);
  assert.deepEqual(r.proposals.map((p) => p["title"]), ["b", "c"]);
  assert.deepEqual(r.messages.map((m) => m["msg"]), [M1]);
  // in a window: a package that brings withdrawals
  const t = new FakeTransport();
  t.queryList = [...t.queryList, { name: "withdrawals", parameters: [], package: "decisions" }];
  t.answers["N withdrawals"] = [{ d: iri("f"), answers: P1, byProposer: "true", type: "https://kton.dev/v/decisions/withdraws" }];
  t.answers["N messages"] = [...(t.answers["N messages"] ?? []), { msg: iri("d"), type: W, kind: W, area: "qa", title: "Withdrawn", text: "t", from: "x", fromTier: "self", when: "2026-11-18T09:00:00Z" }];
  const { h, wb } = await setup({}, t);
  assert.deepEqual(wb.openDecisions().map((d) => d["msg"]), [P2], "P1 withdrawn by its proposer is left out");
  assert.ok(!(h.trees["inbox"] ?? []).some((n) => n.label === "Withdrawn"));
});

test("a message that chained after another key's head: its page's meta line gains ' · in branch b, also written by …' once read", async () => {
  const { t, h, wb } = await setup();
  const { WRITERS_QUERY } = await import("../src/ui/writers.js");
  t.answers[WRITERS_QUERY] = [{ s: agentIri(AKID), scope: iri("a"), scopeLabel: "branch/master", prev: iri("7"), ps: agentIri(PKID), pfrom: "qa-decider-claims" }];
  wb.openThread(M1);
  assert.doesNotMatch(h.panels.at(-1)?.html ?? "", /also-written/, "the page shows at once, before the read");
  await new Promise((r) => setTimeout(r, 0));
  assert.ok(t.asked.some((a) => a.sparql === WRITERS_QUERY && a.bindTerms?.["C"]?.value === M1));
  assert.match(h.panels.at(-1)?.html ?? "", /<span class="nw muted" data-testid="also-written" title="key id 1111222233334444">· in branch master, also written by your person key<\/span>/);
  // a message with no other writer keeps its meta line as it is
  t.answers[WRITERS_QUERY] = [];
  wb.openThread(M2);
  await new Promise((r) => setTimeout(r, 0));
  assert.doesNotMatch(h.panels.filter((p) => p.key === `thread:${M2}`).at(-1)?.html ?? "", /also-written/);
});

test("an empty Inbox says so: one line 'Nothing open for <name>', never a blank pane; a message brings the list back", async () => {
  const { h, wb } = await setup();
  await wb.switchSurface("ops");
  const inbox = h.trees["inbox"] ?? [];
  assert.equal(inbox.length, 1);
  assert.equal(inbox[0]?.id, "empty-inbox");
  assert.equal(inbox[0]?.label, "Nothing open for qa-decider");
  await wb.switchSurface("all");
  assert.ok((h.trees["inbox"] ?? []).length >= 1 && !(h.trees["inbox"] ?? []).some((n) => n.id === "empty-inbox"), "with an open message, no empty line");
});

test("before the first answer, Home, Inbox and Decisions say 'Reading the cockpit…' (never blank); the first answer replaces it", async () => {
  const h = new FakeHost();
  const wb = new Workbench(new FakeTransport(), h, queries, identity, { ...DEFAULT_CONFIG, surfaceSource: { surfaces: async () => SURFACES }, lockRetry: { attempts: 3, delayMs: 1 } }, new Scheduler(manualClock));
  await wb.start();
  assert.equal(h.trees["home"]?.[0]?.label, "Reading the cockpit…");
  assert.match(h.trees["home"]?.[0]?.description ?? "", /^since \S+/);
  assert.equal(h.trees["inbox"]?.[0]?.label, "Reading the cockpit…");
  // an empty Decisions view would read as "nothing waiting" while the first read is still pending
  assert.equal(h.trees["decisions"]?.[0]?.label, "Reading the cockpit…");
  assert.equal(h.trees["decisions"]?.length, 1);
  await wb.refresh();
  assert.ok(!(h.trees["home"] ?? []).some((n) => n.id === "reading") && !(h.trees["inbox"] ?? []).some((n) => n.id === "reading-inbox"), "the answer replaces the reading line");
  assert.ok(!(h.trees["decisions"] ?? []).some((n) => n.id === "reading-decisions"), "the answer replaces the Decisions reading line");
});

// kton-review on #682 (6a5e65e2): the controller hands OpenTabs the session tree's folder first, then the remembered one.
test("review682: Open in a tab opens the chat window on the session tree's folder at the click, before the remembered one (in a browser)", async () => {
  const t = new FakeTransport() as unknown as Transport & Record<string, unknown>;
  t.sessionOpenAvailable = async () => true;
  t.sessionTake = async () => ({ ok: false, refusal: { code: "held", reason: "held for the test" } });
  t.sessionOpen = async () => ({ ok: false, refusal: { code: "x", reason: "not reached" } });
  t.sessionRelease = async () => ({ ok: true, value: null });
  const h = new FakeHost() as unknown as UiHost & Record<string, unknown>;
  const opened: string[] = [];
  h.sessionTab = () => ({}) as never;
  h.sessionChat = () => ({ openWindow: async (d: string) => { opened.push(d); }, watch: () => ({}) as never, handOff: () => undefined, released: () => undefined });
  // a browser opens the tab at the click; the desktop opens its window only after the module opened the session
  h.isWeb = () => true;
  const remembered = new Map([["s-a", "/old/lane-a"], ["s-b", "/old/lane-b"]]);
  (h as Record<string, unknown>)["sessionDirs"] = { get: (s: string) => remembered.get(s), set: (s: string, d: string) => void remembered.set(s, d) };
  const src = { surfaces: async () => SURFACES, dirs: () => new Map([["s-a", "/work/lane-a"]]) };
  const wb = new Workbench(t, h, queries, identity, { ...DEFAULT_CONFIG, surfaceSource: src }, new Scheduler(manualClock));
  const tabs = (wb as unknown as { tabs: { openTab(s: string, lane: string): Promise<void> } }).tabs;
  await tabs.openTab("s-a", "lane a");
  await tabs.openTab("s-b", "lane b");
  assert.deepEqual(opened, ["/work/lane-a", "/old/lane-b"], "the tree's folder first; the remembered one where the tree has none");
  wb.stop();
});

test("Open in a tab in a window that stopped answering: the controller hands OpenTabs the host's words for it, so the session goes back and no terminal tab opens", async () => {
  const t = new FakeTransport() as unknown as Transport & Record<string, unknown>;
  const calls: string[] = [];
  let who = "";
  t.sessionOpenAvailable = async () => true;
  t.sessionTake = async (node: string, as: string) => ((who = as), { ok: true, value: { take: "t1", node, by: who, since: "now" } });
  t.sessionOpen = async () => ({ ok: true, value: { id: "c0ffee", dir: "/work/lane-a", program: "agent", args: [] } });
  t.sessionHandover = async () => (calls.push("handover"), { ok: true, value: {} });
  t.sessionRelease = async () => (calls.push("release"), { ok: true, value: [] });
  const h = new FakeHost() as unknown as UiHost & Record<string, unknown>;
  h.sessionTab = () => (calls.push("terminal tab"), { pid: Promise.resolve(1), close: () => undefined, onClosed: () => undefined }) as never;
  h.isWeb = () => true;
  h.sessionChatHere = async () => { throw new Error("no answer"); };
  h.windowAnswers = async () => (calls.push("answers?"), false);
  h.endOwnChat = (id: string) => (calls.push(`end own ${id}`), undefined);
  h.endLateChat = (id: string, session: string) => void calls.push(`late? ${id} ${session}`);
  const wb = new Workbench(t, h, queries, identity, { ...DEFAULT_CONFIG, cockpit: { ...(DEFAULT_CONFIG as { cockpit?: object }).cockpit, cwd: "/work/lane-a" } as never }, new Scheduler(manualClock));
  await (wb as unknown as { tabs: { openTab(s: string, lane: string, dir?: string): Promise<void> } }).tabs.openTab("s-a", "lane a", "/work/lane-a");
  assert.deepEqual(calls, ["answers?", "end own c0ffee", "handover", "release", "late? c0ffee s-a"]);
  wb.stop();
});

test("a usual window that is cut off while it has the focus: the controller hands OpenTabs its answers, so nobody is there, and a running turn keeps its session; a window that is not asked is as before", async () => {
  const words = (answers: { present: boolean; since: number } | undefined) => {
    const h = new FakeHost() as unknown as UiHost & Record<string, unknown>;
    h.sessionTab = () => ({}) as never;
    h.answerPresence = () => answers;
    const t = new FakeTransport() as unknown as Transport & Record<string, unknown>;
    t.sessionOpenAvailable = async () => true;
    t.sessionOpen = async () => ({ ok: true, value: { id: "c0ffee", dir: "/work/lane-a", program: "agent", args: [] } });
    const wb = new Workbench(t, h, queries, identity, DEFAULT_CONFIG, new Scheduler(manualClock));
    const host = (wb as unknown as { tabs: { host: { presence(): { present: boolean; since: number }; keepTakeWhileAway?: boolean } } }).tabs.host;
    const got = { at: host.presence(), keep: host.keepTakeWhileAway };
    wb.stop();
    return got;
  };
  assert.deepEqual(words({ present: false, since: 5 }), { at: { present: false, since: 5 }, keep: true });
  const there = words({ present: true, since: 5 });
  assert.deepEqual([there.at.present, there.keep], [true, true]);
  const local = words(undefined);
  assert.deepEqual([local.at.present, local.keep], [true, false]);
});

test("what windows tell each other reaches OpenTabs from the host", () => {
  {
    const h = new FakeHost() as unknown as UiHost & Record<string, unknown>;
    h.sessionTab = () => ({}) as never;
    h.viewAway = (pid: number) => pid === 7;
    h.claimEnd = (pid: number) => pid === 8;
    const noticed: string[] = [];
    h.okNotice = (x: string) => void noticed.push(x);
    const t = new FakeTransport() as unknown as Transport & Record<string, unknown>;
    t.sessionOpenAvailable = async () => true;
    t.sessionOpen = async () => ({ ok: true, value: { id: "c0ffee", dir: "/work/lane-a", program: "agent", args: [] } });
    const wb = new Workbench(t, h, queries, identity, DEFAULT_CONFIG, new Scheduler(manualClock));
    const host = (wb as unknown as { tabs: { host: { viewAway?(p: number): boolean; claimEnd?(p: number): boolean } } }).tabs.host;
    const got = [host.viewAway?.(7), host.viewAway?.(8), host.claimEnd?.(7), host.claimEnd?.(8)];
    wb.stop();
    assert.deepEqual(got, [true, false, false, true]);
    (host as { notice?(x: string): void }).notice?.("said");
    assert.deepEqual(noticed, ["said"]);
  }
});

// kton-review on #682 (639abc10): the 30 s notice is for a dialog that is not open yet; a dialog the person keeps open for longer never gets it.
test("review682: a sign dialog open for more than 30 s gets no 'not answered' notice", async () => {
  const rc = recordingClock();
  const { h, wb } = await setup({ clickClock: rc.clock });
  let close!: () => void;
  h.signGate = new Promise<void>((r) => (close = r));
  h.confirmAnswer = true;
  const out = wb.chooseOption(P1, "a");
  for (let i = 0; i < 50 && h.dialogs.length === 0; i++) await new Promise((r) => setImmediate(r));
  assert.equal(h.dialogs.length, 1, "the dialog is open");
  for (const [k, x] of [...rc.timers]) if (x.ms === 30_000) { rc.timers.delete(k); x.fn(); }
  assert.deepEqual(h.errors, [], "no 'not answered' while the dialog is open");
  close();
  assert.equal(await out, "signed");
});

// kton-review on #682 (639abc10): an intent the check refuses is said, not only logged (signRefused).
test("review682: a decision intent the check refuses is said to the person", async () => {
  const { h, wb } = await setup({});
  assert.equal(await wb.onDecisionIntent({ msg: P1, title: "t" }, { kind: "sign", fields: { choice: 7 } }), "failed");
  assert.equal(h.dialogs.length, 0);
  assert.ok(h.errors.some((e) => /^Not signed: the intent was refused: /.test(e)), `errors: ${JSON.stringify(h.errors)}`);
});

/** Waits, turn by turn, until `ready` holds; fails naming `what` after `ms` ms, so a lost outcome fails the test instead of hanging the suite. */
async function waitFor(ready: () => boolean, what: string, ms = 5_000): Promise<void> {
  const end = Date.now() + ms;
  while (!ready()) {
    if (Date.now() > end) assert.fail(`${what} after ${ms / 1000} s`);
    await new Promise((r) => setImmediate(r));
  }
}

// kton-review on #705: the notice closes when the dialog shows; a click that ends without a dialog closes it and leaves no "Preparing…"
async function slowClick705() {
  const store = new Map<string, unknown>();
  const kept = { get: (k: string) => store.get(k), set: (k: string, v: unknown) => void store.set(k, v) };
  const t = new FakeTransport();
  let release!: () => void;
  const doctor = new Promise<void>((r) => (release = r));
  const rc = recordingClock();
  const { h, wb } = await setup({ clickClock: rc.clock, startup: { templates: new CachedRead<TemplateInfo[]>(kept, "slot"), background: t, key: async () => "k", doctorSettled: () => doctor } }, t);
  const fire = (ms: number) => { for (const [k, x] of [...rc.timers]) if (x.ms === ms) { rc.timers.delete(k); x.fn(); } };
  return { h, wb, release, fire };
}

test("the 30 s notice closes when the dialog shows, while the dialog is still open (kton-review on #705)", async () => {
  const { h, wb, release, fire } = await slowClick705();
  let open!: () => void;
  h.signGate = new Promise<void>((r) => (open = r));
  h.confirmAnswer = true;
  const out = wb.chooseOption(P1, "a");
  fire(30_000);
  assert.equal(h.notices.length, 1);
  release();
  await waitFor(() => h.dialogs.length > 0, "no sign dialog");
  assert.equal(h.notices[0]?.closed, true, "closed as the dialog opened, not when signing ended");
  open();
  assert.equal(await out, "signed");
});

test("a slow click that cannot sign: the notice closes, the refusal stays in the status bar (kton-review on #705)", async () => {
  const { h, wb, release, fire } = await slowClick705();
  (wb.packages as unknown as { decisionControlFor: () => unknown }).decisionControlFor = () => ({ package: "qa.review", name: "decides", template: "review-decides", kind: "decision" });
  h.confirmAnswer = true;
  const out = wb.chooseOption(P1, "a");
  fire(30_000);
  release();
  assert.equal(await out, "failed");
  assert.equal(h.notices[0]?.closed, true, "the notice closed when the click ended");
  assert.match(h.statusNow, /^Not signed: /, "the refusal stays");
});

test("a click that ends without a dialog or a refusal leaves no sticky 'Preparing…' (kton-review on #705)", async () => {
  const { h, wb, release } = await slowClick705();
  (wb.packages as unknown as { decisionControlFor: () => unknown }).decisionControlFor = () => { throw new Error("broken package"); };
  h.confirmAnswer = true;
  const out = wb.chooseOption(P1, "a").catch(() => "threw");
  release();
  await out;
  assert.notEqual(h.statusNow, "Preparing the sign dialog…");
});

test("a batch stored but refused after the store (a push that failed): a warning kept in the status bar, never only an info toast; the reason in the log", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, RANK_TPL];
  (t as unknown as { sayBatch: Transport["sayBatch"] }).sayBatch = async (reqs) => ({ ok: false, refusal: { code: "store", reason: "push to origin failed: no route", stored: reqs.map((_, i) => sha(String(i + 1))) } });
  const { h, wb } = await setup({}, t);
  h.confirmAnswer = true;
  const out = await wb.signBatchAct(rankControl, [rankItem(1, "a"), rankItem(2, "b")], "Rank 2");
  assert.equal(out.result, "signed");
  assert.match(h.outcomes.at(-1)?.text ?? "", /^Signed 2 claims.*stored although the cockpit then refused \(store: push to origin failed: no route\)/);
  assert.match(h.warns.at(-1) ?? "", /stored although the cockpit then refused \(store: push to origin failed: no route\)/);
  assert.ok(!h.infos.some((i) => /stored although the cockpit then refused/.test(i)), "not as an info toast");
  assert.equal(h.statusSticky.at(-1), true, "kept in the status bar until replaced");
  assert.ok(h.logs.some((l) => /refused after \(store: push to origin failed: no route\)/.test(l)), h.logs.filter((l) => l.includes("refused after")).join(" | "));
});

// --- threads@1 revision 5: the window reads the open threads, never every message ---

const TH = "https://kton.dev/v/threads/";
const HELPER = "9999888877776666";
/** a window whose threads package brings open, answers-since and thread (decisions@1 brings an open of its own) */
function openThreadsTransport(): FakeTransport {
  const t = new FakeTransport();
  t.queryList = [
    ...t.queryList,
    { name: "open", parameters: [], package: "decisions" },
    { name: "open", parameters: [], package: "threads" },
    { name: "answers-since", parameters: [], package: "threads" },
    { name: "thread", parameters: [], package: "threads" },
  ];
  return t;
}
const OPENS = (n: string, by: string, over: Record<string, string> = {}) => ({ msg: iri(n), kind: `${TH}opens`, thread: iri(n), area: "qa", title: `Thread ${n}`, text: "t", from: "someone", fromTier: "self", s: agentIri(by), when: ago(10 * H), ...over });
const POST = (n: string, root: string, by: string, over: Record<string, string> = {}) => ({ msg: iri(n), kind: `${TH}posts`, thread: iri(root), area: "qa", title: `Post ${n}`, text: "t", from: "helper", fromTier: "self", s: agentIri(by), when: ago(2 * H), ...over });
const SINCE_ROW = (n: string, root: string, by: string, over: Record<string, string> = {}) => ({ d: iri(n), answers: iri(root), from: "helper", fromTier: "self", s: agentIri(by), when: ago(2 * H), text: "t", area: "qa", thread: iri(root), kind: `${TH}posts`, ...over });

test("threads/open: a package that brings the open threads is read through them, never through its messages or answers; its rows are the Inbox and a thread page opens", async () => {
  const t = openThreadsTransport();
  t.answers["N threads/open"] = [POST("b", "a", HELPER, { title: "Newer post", when: ago(H) }), OPENS("a", HELPER, { title: "Root" })];
  // what messages would answer (a closed message among every message) is never asked for this package
  t.answers["N messages"] = [OPENS("c", HELPER, { title: "Closed long ago" })];
  const { h, wb } = await setup({}, t);
  const names = t.asked.map((q) => q.name);
  assert.ok(names.includes("threads/open"), "asked by its full name: decisions brings an open too");
  for (const n of ["messages", "answers", "threads/messages", "threads/answers", "decisions/open", "open"]) assert.ok(!names.includes(n), `${n} is not asked`);
  assert.deepEqual(openIn(h.trees["inbox"]).map((n) => (n as TreeNode).label), ["Newer post", "Root"]);
  assert.match(h.status.get("poll") ?? "", / · 2 open$/);
  wb.openThread(iri("a"));
  const html = h.panels.at(-1)?.html ?? "";
  assert.match(html, /<h1>Root<\/h1>/);
  assert.match(html, /No answer yet/, "an open row has no closes");
});

test("threads/answers-since: asked with ME (the window's key id) and SINCE (now minus SINCE_DAYS); its rows are the answers to your requests", async () => {
  const t = openThreadsTransport();
  t.answers["N threads/open"] = [POST("b", "a", HELPER, { title: "Here is how", postKind: "answer", answers: iri("a") }), OPENS("a", PKID, { title: "My question" })];
  t.answers["N answers-since"] = [
    SINCE_ROW("b", "a", HELPER),
    // a closes about the request ends the answer on it
    SINCE_ROW("c", "d", HELPER, { when: ago(3 * H) }),
    SINCE_ROW("e", "d", HELPER, { closes: iri("d"), kind: `${TH}closes`, when: ago(H) }),
    // a later answer of the window's own key on the thread ends what waited there; the own row itself waits for nobody
    SINCE_ROW("f1", "f", HELPER, { when: ago(3 * H) }),
    SINCE_ROW("f2", "f", PKID, { when: ago(H) }),
  ];
  const { h, wb } = await setup({}, t, PERSON_ONLY);
  const asked = t.asked.filter((q) => q.name === "answers-since");
  assert.equal(asked.length, 1, "one key: one ask");
  assert.deepEqual(asked[0]?.bindTerms?.["ME"], { type: "literal", value: PKID });
  const since = asked[0]?.bindTerms?.["SINCE"];
  assert.equal(since?.datatype, "http://www.w3.org/2001/XMLSchema#dateTime");
  assert.ok(Math.abs(Date.now() - Date.parse(since?.value ?? "") - SINCE_DAYS * 24 * H) < 60_000, `SINCE is ${SINCE_DAYS} days back: ${since?.value}`);
  const node = (h.trees["home"] ?? []).find((n) => n.id === "answers");
  assert.deepEqual(node?.children?.map((c) => c.label), ["Here is how"]);
  assert.equal(node?.description, "1");
  assert.match(node?.children?.[0]?.tooltip ?? "", /"My question"/);
  assert.deepEqual(node?.children?.[0]?.command, { id: "ktonWorkbench.openThread", args: [iri("b")] });
  wb.openThread(iri("b"));
  assert.match(h.panels.at(-1)?.html ?? "", /<h1>Here is how<\/h1>/);
  // both keys: one ask per key, each with its own ME
  const two = openThreadsTransport();
  await setup({}, two);
  assert.deepEqual(two.asked.filter((q) => q.name === "answers-since").map((q) => q.bindTerms?.["ME"]?.value).sort(), [AKID, PKID].sort());
});

/** setImmediate a few times: what the window asks after its poll has run */
const afterPoll = async () => { for (let i = 0; i < 10; i++) await new Promise((r) => setImmediate(r)); };

test("threads/answers-since is never waited for: the inbox and the packages are there while it runs, it takes one background place, and its rows are drawn when they come", async () => {
  const t = openThreadsTransport();
  t.answers["N threads/open"] = [OPENS("a", PKID, { title: "My question" }), OPENS("g", HELPER, { title: "Root" })];
  t.answers["N answers-since"] = [SINCE_ROW("b", "a", HELPER, { text: "Here is how" })];
  const ask = t.ask.bind(t);
  const held: Array<() => void> = [];
  const opts: unknown[] = [];
  t.ask = (async (req: AskRequest, o?: unknown) => {
    if (req.name === "answers-since") (opts.push(o), await new Promise<void>((go) => held.push(go)));
    // the request is the person key's
    if (req.name === "answers-since" && req.bindTerms?.["ME"]?.value !== PKID) return { ok: true, value: { query: "sparql", ref: "", raw: "", sparql: { rows: [] } } };
    return ask(req);
  }) as typeof t.ask;
  const { h, wb } = await setup({}, t);
  await afterPoll();
  assert.ok(openIn(h.trees["inbox"]).some((n) => (n as TreeNode).label === "Root"), "the inbox is shown");
  assert.match(h.status.get("poll") ?? "", /open$/);
  assert.equal(held.length, 1, "one key after the other, and no second reading beside the first");
  assert.deepEqual(opts, [{ background: true }]);
  const answers = () => (h.trees["home"] ?? []).find((n) => n.id === "answers")?.children?.map((c) => c.label) ?? [];
  assert.deepEqual(answers(), ["No answers waiting. Answers to requests you signed show here."]);
  await wb.refresh();
  await afterPoll();
  assert.equal(held.length, 1, "a reading due meanwhile waits for the running one");
  for (let i = 0; i < 2; i++) (held[i]?.(), await afterPoll());
  assert.deepEqual(answers(), ["Here is how (qa-decider)"], "drawn without another poll");
  assert.equal(held.length, 3, "the one due meanwhile follows");
  for (let i = 2; i < 4; i++) (held[i]?.(), await afterPoll());
  assert.equal(held.length, 4, "once, not for ever");
});

test("threads/answers-since that fails is not asked for the other key, nor at the next polls, but when the person refreshes; its answers come from the open threads meanwhile", async () => {
  const t = openThreadsTransport();
  t.answers["N threads/open"] = [POST("b", "a", HELPER, { title: "Here is how", postKind: "answer", answers: iri("a") }), OPENS("a", PKID, { title: "My question" })];
  const ask = t.ask.bind(t);
  let asks = 0;
  let broken = true;
  t.ask = (async (req: AskRequest) => {
    if (req.name === "answers-since" && (asks++, broken)) return { ok: false, refusal: { code: "timeout", reason: "the query ran longer than its timeout (30s)" } };
    return ask(req);
  }) as typeof t.ask;
  const { h, wb } = await setup({}, t);
  await afterPoll();
  const answers = () => (h.trees["home"] ?? []).find((n) => n.id === "answers")?.children?.map((c) => c.label) ?? [];
  assert.equal(asks, 1);
  assert.deepEqual(answers(), ["Here is how (qa-decider)"]);
  await wb.refresh();
  await afterPoll();
  assert.equal(asks, 1, "not at each poll");
  broken = false;
  void wb.refreshNow();
  await wb.refresh();
  await afterPoll();
  assert.ok(asks >= 3, `both keys after Refresh: ${asks}`);
  const n = asks;
  await wb.refresh();
  await afterPoll();
  assert.equal(asks, n + 2, "once it answered, every poll asks again");
});

test("threads/open fallback: a package without the open threads keeps its messages and answers and the window's own filter; a cut answer is one workbench problem, gone when whole", async () => {
  const t = new FakeTransport();
  t.truncated.add("N messages");
  const { h, wb } = await setup({}, t);
  assert.ok(t.asked.some((q) => q.name === "messages") && t.asked.some((q) => q.name === "answers"));
  assert.ok(!t.asked.some((q) => q.name?.endsWith("open") || q.name === "answers-since"));
  assert.deepEqual(openIn(h.trees["inbox"]).map((n) => (n as TreeNode).label), ["Check the notes"], "the answered message is left out by the window");
  const cut = wb.problems.visible().filter((p) => p.key.startsWith("cut:"));
  assert.deepEqual(cut.map((p) => [p.key, p.kind, p.message]), [["cut:threads:messages", "package", "threads: messages answered only its first 2 rows; newer ones are not shown"]]);
  assert.ok(t.asked.filter((q) => q.name === "messages").every((q) => q.limit === undefined), "the limit is not raised");
  t.truncated.clear();
  await wb.refresh();
  assert.equal(wb.problems.visible().filter((p) => p.key.startsWith("cut:")).length, 0, "cleared when whole");
});

test("threads/open: the Claim page of a thread root takes its closes from the thread's history (threads/thread), the package's answers are not read", async () => {
  const { FIND_QUERY } = await import("../src/ui/claim.js");
  const t = openThreadsTransport();
  t.answers[FIND_QUERY] = [FIND_ROW("a")];
  t.answers["N threads/open"] = [];
  const ask = t.ask.bind(t);
  const threadAsks: AskRequest[] = [];
  t.ask = async (req) => {
    if (req.name !== "thread") return ask(req);
    threadAsks.push(req);
    const rows = [{ c: iri("a"), kind: `${TH}opens`, from: "someone", when: "2026-12-08T09:00:00Z" }, { c: iri("c"), kind: `${TH}closes`, from: "closer-claims", when: "2026-12-09T09:00:00Z", outcome: "done" }];
    return { ok: true, value: { query: "sparql", ref: "", raw: "", sparql: { results: { head: { vars: ["c", "kind", "from", "when", "outcome"] }, results: { bindings: rows.map((r) => Object.fromEntries(Object.entries(r).map(([k, v]) => [k, { type: "literal", value: v }]))) } } } } } as Outcome<AskResult>;
  };
  const { h, wb } = await setup({}, t);
  await wb.openById("aaaaaaaa");
  assert.deepEqual(threadAsks.map((q) => q.bindTerms?.["THREAD"]), [{ type: "iri", value: iri("a") }]);
  assert.match(h.panels.at(-1)?.html ?? "", /data-testid="closed">Closed by closer-claims · 09\.12\./);
});

test("kton-review R1: your later reply (a question, not an answer) on the thread ends the waiting answer, on the new path as on the old", async () => {
  const rows = [
    POST("g", "a", PKID, { title: "Thanks, but what about X?", postKind: "question", when: ago(H) }),
    POST("b", "a", HELPER, { title: "Here is how", postKind: "answer", answers: iri("a"), when: ago(2 * H) }),
    OPENS("a", PKID, { title: "My question", when: ago(3 * H) }),
  ];
  const old = new FakeTransport(); old.answers["N messages"] = rows;
  const o = await setup({}, old, PERSON_ONLY);
  const oldNode = (o.h.trees["home"] ?? []).find((n) => n.id === "answers");
  const t = openThreadsTransport(); t.answers["N threads/open"] = rows; t.answers["N answers-since"] = [SINCE_ROW("b", "a", HELPER)];
  const { h } = await setup({}, t, PERSON_ONLY);
  const newNode = (h.trees["home"] ?? []).find((n) => n.id === "answers");
  assert.deepEqual(newNode?.children?.map((c) => c.label) ?? [], oldNode?.children?.map((c) => c.label) ?? [], "old and new path disagree");
});

test("kton-review R2: a Noted by your person key on the answer ends its wait, on the new path as on the old", () => {
  const k = { person: { keyId: PKID, keyName: "p" }, agent: { keyId: "", keyName: "" }, hintName: "" } as unknown as Parameters<typeof kr_wa>[1];
  const open = [
    { msg: iri("n"), kind: "https://kton.dev/v/lab/announces", answers: iri("b"), text: "noted", s: agentIri(PKID), when: ago(H), area: "qa" },
    POST("b", "a", HELPER, { title: "Here is how", postKind: "answer", answers: iri("a"), when: ago(2 * H) }),
    OPENS("a", PKID, { title: "My question", when: ago(3 * H) }),
  ];
  const oldW = kr_wa(open, k).map((w) => w.answer["title"]);
  const newW = kr_ws([SINCE_ROW("b", "a", HELPER)], "person", k, open).map((w) => w.answer["title"]);
  assert.deepEqual(newW, oldW, "old and new path disagree");
});

test("a message without a title (a reply post) is listed by its text's first line, cut at 80 characters; with neither, (no title)", () => {
  assert.equal(messageLabel({ title: "Release notes", text: "body" }), "Release notes");
  assert.equal(messageLabel({ title: "", text: "Agreed, merged it.\nDetails below" }), "Agreed, merged it.");
  assert.equal(messageLabel({ text: "  leading space\n" }), "leading space");
  const long = "x".repeat(100);
  assert.equal(messageLabel({ text: long }), `${"x".repeat(79)}…`);
  assert.equal(messageLabel({ text: long }).length, 80);
  assert.equal(messageLabel({ text: "y".repeat(80) }), "y".repeat(80), "kton-review 859: exactly 80 is not cut");
  assert.equal(messageLabel({ title: "  ", text: "" }), "(no title)");
  assert.equal(messageLabel({}), "(no title)");
});

test("the Inbox lists a reply post without a title by its text's first line, never as (no title)", async () => {
  const t = new FakeTransport();
  t.answers["N messages"] = [{ msg: M1, kind: "https://kton.dev/v/threads/posts", area: "qa", text: "Agreed, merged it.\nDetails below", from: "qa-requestor-claims", fromTier: "self", when: "2026-11-18T09:30:00Z" }];
  const { h } = await setup({}, t);
  const row = (h.trees["inbox"] ?? []).find((n) => n.id === `m:${M1}`);
  assert.equal(row?.label, "Agreed, merged it.", JSON.stringify(h.trees["inbox"]));
});

// DESIGN §6.10: only a clean success closes the sign dialog by itself; everything else stays until the person closes it
test("sign closes: a plain 'Signed …' asks the dialog to close; pending, stored but refused, unknown and failed never do", async () => {
  const { t, h, wb } = await setup();
  h.confirmAnswer = true;
  t.sayOutcomes = [{ ok: true, value: { claimId: sha("9"), confirmation: "registered" } }];
  assert.equal(await wb.onDecisionIntent({ msg: P1 }, decisionIntent("b")), "signed");
  assert.deepEqual([h.outcomes.at(-1)?.text, h.outcomes.at(-1)?.close], [`Signed ${sha("9")}`, true], "clean success: close");
  t.sayOutcomes = [{ ok: true, value: { claimId: sha("8"), confirmation: "registered", pending: { code: "store.busy", reason: "the next write commits it" } } }];
  assert.equal(await wb.onDecisionIntent({ msg: P1 }, decisionIntent("b")), "signed");
  assert.match(h.outcomes.at(-1)?.text ?? "", /not yet committed/);
  assert.equal(h.outcomes.at(-1)?.close, undefined, "pending: stays open");
  t.sayOutcomes = [{ ok: false, refusal: { code: "store", reason: "push to origin failed", stored: [sha("7")] } }];
  assert.equal(await wb.onDecisionIntent({ msg: P1 }, decisionIntent("b")), "signed");
  assert.match(h.outcomes.at(-1)?.text ?? "", /stored although the cockpit then refused/);
  assert.equal(h.outcomes.at(-1)?.ok, true);
  assert.equal(h.outcomes.at(-1)?.close, undefined, "stored but refused after: stays open");
  t.sayOutcomes = [{ ok: false, refusal: { code: "store", reason: "refused: store" } }];
  assert.equal(await wb.onDecisionIntent({ msg: P1 }, decisionIntent("b")), "failed");
  assert.match(h.outcomes.at(-1)?.text ?? "", /^Unknown whether signed/);
  assert.equal(h.outcomes.at(-1)?.close, undefined, "unknown: stays open");
  t.sayOutcomes = [{ ok: false, refusal: { code: "argument", reason: "bad subject" } }];
  assert.equal(await wb.onDecisionIntent({ msg: P1 }, decisionIntent("b")), "failed");
  assert.match(h.outcomes.at(-1)?.text ?? "", /^Not signed/);
  assert.equal(h.outcomes.at(-1)?.close, undefined, "failed: stays open");
  assert.equal(h.outcomes.filter((o) => o.close).length, 1, "close was asked once, for the clean success");
});

test("sign closes: a batch fully signed asks the dialog to close; one stored but refused after, pending or stopped does not", async () => {
  const t = new FakeTransport();
  t.templateList = [...TEMPLATES, RANK_TPL];
  let mode: "plain" | "pending" | "stored" | "stopped" = "plain";
  (t as unknown as { sayBatch: Transport["sayBatch"] }).sayBatch = (async (reqs: readonly unknown[]) => {
    if (mode === "stored") return { ok: false, refusal: { code: "store", reason: "push to origin failed: no route", stored: reqs.map((_, i) => sha(String(i + 1))) } };
    if (mode === "stopped") return { ok: false, refusal: { code: "argument", reason: "claim 2 is wrong", refused: [1] } };
    return { ok: true, value: { claims: reqs.map((_, i) => ({ claimId: sha(String(i + 1)), confirmation: "x", ...(mode === "pending" && i === 0 ? { pending: { code: "store.busy", reason: "busy" } } : {}) })) } };
  }) as unknown as Transport["sayBatch"];
  const { h, wb } = await setup({}, t);
  h.confirmAnswer = true;
  const items = [rankItem(1, "a"), rankItem(2, "b")];
  assert.equal((await wb.signBatchAct(rankControl, items, "Rank 2")).result, "signed");
  assert.match(h.outcomes.at(-1)?.text ?? "", /^Signed 2 claims: /);
  assert.equal(h.outcomes.at(-1)?.close, true, "fully signed: close");
  mode = "pending";
  assert.equal((await wb.signBatchAct(rankControl, items, "Rank 2")).result, "signed");
  assert.match(h.outcomes.at(-1)?.text ?? "", /not yet committed/);
  assert.equal(h.outcomes.at(-1)?.close, undefined, "pending: stays open");
  mode = "stored";
  assert.equal((await wb.signBatchAct(rankControl, items, "Rank 2")).result, "signed");
  assert.match(h.outcomes.at(-1)?.text ?? "", /stored although the cockpit then refused/);
  assert.equal(h.outcomes.at(-1)?.close, undefined, "stored but refused after: stays open");
  mode = "stopped";
  await wb.signBatchAct(rankControl, items, "Rank 2");
  assert.equal(h.outcomes.at(-1)?.ok, false);
  assert.equal(h.outcomes.at(-1)?.close, undefined, "stopped: stays open");
});

test("threads/open cut at the cockpit's limit: a workbench problem says the older open messages are not shown, and it goes when the answer is whole", async () => {
  const t = openThreadsTransport();
  t.answers["N threads/open"] = [POST("b", "a", HELPER, { title: "Newer post", when: ago(H) }), OPENS("a", HELPER, { title: "Root" })];
  t.truncated.add("N threads/open");
  const { t: tt, wb } = await setup({}, t);
  const cut = wb.problems.visible().find((p) => p.key === "cut:threads:open");
  assert.ok(cut, wb.problems.visible().map((p) => `${p.key}: ${p.message}`).join(" | "));
  assert.equal(cut?.message, "threads: open answered only its first 2 rows; older ones are not shown");
  tt.truncated.clear();
  await wb.refresh();
  assert.ok(!wb.problems.visible().some((p) => p.key === "cut:threads:open"), "a whole answer clears it");
});

test("kton.briefing.key: with a package read through its open threads, the Archive asks messages and answers when its page opens, and a closed thread opens as ended", async () => {
  const t = openThreadsTransport();
  t.queryList = [...t.queryList.filter((q) => q.name !== "messages" && q.name !== "answers"), { name: "messages", parameters: [], package: "threads" }, { name: "answers", parameters: [], package: "threads" }];
  t.answers["N threads/open"] = [OPENS("a", HELPER, { title: "Still open" })];
  t.answers["N messages"] = [OPENS("a", HELPER, { title: "Still open" }), OPENS("c", HELPER, { title: "Closed long ago", when: ago(90 * H) }), OPENS("e", HELPER, { title: "Taken back", type: `${TH}withdraws` })];
  t.answers["N answers"] = [{ d: iri("4"), answers: iri("c"), outcome: "it is done", s: agentIri(HELPER), by: "helper", byTier: "self", when: ago(80 * H) }];
  const { h, wb } = await setup({ briefingKey: "00112233445566ff" }, t);
  const names = () => t.asked.map((q) => q.name);
  assert.ok(!names().includes("messages"), "not asked on the poll");
  wb.openThread(iri("c"));
  assert.match(h.errors.at(-1) ?? "", /no longer in the feed/, "not known before the page is open");
  await wb.openArchiveMessages();
  assert.ok(names().includes("messages") && names().includes("answers"));
  const p = h.panels.at(-1);
  assert.deepEqual([...(p?.html ?? "").matchAll(/data-open="[^"]*">([^<]*)<\/a><\/td><td>[^<]*<\/td><td>([^<]*)</g)].map((m) => [m[1], m[2]]), [["Still open", "open"], ["Closed long ago", "closed"]]);
  assert.ok(!/only the newest/.test(p?.html ?? ""));
  p?.onMessage?.({ kind: "open", id: iri("c") });
  assert.match(h.panels.at(-1)?.html ?? "", /Ended · it is done/);
  assert.ok(!/data-testid="answer-form"/.test(h.panels.at(-1)?.html ?? ""), "an ended thread takes no reply");
  await wb.refresh();
  assert.equal((h.trees["home"] ?? []).some((n) => n.id === "inbox"), false);
  t.truncated.add("N messages");
  await wb.openArchiveMessages();
  assert.match(h.panels.at(-1)?.html ?? "", /gave only the newest 2; older ones are not listed/);
  t.askError = new Error("no cockpit");
  const n = h.panels.length;
  await wb.openArchiveMessages();
  assert.match(h.errors.at(-1) ?? "", /could not be read: .*no cockpit/);
  assert.equal(h.panels.length, n, "no page with half a list");
});

test("kton.briefing.key: To me holds the answers to this window's own requests too; the Messages page keeps to the window's areas; a closing read twice shows once", async () => {
  const t = openThreadsTransport();
  t.queryList = [...t.queryList.filter((q) => q.name !== "messages" && q.name !== "answers"), { name: "messages", parameters: [], package: "threads" }, { name: "answers", parameters: [], package: "threads" }];
  const mine = OPENS("a", PKID, { title: "My question" });
  const reply = POST("b", "a", HELPER, { title: "Here is how", postKind: "answer", answers: iri("a") });
  const other = OPENS("c", HELPER, { title: "Another area", area: "ops" });
  t.answers["N threads/open"] = [reply, mine, other];
  // d is closed at its root, so its post e is too; of the open thread a only the post 5 is closed
  t.answers["N messages"] = [reply, mine, other, OPENS("d", HELPER, { title: "Ended" }), POST("e", "d", HELPER, { title: "Post in the ended" }), POST("5", "a", HELPER, { title: "Ended alone" })];
  // the answer 6 is in no list of messages yet
  t.answers["N answers-since"] = [SINCE_ROW("b", "a", HELPER), SINCE_ROW("6", "7", HELPER, { title: "Only since" })];
  t.answers["N answers"] = [{ d: iri("4"), answers: iri("d"), outcome: "done", s: agentIri(HELPER), by: "helper", byTier: "self" }, { d: iri("8"), answers: iri("5"), outcome: "done", s: agentIri(HELPER), by: "helper", byTier: "self" }];
  const { h, wb } = await setup({ briefingKey: "00112233445566ff", inboxAreas: ["qa"] }, t, PERSON_ONLY);
  await wb.openArchiveMessages();
  const rows = [...(h.panels.at(-1)?.html ?? "").matchAll(/data-first="(.)"><td><a href="#open" data-open="([^"]*)">[^<]*<\/a><\/td><td>[^<]*<\/td><td>([^<]*)</g)].map((m) => [m[2], m[1], m[3]]);
  assert.deepEqual(rows.sort(), [["5", "0", "closed"], ["6", "1", "open"], ["a", "0", "open"], ["b", "1", "open"], ["d", "0", "closed"], ["e", "0", "closed"]].map(([n, ...r]) => [iri(n as string), ...r]).sort());
  // the same closing from the poll and from the Archive's read
  (wb as unknown as { answers: unknown[] }).answers = [...(t.answers["N answers"] ?? [])];
  wb.openThread(iri("d"));
  assert.equal((h.panels.at(-1)?.html.match(/data-testid="answer"/g) ?? []).length, 1);
});

test("after a reload: a view's tab waits for the first good poll, is filled once, and one that comes back later is filled at once", async () => {
  const t = new FakeTransport();
  const { h, wb } = await setup({}, t);
  const asked: string[] = [];
  (wb.packages as unknown as { restoreView: (k: string) => Promise<void> }).restoreView = async (k) => void asked.push(k);
  h.restored = ["composition:a/ui/v.json"];
  await wb.refresh();
  await wb.refresh();
  assert.deepEqual(asked, ["composition:a/ui/v.json"], "once");
  h.restored = ["composition:b/ui/v.json"];
  await wb.restoreViews();
  assert.deepEqual(asked.at(-1), "composition:b/ui/v.json");
  wb.stop();
  h.restored = ["composition:c/ui/v.json"];
  await wb.restoreViews();
  assert.deepEqual([asked.length, h.restored.length], [2, 1], "a stopped workbench leaves it for the next one");
  const down = new FakeTransport();
  down.askError = new Error("no cockpit");
  const bad = await setup({}, down);
  bad.h.restored = ["composition:a/ui/v.json"];
  await bad.wb.restoreViews();
  assert.equal(bad.h.restored.length, 1, "no good poll yet: the tab waits");
});

test("events: with events live from the start, the first claims a source brings are listed as incoming", async () => {
  const t = new FakeTransport();
  const ask = t.ask.bind(t);
  const held = [{ kind: "claim", id: "sha256:" + "1".repeat(64), registry: "team" }];
  t.ask = (async (req: { query?: string; cursor?: string }) =>
    req.query === "feed" ? { ok: true, value: { query: "feed", ref: "", raw: "", feed: { records: held.slice(Number(req.cursor || 0)), cursor: String(held.length) } } } : ask(req as never)) as typeof t.ask;
  const { wb, ev } = await withEvents(true, t);
  for (let i = 0; i < 5; i++) await new Promise((r) => setImmediate(r));
  held.push({ kind: "claim", id: "sha256:" + "2".repeat(64), registry: "team" });
  ev.pulled("team");
  for (let i = 0; i < 5; i++) await new Promise((r) => setImmediate(r));
  assert.deepEqual(wb.packages.incoming.entries.map((e) => e.id), ["sha256:" + "2".repeat(64)]);
  wb.stop();
});

test("events: with events live from the start, a pull failure from before the start goes once a later pull was good (no event says so)", async () => {
  const t = new FakeTransport();
  let pull: Record<string, unknown> = { ok: false, at: "2026-12-10T08:00:00Z", error: "no route to host" };
  (t as unknown as { federationList: () => Promise<unknown> }).federationList = async () => ({ ok: true, value: [{ name: "team", kind: "git", pull }] });
  (t as unknown as { federationServed: () => Promise<boolean> }).federationServed = async () => true;
  const { h, wb, rc } = await withEvents(true, t);
  for (let i = 0; i < 5; i++) await new Promise((r) => setImmediate(r));
  assert.match(h.status.get("transport") ?? "", /./, "the failure is shown");
  pull = { ok: true, at: "2026-12-10T08:00:05Z" };
  (wb as unknown as { transportAt: number }).transportAt = 0; // more than two minutes later
  await tick(rc);
  assert.equal(h.status.get("transport") ?? "", "", "the failure is over");
  wb.stop();
});

test("the side bar's wait for another machine shows in the window's closable notice", () => {
  const h = new FakeHost();
  (h as unknown as { sideBar: unknown }).sideBar = new Proxy({}, { get: () => () => undefined });
  const wb = new Workbench(new FakeTransport(), h, queries, identity, DEFAULT_CONFIG, new Scheduler(manualClock));
  const d = (wb as unknown as { sideBar: { d: { waitNotice?(text: string): { close(): void } } } }).sideBar.d;
  const n = d.waitNotice?.("waiting");
  assert.deepEqual(h.notices, [{ text: "waiting", closed: false }]);
  n?.close();
  assert.equal(h.notices[0]?.closed, true);
});

test("the decider of a proposal is named where the claims this window read name that key, the key in the tooltip; two names, or none: the key", async () => {
  const { FIND_QUERY } = await import("../src/ui/claim.js");
  const K = "ffff444455556666";
  const by = (n: string, from: string) => ({ msg: iri(n), kind: "https://kton.dev/v/threads/opens", area: "qa", title: "m", text: "t", from, fromTier: "self", s: agentIri(K), when: "2026-11-18T09:00:00Z" });
  for (const [what, messages, shown] of [
    ["one name", [by("c", "<lead>"), by("d", "<lead>")], `<b title="key ${K}">&lt;lead&gt;</b>`],
    ["two names", [by("c", "lead"), by("d", "other")], `<span class="mono">${K}</span>`],
    ["nobody's claim", [], `<span class="mono">${K}</span>`],
    ["another key of that name", [by("c", "lead"), { ...by("d", "lead"), s: agentIri(HELPER), fromTier: "leads" }], `<span class="mono">${K}</span>`],
  ] as const) {
    const t = new FakeTransport();
    t.answers["N proposals"] = [{ msg: iri("a"), area: "qa", title: "T", text: "t", why: "w", options: OPTIONS, from: "x", fromTier: "self", when: "2026-11-18T10:00:00Z", decider: agentIri(K) }];
    t.answers["N decides"] = [];
    t.answers["N messages"] = [...messages];
    t.answers[FIND_QUERY] = [FIND_ROW("a", { title: "T" })];
    const { h, wb } = await setup({}, t);
    await wb.openClaim(FIND_ROW("a", { title: "T" }));
    assert.ok(h.panels.at(-1)?.html.includes(`This is for ${shown} to decide.`), what);
    wb.stop();
  }
  // the page of a proposal this window decides: a record that is no decision names the decider too
  const t = new FakeTransport();
  t.answers["N proposals"] = [{ msg: iri("a"), area: "qa", title: "T", text: "t", why: "w", options: OPTIONS, from: "x", fromTier: "self", when: "2026-11-18T10:00:00Z", decider: PKID }];
  t.answers["N decides"] = [{ d: iri("8"), answers: iri("a"), outcome: "https://schema.org/AcceptAction", choice: "b", s: agentIri("9999444455556666"), by: "some-agent", byTier: "agent", when: "2026-11-18T11:00:00Z" }];
  t.answers["N messages"] = [{ ...by("c", "the-person"), s: agentIri(PKID) }];
  t.answers["N answers"] = [];
  const { h, wb } = await setup({}, t);
  wb.openDecision(iri("a"));
  assert.match(h.panels.at(-1)?.html ?? "", /some-agent is not a person key, and not the-person or a key linked to it\./);
  assert.ok(h.panels.at(-1)?.html.includes(`not withdrawn; the-person = key ${PKID}"`), "its key in the tooltip");
});

test("threads/answers-since: an answer on a thread that was closed waits no more at the next poll, also while answers-since still runs or answers from before", async () => {
  const t = openThreadsTransport();
  const open = [OPENS("a", PKID, { title: "My question" }), OPENS("c", PKID, { title: "Another" })];
  const before = [SINCE_ROW("b", "a", HELPER, { text: "Here is how" }), SINCE_ROW("d", "c", HELPER, { text: "Still open" })];
  t.answers["N threads/open"] = open;
  const ask = t.ask.bind(t);
  let hold = false;
  let rows: Array<Record<string, string>> = before;
  const held: Array<() => void> = [];
  t.ask = (async (req: AskRequest) => {
    if (req.name !== "answers-since") return ask(req);
    const mine = req.bindTerms?.["ME"]?.value === PKID ? rows : [];
    if (hold) await new Promise<void>((go) => held.push(go));
    return { ok: true, value: { query: "sparql", ref: "", raw: "", sparql: { rows: mine } } };
  }) as typeof t.ask;
  const { h, wb } = await setup({}, t);
  const answers = () => (h.trees["home"] ?? []).find((n) => n.id === "answers")?.children?.map((c) => c.label) ?? [];
  await afterPoll();
  assert.equal(answers().length, 2);
  hold = true;
  await wb.refresh(); // a reading from before the close starts
  await afterPoll();
  t.answers["N threads/open"] = open.slice(1);
  rows = [...before, SINCE_ROW("e", "a", PKID, { closes: iri("a"), kind: `${TH}closes`, when: ago(1000) })];
  await wb.refresh();
  await afterPoll();
  assert.deepEqual(answers(), ["Still open (qa-decider)"], "at the poll that no longer finds it open");
  for (let i = 0; i < 4; i++) {
    held[i]?.();
    await afterPoll();
    assert.deepEqual(answers(), ["Still open (qa-decider)"], `after answer ${i + 1}`);
  }
  assert.equal(held.length, 4);
});

test("threads/answers-since: an old thread the open list no longer reaches (it is cut at its limit) keeps its waiting answer with the next answers-since", async () => {
  const t = openThreadsTransport();
  t.answers["N threads/open"] = [OPENS("c", HELPER, { title: "Newer" }), OPENS("a", PKID, { title: "My question" })];
  t.answers["N answers-since"] = [SINCE_ROW("b", "a", HELPER, { text: "Here is how" })];
  const { h, wb } = await setup({}, t, PERSON_ONLY);
  await afterPoll();
  const answers = () => (h.trees["home"] ?? []).find((n) => n.id === "answers")?.children?.map((c) => c.label) ?? [];
  assert.deepEqual(answers(), ["Here is how"]);
  t.answers["N threads/open"] = [OPENS("c", HELPER, { title: "Newer" })];
  await wb.refresh();
  await afterPoll();
  assert.deepEqual(answers(), ["Here is how"], "no closes came with it: it still waits");
});
