// ADR-035: the shell reads decisions, messages and their answers through the packages the cockpit admits, by the
// names those packages declare (queries by name, the decision control by its kind), never by a name of its own. A
// window without them says so in one line where the view would be.
import { test } from "node:test";
import assert from "node:assert/strict";
import { cpSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { PackagesArea, type ActPath, type CompositionUi } from "../src/composition/area.js";
import type { Transport } from "../src/transport/port.js";
import { Workbench, DEFAULT_CONFIG } from "../src/ui/controller.js";
import { Scheduler, type Clock } from "../src/poll.js";
import type { AskRequest, Outcome, QueryInfo, SayRequest, SayResult, TemplateInfo } from "../src/transport/port.js";
import type { TreeNode, UiHost } from "../src/ui/host.js";
import type { WindowIdentity } from "../src/identity.js";
import type { UiListing } from "../src/packages/listing.js";
import { listed, PKGS, reader, type Fixture } from "./pkg-helpers.js";

const SUBJECT = { kind: "claim" as const, iri: `https://kton.dev/o/${"1".repeat(64)}`, id: `sha256:${"1".repeat(64)}`, claim: `sha256:${"1".repeat(64)}` };

/** hostile/good (one review view, one control of kind decision, `approve`, signing `approves`), with files added in a copy */
function goodWith(files: Record<string, unknown>): Fixture {
  const dir = mkdtempSync(join(tmpdir(), "neutral-"));
  cpSync(join(PKGS, "hostile", "good"), dir, { recursive: true });
  for (const [p, v] of Object.entries(files)) writeFileSync(join(dir, p), JSON.stringify(v));
  try {
    return listed(dir, "hostile-good");
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

function area(fx: Fixture, queries: Array<{ name: string; package?: string }> = []): PackagesArea {
  const t = {
    uiList: async () => ({ ok: true, value: { packages: [fx.pkg] } as UiListing }),
    uiCat: async (pkg: string, h: string) => reader(fx)(pkg, h),
    list: async () => ({ ok: true, value: { templates: [], queries: queries.map((q) => ({ parameters: [], ...q })), workflows: [] } }),
  } as unknown as Transport;
  const ui: CompositionUi = {
    showComposition: () => ({ post: () => undefined, urls: new Map() }),
    showLeaf: () => ({ post: () => undefined }),
    closePanel: () => undefined,
    markStale: () => undefined,
    openPanels: () => [],
    info: () => undefined,
    error: () => undefined,
    log: () => undefined,
  };
  const path: ActPath = { act: async () => "signed", open: async () => "opened", identityName: () => "qa-decider" };
  return new PackagesArea(t, ui, path);
}

const DECISION = (template: string) => ({ kind: "decision", about: "subject.claim", say: { template } });
const RECORD = (template: string) => ({ kind: "record", about: "subject.claim", say: { template } });

const APPROVES = "https://kton.dev/v/approves";
const REVIEW = (when: Record<string, string>, control?: string) => ({ slot: "review-view", label: "Review", when, viewer: "table", query: "items", ...(control ? { control } : {}) });

test("ADR-035 §5 (1): a review view takes over a claim's decision only when it names its control and its when.type is the claim's type", async () => {
  const typed = area(goodWith({ "ui/review.json": REVIEW({ kind: "claim", type: APPROVES }, "approve") }));
  await typed.refresh();
  assert.deepEqual([typed.decisionControlFor({ ...SUBJECT, type: APPROVES })?.package, typed.decisionControlFor({ ...SUBJECT, type: APPROVES })?.name], ["hostile-good", "approve"]);
  assert.equal(typed.decisionControlFor({ ...SUBJECT, type: "https://kton.dev/v/decisions/proposes" }), undefined, "another type: the entry does not apply");
  assert.equal(typed.decisionControlFor(SUBJECT), undefined, "a claim with no type is taken over by nobody");
  const untyped = area(goodWith({}));
  await untyped.refresh();
  assert.equal(untyped.decisionControlFor({ ...SUBJECT, type: APPROVES }), undefined, "a when with no type shows the claim, never takes over its decision");
  const unnamed = area(goodWith({ "ui/review.json": REVIEW({ kind: "claim", type: APPROVES }) }));
  await unnamed.refresh();
  assert.equal(unnamed.decisionControlFor({ ...SUBJECT, type: APPROVES }), undefined, "an entry that names no control takes over nothing");
});

test("ADR-035 §5 (2): the controls of kind decision whose template declares answers; several in one package are no refusal", async () => {
  const a = area(goodWith({
    "templates/approves.json": { name: "approves", target: "claim", predicate: APPROVES, answers: "proposes", fields: {} },
    "templates/notes.json": { name: "notes", target: "claim", predicate: "https://kton.dev/v/notes", fields: {} },
    "controls/second.json": DECISION("notes"),
    "controls/withdraw.json": RECORD("approves"),
  }));
  await a.refresh();
  assert.equal(a.templateAnswers("hostile-good", "approves"), "proposes");
  assert.equal(a.templateAnswers("hostile-good", "notes"), undefined);
  assert.deepEqual(a.answeringControls("proposes").map((c) => c.name), ["approve"], "the record control and the decision control of another template are left out");
  assert.deepEqual(a.controlsOf("hostile-good", "decision").map((c) => c.name), ["approve", "second"]);
  assert.deepEqual(a.templateOfType(APPROVES), { package: "hostile-good", name: "approves" });
  assert.equal(a.templateOfType(undefined), undefined);
});

test("ADR-035: the providers of a query name are the admitted packages that bring it; several are asked qualified, one plainly", async () => {
  const a = area(goodWith({}), [{ name: "messages", package: "threads" }, { name: "messages", package: "old-messages" }, { name: "proposals", package: "decisions" }]);
  assert.equal(a.queryProviders("messages"), undefined, "before the packages are read nothing is known");
  await a.refresh();
  assert.deepEqual(a.queryProviders("messages"), ["old-messages", "threads"]);
  assert.deepEqual(a.queryProviders("proposals"), ["decisions"]);
  assert.deepEqual(a.queryProviders("items"), ["hostile-good"], "a package read through ui list brings its own queries");
  assert.deepEqual(a.queryProviders("answers"), []);
  assert.equal(a.queryNameFor("threads", "messages"), "threads/messages");
  assert.equal(a.queryNameFor("decisions", "proposals"), "proposals");
});

// ---- the controller: the inbox's queries from whichever admitted packages bring them


const HEX = (c: string) => c.repeat(64);
const iri = (c: string) => `https://kton.dev/o/${HEX(c)}`;
const PKID = "1111222233334444";
const AKID = "aaaabbbbccccdddd";
const identity: WindowIdentity = { hintName: "qa-decider", person: { role: "person", keyName: "qa-decider", keyId: PKID }, agent: { role: "agent", keyName: "qa-decider-agent", keyId: AKID } };
const manualClock: Clock = { now: () => 0, setTimeout: () => 0, clearTimeout: () => undefined };
const OPTIONS = JSON.stringify([{ id: "a", label: "Build 39", consequence: "tested" }, { id: "b", label: "Build 41", consequence: "untested" }]);
const NEUTRAL: QueryInfo[] = [
  { name: "proposals", parameters: [], package: "decisions" },
  { name: "decides", parameters: [], package: "decisions" },
  { name: "messages", parameters: [], package: "threads" },
  { name: "answers", parameters: [], package: "threads" },
];

/** a cockpit that answers named queries from `rows` (by the name asked), lists `queries` and `templates`, and admits `packages` */
function neutralCockpit(o: { queries?: QueryInfo[]; rows?: Record<string, Array<Record<string, string>>>; templates?: TemplateInfo[]; packages?: Fixture[] } = {}) {
  const state = { asked: [] as string[], says: [] as SayRequest[], rows: o.rows ?? {}, queries: o.queries ?? NEUTRAL, templates: o.templates ?? [], packages: o.packages ?? [] };
  const no = (): never => {
    throw new Error("not used");
  };
  const t = {
    ask: async (req: AskRequest) => {
      if (req.name !== undefined) state.asked.push(req.name);
      return { ok: true, value: { query: "sparql", ref: "", raw: "", sparql: { rows: (req.name !== undefined ? state.rows[req.name] : undefined) ?? [] } } };
    },
    say: async (req: SayRequest): Promise<Outcome<SayResult>> => {
      state.says.push(req);
      return { ok: true, value: { claimId: `sha256:${HEX("9")}`, confirmation: "registered" } };
    },
    templates: async () => ({ ok: true, value: state.templates.map((x) => ({ hash: `sha256:${HEX("e")}`, ...(x.package !== undefined ? { revision: `sha256:${HEX("f")}` } : {}), ...x })) }),
    list: async () => ({ ok: true, value: { templates: state.templates, queries: state.queries, workflows: [] } }),
    uiList: async () => ({ ok: true, value: { packages: state.packages.map((f) => f.pkg) } as UiListing }),
    uiCat: (pkg: string, h: string) => reader(...state.packages)(pkg, h),
    publish: no, workflowRun: no, install: no, doctor: no, version: no, federationList: no, trustList: no, configGet: no, indexStatus: no, indexRegistries: no, graph: no,
  } as unknown as Transport;
  return { t, state };
}

function neutralHost() {
  const h = {
    trees: {} as Record<string, readonly TreeNode[]>,
    status: new Map<string, string>(),
    tips: new Map<string, string | undefined>(),
    commands: new Map<string, string | undefined>(),
    tones: new Map<string, string | undefined>(),
    panels: [] as Array<{ key: string; html: string; onMessage?: (m: unknown) => void }>,
    dialogs: [] as Array<{ title: string; detail: string }>,
    errors: [] as string[],
    confirm: true,
  };
  const host: UiHost = {
    showComposition: () => ({ post: () => undefined, urls: new Map() }),
    showLeaf: () => ({ post: () => undefined }),
    setStatus: (id, text, tip, command, tone) => void (h.status.set(id, text), h.tips.set(id, tip), h.commands.set(id, command), h.tones.set(id, tone)),
    setTree: (view, nodes) => void (h.trees[view] = nodes),
    showPanel: (key, _t, html, onMessage) => void h.panels.push(onMessage ? { key, html, onMessage } : { key, html }),
    openPanels: () => [],
    signDialog: async (_id, title, detail) => (h.dialogs.push({ title, detail }), h.confirm),
    signOutcome: () => undefined,
    closePanel: () => undefined,
    pick: async () => undefined,
    input: async () => undefined,
    info: () => undefined,
    error: (x) => void h.errors.push(x),
    log: () => undefined,
    runExternal: async () => false,
  };
  return { h, host };
}

async function neutralWindow(c: ReturnType<typeof neutralCockpit>, personTiers: string[] = []) {
  const { h, host } = neutralHost();
  const wb = new Workbench(c.t, host, new Map(), identity, { ...DEFAULT_CONFIG, personTiers, lockRetry: { attempts: 1, delayMs: 1 } }, new Scheduler(manualClock));
  await wb.start();
  await wb.refresh();
  return { h, wb };
}

test("ADR-035: a window whose admitted packages bring none of the inbox's queries says why in the Inbox only; Home leaves out what it cannot show", async () => {
  const c = neutralCockpit({ queries: [] });
  const { h } = await neutralWindow(c);
  assert.deepEqual(c.state.asked, [], "nothing is asked of a package that is not there");
  const inbox = h.trees["inbox"] ?? [];
  assert.equal(inbox.length, 1);
  assert.equal(inbox[0]?.label, "Messages can't be shown in this window: no admitted package brings the messages and answers queries. Once one is admitted, your messages appear here.");
  const home = (h.trees["home"] ?? []).map((n) => n.id);
  for (const id of ["decisions", "answers", "inbox", "areas"]) assert.ok(!home.includes(id), `${id} is left out of Home, not counted or marked`);
  assert.equal(h.status.get("decisions"), "Decisions: not available here", "the decisions item is the one place that says why for decisions: no count");
  assert.equal(h.tips.get("decisions"), "Decisions can't be shown in this window: no admitted package brings the decisions queries. Once one is admitted, they appear in Home.");
  assert.equal(h.commands.get("decisions"), undefined, "no link");
  assert.equal(h.tones.get("decisions"), undefined, "muted: no warning colour");
  assert.doesNotMatch(h.status.get("poll") ?? "", /open|not read/, "the poll item counts no messages it cannot show");
});

test("ADR-035: one query missing is named alone; the other view reads as before, with Home's wording", async () => {
  const c = neutralCockpit({
    queries: NEUTRAL.filter((q) => q.name !== "answers"),
    rows: { proposals: [{ msg: iri("1"), thread: iri("5"), area: "qa", title: "Which build?", text: "t", why: "w", options: OPTIONS, from: "qa-requestor-claims", fromTier: "self", when: "2026-12-15T10:00:00Z" }] },
  });
  const { h } = await neutralWindow(c);
  assert.equal((h.trees["inbox"] ?? [])[0]?.label, "Messages can't be shown in this window: no admitted package brings the answers query. Once one is admitted, your messages appear here.");
  assert.equal(h.status.get("decisions"), "1 unread decision");
  assert.equal(h.commands.get("decisions"), "ktonWorkbench.decisions.focus");
  assert.equal((h.trees["home"] ?? []).find((n) => n.id === "decisions")?.description, "1 unread decision");
  assert.deepEqual(c.state.asked.sort(), ["decides", "messages", "proposals"]);
});

test("ADR-035: with every query there and nothing in them, Home says no unread decisions and no unread messages, and the decisions item goes away", async () => {
  const { h } = await neutralWindow(neutralCockpit());
  const home = h.trees["home"] ?? [];
  assert.equal(home.find((n) => n.id === "decisions")?.description, "No unread decisions");
  assert.equal(home.find((n) => n.id === "inbox")?.description, "No unread messages");
  assert.equal(h.status.get("decisions"), "", "no decision waiting: the decisions item goes away");
});

test("ADR-035: a query two admitted packages bring is asked of each, qualified, and both answers are shown", async () => {
  const msg = (c: string, title: string) => ({ msg: iri(c), kind: "https://kton.dev/v/threads/opens", thread: iri(c), area: "qa", title, text: "t", from: "qa-requestor-claims", fromTier: "self", when: "2026-12-15T09:00:00Z" });
  const c = neutralCockpit({
    queries: [...NEUTRAL, { name: "messages", parameters: [], package: "older-messages" }],
    rows: { "threads/messages": [msg("2", "On a thread")], "older-messages/messages": [msg("3", "From the older package")] },
  });
  const { h } = await neutralWindow(c);
  assert.deepEqual(c.state.asked.filter((n) => n.endsWith("messages")).sort(), ["older-messages/messages", "threads/messages"]);
  assert.deepEqual((h.trees["inbox"] ?? []).map((n) => n.label).sort(), ["From the older package", "On a thread"]);
});
