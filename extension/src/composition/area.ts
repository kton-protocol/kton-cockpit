// Packages in the shell (C2): load the admitted packages from `ui list`, show what they declare and what
// was refused (with the reason), put their slot entries in their places, and open compositions in panels
// with a CompositionHost each. Pure: VS Code is behind CompositionUi.
import type { Transport } from "../transport/port.js";
import type { Control, LeafViewer, Loaded, LoadedViewer, MirrorPackage, SlotEntry, ViewerTree } from "../packages/model.js";
import { BlobCache, listedQueries, loadPackages } from "../packages/model.js";
import type { TreeNode } from "../ui/host.js";
import { sparqlResultsOf } from "../ui/queries.js";
import { supportView } from "../support/view-now.js";
import { countOptionsOf } from "../rows-count.js";
import { treeDeclOf, type PlacedTree, type Row, type TreeAct, type TreeRows, type TreeSource } from "../side-bar.js";
import { actOrigin } from "../jobs/monitor.js";
import type { SourceAnswer, SourceRef, Watch } from "../host-sources.js";
import { REVIEWS_WAITING_COLUMNS, reviewsWaitingRows, type ReviewsWaitingSpec } from "../reviews-waiting.js";
import { termsOf } from "./host.js";
import { unreadOf, type UnreadSource } from "../unread.js";
import type { Problems } from "../problems.js";
import { CompositionHost, LeafHost, type ActWhere, type AskEach, type Backend, type BatchItem, type BatchOutcome, type CheckAgainst, type Plan, type Signed } from "./host.js";
export type { BatchItem, BatchOutcome } from "./host.js";
import { runStartedOf, type BoundTerm } from "../transport/port.js";
import { CHECK_FRESH_MS, CHECK_TIMEOUT_S, checkEntriesFor, normalizeCheckRows, type CheckState } from "../ui/claim-checks.js";
import { applies, isView, nameMatches, newer, oneNumber, partition, planComposition, planEntry, statusLine, type ShownView, type Subject, viewOf, viewToOpen } from "./slots.js";
import { approvalCounts, areaComposition, BUILTIN, recordComposition, recordTerms, signerKeyId, withBuiltin } from "./qm-area.js";
import { SIGNER_QUERY } from "../identity.js";
import { approvalMark, type ApprovalMark } from "../ui/signed.js";
import { elementMark } from "../approval-lines.js";
import { Incoming } from "../incoming.js";
import { withThumbs } from "../ui/artifacts.js";
import { approvalLinesOf, type ApprovalLines } from "../ui/annotate.js";
import { artifactsOf, changesOptions, citeOptions, differsOptions, requireReviewedOf, reviewedLines, reviewedSha, withChanges, withCitations, withDiffers, type RequireReviewed } from "../ui/annotate.js";
import { dayLocal, sealedDate, type AreaDecl, type UiListing } from "../packages/listing.js";
import { archComposition, scopeComposition, withArch, withScope } from "../arch/composition.js";
import { SCOPE_CLAIMS, SCOPE_FIELDS, claimIri, mergeScopeClaims, mergeSeals, scopeClaims, scopeHex, sealOf, type ScopeClaims } from "../arch/claims.js";
import { readArch } from "../arch/load.js";
import { warningLine, warningsOf } from "../warnings.js";
import { UPSTREAM } from "../ui/sources.js";
import { pushModel, type PushModel } from "../push.js";
import { depthOf, jobsModel, rootedTree, type JobsOptions } from "../jobs/model.js";
import { jobsComposition, withJobs } from "../jobs/composition.js";
import type { JobNode, RequestRow, RunRow } from "../jobs/tree.js";
import { answersQuery, joinRequests, requestPredicates, requestsQuery, startedQuery } from "../jobs/requests.js";
import { PANEL } from "./page.js";
import { readSetOf, reads, type IndexMoved, type Learned, type NarrowedReads, type ReadSet } from "../events.js";
import { revealText, type ArchTarget } from "../arch/reveal.js";

export interface CompositionUi {
  /** Open (or update) a composition panel; returns how to post to its frame. */
  showComposition(key: string, title: string, viewers: readonly LoadedViewer[], onMessage: (msg: unknown) => void, restorable?: boolean): {
    post: (msg: unknown) => void;
    urls: ReadonlyMap<string, string>;
    /** the panel is shown / hidden (a host source with an interval is read only while its view is shown) */
    onVisible?(cb: (visible: boolean) => void): void;
    /** the panel was closed */
    onClosed?(cb: () => void): void;
  };
  /** A leaf panel: the vendored viewer's own page (tree-checked at start) with the host's head and CSP. */
  showLeaf(key: string, title: string, leaf: LeafViewer, onMessage: (msg: unknown) => void): { post: (msg: unknown) => void };
  closePanel(key: string): void;
  /** Mark an open panel stale (the last ui list poll failed) or current again. */
  markStale?(key: string, stale: boolean): void;
  openPanels(): string[];
  info(text: string): void;
  error(text: string): void;
  log(line: string): void;
  /** A short message in the status bar (no toast): "Pushed 3 commits to origin/main". */
  statusMessage?(text: string): void;
  /** Show text read-only beside the view (the architecture view's reveal). */
  openText?(title: string, text: string, language: string): Promise<string>;
  /**
   * Per-window view state (VS Code workspace state), for a view whose blocks keep their place (viewer.json
   * `keepsState`, e.g. the queue's position and skipped items): read when the panel opens, written on each change.
   * Kept in the window only, never in a registry.
   */
  memo?: { get(key: string): unknown; set(key: string, value: unknown): void };
  /** the panel's view changed: `build` makes the support file's content (kton.support.viewFile), when it is the active one */
  support?(key: string, build: () => Record<string, unknown>): void;
}
/** The package revision an act was offered at: the sign path confirms it is still the installed one before say. */
export interface ExpectRevision {
  readonly package: string;
  readonly revision: string;
}
export interface ActPath {
  /** The shell's one sign path (Workbench.signAct): the dialog for a decision control, the agent key for a record. */
  act(control: Control, about: string, fields: Readonly<Record<string, string>>, title: string, expect?: ExpectRevision, into?: ActInto): Promise<"signed" | "cancelled" | "failed">;
  /** Several decisions of one control behind one dialog (Workbench.signBatchAct); absent: no batch signing on this host. */
  actBatch?(control: Control, items: readonly BatchItem[], title: string, expect?: ExpectRevision, into?: ActInto): Promise<BatchOutcome>;
  /** open@1; `opened` is called with a reference to the evidence when it was shown (a source, a run artifact) */
  open(target: Readonly<Record<string, unknown>>, opened?: (ref: string) => void): Promise<string>;
  identityName(): string;
  /** A run this window started in the background (serve): its id, the origin sent and the ray, for the status item. */
  runStarted?(id: string, origin: Record<string, unknown> | undefined, ray: string): void;
  /** Every name this window answers to, the first shown (the identity, its signer label, the person key's names and id); absent: the identity and its label. */
  identityNames?(): string[];
  /** Every ask's warnings (cockpit #405), empty when it carried none: the window's status line follows the latest ask. */
  askWarnings?(warnings: readonly string[]): void;
  /** The identity line the cockpit's identity verb gives now (`as <name> · …`), undefined when the window has no two keys to ask about. */
  identityLine?(): Promise<string | undefined>;
  /** The window's person key and agent key by key id ("" when not known): a branch row counts them as one person. */
  ownKeys?(): { readonly person: string; readonly agent: string };
  /** The window's person key id and the person tiers: whether an approval counts is decided over them (S6.12). */
  person?(): { readonly keyId: string; readonly personTiers: readonly string[] };
  /** Whether an approval given on one commit still holds at another (read-only git over the mirrors). */
  staleness?(repo: string, approved: string, head: string, paths: readonly string[]): Promise<import("../ui/sources.js").Staleness>;
  /** The commit a named checkout's HEAD is at (read-only git over the mirrors; option approvalLines). */
  sourceHead?(repo: string): Promise<string | undefined>;
  /** A text file of a named checkout at a commit (read-only git over the mirrors; option approvalLines). */
  sourceText?(repo: string, commit: string, path: string): Promise<string | undefined>;
  /** The commits between two commits that touched a test file or a helper it imports (option changesBetween). */
  changes?(repo: string, from: string, to: string, path: string): Promise<import("../ui/sources.js").Changes>;
  /** The commits under a rerun at head since the last reviewed state (option requireReviewed). */
  reviewedState?(repo: string, head: string, reviewOf: (sha: string) => string | undefined, base?: string): Promise<import("../ui/sources.js").ReviewedState | { why: string }>;
  /** A run artifact's thumbnail as a data URL, after its sha256 is checked (or undefined: shown as a link only). */
  thumb?(t: import("../ui/artifacts.js").ArtifactTarget): Promise<string | undefined>;
  /** host@1: this window's config and what runs a line it maps (host-actions.ts); absent: no host actions on this host */
  host?: import("../host-actions.js").HostBackend;
}

/** The rows of a query answer as plain column → value maps. */
function artifactRows(answer: unknown): Array<Record<string, string>> {
  const a = answer as { results?: { bindings?: Array<Record<string, { value?: string }>> } };
  return (a.results?.bindings ?? []).map((b) => Object.fromEntries(Object.entries(b).map(([k, v]) => [k, v.value ?? ""])));
}

/** Where an act goes and what goes with it: the records scope, the frame's proposals, the panel's evidence opens. */
export interface ActInto {
  readonly scope?: string;
  readonly proposed?: Readonly<Record<string, string>>;
  /** the evidence this panel opened in this session (in memory only; never counted, only offered to lookedAt) */
  readonly opened?: readonly string[];
  /** called with the claim id and the signed fields once the act is signed (a block's nudge line is built from them) */
  readonly signed?: (s: Signed) => void;
  /** a batch: called with each item's place and claim as it is signed */
  readonly signedEach?: (index: number, s: Signed) => void;
  /** fields the shell asks per key (a use's option askEach) */
  readonly asks?: readonly AskEach[];
  /** defaults for the enum fields the shell asks (a use's option defaults): preselected, checked against the field's values */
  readonly defaults?: Readonly<Record<string, string>>;
  /** the commits under the act's rerun with their reviews (option requireReviewed): shown in the dialog, or said for a record */
  readonly reviewed?: readonly string[];
  /** evidence picked from a run's artifacts, never typed (a use's option pickArtifact): the shell asks, before the dialog */
  readonly picks?: readonly import("../ui/evidence.js").ActPick[];
  /** where the act is (the job monitor's origin, with the window's identity): a template that has an optional `origin` field gets it as JSON */
  readonly origin?: Readonly<Record<string, unknown>>;
  /** what the values are checked against before the dialog (a use's option checkAgainst), with its query's rows */
  readonly check?: CheckAgainst & { readonly rows: () => Promise<Array<Record<string, string>>> };
}

export const SLOT_CMD = "ktonWorkbench.openSlot";
/** A review-view entry clicked under Home → Packages: the shell finds its proposal (Workbench.openEntry). */
export const ENTRY_CMD = "ktonWorkbench.openEntry";

/** A guard rule's state on Home: its finding-source query run, or why it did not run. */
export type RuleState = { readonly n: number } | { readonly why: string; /** the line shown instead of "not run" (a rule not checked, as against one that failed) */ readonly text?: string };
/** When the guard rules' finding asks run (kton.home.guardRules): when the node is opened, never, or on every poll. */
export type GuardMode = "onOpen" | "off" | "always";
export const GUARD_MODES: readonly GuardMode[] = ["onOpen", "off", "always"];
/** A guard rule's line on Home: passed (0 findings), findings (n), or not run (the detail goes in the tooltip). */
export function ruleText(s: RuleState | undefined): string {
  if (!s) return "…";
  if ("why" in s) return s.text ?? "not run";
  return s.n === 0 ? "passed (0 findings)" : `findings (${s.n})`;
}
/** A view's query may run this long in the cockpit (its default 30 s is shorter than a cold build of a federated index). */
export const ASK_TIMEOUT_S = 110;
/**
 * The most rows a block's query asks for: the cockpit's own maximum (ask.go: default 1000, at most 10000). Without it a view of
 * more than 1000 rows was cut at the default with no word (a parity run: 1272 rows, the first 1000 shown). A query that
 * has more still comes back `truncated`, and the block says so.
 */
export const BLOCK_ROW_LIMIT = 10000;
/** A scope label (as `say --scope` takes it), never an IRI or a path. */
export const SCOPE_LABEL = /^[A-Za-z][A-Za-z0-9_.-]*$/;

const entryKey = (e: SlotEntry) => `${e.package}/${e.file}`;

/** An open panel: its host, and the (name, revision) of every package it was opened with and may act through. */
interface OpenPanel {
  readonly host: CompositionHost | LeafHost;
  readonly package: string;
  readonly revisions: ReadonlyMap<string, string>;
  /** acts in progress (a sign dialog may be open): the panel is never closed under one */
  busy: number;
  /** why the panel is to close once no act is in progress */
  retired?: string;
  /** the evidence opened from this panel, in order, once each (this view session only) */
  readonly opened: string[];
  /** claims arrived from outside while an act was in progress: the view asks again when it ends */
  refreshAfter?: boolean;
  /** the graphs the view reads (change events): none known means it reads everything */
  readonly reads?: ReadSet;
  /** the view has an approvals column: its cells carry the markers of changed files */
  readonly approvals?: boolean;
  /** a push block: git and the reviews are read again (Refresh, an event) */
  pushRefresh?: () => Promise<void>;
  /** a jobs block: its model is built again from what the window knows of runs */
  jobsRefresh?: () => void;
  /** the host sources the view watches: let go when the panel closes or is replaced */
  watches?: Watch[];
}
const letGo = (h: OpenPanel): void => {
  for (const w of h.watches ?? []) w.dispose();
  h.watches = [];
};

/** The architecture view's subject: the window's own view of the registry, not a record. */
const ARCH_SUBJECT: Subject = { kind: "scope", iri: "urn:kton:architecture", id: "architecture" };

/** the approvals' `ref` field and subject, for these claims (64 hex each, validated by the caller): one ask for a batch */
const REFS_QUERY = (hexes: readonly string[]): string => `PREFIX nk: <https://kton.dev/v/>
SELECT ?claim ?ref ?about WHERE {
  VALUES ?claim { ${hexes.filter((h) => /^[0-9a-f]{64}$/.test(h)).map((h) => `<https://kton.dev/o/${h}>`).join(" ")} }
  OPTIONAL { ?claim ?p ?ref . FILTER(STRENDS(STR(?p), "/ref")) }
  OPTIONAL { ?claim nk:about ?about }
}`;

const CREATED_QUERY = `SELECT ?when WHERE { ?C <http://purl.org/dc/terms/created> ?when } LIMIT 1`;

export class PackagesArea {
  loaded: Loaded | undefined;
  /** the last good `ui list` answer, as listed (the architecture view also draws what is not loaded) */
  listing: UiListing | undefined;
  /** the architecture view's tables, by built-in query name: answered here, never by the cockpit */
  private synthetic = new Map<string, unknown>();
  error: string | undefined;
  /** what the last failed package read threw, as thrown (a transport error keeps its kind: a cockpit that cannot be run names the setting to check) */
  failure: unknown;
  private listingText = "";
  /** the queries each package to be loaded lists, until the packages are loaded (the first read) */
  private listed: ReadonlyMap<string, ReadonlySet<string>> | undefined;
  /** verified member bytes by content hash, kept across polls (content-addressed: never stale) */
  private readonly blobs = new BlobCache();
  private readonly hosts = new Map<string, OpenPanel>();
  /** the last ui list poll failed: the panels keep the last good packages and are marked stale */
  private stale = false;
  /** home-tile / status-item numbers, by entry key */
  private readonly numbers = new Map<string, string>();
  /** status-item entries that answer a line (?text): the line and its tooltip, by entry key */
  private readonly lines = new Map<string, { text: string; tooltip: string; stale: boolean }>();
  /** finding-source entries (guard rules): their state at the last poll, by entry key */
  private readonly rules = new Map<string, RuleState>();
  /** kton.home.guardRules */
  guardMode: GuardMode = "onOpen";
  /** the window's asks in the gate (running or queued): the rules never start while a view's asks are pending */
  askPending: () => number = () => 0;
  /** the Guard rules node is expanded */
  private rulesOpen = false;
  /** a check was asked for (expand, refresh) and has not completed: a poll retries it */
  private rulesWanted = false;
  private rulesRun: Promise<void> | undefined;

  constructor(
    private readonly t: Transport,
    private readonly ui: CompositionUi,
    private readonly path: ActPath,
    /** the viewers this shell vendors from kton-web, by name, with their tree ids */
    private readonly vendored: ReadonlyMap<string, ViewerTree> = new Map(),
    /** the workbench's own blocks (media/workbench): the generic QM area is planned with them (PR 3) */
    private readonly builtin?: MirrorPackage,
  ) {
    path.host?.onChange(() => void this.hostConfigChanged());
    path.host?.sources?.setReviewsWaiting((spec, ref) => this.reviewsWaiting(spec, ref));
    // the sources a feed page went past are said as a query's are (kton-cockpit #608)
    this.incoming = new Incoming(t, Date.now, (l) => ui.log(l), (list, read) => this.syncUnread(list, read));
  }

  /**
   * `start`: the window's first read. `named` is told once it is known which package brings which query (queryProviders answers
   * from then on); the tiles' numbers are left to the caller, who reads them after what the person waits for.
   * Re-read `ui list`; reload the packages only when it changed. A panel whose package left, or changed revision,
   * is closed (S5.4), but never while one of its acts is in progress. A failed poll closes nothing: the panels keep
   * the last good packages and are marked stale, as the views are.
   */
  async refresh(start?: { readonly named: () => void }): Promise<void> {
    let failed = false;
    try {
      const out = await this.t.uiList();
      if (!out.ok) throw new Error(`the cockpit refused ui list: ${out.refusal.reason}`);
      const text = JSON.stringify(out.value);
      if (text !== this.listingText || !this.loaded) {
        const readNames = async (): Promise<void> => {
          const l = await Promise.resolve().then(() => this.t.list()).catch(() => undefined);
          // a name several packages bring is offered as <package>/<name> (by design, kton-cockpit); the listing may name it
          // that way, or plainly with its package: both are read
          this.queryNames = new Set(l?.ok ? l.value.queries.map((q) => q.name) : []);
          this.queryOwners = new Map();
          for (const q of l?.ok ? l.value.queries : []) {
            const slash = q.name.indexOf("/");
            const base = slash < 0 ? q.name : q.name.slice(slash + 1);
            const owner = q.package ?? (slash < 0 ? undefined : q.name.slice(0, slash));
            if (owner) this.queryOwners.set(base, new Set([...(this.queryOwners.get(base) ?? []), owner]));
          }
        };
        // the first read: which package brings which query is known from the two listings, before any package file is read,
        // so the inbox is asked now and the files (background reads) come after its questions
        const first = !this.loaded;
        if (first) {
          await readNames();
          this.listed = listedQueries(out.value);
          start?.named();
        }
        const many = this.t.uiCatMany?.bind(this.t);
        this.loaded = await loadPackages(out.value, (pkg, h) => this.t.uiCat(pkg, h), this.vendored, { ...(many ? { many } : {}), cache: this.blobs });
        this.listing = out.value;
        this.listingText = text;
        if (!first) await readNames();
        const refused = new Set<string>();
        this.problems?.beginPass("package:"); // one package read: a package it refuses several times counts once
        for (const r of this.loaded.refusals) {
          const line = `package ${r.package} refused: ${r.file ? `${r.file}: ` : ""}${r.reason} (${r.code})`;
          this.ui.log(line);
          refused.add(`package:${r.package}`);
          this.problems?.report({ key: `package:${r.package}`, kind: "package", where: r.package, message: `Package ${r.package} not loaded: ${r.file ? `${r.file}: ` : ""}${r.reason}`, lines: [line] });
        }
        // a name with several allowed versions loads one: say which, once per name (cleared when only one is listed)
        for (const v of this.loaded.versions) {
          const key = `package:${v.name}#versions`;
          const h8 = (r: string) => r.replace(/^sha256:/, "").slice(0, 8);
          // the allow list holds the package id once for every revision, and there is no remove verb: keeping one version means deleting
          // the other installs' directories and committing that (shown relative to the repository)
          const rel = (d: string) => d.replace(/^.*?(\.kton\/packages\/)/, "$1");
          const dirs = (v.dirs ?? []).map(rel);
          const shown = dirs.length > 3 ? `${dirs.slice(0, 3).join(", ")}, …` : dirs.join(", ");
          const hint = dirs.length > 0 ? `; remove the older installs: ${shown} (delete each directory and commit)` : "";
          // each revision with the day it was sealed when the listing gave one (display only: the one in use is the cockpit's choice, never the newer date)
          const seal = (r: string) => (dayLocal(v.sealed?.[r]) ? ` (sealed ${dayLocal(v.sealed?.[r])})` : "");
          const message = `Package ${v.name}: using ${h8(v.used)}${seal(v.used)}, not ${v.others.map((r) => `${h8(r)}${seal(r)}`).join(", ")} (${v.others.length + 1} versions installed${hint})`;
          refused.add(key);
          this.problems?.report({ key, kind: "package", where: v.name, message, lines: [message, ...(dirs.length > 0 ? ["remove the older installs (delete each directory and commit):", ...dirs.map((d) => `  ${d}`)] : [])] });
        }
        this.problems?.endPass("package:");
        // a package that loads now (or is gone) is no problem any more
        this.problems?.sync("package:", refused);
        // a view whose entry (or package) is gone loses its problem too
        this.problems?.sync("view:entry:", new Set(this.loaded.entries.flatMap((e) => [`view:entry:${entryKey(e)}`, `view:entry:${entryKey(e)}#record`])));
      }
      this.error = undefined;
      this.failure = undefined;
    } catch (e) {
      this.error = e instanceof Error ? e.message : String(e);
      this.failure = e;
      this.listingText = "";
      failed = true;
    }
    if (failed !== this.stale) {
      this.stale = failed;
      for (const key of this.hosts.keys()) this.ui.markStale?.(key, failed);
    }
    if (!failed) {
      for (const [key, h] of [...this.hosts]) {
        const why = this.outdated(h);
        if (why) this.retire(key, h, why);
      }
    }
    if (!start) await this.tiles();
  }

  /** The Guard rules node was expanded: its finding asks run now (once per expand, never while views are asking). */
  async expandRules(): Promise<void> {
    this.rulesOpen = true;
    if (this.guardMode === "off") return;
    this.rulesWanted = true;
    await this.rulesNow();
  }
  collapseRules(): void {
    this.rulesOpen = false;
  }
  /**
   * After a poll: "always" asks every time; "onOpen" only for an expanded node, on an explicit refresh or to retry a
   * check that was deferred; "off" never. Not awaited by the poll (the asks may take minutes).
   */
  rulesDue(explicit: boolean): Promise<void> {
    if (this.guardMode === "off") return Promise.resolve();
    if (this.guardMode === "onOpen") {
      if (!this.rulesOpen) return Promise.resolve();
      if (explicit) this.rulesWanted = true;
      if (!this.rulesWanted) return Promise.resolve();
    }
    return this.rulesNow();
  }
  /** the check in progress, if any (tests, the render after it) */
  rulesIdle(): Promise<void> {
    return this.rulesRun ?? Promise.resolve();
  }
  private rulesNow(): Promise<void> {
    this.rulesRun ??= this.checkRules().finally(() => {
      this.rulesRun = undefined;
    });
    return this.rulesRun;
  }

  /** The finding-source queries one after another: stops at the first timeout, and waits while views' asks are pending. */
  private async checkRules(): Promise<void> {
    const todo = (this.loaded?.entries ?? []).filter((e) => e.slot === "finding-source");
    let stop: { why: string; text: string } | undefined;
    let deferred = false;
    for (const e of todo) {
      const k = entryKey(e);
      if (stop) {
        this.rules.set(k, stop);
        continue;
      }
      if (!e.query) {
        this.rules.set(k, { why: "the entry names no query" });
        continue;
      }
      if (this.askPending() > 0) {
        deferred = true;
        stop = { why: "not checked: the views' asks are running; checked again later", text: "not checked (views are asking)" };
        this.rules.set(k, stop);
        continue;
      }
      try {
        const terms = Object.fromEntries(Object.entries(this.closedSet(e, undefined)).map(([k2, v]) => [k2, { type: "literal" as const, value: v }]));
        const r = (await this.named(e.package, e.query, terms)) as { results?: { bindings?: unknown[] } };
        const b = r.results?.bindings;
        this.rules.set(k, Array.isArray(b) ? { n: b.length } : { why: "the answer has no rows (no data)" });
      } catch (err) {
        const m = (err as Error).message;
        if (/timeout|timed out/i.test(m)) {
          stop = { why: `${m}; the remaining rules were not asked`, text: "not checked (timed out)" };
          this.rules.set(k, stop);
        } else this.rules.set(k, { why: m });
      }
    }
    this.rulesWanted = deferred;
  }

  /** Why an open panel no longer matches the loaded packages, or undefined. */
  private outdated(h: OpenPanel): string | undefined {
    for (const [name, revision] of h.revisions) {
      const now = this.loaded?.packages[name];
      if (!now) return `package ${name} is no longer admitted or loaded`;
      if (now.revision !== revision) return `package ${name} changed revision; open it again`;
    }
    return undefined;
  }

  /** Close a panel now, or after its act in progress (a sign dialog stays until the person answers it). */
  private retire(key: string, h: OpenPanel, why: string): void {
    h.retired = why;
    // under an act, later; a panel opened again over this one stays (this one's acts are refused already)
    if (h.busy > 0 || this.hosts.get(key) !== h) return;
    letGo(h);
    this.hosts.delete(key);
    this.ui.closePanel(key);
    this.ui.info(`Closed ${key.slice(PANEL.length)}: ${why}.`);
  }

  /** Why an act through `c` is not offered by this panel now (closed, retired, another revision, not its control), or undefined. */
  private refusedAct(key: string, h: OpenPanel | undefined, c: Control): string | undefined {
    return !h || this.hosts.get(key) !== h ? "the panel is closed or was opened again" : (h.retired ?? this.outdated(h) ?? (h.revisions.has(c.package) ? undefined : `control ${c.package}/${c.name} is not one this panel was opened with`));
  }

  /** The batch act path of one open panel: the same checks as actFor's, once, for all the items (one dialog). */
  private batchFor(key: string, label: string, mine: () => OpenPanel | undefined, scope?: string): NonNullable<Backend["actBatch"]> {
    return async (c, items, title, signedEach) => {
      const h = mine();
      const why = this.refusedAct(key, h, c);
      if (why || !h) {
        this.ui.error(`Not signed: ${label}: ${why}.`);
        return { result: "failed", signed: [], ...(why ? { why } : {}) };
      }
      if (!this.path.actBatch) {
        this.ui.error(`Not signed: ${label}: this host does not sign several claims at once.`);
        return { result: "failed", signed: [], why: "no batch signing on this host" };
      }
      h.busy++;
      try {
        return await this.path.actBatch(c, items, title, { package: c.package, revision: h.revisions.get(c.package) as string }, { ...(scope ? { scope } : {}), ...(h.opened.length ? { opened: [...h.opened] } : {}), ...(signedEach ? { signedEach } : {}) });
      } finally {
        h.busy--;
        if (h.retired && h.busy === 0) this.retire(key, h, h.retired);
        else if (h.busy === 0) this.refreshIfChanged(h);
      }
    };
  }

  /**
   * The act path of one open panel: refused when the panel was opened at another revision of a package than the one
   * loaded now (or is closing), so an old revision's control never signs. While the act runs the panel is busy.
   */
  private actFor(key: string, label: string, mine: () => OpenPanel | undefined, scope?: string): Backend["act"] {
    return async (c, about, fields, title, proposed, signed, asks, check, review, defaults, picks, where) => {
      const h = mine();
      const why = this.refusedAct(key, h, c);
      if (why) {
        this.ui.error(`Not signed: ${label}: ${why}.`);
        return "failed";
      }
      const p = h as OpenPanel;
      // requireReviewed: checked again now; a commit under the rerun without a review refuses the act (no dialog)
      let reviewed: string[] | undefined;
      if (review && (!review.control || review.control === c.name)) {
        const st = await this.reviewState(review.package, review);
        if (st.blocked) {
          this.ui.error(`Not done: ${label}: ${st.blocked}.`);
          return "failed";
        }
        reviewed = st.lines;
      }
      p.busy++;
      try {
        const r = await this.path.act(c, about, fields, title, { package: c.package, revision: p.revisions.get(c.package) as string }, { ...(scope ? { scope } : {}), ...(proposed && Object.keys(proposed).length ? { proposed } : {}), ...(p.opened.length ? { opened: [...p.opened] } : {}), ...(signed ? { signed } : {}), ...(asks?.length ? { asks } : {}), ...(defaults ? { defaults } : {}), ...(where ? ((o) => (o ? { origin: o } : {}))(actOrigin({ ...where, identity: this.path.identityName() })) : {}), ...(picks?.length ? { picks: picks.map((d) => "kind" in d ? this.commitPickOf(d) : ({ field: d.field, many: d.many, ...(d.run !== undefined ? { run: d.run } : {}), ...(d.test !== undefined ? { test: d.test } : {}), rows: async () => artifactRows(await this.named(d.package, d.query, { [d.param]: { type: "literal", value: d.run ?? "" } })) })) } : {}), ...(reviewed ? { reviewed } : {}), ...(check ? { check: { ...check, rows: async () => {
          const a = (await this.named(check.package, check.query, {})) as { results?: { bindings?: Array<Record<string, { value?: string }>> } };
          return (a.results?.bindings ?? []).map((b) => Object.fromEntries(Object.entries(b).map(([k, v]) => [k, v.value ?? ""])));
        } } } : {}) });
        // a record is written with the agent key and no dialog: where it went is said, as the dialog says it for a
        // decision (the records scope is the package's declaration; kton-review N1 on #187)
        if (r === "signed" && c.kind === "record" && scope) this.ui.info(`${label}: recorded into scope ${scope} with the agent key (no dialog).`);
        return r;
      } finally {
        p.busy--;
        if (p.retired && p.busy === 0) this.retire(key, p, p.retired);
        else if (p.busy === 0) this.refreshIfChanged(p);
      }
    };
  }

  /**
   * The index has claims it did not have at the last poll (another process signed): every open view asks its queries
   * again. A panel under an act (a sign dialog may be open) is refreshed when the act ends, never under it. Returns how
   * many panels were refreshed now.
   */
  claimsChanged(): number {
    this.requestsStale = true;
    void this.refreshJobs();
    let n = 0;
    for (const h of this.hosts.values()) {
      if (!(h.host instanceof CompositionHost)) continue;
      if (h.busy > 0 || h.retired) h.refreshAfter = true;
      else if (h.host.externalChange()) n++;
    }
    return n;
  }

  /**
   * A change event named graphs (`events/indexMoved`, SPEC §12.5): only the open views whose read set meets them ask
   * their queries again; the others are not touched. A panel under an act waits for its end, as with claimsChanged. A
   * view whose read set is not known reads everything. Returns how many views asked now.
   */
  /** Refresh: every open push block reads git and its reviews again. */
  async refreshPush(): Promise<void> {
    await Promise.all([...this.hosts.values()].map((h) => h.pushRefresh?.().catch(() => undefined)));
  }

  claimsMoved(ev: IndexMoved, learned: Learned): number {
    // reviews are claims: a push block reads git and its reviews again whenever the index moved
    void this.refreshPush();
    this.requestsStale = true;
    void this.refreshJobs();
    let n = 0;
    for (const h of this.hosts.values()) {
      if (!(h.host instanceof CompositionHost)) continue;
      if (h.reads && !reads(h.reads, ev, learned)) continue;
      if (h.busy > 0 || h.retired) h.refreshAfter = true;
      else if (h.host.externalChange()) n++;
    }
    return n;
  }

  /** The window's host-action config changed: every open view with host acts is sent its set again, as mapped now. */
  hostConfigChanged(): number {
    let n = 0;
    for (const h of this.hosts.values()) if (h.host instanceof CompositionHost && h.host.hostConfigChanged()) n++;
    return n;
  }

  private refreshIfChanged(h: OpenPanel): void {
    if (!h.refreshAfter) return;
    h.refreshAfter = false;
    if (h.host instanceof CompositionHost) h.host.externalChange();
  }

  /** The (name, revision) of the named packages as loaded now. */
  private revisionsOf(loaded: Loaded, names: Iterable<string>): Map<string, string> {
    const out = new Map<string, string>();
    for (const n of names) {
      const p = loaded.packages[n];
      if (p) out.set(n, p.revision);
    }
    return out;
  }

  async tiles(): Promise<void> {
    this.numbers.clear();
    this.lines.clear();
    for (const e of this.loaded?.entries ?? []) {
      if ((e.slot !== "home-tile" && e.slot !== "status-item") || !e.query) continue;
      try {
        const terms = Object.fromEntries(Object.entries(this.closedSet(e, undefined)).map(([k, v]) => [k, { type: "literal" as const, value: v }]));
        const answer = await this.named(e.package, e.query, terms);
        // a status-item may answer a line (?text) instead of one number: shown as it is, with its freshness
        const line = e.slot === "status-item" ? statusLine(answer) : undefined;
        if (line) {
          this.lines.set(entryKey(e), line);
          continue;
        }
        const n = oneNumber(answer);
        this.numbers.set(entryKey(e), "n" in n ? String(n.n) : `error: ${n.why}`);
      } catch (err) {
        this.numbers.set(entryKey(e), `error: ${(err as Error).message}`);
      }
    }
  }

  /** inputs of an entry bound from the closed set (C2.1): subject.*, identity.name. */
  private closedSet(e: SlotEntry, s: Subject | undefined): Record<string, string> {
    const out: Record<string, string> = {};
    for (const [k, src] of Object.entries(e.inputs ?? {})) {
      const v = src === "identity.name" ? this.path.identityName() : s && src.startsWith("subject.") ? (s as unknown as Record<string, string | undefined>)[src.slice(8)] : undefined;
      if (v === undefined) throw new Error(`${entryKey(e)}: input ${k} = ${src} has no value here`);
      out[k] = v;
    }
    return out;
  }

  /** A claim's package checks (claim-check entries): the answers kept in memory per (claim, entry, package revision), for CHECK_FRESH_MS. */
  private readonly checkCache = new Map<string, { at: number; state: CheckState }>();
  /** the clock of the check cache (a test sets it) */
  now: () => number = Date.now;
  /** The claim-check entries that apply to a claim. */
  checkEntries(subject: Subject): SlotEntry[] {
    return checkEntriesFor(this.loaded?.entries ?? [], subject);
  }
  /** What a check answered less than a minute ago (undefined: nothing kept, or older). */
  cachedCheck(hex: string, e: SlotEntry): CheckState | undefined {
    const k = `${hex}\u0000${entryKey(e)}\u0000${e.revision}`;
    const c = this.checkCache.get(k);
    if (c && this.now() - c.at < CHECK_FRESH_MS) return c.state;
    this.checkCache.delete(k);
    return undefined;
  }
  /**
   * Run one claim-check entry for a claim: the query with CLAIM bound as the entry's inputs say (subject.claim, `sha256:<hex>`), through the
   * ask gate at a view's priority, 20 s at most. An answer is kept; a refusal or a timeout is "not run: <why>", never a problem with the claim.
   */
  async runCheck(hex: string, e: SlotEntry, subject: Subject): Promise<CheckState> {
    try {
      // CLAIM is the claim's IRI https://kton.dev/o/<hex>, a node (ktonpkg's ClaimCheckShape doc); it differs from a composition's subject.claim, the
      // literal sha256:<hex>. A literal cannot be a subject, so a check reading the claim's triples would find none. Any other input is bound as
      // the window binds it for every entry (an input it cannot bind is refused here).
      const terms = Object.fromEntries(Object.entries(this.closedSet(e, subject)).map(([k, v]) => [k, k === "CLAIM" ? { type: "iri" as const, value: `https://kton.dev/o/${hex}` } : { type: "literal" as const, value: v }]));
      const answer = await this.named(e.package, e.query as string, terms, undefined, undefined, undefined, false, CHECK_TIMEOUT_S);
      const { rows, total } = normalizeCheckRows(artifactRows(answer), hex);
      const state: CheckState = { status: "ok", rows, total };
      this.checkCache.set(`${hex}\u0000${entryKey(e)}\u0000${e.revision}`, { at: this.now(), state });
      return state;
    } catch (err) {
      return { status: "failed", why: (err as Error).message };
    }
  }

  /** what was last logged per unread source, so a source that stays unreadable is said once in the Output channel, not at every poll */
  private readonly unreadSaid = new Map<string, string>();

  /**
   * The sources an answer could not read, as one workbench problem each (D15, kind source: "Source a couldn't be read: <reason>"), cleared when a read
   * succeeds without them (no toast); the full reason goes to the Output channel once.
   */
  private syncUnread(list: readonly UnreadSource[], read: boolean): void {
    for (const u of list) {
      const message = `Source ${u.name} couldn't be read: ${u.reason || "no reason given"}`;
      this.problems?.report({ key: `unread:${u.name}`, kind: "source", where: u.name, message, lines: [message] });
      if (this.unreadSaid.get(u.name) !== u.reason) {
        this.unreadSaid.set(u.name, u.reason);
        this.ui.log(`source ${u.name} can't be read: ${u.reason}`);
      }
    }
    if (read) for (const name of [...this.unreadSaid.keys()]) if (!list.some((u) => u.name === name)) this.unreadSaid.delete(name);
    // only an answer that read the federation's sources now can say a source is readable again: one that read none of them (a narrowed ask, the
    // union held from an earlier call) leaves the problems as they were, and the sources named in it
    if (read) this.problems?.sync("unread:", new Set(list.map((u) => `unread:${u.name}`)));
  }

  /** The names the cockpit offers its named queries under (`ask --json`): a clashing one as <package>/<name>. */
  private queryNames = new Set<string>();
  /** the packages that bring each query name (from `ask --json`'s package field or a qualified name) */
  private queryOwners = new Map<string, Set<string>>();

  /** The built-in host source "reviewsWaiting" (host.json): the commits not on origin/<branch> without a review, over the mapped repositories. */
  private async reviewsWaiting(spec: ReviewsWaitingSpec, ref: SourceRef, quiet = false): Promise<SourceAnswer> {
    const rs = this.path.reviewedState;
    if (!rs) return { ok: false, why: "the commits cannot be checked: no sources on this host" };
    const r = await reviewsWaitingRows(spec, {
      reviews: async (q) => {
        const slash = q.indexOf("/");
        const [pkg, name] = slash < 0 ? [ref.package, q] : [q.slice(0, slash), q.slice(slash + 1)];
        try {
          const a = (await this.named(pkg, name, {})) as { results?: { bindings?: Array<Record<string, { value?: string }>> } };
          return { rows: a.results?.bindings ?? [] };
        } catch (e) {
          return { why: (e as Error).message };
        }
      },
      reviewedState: rs,
    });
    // a repository that cannot be read is a workbench problem too, until it reads again
    const down = r.rows.filter((x) => x.status === "unavailable");
    // a pick (quiet) only reads: the window's problems are the views' own, kept by their reads, never synced to one entry's set
    if (!quiet) for (const x of down) this.problems?.report({ key: `repo:${x.where}`, kind: "source", where: x.where as string, message: `Repository ${x.where} can't be read: ${x.reason}`, lines: [`Repository ${x.where} can't be read: ${x.reason}`] });
    if (!quiet) this.problems?.sync("repo:", new Set(down.map((x) => `repo:${x.where}`)));
    const columns = ref.columns?.length ? [...ref.columns] : [...REVIEWS_WAITING_COLUMNS];
    return { ok: true, format: "rows", columns, rows: r.rows.map((row) => Object.fromEntries(columns.map((c) => [c, (row as Record<string, string>)[c] ?? ""]))) };
  }

  /** The repositories the window's host.json maps for reviews waiting (lane, mirror name, branch), the places a commit is picked from. */
  commitRepos(): ReadonlyArray<{ repo: string; head: string }> {
    const specs = this.path.host?.config().reviewsWaiting;
    return specs ? [...specs.values()].flatMap((sp) => sp.repos.map((r) => ({ repo: r.repo, head: r.head }))) : [];
  }

  /** The commits waiting for a review over the mapped repositories (the rows of the reviewsWaiting source), of one repository when given. */
  async waitingCommits(repo?: string): Promise<Array<{ repo: string; commit: string; title: string; author: string; since: string; review: string }>> {
    const out: Array<{ repo: string; commit: string; title: string; author: string; since: string; review: string }> = [];
    for (const [key, spec] of this.path.host?.config().reviewsWaiting ?? []) {
      const mine = repo ? { ...spec, repos: spec.repos.filter((r) => r.repo === repo) } : spec;
      if (!mine.repos.length) continue;
      const slash = key.indexOf("/");
      const ans = await this.reviewsWaiting(mine, { package: key.slice(0, slash), id: key.slice(slash + 1) } as SourceRef, true);
      if (!ans.ok || ans.format !== "rows") continue;
      for (const r of ans.rows) if (r["commit"] && r["status"] !== "unavailable") out.push({ repo: r["repo"] ?? "", commit: r["commit"] ?? "", title: r["title"] ?? "", author: r["author"] ?? "", since: r["since"] ?? "", review: r["review"] ?? "" });
    }
    return out;
  }

  /** A `pickCommit` declaration as the act's pick: the row's commit, the waiting ones, and the repositories for Recent. */
  commitPickOf(d: import("./host.js").ResolvedCommitPick): import("../ui/evidence.js").ActPick {
    return {
      field: d.field,
      many: false,
      rows: async () => [],
      commit: { ...(d.repo ? { repo: d.repo } : {}), ...(d.commit ? { commit: d.commit } : {}), recent: d.recent, free: d.free, waiting: () => this.waitingCommits(d.repo), repos: () => this.commitRepos().filter((r) => !d.repo || r.repo === d.repo) },
    };
  }

  /**
   * A run act: the ray starts with the origin of the act (the job monitor's `{kind:"act", package, composition, part, act, identity}`). Over serve
   * the answer is the run's id at once and the run goes on in the background, for as long as this window lasts; on the command line it is the
   * finished run. The id is kept (path.runStarted) for the status item.
   */
  private async startRun(ray: string, holes: Readonly<Record<string, string>>, where?: ActWhere): Promise<string> {
    const origin = where ? actOrigin({ ...where, identity: this.path.identityName() }) : undefined;
    const out = await this.t.workflowRun({ workflow: ray, bind: holes, ...(origin ? { origin } : {}) });
    if (!out.ok) throw new Error(`the cockpit refused ${ray}: ${out.refusal.reason}`);
    // the command line answers when the run ended; serve answers the id alone, with the run still going (runStartedOf reads the answer)
    const { runId, background } = runStartedOf(out);
    if (runId && background) this.path.runStarted?.(runId, origin, ray);
    return runId && background ? `started ${ray} · run ${runId.slice(-8)} · it stops if this window closes` : `ran ${ray}`;
  }

  /** Whether an admitted package brings the named query. */
  hasQuery(pkg: string, name: string): boolean {
    return this.loaded?.packages[pkg]?.queries[name] !== undefined;
  }

  /**
   * The admitted packages that bring a query of this name (ADR-035: the inbox and the decisions read the packages' named
   * queries, whichever packages those are), sorted; undefined while the packages are not read yet. From the cockpit's
   * query listing (a package without ui entries is in it too) and the packages read through `ui list`.
   */
  queryProviders(name: string): string[] | undefined {
    if (!this.loaded && !this.listed) return undefined;
    const out = new Set(this.queryOwners.get(name) ?? []);
    if (this.loaded) for (const [pkg, p] of Object.entries(this.loaded.packages)) if (p.queries[name] !== undefined) out.add(pkg);
    if (!this.loaded) for (const [pkg, names] of this.listed ?? []) if (names.has(name)) out.add(pkg);
    if (out.size === 0 && this.queryNames.has(name)) out.add("");
    return [...out].sort();
  }

  /** The name to ask a provider's query by: `<package>/<name>` when the cockpit offers it so (two packages bring the name), else the name. */
  queryNameFor(pkg: string, name: string): string {
    if (!pkg) return name;
    const owners = this.queryOwners.get(name);
    return this.queryNames.has(`${pkg}/${name}`) || (owners !== undefined && owners.size > 1) || (this.queryProviders(name)?.length ?? 0) > 1 ? `${pkg}/${name}` : name;
  }

  /** A package's controls of one kind, in name order (decisions@1 declares exactly one of kind decision: its decide control). */
  /** One admitted package's control by its name. */
  control(pkg: string, name: string): Control | undefined {
    return this.loaded?.controls.get(`${pkg}/${name}`);
  }

  /** One admitted package's controls that say a template, in name order. */
  controlsSaying(pkg: string, template: string): Control[] {
    return [...(this.loaded?.controls.values() ?? [])].filter((c) => c.package === pkg && c.template === template).sort((a, b) => a.name.localeCompare(b.name));
  }

  controlsOf(pkg: string, kind: Control["kind"]): Control[] {
    return [...(this.loaded?.controls.values() ?? [])].filter((c) => c.package === pkg && c.kind === kind).sort((a, b) => a.name.localeCompare(b.name));
  }

  /** The templates the admitted packages' controls of kind decision sign: the decisions, when signed from the command palette (ADR-035). */
  decisionTemplates(): Array<{ readonly package: string; readonly template: string }> {
    return [...(this.loaded?.controls.values() ?? [])].filter((c) => c.kind === "decision").map((c) => ({ package: c.package, template: c.template }));
  }

  /** One named query of an admitted package, its rows as plain column -> value maps (a bound term: an IRI or a literal); throws with the reason. */
  async askQuery(pkg: string, name: string, terms: Readonly<Record<string, BoundTerm>>, timeoutS: number): Promise<Array<Record<string, string>>> {
    const a = await this.named(pkg, name, terms, undefined, undefined, undefined, false, timeoutS);
    return artifactRows(a);
  }

  /** A package's named query: by <package>/<name> when the cockpit offers it so (two packages bring the name). */
  private async named(pkg: string, name: string, terms: Readonly<Record<string, BoundTerm>>, supersede?: string, onWarnings?: (warnings: readonly string[]) => void, narrow?: NarrowAsk, background = false, timeoutS = ASK_TIMEOUT_S): Promise<unknown> {
    // the architecture view's own tables (built-in queries of the workbench's package): built from what the cockpit
    // listed, so there is nothing to ask
    if (pkg === BUILTIN && this.synthetic.has(name)) return this.synthetic.get(name);
    const q = this.queryNameFor(pkg, name);
    const ask = (graphs?: readonly string[]) => this.t.ask({ query: "sparql", name: q, ...(Object.keys(terms).length ? { bindTerms: terms } : {}), ...(graphs?.length ? { graphs } : {}), format: "sparql-results+json", limit: BLOCK_ROW_LIMIT, timeoutSeconds: timeoutS }, supersede !== undefined || background ? { ...(supersede !== undefined ? { supersede } : {}), ...(background ? { background: true } : {}) } : undefined);
    // a use whose narrowing was refused, or answered wide, stays wide: asked wide at once, never narrowed-then-wide each time
    const tryNarrow = narrow !== undefined && !narrow.isWide();
    let out = await ask(tryNarrow ? narrow.graphs : undefined);
    if (!out.ok && tryNarrow && out.refusal.code === "argument") {
      // a narrowed ask the cockpit refuses (a scope name it does not know): the view reads wide, never refused, never empty
      this.ui.log(`${pkg}/${name}: narrowing to ${narrow.graphs.join(", ")} was refused (${out.refusal.reason}); asked wide`);
      narrow.onWide();
      out = await ask();
    }
    if (!out.ok) throw new Error(`the cockpit refused ${q}: ${out.refusal.reason}`);
    if (narrow && tryNarrow) {
      // an answer that says what it was narrowed to (`sparql.graphs`) names the claim graphs it read (SPEC §12.5); any other
      // answer to a narrowed ask is wide (a cockpit that answered without the narrowing): the view no longer says it reads only these
      if (isNarrowed(out.value)) narrow.onGraphs(claimGraphNames(out.value));
      else narrow.onWide();
    }
    const warnings = warningsOf(out.value);
    this.path.askWarnings?.(warnings);
    onWarnings?.(warnings);
    // the JSON-argument form answers under sparql.results (cockpit v0.5.x); read there, never as "no rows"
    const res = sparqlResultsOf(out.value);
    // the cockpit says an answer stopped at the limit (`truncated`, top level or under sparql): the block must say so, never show it as whole
    const v = out.value as { truncated?: unknown; sparql?: { truncated?: unknown }; unreadSources?: unknown };
    // the sources the cockpit went past (`unreadSources`): the block says so on its rows, and the window once (D15) until a read has them all
    const unread = unreadOf(v.unreadSources);
    this.syncUnread(unread, readsSources(out.value));
    const marked = unread.length ? { ...res, unreadSources: unread } : res;
    return v.truncated === true || v.sparql?.truncated === true ? { ...marked, truncated: true, limit: BLOCK_ROW_LIMIT } : marked;
  }

  /**
   * The architecture view (spec: ui-design arch-view): what the cockpit holds now, read only. Reads the setup listings
   * and the questions on open (nothing is kept between openings), then shows the built-in composition; opening it
   * again is Refresh.
   */
  /** the claims that arrived from federation sources, as this window saw them (the controller feeds it from events and the poll) */
  readonly incoming: Incoming;

  /** The window's problems (D15): set by the controller; absent in a test of the area alone. */
  problems?: Problems;
  /** What the window knows of runs (the controller's monitor): the jobs block's data. Absent in a test of the area alone. */
  jobsSource?: { runs(): readonly RunRow[]; mine(id: string): boolean; opened(): void };

  /** The model of a jobs block: the tree below its root, the runs this window knows placed in it. */
  jobsModelFor(options: JobsOptions, defaultRoot: string): ReturnType<typeof jobsModel> {
    if (!this.loaded) return { ok: false, why: "the packages are not read yet" };
    return jobsModel({ loaded: this.loaded, runs: this.jobsSource?.runs() ?? [], requests: this.jobRequests, options, defaultRoot, now: Date.now(), me: this.path.identityName(), mine: (id) => this.jobsSource?.mine(id) ?? false });
  }

  /** The request jobs as last read (claims of the request templates and their answers), and when; read only while a jobs block is open. */
  private jobRequests: readonly RequestRow[] = [];
  private requestsAt = 0;
  private requestsStale = true;
  private requestsBusy: Promise<void> | undefined;
  private requestsLogged = "";

  /**
   * Reads the request claims and their answers through the cockpit (two asks over the claims this window can read, nothing it cannot), at most one read at a
   * time, and again only when a claim moved or the last read is older than 25 s: one ask pair per poll tick at most, never while no jobs block is open.
   */
  async readJobRequests(): Promise<void> {
    if (!this.loaded) return;
    if (this.requestsBusy) return this.requestsBusy;
    if (!this.requestsStale && Date.now() - this.requestsAt < 25_000) return;
    const preds = requestPredicates(this.loaded.packages);
    this.requestsBusy = (async () => {
      try {
        if (!preds.requests.length) {
          this.jobRequests = [];
        } else {
          const ask = async (name: string, sparql: string): Promise<Array<Record<string, string>>> => {
            const out = await this.t.ask({ query: "sparql", sparql, format: "sparql-results+json", timeoutSeconds: 60 }, { supersede: `jobs:${name}`, background: true });
            if (!out.ok) throw new Error(out.refusal.reason);
            return artifactRows(sparqlResultsOf(out.value));
          };
          const [requests, answers, started] = await Promise.all([
            ask("requests", requestsQuery(preds.requests)),
            preds.answers.length ? ask("answers", answersQuery(preds.answers)) : Promise.resolve([]),
            preds.started.length ? ask("started", startedQuery(preds.started)) : Promise.resolve([]),
          ]);
          this.jobRequests = joinRequests(requests, answers, started);
        }
        this.requestsStale = false;
        this.requestsLogged = "";
      } catch (e) {
        // the last read stays; said once per reason
        const why = (e as Error).message;
        if (why !== this.requestsLogged) {
          this.requestsLogged = why;
          this.ui.log(`jobs: the request claims could not be read (${why}); the list shows what it had`);
        }
      } finally {
        this.requestsAt = Date.now();
        this.requestsBusy = undefined;
      }
    })();
    return this.requestsBusy;
  }

  /** The runs or the claims changed (an event, a poll, a start): every open jobs block reads its requests if due and is sent its model again. */
  async refreshJobs(): Promise<void> {
    const open = [...this.hosts.values()].filter((h) => h.jobsRefresh);
    if (!open.length) return;
    await this.readJobRequests();
    for (const h of open) h.jobsRefresh?.();
  }

  /** "kton workbench: show jobs" and the status item: the jobs view, rooted at `root` (a path, or `*` for every package). */
  async openJobs(root: string): Promise<CompositionHost | undefined> {
    const label = "Jobs";
    if (!this.builtin) {
      this.ui.error(`${label} cannot be shown: this shell carries no workbench blocks.`);
      return undefined;
    }
    if (!this.loaded) await this.refresh();
    const loaded = this.loaded;
    if (!loaded) {
      this.refuseView(`${PANEL}jobs`, "jobs", label, `${this.error ?? "the packages are not read yet"}.`);
      return undefined;
    }
    const built = jobsComposition(root);
    const packages = withJobs(loaded, this.builtin, built);
    let plan: Plan;
    try {
      plan = await planComposition({ package: BUILTIN, composition: built.name }, packages, ARCH_SUBJECT, {}, this.path.identityName(), (p, n, b) => this.named(p, n, b));
    } catch (err) {
      this.refuseView(`${PANEL}jobs`, "jobs", label, (err as Error).message);
      return undefined;
    }
    this.requestsStale = true;
    await this.readJobRequests();
    plan = await this.withReviewState(plan);
    this.jobsSource?.opened();
    return this.showPlanned(`${PANEL}jobs`, label, BUILTIN, plan, loaded, packages, {});
  }

  /** A node's act asked from the jobs block's empty state: a ray starts (with the origin of the node); a request is said where its fields are asked. */
  private async jobsAct(options: JobsOptions, defaultRoot: string, nodeId: string, index: number): Promise<string> {
    if (!this.loaded) return "the packages are not read yet";
    const tree = rootedTree(this.loaded, options.root || defaultRoot, depthOf(options));
    if ("why" in tree) return tree.why;
    const find = (n: JobNode): JobNode | undefined => (n.id === nodeId ? n : n.children.map(find).find((x) => x));
    const node = find(tree);
    const act = node?.acts[index];
    if (!node || !act) return "this node offers no such act";
    if (act.needs) return `${act.label} needs values: start it where the act is shown`;
    if (act.kind === "run" && act.ray) return this.startRun(act.ray, {}, { package: node.keys.package, composition: node.keys.composition ?? "", part: node.keys.part ?? "", act: act.act });
    return `${act.label}: say it from ${node.name}, where its fields are asked`;
  }

  /** A view that cannot be shown: said as it always was (a toast), and kept as a problem until it opens. */
  private refuseView(panel: string, where: string, label: string, why: string): void {
    this.ui.error(`${label} cannot be shown: ${why}`);
    this.ui.log(`open ${panel.startsWith(PANEL) ? panel.slice(PANEL.length) : panel}: refused: ${why}`);
    // a view of an entry is kept under the entry (a read of the packages drops it when the entry is gone); any other panel under itself
    const rest = panel.startsWith(PANEL) ? panel.slice(PANEL.length) : "";
    const ofEntry = !!rest && !!this.loaded?.entries.some((e) => entryKey(e) === rest.replace(/#record$/, ""));
    const key = ofEntry ? `view:entry:${rest}` : `view:${panel}`;
    this.problems?.report({ key, kind: "view", where, message: `View "${label}" not shown: ${why}`, lines: [`${label} cannot be shown: ${why}`] });
  }

  async openArchitecture(tab?: string): Promise<CompositionHost | undefined> {
    const label = "Architecture";
    if (!this.builtin) {
      this.ui.error(`${label} cannot be shown: this shell carries no workbench blocks.`);
      return undefined;
    }
    if (!this.loaded || !this.listing) await this.refresh();
    const loaded = this.loaded;
    const listing = this.listing;
    if (!loaded || !listing) {
      this.refuseView(`${PANEL}architecture`, "architecture", label, `${this.error ?? "the packages are not read yet"}.`);
      return undefined;
    }
    let built: ReturnType<typeof archComposition>;
    try {
      await this.incoming.refresh();
      const [l, read, incoming] = await Promise.all([this.t.list(), readArch(this.t), this.incoming.rows()]);
      // templates and queries as the cockpit lists them; a refused listing is an empty one, said in the head's notice
      const line = await this.path.identityLine?.().catch(() => undefined);
      built = archComposition({ loaded, listing, templates: l.ok ? l.value.templates : [], queries: l.ok ? l.value.queries : [], read, incoming, ...(tab ? { activeTab: tab } : {}), identity: this.path.identityName(), ...(line ? { identityLine: line } : {}), ...(this.path.ownKeys ? { own: this.path.ownKeys() } : {}), at: new Date() });
    } catch (err) {
      this.refuseView(`${PANEL}architecture`, "architecture", label, (err as Error).message);
      return undefined;
    }
    // the tables answer from here; a scope panel's own answer stays while the view is read again
    for (const [k, v] of Object.entries(built.answers)) this.synthetic.set(k, v);
    this.scopeLabels = new Map(built.tables.scopes.rows.filter((r) => r["seed"] && r["target"]).map((r) => [String(r["target"]).replace(/^arch:scope\//, ""), String(r["scope"])]));
    // a branch's row (ADR-031) opens on all its seeds: by its label (the target), and by the text it shows ("branch <b>")
    this.scopeGroups = new Map();
    for (const r of built.tables.scopes.rows) {
      const seeds = String(r["seeds"] ?? "").split(" ").filter(Boolean);
      const key = String(r["target"] ?? "").replace(/^arch:scope\//, "");
      if (seeds.length === 0 || key === "" || /^sha256:/.test(key)) continue;
      this.scopeGroups.set(key, seeds);
      this.scopeGroups.set(String(r["scope"]), seeds);
    }
    this.archTemplates = built.tables.templates.rows.map((r) => String(r["template"]));
    this.archNames = built.names;
    const packages = withArch(loaded, this.builtin, built);
    let plan: Plan;
    try {
      plan = await planComposition({ package: BUILTIN, composition: String(built.decl["composition"]) }, packages, ARCH_SUBJECT, built.params, this.path.identityName(), (p, n, b) => this.named(p, n, b));
    } catch (err) {
      this.refuseView(`${PANEL}architecture`, "architecture", label, (err as Error).message);
      return undefined;
    }
    return this.showPlanned(`${PANEL}architecture`, label, BUILTIN, plan, loaded, packages, {});
  }

  /**
   * open@1 for the architecture view: a declaration of an admitted package, read-only (src/arch/reveal.ts). What was
   * shown goes into the panel's looked-at list; a refusal says why and shows nothing.
   */
  async revealArch(t: ArchTarget, opened?: (ref: string) => void): Promise<string> {
    if (t.kind === "scope") return this.openScope(t.name ?? "");
    // an incoming claim: its Claim page (read-only), through the shell's own open
    if (t.kind === "claimpage") return this.path.open({ uri: `https://kton.dev/o/${t.name ?? ""}`, claimPage: true });
    if (t.kind === "claim") {
      const text = this.claimJson.get(t.name ?? "");
      if (text === undefined) return "not opened: this window lists no such claim in a scope panel";
      if (!this.ui.openText) return "not opened: this host cannot show text";
      const title = `claim/${(t.name ?? "").slice(0, 8)}`;
      const said = await this.ui.openText(title, text, "json");
      if (said.startsWith("Opened ")) opened?.(`kton-decl:${title}`);
      return said;
    }
    if (!this.loaded) return "not opened: the packages are not read yet";
    const r = revealText(t, this.loaded, this.listing);
    if (typeof r === "string") return `not opened: ${r}`;
    if (!this.ui.openText) return "not opened: this host cannot show text";
    const said = await this.ui.openText(r.title, r.text, r.language);
    if (said.startsWith("Opened ")) opened?.(`kton-decl:${r.title}`);
    return said;
  }

  /** the labels of the scopes the view listed (seed id -> name), the template names and key names it read: for the scope panel */
  private scopeLabels = new Map<string, string>();
  /** a branch's label (and the text its row shows) -> its seeds: one per signing key (ADR-031) */
  private scopeGroups = new Map<string, string[]>();
  private archTemplates: string[] = [];
  private archNames: Readonly<Record<string, string>> = {};
  /** the JSON of each claim a scope panel lists (by 64 hex): what an Open act shows */
  private claimJson = new Map<string, string>();

  /**
   * The claims of one scope (the Open of a Scopes row), newest first, with the chain state from the cockpit's seal verdict.
   * The scope is a label the view listed or a 64-hex seed id; anything else is named, not guessed.
   */
  async openScope(input: string): Promise<string> {
    const group = this.scopeGroups.get(input);
    const one = group ? undefined : scopeHex(input, this.scopeLabels);
    const hexes = group ? group.map((id) => id.replace(/^sha256:/, "")) : one ? [one] : [];
    const hex = hexes[0];
    if (!hex) return `not opened: ${input === "" ? "(no scope)" : input} is not a scope this window can resolve`;
    if (!this.builtin || !this.loaded) return "not opened: the packages are not read yet";
    const label = group ? (this.scopeLabels.get(input) ?? input) : (this.scopeLabels.get(`sha256:${hex}`) ?? hex.slice(0, 8));
    const part = async <T>(read: () => Promise<{ ok: true; value: T } | { ok: false; refusal: { reason: string } }>): Promise<{ ok: true; value: T } | { ok: false; message: string }> => {
      try {
        const out = await read();
        return out.ok ? out : { ok: false, message: `the cockpit refused: ${out.refusal.reason}` };
      } catch (e) {
        return { ok: false, message: (e as Error).message };
      }
    };
    // each seed is read on its own (its claims, their fields, its chain's seal verdict); a branch's seeds are then one table
    const readSeed = async (h: string) => {
      const bind = { SCOPE: { type: "iri" as const, value: claimIri(h) } };
      const ask = (name: string, sparql: string) => this.t.ask({ query: "sparql", sparql, bindTerms: bind, format: "sparql-results+json", timeoutSeconds: 110 }, { supersede: `arch:${name}:${h.slice(0, 8)}` });
      const [claims, fields, seal] = await Promise.all([
        part(() => ask("scope-claims", SCOPE_CLAIMS)),
        part(() => ask("scope-fields", SCOPE_FIELDS)),
        part(() => this.t.ask({ query: "scope", ref: `sha256:${h}`, format: "sparql-results+json", timeoutSeconds: 110 }, { supersede: `arch:scope-seal:${h.slice(0, 8)}` })),
      ]);
      const table = claims.ok ? scopeClaims(claims.value, fields.ok ? fields.value : undefined, { names: this.archNames, templates: this.archTemplates, scope: `sha256:${h}` }) : undefined;
      return { table, claimsError: claims.ok ? "" : claims.message, seal: seal.ok ? { ok: true as const, value: sealOf(seal.value) } : seal };
    };
    const reads = await Promise.all(hexes.map(readSeed));
    const failedRead = reads.find((x) => !x.table);
    const sealFailed = reads.find((x) => !x.seal.ok)?.seal as { ok: false; message: string } | undefined;
    const table = failedRead ? undefined : reads.length === 1 ? reads[0]?.table : mergeScopeClaims(reads.map((x) => x.table as ScopeClaims));
    const built = scopeComposition({
      label,
      hex,
      claims: table ? { ok: true, value: table } : { ok: false, message: failedRead?.claimsError ?? "" },
      seal: sealFailed ?? { ok: true, value: mergeSeals(reads.map((x) => (x.seal.ok ? x.seal.value : undefined))) },
      names: this.archNames,
    });
    if (table) for (const [k, v] of table.json) this.claimJson.set(k, v);
    this.synthetic.set(built.query, built.answer);
    const packages = withScope(this.loaded, this.builtin, built);
    let plan: Plan;
    try {
      plan = await planComposition({ package: BUILTIN, composition: built.name }, packages, ARCH_SUBJECT, {}, this.path.identityName(), (p, n, b) => this.named(p, n, b));
    } catch (err) {
      return `not opened: the claims of ${label} cannot be shown: ${(err as Error).message}`;
    }
    const host = this.showPlanned(`${PANEL}${built.name}`, `Claims · ${label}`, BUILTIN, plan, this.loaded, packages, {});
    return host ? `Opened the claims of ${label}` : `not opened: the claims of ${label} cannot be shown`;
  }

  /** The tooltip of a package's Home row: the day its loaded revision was sealed (display only; nothing orders by it). None without sealedAt in the listing. */
  private sealedTooltip(pkg: MirrorPackage): { tooltip?: string } {
    const row = this.listing?.packages.find((p) => p.name === pkg.name && p.revision === pkg.revision);
    const day = sealedDate(row?.sealedAt);
    return day ? { tooltip: `${pkg.name} ${row?.label ?? ""}: sealed ${dayLocal(day)} (revision ${pkg.revision.replace(/^sha256:/, "").slice(0, 8)})`.replace("  ", " ") } : {};
  }

  /** Home: the packages, what they declare, what was refused and why, and the tiles. */
  homeNodes(): TreeNode[] {
    if (this.error) return [{ id: "pkgs", label: "Packages", description: "cannot be read", tooltip: this.error, children: [{ id: "pkgs:error", label: this.error }] }];
    const l = this.loaded;
    if (!l || (Object.keys(l.packages).length === 0 && l.refusals.length === 0 && l.notAdmitted.length === 0)) return [];
    const { rendered, listed: all } = partition(l.entries);
    // guard rules (finding-source) have their own node with their state; the rest of the listed ones as before
    const findings = all.filter((e) => e.slot === "finding-source");
    const listed = all.filter((e) => e.slot !== "finding-source");
    const children: TreeNode[] = [
      ...Object.keys(l.packages).sort().map((name) => ({ id: `pkg:${name}`, label: name, description: "admitted", ...this.sealedTooltip(l.packages[name] as MirrorPackage), children: rendered.filter((e) => e.package === name).map((e) => ({ id: `slot:${entryKey(e)}`, label: e.label, description: e.slot, ...(e.slot === "review-view" ? { tooltip: "A review view opens for a waiting proposal: click to open it for one", command: { id: ENTRY_CMD, args: [entryKey(e)] } } : {}) })) })),
      ...l.refusals.map((r, i) => ({ id: `ref:${i}:${r.package}`, label: r.package, description: `refused: ${r.code}`, tooltip: r.reason, children: [{ id: `ref:${i}:why`, label: r.reason, description: r.file }] })),
      // one row per name: several installed versions of a package that is not admitted share its name, and a tree id
      // may be registered only once (a second `na:<name>` is refused by VS Code with an error on every load)
      ...notAdmittedRows(l.notAdmitted, Object.keys(l.packages)),
      ...listed.map((e) => ({ id: `listed:${entryKey(e)}`, label: `${e.package}: ${e.label}`, description: "not rendered", tooltip: e.why })),
    ];
    const tiles = rendered.filter((e) => e.slot === "home-tile").map((e) => ({ id: `tile:${entryKey(e)}`, label: e.label, description: this.numbers.get(entryKey(e)) ?? "…" }));
    const rules: TreeNode[] = findings.length
      ? [{
          id: "rules",
          label: "Guard rules",
          description: this.guardMode === "off" ? `${findings.length} · off` : String(findings.length),
          collapsed: true,
          children: findings.map((e) => {
            const s = this.rules.get(entryKey(e));
            const why = s && "why" in s ? `\nNot run: ${s.why}` : "";
            const unchecked = this.guardMode === "off" ? "not checked (kton.home.guardRules is off)" : "not checked (expand to check)";
            return { id: `rule:${entryKey(e)}`, label: e.label, description: s ? ruleText(s) : unchecked, tooltip: `${e.label}\n${e.package} · query ${e.query ?? "(none)"}${s && "n" in s ? `\n${s.n} finding(s) at the last poll` : ""}${why}` };
          }),
        }]
      : [];
    return [...tiles, ...rules, { id: "pkgs", label: "Packages", description: `${Object.keys(l.packages).length} admitted${l.refusals.length ? ` · ${l.refusals.length} refused` : ""}`, children }];
  }

  /** status-item entries: label: number, for the status bar. */
  statusText(): string | undefined {
    const e = (this.loaded?.entries ?? []).filter((x) => x.slot === "status-item");
    return e.length ? e.map((x) => this.lines.get(entryKey(x))?.text ?? `${x.label}: ${this.numbers.get(entryKey(x)) ?? "…"}`).join(" · ") : undefined;
  }

  /** The status bar's tooltip for the status-item entries: each one's label and, for a line, its row. */
  statusTooltip(): string {
    const e = (this.loaded?.entries ?? []).filter((x) => x.slot === "status-item");
    return e.map((x) => {
      const l = this.lines.get(entryKey(x));
      return l ? `${x.label} (${x.package})${l.stale ? " · stale" : ""}\n${l.tooltip}` : `${x.label} (${x.package})`;
    }).join("\n\n") || "status-item entries of the admitted packages";
  }

  /** The keys of the review-view entries that apply to a subject, in their order. */
  reviewEntriesFor(s: Subject): string[] {
    return (this.loaded?.entries ?? []).filter((e) => e.slot === "review-view" && applies(e, s)).map(entryKey);
  }

  /**
   * ADR-035 §5, step 1: a review view takes over a claim's decision only when its entry names its control and its
   * `when.type` is the claim's type; that control, when it is of kind decision. A review view whose `when` names no type
   * shows the claim and never takes over its decision.
   */
  decisionControlFor(s: Subject): Control | undefined {
    if (!s.type) return undefined;
    for (const e of this.loaded?.entries ?? []) {
      if (e.slot !== "review-view" || !e.control || e.when?.type === undefined || !applies(e, s)) continue;
      const c = this.loaded?.controls.get(`${e.package}/${e.control}`);
      if (c?.kind === "decision") return c;
    }
    return undefined;
  }

  /** What a package's template declares it answers (ktonpkg's template field `answers`: the template name of the claims it answers). */
  templateAnswers(pkg: string, template: string): string | undefined {
    const a = this.loaded?.packages[pkg]?.templates[template]?.decl["answers"];
    return typeof a === "string" && a !== "" ? a : undefined;
  }

  /**
   * The template a claim of this type is a claim of (its predicate), as the admitted packages declare it: the one of
   * `prefer` (the package the claim's row came from) first.
   */
  templateOfType(type: string | undefined, prefer?: string): { readonly package: string; readonly name: string } | undefined {
    if (!type) return undefined;
    const found: Array<{ package: string; name: string }> = [];
    for (const [pkg, p] of Object.entries(this.loaded?.packages ?? {})) {
      for (const [name, t] of Object.entries(p.templates ?? {})) if (t.decl["predicate"] === type) found.push({ package: pkg, name });
    }
    return found.find((f) => f.package === prefer) ?? found[0];
  }

  /** ADR-035 §5, step 2: the controls of kind decision whose template declares that it answers `template`, by package. */
  answeringControls(template: string): Control[] {
    return [...(this.loaded?.controls.values() ?? [])].filter((c) => c.kind === "decision" && this.templateAnswers(c.package, c.template) === template).sort((a, b) => a.package.localeCompare(b.package) || a.name.localeCompare(b.name));
  }

  /** The review-view / record-view entries for a subject: children of its node (a click opens the panel). */
  slotNodes(s: Subject): TreeNode[] {
    return (this.loaded?.entries ?? []).filter((e) => (e.slot === "review-view" || e.slot === "record-view") && applies(e, s)).map((e) => ({ id: `rv:${s.id}:${entryKey(e)}`, label: slotLabel(e), description: e.package, tooltip: `${e.slot} of ${e.package} (${e.file})`, command: { id: SLOT_CMD, args: [entryKey(e), s] } }));
  }

  /** Open an entry for a subject in its panel (a second open with a new subject updates it, C1.5). */
  async openSlot(key: string, s: Subject): Promise<CompositionHost | LeafHost | undefined> {
    // the output channel says when an open starts and how it ended, so a panel that never shows can be told from one that waits on the ask gate
    // (the plan asks named queries through it) or was refused (FLAKE-531): "planning" without a "shown" or a refusal is an open still waiting
    this.ui.log(`open ${key}: planning`);
    let shown: CompositionHost | LeafHost | undefined;
    try {
      shown = await this.openSlotPlanned(key, s);
    } catch (err) {
      // a throw inside the open ends it too: without this line "planning" alone would read as an open still waiting
      this.ui.log(`open ${key}: failed: ${(err as Error)?.message ?? String(err)}`);
      throw err;
    }
    if (shown) {
      this.ui.log(`open ${key}: shown`);
      this.noteViewShown(key);
    }
    return shown;
  }

  /** open@1 for a view of an admitted package (viewOf): in its own tab, as from the list of views. undefined: not such a target. */
  async openViewTarget(uri: unknown): Promise<string | undefined> {
    if (typeof uri === "string" && uri.startsWith("view:") && !this.loaded) return "not opened: the packages are not read yet";
    const e = viewOf(uri, this.loaded?.entries ?? []);
    if (e === undefined) return undefined;
    if (typeof e === "string") return `not opened: ${e}`;
    return (await this.openSlot(entryKey(e), viewSubject(e))) ? `Opened ${e.label}` : `not opened: ${e.label} (the message says why)`;
  }

  /** The packages whose view this window has shown, by a click or on start (kept in the window's own state, never in a registry). */
  private viewsShown(): ShownView[] {
    const v = this.ui.memo?.get(VIEWS_SHOWN);
    return Array.isArray(v) ? v.filter((x): x is ShownView => typeof (x as ShownView | null)?.package === "string") : [];
  }
  private noteViewShown(key: string): void {
    const e = this.loaded?.entries.find((x) => entryKey(x) === key);
    if (!e || !isView(e)) return;
    const had = this.viewsShown();
    if (had.some((v) => v.package === e.package)) return;
    const at = this.firstSealedAt(e.package);
    this.ui.memo?.set(VIEWS_SHOWN, [...had, { package: e.package, ...(at ? { sealedAt: at } : {}) }].slice(-VIEWS_SHOWN_MAX));
  }
  /**
   * When a package was first sealed: the earliest seal date of its installed revisions (the same package id as the one in use), so a
   * correction sealed later does not make it newer. With only the corrected revision installed it is that one's.
   */
  private firstSealedAt(name: string): string | undefined {
    const rows = this.listing?.packages ?? [];
    const id = rows.find((p) => p.name === name && p.revision === this.loaded?.packages[name]?.revision)?.package;
    const dates = rows.filter((p) => p.package === id && p.name === name).flatMap((p) => (p.sealedAt ? [p.sealedAt] : []));
    return dates.sort((a, b) => Date.parse(a) - Date.parse(b))[0];
  }

  /**
   * kton.home.openViewOnStart: the newest matching package's view opens when this window has not shown it (viewToOpen); a view shown
   * before stays as the person left it, open or closed. True when one opened now.
   */
  async openViewOnStart(pattern: string): Promise<boolean> {
    const { any, entry: e } = viewToOpen(this.loaded?.entries ?? [], pattern, (name) => this.firstSealedAt(name), this.viewsShown());
    if (!any) this.ui.log(`open on start: no installed view matches ${pattern} (kton.home.openViewOnStart)`);
    if (!e) return false;
    this.ui.log(`open on start: ${entryKey(e)} (kton.home.openViewOnStart ${pattern})`);
    return !!(await this.openSlot(entryKey(e), viewSubject(e)));
  }

  /** the tabs being filled after a reload: one the person closes meanwhile stays closed */
  private readonly restoring = new Set<string>();
  /** A window reload brought this panel's tab back empty: its view is shown in it again; a tab whose view is gone is closed. */
  async restoreView(panel: string): Promise<void> {
    const key = panel.slice(PANEL.length);
    const e = this.loaded?.entries.find((x) => entryKey(x) === key);
    if (e && isView(e)) {
      this.ui.log(`open after a reload: ${key}`);
      this.restoring.add(panel);
      try {
        if (await this.openSlot(key, viewSubject(e)).catch(() => undefined)) return;
      } finally {
        this.restoring.delete(panel);
      }
    } else this.ui.log(`open after a reload: ${key} is no installed view any more: its tab is closed`);
    this.ui.closePanel(panel);
  }

  private async openSlotPlanned(key: string, s: Subject): Promise<CompositionHost | LeafHost | undefined> {
    const e = this.loaded?.entries.find((x) => entryKey(x) === key);
    if (!e || !this.loaded) {
      this.ui.error(`No admitted package declares ${key}.`);
      this.ui.log(`open ${key}: refused: no admitted package declares it`);
      return undefined;
    }
    // an area (activity + area) opens on its records scope, from the QM areas node: a `when` it declares must say
    // scope; one without a `when` (ktonpkg does not ask for it on an activity) applies to its scope subject
    if (!(e.area && e.when === undefined && s.kind === "scope") && !applies(e, s)) {
      this.ui.error(`${e.label} does not accept this subject (${s.kind}${s.type ? ` ${s.type}` : ""}).`);
      this.ui.log(`open ${key}: refused: it does not accept this subject (${s.kind})`);
      return undefined;
    }
    const loaded = this.loaded;
    if (e.area) return this.openArea(key, { ...e, area: e.area }, s, loaded, "area");
    const leaf = e.viewer ? loaded.packages[e.package]?.leaves[e.viewer] : undefined;
    if (leaf) return this.openLeaf(key, e, s, leaf, loaded);
    // the entry's records scope (ktonpkg v0.9.11, the area's shape): its acts sign into it, as an area's do
    const records = e.scopes?.records;
    if (records !== undefined && !SCOPE_LABEL.test(records)) {
      this.refuseView(`${PANEL}${key}`, `${e.package}/${e.composition ?? key}`, e.label, `its scopes.records ${JSON.stringify(records)} is not a scope label`);
      return undefined;
    }
    let plan: Plan;
    try {
      plan = await planEntry(e, s, loaded, this.path.identityName(), (p, n, b) => this.named(p, n, b), this.builtin);
    } catch (err) {
      this.refuseView(`${PANEL}${key}`, `${e.package}/${e.composition ?? key}`, e.label, (err as Error).message);
      return undefined;
    }
    plan = await this.withReviewState(plan);
    return this.showPlanned(`${PANEL}${key}`, e.label, e.package, plan, loaded, this.builtin ? { ...loaded.packages, [BUILTIN]: this.builtin } : loaded.packages, { ...(records ? { scope: records } : {}), scopes: scopesOf(e.scopes), ...(e.scopes?.narrow ? { narrow: scopesOf(e.scopes) } : {}), restorable: isView(e) });
  }

  /**
   * An area (S6): the built-in area composition for the scope, or the record composition for one record
   * (opened from the list, list → record). The same code for every area; the declaration says what to show.
   */
  private async openArea(key: string, e: SlotEntry & { area: AreaDecl }, s: Subject, loaded: Loaded, which: "area" | "record"): Promise<CompositionHost | undefined> {
    if (!this.builtin) {
      this.refuseView(`${PANEL}${key}`, `${e.package}/${e.composition ?? key}`, e.label, "this shell carries no area blocks.");
      return undefined;
    }
    const built = which === "area" ? areaComposition(e, loaded) : recordComposition(e, loaded);
    const packages = withBuiltin(loaded, this.builtin, built);
    let plan: Plan;
    try {
      plan = await planComposition({ package: BUILTIN, composition: String(built.decl["composition"]) }, packages, s, built.params, this.path.identityName(), (p, n, b) => this.named(p, n, b));
    } catch (err) {
      this.refuseView(`${PANEL}${key}`, `${e.package}/${e.composition ?? key}`, e.label, (err as Error).message);
      return undefined;
    }
    const a = e.area;
    if (a.scopes?.records !== undefined && !SCOPE_LABEL.test(a.scopes.records)) {
      this.refuseView(`${PANEL}${key}`, `${e.package}/${e.composition ?? key}`, e.label, `its scopes.records ${JSON.stringify(a.scopes.records)} is not a scope label`);
      return undefined;
    }
    const panel = which === "area" ? `${PANEL}${key}` : `${PANEL}${key}#record`;
    const label = which === "area" ? e.label : `${e.label}: ${s.iri.split("/").pop() ?? s.iri}`;
    plan = await this.withReviewState(plan);
    return this.showPlanned(panel, label, e.package, plan, loaded, packages, {
      revisions: built.packages,
      scopes: scopesOf(a.scopes),
      ...(a.scopes?.narrow ? { narrow: scopesOf(a.scopes) } : {}),
      ...(a.scopes?.records ? { scope: a.scopes.records } : {}),
      // list → record: a row of the area's list opens that record. Its subject (what the actions are about) is the
      // record's latest claim as the area's record query answers it here, never a claim the frame names (S6.8).
      open: async (target) => {
        if (target["claimPage"]) return this.path.open(target); // an approval's marker: its Claim page, not a record
        const uri = typeof target["uri"] === "string" ? target["uri"] : "";
        const terms = which === "area" && /^https?:\/\//.test(uri) ? recordTerms(a, loaded, e.package, uri) : undefined;
        if (!terms || !a.record) return this.path.open(target);
        const r = (await this.named(e.package, a.record, terms)) as { results?: { bindings?: Array<Record<string, { value?: string }>> } };
        const rows = r.results?.bindings ?? [];
        // one current record: every row names the same claim (a record query may answer one row per field)
        const claims = [...new Set(rows.map((x) => x["claim"]?.value ?? ""))];
        const claim = rows.length >= 1 && claims.length === 1 ? /^https:\/\/kton\.dev\/o\/([0-9a-f]{64})$/.exec(claims[0] as string)?.[1] : undefined;
        if (!claim) return `${uri} is not one current record of ${e.label} (${rows.length} rows): nothing opened`;
        const opened = await this.openArea(key, e, { kind: "claim", iri: uri, id: `sha256:${claim}`, claim: `sha256:${claim}` }, loaded, "record");
        return opened ? `Opened ${uri}` : `${uri} cannot be shown`;
      },
      // whether an approval counts is the shell's decision over ?signer (S6.12): a column added to the answer
      ...(a.approvals ? { annotate: { package: e.package, query: a.approvals } } : {}),
    });
  }

  /**
   * requireReviewed: the commits under the act's rerun (repo, head) since the last reviewed state, each with its review
   * from the use's reviews query. Shown in the use's options (`blocked` "<control>|<reason>", `reviewed` the lines), so
   * the block draws its act disabled with the reason; checked again when the act runs.
   */
  private async reviewState(pkg: string, r: RequireReviewed): Promise<{ blocked?: string; lines: string[] }> {
    if (!this.path.reviewedState) return { blocked: "the commits under this rerun cannot be checked: no sources on this host", lines: [] };
    let reviews: Array<Record<string, { value?: string }>> = [];
    try {
      const a = (await this.named(pkg, r.reviews, {})) as { results?: { bindings?: Array<Record<string, { value?: string }>> } };
      reviews = a.results?.bindings ?? [];
    } catch (e) {
      return { blocked: `the commits under this rerun cannot be checked: ${(e as Error).message}`, lines: [] };
    }
    let base: string | undefined;
    if (r.base === UPSTREAM) base = UPSTREAM;
    else if (r.base) {
      try {
        const b = (await this.named(pkg, r.base, {})) as { results?: { bindings?: Array<Record<string, { value?: string }>> } };
        base = b.results?.bindings?.[0]?.["commit"]?.value;
      } catch (e) {
        return { blocked: `the commits under this rerun cannot be checked: ${(e as Error).message}`, lines: [] };
      }
      if (!base) return { blocked: `the commits under this rerun cannot be checked: ${r.base} names no commit the last run ran at`, lines: [] };
    }
    const s = await this.path.reviewedState(r.repo, r.head, (sha) => {
      const t = reviewedSha(sha, reviews);
      return t === "no review found" ? undefined : t;
    }, base);
    return reviewedLines(s, r.head);
  }

  /**
   * A push block's model (src/push.ts): head's commits not on origin/<head> (requireReviewed with base "@upstream", the
   * repository and branch from the use's options) with the reviews of the use's reviews query. Never throws: a failure is the
   * model's reason.
   */
  async pushModel(pkg: string, o: Readonly<Record<string, unknown>>, actId?: string, holes?: Readonly<Record<string, unknown>>, label?: string): Promise<PushModel> {
    const [repo, head, reviewsQ] = ["repo", "head", "reviews"].map((k) => (typeof o[k] === "string" ? (o[k] as string).trim() : ""));
    const name = typeof o["title"] === "string" ? (o["title"] as string) : label;
    const fail = (why: string) => pushModel({ repo: repo ?? "", ...(name ? { name } : {}), branch: head ?? "", st: { why }, reviews: [], now: Date.now() });
    if (!repo || !head || !reviewsQ) return fail("the push block needs its options repo, head and reviews");
    if (!this.path.reviewedState) return fail("the commits cannot be checked: no sources on this host");
    let reviews: Array<Record<string, { value?: string }>> = [];
    try {
      const a = (await this.named(pkg, reviewsQ, {})) as { results?: { bindings?: Array<Record<string, { value?: string }>> } };
      reviews = a.results?.bindings ?? [];
    } catch (e) {
      return fail(`the reviews cannot be read: ${(e as Error).message}`);
    }
    const st = await this.path.reviewedState(repo, head, (sha) => {
      const t = reviewedSha(sha, reviews);
      return t === "no review found" ? undefined : t;
    }, UPSTREAM);
    const m = { ...pushModel({ repo, ...(name ? { name } : {}), branch: head, st, reviews, now: Date.now() }), ...(actId ? { actId } : {}) };
    // the act pushes what its holes say: a mismatch with the block's repository and branch is said up front, not only at run time
    if (holes && m.act && (holes["repo"] !== repo || holes["branch"] !== head)) return { ...m, act: { label: m.act.label, disabled: `the act's holes (repo ${holes["repo"] ?? "-"}, branch ${holes["branch"] ?? "-"}) are not the block's ${repo}@${head}` } };
    return m;
  }

  /** The names this window answers to, the first one shown ("$me" in a block's options): the identity's name, its signer label, the person key's names and id. */
  private meNames(): string[] {
    const own = this.path.identityName();
    const names = this.path.identityNames?.() ?? [own, `${own}-claims`];
    return [...new Set(names.filter((n) => n !== "" && n !== "-claims"))];
  }

  private async withReviewState(plan: Plan): Promise<Plan> {
    // a rows filterDefault "$me" is resolved here, never in the frame: the host says who this window is (filterMe)
    const named = plan.uses.map((u0) => {
      const o0 = (u0 as { options?: Record<string, unknown> }).options;
      const wantsMe = o0?.["filterDefault"] === "$me" || (Array.isArray(o0?.["filters"]) && (o0?.["filters"] as unknown[]).some((f) => /=\s*\$me\s*$/.test(String(f))));
      return wantsMe ? ({ ...u0, options: { ...o0, filterMe: this.meNames() } } as typeof u0) : u0;
    });
    const uses = await Promise.all(named.map(async (u) => {
      const o = (u as { options?: Record<string, unknown> }).options;
      // a push block: its model (the commits not on origin/<branch> and their reviews), not the sign gate's lines
      if (isJobsUse(u)) return { ...u, options: { ...o, jobs: this.jobsModelFor((o ?? {}) as JobsOptions, `${plan.root.package}/${plan.root.composition}`) } };
      if (isPushUse(u)) return { ...u, options: { ...o, push: await this.pushModel(((u as { query?: { package?: string } }).query?.package) ?? plan.root.package, o ?? {}, hostActId(u), hostActHoles(u), useLabel(u)) } };
      const r = requireReviewedOf(o);
      if (!r) return u;
      const pkg = ((u as { query?: { package?: string } }).query?.package) ?? plan.root.package;
      const st = await this.reviewState(pkg, r);
      return { ...u, options: { ...o, reviewed: st.lines, ...(st.blocked ? { blocked: `${r.control ?? "*"}|${st.blocked}` } : {}), ...(r.when ? { blockedWhen: r.when } : {}) } };
    }));
    return { ...plan, uses } as Plan;
  }

  /** Show a planned composition in its panel, with a host whose backend is the window's. */
  private showPlanned(
    panel: string,
    label: string,
    pkg: string,
    plan0: Plan,
    loaded: Loaded,
    packages: Readonly<Record<string, MirrorPackage>>,
    opts: { revisions?: readonly string[]; scope?: string; open?: Backend["open"]; annotate?: { package: string; query: string }; scopes?: readonly string[]; narrow?: readonly string[]; restorable?: boolean },
  ): CompositionHost | undefined {
    if (this.restoring.delete(panel) && !this.ui.openPanels().includes(panel)) {
      this.ui.log(`open after a reload: ${panel.slice(PANEL.length)}: its tab was closed meanwhile`);
      return undefined;
    }
    let plan = plan0;
    const viewers = new Map<string, LoadedViewer>();
    for (const p of Object.values(packages)) for (const v of Object.values(p.viewers)) viewers.set(v.module, v);
    const used = [...new Set(plan.uses.map((u) => (u as { module?: string }).module))].map((m) => viewers.get(m ?? "")).filter((v): v is LoadedViewer => !!v);
    let host: CompositionHost | undefined;
    let me: OpenPanel | undefined;
    let shown: ReturnType<CompositionUi["showComposition"]>;
    try {
      shown = this.ui.showComposition(panel, label, used, (m) => void host?.onMessage(m), opts.restorable === true);
    } catch (err) {
      this.refuseView(panel, pkg, label, (err as Error).message);
      return undefined;
    }
    this.problems?.clear(`view:${panel}`);
    if (panel.startsWith(PANEL)) this.problems?.clear(`view:entry:${panel.slice(PANEL.length)}`);
    // the frame imports each module from where the host serves its checked tree
    // a narrowed view's empty state names the scope it reads ("No requests in qm-a yet."), following the existing wording
    if (opts.narrow?.length) plan = { ...plan, uses: plan.uses.map((u) => withScopeEmpty(u, [...new Set(opts.narrow)])) } as Plan;
    plan = { ...plan, uses: plan.uses.map((u) => ({ ...u, module: shown.urls.get((u as { module?: string }).module ?? "") ?? "" })) } as Plan;
    const annotate = opts.annotate;
    const cites = new Map<string, Promise<ReturnType<typeof artifactsOf>>>();
    // a narrowed entry (scopes.narrow): its queries ask for these scopes only, and its read set follows the claim graphs of its answers
    const narrow = opts.narrow ? [...new Set(opts.narrow)] : undefined;
    const wideUses = new Set<string>();
    const narrowed: NarrowedReads | undefined = narrow?.length ? { scopes: new Set(narrow), byUse: new Map() } : undefined;
    // push blocks (viewers/push): their model is read again after a push, on Refresh, and checked again when the act runs
    const pushUses = plan.uses.filter(isPushUse).map((u) => ({ key: u.key, pkg: (u as { query?: { package?: string } }).query?.package ?? plan.root.package, o: ((u as { options?: Record<string, unknown> }).options ?? {}), act: hostActId(u), holes: hostActHoles(u), label: useLabel(u) }));
    const jobsUses = plan.uses.filter(isJobsUse).map((u) => ({ key: u.key, o: ((u as { options?: JobsOptions }).options ?? {}) as JobsOptions, root: `${plan.root.package}/${plan.root.composition}` }));
    const lastPush = new Map<string, PushModel>(pushUses.map((p) => [p.key, p.o["push"] as PushModel]));
    const rereadPush = async (key: string): Promise<PushModel | undefined> => {
      const p = pushUses.find((x) => x.key === key);
      if (!p) return undefined;
      const m = await this.pushModel(p.pkg, p.o, p.act, p.holes, p.label);
      lastPush.set(key, m);
      host?.servePushRow(key, { repo: m.repo, branch: m.branch, target: m.target, ...(m.headSha ? { sha: m.headSha } : {}) });
      host?.setUseOptions(key, { push: m });
      return m;
    };
    const backend: Backend = {
      query: async (p, name, terms, use) => {
        // a block's newer ask drops its older one still waiting in the window's queue (a reader moving through items)
        const nk: NarrowAsk | undefined = narrowed && narrow
          ? {
              graphs: narrow,
              onGraphs: (g) => (g ? narrowed.byUse.set(use ?? "", g) : narrowed.byUse.delete(use ?? "")),
              isWide: () => wideUses.has(use ?? ""),
              onWide: () => {
                wideUses.add(use ?? "");
                narrowed.byUse.delete(use ?? "");
                host?.setReads([]);
              },
            }
          : undefined;
        const r0 = await this.named(p, name, terms, use !== undefined ? `${panel}#${use}` : undefined, (w) => host?.setWarning(warningLine(w)?.text ?? ""), nk);
        // columns the shell adds from the use's options: what a text cites (resolved against a named query of the same
        // package, asked once per panel) and where decisions on one thing differ
        const uo = (plan0.uses.find((u) => u.key === use) as { options?: Record<string, unknown> } | undefined)?.options;
        const co = citeOptions(uo);
        const dof = differsOptions(uo);
        let r = r0;
        if (co) {
          const k = `${p}/${co.query}`;
          let arts = cites.get(k);
          if (!arts) {
            arts = this.named(p, co.query, {}).then(artifactsOf);
            cites.set(k, arts);
            arts.catch(() => cites.delete(k));
          }
          r = withCitations(r, co, await arts);
        }
        if (dof) r = withDiffers(r, dof);
        const cb = changesOptions(uo);
        if (cb) {
          let reviews: Array<Record<string, { value?: string }>> = [];
          if (cb.reviews) {
            const rv = (await this.named(p, cb.reviews, {})) as { results?: { bindings?: Array<Record<string, { value?: string }>> } };
            reviews = rv.results?.bindings ?? [];
          }
          r = await withChanges(r, cb, this.path.changes, reviews);
        }
        const counted = annotate && p === annotate.package && name === annotate.query ? await this.withCounts(r) : r;
        const al = approvalLinesOf(uo);
        const shown = await this.withApprovals(al ? await this.withLines(counted, al) : counted);
        const done = this.path.thumb ? withThumbs(shown, this.path.thumb) : shown;
        // a cut answer stays marked through the columns the shell adds to it
        const cut = r0 as { truncated?: boolean; limit?: number; unreadSources?: unknown };
        const kept = cut.truncated && done && typeof done === "object" && !(done as { truncated?: boolean }).truncated ? { ...(done as object), truncated: true, limit: cut.limit } : done;
        // the same for the sources left out: they stay marked through the columns the shell adds
        return cut.unreadSources && kept && typeof kept === "object" && !(kept as { unreadSources?: unknown }).unreadSources ? { ...(kept as object), unreadSources: cut.unreadSources } : kept;
      },
      bytes: (p, hash) => this.t.uiCat(p, hash),
      open: opts.open ?? ((target) => this.path.open(target, (ref) => me && noteOpened(me, ref))),
      act: this.actFor(panel, label, () => me, opts.scope),
      actBatch: this.batchFor(panel, label, () => me, opts.scope),
      ...(this.path.host ? { host: this.path.host } : {}),
      ...(pushUses.length
        ? {
            push: {
              check: async (use: string) => {
                const before = lastPush.get(use);
                const m = await rereadPush(use);
                if (!m) return { ok: false as const, why: "Not pushed: this block is not a push block" };
                if (m.state === "unavailable") return { ok: false as const, why: `Not pushed: ${m.act?.disabled ?? m.header}` };
                if (m.state === "nothing") return { ok: false as const, why: `Not pushed: nothing is left to push on ${m.branch}` };
                if (m.act?.disabled) {
                  // what changed since the block was drawn: a commit that came in without a review
                  const seen = new Set((before?.rows ?? []).filter((r) => r.reviewer === undefined).map((r) => r.sha));
                  const fresh = m.rows.filter((r) => r.reviewer === undefined && !seen.has(r.sha)).map((r) => r.short);
                  return { ok: false as const, why: fresh.length ? `Not pushed: ${fresh.slice(0, 3).join(", ")}${fresh.length > 3 ? `, +${fresh.length - 3} more` : ""} came in without review.` : `Not pushed: ${m.act.disabled}` };
                }
                return { ok: true as const, count: m.rows.length, branch: m.branch };
              },
              pushed: async (use: string, count: number, branch: string, ok: boolean) => {
                if (ok) this.ui.statusMessage?.(`Pushed ${count} ${count === 1 ? "commit" : "commits"} to origin/${branch}`);
                // every push block of the window reads again (another block on the same repository and branch shows the push too)
                await this.refreshPush();
              },
            },
          }
        : {}),
      run: (ray, holes, where) => this.startRun(ray, holes, where),
      ...(jobsUses.length ? { jobs: { act: async (use: string, node: string, index: number) => { const j = jobsUses.find((x) => x.key === use); return j ? this.jobsAct(j.o, j.root, node, index) : "this block is not a jobs block"; } } } : {}),
    };
    // blocks that draw their own act buttons (viewer.json rendersActs): their acts go to the frame as blockActs only
    const drawsActs = new Set(plan0.uses.filter((u) => viewers.get((u as { module?: string }).module ?? "")?.decl["rendersActs"] === true).map((u) => u.key));
    // a view with a block that keeps its place (viewer.json keepsState) starts from the window's last state of it
    const keeps = used.some((v) => v.decl["keepsState"] === true) && this.ui.memo ? this.ui.memo : undefined;
    const keepKey = `kton.viewState:${panel}`;
    const support = this.ui.support ? (build: () => Record<string, unknown>) => this.ui.support?.(panel, build) : undefined;
    const view = { package: plan.root.package, composition: plan.root.composition, entry: label };
    const run = opts.scope && /^[A-Za-z0-9_-]+\./.test(opts.scope) ? opts.scope.slice(0, opts.scope.indexOf(".")) : undefined;
    host = new CompositionHost(
      plan,
      loaded,
      backend,
      {
        post: shown.post,
        log: (l) => this.ui.log(l),
        ...(keeps ? { keep: (st: unknown) => keeps.set(keepKey, st) } : {}),
        ...(support ? { changed: () => support(() => supportView({ at: new Date(), identity: this.path.identityName(), view, ...(run ? { run } : {}), state: host?.state, blocks: host?.shown() ?? [], opened: me?.opened ?? [] })) } : {}),
      },
      keeps?.get(keepKey) ?? {},
      drawsActs,
    );
    const acting = plan.uses.flatMap((u) => (u.acts ?? []).map((a) => a.control?.package)).filter((x): x is string => !!x);
    me = { host, package: pkg, revisions: this.revisionsOf(loaded, [pkg, ...acting, ...(opts.revisions ?? [])]), busy: 0, opened: [], ...(opts.annotate || plan0.uses.some((u) => approvalLinesOf((u as { options?: Record<string, unknown> }).options)) ? { approvals: true } : {}), reads: narrowed ? { ...readsOfPlan(plan0, packages, opts.scopes ?? [], !!opts.annotate), narrowed } : readsOfPlan(plan0, packages, opts.scopes ?? [], !!opts.annotate) };
    if (narrow?.length) host.setReads(narrow);
    // a run act over serve stops with the window: its tooltip says so (known once the transport has said whether runs go over serve)
    if (this.t.runsInBackground) void this.t.runsInBackground().then((v) => host?.setBackgroundRuns(v), () => undefined);
    for (const p of pushUses) {
      const m = lastPush.get(p.key);
      if (m) host.servePushRow(p.key, { repo: m.repo, branch: m.branch, target: m.target, ...(m.headSha ? { sha: m.headSha } : {}) });
    }
    // jobs blocks (viewers/jobs): the model is built again whenever the window learns of a run
    if (jobsUses.length) me.jobsRefresh = () => { for (const j of jobsUses) host?.setUseOptions(j.key, { jobs: this.jobsModelFor(j.o, j.root) }); };
    if (pushUses.length) me.pushRefresh = async () => void (await Promise.all(pushUses.map((p) => rereadPush(p.key))));
    // host sources the view reads: the window reads them on the occasions their package declares; a change re-sends the set
    const sources = this.path.host?.sources;
    if (sources) {
      const mine: Watch[] = [];
      for (const u of plan0.uses) {
        if (!u.host) continue;
        const h = host;
        mine.push(sources.watch(u.host, { changed: () => void h?.sourceChanged() }, true));
      }
      me.watches = mine;
      shown.onVisible?.((v) => mine.forEach((w) => w.visible(v)));
      shown.onClosed?.(() => { if (me) letGo(me); });
    }
    this.open(panel, me);
    return host;
  }

  /**
   * An approvals answer with the column `counts`: whether each approval counts, and why (approvalCounts). Each
   * signer's tier is the cockpit's answer for its key id (the shell's own signer query, as for the window's keys),
   * never a column of the package's query.
   */
  private async withCounts(r: unknown): Promise<unknown> {
    const person = this.path.person?.() ?? { keyId: "", personTiers: [] };
    const a = r as { head?: { vars?: string[] }; results?: { bindings?: Array<Record<string, { value?: string }>> } };
    const kids = [...new Set((a.results?.bindings ?? []).map((b) => signerKeyId(b["signer"]?.value)).filter((k): k is string => !!k))];
    const tiers = new Map<string, string>();
    const names = new Map<string, string>();
    for (const kid of kids) {
      const out = await this.t.ask({ query: "sparql", sparql: SIGNER_QUERY, bind: { KEYID: kid }, format: "sparql-results+json", limit: 2 });
      const rows = out.ok ? sparqlResultsOf(out.value).results.bindings : [];
      if (rows.length === 1 && rows[0]?.["tier"]?.value) tiers.set(kid, rows[0]["tier"].value);
      if (rows.length === 1 && rows[0]?.["name"]?.value) names.set(kid, rows[0]["name"].value);
    }
    const bindings = (a.results?.bindings ?? []).map((b) => {
      const counts = approvalCounts({ outcome: b["outcome"]?.value, signer: b["signer"]?.value }, person, (k) => tiers.get(k));
      const out: Record<string, { type: string; value: string }> = { ...b, counts: { type: "literal", value: counts.why } } as never;
      // the marker of a changed file: from what is known now; the cell is drawn at once and the marker follows when asked
      const claim = b["claim"]?.value ?? "";
      if (counts.counts && /^https:\/\/kton\.dev\/o\/[0-9a-f]{64}$/.test(claim)) {
        const kid = signerKeyId(b["signer"]?.value);
        const mark = this.markOf(claim, (kid && names.get(kid)) || "the signer");
        if (mark) {
          out["outcomeMark"] = { type: "literal", value: mark.text };
          out["outcomeMarkTip"] = { type: "literal", value: mark.tip };
        }
      }
      return out;
    });
    const extra = bindings.some((b) => b["outcomeMark"]) ? ["outcomeMark", "outcomeMarkTip"] : [];
    return { ...a, head: { ...a.head, vars: [...(a.head?.vars ?? []), "counts", ...extra] }, results: { ...a.results, bindings } };
  }

  /** the markers of approvals whose signed files changed, by approval claim IRI; an entry older than the generation is asked again */
  private readonly marks = new Map<string, { gen: number; mark?: ApprovalMark }>();
  private readonly marking = new Set<string>();
  private marksGen = 0;
  /** the cockpit refused `ask kept` as an unknown query: no more asks (an older cockpit) */
  private marksOff = false;

  /** The marker known for an approval now (undefined: none, or not known yet); starts the ask in the background when there is none for this generation. */
  private markOf(claim: string, signer: string): ApprovalMark | undefined {
    const known = this.marks.get(claim);
    if (!this.marksOff && (!known || known.gen !== this.marksGen) && !this.marking.has(claim)) void this.askMark(claim, signer);
    return known?.mark;
  }

  /** The day an approval was made, "05.12.", or "" when the cockpit does not say. */
  private async dayOf(claim: string): Promise<string> {
    const when = await this.t.ask({ query: "sparql", sparql: CREATED_QUERY, bindTerms: { C: { type: "iri", value: claim } }, format: "sparql-results+json", limit: 1 }, { background: true });
    if (!when.ok) return "";
    const t = Date.parse(sparqlResultsOf(when.value).results.bindings[0]?.["when"]?.value ?? "");
    return Number.isFinite(t) ? `${String(new Date(t).getUTCDate()).padStart(2, "0")}.${String(new Date(t).getUTCMonth() + 1).padStart(2, "0")}.` : "";
  }

  private async askMark(claim: string, signer: string): Promise<void> {
    this.marking.add(claim);
    const gen = this.marksGen;
    try {
      const out = await this.t.ask({ query: "kept", ref: `sha256:${claim.slice(19)}` }, { background: true });
      if (!out.ok) {
        if (/unknown query/i.test(out.refusal.reason)) this.marksOff = true;
        return;
      }
      const day = await this.dayOf(claim);
      const mark = approvalMark(out.value.kept, signer, day);
      const before = this.marks.get(claim)?.mark;
      this.marks.set(claim, { gen, ...(mark ? { mark } : {}) });
      if ((before?.text ?? "") !== (mark?.text ?? "") || (before?.tip ?? "") !== (mark?.tip ?? "")) this.refreshApprovalViews();
    } catch {
      // an ask that failed leaves the cell as it is; nothing is said on the page
    } finally {
      this.marking.delete(claim);
    }
  }

  /**
   * The markers are asked again: at Refresh, and after a change to a file of the workspace. A claims event is no reason (it cannot
   * change an existing approval's working files, and new approvals are asked anyway as they are uncached).
   */
  refreshMarks(): void {
    this.marksGen++;
    this.refreshApprovalViews();
  }

  /** milliseconds a burst of file changes waits before the markers are asked again */
  marksDebounceMs = 1000;
  private marksTimer: ReturnType<typeof setTimeout> | undefined;

  /**
   * A file of the workspace changed (the host's file watcher, a save): the markers are asked again once the changes stop. The cockpit's
   * own files (.kton/, .git/) are no change of an approved file and never count.
   */
  workspaceFileChanged(relPath: string): void {
    if (/(^|[\\/])(\.kton|\.git)([\\/]|$)/.test(relPath)) return;
    if (this.marksTimer) clearTimeout(this.marksTimer);
    this.marksTimer = setTimeout(() => {
      this.marksTimer = undefined;
      this.refreshMarks();
    }, this.marksDebounceMs);
  }

  // ---- W8 phase 2: the element marker (src/approval-lines.ts) ----
  /** the element markers by approval claim IRI and the head commit they were read at: (approval, head) is asked once */
  private readonly lineMarks = new Map<string, ApprovalMark | null>();
  /** the latest key (claim@head) of each approval, and the generation it was last checked at */
  private readonly lineLatest = new Map<string, { key: string; gen: number }>();
  private readonly lineBusy = new Set<string>();
  private readonly lineRefs = new Map<string, { ref?: string; about?: string }>();

  /**
   * The approvals answer with the element markers known now: a counting approval whose element's lines differ at the checkout's HEAD from
   * the commit its `ref` names gets the cell marker "changed since" (it replaces the whole-file marker). The rest is asked in the background
   * and the view asks again when a marker changes; nothing is said while it is not known.
   */
  private async withLines(r: unknown, cfg: ApprovalLines): Promise<unknown> {
    const a = r as { head?: { vars?: string[] }; results?: { bindings?: Array<Record<string, { type?: string; value?: string }>> } };
    const rows = a.results?.bindings ?? [];
    const todo: Array<{ claim: string; signer: string }> = [];
    const bindings = rows.map((b) => {
      const claim = b["claim"]?.value ?? "";
      const counts = b["counts"]?.value ? b["counts"].value.startsWith("yes") : b["outcome"]?.value === "approved";
      if (!counts || !/^https:\/\/kton\.dev\/o\/[0-9a-f]{64}$/.test(claim)) return b;
      const signer = b["by"]?.value || b["signerLabel"]?.value || "the signer";
      const known = this.lineLatest.get(claim);
      if (!known || known.gen !== this.marksGen) todo.push({ claim, signer });
      const mark = known ? this.lineMarks.get(known.key) : undefined;
      return mark ? { ...b, outcomeMark: { type: "literal", value: mark.text }, outcomeMarkTip: { type: "literal", value: mark.tip } } : b;
    });
    if (todo.length) void this.askLines(cfg, todo);
    const vars = a.head?.vars ?? [];
    const extra = bindings.some((b) => b["outcomeMark"]) ? ["outcomeMark", "outcomeMarkTip"].filter((v) => !vars.includes(v)) : [];
    return { ...a, head: { ...a.head, vars: [...vars, ...extra] }, results: { ...a.results, bindings } };
  }

  private async askLines(cfg: ApprovalLines, todo: ReadonlyArray<{ claim: string; signer: string }>): Promise<void> {
    const fresh = todo.filter((x) => !this.lineBusy.has(x.claim));
    if (!fresh.length || !this.path.sourceHead || !this.path.sourceText) return;
    const gen = this.marksGen;
    for (const x of fresh) this.lineBusy.add(x.claim);
    let changed = false;
    try {
      // the refs and subjects of these approvals: one ask for the batch
      const need = fresh.filter((x) => !this.lineRefs.has(x.claim)).map((x) => x.claim.slice(19));
      if (need.length) {
        for (let i = 0; i < need.length; i += 200) {
          const chunk = need.slice(i, i + 200).filter((h) => /^[0-9a-f]{64}$/.test(h));
          if (!chunk.length) continue;
          const out = await this.t.ask({ query: "sparql", sparql: REFS_QUERY(chunk), format: "sparql-results+json", timeoutSeconds: 60 }, { background: true });
          if (!out.ok) continue;
          for (const row of sparqlResultsOf(out.value).results.bindings) {
            const c = row["claim"]?.value;
            if (c) this.lineRefs.set(c, { ...(row["ref"]?.value ? { ref: row["ref"].value } : {}), ...(row["about"]?.value ? { about: row["about"].value } : {}) });
          }
          for (const h of chunk) if (!this.lineRefs.has(`https://kton.dev/o/${h}`)) this.lineRefs.set(`https://kton.dev/o/${h}`, {});
        }
      }
      const head = await this.path.sourceHead(cfg.repo);
      const sourceText = this.path.sourceText;
      const deps = {
        head: async () => head,
        text: (repo: string, commit: string, path: string) => sourceText(repo, commit, path),
        lines: async (pkg: string, query: string, element: string, commit: string) => {
          const r = (await this.named(pkg, query, { elementIri: { type: "iri", value: element }, commit: { type: "literal", value: commit } }, undefined, undefined, undefined, true)) as { results?: { bindings?: Array<Record<string, { value?: string }>> } };
          return (r.results?.bindings ?? []).map((b) => Object.fromEntries(Object.entries(b).map(([k, v]) => [k, v.value ?? ""])));
        },
      };
      for (const x of fresh) {
        const info = this.lineRefs.get(x.claim) ?? {};
        const key = `${x.claim}@${head ?? "none"}`;
        const before = this.lineLatest.get(x.claim) ? this.lineMarks.get(this.lineLatest.get(x.claim)?.key ?? "") : undefined;
        if (!this.lineMarks.has(key)) {
          try {
            const mark = head ? await elementMark(deps, cfg, { ref: info.ref, about: info.about, signer: x.signer, day: () => this.dayOf(x.claim) }) : undefined;
            this.lineMarks.set(key, mark ?? null);
          } catch {
            // an ask that failed leaves the cell as it is
            continue;
          }
        }
        this.lineLatest.set(x.claim, { key, gen });
        const now = this.lineMarks.get(key);
        if ((before?.text ?? "") !== (now?.text ?? "") || (before?.tip ?? "") !== (now?.tip ?? "")) changed = true;
      }
    } finally {
      for (const x of fresh) this.lineBusy.delete(x.claim);
    }
    if (changed) this.refreshApprovalViews();
  }

  /** The open views with an approvals column ask again (a view under an act waits for its end). */
  private refreshApprovalViews(): void {
    for (const h of this.hosts.values()) {
      if (!h.approvals || !(h.host instanceof CompositionHost)) continue;
      if (h.busy > 0 || h.retired) h.refreshAfter = true;
      else h.host.externalChange();
    }
  }

  /**
   * Rows that name the commit a verdict approves (?approvedCommit, with ?repo and the reviewed ?commit) get
   * ?approval: which commit the verdict approves (and "commit from text" when it was read out of the
   * free-text why, ?approvedFrom "text"), and whether it is stale: the approved files (?approvedPaths, space-separated,
   * else the approved commit's own files) changed up to the reviewed commit, named. Read-only git over the mirrors.
   */
  private async withApprovals(answer: unknown): Promise<unknown> {
    const a = answer as { head?: { vars?: string[] }; results?: { bindings?: Array<Record<string, { type: string; value: string }>> } };
    const b = a.results?.bindings ?? [];
    if (!b.some((r) => r["approvedCommit"]?.value)) return answer;
    const bindings = await Promise.all(
      b.map(async (r) => {
        const approved = r["approvedCommit"]?.value;
        const repo = r["repo"]?.value;
        const head = r["commit"]?.value;
        if (!approved || !repo || !head) return r;
        const from = r["approvedFrom"]?.value === "text" ? " (commit from text)" : "";
        const paths = (r["approvedPaths"]?.value ?? "").split(/\s+/).filter(Boolean);
        let text = `approves ${approved.slice(0, 12)}${from}`;
        let stale = "";
        if (approved.startsWith(head) || head.startsWith(approved)) text += " · the reviewed commit itself";
        else if (!this.path.staleness) text += ` · not checked against ${head.slice(0, 12)} (no sources on this host)`;
        else {
          const s = await this.path.staleness(repo, approved, head, paths);
          if ("why" in s) text += ` · not checked against ${head.slice(0, 12)}: ${s.why}`;
          else if (s.stale) {
            stale = "true";
            text += ` · STALE for ${head.slice(0, 12)}: approved files changed since: ${s.files.join(", ")}`;
          } else text += ` · holds for ${head.slice(0, 12)}: none of its ${s.paths.length} approved file(s) changed`;
        }
        return { ...r, approval: { type: "literal", value: text }, ...(stale ? { stale: { type: "literal", value: stale } } : {}) };
      }),
    );
    return { ...a, head: { ...a.head, vars: [...new Set([...(a.head?.vars ?? []), "approval", "stale"])] }, results: { ...a.results, bindings } };
  }

  /** The QM areas (activity entries with an area), in their order (order, then package name: C2.5, S6.16). */
  areaNodes(): TreeNode[] {
    const areas = (this.loaded?.entries ?? []).filter((e) => e.slot === "activity" && e.area);
    if (!areas.length) return [];
    return [{ id: "qm-areas", label: "QM areas", description: `${areas.length}`, children: areas.map((e) => ({ id: `area:${entryKey(e)}`, label: e.label, description: e.package, tooltip: `${e.package} (${e.file})${e.area?.scopes?.records ? ` · records ${e.area.scopes.records}` : ""}`, command: { id: SLOT_CMD, args: [entryKey(e), areaSubject(e)] } })) }];
  }

  /**
   * The views: `activity` entries that name a composition and no area (isView), in their order (order, then package
   * name, as the areas). A click opens the composition with the view's own place as its subject (viewSubject).
   */
  viewNodes(leaveOut = ""): TreeNode[] {
    const views = (this.loaded?.entries ?? []).filter((e) => isView(e) && !(leaveOut && nameMatches(leaveOut, e.package)));
    if (!views.length) return [];
    return [{ id: "views", label: "Views", description: `${views.length}`, children: views.map((e) => this.viewNode(e)) }];
  }
  private viewNode(e: SlotEntry): TreeNode {
    return { id: `view:${entryKey(e)}`, label: e.label, description: e.package, tooltip: `${e.package} (${e.file})`, command: { id: SLOT_CMD, args: [entryKey(e), viewSubject(e)] } };
  }
  /** The views of the packages whose name matches, the newest first (as viewToOpen orders them), for the Archive. */
  viewNodesNewestFirst(pattern: string): TreeNode[] {
    const views = (this.loaded?.entries ?? []).filter((e) => isView(e) && nameMatches(pattern, e.package));
    const dated = (e: SlotEntry): ShownView => {
      const at = this.firstSealedAt(e.package);
      return at ? { package: e.package, sealedAt: at } : { package: e.package };
    };
    return [...views].sort((a, b) => (newer(dated(a), dated(b)) ? -1 : newer(dated(b), dated(a)) ? 1 : 0)).map((e) => this.viewNode(e));
  }

  /** A panel opened (or opened again over an older one, which is replaced: its acts are refused from now on). */
  private open(key: string, p: OpenPanel): void {
    const old = this.hosts.get(key);
    if (old && old !== p) {
      old.retired = "the panel was opened again";
      letGo(old);
    }
    this.hosts.set(key, p);
    if (this.stale) this.ui.markStale?.(key, true);
  }

  private backend(key: string, label: string, mine: () => OpenPanel | undefined): Backend {
    return {
      query: (pkg, name, terms) => this.named(pkg, name, terms),
      bytes: (pkg, hash) => this.t.uiCat(pkg, hash),
      open: (target) => this.path.open(target, (ref) => { const m = mine(); if (m) noteOpened(m, ref); }),
      act: this.actFor(key, label, mine),
      actBatch: this.batchFor(key, label, mine),
      ...(this.path.host ? { host: this.path.host } : {}),
      run: (ray, holes, where) => this.startRun(ray, holes, where),
      graph: async () => {
        const out = await this.t.graph();
        if (!out.ok) throw new Error(`the cockpit refused show: ${out.refusal.reason}`);
        return out.value;
      },
    };
  }

  /** A page viewer in its own frame for one entry and subject (graph in record-view). */
  private openLeaf(key: string, e: SlotEntry, s: Subject, leaf: LeafViewer, loaded: Loaded): LeafHost {
    const panel = `${PANEL}${key}`;
    const control = e.control ? loaded.controls.get(`${e.package}/${e.control}`) : undefined;
    const closed: Record<string, string> = { "subject.id": s.id, "subject.iri": s.iri, "subject.kind": s.kind, ...(s.claim ? { "subject.claim": s.claim } : {}), ...(s.type ? { "subject.type": s.type } : {}), "identity.name": this.path.identityName() };
    let host: LeafHost | undefined;
    let me: OpenPanel | undefined;
    const shown = this.ui.showLeaf(panel, e.label, leaf, (m) => void host?.onMessage(m));
    host = new LeafHost({ decl: leaf.decl, slot: e.slot }, { ...(e.inputs ? { inputs: e.inputs } : {}), ...(control ? { control } : {}), label: e.label, package: e.package }, { id: s.id, ...(s.claim ? { claim: s.claim } : {}), closed }, loaded, this.backend(panel, e.label, () => me), { post: shown.post, log: (l) => this.ui.log(l) });
    me = { host, package: e.package, revisions: this.revisionsOf(loaded, [e.package]), busy: 0, opened: [] };
    this.open(panel, me);
    return host;
  }

  /** the side-bar trees whose unmapped host source the log has named (once each, until it is mapped) */
  private readonly unmappedLogged = new Set<string>();
  /**
   * The compositions placed in the side bar (options.place "sidebar"), each planned for the window's own place as subject.
   * A package that is not admitted is not loaded, so it is not here; a plan the library refuses is left out with one log line.
   */
  async placedTrees(): Promise<readonly PlacedTree[]> {
    const loaded = this.loaded;
    if (!loaded) return [];
    const packages = this.builtin ? { ...loaded.packages, [BUILTIN]: this.builtin } : loaded.packages;
    const out: PlacedTree[] = [];
    // the trees that fail in this pass: any other tree's problem is over (placed now, or no longer there to place)
    const failed = new Set<string>();
    this.problems?.beginPass("tree:");
    try {
      for (const pkg of Object.values(loaded.packages)) {
        for (const [name, c] of Object.entries(pkg.compositions)) {
          const o = c.decl["options"] as { place?: unknown; tree?: unknown } | undefined;
          if (o?.place !== "sidebar") continue;
          const id = `${pkg.name}/${name}`;
          const subject: Subject = { kind: "scope", iri: `https://kton.dev/scope/${encodeURIComponent(id)}`, id };
          try {
            const plan = await planComposition({ package: pkg.name, composition: name }, packages, subject, {}, this.path.identityName(), (p, n, b) => this.named(p, n, b));
            // the planner placed it: whatever it said before is over (a tree whose source this window does not map is no problem)
            this.problems?.clear(`tree:${id}`);
            const tree = treeDeclOf((plan.root as { options?: { tree?: unknown } }).options?.tree ?? o.tree);
            const use = plan.uses.find((u) => u.host !== undefined || u.query !== undefined);
            if (!tree || !use) throw new Error("the plan carries no tree or no sourced use");
            // a source the window's host.json does not map is not offered: no slot, no view, no failure row (a missing file maps
            // nothing); the Output channel says so once per tree, so a missing mapping is never silent
            if (use.host && !this.path.host?.sources?.mapped(use.host)) {
              const src = `${use.host.package}/${use.host.id}`;
              if (!this.unmappedLogged.has(id)) {
                this.unmappedLogged.add(id);
                this.ui.log(`side bar: ${id} is not offered: its host source ${src} is not mapped in .kton/local/host.json ("sources")`);
              }
              continue;
            }
            this.unmappedLogged.delete(id);
            const acts = (use.acts ?? []).filter((a) => a.intent === "host").map((a) => a as unknown as TreeAct);
            // a composition has no title of its own (ktonpkg decodes strictly): the view entry that names it says one, else its first part's heading
            const entry = loaded.entries.find((e) => e.package === pkg.name && e.composition === name);
            const heading = (c.decl["parts"] as Array<{ heading?: unknown }> | undefined)?.[0]?.heading;
            const title = entry?.label ? entry.label : typeof heading === "string" && heading ? heading : name;
            out.push({ key: id, package: pkg.name, composition: name, title, tree, ...(use.host ? { source: use.host } : { query: true }), acts, countRows: countOptionsOf((use as { options?: unknown }).options), ...(use.query ? { reads: readsOfPlan(plan, packages, [], false), queryUse: use } : {}) } as PlacedTree);
          } catch (e) {
            failed.add(`tree:${id}`);
            const line = `side bar: ${id} is not shown: ${(e as Error).message}`;
            this.ui.log(line);
            const entry = loaded.entries.find((x) => x.package === pkg.name && x.composition === name);
            const heading = (c.decl["parts"] as Array<{ heading?: unknown }> | undefined)?.[0]?.heading;
            const title = entry?.label ? entry.label : typeof heading === "string" && heading ? heading : name;
            this.problems?.report({ key: `tree:${id}`, kind: "tree", where: id, message: `Side-bar tree "${title}" not shown: ${(e as Error).message}`, lines: [line] });
          }
        }
      }
    } finally {
      this.problems?.endPass("tree:");
    }
    this.problems?.sync("tree:", failed);
    return out;
  }

  /** The rows of a placed tree: its host source's last read (or the first), or its query's answer. */
  async treeRows(p: PlacedTree): Promise<TreeRows> {
    if (p.source) {
      const src = this.path.host?.sources;
      if (!src) return { ok: false, why: "this host has no host sources" };
      const a = await src.answer(p.source);
      if (!a.ok) return { ok: false, why: a.why };
      if (a.format !== "rows") return { ok: false, why: "the source is not a rows source" };
      return { ok: true, rows: a.rows, ...(a.machines ? { machines: a.machines } : {}) };
    }
    const use = (p as unknown as { queryUse?: { query?: { package: string; name: string }; params?: Readonly<Record<string, { type: string; value: string; datatype?: string }>> } }).queryUse;
    if (!use?.query) return { ok: false, why: "the tree has no query" };
    try {
      const r = (await this.named(use.query.package, use.query.name, termsOf((use.params ?? {}) as never))) as { results?: { bindings?: Array<Record<string, { value?: string }>> } };
      const rows: Row[] = (r.results?.bindings ?? []).map((b) => Object.fromEntries(Object.entries(b).map(([k, v]) => [k, v?.value ?? ""])));
      return { ok: true, rows };
    } catch (e) {
      return { ok: false, why: e instanceof Error ? e.message : String(e) };
    }
  }

  /** The host of an open panel (tests, and a panel's messages). */
  hostOf(key: string): CompositionHost | LeafHost | undefined {
    return this.hosts.get(`${PANEL}${key}`)?.host;
  }
}

/** Evidence opened from a panel: kept once, in order, in memory. */
function noteOpened(p: OpenPanel, ref: string): void {
  if (!p.opened.includes(ref)) p.opened.push(ref);
}

/** The evidence a panel opened in this session (tests). */
export function openedOf(area: PackagesArea, key: string): readonly string[] {
  return (area as unknown as { hosts: Map<string, OpenPanel> }).hosts.get(`${PANEL}${key}`)?.opened ?? [];
}

/**
 * An area's subject: its records scope (when {kind: scope}). Its IRI (https://kton.dev/scope/<name>) is the shell's
 * own name for the panel's subject: it is never signed, asked or shown as a kton IRI, and no area query reads it
 * (a scope's own id is its seed claim, which ui list does not give the shell).
 */
export function areaSubject(e: SlotEntry): Subject {
  const scope = e.area?.scopes?.records ?? `${e.package}/${e.file}`;
  return { kind: "scope", iri: `https://kton.dev/scope/${encodeURIComponent(scope)}`, id: scope, scope };
}

/** the window's own state: the packages whose view it has shown (the last ones are enough: a package cut off opens again only if it is newer than all of these) */
const VIEWS_SHOWN = "kton.viewsShown";
const VIEWS_SHOWN_MAX = 200;

/**
 * A view's subject: the view's own place (<package>/<file>), {kind: scope}. Its IRI is the shell's own name for the
 * panel's subject, as an area's: never signed, asked or shown as a kton IRI.
 */
export function viewSubject(e: SlotEntry): Subject {
  const id = `${e.package}/${e.file}`;
  return { kind: "scope", iri: `https://kton.dev/scope/${encodeURIComponent(id)}`, id };
}

/**
 * A slot entry's label for a tree item: the entry's own label, once; the slot kind ("Review", "Record") is put in
 * front only when the label does not already say it ("Review" stays "Review", "Test shell" becomes "Review · Test shell").
 */
export function slotLabel(e: { readonly slot: string; readonly label: string }): string {
  const kind = e.slot === "review-view" ? "Review" : e.slot === "record-view" ? "Record" : e.slot;
  return new RegExp(`\\b${kind}\\b`, "i").test(e.label) ? e.label : `${kind} · ${e.label}`;
}

/**
 * Home's rows for installed packages that are not admitted: one per name, in the order first seen, with how many
 * versions are installed when there is more than one. Other versions stay installed next to the admitted one, so a name
 * can come several times, and a tree id may be registered only once. A name that is also an admitted package (`admitted`)
 * has other versions installed beside it: "another version installed, not admitted", "N other versions …". The shell
 * knows names only, not which revision came first, so it never says older or newer.
 */
export function notAdmittedRows(names: readonly string[], admitted: readonly string[] = []): TreeNode[] {
  const count = new Map<string, number>();
  for (const n of names) count.set(n, (count.get(n) ?? 0) + 1);
  const also = new Set(admitted);
  return [...count].map(([n, k]) => ({
    id: `na:${n}`,
    label: n,
    description: also.has(n) ? (k > 1 ? `${k} other versions installed, not admitted` : "another version installed, not admitted") : k > 1 ? `installed, not admitted · ${k} versions` : "installed, not admitted",
  }));
}

/**
 * The empty state of a use in a narrowed view names the scope(s) it reads: "No requests." becomes "No requests in qm-a yet."
 * Only a text that starts with "No " is changed (and a rows block with no text says "No rows in qm-a yet."); nothing else
 * is said about the narrowing, and nothing is counted.
 */
export function withScopeEmpty<U extends object>(u: U, names: readonly string[]): U {
  const o = (u as { options?: Record<string, unknown>; block?: string }).options ?? {};
  const text = o["emptyText"];
  const block = (u as { block?: string }).block ?? "";
  const base = typeof text === "string" ? text : /\/rows$/.test(block) ? "No rows." : undefined;
  const m = base === undefined ? undefined : /^No (.+?)\.?$/.exec(base.trim());
  if (!m || names.length === 0 || / yet\.?$/.test(base ?? "")) return u;
  return { ...u, options: { ...o, emptyText: `No ${m[1]} in ${names.join(", ")} yet.` } };
}

/** The key a use's host act is mapped under in host.json ("<package>/<id>"), as the plan declares it. */
function hostActId(u: object): string | undefined {
  const a = ((u as { acts?: Array<{ intent?: string; id?: string; package?: string }> }).acts ?? []).find((x) => x.intent === "host");
  return a?.id ? `${a.package ?? ""}/${a.id}`.replace(/^\//, "") : undefined;
}

/** The title a use gives its block in the package (its label or title), if any. */
function useLabel(u: object): string | undefined {
  const x = u as { label?: unknown; title?: unknown; heading?: unknown };
  return [x.label, x.title, x.heading].find((v): v is string => typeof v === "string" && v.trim() !== "");
}

/** The literal holes of a use's host act (the repository and branch the act pushes). */
function hostActHoles(u: object): Record<string, unknown> | undefined {
  return ((u as { acts?: Array<{ intent?: string; holes?: Record<string, unknown> }> }).acts ?? []).find((x) => x.intent === "host")?.holes;
}

/** A use of the built-in push block (viewers/push): its plan carries `block` as `<package>/push`. */
export function isJobsUse(u: object): boolean {
  return /(^|\/)jobs$/.test(String((u as { block?: string }).block ?? ""));
}

/** A use of the built-in push block (viewers/push): its plan carries `block` as `<package>/push`. */
export function isPushUse(u: object): boolean {
  return /(^|\/)push$/.test(String((u as { block?: string }).block ?? ""));
}

/** One narrowed ask (kton-cockpit #386): the scope names to read, and where the claim graphs of its answer go (undefined: it read wide). */
interface NarrowAsk {
  readonly graphs: readonly string[];
  readonly onGraphs: (graphs: readonly string[] | undefined) => void;
  /** this use was asked wide before (refused, or answered without the narrowing): it is asked wide at once */
  readonly isWide: () => boolean;
  /** the cockpit refused the narrowing or answered wide: the use reads wide from now on, and the view no longer says it reads only these scopes */
  readonly onWide: () => void;
}

/** Whether an answer says what it was narrowed to (`sparql.graphs`). */
/**
 * Whether an answer read the federation's sources for this call (kton-cockpit SPEC §9.8, §9.9): a sparql ask over the registries. A narrowed ask reads
 * only the graphs it names (`sparql.graphs`), and `index.kept` says the union was the one held from an earlier call; neither one read the sources,
 * so neither can say a source is readable again.
 */
export function readsSources(a: { readonly [k: string]: unknown }): boolean {
  if (isNarrowed(a)) return false;
  return (a["index"] as { kept?: unknown } | undefined)?.kept !== true;
}

function isNarrowed(a: { readonly [k: string]: unknown }): boolean {
  return Array.isArray((a["sparql"] as { graphs?: unknown } | undefined)?.graphs);
}

/** The index graphs a narrowed answer read (`sparql.claimGraphs[].graph`); undefined when it names none (not narrowed, or no index). */
export function claimGraphNames(a: { readonly [k: string]: unknown }): readonly string[] | undefined {
  const sp = a["sparql"] as { graphs?: unknown; claimGraphs?: unknown } | undefined;
  if (!sp || !Array.isArray(sp.graphs) || !Array.isArray(sp.claimGraphs)) return undefined;
  const names = sp.claimGraphs.map((c) => (c as { graph?: unknown } | null)?.graph).filter((g): g is string => typeof g === "string" && g !== "");
  return names.length ? names : undefined;
}

/** The scope labels an entry declares: where its acts sign (records) and what it reads. */
function scopesOf(d: { readonly records?: string; readonly reads?: readonly string[] } | undefined): string[] {
  return d ? [...(d.records !== undefined ? [d.records] : []), ...(d.reads ?? [])] : [];
}

/**
 * What a view reads, for change events (src/events.ts): the text of every query it
 * asks, which are the plan's own and the ones the shell asks for it from the use's options (cite, changesReviews,
 * checkAgainst, requireReviewed) and for the approvals column (the signer query). A query whose text is not in the
 * package is taken as one that reads everything.
 */
export function readsOfPlan(plan: Plan, packages: Readonly<Record<string, MirrorPackage>>, scopes: readonly string[], approvals: boolean): ReadSet {
  const text = (pkg: string, name: string): string => {
    const p = packages[pkg] ?? Object.values(packages).find((x) => x.id === pkg || x.name === pkg);
    return p?.queries[name]?.text ?? "";
  };
  const queries: string[] = [];
  for (const u of plan.uses) {
    const q = (u as { query?: { package?: string; name?: string } }).query;
    const pkg = q?.package ?? plan.root.package;
    if (q?.name) queries.push(text(pkg, q.name));
    const o = (u as { options?: Record<string, unknown> }).options;
    const named: string[] = [];
    const cite = citeOptions(o);
    if (cite) named.push(cite.query);
    const ch = changesOptions(o);
    if (ch?.reviews) named.push(ch.reviews);
    const raw = o?.["checkAgainst"];
    if (typeof raw === "string") named.push(...(/^(?:[^:|]+:)?([^|]+)\|/.exec(raw.trim())?.slice(1, 2) ?? []));
    const rr = requireReviewedOf(o);
    if (rr) named.push(rr.reviews, ...(rr.base ? [rr.base] : []));
    for (const n of named) queries.push(text(pkg, n.trim()));
  }
  if (approvals) queries.push(SIGNER_QUERY);
  return readSetOf({ scopes, queries });
}
