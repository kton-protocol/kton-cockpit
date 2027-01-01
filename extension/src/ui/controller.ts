// The workbench controller (PR 1: Home, Inbox and thread, Decision, the sign dialog; C1).
// It wires the core (transport, identity, sign, intents, poll) to a UiHost. No VS Code here.

import { OpenTabs, ClientPresenceSource, answeringPresence, windowPresence } from "../sessions/open-tabs.js";
import { SessionTerminals } from "../sessions/attach.js";
import { LaneNotices } from "../sessions/lane-notices.js";
import { LaneRoutes, laneMessages } from "../sessions/lane-routes.js";
import { LaneOfKey } from "../sessions/lane-of-key.js";
import { LaneClaims } from "../sessions/lane-claims.js";
import { PersonKeys } from "./person-keys.js";
import { createHash, randomBytes, randomUUID } from "node:crypto";
import type { StartLog } from "../transport/start-log.js";
import type { BoundTerm, EventsSource, KeptAnswer, Outcome, SayResult, TemplateInfo, Transport } from "../transport/port.js";
import { warningLine, warningsOf } from "./../warnings.js";
import { Dedupe, Learned, kindOf as eventKind, type IndexMoved } from "../events.js";
import { TransportError, TransportNotSent } from "../transport/port.js";
import type { WindowIdentity, ShownSigner } from "../identity.js";
import { checkKey, hasKey, identityShown, showSigner, signerKeyId, statusText, statusTooltip, unverifiedWhy, type IdentityShown } from "../identity.js";
import type { ControlInfo, NoteAsk, SignPlan } from "../sign.js";
import { DialogConsent, meaningField, plan, planBatch, sign, signBatch, storeState, templateFor, unknownSigned, withNote, FOOTER } from "../sign.js";
import type { UiEntry, SlotContext } from "../intents.js";
import { checkIntent } from "../intents.js";
import { DEFAULT_IDLE, realClock, Scheduler, type IdlePolicy, type PollState } from "../poll.js";
import { sourceRef, sourceTarget } from "./sources.js";
import { artifactRef, artifactTarget } from "./artifacts.js";
import { pickItems, REMOVED_NOTE, runLabel, type ActPick } from "./evidence.js";
import { Problems, problemDetails, problemItem, problemsForSupport, problemsText, PROBLEMS_TOOLTIP } from "../problems.js";
import { syncHostProblems } from "../host-actions.js";
import { archTargetOf } from "../arch/reveal.js";
import { PackagesArea, SLOT_CMD, type ActInto, type BatchItem, type BatchOutcome, type ExpectRevision } from "../composition/area.js";
import type { AskEach } from "../composition/host.js";
import type { Subject } from "../composition/slots.js";
import type { Control, MirrorPackage, ViewerTree } from "../packages/model.js";
import type { TreeNode, UiHost } from "./host.js";
import type { Queries, Row } from "./queries.js";
import { RunMonitor } from "../jobs/monitor.js";
import { formatJobsTree, jobsTree, placeRuns, stateWord, type RunRow } from "../jobs/tree.js";
import { ALL_PACKAGES } from "../jobs/model.js";
import { firstClause, type PullResult } from "../transport/pull.js";
import { FILE_HEX, isFullSha, commitSectionHtml, isCommitField, checkCommitRef, commitLabel, commitPickItems, commitPickTitle, FREE_HEX, openedCommits, parseCommitRef, type CommitCand, type CommitFacts } from "./commits.js";
import { OpenedRefs, insertionOf, isProseField, isRefField, refLinesHtml, refPickItems, resolveFieldRefs, resolveRefs, type Known, type RefCandidate } from "./refs.js";
import { idOf, kindOf, rowsOf, messageLabel } from "./queries.js";
export { messageLabel };
import { ageText, isNoted, isThisWindow, namedForMe, notedOf, oldestFirst, waitingAnswers, waitingSince } from "./waiting.js";
import { observed, TransportWatch } from "../transport-watch.js";
import { SIGNED_TEXT, findSigned, isText, localPath, opensBeside, sizeText, workingState, type KeptNote } from "./signed.js";
import type { CheckState } from "./claim-checks.js";
import { WRITERS_QUERY, alsoWrittenHtml, chainedAfter, placeOf, signedIntoNote, type OwnKeys } from "./writers.js";
import { FIELDS_QUERY, FIND_QUERY, RELATED_QUERY, claimPage, claimTitle, dayMonth, distinctClaims, fileCandidates, type SignedRow, hexOfId, pickDigits, iriOfHex, pickLabel, short8, tooShortId, type FieldRow, type RelatedRow, type WithdrawalRow } from "./claim.js";
import { archiveNodes, archivePage, decisionRows, isKeyId, messageRows, takenPage } from "./archive.js";
import { composePage, decisionPage, parseOptions, resultsPage, signBatchDetail, signDialogDetail, signerLabel, threadPage, type SignWording } from "./pages.js";
import type { Surface, SurfaceSource } from "./surfaces.js";
import { CachedRead, readStartupKey } from "../startup-cache.js";
import { ALL, surfaceAreas, type SessionHold } from "./surfaces.js";
import { SideBar, isYes, stateOf } from "../side-bar.js";
import { DECIDE_OPTION_CMD, DECISION_ACTIONS_CMD, actLabel, decisionsBadgeTooltip, decisionsViewNodes, type DecisionAct } from "./decisions-view.js";
import { attachLine, sessionCockpitOf, withSessionHome } from "../host-actions.js";

export interface WorkbenchConfig {
  /**
   * The names of the queries feeding the inbox, Home and the decisions (ADR-035: decisions@1's proposals and decides,
   * threads' messages and answers). Each is asked BY NAME from every admitted package that brings a query of that name
   * (`ask {query: "sparql", name}`, claims.allowedPackages; `<package>/<name>` when several do, SPEC §8.1), never from a
   * file in the checkout: decides and answers decide what is a decision and what is closed (review check 7). A window
   * where no admitted package brings one says so in the view that needs it.
   */
  readonly queries: {
    /** Proposals: msg, thread, area, title, text, why, options, recommended, from, fromTier, s (signer IRI), when; optional: decider (a key id, signer IRI or key name: a proposal that names another decider is not listed). */
    readonly proposals: string;
    /** Decisions: d, answers, outcome, choice, s (signer IRI), by (label, display only), byTier, when. */
    readonly decides: string;
    /** Messages: msg, kind, thread, area, title, text, why, from, fromTier, s (signer IRI), when; optional: answers (what the message answers), about, closes, evidence (what it refers to): the Home list "Answers to your requests" needs answers, and ends an answer by a claim that refers to it. */
    readonly messages: string;
    /** Closing claims: d, answers (what they close), outcome, text, s, by, byTier, when. */
    readonly answers: string;
  };
  /** the timers of a decision click (its slow waits and the 30 s notice); absent: the real clock */
  readonly clickClock?: import("../poll.js").Clock;
  /**
   * Trust tiers whose signers are persons (review check 7): a decision counts only when it is signed by
   * this window's person key or by a signer of one of these tiers, or (decisions@1's decided query, ?byDecider) by the
   * decider the proposal names or a key linked to it. Any other signer's claim is a record.
   */
  readonly personTiers: readonly string[];
  /** The person's short name as packages write it in owner fields (kton.identity.personName): the first name "$me" stands for */
  readonly personName: string;
  /** what the person opened, kept by the extension across rebuilds (see OpenedRefs); absent: this instance keeps its own */
  readonly openedRefs?: OpenedRefs;
  readonly pollSeconds: number;
  /** how often the window pulls its git federation sources (a git source's copy changes only on a pull, ADR-027; serve never pulls); 0: never */
  readonly federationPullSeconds?: number;
  /**
   * Where the cockpit's change events come from (the stdio transport, SPEC §12.5), when the window asks for them. With
   * them the index-driven reads wait for an event; the timed tick keeps the rest (see Workbench.refresh). Without them,
   * or when the cockpit has none, the tick reads everything as before.
   */
  readonly events?: EventsSource;
  /** kton.poll.idleAfterMinutes / pauseAfterMinutes: the window unfocused this long slows its polls to every 5 min, then stops them */
  readonly idle?: IdlePolicy;
  /** Where the surfaces come from (the session module's control tree, through the cockpit); none: the switch is hidden. */
  readonly surfaceSource?: SurfaceSource;
  readonly initialSurface?: string;
  /** The cockpit executable's name, shown in the polling status (which cockpit the window reads). */
  readonly cockpitLabel?: string;
  /** The recorder stays its own extension; the shell hands over to it. */
  readonly recorder: { readonly extensionId: string; readonly command: string };
  /** The viewers the shell vendors from kton-web, with their tree ids (src/packages/vendored.ts). */
  readonly vendoredViewers?: ReadonlyMap<string, ViewerTree>;
  /** the workbench's own blocks (media/workbench), for the generic QM area (PR 3) */
  readonly builtinPackage?: MirrorPackage;
  /** A locked registry (S7.4): how often and how far apart a `say` is retried. */
  readonly lockRetry: { readonly attempts: number; readonly delayMs: number };
  /** kton.home.guardRules: when the guard rules' finding asks run (default onOpen) */
  readonly guardRules?: import("../composition/area.js").GuardMode;
  /** the window's asks running or queued (the gate), so the guard rules never start behind a view's asks */
  readonly askPending?: () => number;
  /** kton.home.openOnStart: after the first good poll, open the review view of the one waiting decision that has one */
  readonly openOnStart?: boolean;
  /** kton.home.openViewOnStart: a package name pattern; after the first good poll the newest match's view opens, once per window */
  readonly openViewOnStart?: string;
  /** kton.briefing.key: the key id of the one who briefs this person; set: the window has an Archive in place of the Inbox and Decisions panes */
  readonly briefingKey?: string;
  /** kton.home.openViewOnStart, on every build (openViewOnStart only on the window's first): which views the Archive lists as Briefings */
  readonly briefingViews?: string;
  /**
   * kton.inbox.areas: when not empty, the window shows only messages and proposals of these areas (e.g. one role's
   * own area); it replaces the surface's area filter for the inbox, Home and the decisions waiting.
   */
  readonly inboxAreas?: readonly string[];
  /** kton.sideBar.hide: placed compositions (<package>/<composition>) left out of the side bar */
  readonly sideBarHide?: readonly string[];
  /** this machine's name: a session row of a lane on another host says @host */
  readonly hostName?: string;
  /** kton.sessions.bringForward: the lane names whose terminal opens at once when they get a message (instead of a toast) */
  readonly bringForward?: readonly string[];
  /** kton.sessions.notifyNewMessages: false: no toast for a new message of a lane, nor for new ones of a conversation open here; messages about the window itself stay */
  readonly notifyNewMessages?: boolean;
  /** kton.sessions.orphanLookSeconds: how often what a closed window left is looked at again (default 60) */
  readonly orphanLookSeconds?: number;
  /** kton.sessions.leftOpenMinutes: with no window client this long, this window's idle conversation views are ended (default 3) */
  readonly leftOpenMinutes?: number;
  /** the cockpit as the transport runs it (kton.cockpit.path, the window's folder): a session's terminal runs `<it> session attach <name>` */
  readonly cockpit?: { readonly executable: string; readonly cwd: string; readonly env?: Readonly<Record<string, string>> };
  /**
   * kton.inbox.relayKeys: the key ids (16 hex) of relays, keys that re-sign other senders' messages with a
   * "[from <sender> · <time>]" prefix. Only a row signed by one of them is shown as relayed; any other signer's text is
   * shown as it is, prefix included, under its real signer.
   */
  readonly relayKeys?: readonly string[];
  /** kton.identity.testKeys: the window's keys are test keys (status "TEST MODE"; the keys are shown as "test"). */
  readonly testKeys?: boolean;
  /**
   * The template list is not asked in the first poll: the kept list (the last start's) is used at once and a read in the
   * background lane of the ask gate, after the first view, replaces it (src/startup-cache.ts). Without this, the poll asks.
   */
  /** kton.home.architecture: Home's 'architecture' node shows only where it works (auto), always (on) or never (off). */
  readonly homeArchitecture?: "auto" | "on" | "off";
  /**
   * With `auto`: whether this cockpit answers `index registries --json`, which only the architecture view uses (an older
   * cockpit does not know it). Read once, in the background lane, after the first poll. Without one, `auto` shows the node.
   */
  readonly architectureSupported?: () => Promise<boolean>;
  readonly startup?: {
    readonly templates: CachedRead<TemplateInfo[]>;
    readonly background: Transport;
    /** The start's cache key, read once per window build (default: read here). */
    readonly key?: () => Promise<string>;
    /** The background doctor read of this start; a signature waits for it. */
    readonly doctorSettled?: () => Promise<void>;
    /** True once the window was built again (the doctor report settled a key id differently): this workbench's keys are old. */
    readonly superseded?: () => boolean;
  };
  /** this start's times, for the output channel (src/transport/start-log.ts) */
  readonly startLog?: Pick<StartLog, "step" | "end">;
}

export const DEFAULT_CONFIG: WorkbenchConfig = {
  queries: { proposals: "proposals", decides: "decides", messages: "messages", answers: "answers" },
  // threads@1 declares no controls: its templates, as ADR-035 section 5 names them (a reply is a post of kind answer)
  personTiers: [],
  personName: "",
  pollSeconds: 30,
  recorder: { extensionId: "kton.kton-recorder", command: "kton.openObservations" },
  lockRetry: { attempts: 10, delayMs: 1000 },
};

/** The decision panel's slot entry: it may only emit sign intents, signed with the decide control. */
const DECISION_ENTRY: UiEntry = { package: "workbench", name: "decision", slot: "review-view", control: "decide", intents: ["sign"] };
/** The thread panel's entry: it may only emit the answer (sign) intent about its own message. */
const THREAD_ENTRY: UiEntry = { package: "workbench", name: "thread", slot: "thread", control: "answer", intents: ["sign"] };

/** What a refusal before say asks of the person: nothing was signed, the changed thing must be seen again. */
/** one signature at a time: the second dialog is refused with this */
/** A session handed back is read again this long after the first re-read: the module may still be starting it in tmux. */
export const SESSIONS_AGAIN_MS = 3000;
/** the tooltip of a view's line when the admitted packages bring none of the queries it needs (ADR-035) */
export const NOT_READ_TOOLTIP = "The messages and decisions come from the queries of the packages this cockpit admits (claims.allowedPackages). Install and admit a package that brings them.";
const ANOTHER_SIGNATURE = "another signature is in progress; sign this one again when it is done.";
const AGAIN = ". Nothing was signed: open it again and sign again";

export const CMD = {
  refresh: "ktonWorkbench.refresh",
  openDecision: "ktonWorkbench.openDecision",
  chooseOption: "ktonWorkbench.chooseOption",
  openThread: "ktonWorkbench.openThread",
  answerActions: "ktonWorkbench.answerActions",
  focusInbox: "ktonWorkbench.inbox.focus",
  switchSurface: "ktonWorkbench.switchSurface",
  showProblems: "ktonWorkbench.showProblems",
  openRecorder: "ktonWorkbench.openRecorder",
  ask: "ktonWorkbench.ask",
  printJobsTree: "ktonWorkbench.printJobsTree",
  showJobs: "ktonWorkbench.showJobs",
  say: "ktonWorkbench.say",
  compose: "ktonWorkbench.compose",
  openSlot: SLOT_CMD,
  openEntry: "ktonWorkbench.openEntry",
  openArchitecture: "ktonWorkbench.openArchitecture",
  /** the architecture view on its Data tab, where the federation sources are (the transport status item opens it) */
  openFederation: "ktonWorkbench.openFederation",
  openById: "ktonWorkbench.openById",
  focusHome: "ktonWorkbench.home.focus",
  focusDecisions: "ktonWorkbench.decisions.focus",
  archiveMessages: "ktonWorkbench.archiveMessages",
  archiveDecisions: "ktonWorkbench.archiveDecisions",
  decideOption: DECIDE_OPTION_CMD,
  decisionActions: DECISION_ACTIONS_CMD,
} as const;

/**
 * Fallback only: the outcomes Reject and Answer differently sign. A template cannot say which of its outcome values means
 * "rejected" or "an answer of one's own" (a template field has a type and values, no role per value), so these two stay
 * the shell's, and each act is offered only where the decision template lists its value. An option click needs no such
 * constant: it signs optionOutcome's value, which comes from the template and its control.
 */
const REJECT = "https://schema.org/RejectAction";
const MODIFIED = "https://kton.dev/v/decisions/Modified";
/** the decision template's field that holds the outcome (ADR-035 §3: the decide control signs the template with this field) */
const OUTCOME = "outcome";

/** The words a template's field values have, as the controls that sign it label them (the first control in name order wins); undefined when none. */
export function valueLabels(controls: readonly Pick<Control, "input">[]): Record<string, Record<string, string>> | undefined {
  const out: Record<string, Record<string, string>> = {};
  for (const c of controls) for (const [f, m] of Object.entries(c.input?.labels ?? {})) for (const [v, l] of Object.entries(m)) (out[f] ??= {})[v] ??= l;
  return Object.keys(out).length ? out : undefined;
}

/**
 * The outcome an option click signs, from the decision template and the control that signs it: the control input's
 * `default` for the field when it is one of the template's values; else the template's first allowed value. Undefined when
 * the template lists none.
 */
export function optionOutcome(tpl: TemplateInfo | undefined, control: Pick<Control, "input"> | undefined): string | undefined {
  const values = tpl?.fields[OUTCOME]?.values ?? [];
  const d = control?.input?.defaults?.[OUTCOME];
  return d !== undefined && values.includes(d) ? d : values[0];
}

/**
 * The field a note (or the answer of Answer differently) is signed in: the template's one prose field (refs.ts isProseField:
 * a free string field) that the act does not fill already. None, or more than one: undefined, and the dialog asks for no note.
 */
export function noteFieldOf(tpl: TemplateInfo | undefined, filled: readonly string[]): string | undefined {
  const free = Object.entries(tpl?.fields ?? {}).filter(([k, f]) => !filled.includes(k) && isProseField(k, f)).map(([k]) => k);
  return free.length === 1 ? free[0] : undefined;
}

/** The field a comment typed on the decision's page is signed in: a note's (conditions have their own place on the page). */
const commentFieldOf = (tpl: TemplateInfo | undefined, filled: readonly string[]): string | undefined => noteFieldOf(tpl, [...filled, "conditions"]);
/** the window's own state: comments typed on decision pages and not signed yet, the newest this many */
const COMMENT_DRAFTS = "kton.decision.comments";
const COMMENT_DRAFTS_MAX = 20;

const SHA = /^sha256:[0-9a-f]{64}$/;
/** While events are live, a timer tick reads the inbox anyway after this many ticks without an event (2 minutes at 30 s). */
export const QUIET_TICKS = 4;

/** When a decision's condition must hold, when its template does not list the values itself. */
export const CONDITION_WHEN = ["before-rerun", "before-gate", "before-merge"] as const;
type SignResult = "signed" | "cancelled" | "failed";
/** A decision click's waits (Workbench.clickWaits); NO_WAITS: a signature that is not a click. */
interface ClickWaits {
  wait<T>(what: string, p: Promise<T>): Promise<T>;
  shown(): void;
  end(): void;
}
/** the real clock, its timers never keeping the process alive (a click's notice is no reason to stay) */
const UNREF_CLOCK = { ...realClock, setTimeout: (fn: () => void, ms: number): unknown => { const t = setTimeout(fn, ms); (t as { unref?: () => void }).unref?.(); return t; } };
/**
 * How far back answers-since reads the answers to this window's requests (SINCE: now minus this). The answers a window
 * waits for are days old, not months; an older one that still waits is in the thread, which stays open in the Inbox.
 */
export const SINCE_DAYS = 30;
/** An answers-since that failed (on a large registry it can run into its time limit) is asked again after this long, not at each read. */
export const SINCE_RETRY_MS = 10 * 60_000;
const XSD_DATETIME = "http://www.w3.org/2001/XMLSchema#dateTime";

const NO_WAITS: ClickWaits = { wait: (_what, p) => p, shown: () => undefined, end: () => undefined };

/** What was signed through a dialog, and that dialog's id ("" without one). */
interface SignedClaim {
  readonly id: string;
  readonly fields: Readonly<Record<string, string>>;
  readonly dialogId: string;
}

export class Workbench {
  private proposals: Row[] = [];
  private decides: Row[] = [];
  private messages: Row[] = [];
  /** the open messages per lane (their area's route), as the last render saw them */
  private openByLane: ReadonlyMap<string, readonly Row[]> = new Map();
  private openByLaneKey = "[]";
  /** told when a lane gets a message (a toast, or its terminal for a lane brought forward) */
  private readonly laneNotices = new LaneNotices({
    toast: (text, button, run) => void this.host.toast?.(text, button).then((yes) => (yes ? run() : undefined), () => undefined),
    openLane: (lane) => void this.openLane(lane),
    stateOfLane: (lane) => this.sideBar?.stateOfLane(lane),
    canStart: (lane) => this.sideBar?.canStartLane(lane) ?? false,
    startLane: (lane) => void Promise.resolve(this.sideBar?.startLane(lane)).then((ok) => (ok ? undefined : this.host.log(`lane ${lane}: no Sessions row names it here: nothing started`)), (e) => this.host.error(`Start ${lane} failed: ${e instanceof Error ? e.message : String(e)}`)),
    info: (text) => this.host.info(text),
    openInbox: () => (this.archived ? void this.openArchiveMessages() : this.host.openInbox?.()),
    bringForward: () => this.cfg.bringForward ?? [],
    tells: () => this.cfg.notifyNewMessages ?? true,
    log: (l) => this.host.log(l),
  });
  /** every current lane claim in one ask (the lane package's lanes query), for both of the next two; a package without it is asked each time */
  private readonly laneClaims = new LaneClaims({ lanes: () => this.packages.askQuery("lane", "lanes", {}, 20), now: () => Date.now() });
  /** the lane of a key (the lane package's lane query, KEY bound): a proposal signer's session */
  private readonly laneOfKey = new LaneOfKey({
    available: () => this.packages.hasQuery("lane", "lane"),
    lane: (key) => this.packages.hasQuery("lane", "lanes") ? this.laneClaims.ofKey(key) : this.packages.askQuery("lane", "lane", { KEY: { type: "literal", value: key } }, 20),
    changed: () => this.render(),
    log: (l) => this.host.log(l),
    now: () => Date.now(),
  });
  /**
   * the keys of this window's person (member@1 revision 2's keys query, PERSON bound to the person key id): each counts as the
   * person for what waits for this window, never to sign and never to count a decision as a person's
   */
  private readonly personKeys = new PersonKeys({
    available: () => {
      const p = this.packages.queryProviders("keys");
      return p === undefined ? undefined : p.includes("member");
    },
    keys: (person) => this.packages.askQuery("member", "keys", { PERSON: { type: "literal", value: person } }, 20),
    changed: () => this.render(),
    log: (l) => this.host.log(l),
    now: () => Date.now(),
  });
  /** which lane an area routes to (the lane package's routes query) */
  private readonly laneRoutes = new LaneRoutes({
    available: () => this.packages.hasQuery("lane", "routes"),
    routes: (area) => this.packages.hasQuery("lane", "lanes") ? this.laneClaims.ofArea(area) : this.packages.askQuery("lane", "routes", { AREA: { type: "literal", value: area } }, 20),
    changed: () => this.render(),
    log: (l) => this.host.log(l),
    now: () => Date.now(),
  });
  private answers: Row[] = [];
  /**
   * The packages whose messages are read as their open threads (threads@1 revision 5's `open`): their rows are the open
   * messages, so neither their messages nor their answers are read. Every other package that brings messages keeps the old
   * path (all its messages, its answers, the window's own open filter).
   */
  private openPkgs: ReadonlySet<string> = new Set();
  /** answers-since's rows (answers on threads a window key opened, closes of its messages), per package and key that asked */
  private since: ReadonlyArray<{ readonly pkg: string; readonly by: "person" | "agent"; readonly rows: readonly Row[] }> = [];
  /** the admitted package each inbox row came from (its query's provider): what a decision or an answer on it signs with */
  private provider = new WeakMap<Row, string>();
  /** the inbox's queries no admitted package brings (ADR-035): the views that need one say so instead of showing nothing */
  private missing: { decisions: readonly string[]; messages: readonly string[] } = { decisions: [], messages: [] };
  private templates: TemplateInfo[] = [];
  private surface: string;
  private lastError: string | undefined;
  /** When the views last had good data; set and the last poll failed: the data is stale (S7.2). */
  private goodAt: Date | undefined;
  private stale = false;
  private readonly drafts = new Map<string, Record<string, string>>();
  /** Panels left open by the workbench this one replaced: rendered again after the first good poll. */
  private reopen: readonly string[] = [];
  /** Rendering again in place (after a rebuild): do not move the focus to each panel. */
  private quiet = false;
  readonly scheduler: Scheduler;
  /** The admitted packages and their slots (C2); compositions in panels (C1.5 v3). */
  readonly packages: PackagesArea;

  /** the cockpit's transport with its refusals watched (the branch-mismatch one goes to the status item) */
  private readonly t: Transport;
  /** sessions opened in a tab here (src/sessions/open-tabs.ts) */
  private tabs?: OpenTabs;
  /** the window's state as VS Code last said it (window.state), and when it last changed (the start counts) */
  private windowState: { focused: boolean; active?: boolean } = { focused: true };
  private windowChangedAt = Date.now();
  private tabsAvailable = false;
  /** sessions shown in a terminal here: a click on a session row (src/sessions/attach.ts) */
  private terminals?: SessionTerminals;
  constructor(
    t0: Transport,
    private readonly host: UiHost,
    private readonly queries: Queries,
    private readonly identity: WindowIdentity,
    private readonly cfg: WorkbenchConfig = DEFAULT_CONFIG,
    scheduler?: Scheduler,
  ) {
    this.windowOpened = cfg.openedRefs ?? new OpenedRefs();
    const t = observed(t0, this.transport);
    this.t = t;
    this.scheduler = scheduler ?? new Scheduler(realClock, cfg.idle ?? DEFAULT_IDLE);
    this.scheduler.onState = (st) => this.showPollState(st);
    this.packages = new PackagesArea(t, host, {
      act: (c, about, fields, title, expect, into) => this.signAct(c, about, fields, title, expect, into),
      actBatch: (c, items, title, expect, into) => this.signBatchAct(c, items, title, expect, into),
      person: () => ({ keyId: this.identity.person.keyId, personTiers: this.cfg.personTiers }),
      askWarnings: (w: readonly string[]) => this.noteWarnings(w),
      runStarted: (id, origin, ray) => {
        this.runs.started(id, origin, ray);
        this.showJobsStatus();
      },
      ...(this.host.reviewedState ? { reviewedState: (repo: string, head: string, reviewOf: (sha: string) => string | undefined, base?: string) => (this.host.reviewedState as NonNullable<UiHost["reviewedState"]>)(repo, head, reviewOf, base) } : {}),
      ...(this.host.changesBetween ? { changes: (repo: string, from: string, to: string, path: string) => (this.host.changesBetween as NonNullable<UiHost["changesBetween"]>)(repo, from, to, path) } : {}),
      ...(this.host.sourceHead ? { sourceHead: (repo: string) => (this.host.sourceHead as NonNullable<UiHost["sourceHead"]>)(repo) } : {}),
      ...(this.host.sourceText ? { sourceText: (repo: string, commit: string, path: string) => (this.host.sourceText as NonNullable<UiHost["sourceText"]>)(repo, commit, path) } : {}),
      ...(this.host.approvalStaleness ? { staleness: (repo: string, approved: string, head: string, paths: readonly string[]) => (this.host.approvalStaleness as NonNullable<UiHost["approvalStaleness"]>)(repo, approved, head, paths) } : {}),
      ...(this.host.artifactThumb ? { thumb: (t: import("./artifacts.js").ArtifactTarget) => (this.host.artifactThumb as NonNullable<UiHost["artifactThumb"]>)(t) } : {}),
      // open@1: a source at a commit (read-only, kton-src), a run artifact (read-only, kton-art), or a claim this
      // window knows. What was shown goes into the panel's looked-at list (opened); a refusal does not.
      open: async (target, opened) => {
        if (target["source"] !== undefined) {
          const t = sourceTarget(target["source"]);
          if (typeof t === "string") return `not opened: ${t}`;
          if (!this.host.openSource) return "source not available on this host";
          const r = await this.host.openSource(t);
          if (r.startsWith("Opened ")) opened?.(sourceRef(t));
          return r;
        }
        if (target["artifact"] !== undefined) {
          const t = artifactTarget(target["artifact"]);
          // a refusal is a toast with its full text (the row says only its first clause)
          if (typeof t === "string") {
            this.host.error(`Not opened: ${t}`);
            return `not opened: ${t}`;
          }
          if (!this.host.openArtifact) {
            this.host.error("Run artifacts are not available on this host.");
            return "run artifacts not available on this host";
          }
          const r = await this.host.openArtifact(t);
          if (r.startsWith("Opened ") || r.startsWith("Shown ")) {
            opened?.(artifactRef(t));
            this.noteOpened(t);
          } else this.host.error(r);
          return r;
        }
        // a view of an admitted package, named by the row: opens in its own tab
        const view = await this.packages.openViewTarget(target["uri"]);
        if (view !== undefined) return view;
        // the architecture view's rows: a declaration of an admitted package, read-only
        const arch = archTargetOf(target);
        if (typeof arch === "string") return `not opened: ${arch}`;
        if (arch) return this.packages.revealArch(arch, opened);
        return this.openTarget(target);
      },
      identityName: () => this.identity.hintName,
      identityNames: () => {
        const k = this.identity;
        return [this.cfg.personName, k.hintName, `${k.hintName}-claims`, k.person.keyName, `${k.person.keyName}-claims`, k.person.keyId].filter((n) => n !== "" && n !== "-claims");
      },
      identityLine: async () => (hasKey(this.identity.person) && hasKey(this.identity.agent) ? (await this.identityShown()).text : undefined),
      ownKeys: () => this.ownKeys(),
      ...(this.host.hostActions ? { host: this.host.hostActions } : {}),
    }, cfg.vendoredViewers, cfg.builtinPackage);
    // a session opened in a tab (11.12.): only with a host that opens tabs and a cockpit that lists session.open
    if (host.sessionTab && this.t.sessionOpen) {
      const sessionTab = host.sessionTab.bind(host);
      this.tabs = new OpenTabs(
        () => this.t,
        {
          openTab: (o) => sessionTab(o),
          warn: (x) => (host.warning ? host.warning(x) : host.error(x)),
          status: (x, o) => host.statusMessage?.(x, o),
          info: (x) => host.info(x),
          ...(host.okNotice ? { notice: host.okNotice.bind(host) } : {}),
          log: (l) => {
            host.trace?.(l);
            host.log(l);
          },
          ...(host.endTabProcess ? { endProcess: host.endTabProcess.bind(host) } : {}),
          ...(host.tabProcessStart ? { startOf: host.tabProcessStart.bind(host) } : {}),
          ...(host.tabRecords ? { records: host.tabRecords } : {}),
          ...(host.windowMark !== undefined ? { window: host.windowMark } : {}),
          ...(host.tabProcessState ? { processState: host.tabProcessState.bind(host) } : {}),
          ...(host.reconnectedTab ? { reconnected: host.reconnectedTab.bind(host) } : {}),
          ...(host.sessionChat ? { chat: host.sessionChat.bind(host) } : {}),
          // a session's folder: the session tree's (it is there before any take), else the one its last session open answered
          dirs: {
            get: (s: string) => this.cfg.surfaceSource?.dirs?.().get(s) ?? host.sessionDirs?.get(s),
            set: (s: string, d: string) => host.sessionDirs?.set(s, d),
          },
          ...(host.adoptChat ? { adoptChat: host.adoptChat.bind(host) } : {}),
          web: () => host.isWeb?.() ?? false,
          folder: () => this.cfg.cockpit?.cwd,
          ...(host.sessionChatHere ? { chatHere: host.sessionChatHere.bind(host) } : {}),
          ...(host.windowAnswers ? { windowAnswers: host.windowAnswers.bind(host) } : {}),
          ...(host.endOwnChat ? { endOwnChat: host.endOwnChat.bind(host) } : {}),
          ...(host.endLateChat ? { endLateChat: host.endLateChat.bind(host) } : {}),
          ...(host.viewAway ? { viewAway: host.viewAway.bind(host) } : {}),
          ...(host.claimEnd ? { claimEnd: host.claimEnd.bind(host) } : {}),
          ...(host.endedTo ? { endedTo: host.endedTo.bind(host) } : {}),
          busy: (session: string) => this.sessionBusy(session),
          lookMs: () => this.orphanLookMs(),
          ...(host.sampleActivity ? { sampleActivity: host.sampleActivity.bind(host) } : {}),
          // a client of the window: the take is refreshed only while one is present, and its views end after leftOpenMinutes without one
          presence: ((src) => () => answeringPresence(src.presence(), host.answerPresence?.()))(new ClientPresenceSource(host.heartbeatFile, () => windowPresence(this.windowState, this.windowChangedAt, Date.now()), (l) => host.log(l))),
          leftOpenMs: () => this.leftOpenMs(),
          // such a window's process has an end of its own, so a running turn may keep its session until it is done
          keepTakeWhileAway: host.answerPresence?.() !== undefined,
        },
        () => this.identity.hintName,
        () => this.sessionsMoved(),
      );
      void this.t.sessionOpenAvailable?.().then((ok) => {
        this.tabsAvailable = ok;
        host.log(ok ? "session open: offered (Open in a tab on session rows)" : "session open: not offered by this cockpit");
        if (!ok) return;
        this.sideBar?.rescope();
        // the surfaces were read before the answer came: release what this identity left now
        if (this.surfacesRead) void this.tabs?.releaseStale(this.held);
      }, () => undefined);
    }
    // a session shown in a terminal here (16.12.): only with a host that opens one and a session module that has attach
    const cockpit = cfg.cockpit;
    if (host.sessionTerminal && this.t.sessionAttachAvailable && cockpit) {
      const open = host.sessionTerminal.bind(host);
      this.terminals = new SessionTerminals(() => this.t, (name, machine) => attachLine(cockpit, host.hostActions?.config(), name, machine), {
        openTerminal: (o) => open(o),
        status: (x) => host.statusMessage?.(x),
        error: (x) => host.error(x),
        log: (l) => {
          host.trace?.(l);
          host.log(l);
        },
        ...(host.windowMark !== undefined ? { window: host.windowMark } : {}),
        lookMs: () => this.orphanLookMs(),
        ...(host.attachRecords ? { records: host.attachRecords } : {}),
        ...(host.attachTerminalState ? { terminalState: host.attachTerminalState.bind(host) } : {}),
        ...(host.endOwnAttach ? { endOwn: host.endOwnAttach.bind(host) } : {}),
        ...(host.reconnectedTerminal ? { reconnected: host.reconnectedTerminal.bind(host) } : {}),
        ...(host.tabProcessStart ? { startOf: host.tabProcessStart.bind(host) } : {}),
      }, () => this.sideBar?.rescope());
      void this.terminals.init().then((ok) => (ok ? this.sideBar?.rescope() : undefined), () => undefined);
    }
    // the workgroup source and acts host.json does not map run in this cockpit, when it has the session module (the same
    // signal that offers session attach): no script writes the window's host.json for them
    if (cockpit && this.t.sessionAttachAvailable && host.hostActions?.setSessionCockpit) {
      const hb = host.hostActions;
      // with the module's machines word, the list asks for every machine and the acts take --machine; without it, as before
      const machines = this.t.sessionMachinesAvailable?.().catch(() => false) ?? Promise.resolve(false);
      void Promise.all([this.t.sessionAttachAvailable(), machines]).then(
        ([ok, many]) => {
          if (!this.stopped) hb.setSessionCockpit?.(sessionCockpitOf(cockpit, ok, many));
        },
        () => undefined,
      );
    }
    // a host.json entry that runs a shell or interpreter is refused at the parse: one workbench problem per key, now and after each change
    if (host.hostActions) {
      const hb = host.hostActions;
      syncHostProblems(this.problems, hb.config());
      hb.onChange(() => {
        if (!this.stopped) syncHostProblems(this.problems, hb.config());
      });
    }
    const terminals = this.terminals;
    const sessionAttach = terminals ? { available: () => terminals.available(), isAttached: (s: string, machine?: string) => terminals.isAttached(s, machine), attach: (s: string, lane: string, title?: string, machine?: string) => terminals.attach(s, lane, title, machine), detach: (s: string, machine?: string) => terminals.detach(s, machine) } : undefined;
    const tabs = this.tabs;
    const sessionTabs = tabs ? { available: () => this.tabsAvailable, isOpen: (s: string) => tabs.isOpen(s), openAt: (s: string) => tabs.openAt(s), waits: (s: string) => tabs.waits(s), freeCutOff: (s: string, lane: string) => tabs.freeCutOff(s, lane), focus: (s: string) => tabs.focus(s), open: (s: string, lane: string, dir?: string, surface?: string, taken?: string) => tabs.openTab(s, lane, dir, surface, taken), sendBack: (s: string) => tabs.sendBack(s), orphan: (s: string) => tabs.orphan(s), heldByLeft: (s: string, taken?: boolean) => tabs.heldByLeft(s, taken), freeLeft: (s: string, lane: string, taken?: string) => tabs.freeLeft(s, lane, taken) } : undefined;
    if (host.sideBar) this.sideBar = new SideBar({ source: this.packages, port: host.sideBar, ...(host.hostActions ? { host: host.hostActions } : {}), ...(sessionTabs ? { tabs: sessionTabs } : {}), ...(sessionAttach ? { attach: sessionAttach } : {}), status: (x: string) => host.statusMessage?.(x), openFor: (session: string, label: string) => this.openFor(session, label), ...(cfg.hostName ? { here: cfg.hostName } : {}), identityName: () => this.identity.hintName, surface: () => this.surfaceScope(), log: (l) => host.log(l), notice: (t: string) => host.info(t), tells: () => this.cfg.notifyNewMessages ?? true, error: (t: string) => host.error(t), ...(host.waitNotice ? { waitNotice: host.waitNotice.bind(host) } : {}), ...(host.extensionInstalled && host.openRemoteFolder ? { remote: { installed: host.extensionInstalled.bind(host), open: host.openRemoteFolder.bind(host) } } : {}), ...(this.t.sessionOpenRequest ? { openRequest: withSessionHome((session, machine, env) => (this.t.sessionOpenRequest as NonNullable<Transport["sessionOpenRequest"]>)(session, machine, env), () => host.hostActions?.config()) } : {}), hidden: () => this.cfg.sideBarHide ?? [] });
    // the window's host.json changed: a tree whose source became mapped appears, one whose source is unmapped goes
    if (host.sideBar) host.hostActions?.onChange(() => void this.sideBar?.sync());
    if (cfg.guardRules) this.packages.guardMode = cfg.guardRules;
    if (cfg.askPending) this.packages.askPending = cfg.askPending;
    this.surface = ALL;
    this.problems.onChange(() => this.showProblemsItem());
    this.packages.jobsSource = { runs: () => this.runs.rows() as RunRow[], mine: (id) => this.runs.isMine(id), opened: () => { this.runs.opened(); this.showJobsStatus(); } };
    this.packages.problems = this.problems;
  }

  /**
   * A tab opened, closed or a take ended: the rows are drawn at once, then the session tree and the Sessions rows are read
   * again (the module's state moved: a lane handed back runs in tmux again), and once more a little later, when tmux has started it.
   */
  private sessionsMoved(): void {
    this.sideBar?.rescope();
    const reread = async (): Promise<void> => {
      if (this.stopped) return;
      await this.readSurfaces();
      await this.sideBar?.refreshSessions();
    };
    void reread();
    const again = setTimeout(() => void reread(), SESSIONS_AGAIN_MS);
    (again as { unref?: () => void }).unref?.();
  }

  /** The surfaces the source gives now; none (no source, undefined, an empty list or a failed read): no switch, every area shows. */
  private surfaces: readonly Surface[] = [];
  private surfacesRead = false;
  private held: ReadonlyMap<string, SessionHold> = new Map();
  private async readSurfaces(): Promise<void> {
    let found: readonly Surface[] = [];
    try {
      found = (await this.cfg.surfaceSource?.surfaces()) ?? [];
    } catch {
      found = [];
    }
    const before = `${this.surfaces.length}:${this.surface}`;
    const beforeScope = JSON.stringify([this.surfaces, [...this.held]]);
    this.surfaces = found;
    this.held = this.cfg.surfaceSource?.held?.() ?? new Map();
    // what a closed window left (its heartbeat stale): looked at again on this read, at most once a minute each (after the adoption window)
    try {
      this.terminals?.sweep();
    } catch (e) {
      this.host.log(`session terminals: the look at closed windows' terminals threw: ${e instanceof Error ? e.message : String(e)}`);
    }
    void this.tabs?.sweepClosed(this.held).catch((e: unknown) => this.host.log(`session tabs: the look at closed windows' conversations failed: ${e instanceof Error ? e.message : String(e)}`));
    // a window that closed with tabs open left its takes: the first read releases the ones held by this identity with no tab here
    // that a window record shows; a take made outside a window (the command line) is left as it is
    if (!this.surfacesRead && this.tabs && this.tabsAvailable) void this.tabs.releaseStale(this.held);
    // the first read picks the surface the setting names; a surface that is gone puts the views back on everything
    if (!this.surfacesRead && found.some((s) => s.name === this.cfg.initialSurface)) this.surface = this.cfg.initialSurface as string;
    const first = !this.surfacesRead;
    this.surfacesRead = true;
    if (this.surface !== ALL && !found.some((s) => s.name === this.surface)) this.surface = ALL;
    if (first || before !== `${this.surfaces.length}:${this.surface}`) this.showSurface();
    // the Sessions tree follows a changed surface list, a moved session or a take
    if (beforeScope !== JSON.stringify([this.surfaces, [...this.held]])) this.sideBar?.rescope();
  }

  /** the runs this window knows: the ones it started, the journal's rows (run/list) and the run events; the status item shows them */
  private readonly runs = new RunMonitor();
  /** whether this cockpit reports runs (the feature `runs`), asked once */
  private runsAvailable: Promise<boolean> | undefined;
  /** the journal was read once: after that the events carry the changes while the connection delivers them, else the poll reads it again */
  private runsSeeded = false;

  private showJobsStatus(): void {
    const s = this.runs.status();
    this.host.setStatus("jobs", s?.text ?? "", s?.tooltip, CMD.showJobs);
    // an open jobs block is sent its model again: the runs it shows changed
    void this.packages.refreshJobs();
  }

  /**
   * The journal's runs (run/list), read only when the cockpit lists the feature `runs`: once at the start, then on the poll tick while the events are not
   * delivering them (the command line, a serve without events, a connection that ended). No run call is made to a cockpit without the feature.
   */
  private async refreshRuns(): Promise<void> {
    if (this.stopped) return;
    const t = this.t;
    if (!t.runsAvailable || !t.runList) return;
    this.runsAvailable ??= t.runsAvailable().catch(() => false);
    if (!(await this.runsAvailable)) return;
    if (this.runsSeeded && this.live && this.runEvents && !this.runsStale) return;
    try {
      const r = await t.runList({ limit: 100 });
      if (!r.ok) return;
      this.runs.seed(r.value);
      this.runsSeeded = true;
      this.runsStale = false;
      this.showJobsStatus();
    } catch (e) {
      this.host.log(`runs: the run list could not be read (${describe(e)})`);
    }
  }
  /** run events have arrived on this connection (so the poll need not read the list again) */
  private runEvents = false;
  /** events came back after a gap: serve's first look sends nothing for what changed in it, so the list is read once (kton-review on #568) */
  private runsStale = false;
  /** events were live on this window before */
  private wasLive = false;

  /** the side-bar trees of placed compositions (src/side-bar.ts), when the host has the slot views */
  private readonly sideBar: SideBar | undefined;
  treeVisible(slot: number, v: boolean): void {
    this.sideBar?.visible(slot, v);
  }
  treeRefresh(slot?: number): Promise<void> {
    this.host.hostActions?.sources?.trigger("refresh");
    return this.sideBar?.refresh(slot) ?? Promise.resolve();
  }
  treeActions(slot: number, node: string): Promise<void> {
    return this.sideBar?.actions(slot, node) ?? Promise.resolve();
  }
  /** A click (or Enter) on a session row: its terminal, or its tab when open here. */
  treeClick(slot: number, node: string): Promise<void> {
    return this.sideBar?.click(slot, node) ?? Promise.resolve();
  }
  /** An inline button of a session row. */
  treeButton(slot: number, node: string, token: import("../side-bar.js").ButtonToken): Promise<void> {
    return this.sideBar?.button(slot, node, token) ?? Promise.resolve();
  }

  /**
   * openPanels: the keys of panels a replaced workbench left open (a changed setting rebuilds it). They
   * are rendered again with this window's identity and data after the first good poll, so a panel never
   * keeps showing what the old identity could or could not do.
   */
  async start(openPanels: readonly string[] = []): Promise<void> {
    this.reopen = openPanels;
    // until the first answer, Home, Inbox and Decisions say they are reading: a blank pane cannot be told from a broken one,
    // and an empty Decisions view reads as "nothing waiting" (the first read can take long)
    const reading: TreeNode = { id: "reading", label: "Reading the cockpit…", description: `since ${time(new Date())}`, tooltip: "The first answer has not come yet. The panes fill when it does; an error shows here instead." };
    this.host.setTree("home", [reading]);
    this.host.setTree("inbox", [{ ...reading, id: "reading-inbox" }]);
    this.host.setTree("decisions", [{ ...reading, id: "reading-decisions" }]);
    this.showProblemsItem(); // the support file says "problems: 0" from the start
    if (this.cfg.testKeys ?? true) this.host.setStatus("mode", "TEST MODE", FOOTER);
    else this.host.setStatus("mode", "", "");
    await this.readSurfaces();
    this.scheduler.add("inbox", this.cfg.pollSeconds * 1000, () => this.refresh());
    // the window's own pull of its git federation sources (it does nothing without one): its own job, so a new push arrives within the interval, not the poll's
    // the window's own pull job: not on a connection whose serve pulls (initialize's events.pullMs, kton-cockpit #590: a window does not pull twice, two windows do not double the pulls)
    void this.detectServedPull().then(() => {
      const pullEvery = this.cfg.federationPullSeconds ?? 60;
      if (!this.servePulls && !this.stopped && pullEvery >= 1) this.scheduler.add("federation-pull", pullEvery * 1000, () => this.pullSources());
    });
    if (this.cfg.events) void this.listen(this.cfg.events);
    // after the first read's own first command is on its way (the poll's timer): who the keys are is for the status bar
    await new Promise<void>((go) => setTimeout(go, 0));
    await this.showIdentity();
  }

  /**
   * `closing`: the window goes (deactivate: a reload or a closed browser tab): the attach terminals this activation started end (a
   * detach; the lane keeps running), the conversation tabs are left (a reload reconnects them and the next start adopts them).
   * Otherwise (a rebuild in the same window) every open tab is handed back, silently (ui-design 11.12.), and the terminals close.
   */
  stop(closing = false): void {
    // the attach terminals first, synchronously: nothing before them may throw or wait (a host that goes exits within milliseconds)
    try {
      this.terminals?.dispose();
    } catch (e) {
      this.host.trace?.(`stop: the attach terminals' end threw: ${e instanceof Error ? e.message : String(e)}`);
    }
    try {
      // the takes' refreshes stop either way: a window that goes leaves its takes to the host, whose sweep takes them back
      if (closing) this.tabs?.stopRefreshing();
      else this.tabs?.dispose();
    } catch (e) {
      this.host.trace?.(`stop: the tabs' hand back threw: ${e instanceof Error ? e.message : String(e)}`);
    }
    this.stopped = true;
    this.scheduler.stop();
  }

  private stopped = false;
  /** the cockpit's change events arrive on this connection now: the timed tick no longer re-reads the index (SPEC §12.5) */
  private live = false;
  private readonly learned = new Learned();
  private readonly seenEvents = new Dedupe();
  /** the run an event started (or an event's re-read of the inbox): it reads the index's queries even while events are live */
  private eventRuns = 0;
  /** timer ticks since the inbox was last read while events are live (the safety net, QUIET_TICKS) */
  private quietTicks = 0;
  /** the poll an event with no graphs started: it compares the answers and re-asks the views, as a timed poll does */
  private legacyRun = false;
  /** the run in progress is the safety net's quiet read (refresh sets it each run) */
  private netRun = false;

  /**
   * Hear the change events. A cockpit with none (the command line, a serve without events, a failed start) leaves the
   * poll as it was. With them the timed tick stops re-reading the index while the connection delivers, and reads it
   * again from the next tick when it ends.
   */
  private async listen(src: EventsSource): Promise<void> {
    try {
      const live = await src.events({ run: (ev) => { this.runEvents = true; this.runs.apply(ev); this.showJobsStatus(); }, moved: (ev) => this.moved(ev), pulled: (ev) => {
          void this.packages.incoming.refresh();
          this.transportDue = true;
          // serve pulled: the inbox is read again for what came, and the source is good (a failure of it is over)
          if (this.servePulls) {
            this.pullGood(ev.source);
            this.host.log(`federation pull: ${ev.source} moved (serve); reading the inbox again`);
            void this.scheduler.runNow("inbox");
          }
        },
        pullFailed: (ev) => {
          this.transport.pullFailed(ev);
          if (this.servePulls) this.servedFailed(ev);
        }, state: (live) => this.setLive(live) });
      // the connection may be up already (another request started it): its state(true) went out before this listener was there
      if (live) this.setLive(true);
    } catch {
      // the connection did not start: the poll goes on, and the window's own requests report why
    }
  }

  private setLive(live: boolean): void {
    if (this.stopped || this.live === live) return;
    this.live = live;
    // back after a gap: what changed in it comes in no event (serve's first look takes the journal as it is)
    if (live && this.wasLive) this.runsStale = true;
    if (live) this.wasLive = true;
    if (this.goodAt !== undefined || this.lastError !== undefined) this.render();
  }

  /**
   * An index change (events/indexMoved). Only the open views that read a graph it names ask again (src/events.ts); the
   * inbox is read again (its own queries read everything). An event that names no graph is the old meaning: something
   * changed, and the poll compares the answers and re-asks the views. One key is heard once.
   */
  private moved(ev: IndexMoved): void {
    if (this.stopped || !this.seenEvents.fresh(ev.key)) return;
    this.quietTicks = 0;
    this.learned.learn(ev);
    const legacy = eventKind(ev) === "legacy";
    // an event that names no graph cannot say which view it concerns: the query trees read again (the poll compares the
    // answers for the webview views)
    if (legacy) {
      this.sideBar?.reread();
      this.host.log("the index moved (no graphs named): the inbox is read again, and the open views if its answers changed");
    }
    if (!legacy) {
      const n = this.packages.claimsMoved(ev, this.learned) + (this.sideBar?.moved(ev, this.learned) ?? 0);
      this.host.log(`the index moved (${ev.all ? "everything" : `${(ev.graphs?.length ?? 0) + (ev.removed?.length ?? 0)} graphs`}): ${n} open view${n === 1 ? "" : "s"} ask again`);
    }
    // the read starts now, or once more right after the one running: a read that began before this event may have missed it
    this.legacyRun = legacy;
    this.eventRuns++;
    void this.scheduler.requestRun("inbox").finally(() => {
      this.legacyRun = false;
      this.eventRuns--;
    });
  }

  /**
   * The window's focus (VS Code: window.state.focused). Unfocused past idleAfterMinutes the inbox polls every 5 min;
   * past pauseAfterMinutes it stops until the focus is back, which refreshes at once. Signing and the user's own
   * asks and Refresh never wait for it.
   */
  setFocused(focused: boolean, active?: boolean): void {
    // the window's client: each window-state change (and the start) is a sign of one; focused or active now, one is present now
    this.windowState = { focused, ...(active !== undefined ? { active } : {}) };
    this.windowChangedAt = Date.now();
    this.scheduler.setFocused(focused);
    if (focused) {
      this.host.hostActions?.sources?.trigger("focus");
      // a query tree is read again when the window gains focus; a session tree in view too (at most every 5 s)
      this.sideBar?.reread();
      this.sideBar?.focused?.();
    }
    // back: the status bar says polling again at once (the refresh the scheduler starts follows)
    if (focused && (this.goodAt !== undefined || this.lastError !== undefined)) this.render();
  }

  private showPollState(st: PollState): void {
    if (st.state === "active") {
      if (this.goodAt !== undefined || this.lastError !== undefined) this.render();
      return;
    }
    const t = new Date(st.since);
    const hhmm = `${String(t.getHours()).padStart(2, "0")}:${String(t.getMinutes()).padStart(2, "0")}`;
    if (st.state === "paused") this.host.setStatus("poll", `kton: paused while away (since ${hhmm})`, "The window has not had the focus for a while: polls stop until it has it again (kton.poll.pauseAfterMinutes). Signing and your own asks are never held back.");
    else this.host.setStatus("poll", `kton: polls every 5 min while away (since ${hhmm})`, "The window has not had the focus for a while: polls slow down (kton.poll.idleAfterMinutes).");
  }

  get currentSurface(): string {
    return this.surface;
  }

  /** S1: both keys, each unverified (no identity verb yet) or named as missing; no identity file: read only. */
  private async showIdentity(): Promise<void> {
    if (!this.identity.hintName) {
      this.host.setStatus("identity", "no identity file: reading only", "This checkout has no .kton/local/identity.json: reading works, signing is disabled. Another identity means another window.");
      return;
    }
    // both keys given: the cockpit's identity verb says who they are (three states: verified, failed, not checked)
    if (hasKey(this.identity.person) && hasKey(this.identity.agent)) {
      const shown = await this.identityShown();
      this.host.setStatus("identity", shown.text, `${shown.tooltip}\nOne person per window; another identity means another window. Person key: decisions, always through the sign dialog. Agent key: records, no dialog. A missing key is never replaced by the other.`, undefined, shown.tone);
      return;
    }
    const p = hasKey(this.identity.person) ? await this.signer("person") : "missing";
    const a = hasKey(this.identity.agent) ? await this.signer("agent") : "missing";
    // kton.identity.testKeys (default on): the keys are test keys, and the bar says so instead of "unverified"
    const test = this.cfg.testKeys ?? true;
    const why = unverifiedWhy(p, a, test);
    this.host.setStatus(
      "identity",
      statusText(p, a, { person: this.identity.person.keyName, agent: this.identity.agent.keyName }, test),
      `${why ? `${why}\n` : ""}${statusTooltip(p, a)}\nOne person per window; another identity means another window. Person key: decisions, always through the sign dialog. Agent key: records, no dialog. A missing key is never replaced by the other.`,
    );
  }

  /** The window's identity, asked now (never kept): the status item's and the architecture view's line. */
  async identityShown(): Promise<IdentityShown> {
    const [person, agent] = await Promise.all([checkKey(this.t, this.identity.person.keyName, (l) => this.host.log(l)), checkKey(this.t, this.identity.agent.keyName, (l) => this.host.log(l))]);
    return identityShown(person, agent, { person: this.identity.person.keyName, agent: this.identity.agent.keyName });
  }

  private signer(role: "person" | "agent"): Promise<ShownSigner> {
    const k = role === "person" ? this.identity.person : this.identity.agent;
    return showSigner(this.t, k.keyId, `${this.identity.hintName} · ${k.keyName}`);
  }

  /** Why this window cannot sign a claim of this kind, or undefined if it can (S1.5, S1.7). */
  cannotSign(kind: "decision" | "record"): string | undefined {
    if (!this.identity.hintName) return "This checkout has no identity file (.kton/local/identity.json): reading works, signing is disabled.";
    const k = kind === "decision" ? this.identity.person : this.identity.agent;
    if (hasKey(k)) return undefined;
    return kind === "decision"
      ? "This window has no person key (setting kton.identity.personKey): decisions are disabled. The agent key never stands in for it."
      : "This window has no agent key (setting kton.identity.agentKey): record writes are disabled. The person key never stands in for it.";
  }

  /**
   * A query an admitted package brings, asked by its name: the cockpit takes the text from the
   * package, never from this checkout (review check 7, Q1).
   */
  private async named(name: string): Promise<Row[]> {
    return (await this.namedAnswer(name)).rows;
  }

  /** A named query's rows, and whether the cockpit cut its answer at the limit (`truncated`, under sparql or at the top). */
  private async namedAnswer(name: string, bindTerms?: Readonly<Record<string, BoundTerm>>, background = false): Promise<{ rows: Row[]; truncated: boolean }> {
    this.host.log(`ask sparql --name ${name}${bindTerms ? ` (${Object.keys(bindTerms).join(", ")} bound)` : ""}`);
    const out = await this.t.ask({ query: "sparql", name, ...(bindTerms ? { bindTerms } : {}) }, background ? { background } : undefined);

    if (!out.ok) {
      const hint = out.refusal.code === "query.unknown" ? " (no admitted package brings it: install the vocabulary package with --allow)" : "";
      throw new Error(`the cockpit refused ${name}: ${out.refusal.reason}${hint}`);
    }
    this.noteWarnings(warningsOf(out.value));
    const v = out.value as { truncated?: unknown; sparql?: { truncated?: unknown } };
    return { rows: rowsOf(out.value), truncated: v.truncated === true || v.sparql?.truncated === true };
  }

  /**
   * The packages whose messages are read as their open threads: those that bring a query `open` beside a threads query
   * (messages, thread or answers-since). decisions@1 brings an `open` too, but none of those: its proposals stay where they are.
   */
  private threadsOpenPackages(): string[] {
    const kin = new Set([this.cfg.queries.messages, "thread", "answers-since"].flatMap((n) => this.packages.queryProviders(n) ?? []));
    return (this.packages.queryProviders("open") ?? []).filter((p) => p !== "" && kin.has(p));
  }

  /**
   * The inbox's four queries, each from every admitted package that brings it (ADR-035), its rows in the order the
   * packages are named; which package a row came from is kept (provider). A query no admitted package brings is named in
   * `missing`, under the view that needs it: never an empty answer that would read as "nothing open".
   * A package that brings the open threads (threads@1 revision 5: `open`, newest first, only what no closes is about) is
   * read through them instead of its messages and answers (the answers to this window's requests come later, from its
   * `answers-since`: readSince); a package without them keeps the old path, and an answer the cockpit cut at its limit is a problem.
   */
  private async readInbox(): Promise<{ proposals: Row[]; decides: Row[]; messages: Row[]; answers: Row[]; missing: { decisions: string[]; messages: string[] }; openPkgs: Set<string> }> {
    const q = this.cfg.queries;
    const providers = (name: string): string[] => {
      const pkgs = this.packages.queryProviders(name);
      // the packages could not be read: their read's own error is the cause (a cockpit that cannot be run names the setting), not this consequence
      if (pkgs === undefined) throw this.packages.failure ?? new Error(`the admitted packages are not read yet, so ${name} has no package to ask`);
      return pkgs;
    };
    // the old path's answers stop at the cockpit's default limit: a cut answer is said (one problem per package and query), never raised
    const cut = new Set<string>();
    const ask = async (pkg: string, name: string, opts: { binds?: Readonly<Record<string, BoundTerm>>; cut?: boolean; newestFirst?: boolean } = {}): Promise<Row[]> => {
      const { rows, truncated } = await this.namedAnswer(this.packages.queryNameFor(pkg, name), opts.binds);
      if (opts.cut) {
        const key = `cut:${pkg}:${name}`;
        const where = pkg || name;
        if (truncated) {
          cut.add(key);
          // the old queries order oldest first (the newest are cut); the open threads newest first (the oldest are cut)
          const message = `${where}: ${name} answered only its first ${rows.length} rows; ${opts.newestFirst ? "older" : "newer"} ones are not shown`;
          this.problems.report({ key, kind: "package", where, message, lines: [message] });
        } else this.problems.clear(key);
      }
      for (const r of rows) this.provider.set(r, pkg);
      return rows;
    };
    const read = async (name: string, missing: string[], skip: ReadonlySet<string> = new Set(), cutSaid = false): Promise<Row[]> => {
      const pkgs = providers(name);
      if (pkgs.length === 0) {
        missing.push(name);
        return [];
      }
      const all = await Promise.all(pkgs.filter((p) => !skip.has(p)).map((pkg) => ask(pkg, name, { cut: cutSaid })));
      return all.flat();
    };
    const decisions: string[] = [];
    const messages: string[] = [];
    const openPkgs = new Set(this.threadsOpenPackages());
    // with a package that brings the open threads, messages can be shown even when no package brings messages any more
    const msgMissing = openPkgs.size ? [] : messages;
    // withdrawals: optional (no package brings it: nothing is left out); a failed read leaves nothing out either, and is logged
    const withdrawals = read("withdrawals", []).catch((e: unknown) => {
      this.host.log(`withdrawals: not read (${describe(e)}); no proposal is left out as withdrawn`);
      return [] as Row[];
    });
    // decided: optional (decisions@1 revision 3 brings it with ?byDecider); not offered or failing: no decides gets byDecider, as before
    const decided = read("decided", []).catch((e: unknown) => {
      this.host.log(`decided: not read (${describe(e)}); a decides counts only when a person signed it`);
      return [] as Row[];
    });
    // the open threads stop at the cockpit's default limit too: a cut is said, never silent (a window with more open messages than that)
    const open = Promise.all([...openPkgs].map((pkg) => ask(pkg, "open", { cut: true, newestFirst: true }))).then((r) => r.flat());
    const [proposals, decides, msgs, answers, gone, byDecider, openRows] = await Promise.all([read(q.proposals, decisions), read(q.decides, decisions), read(q.messages, msgMissing, openPkgs, true), read(q.answers, msgMissing, openPkgs, true), withdrawals, decided, open]);
    this.problems.sync("cut:", cut);
    return { ...withdrawnLeftOut(proposals, [...openRows, ...msgs], gone), decides: this.withByDecider(decides, byDecider), answers, missing: { decisions, messages }, openPkgs };
  }

  /**
   * answers-since of every open-threads package that brings it, asked once per key of this window (ME: the key id) for the last
   * SINCE_DAYS days. It looks through every answer of that time, so nothing waits for it: it is asked in the background, one key
   * after the other, and drawn when it is there; until then the rows of the read before stand (at the start the open threads are
   * looked through). A package whose answers-since fails is logged and left out: its answers are then found in its open rows, and
   * it is asked again after SINCE_RETRY_MS or when the person refreshes. One reading at a time; one due meanwhile follows it.
   */
  private async readSince(explicit = false): Promise<void> {
    if (this.sinceReading) return void (this.sinceDue = true);
    this.sinceReading = true;
    this.sinceEnded.clear();
    try {
      const pkgs = (this.packages.queryProviders("answers-since") ?? []).filter((p) => this.openPkgs.has(p));
      const since = new Date(Date.now() - SINCE_DAYS * 86_400_000).toISOString();
      const keys = (["person", "agent"] as const).filter((by) => this.identity[by].keyId !== "");
      const all: Array<{ pkg: string; by: "person" | "agent"; rows: Row[] }> = [];
      for (const pkg of pkgs) {
        if (!explicit && Date.now() - (this.sinceFailed.get(pkg) ?? -Infinity) < SINCE_RETRY_MS) continue;
        const read: typeof all = [];
        try {
          for (const by of keys) {
            const { rows } = await this.namedAnswer(this.packages.queryNameFor(pkg, "answers-since"), { ME: { type: "literal", value: this.identity[by].keyId }, SINCE: { type: "literal", value: since, datatype: XSD_DATETIME } }, true);
            read.push({ pkg, by, rows: rows.map((r) => this.relay(r)) });
          }
          for (const r of read.flatMap((x) => x.rows)) this.provider.set(r, pkg);
          all.push(...read);
          this.sinceFailed.delete(pkg);
        } catch (e) {
          this.sinceFailed.set(pkg, Date.now());
          this.host.log(`answers-since of ${pkg}: not read (${describe(e)}); its answers to your requests are looked for in its open threads`);
        }
      }
      if (this.stopped) return;
      this.since = this.sinceOpen(all);
      this.render();
    } finally {
      this.sinceReading = false;
      if (this.sinceDue) {
        this.sinceDue = false;
        if (!this.stopped) void this.readSince();
      }
    }
  }
  /** the threads that were closed since the running (or last) answers-since was asked: its rows do not know it */
  private readonly sinceEnded = new Set<string>();
  private sinceOpen(since: typeof this.since): typeof this.since {
    return since.map((x) => ({ ...x, rows: x.rows.filter((r) => !this.sinceEnded.has(idOf(r["thread"] || r["answers"] || ""))) }));
  }
  private sinceReading = false;
  private sinceDue = false;
  /** the packages whose answers-since failed, and when */
  private readonly sinceFailed = new Map<string, number>();
  /** A copy re-signed by a configured relay names its sender in its text: shown as the sender; nobody else's text is. */
  private relay(r: Row): Row {
    const out = relayed(r, this.cfg.relayKeys ?? []);
    const pkg = this.provider.get(r);
    if (pkg !== undefined) this.provider.set(out, pkg);
    return out;
  }

  /**
   * The decides rows, each given the ?byDecider its decided row says (decisions@1 revision 3: true when the proposal
   * names a decider and this decides is that key's or a key's linked to it), joined by ?d. The decides rows stay the
   * source of every other column (?via, ?thread); a decides no decided row answers, or one whose package's decided has no
   * ?byDecider, keeps none.
   */
  private withByDecider(decides: Row[], decided: Row[]): Row[] {
    const by = new Map<string, string>();
    for (const r of decided) {
      const d = r["d"];
      const v = r["byDecider"];
      if (d === undefined || v === undefined) continue;
      // a decides is the decider's when any row says so (a proposal read twice, from two packages)
      if (by.get(d) !== "true") by.set(d, v);
    }
    if (by.size === 0) return decides;
    return decides.map((r) => {
      const v = r["d"] !== undefined ? by.get(r["d"]) : undefined;
      if (v === undefined) return r;
      const out: Row = { ...r, byDecider: v };
      const pkg = this.provider.get(r);
      if (pkg !== undefined) this.provider.set(out, pkg);
      return out;
    });
  }

  /**
   * The line that says why a kind of item cannot be shown (ADR-035: no admitted package brings a query it needs), or
   * undefined when it can. Said in one place only (the Inbox for messages, the decisions status item for decisions):
   * elsewhere what is not visible is left out, never counted or marked.
   */
  private notReadLine(what: "decisions" | "messages"): string | undefined {
    const names = this.missing[what];
    if (!names.length) return undefined;
    const queries = `the ${names.join(" and ")} ${names.length === 1 ? "query" : "queries"}`;
    return `${what === "messages" ? "Messages" : "Decisions"} can't be shown in this window: no admitted package brings ${queries}. Once one is admitted, your ${what} appear here.`;
  }

  /**
   * The latest ask's warnings (cockpit #405: the checkout's own key is in no trust tier): one line in the status bar while
   * the latest ask carries one, gone when an ask comes back without it. No toast. Called for every ask the window makes.
   */
  noteWarnings(w: readonly string[]): void {
    const line = warningLine(w);
    const key = line ? `${line.text}\n${line.tooltip}` : "";
    if (key === this.warningShown) return;
    this.warningShown = key;
    this.host.setStatus("warning", line?.text ?? "", line?.tooltip, undefined, line ? "warning" : undefined);
  }
  private warningShown = "";

  private async rows(name: string): Promise<Row[]> {
    const sparql = this.queries.get(name);
    if (sparql === undefined) throw new Error(`query ${name} is not in the query folder (setting kton.queries.dir)`);
    this.host.log(`ask sparql ${name}`);
    const out = await this.t.ask({ query: "sparql", sparql });
    if (!out.ok) throw new Error(`the cockpit refused ${name}: ${out.refusal.reason}`);
    this.noteWarnings(warningsOf(out.value));
    return rowsOf(out.value);
  }

  /** One poll: templates, proposals, decision claims, messages, and answers; then the views. */
  /** A file of the workspace changed (the host's watcher, a save): the approval markers are asked again once the changes stop. */
  workspaceFileChanged(relPath: string): void {
    this.packages.workspaceFileChanged(relPath);
  }

  /** The transport's status item: speaks only on attention (a refused branch mismatch, a failed pull). */
  private readonly transport = new TransportWatch({ setStatus: (...a) => this.host.setStatus(...a), log: (l) => this.host.log(l) }, CMD.openFederation);
  private transportDue = true;
  private transportAt = 0;

  /** Read what the status item needs (doctor's refusal, the sources' last pulls): at start, on Refresh and events, and every 2 minutes on the command line. */
  private async refreshTransport(): Promise<void> {
    this.transportDue = false;
    this.transportAt = Date.now();
    try {
      const d = await this.t.doctor();
      if (d.refused) this.transport.refused(d.refused);
      else this.transport.answered();
    } catch (e) {
      this.transport.refusal(describe(e));
    }
    try {
      const f = await this.t.federationList();
      if (f.ok) {
        this.transport.setSources(f.value);
        this.gitSources = f.value.some((s) => s.kind === "git");
        this.gitNames = f.value.filter((s) => s.kind === "git").map((s) => s.name);
        // a source that is gone from the setup has no failure any more
        for (const n of [...this.pullState.keys()]) {
          if (!this.gitNames.includes(n)) {
            this.pullState.delete(n);
            this.pullLogged.delete(n);
            this.problems.clear(`pull:${n}`);
          }
        }
        // a window that starts on git sources reads what they hold now, not after the first interval (serve does that itself when it pulls)
        if (this.gitSources && !this.startPulled && (this.cfg.federationPullSeconds ?? 60) > 0) {
          this.startPulled = true;
          void this.detectServedPull().then(() => this.pullSources());
        }
        // a failure serve reported: the source is good again when the listing's last pull of it was
        for (const n of [...this.serveFailing.keys()]) if (f.value.find((x) => x.name === n)?.pull?.ok) this.pullGood(n);
      }
    } catch {
      // the listing could not be read: the item keeps what it knew
    }
  }

  /** whether the federation listing has a git source: only then does the window pull */
  private gitSources = false;
  private gitNames: string[] = [];
  private startPulled = false;
  private pulling = false;
  /** per source that failed its last pull: how many in a row, and when it may be pulled again (the interval doubles, to 15 minutes) */
  private readonly pullState = new Map<string, { fails: number; nextAt: number }>();
  /** the reason last said in the output channel per source: said again only when it changes */
  private readonly pullLogged = new Map<string, string>();
  /** the time the pull's backoff reads (a test sets it) */
  pullClock: () => number = () => Date.now();

  /**
   * A git federation source changes only when someone pulls it (ADR-027; `serve` never does), so a window that reads lanes claims through git sources
   * pulls them itself: once when the setup listing first shows a git source (the window starts on what the remotes hold now), then on its own
   * scheduler job every `federationPullSeconds` (60 by default; 0 is never), never two at once and, like every poll, not while the window is idle.
   * When a source moved the inbox is read again at once (a serve connection's change events follow the pull too), also when another source failed.
   *
   * A source that fails is pulled less often: the next pull waits twice the interval after one failure, four times after two, and so on up to 15 minutes; a good
   * pull puts it back to the interval. The failure is one quiet D15 problem per source ("<source> can't be pulled: <first clause>"), set at the second failure in a row
   * and cleared silently by the next good pull; the full reason goes to the output channel once per change of reason. Never a toast.
   */
  private async pullSources(): Promise<void> {
    const t = this.t;
    if (this.servePulls || !this.gitSources || this.pulling || !t.federationPull) return;
    const now = this.pullClock();
    const base = (this.cfg.federationPullSeconds ?? 60) * 1000;
    const due = this.gitNames.filter((n) => (this.pullState.get(n)?.nextAt ?? 0) <= now);
    if (!due.length) return;
    this.pulling = true;
    const started = Date.now();
    try {
      const results: PullResult[] = [];
      const call = async (name: string | undefined): Promise<void> => {
        const r = await t.federationPull?.(name);
        if (!r) return;
        if (r.ok) {
          results.push(r.value);
        } else if (name) {
          results.push({ changed: [], ok: [], failed: [{ source: name, reason: r.refusal.reason }], lines: [] });
        } else {
          this.host.log(`federation pull: ${r.refusal.reason}`);
        }
      };
      // all sources due: one command; some in backoff: each due one by itself
      if (due.length === this.gitNames.length) await call(undefined);
      else for (const n of due) await call(n);
      const moved: string[] = [];
      for (const r of results) {
        moved.push(...r.changed);
        for (const n of r.ok) this.pullGood(n);
        for (const f of r.failed) this.pullFailed(f.source, f.reason, base, now);
      }
      if (moved.length) {
        this.host.log(`federation pull: ${moved.join(", ")} moved (${Date.now() - started} ms); reading the inbox again`);
        void this.scheduler.runNow("inbox");
      }
    } catch (e) {
      this.host.log(`federation pull failed: ${describe(e)}`);
    } finally {
      this.pulling = false;
    }
  }

  /** whether serve pulls the federation sources for this connection (asked once): then the window runs no pull of its own and reads the events */
  private servePulls = false;
  private servedDetected: Promise<void> | undefined;
  private detectServedPull(): Promise<void> {
    this.servedDetected ??= (async () => {
      try {
        this.servePulls = (await this.t.federationServed?.()) === true;
      } catch {
        this.servePulls = false;
      }
    })();
    return this.servedDetected;
  }
  /** per source serve reported failing (sourcePullFailed, once per distinct failure): since when, why, and whether its problem is set */
  private readonly serveFailing = new Map<string, { since: number; reason: string; reported: boolean }>();

  /**
   * A source serve could not pull. Serve retries every pullMs and says each distinct failure once, so "the second failure in a row" cannot be counted from the events:
   * the problem is set when the source is still failing one pullMs after the first report (the next attempt failed too, or failed the same way), and it goes when
   * the listing says the last pull was good or a sourcePulled comes. The reason goes to the output channel once per change; never a toast. Serve does not back off.
   */
  private servedFailed(ev: { source: string; error: string }): void {
    const was = this.serveFailing.get(ev.source);
    if (!was) this.serveFailing.set(ev.source, { since: this.pullClock(), reason: ev.error, reported: false });
    else if (was.reason !== ev.error) this.serveFailing.set(ev.source, { ...was, reason: ev.error });
    if (this.pullLogged.get(ev.source) !== ev.error) {
      this.pullLogged.set(ev.source, ev.error);
      this.host.log(`federation pull: ${ev.source} can't be pulled: ${ev.error}`);
    }
    const now = this.serveFailing.get(ev.source);
    if (now?.reported) this.reportPullProblem(ev.source, ev.error);
  }

  /** A poll tick while a failure is open: the problem when it has lasted a pull interval, and the listing read again to see whether it is over. */
  private checkServedFailures(): void {
    if (!this.serveFailing.size) return;
    const every = Math.max(10_000, (this.cfg.federationPullSeconds ?? 60) * 1000);
    const now = this.pullClock();
    for (const [name, f] of this.serveFailing) {
      if (!f.reported && now - f.since >= every) {
        f.reported = true;
        this.reportPullProblem(name, f.reason);
      }
    }
    void this.refreshTransport();
  }

  private reportPullProblem(name: string, reason: string): void {
    this.problems.report({ key: `pull:${name}`, kind: "source", where: name, message: `${name} can't be pulled: ${firstClause(reason)}`, lines: [`${name} can't be pulled: ${reason}`] });
  }

  private pullGood(name: string): void {
    this.serveFailing.delete(name);
    this.pullState.delete(name);
    this.pullLogged.delete(name);
    this.problems.clear(`pull:${name}`);
  }

  private pullFailed(name: string, reason: string, base: number, now: number): void {
    const fails = (this.pullState.get(name)?.fails ?? 0) + 1;
    this.pullState.set(name, { fails, nextAt: now + Math.min(15 * 60_000, base * 2 ** fails) });
    if (this.pullLogged.get(name) !== reason) {
      this.pullLogged.set(name, reason);
      this.host.log(`federation pull: ${name} can't be pulled: ${reason}`);
    }
    if (fails >= 2) {
      this.reportPullProblem(name, reason);
    }
  }

  /** The user's Refresh: the poll job now, through the scheduler, so it never runs beside a poll. */
  refreshNow(): Promise<void> {
    this.manual = true;
    this.transportDue = true;
    this.host.hostActions?.sources?.trigger("refresh");
    void this.sideBar?.refresh();
    void this.packages.refreshPush();
    this.packages.refreshMarks();
    return this.scheduler.runNow("inbox");
  }

  /** The Guard rules node of Home was expanded or folded: expanding asks its rules (once, in the background of the poll). */
  async nodeToggled(id: string, expanded: boolean): Promise<void> {
    if (id !== "rules") return;
    if (!expanded) return this.packages.collapseRules();
    const run = this.packages.expandRules();
    this.render();
    await run;
    this.render();
  }

  /** Whether Home lists 'architecture': a node that cannot work is absent, never shown disabled. */
  private archSupported: boolean | undefined;
  private archProbe: Promise<void> | undefined;
  private architectureShown(): boolean {
    const mode = this.cfg.homeArchitecture ?? "auto";
    if (mode !== "auto") return mode === "on";
    return this.cfg.architectureSupported ? this.archSupported === true : true;
  }
  private probeArchitecture(): void {
    const probe = this.cfg.architectureSupported;
    if (!probe || (this.cfg.homeArchitecture ?? "auto") !== "auto" || this.archProbe) return;
    this.archProbe = probe().then(
      (ok) => ok,
      () => false,
    ).then((ok) => {
      this.archSupported = ok;
      if (ok) this.render();
    });
  }

  /** The kept template list as a poll's answer: the last start's list, or none yet (a read in the background lane follows the first poll). */
  private keptTemplates(): Promise<Outcome<TemplateInfo[]>> {
    return Promise.resolve({ ok: true as const, value: this.templates.length ? this.templates : this.cfg.startup?.templates.get() ?? [] });
  }

  /** The background read of the template list; a signature waits for it (a plan is made against the cockpit's own list). */
  private tplPending: Promise<void> | undefined;
  /** that read has ended, with a list or without one */
  private tplSettled = false;
  private templatesReady(): Promise<void> | undefined {
    if (this.cfg.startup && !this.tplPending) this.tplPending = this.refreshKeptTemplates(this.cfg.startup);
    return this.tplPending;
  }
  /** Before a signature: the start's background reads (templates, doctor) are awaited. True when the window was built again meanwhile. */
  private async startupStale(): Promise<boolean> {
    const s = this.cfg.startup;
    if (!s) return false;
    await Promise.all([this.templatesReady(), s.doctorSettled?.()]);
    return s.superseded?.() === true;
  }
  private static readonly REBUILT = "the window read its keys again and was rebuilt; sign again there";
  private async refreshKeptTemplates(s: NonNullable<WorkbenchConfig["startup"]>): Promise<void> {
    try {
      const key = await (s.key ? s.key() : readStartupKey(s.background, ""));
      const r = await s.templates.refresh(key, async () => {
        const out = await s.background.templates();
        if (!out.ok) throw new Error(`the cockpit refused its template listing: ${out.refusal.reason}`);
        return out.value;
      });
      this.templates = r.value;
      this.checkTemplates();
      if (r.changed) this.render();
    } catch (e) {
      this.host.log(`the template list could not be read at start: ${describe(e)}`);
    } finally {
      this.tplSettled = true;
    }
  }

  /** the user asked for this poll (Refresh): an expanded Guard rules node is checked again */
  private manual = false;

  /**
   * One tick (the timer's, an event's, or the user's Refresh). With the cockpit's change events live the tick splits:
   *  - event-driven (read when an event comes, on Refresh, after this window's own signature, at start and after an
   *    error, never on the timer alone): the inbox's queries (proposals, decisions, messages, answers), and the
   *    open views' queries (PackagesArea.claimsMoved);
   *  - timed (every tick, as without events): the template list, `ui list` (package admission, panels opened or closed,
   *    stale marks), the home tiles and status items, the guard rules' states, and the status line. None of them is a
   *    graph of the index, so no event would announce a change in them.
   * Without events every read runs on every tick.
   */
  /** the window's first read is still to come: what the person waits for (the inbox, then the view that opens) goes before the rest */
  private firstRead = true;
  /** the first read's packages: the inbox shows before their files are in, and a signature given in between waits for them */
  private packagesIn: Promise<void> = Promise.resolve();
  private static readonly READING = "The packages are still being read; one moment.";
  private packagesReading(): boolean {
    return !this.packages.loaded && !this.packages.error;
  }

  /** What a poll reads beside the inbox and the packages. At the start it comes after them: each would hold the inbox up. */
  private besideReads(): void {
    void this.refreshRuns();
    // an open jobs block reads its request claims if they are due (at most one ask pair a tick, none while no block is open)
    void this.packages.refreshJobs();
    // no events on the command line: the poll tick reads the feed for what came from the federation sources
    if (!this.live) void this.packages.incoming.refresh();
    // a shown pull failure is read again even with events: a later good pull that brings nothing new sends none
    if (this.transportDue || ((!this.live || this.transport.fails().length > 0) && Date.now() - this.transportAt > 120_000)) void this.refreshTransport();
  }

  async refresh(): Promise<void> {
    if (this.stopped) return;
    const first = this.firstRead;
    this.firstRead = false;
    this.checkServedFailures();
    if (!first) this.besideReads();
    // start read them just now
    if (!first || !this.surfacesRead) await this.readSurfaces();
    const explicit = this.manual;
    this.manual = false;
    let indexRead = !this.live || explicit || this.eventRuns > 0 || this.ownWrite || this.goodAt === undefined || this.lastError !== undefined;
    // safety net: an event lost on the way (a connection that restarted, a notification that never came) costs at most
    // QUIET_TICKS timer ticks, never forever
    let net = false;
    if (!indexRead && ++this.quietTicks >= QUIET_TICKS) {
      indexRead = true;
      net = true;
      this.host.log(`no change event for ${this.quietTicks} ticks: the inbox is read anyway`);
    }
    // this run is the safety net's: if the answers differ from the last read's, an event was lost and the views ask again (noteClaims)
    this.netRun = net;
    if (indexRead) this.quietTicks = 0;
    try {
      // one poll's cockpit calls run side by side: the listing, the queries and the packages (ui list, which never
      // throws: its errors are shown in the Packages node), so a poll takes as long as its slowest call
      let named = (): void => undefined;
      const names = new Promise<void>((go) => (named = go));
      const packages = this.packages.refresh(first ? { named } : undefined);
      void packages.then(named, named);
      if (first) this.packagesIn = packages;
      // the inbox's queries come from the admitted packages: at the first read it is asked as soon as their names are known, not
      // after every package's files are read
      let askedOf = "";
      const inbox = () => (this.packages.loaded ? this.readInbox() : (first ? names : packages).then(() => {
        askedOf = this.inboxProviders();
        return this.readInbox();
      }));
      const [tpl, index] = await Promise.all([this.cfg.startup ? this.keptTemplates() : this.t.templates(), indexRead ? inbox() : Promise.resolve(undefined)]);
      if (!tpl.ok) throw new Error(`the cockpit refused its template listing: ${tpl.refusal.reason}`);
      const relay = (r: Row) => this.relay(r);
      Object.assign(this, { templates: tpl.value });
      const take = (read: NonNullable<typeof index>): void => {
        const { proposals, decides, messages, answers, missing, openPkgs } = read;
        // a thread that was open and is not any more was closed: an answer on it waits no more, also before answers-since says so
        const still = new Set(messages.map((m) => this.threadOf(m)));
        for (const m of this.messages) if (!still.has(this.threadOf(m))) this.sinceEnded.add(this.threadOf(m));
        this.since = this.sinceOpen(this.since);
        Object.assign(this, { proposals: proposals.map(relay), decides, messages: messages.map(relay), answers, missing, openPkgs });
      };
      if (index) take(index);
      if (first && index && !this.packages.loaded && !this.packages.error) {
        this.render();
        this.cfg.startLog?.step("the inbox is shown");
      }
      await packages;
      if (this.stopped) return;
      // a package was refused at its load, or brings a query the listing did not name: the inbox is asked again of the right ones
      if (first && askedOf && askedOf !== this.inboxProviders()) {
        take(await this.readInbox());
        if (this.stopped) return;
      }
      if (!this.cfg.startup) this.checkTemplates();
      // push blocks read git and their reviews again on every tick (a review signed elsewhere, a fetch in a terminal)
      void this.packages.refreshPush();
      void this.sideBar?.sync();
      // the guard rules' asks can take minutes: after the poll, in the background, and the views drawn again after them
      void this.packages.rulesDue(explicit).then(() => this.render(), () => undefined);
      const st = this.packages.statusText();
      if (st) this.host.setStatus("slots", st, this.packages.statusTooltip());
    } catch (e) {
      if (this.stopped) return;
      const msg = describe(e);
      this.reportPollFailure(e, msg);
      this.transport.refusal(msg);
      this.stale = this.goodAt !== undefined;
      this.host.setStatus(
        "poll",
        `polling: error${this.stale ? ` · stale since ${time(this.goodAt)}` : " · no data"}${this.cfg.cockpitLabel ? ` · ${this.cfg.cockpitLabel}` : ""}`,
        msg,
      );
      // One notification per distinct error, not one per poll.
      const fresh = msg !== this.lastError;
      if (fresh) this.host.error(`The workbench cannot read the cockpit: ${msg}`);
      // the output channel says whether the person was told (a toast that was not seen is then no mystery)
      this.host.log(`poll failed: ${msg} (${fresh ? "error shown" : "same error, not shown again"})`);
      this.lastError = msg;
      this.render();
      if (first) this.startRest();
      return;
    }
    this.lastError = undefined;
    this.problems.clear("index");
    this.problems.clear("binary");
    this.transport.answered();
    this.stale = false;
    this.goodAt = new Date();
    this.render();
    if (first) {
      this.cfg.startLog?.step("the packages are read");
      // a decision or message opened since the inbox showed was drawn without its package's controls
      this.renderPanels(this.host.openPanels().filter((k) => /^(decision|thread):/.test(k) && !this.reopen.includes(k)));
    }
    // after the first view's asks, in the background lane: what the window kept from its last start is read again
    this.probeArchitecture();
    void this.templatesReady();
    if (indexRead) void this.readSince(explicit);
    this.noteClaims();
    try {
      if ((this.cfg.openOnStart || this.cfg.openViewOnStart) && !this.startOpened) {
        this.startOpened = true;
        // one view at most opens by itself: the new package view, else the one waiting decision's
        const opened = this.cfg.openViewOnStart ? await this.packages.openViewOnStart(this.cfg.openViewOnStart) : false;
        if (!opened && this.cfg.openOnStart) await this.openOnStart();
      }
      await this.restoreViews();
      if (this.reopen.length) {
        const keys = this.reopen;
        this.reopen = [];
        this.renderPanels(keys);
      }
    } finally {
      if (first) this.startRest();
    }
  }

  /** What the start left for after the inbox and the view that opens: the runs, doctor, the sources (and their first pull), the tiles' numbers. */
  private startRest(): void {
    if (this.stopped) return;
    this.besideReads();
    // the feed's first read only fixes the present: with events live from the start no tick does it, and the first claims a source brings would count as old
    if (this.live) void this.packages.incoming.refresh();
    void this.packages.tiles().then(() => this.render(), () => undefined);
    const over = (): void => this.cfg.startLog?.end();
    void (this.cfg.startup?.doctorSettled?.() ?? Promise.resolve()).then(over, over);
  }

  /** Which packages the inbox's queries are asked of, as one text to compare. */
  private inboxProviders(): string {
    const q = this.cfg.queries;
    return JSON.stringify([q.proposals, q.decides, q.messages, q.answers, "withdrawals", "decided", "open", "thread", "answers-since"].map((n) => [n, this.packages.queryProviders(n)]));
  }

  /**
   * The view tabs a window reload brought back are filled: after a good poll (the packages are read then), and by the host for
   * a tab VS Code brings back later, when the person first looks at it.
   */
  async restoreViews(): Promise<void> {
    if (this.stopped || !this.goodAt) return;
    await Promise.all((this.host.takeRestored?.() ?? []).map((key) => this.packages.restoreView(key)));
  }

  /** What the last good poll's answers looked like (a digest), to see that claims arrived from outside between two polls. */
  private seen: string | undefined;

  /**
   * Claims from outside the window (another process signed) change what the poll's queries answer. The poll is the
   * window's one change detection (no second loop): when its answers differ from the last good poll's, every open view
   * asks its queries again. Not on the first poll (nothing was drawn before it).
   */
  private ownWrite = false;
  /** The poll right after this window's own signature: its answers change, and that is no claim from outside. */
  /** a signature after its dialog is being made: the one slot, so outcomes cannot cross */
  private signBusy = false;
  /** the poll after the last own signature, still running or done */
  private ownPoll: Promise<void> = Promise.resolve();
  /**
   * The read after this window's own signature starts here and is NOT awaited by the signature: the act's outcome and the
   * dialog's confirmation come first, whatever the read costs (a cold index can take long, and with change events it
   * competes with the event's own read for the connection). `settled()` waits for it (tests).
   */
  private afterOwnWrite(): void {
    this.ownPoll = this.pollAfterOwnWrite().catch(() => undefined);
  }
  /** Resolves once the read after the last own signature has ended. */
  settled(): Promise<void> {
    return this.ownPoll;
  }
  private async pollAfterOwnWrite(): Promise<void> {
    this.ownWrite = true;
    try {
      await this.scheduler.runNow("inbox");
    } finally {
      this.ownWrite = false;
    }
  }

  private noteClaims(): void {
    // the query trees of the side bar follow the same reads as the inbox: every timed tick without live events, a read the
    // events could not name (legacy, or the quiet safety net), and the read after our own signature
    if (!this.live || this.legacyRun || this.netRun || this.ownWrite) this.sideBar?.reread();
    const now = createHash("sha256").update(JSON.stringify([this.proposals, this.decides, this.messages, this.answers])).digest("hex");
    const before = this.seen;
    this.seen = now;
    // with events the views ask by what an event names; the answers' digest is the poll's way, and only an event that names no graph uses it
    const net = this.netRun;
    this.netRun = false;
    if (before === undefined || before === now || this.ownWrite || (this.live && !this.legacyRun && !net)) return;
    const n = this.packages.claimsChanged();
    if (net) this.host.log(`the quiet read found changed answers (an event was lost): ${n} open view${n === 1 ? "" : "s"} ask again`);
    else if (n) this.host.log(`the index has new claims: ${n} open view${n === 1 ? "" : "s"} ask again`);
  }

  /** Render open thread, decision and compose panels again, in place. */
  renderPanels(keys: readonly string[]): void {
    this.quiet = true;
    try {
      for (const key of keys) {
        const i = key.indexOf(":");
        const kind = key.slice(0, i);
        const id = key.slice(i + 1);
        if (kind === "decision" && this.openDecisions().some((d) => d["msg"] === id)) this.openDecision(id);
        else if (kind === "thread" && this.messages.some((m) => m["msg"] === id)) this.openThread(id);
        else if (kind === "compose") {
          const tpl = this.templates.find((t) => t.name === id);
          if (tpl) this.showCompose(tpl, {});
        }
      }
    } finally {
      this.quiet = false;
    }
  }

  /**
   * Is this claim's signer a person (review check 7)? Its signer's key id (from ?s, the signer IRI)
   * is this window's person key id, or its tier (from the cockpit's answer) is a person tier. The
   * label (?by) is a key file name, unique only within a tier: it is shown, never compared (Q2).
   */
  private byPerson(r: Row): boolean {
    const kid = signerKeyId(r["s"]);
    if (kid !== undefined && this.identity.person.keyId !== "" && kid === this.identity.person.keyId) return true;
    return !!r["byTier"] && this.cfg.personTiers.includes(r["byTier"]);
  }

  /**
   * Does this decides count as the decision (closes the proposal, is listed as decided by, is no record)? Signed by a
   * person (byPerson), or by the decider the proposal names or a key linked to it: ?byDecider "true", which decisions@1
   * revision 3's decided query gives (withByDecider). Without that query only byPerson counts.
   */
  private counts(d: Row): boolean {
    return this.byPerson(d) || d["byDecider"] === "true";
  }

  /** Open decisions: proposals no person (nor their decider) has decided. Claims of the decision template by others are records. */
  openDecisions(): Row[] {
    const decided = new Set(this.decides.filter((d) => this.counts(d)).map((d) => d["answers"]));
    // a proposal that names another decider is not for this window (not shown, not counted); oldest first
    return oldestFirst(this.proposals.filter((p) => !decided.has(p["msg"]) && namedForMe(p, this.keys())));
  }

  private keys() {
    // the keys member@1's keys query answers for the person
    const linkedKeys = [...new Set(this.personKeys.ids(this.identity.person.keyId))];
    return { person: this.identity.person, agent: this.identity.agent, hintName: this.identity.hintName, linkedKeys };
  }

  /** Answers to requests this window's keys signed that nothing has ended (src/ui/waiting.ts), in the surface. */
  waitingAnswers(): ReturnType<typeof waitingAnswers> {
    const inSurface = this.areaFilter();
    const k = this.keys();
    // a package that answered answers-since: its rows say what waits; any other package's messages are looked through as before
    const asked = new Set(this.since.map((x) => x.pkg));
    // an answer on a thread that was closed waits no more
    const old = waitingAnswers(this.messages.filter((m) => !asked.has(this.provider.get(m) ?? "")), k).filter((w) => this.closersOf(w.answer).length === 0);
    const fresh = this.since.flatMap(({ pkg, by, rows }) =>
      waitingSince(rows, by, k, this.messages).map((w) => {
        if (this.provider.get(w.answer) === undefined) this.provider.set(w.answer, pkg);
        return w;
      }),
    );
    const all = [...old, ...fresh].filter((w) => inSurface(w.answer["area"]));
    return oldestFirst(all.map((w) => w.answer)).map((a) => all.find((w) => w.answer === a) as (typeof all)[number]);
  }

  private records(msg: string): Row[] {
    return this.decides.filter((d) => d["answers"] === msg && !this.counts(d));
  }

  private render(): void {
    // the window was built again (a changed setting): the panes and the status bar are the new workbench's
    if (this.stopped) return;
    if (this.goodAt === undefined && this.lastError !== undefined) {
      // S7.1: no data is not "nothing open".
      const none: TreeNode = { id: "nodata", label: "No data: the cockpit cannot be read", tooltip: this.lastError };
      this.host.setTree("home", [none]);
      this.host.setTree("inbox", [{ ...none, id: "nodata-inbox" }]);
      this.host.setTree("decisions", [{ ...none, id: "nodata-decisions" }]);
      if (this.archived) this.host.setTree("archive", [{ ...none, id: "nodata-archive" }]);
      this.decisionsBadge(0);
      return;
    }
    // the keys of this window's person (member@1's keys query), read again after its TTL: drawn again when they change
    this.personKeys.want(this.identity.person.keyId);
    // a closing claim ends the message it is about and, about a thread's root, every message on that thread
    const answered = new Set(this.answers.map((a) => a["answers"]).filter((x): x is string => !!x).map(idOf));
    const inSurface = this.areaFilter();
    // withdrawn proposals and withdrawal messages are left out where they are read (withdrawnLeftOut)
    const open = this.messages.filter((m) => !answered.has(idOf(m["msg"] ?? "")) && !answered.has(this.threadOf(m)) && inSurface(m["area"]) && !isNoted(m));
    const decisions = this.openDecisions().filter((d) => inSurface(d["area"]));
    this.host.setTree("home", this.homeNodes(open, decisions));
    // the lane of each decision's signer (Open the lane's session): lane@1's lane query by the signer's key id
    this.laneOfKey.want(decisions.map((d) => signerKeyId(d["s"]) ?? "").filter(Boolean));
    this.renderDecisionsView(decisions);
    if (this.archived) this.host.setTree("archive", archiveNodes(this.cfg.briefingViews ? this.packages.viewNodesNewestFirst(this.cfg.briefingViews) : [], { decisions: CMD.archiveDecisions, messages: CMD.archiveMessages }));
    // the open messages by lane (their area's route: the lane package's routes query; none without it): the Sessions rows count
    // them; drawn again when that changes
    const routedTo = (area: string) => this.laneRoutes.routedTo(area);
    const byLane = laneMessages(open, routedTo);
    const key = JSON.stringify([...byLane].map(([k, v]) => [k, v.map((m) => m["msg"])]));
    if (key !== this.openByLaneKey) {
      this.openByLaneKey = key;
      this.openByLane = byLane;
      this.sideBar?.rescope();
    }
    // a lane that got a message is told (after the first read; every open message, so a surface switch never makes old ones new; the
    // window hears its surface's areas only)
    if (this.goodAt !== undefined) {
      const openAll = this.messages.filter((m) => !answered.has(idOf(m["msg"] ?? "")) && !answered.has(this.threadOf(m)) && !isNoted(m));
      const areas = openAll.map((m) => (m["area"] ?? "").trim()).filter(Boolean);
      this.laneRoutes.want(areas);
      // told once every area's route is known (a message whose route comes later would otherwise be new then); without the routes
      // query no message is a lane's, and all are seen
      if (!this.laneRoutes.available() || this.laneRoutes.knows(areas)) this.laneNotices.update(laneMessages(openAll, routedTo), (m) => inSurface(m["area"]), openAll);
    } else this.laneRoutes.want(open.map((m) => (m["area"] ?? "").trim()).filter(Boolean));
    // an empty Inbox says so: a blank pane cannot be told from a broken one, nor from a window without the packages
    const inbox = this.inboxNodes(open);
    const noMessages = this.notReadLine("messages");
    this.host.setTree("inbox", noMessages ? [{ id: "not-read-inbox", label: noMessages, tooltip: NOT_READ_TOOLTIP }] : inbox.length ? inbox : [{ id: "empty-inbox", label: this.identity.hintName ? `Nothing open for ${this.identity.hintName}` : "Nothing open", tooltip: "No open message in this window's areas." }]);
    const away = this.scheduler.pollState();
    if (away.state !== "active") this.showPollState(away);
    else if (!this.stale) {
      this.host.setStatus(
        "poll",
        `${this.live ? "events" : `poll ${this.cfg.pollSeconds} s`}${noMessages || this.archived ? "" : ` · ${open.length} open`}${this.cfg.cockpitLabel ? ` · ${this.cfg.cockpitLabel}` : ""}`,
        this.live ? "The cockpit tells the window when the index moved: a view asks again only when a graph it reads changed. Code, never an LLM." : "Polled by code, never by an LLM. One scheduler.",
      );
    }
    // proposals are not inbox messages: the decisions waiting have their own item, which shows them on Home; none waiting:
    // the item goes away. Without the decisions queries Home leaves decisions out, so this item is the one place that says
    // why: muted, no count, no link.
    if (this.notReadLine("decisions")) this.host.setStatus("decisions", DECISIONS_UNAVAILABLE, DECISIONS_UNAVAILABLE_TOOLTIP);
    else this.host.setStatus("decisions", decisionsText(decisions.length), decisions.length ? `Proposals waiting for your decision: ${this.archived ? "the Archive's decisions" : "the Decisions view"}` : undefined, decisions.length ? (this.archived ? CMD.archiveDecisions : CMD.focusDecisions) : undefined);
  }

  private areaFilter(): (area: string | undefined) => boolean {
    const only = this.cfg.inboxAreas?.filter((a) => a !== "");
    if (only?.length) return (a) => a !== undefined && only.includes(a);
    const areas = surfaceAreas(this.surfaces.find((x) => x.name === this.surface));
    return (a) => areas === undefined || (a !== undefined && areas.has(a));
  }

  private showSurface(): void {
    // no surfaces, no switch: the item is hidden (an empty text hides it)
    if (this.surfaces.length === 0) this.host.setStatus("surface", "");
    else this.host.setStatus("surface", `surface: ${this.surfaceLabel()}`, "Switch the surface the views show (same window). A surface's sessions are the Sessions tree's rows.", CMD.switchSurface);
  }

  /** The window's problems (D15): things that failed without showing it. The packages area and the side bar report into it. */
  readonly problems = new Problems({ log: (l) => this.host.log(l) });
  private showProblemsItem(): void {
    const n = this.problems.size;
    this.host.setStatus("problems", problemsText(n), n ? PROBLEMS_TOOLTIP : undefined, n ? CMD.showProblems : undefined);
    this.host.setProblems?.(problemsForSupport(this.problems.visible()));
  }

  /** The poll failed: say what kind of failure it was, apart from "the cockpit cannot be read" (which Home already says). */
  private reportPollFailure(e: unknown, msg: string): void {
    if (/(this|the) (cockpit )?binary does not link|which this cockpit binary does not link/i.test(msg)) {
      // a binary that cannot serve this checkout: its own key, so a wrong binary differs from a down one
      this.problems.report({ key: "binary", kind: "binary", where: this.cfg.cockpitLabel ?? "cockpit", message: `This cockpit binary can't serve this checkout: ${msg}`, lines: [msg] });
      return;
    }
    if (e instanceof Error && e.name === "TransportTimeout") {
      this.problems.report({ key: "index", kind: "index", where: "index", message: `Index not answering: ${msg}`, lines: [msg], healing: true });
    }
  }

  /**
   * The cockpit's template listing against the admitted packages: two entries of one package with the same name (versions side by side), or
   * an admitted package that declares templates and has none listed. Neither heals without a change, so each shows at once; the next
   * listing that is right clears it. Read only on a listing from the cockpit, not a kept one.
   * It runs on the start's background read only (polls keep the list), so a package admitted after the start is checked when the window is rebuilt.
   */
  private checkTemplates(): void {
    this.problems.beginPass("templates:");
    try {
      this.checkTemplatesPass();
    } finally {
      this.problems.endPass("templates:");
    }
  }
  private checkTemplatesPass(): void {
    const found = new Set<string>();
    const rev = (t: TemplateInfo) => (t.revision ?? "").replace(/^sha256:/, "").slice(0, 8) || "?";
    const byName = new Map<string, TemplateInfo[]>();
    for (const t of this.templates) if (t.package) byName.set(`${t.package}\0${t.name}`, [...(byName.get(`${t.package}\0${t.name}`) ?? []), t]);
    for (const list of byName.values()) {
      const [a, b] = list;
      if (!a || !b || found.has(`templates:${a.package}`)) continue;
      const key = `templates:${a.package}`;
      found.add(key);
      const message = `Templates of ${a.package} not usable: ${a.name} is declared twice (${a.package}@${rev(a)}, ${a.package}@${rev(b)})`;
      this.problems.report({ key, kind: "templates", where: a.package as string, message, lines: [message] });
    }
    const admitted = this.packages.loaded?.packages ?? {};
    if (this.templates.length > 0 || Object.keys(admitted).length > 0) {
      for (const [name, pkg] of Object.entries(admitted)) {
        const key = `templates:${name}`;
        if (found.has(key) || Object.keys(pkg.templates).length === 0 || this.templates.some((t) => t.package === name)) continue;
        found.add(key);
        const message = `Templates of ${name} not usable: none listed`;
        this.problems.report({ key, kind: "templates", where: name, message, lines: [message] });
      }
    }
    this.problems.sync("templates:", found);
  }
  /** The status item's click: the list of what failed without showing it, with Copy details, Hide until it changes, Copy all and Open the log. */
  showProblems(): void {
    if (!this.host.showProblems) return;
    const detailsOf = (key: string) => this.problems.visible().find((p) => p.key === key);
    const copy = (text: string) => {
      // "copied" only when the write succeeded; a refused write (no secure context, no permission) says so and offers the text
      const done = (r: { ok: true } | { ok: false; reason: string }) => {
        if (this.host.copyResult) this.host.copyResult(r, text);
        else if (r.ok) this.host.info("Details copied");
        else this.host.error(`Could not copy: ${r.reason}`);
      };
      if (!this.host.copyText) return done({ ok: false, reason: "no clipboard on this host" });
      void Promise.resolve()
        .then(() => this.host.copyText?.(text))
        .then(() => done({ ok: true }), (e: unknown) => done({ ok: false, reason: e instanceof Error ? e.message || e.name : String(e) }));
    };
    this.host.showProblems({
      view: () => this.problems.visible().map(problemItem),
      copy: (key) => {
        const p = detailsOf(key);
        if (p) copy(problemDetails(p));
      },
      hide: (key) => this.problems.hide(key),
      copyAll: () => copy(this.problems.visible().map(problemDetails).join("\n\n")),
      openLog: () => this.host.openLog?.(),
    });
  }

  /** The view-level switch: same window, other filter. */
  async switchSurface(name?: string): Promise<void> {
    if (this.surfaces.length === 0) {
      this.host.info("There are no surfaces to switch between: they come from the session module's control tree, which is not available here.");
      return;
    }
    const shown = this.surfaceChoices();
    const picked = name ?? (await this.host.pick("Show which surface?", [ALL, ...shown.map((c) => c.shown)]));
    // a pick is the shown text; a name is the node id or the label
    const choice = picked === undefined || picked === ALL ? picked : (shown.find((c) => c.shown === picked) ?? shown.find((c) => c.surface.name === picked) ?? shown.find((c) => c.surface.label === picked))?.surface.name;
    if (!choice) return;
    this.surface = choice;
    this.showSurface();
    this.sideBar?.rescope();
    this.render();
  }

  /** What the switch lists: the label, with the node id when two surfaces share a label. */
  private surfaceChoices(): Array<{ shown: string; surface: Surface }> {
    return this.surfaces.map((surface) => ({ shown: this.surfaces.filter((x) => x.label === surface.label).length > 1 ? `${surface.label} (${surface.name})` : surface.label, surface }));
  }
  private surfaceLabel(): string {
    return this.surfaceChoices().find((c) => c.surface.name === this.surface)?.shown ?? this.surface;
  }

  /** How often what a closed window left is looked at again (kton.sessions.orphanLookSeconds, at least 1 s; default 60 s). */
  /** With no window client this long, this window's idle conversation views are ended (kton.sessions.leftOpenMinutes, at least 1; default 3). */
  private leftOpenMs(): number {
    const m = this.cfg.leftOpenMinutes;
    return (typeof m === "number" && Number.isFinite(m) && m >= 1 ? m : 3) * 60_000;
  }

  private orphanLookMs(): number {
    const s = this.cfg.orphanLookSeconds;
    return typeof s === "number" && Number.isFinite(s) && s >= 1 ? s * 1000 : 60_000;
  }

  /** Whether a session's row in a session tree says it is busy (the busy column, or the state busy): the first sign of a turn. */
  private sessionBusy(session: string): boolean {
    const row = this.sideBar?.sessionRow(session);
    return !!row && (isYes(row["busy"]) || stateOf(row) === "busy");
  }

  /** The chosen surface's sessions and what holds each session, for the side-bar trees that name a session column. */
  /** Open a lane's terminal, as a click on its Sessions row does (a toast's Open, a lane brought forward). */
  async openLane(lane: string): Promise<void> {
    if (!(await this.sideBar?.openLane(lane))) this.host.log(`lane ${lane}: no Sessions row names it here: no terminal opened`);
  }

  /** A lane's open messages: those whose area routes to its session or its row's label. */
  openFor(session: string, label: string): readonly Row[] {
    const a = this.openByLane.get(session) ?? [];
    const b = label !== session ? (this.openByLane.get(label) ?? []) : [];
    return b.length ? [...a, ...b.filter((m) => !a.includes(m))] : a;
  }

  surfaceScope(): { sessions: ReadonlySet<string> | undefined; held: ReadonlyMap<string, SessionHold>; isMe: (by: string) => boolean; surfaceOf: ReadonlyMap<string, string>; machineOf: ReadonlyMap<string, string> } {
    const s = this.surfaces.find((x) => x.name === this.surface);
    return { sessions: s ? new Set(s.sessions) : undefined, held: this.held, surfaceOf: this.cfg.surfaceSource?.surfaceOf?.() ?? new Map(), machineOf: this.cfg.surfaceSource?.machines?.() ?? new Map(), isMe: (by) => isThisWindow(by, { person: this.identity.person, agent: this.identity.agent, hintName: this.identity.hintName }) };
  }

  /** Recorder handover: it stays its own extension. */
  async openRecorder(): Promise<boolean> {
    let ok: boolean;
    try {
      ok = await this.host.runExternal(this.cfg.recorder.extensionId, this.cfg.recorder.command);
    } catch (e) {
      this.host.error(`The kton recorder could not open: ${(e as Error).message}`);
      return false;
    }
    if (!ok) this.host.info("The kton recorder extension is not installed. Recorded runs are shown there; it stays its own extension.");
    return ok;
  }

  private homeNodes(open: readonly Row[], decisions: readonly Row[]): TreeNode[] {
    const areas = new Map<string, number>();
    for (const m of open) areas.set(m["area"] ?? "?", (areas.get(m["area"] ?? "?") ?? 0) + 1);
    const cannot = this.cannotSign("decision");
    const noDecisions = this.notReadLine("decisions");
    const noMessages = this.notReadLine("messages");
    // what the window cannot read is left out of Home: never counted or marked (the Inbox and the decisions status item say why)
    const nodes: TreeNode[] = [
      ...(noDecisions ? [] : [{
        id: "decisions",
        label: "Decisions waiting",
        description: decisions.length ? `${decisions.length} unread decision${decisions.length === 1 ? "" : "s"}` : "No unread decisions",
        children: decisions.map((d): TreeNode => ({
          id: `d:${d["msg"]}`,
          label: d["title"] ?? "(no title)",
          description: [d["area"] ?? "", ageText(d["when"], Date.now()), `from ${signerLabel(d["from"], d["fromTier"])}`].filter(Boolean).join(" · "),
          command: { id: CMD.openDecision, args: [d["msg"]] },
          // S3.7: a/b on the Home card open the same sign dialog (never one click); then the packages'
          // review-view entries for this proposal (C2.1)
          children: [...parseOptions(d["options"]).map((o) => ({
            id: `d:${d["msg"]}:${o.id}`,
            label: `${o.id} · ${o.label}`,
            description: [o.id === d["recommended"] ? "recommended" : "", cannot ? "signing disabled" : ""].filter(Boolean).join(" · "),
            ...(cannot ? { disabled: true, tooltip: cannot } : { tooltip: "Opens the sign dialog", command: { id: CMD.chooseOption, args: [d["msg"], o.id] } }),
          })), ...this.packages.slotNodes(claimSubject(d["msg"] ?? "", d["type"]))],
        })),
      }]),
      // a window with an Archive has no count of messages here: they stand there
      ...(noMessages || this.archived ? [] : [
        this.answersNode(),
        { id: "inbox", label: "Inbox", description: open.length ? `${open.length} unread message${open.length === 1 ? "" : "s"}` : "No unread messages", command: { id: CMD.focusInbox, args: [] } },
        {
          id: "areas",
          label: "Open by area",
          description: String(areas.size),
          children: [...areas.entries()].sort().map(([a, n]) => ({ id: `a:${a}`, label: a, description: String(n) })),
        },
      ]),
      { id: "recorder", label: "Recorder", tooltip: "Recorded runs: opens the kton recorder extension (it stays its own extension)", command: { id: CMD.openRecorder, args: [] } },
      ...(this.architectureShown() ? [{ id: "architecture", label: "Architecture", tooltip: "What this cockpit holds: compositions, templates, packages and data (read only)", command: { id: CMD.openArchitecture, args: [] } }] : []),
      ...this.packages.areaNodes(),
      ...this.packages.viewNodes(this.archived ? this.cfg.briefingViews : ""),
      ...this.packages.homeNodes(),
      // an id of its own: VS Code keeps a row's state by its id, and one first seen without children stays closed when they come
      ...(this.packages.loaded || this.packages.error ? [] : [{ id: "pkgs-reading", label: "Packages", description: "reading…" }]),
    ];
    if (this.stale) nodes.unshift({ id: "stale", label: "Stale: the last poll failed", description: `data from ${time(this.goodAt)}`, tooltip: this.lastError ?? "" });
    return nodes;
  }

  /** "Answers to your requests": the count only on the header; the status item stays decisions-only. */
  private answersNode(): TreeNode {
    const both = hasKey(this.identity.person) && hasKey(this.identity.agent);
    const waiting = this.waitingAnswers();
    const now = Date.now();
    const noted = this.notedTemplates().length > 0;
    return {
      id: "answers",
      label: "Answers to your requests",
      description: String(waiting.length),
      children: waiting.length
        ? waiting.map((w) => ({
            id: `ans:${w.answer["msg"]}`,
            // with both keys the row says whose request it answers
            label: `${messageLabel(w.answer)}${both ? ` (${w.by === "person" ? this.identity.person.keyName : this.identity.agent.keyName})` : ""}`,
            description: [w.answer["area"] ?? "", ageText(w.answer["when"], now), `from ${signerLabel(w.answer["from"], w.answer["fromTier"])}`].filter(Boolean).join(" · "),
            tooltip: `An answer to your request "${w.request["title"] ?? ""}". Click opens the thread${noted ? "; Actions… has Noted" : ""}.`,
            command: { id: CMD.openThread, args: [w.answer["msg"]] },
            // no template says a Noted here: the row has no Actions… (not shown is not there)
            ...(noted ? { contextValue: "answer" } : {}),
          }))
        : [{ id: "answers:none", label: "No answers waiting. Answers to requests you signed show here." }],
    };
  }

  /**
   * The templates a Noted can be signed with: an `announces` with `answers` and `text` (an older vocabulary's). ADR-035's
   * packages bring none (a Noted may become a reader-side "seen"); when there is none the Noted act is not shown at all.
   */
  private notedTemplates(): TemplateInfo[] {
    return this.templates.filter((t) => (t.name === "announces" || t.name.endsWith("/announces")) && t.fields["answers"] && t.fields["text"]);
  }

  /** `Actions…` on an answer row: a pick with Noted, which opens the sign dialog prefilled (never a one-click sign). */
  async answerActions(nodeId: string | undefined): Promise<SignResult | undefined> {
    const msg = nodeId?.startsWith("ans:") ? nodeId.slice(4) : undefined;
    const row = msg ? this.messages.find((m) => m["msg"] === msg) : undefined;
    if (!row || !msg || !this.notedTemplates().length) return undefined;
    const choice = await this.host.pick(`Actions: ${row["title"] ?? "answer"}`, ["Noted (opens the sign dialog)"]);
    return choice ? this.noted(msg) : undefined;
  }

  /**
   * "Noted" on an answer: an `announces` claim with answers=<the answer> and text "noted", through the sign dialog (the person
   * key, Sign disabled until the box is ticked); the area and title the template needs are the answer's own.
   */
  async noted(msg: string): Promise<SignResult> {
    const row = this.messages.find((m) => m["msg"] === msg);
    if (!row) {
      this.host.error("That answer is no longer in the feed.");
      return "failed";
    }
    // `announces` comes from whatever package offers it (or from none): the template the window offers, by its name, from any
    // package, as the cockpit lists it; several offers: the first, and the log says which
    // only one that can say what a Noted says (answers=<the answer>, text "noted"): one without `answers` would sign a Noted that
    // refers to nothing. The one in the answer's own vocabulary first (row kind <vocab>/requests or announces -> <vocab>/announces).
    const offered = this.notedTemplates();
    if (!offered.length) {
      this.host.error("Noted is not available here: no template this window can sign says a Noted.");
      return "failed";
    }
    const own = (row["kind"] ?? "").replace(/[^/#]+$/, "") + "announces";
    const tpl = offered.find((t) => t.predicate === own) ?? offered[0];
    if (offered.length > 1) this.host.log(`noted: ${offered.length} templates offer announces (${offered.map((t) => t.name + (t.package ? ` from ${t.package}` : "")).join(", ")}); signing with ${tpl?.name}`);
    const id = idOf(msg);
    // a template that also asks why gets the same word: the claim says nothing but that the answer was seen
    const all: Record<string, string> = { answers: id, text: "noted", why: "noted", area: row["area"] ?? "", title: `Noted: ${row["title"] ?? ""}`.trim() };
    const fields = Object.fromEntries(Object.entries(all).filter(([k, v]) => v !== "" && (!tpl || tpl.fields[k])));
    // the control belongs to the template's own package (none: the workbench's), so the sign path finds exactly that template
    const control: ControlInfo = { package: tpl?.package ?? "workbench", name: "noted", template: tpl?.name ?? "announces", kind: "decision" };
    return this.signThroughDialog({ kind: "sign", about: id, fields }, control, `Noted: ${row["title"] ?? id}`);
  }

  /** " · noted by <signer label> · 2 h" on a message somebody noted (muted: the row's description); "" when nobody did. */
  private notedNote(msg: string | undefined): string {
    const now = Date.now();
    return notedOf(this.messages, msg).map((n) => ` · noted by ${signerLabel(n["from"], n["fromTier"])}${ageText(n["when"], now) ? ` · ${ageText(n["when"], now)}` : ""}`).join("");
  }

  private inboxNodes(open: readonly Row[]): TreeNode[] {
    return [...open]
      .sort((a, b) => (b["when"] ?? "").localeCompare(a["when"] ?? ""))
      .map((m) => ({
        id: `m:${m["msg"]}`,
        label: messageLabel(m),
        description: `${kindOf(m["kind"] ?? "")} · ${m["area"] ?? ""} · ${signerLabel(m["from"], m["fromTier"])}${this.notedNote(m["msg"])}${this.stale ? " · stale" : ""}`,
        command: { id: CMD.openThread, args: [m["msg"]] },
      }));
  }

  /** The thread a message is on (its root: the message itself when it opens one), as a claim id. */
  private threadOf(row: Row): string {
    const thread = row["thread"] || this.messages.find((m) => m["msg"] !== undefined && m["msg"] === row["msg"])?.["thread"];
    return idOf(thread || row["msg"] || "");
  }

  /** The closing claims of a message: those about it or about its thread (ADR-035: a thread ends with its closes). */
  private closersOf(row: Row): Row[] {
    const msg = row["msg"] ?? "";
    const thread = this.threadOf(row);
    const ends = (a: Row): boolean => a["answers"] !== undefined && (a["answers"] === msg || idOf(a["answers"]) === thread);
    const polled = this.answers.filter(ends);
    // a closing only the Archive read (the poll reads no closings of a package it reads through its open threads)
    const known = new Set(polled.map((a) => a["d"]));
    return [...polled, ...this.archiveRead.answers.filter((a) => ends(a) && !known.has(a["d"]))];
  }

  /** The package a message came from (its query's provider), for a row of the feed or one drawn before the last poll. */
  private messagePackage(row: Row): string | undefined {
    const fed = this.messages.find((m) => m["msg"] !== undefined && m["msg"] === row["msg"]);
    return this.provider.get(row) ?? (fed ? this.provider.get(fed) : undefined);
  }

  /**
   * The controls a message is answered with (ADR-035 §5): `reply` (the default) and `end` of the package the message came
   * from (threads@1: decision controls signing posts with kind answer, and closes; they answer no template, so they never decide a proposal). The field the person's text goes into is
   * the control's first required input field it does not fix; the fields it fixes (`const`) are filled as they are.
   */
  private answerControl(row: Row, end: boolean): { control: Control; field: string } | { cannot: string } {
    const pkg = this.messagePackage(row);
    if (pkg === undefined) return { cannot: "This message comes from no admitted package here, so there is nothing to answer it with." };
    const name = end ? "end" : "reply";
    const c = this.packages.control(pkg, name);
    if (!c && this.packagesReading()) return { cannot: Workbench.READING };
    if (!c) return { cannot: `${pkg}, which this message comes from, declares no ${name} control, so it cannot be ${end ? "ended" : "answered"} here.` };
    const open = (f: string) => c.input?.consts[f] === undefined;
    const field = (c.input?.required ?? []).find(open) ?? (c.input?.fields ?? []).find(open);
    if (field === undefined) return { cannot: `${pkg}'s ${name} control declares no field for the text.` };
    return { control: c, field };
  }

  /** Why this window cannot answer a message, or undefined. */
  private cannotAnswer(row: Row): string | undefined {
    const a = this.answerControl(row, false);
    return "cannot" in a ? a.cannot : this.cannotSign(a.control.kind);
  }

  /**
   * The closes of a thread root, from the thread's history (`thread`, THREAD bound) of each package read by its open threads:
   * those packages' answers are not read. Not a root, no such package, or a failed read: none (logged).
   */
  private async closesOfThread(hex: string): Promise<RelatedRow[]> {
    const pkgs = (this.packages.queryProviders("thread") ?? []).filter((p) => this.openPkgs.has(p));
    if (!pkgs.length) return [];
    try {
      const rows = (await Promise.all(pkgs.map((pkg) => this.packages.askQuery(pkg, "thread", { THREAD: { type: "iri", value: iriOfHex(hex) } }, 20)))).flat();
      return rows.filter((r) => r["c"] && kindOf(r["kind"] ?? "") === "closes").map((r) => ({ x: r["c"] ?? "", p: "answers", ...(r["from"] ? { from: r["from"] } : {}), ...(r["when"] ? { when: r["when"] } : {}) }));
    } catch (e) {
      this.host.log(`claim ${hex.slice(0, 8)}: its thread could not be read (${describe(e)}); no closes is shown`);
      return [];
    }
  }

  openThread(msg: string, view: { draft?: string; error?: string; end?: boolean } = {}): void {
    // an answer to your request (answers-since) is one of the open messages; the row of the waiting list where it is not
    const row = this.messages.find((m) => m["msg"] === msg) ?? (this.since.length ? this.waitingAnswers().find((w) => w.answer["msg"] === msg)?.answer : undefined) ?? this.archiveRead.messages.find((m) => m["msg"] === msg);
    if (!row) return this.host.error("That message is no longer in the feed.");
    const ans = this.closersOf(row);
    const cannot = this.cannotAnswer(row);
    const key = `thread:${msg}`;
    const paint = (alsoWritten: string | undefined, reveal: boolean): void =>
      this.host.showPanel(
        key,
        row["title"] ?? "Message",
        threadPage(row, ans, nonce(), { answerable: ans.length === 0, about: this.threadOf(row), ...(cannot ? { cannotSign: cannot } : {}), noted: notedOf(this.messages, msg).map((n) => `noted by ${signerLabel(n["from"], n["fromTier"])}${ageText(n["when"], Date.now()) ? ` · ${ageText(n["when"], Date.now())}` : ""}`), ...(alsoWritten ? { alsoWritten } : {}), ...view }),
        ans.length === 0 ? (m) => void this.onThreadIntent(row, m) : undefined,
        reveal,
      );
    const known = this.threadWriters.get(msg);
    paint(known, !this.quiet);
    if (known !== undefined) return;
    // the page shows at once; the meta line gets " · in branch b, also written by …" when the message chained after another key's head
    void this.alsoWrittenOf(msg).then((html) => {
      this.threadWriters.set(msg, html);
      if (html && this.host.openPanels().includes(key)) paint(html, false);
    });
  }

  /** A message's chain note, read once per message (it never changes): the markup, or "" when there is none or it could not be read. */
  private readonly threadWriters = new Map<string, string>();
  private async alsoWrittenOf(msg: string): Promise<string> {
    const hex = hexOfId(msg);
    if (!hex) return "";
    try {
      const out = await this.t.ask({ query: "sparql", sparql: WRITERS_QUERY, bindTerms: { C: { type: "iri", value: iriOfHex(hex) } }, format: "sparql-results+json", timeoutSeconds: 90 });
      const after = out.ok ? chainedAfter(rowsOf(out.value)) : undefined;
      const place = after?.scopeLabel ?? after?.scope;
      return after && place ? alsoWrittenHtml(after, this.ownKeys(), `in ${placeOf(place)}, `) : "";
    } catch {
      return "";
    }
  }

  /**
   * The note after a say whose claim chained onto another key's head (chain.headSigner). Another person's key is named from
   * the trust ring (read only then); a ring that cannot be read leaves its short key id.
   */
  private async signedNote(chain: SayResult["chain"], signedWith: string): Promise<{ readonly text: string; readonly tone: "muted" | "warning" } | undefined> {
    const note = signedIntoNote(chain, this.ownKeys(), {}, signedWith);
    if (note?.tone !== "warning") return note;
    try {
      const g = await this.t.graph();
      if (!g.ok) return note;
      const names: Record<string, string> = {};
      for (const [k, v] of Object.entries(g.value.names)) if (typeof v === "string") names[k] = v;
      return signedIntoNote(chain, this.ownKeys(), names, signedWith) ?? note;
    } catch {
      return note;
    }
  }

  /** The result toast: the window's own other key's note in the same words (information), another person's as a warning of its own. */
  private showSigned(text: string, note: { readonly text: string; readonly tone: "muted" | "warning" } | undefined): void {
    if (!note || note.tone === "muted") return this.host.info(note ? `${text}. ${note.text}.` : text);
    this.host.info(text);
    if (this.host.warn) this.host.warn(`${note.text}.`);
    else this.host.info(`${note.text}.`);
  }

  /** The window's two keys by key id, for the notes that name "your person key" and "your agent key". */
  private ownKeys(): OwnKeys {
    return { person: this.identity.person.keyId, agent: this.identity.agent.keyId };
  }

  /**
   * S2.3: the answer from the thread page, untrusted: checked, planned, then signed about the message's thread root
   * through the control of the package it came from (ADR-035 §5): `reply` (default) or `end` when the page says `end`.
   * The control's kind decides the key, as for every act (threads@1's are decisions: the person key, through the dialog).
   */
  async onThreadIntent(row: Row, raw: unknown): Promise<SignResult> {
    const thread = this.threadOf(row);
    const ctx: SlotContext = { subject: { id: thread, kind: "claim" }, identityName: this.identity.hintName };
    const intent = checkIntent(raw, THREAD_ENTRY, ctx);
    if (!intent.ok || intent.value.kind !== "sign") {
      this.host.log(`refused intent: ${intent.ok ? "not a sign intent" : `${intent.refusal.reason}: ${intent.refusal.detail}`}`);
      return "failed";
    }
    const end = intent.value.fields["end"] === "yes";
    const text = intent.value.fields["text"] ?? "";
    const how = this.answerControl(row, end);
    if ("cannot" in how) {
      this.signRefused(`Not signed: ${how.cannot}`);
      return "failed";
    }
    if (!text.trim()) {
      this.openThread(row["msg"] ?? "", { error: `${how.field} is required`, end });
      return "failed";
    }
    const c = how.control;
    const control: ControlInfo = { package: c.package, name: c.name, template: c.template, kind: c.kind, ...(c.meaning !== undefined ? { meaning: c.meaning } : {}), ...(c.title ? { title: c.title } : {}) };
    const fields = { ...(c.input?.consts ?? {}), [how.field]: text };
    // ui-design's words for an answer: what it does in the title and on the button, the text as written, and the toast
    const name = this.messages.find((m) => m["msg"] && idOf(m["msg"]) === thread)?.["title"] ?? row["title"] ?? thread;
    const wording: SignWording = end
      ? { signLabel: "Sign and end thread", statement: text, signed: "Thread ended · signed with your key" }
      : { signLabel: "Sign and reply", statement: text, signed: "Reply signed with your key" };
    const r = await this.signThroughDialog({ kind: "sign", about: thread, fields }, control, end ? `Sign: end ${name}` : `Sign: reply to ${name}`, undefined, undefined, NO_WAITS, wording);
    if (r === "cancelled") this.openThread(row["msg"] ?? "", { draft: text, end });
    return r;
  }

  /** A decision that was taken opens read only; one this window does not hold, or that waits for another person, says so. */
  private openTaken(msg: string): void {
    const p = this.proposals.find((x) => x["msg"] === msg);
    const by = this.decides.filter((d) => d["answers"] === msg && this.counts(d));
    if (!this.archived || !p || !by.length) return this.host.error("That decision is no longer open.");
    this.host.showPanel(`taken:${msg}`, p["title"] ?? "Decision", takenPage(p, by, nonce()), undefined, !this.quiet);
  }

  /** The badge of the waiting decisions: on Home in a window with an Archive, else on the Decisions view; the other one has none (the key may have changed). */
  private decisionsBadge(n: number): void {
    this.host.setBadge?.(this.archived ? "decisions" : "home", 0, "");
    this.host.setBadge?.(this.archived ? "home" : "decisions", n, n ? decisionsBadgeTooltip(n) : "");
  }

  /** kton.briefing.key names a key: this window has an Archive, and no Inbox and Decisions panes */
  private get archived(): boolean {
    return isKeyId(this.cfg.briefingKey);
  }

  /** what the Archive read beside the poll (which reads open threads only): the messages and closings of the packages read through `open` */
  private archiveRead: { readonly messages: readonly Row[]; readonly answers: readonly Row[] } = { messages: [], answers: [] };

  /**
   * The Archive's Messages: every message of the window's areas, closed threads too, asked when the page opens (the poll reads
   * the open threads only). A click opens the thread. A list the cockpit cut at its limit says so on the page.
   */
  async openArchiveMessages(): Promise<void> {
    if (this.notReadLine("messages")) return this.host.error("The messages cannot be read here.");
    this.host.statusMessage?.("Reading the messages…");
    let cut = false;
    try {
      const openPkgs = this.threadsOpenPackages();
      const all = async (name: string): Promise<Row[]> => {
        const pkgs = (this.packages.queryProviders(name) ?? []).filter((p) => openPkgs.includes(p));
        const read = await Promise.all(pkgs.map(async (pkg) => {
          const { rows, truncated } = await this.namedAnswer(this.packages.queryNameFor(pkg, name));
          if (truncated && name === this.cfg.queries.messages) cut = true;
          for (const r of rows) this.provider.set(r, pkg);
          return rows;
        }));
        return read.flat();
      };
      const [messages, answers] = await Promise.all([all(this.cfg.queries.messages), all(this.cfg.queries.answers)]);
      this.archiveRead = { messages: withdrawnLeftOut([], messages, []).messages, answers };
    } catch (e) {
      return this.host.error(`The messages could not be read: ${describe(e)}`);
    } finally {
      this.host.statusMessage?.("");
    }
    const inSurface = this.areaFilter();
    const k = this.identity;
    const me = new Set([this.cfg.personName, k.hintName, `${k.hintName}-claims`, k.person.keyName, `${k.person.keyName}-claims`, k.person.keyId].filter((n): n is string => !!n && n !== "-claims"));
    // the poll's row where both have one: it is the newer read
    const byId = new Map([...this.archiveRead.messages, ...this.messages].map((m) => [m["msg"] ?? "", m]));
    // every closing once, as a set: closersOf looks through all of them for each message
    const ended = new Set([...this.answers, ...this.archiveRead.answers].flatMap((a) => (a["answers"] ? [idOf(a["answers"])] : [])));
    // to me: named in `to`, or an answer that waits for this window's requests (Home does not list those here)
    const waiting = this.waitingAnswers();
    const answersToMe = new Set(waiting.map((w) => w.answer["msg"]));
    for (const w of waiting) if (!byId.has(w.answer["msg"] ?? "")) byId.set(w.answer["msg"] ?? "", w.answer);
    const rows = messageRows([...byId.values()].filter((m) => inSurface(m["area"])), (m) => ended.has(idOf(m["msg"] ?? "")) || ended.has(idOf(m["thread"] || (m["msg"] ?? ""))), (m) => me.has(m["to"] ?? "") || answersToMe.has(m["msg"]));
    this.showArchive("messages", { title: "Messages", intro: `Everything that was written, also in closed threads.${cut ? ` The cockpit gave only the newest ${this.archiveRead.messages.length}; older ones are not listed.` : ""}`, columns: ["From", "Thread", "Age"], filter: { first: "To me", all: "All messages", start: "all" }, rows, now: Date.now(), asOf: time(new Date()) }, (id) => this.openThread(id));
  }

  /** The Archive's Decisions: the waiting ones first, then those taken. A click opens the decision, a taken one read only. */
  openArchiveDecisions(): void {
    if (this.notReadLine("decisions")) return this.host.error("The decisions cannot be read here.");
    const inSurface = this.areaFilter();
    const taken = this.proposals.filter((p) => inSurface(p["area"])).flatMap((proposal) => {
      const by = this.decides.filter((d) => d["answers"] === proposal["msg"] && this.counts(d)).sort((a, b) => (b["when"] ?? "").localeCompare(a["when"] ?? ""));
      return by[0] ? [{ proposal, decides: by[0] }] : [];
    });
    const rows = decisionRows(this.openDecisions().filter((d) => inSurface(d["area"])), taken);
    this.showArchive("decisions", { title: "Decisions", intro: "The waiting ones first, then those taken.", columns: ["From", "Answer", "Age"], filter: { first: "Waiting", all: "All decisions", start: "all" }, rows, now: Date.now(), asOf: time(this.goodAt) }, (id) => this.openDecision(id, "archive:decisions"));
  }

  /** An Archive page. Pages are untrusted: only an id the page was drawn with opens. */
  private showArchive(kind: "messages" | "decisions", page: Parameters<typeof archivePage>[0], open: (id: string) => void): void {
    const ids = new Set(page.rows.map((r) => r.id));
    this.host.showPanel(`archive:${kind}`, page.title, archivePage(page, nonce()), (m) => {
      const o = m as { kind?: unknown; id?: unknown } | null;
      if (o?.kind === "open" && typeof o.id === "string" && ids.has(o.id)) open(o.id);
    }, !this.quiet);
  }

  /** the view a decision was opened from (its panel's key), by decision: in front again once it is signed */
  private readonly openedFrom = new Map<string, string>();

  /** `from`: the key of the view the click was in, if it was in one. */
  openDecision(msg: string, from?: string): void {
    if (!this.quiet) {
      if (from !== undefined && from !== `decision:${msg}`) this.openedFrom.set(msg, from);
      else this.openedFrom.delete(msg);
    }
    const row = this.openDecisions().find((d) => d["msg"] === msg);
    if (!row) return this.openTaken(msg);
    const cannot = this.cannotSign("decision");
    const choice = this.decideControlFor(row, {});
    const tpl = choice.control ? templateFor(choice.control, this.templates) : undefined;
    const cf = tpl?.fields["conditions"];
    // the first poll does not wait for the start's template list: without the decision's template the page could not say whether
    // it takes a comment. It is shown with the answer off, and drawn again, where it stands, once the list is read
    const pending = this.archived && !cannot && !tpl && !this.tplSettled ? this.templatesReady() : undefined;
    const reading = pending !== undefined;
    void pending?.then(() => {
      if (this.stopped || !this.host.openPanels().includes(`decision:${msg}`) || !this.openDecisions().some((d) => d["msg"] === msg)) return;
      const was = this.quiet;
      this.quiet = true;
      try {
        this.openDecision(msg);
      } finally {
        this.quiet = was;
      }
    });
    this.host.showPanel(
      `decision:${msg}`,
      row["title"] ?? "Decision",
      decisionPage({ ...row, ...(this.nameOfKey(row["decider"]) ? { decider: this.nameOfKey(row["decider"]) as string, deciderKey: (row["decider"] ?? "").replace("https://kton.dev/agent/", "") } : {}) }, nonce(), {
        records: this.records(msg),
        ...(cannot ? { cannotSign: cannot } : {}),
        decidesWith: choice.cannot !== undefined ? { cannot: choice.cannot } : { template: tpl?.name ?? choice.control.template, why: choice.why },
        // the outcome its option buttons sign: the decision template's (optionOutcome), read with the control shown above
        ...(choice.cannot === undefined ? ((v) => (v === undefined ? {} : { optionOutcome: v }))(optionOutcome(tpl, this.packages.control(choice.control.package, choice.control.name))) : {}),
        // structured conditions only where the decision's template has the field (else they would not be signed)
        ...(cf ? { conditions: { when: CONDITION_WHEN } } : {}),
        // a calm window: the answer is given on the page
        ...(this.archived ? { answer: { ...(reading ? { reading } : {}), comment: commentFieldOf(tpl, []) !== undefined, differently: this.decisionActs(row).some((a) => a.kind === "answer"), draft: this.commentDraft(msg) } } : {}),
      }),
      (m) => void (this.archived ? this.onDecisionAnswer(row, m) : this.onDecisionIntent(row, m, { optionClick: true })),
      !this.quiet,
    );
  }

  /**
   * Which template a decision on this proposal signs, and why (a guard counts a decision only in the vocabulary it
   * expects; the window says which one and never offers another): chooseDecideControl, over the proposal's type (its row's
   * `type` column) and the admitted packages' review views, controls and templates (ADR-035 §5).
   */
  decideControlFor(row: Row, fields: Readonly<Record<string, string>>): DecideChoice {
    if (this.packagesReading()) return { fields: { ...fields }, cannot: Workbench.READING };
    // the row of a panel drawn before the last poll: the proposal as the feed has it now
    const fed = this.proposals.find((p) => p["msg"] !== undefined && p["msg"] === row["msg"]);
    const pkg = this.provider.get(row) ?? (fed ? this.provider.get(fed) : undefined);
    const type = row["type"] ?? fed?.["type"];
    const of = this.packages.templateOfType(type, pkg);
    const tpl = of?.name;
    // ktonpkg: a template's answers names a template of its own package, so the package is the proposal template's
    return chooseDecideControl(row, fields, this.templates, this.packages.decisionControlFor(claimSubject(row["msg"] ?? "", type)), { template: tpl, package: of?.package, controls: tpl === undefined ? [] : this.packages.answeringControls(tpl) });
  }

  /**
   * Open by id: a full claim id, its IRI, or a prefix of 8 or more hex digits. It resolves among the proposals and
   * messages this window shows (kton.inbox.areas applies), by their own id and, for a copy a relay re-signed (signer in
   * kton.inbox.relayKeys; the message queries select ?about), by the id it is about: its original. One match opens (an open proposal as its
   * decision, from which it is decided; one for another decider as its Claim page, to read; a message as its thread); several: a
   * pick; none: said so.
   */
  async openById(input?: string): Promise<string> {
    const raw = input ?? (await this.host.input("Open by id: a claim id (sha256:…, its IRI, or 8 or more hex digits)"));
    if (raw === undefined || raw.trim() === "") return "cancelled";
    const q = idPrefix(raw);
    if (!q && tooShortId(raw)) {
      const why = "Give at least 8 hex digits.";
      this.host.error(why);
      return why;
    }
    if (!q) {
      const why = `Not an id: ${raw.trim()} (a claim id is sha256: and 64 hex digits; a short id needs at least 8 hex digits)`;
      this.host.error(why);
      return why;
    }
    const only = this.cfg.inboxAreas?.filter((a) => a !== "");
    const shown = (r: Row) => !only?.length || (r["area"] !== undefined && only.includes(r["area"]));
    const hex = (v: string | undefined) => /([0-9a-f]{64})$/.exec(idOf(v ?? ""))?.[1] ?? "";
    const open = new Set(this.openDecisions().map((d) => d["msg"]));
    const found: Array<{ row: Row; kind: "decision" | "decided" | "message"; via?: string }> = [];
    for (const [rows, isProposal] of [[this.proposals, true], [this.messages, false]] as const) {
      for (const r of rows) {
        if (!shown(r)) continue;
        const own = hex(r["msg"]).startsWith(q);
        // the id a row is about counts as its original only for a copy a configured relay re-signed (kton.inbox.relayKeys)
        const relay = (this.cfg.relayKeys ?? []).includes(signerKeyId(r["s"]) ?? "");
        const about = relay ? hex(r["about"]) : "";
        const viaAbout = !own && about !== "" && about.startsWith(q);
        if (!own && !viaAbout) continue;
        found.push({ row: r, kind: isProposal ? (open.has(r["msg"]) ? "decision" : "decided") : "message", ...(viaAbout ? { via: `sha256:${about}` } : {}) });
      }
    }
    if (found.length === 0) return this.openClaimById(q, raw.trim());
    let hit = found[0];
    if (found.length > 1) {
      const labels = found.map((f, i) => `${i + 1}. ${f.row["title"] ?? f.row["msg"]} · ${f.kind === "message" ? "message" : "proposal"} ${hex(f.row["msg"]).slice(0, 8)}${f.via ? ` (copy of ${f.via.slice(7, 15)})` : ""}`);
      const pick = await this.host.pick(`${found.length} match ${raw.trim()}: open which?`, labels);
      if (!pick) return "cancelled";
      hit = found[labels.indexOf(pick)];
    }
    if (!hit) return "cancelled";
    const msg = hit.row["msg"] ?? "";
    const copy = hit.via ? ` (a copy of ${hit.via.slice(0, 15)}…, about it)` : "";
    if (hit.kind === "decision") {
      this.openDecision(msg);
      return `Opened the decision ${idOf(msg)}${copy}`;
    }
    if (hit.kind === "message") {
      this.openThread(msg);
      return `Opened the thread ${idOf(msg)}${copy}`;
    }
    const by = this.decides.filter((d) => d["answers"] === msg && this.counts(d)).map((d) => `${signerLabel(d["by"], d["byTier"])}${d["when"] ? ` at ${d["when"]}` : ""}${d["choice"] ? ` (${d["choice"]})` : ""}`);
    if (!by.length) {
      // nobody decided it: openDecisions leaves out a proposal that names a decider who is not this window's person, too.
      // Short, what matters first: VS Code cuts a notice after about 60 characters; the page says who decides (forAnother)
      const open = `Read only, for another to decide: ${hit.row["title"] ?? idOf(msg)}${copy}`;
      this.host.info(open);
      await this.openClaimById(hex(msg), hex(msg).slice(0, 8));
      return open;
    }
    const text = `${hit.row["title"] ?? idOf(msg)}${copy}: already decided by ${by.join(", ")}.`;
    this.host.info(text);
    return text;
  }

  /** The decider a proposal of this window names, when that is not this window's person and no decision that counts is known; else undefined. */
  private forAnother(hex: string): string | undefined {
    const row = this.proposals.find((p) => hexOfId(p["msg"]) === hex);
    if (!row || this.openDecisions().some((d) => d["msg"] === row["msg"]) || this.decides.some((d) => d["answers"] === row["msg"] && this.counts(d))) return undefined;
    return (row["decider"] ?? "").trim().replaceAll("https://kton.dev/agent/", "") || undefined;
  }

  /** The name the claims this window read give a key (the label of their signer); undefined when none was read from it, two names were, or another key has that name too. */
  private nameOfKey(key: string | undefined): string | undefined {
    const id = (key ?? "").trim().replace("https://kton.dev/agent/", "").toLowerCase();
    if (!/^[0-9a-f]{16}$/.test(id)) return undefined;
    const keysOf = new Map<string, Set<string>>();
    for (const r of [this.proposals, this.messages, this.decides, this.answers, ...this.since.map((x) => x.rows)].flat()) {
      const k = signerKeyId(r["s"]);
      const name = r["from"] || r["by"];
      if (k && name) keysOf.set(name, (keysOf.get(name) ?? new Set()).add(k));
    }
    const names = [...keysOf].filter(([, keys]) => keys.has(id));
    return names.length === 1 && names[0]?.[1].size === 1 ? names[0][0] : undefined;
  }

  /** How long the search for a claim by id may take before it says so (cross-scope reads can take a minute). */
  claimSearchTimeoutMs = 100_000;

  private working<T>(title: string, work: () => Promise<T>): Promise<T> {
    return this.host.progress ? this.host.progress(title, work) : work();
  }

  /**
   * Any claim by an id prefix, when no proposal or message of this window has it: ONE ask for the claims this window
   * can read (all scopes, the normal ask path, so trust tiers apply). One match opens its Claim page; several: a pick; none
   * (or only what the window cannot read): said so, never a count or a hint of the rest.
   */
  private async openClaimById(prefix: string, shown: string): Promise<string> {
    this.host.log(`ask sparql claim by id ${prefix}`);
    let timer: ReturnType<typeof setTimeout> | undefined;
    const slow = new Promise<"slow">((r) => { timer = setTimeout(() => r("slow"), this.claimSearchTimeoutMs); });
    const timedOut = "The search took too long; try a longer id.";
    try {
      const out = await this.working(`Looking for claim ${shown}…`, () => Promise.race([this.t.ask({ query: "sparql", sparql: FIND_QUERY, bind: { HEX: prefix }, format: "sparql-results+json", timeoutSeconds: 90 }, { supersede: "claim-by-id" }), slow]));
      if (out === "slow") {
        this.host.error(timedOut);
        return timedOut;
      }
      if (!out.ok) {
        const why = /time.?out|timed out|too long/i.test(`${out.refusal.code} ${out.refusal.reason}`) ? timedOut : `The cockpit refused the search: ${out.refusal.reason}`;
        this.host.error(why);
        return why;
      }
      this.noteWarnings(warningsOf(out.value));
      const found = distinctClaims(rowsOf(out.value), prefix);
      if (found.length === 0) {
        const why = `No claim with the id ${shown} that this window can read.`;
        this.host.info(why);
        return why;
      }
      let hit = found[0];
      if (found.length > 1) {
        const now = Date.now();
        const digits = pickDigits(found);
        const labels = found.map((r) => pickLabel(r, now, digits));
        const pick = await this.host.pick(`Several claims start with ${shown}: open which?`, labels);
        if (!pick) return "cancelled";
        hit = found[labels.indexOf(pick)];
      }
      return hit ? await this.openClaim(hit) : "cancelled";
    } catch (e) {
      const why = `The search failed: ${e instanceof Error ? e.message : String(e)}`;
      this.host.error(why);
      return why;
    } finally {
      if (timer) clearTimeout(timer);
    }
  }

  /** What say's answers told this window about the files it signed, by hash: the path, and where the bytes were kept. */
  private readonly keptNotes = new Map<string, KeptNote>();

  private noteKept(claimId: string, kept: ReadonlyArray<{ path: string; hash?: string; where: string; why?: string }> | undefined): void {
    for (const k of kept ?? []) if (k.hash && /^sha256:[0-9a-f]{64}$/.test(k.hash)) this.keptNotes.set(`${hexOfId(claimId) ?? claimId}:${k.hash.slice(7)}`, { path: k.path, where: k.where, ...(k.why ? { why: k.why } : {}) });
  }

  /**
   * The Signed files rows of a claim: its hash values that are no claim this window reads. A claim carries only the hash;
   * the path is known only for a file this window signed itself. The bytes come from `.kton/blobs`, then `.kton/local/blobs`,
   * checked against the hash; never from the working copy.
   */
  private async signedRowsOf(claimId: string, pred: string | undefined, fields: readonly FieldRow[], kept?: KeptAnswer): Promise<Array<{ row: SignedRow; abs?: string }>> {
    const root = this.host.repoRoot;
    if (!root) return [];
    // the record's files first; then the claim's own file candidates the record does not list (as without a record)
    const out: Array<{ row: SignedRow; abs?: string }> = kept && kept.record !== "none" ? await this.keptRows(root, kept) : [];
    const listed = new Set(out.map((x) => x.row.hex));
    const tpl = pred ? this.templates.find((t) => t.predicate === pred) : undefined;
    for (const c of fileCandidates(fields)) {
      if (listed.has(c.hex)) continue;
      const f = await findSigned(root, c.hex);
      // a reference field's value is shown here only when its bytes are here: otherwise it stays a reference
      if (c.reference && f.kind === "missing") continue;
      const note = this.keptNotes.get(`${hexOfId(claimId) ?? claimId}:${c.hex}`);
      // with no copy here, a hash is a file only when this window kept it, or the template says so (subject: target foton; field: type file)
      const isFile = note !== undefined || (c.field === "about" ? tpl?.target === "foton" : tpl?.fields[c.field]?.type === "file");
      if (f.kind === "missing" && !isFile) continue;
      const w = await workingState(root, note?.path, c.hex);
      const missing: SignedRow["state"] = /keepMaxBytes/.test(note?.why ?? "") ? "big" : /claims\.keep is off/.test(note?.why ?? "") ? "off" : "notHere";
      const state: SignedRow["state"] = f.kind === "found" ? (isText(f.bytes) ? "found" : "binary") : f.kind === "mismatch" ? "mismatch" : missing;
      if (f.kind === "mismatch") this.host.log(`the kept copy (${f.where}) of sha256:${c.hex} hashes to ${f.actual}; not opened`);
      out.push({ row: { name: note?.path ?? SIGNED_TEXT.unnamed(c.label), hex: c.hex, state, ...(f.kind === "found" && state === "binary" ? { size: sizeText(f.bytes.length) } : {}), ...(w ? { work: w.state } : {}) }, ...(w?.abs ? { abs: w.abs } : {}) });
    }
    return out;
  }

  /**
   * The rows from the cockpit's record of what the say kept (`ask kept`), for every listed file. The path is shown and its working
   * file compared only as the answer says (`current`), and only inside the repository; the bytes opened are the verified blob.
   * "unchanged since" and "changed since" only when the claim carries the hash (`signed`): the record itself is unsigned.
   */
  private async keptRows(root: string, kept: KeptAnswer): Promise<Array<{ row: SignedRow; abs?: string }>> {
    const out: Array<{ row: SignedRow; abs?: string }> = [];
    for (const k of kept.files) {
      const hex = hexOfId(k.hash);
      // the record is unsigned: a hash the claim does not carry (signed false) is no signed file of it, so it is not listed as one
      if (!hex || !k.path || k.signed !== true) continue;
      const f = await findSigned(root, hex);
      const why = k.why ?? "";
      const missing: SignedRow["state"] = kept.record === "shared" && k.here !== true && k.where === "local" ? "otherCheckout" : /keepMaxBytes/.test(why) ? "big" : /claims\.keep is off/.test(why) ? "off" : "notHere";
      const state: SignedRow["state"] = f.kind === "found" ? (isText(f.bytes) ? "found" : "binary") : f.kind === "mismatch" ? "mismatch" : missing;
      if (f.kind === "mismatch") this.host.log(`the kept copy (${f.where}) of sha256:${hex} hashes to ${f.actual}; not opened`);
      const abs = localPath(root, k.path);
      const work = k.current === "gone" ? "absent" : k.current === "same" ? "unchanged" : k.current === "changed" ? "changed" : undefined;
      out.push({
        row: { name: k.path, hex, state, record: true as const, compare: abs !== undefined, ...(f.kind === "found" && state === "binary" ? { size: sizeText(f.bytes.length) } : {}), ...(work ? { work } : {}) },
        ...(abs ? { abs } : {}),
      });
    }
    return out;
  }

  /** Whether this connection's cockpit knows `ask kept`: unknown once it refused the query, and then not asked again. */
  private keptUnsupported = false;

  /** `ask kept` for a claim; undefined when the cockpit does not know the query (remembered), or cannot answer: the page is as it was. */
  private async askKept(hex: string): Promise<KeptAnswer | undefined> {
    if (this.keptUnsupported) return undefined;
    try {
      const out = await this.t.ask({ query: "kept", ref: `sha256:${hex}` });
      if (!out.ok) {
        if (/unknown query/i.test(out.refusal.reason)) this.keptUnsupported = true;
        else this.host.log(`ask kept: ${out.refusal.reason}`);
        return undefined;
      }
      const k = out.value.kept;
      return k && ["local", "shared", "none"].includes(k.record) && Array.isArray(k.files) ? k : undefined;
    } catch (e) {
      this.host.log(`ask kept failed: ${describe(e)}`);
      return undefined;
    }
  }

  /** Open the signed version of a row (or a diff against the working file), after checking its bytes again. Never the working copy. */
  private async openSignedFile(x: { row: SignedRow; abs?: string } | undefined, compare: boolean, when: string | undefined, width?: unknown): Promise<void> {
    const beside = opensBeside(width);
    const root = this.host.repoRoot;
    if (!x || !root || x.row.state !== "found" || (compare && (x.row.compare === false || x.row.work !== "changed"))) return;
    const f = await findSigned(root, x.row.hex);
    if (f.kind !== "found") {
      this.host.log(f.kind === "mismatch" ? `the kept copy (${f.where}) of sha256:${x.row.hex} hashes to ${f.actual}; not opened` : `no kept copy of sha256:${x.row.hex}`);
      this.host.error(f.kind === "mismatch" ? SIGNED_TEXT.mismatch : SIGNED_TEXT.notHere);
      return;
    }
    const name = x.row.name.split("/").pop() ?? x.row.name;
    const day = dayMonth(when);
    const h8 = short8(x.row.hex);
    if (compare) {
      if (!x.abs || !this.host.compareSigned) return;
      this.host.log(await this.host.compareSigned({ title: SIGNED_TEXT.diff(name, day), name, hex: x.row.hex, bytes: f.bytes, working: x.abs, beside }));
      return;
    }
    if (this.host.openSigned) this.host.log(await this.host.openSigned({ title: SIGNED_TEXT.tab(name, day, h8), name, hex: x.row.hex, bytes: f.bytes, beside }));
  }

  /** digests of batches whose outcome was unknown (a timeout): the same statements signed again ask the cockpit to skip repeats */
  private readonly unknownBatches = new Set<string>();
  /** the opening of a claim page whose checks may answer, by panel key: an older opening or a closed panel drops its answers */
  private readonly claimChecks = new Map<string, object>();
  /** A sign that did not happen: the toast, and the reason in the log too (the composition's own line only says "see the sign dialog"). */
  /**
   * Signed and stored, but the cockpit refused after the store (a push that failed, a busy store): never only an info toast,
   * which goes by unread. A warning, kept in the status bar until something replaces it, and the reason in the log.
   */
  private storedRefused(text: string, logLine: string): void {
    this.host.log(logLine);
    if (this.host.warn) this.host.warn(text);
    else this.host.info(text);
    this.host.statusMessage?.(text, { sticky: true });
  }

  private signRefused(text: string): void {
    this.host.log(`sign refused: ${text}`);
    this.host.error(text);
    // also in the status bar: a click whose dialog never opens is never silent, even with notifications hidden
    this.host.statusMessage?.(text);
  }

  /** The withdrawals of a claim, from every admitted package that brings the withdrawals query (none: none are known). */
  private async withdrawalsOf(hex: string): Promise<Row[]> {
    const pkgs = this.packages.queryProviders("withdrawals") ?? [];
    const all = await Promise.all(pkgs.map((pkg) => this.named(this.packages.queryNameFor(pkg, "withdrawals")).catch((e: unknown) => {
      this.host.log(`withdrawals of ${pkg}: not read (${describe(e)})`);
      return [] as Row[];
    })));
    return all.flat().filter((w) => hexOfId(w["answers"]) === hex);
  }

  /** The template a predicate is the claims of: the listing's, else an admitted package's. */
  private templateNameOf(pred: string | undefined): string | undefined {
    if (!pred) return undefined;
    return this.templates.find((t) => t.predicate === pred)?.name.replace(/^.*\//, "") ?? this.packages.templateOfType(pred)?.name;
  }

  /** What the template of a predicate declares it answers (ktonpkg's template field `answers`): the listing's, else its package's. */
  private answersOfPredicate(pred: string | undefined): string | undefined {
    if (!pred) return undefined;
    const listed = this.templates.find((t) => t.predicate === pred);
    if (listed?.answers) return listed.answers;
    const t = this.packages.templateOfType(pred, listed?.package);
    return t ? this.packages.templateAnswers(t.package, t.name) : undefined;
  }

  /** The package of the template a predicate is the claims of: the listing's, else an admitted package's. */
  private packageOfPredicate(pred: string | undefined): string | undefined {
    if (!pred) return undefined;
    return this.templates.find((t) => t.predicate === pred)?.package ?? this.packages.templateOfType(pred)?.package;
  }

  /** The read-only Claim page of a claim this window reads: its fields, what it refers to and what answers it. */
  async openClaim(meta: Row): Promise<string> {
    const hex = hexOfId(meta["c"]);
    if (!hex) return "cancelled";
    // what the window knows of this claim from now on: the Insert pick and the reference check resolve it
    this.seenClaims.set(hex, { hex, title: claimTitle(meta["title"], meta["tpl"] ?? meta["pred"], meta["from"]), kind: kindOf(meta["tpl"] ?? meta["pred"] ?? "claim"), ...(meta["when"] ? { at: meta["when"] } : {}), group: "claims" });
    const iri = iriOfHex(hex);
    const bindTerms = { C: { type: "iri" as const, value: iri } };
    const read = async <R>(sparql: string, map: (r: Row) => R): Promise<R[]> => {
      const out = await this.t.ask({ query: "sparql", sparql, bindTerms, format: "sparql-results+json", timeoutSeconds: 90 });
      if (!out.ok) throw new Error(out.refusal.reason);
      this.noteWarnings(warningsOf(out.value));
      return rowsOf(out.value).map(map);
    };
    try {
      const keptAsk = this.askKept(hex); // in parallel with the other asks; never rejects
      // the writers read is a note only: one that fails leaves the page without it
      const [fieldRows, relatedRows, writerRows] = await this.working(`Reading claim ${short8(hex)}…`, () => Promise.all([read(FIELDS_QUERY, (r) => r), read(RELATED_QUERY, (r) => r), read(WRITERS_QUERY, (r) => r).catch(() => [] as Row[])]));
      // one row per triple, and per related claim: a claim with two signers (or two titles) comes back once per binding.
      // The signers' labels are joined ("Requests by alice, bob"), the first title and template kept.
      const fieldAt = new Map<string, { row: Row; from: string[] }>();
      for (const r of fieldRows) {
        const k = `${r["p"] ?? ""}\u0000${r["o"] ?? ""}`;
        const e = fieldAt.get(k) ?? { row: r, from: [] };
        if (r["rfrom"] && !e.from.includes(r["rfrom"])) e.from.push(r["rfrom"]);
        fieldAt.set(k, e);
      }
      const fields: FieldRow[] = [...fieldAt.values()].map(({ row: r, from }): FieldRow => ({ p: r["p"] ?? "", o: r["o"] ?? "", ...(r["ref"] ? { ref: true, rt: claimTitle(r["rt"], r["rtpl"] ?? r["rpred"], from.join(", ") || undefined) } : {}) }));
      const relatedAt = new Map<string, { row: Row; from: string[] }>();
      for (const r of relatedRows) {
        const k = `${r["x"] ?? ""}\u0000${r["p"] ?? ""}`;
        const e = relatedAt.get(k) ?? { row: r, from: [] };
        if (r["from"] && !e.from.includes(r["from"])) e.from.push(r["from"]);
        // a co-signed withdrawal counts when the claim's own signer is one of its signers
        if (r["s"] !== undefined && r["s"] === meta["s"]) e.row = r;
        relatedAt.set(k, e);
      }
      const related: RelatedRow[] = [...relatedAt.values()].map(({ row: r, from }): RelatedRow => ({ x: r["x"] ?? "", p: r["p"] ?? "", ...(r["pred"] ? { pred: r["pred"] } : {}), ...(r["s"] ? { s: r["s"] } : {}), ...(from.length ? { from: from.join(", ") } : {}), ...(r["when"] ? { when: r["when"] } : {}), ...(r["title"] ? { title: r["title"] } : {}) }));
      const subject = claimSubject(iri, meta["pred"]);
      const nodes = this.packages.slotNodes(subject);
      const withTitle: Row = { ...meta };
      const signed = await this.signedRowsOf(`sha256:${hex}`, meta["pred"], fields, await keptAsk);
      const key = `claim:${hex}`;
      const after = chainedAfter(writerRows);
      // what closes it: the admitted packages' answers query (ADR-035), not a template name
      const answered: RelatedRow[] = this.answers.filter((a) => a["d"] && a["answers"] && hexOfId(a["answers"]) === hex).map((a) => ({ x: a["d"] ?? "", p: "answers", ...(a["s"] ? { s: a["s"] } : {}), ...(a["by"] ? { from: a["by"] } : {}), ...(a["when"] ? { when: a["when"] } : {}) }));
      // a package read by its open threads brings no answers: what closed a thread root is in that thread's history (threads/thread)
      const closers = answered.length ? answered : await this.closesOfThread(hex);
      // withdrawn: the admitted packages' withdrawals query (decisions@1), which says whether the proposer withdrew it
      const withdrawals: WithdrawalRow[] = (await this.withdrawalsOf(hex)).map((w) => ({ x: w["d"] ?? "", byProposer: w["byProposer"] === "true", ...(w["by"] ? { from: w["by"] } : {}), ...(w["when"] ? { when: w["when"] } : {}) }));
      // answered by, where the relation is a decision's: a claim about this one whose template declares it answers this one's (G4)
      const ownTpl = this.templateNameOf(meta["pred"]);
      const gone = new Set(withdrawals.map((w) => w.x));
      // a template's answers names a template of its own package (ktonpkg), so the package has to match too
      const ownPkg = this.packageOfPredicate(meta["pred"]);
      const answeredBy = ownTpl === undefined ? [] : related.filter((r) => r.p.split(/[#/]/).pop() === "about" && !gone.has(r.x) && this.answersOfPredicate(r.pred) === ownTpl && this.packageOfPredicate(r.pred) === ownPkg);
      // the words for its fields' values: what the controls of its package that say its template label them (JSON Schema titles)
      const labels = ownTpl !== undefined && ownPkg !== undefined ? valueLabels(this.packages.controlsSaying(ownPkg, ownTpl)) : undefined;
      const decider = this.forAnother(hex);
      const base = { id: `sha256:${hex}`, meta: withTitle, ...(decider ? { decider, ...(this.nameOfKey(decider) ? { deciderName: this.nameOfKey(decider) as string } : {}) } : {}), fields, related, closers, withdrawals, answeredBy, ...(labels ? { labels } : {}), ...(after ? { after, own: this.ownKeys() } : {}), signed: signed.map((x) => x.row), slots: nodes.map((n) => ({ label: n.label, ...(n.description ? { description: n.description } : {}) })) };
      // The package checks (claim-check entries) of this claim: the page is shown at once with "checking…" (or a fresh answer kept in memory);
      // each check then answers on its own and the page is drawn again. A check never blocks the page or an act.
      // (an e2e for this comes with a test package that declares a check, once the cockpit the harness pins knows the slot)
      const checkEntries = this.packages.checkEntries(subject);
      const states: CheckState[] = checkEntries.map((e) => this.packages.cachedCheck(hex, e) ?? { status: "running" });
      const mine = {};
      // each entry's latest run: an older run of it (before Check again) that answers late is dropped
      const runs: number[] = checkEntries.map(() => 0);
      this.claimChecks.set(key, mine);
      const paint = (reveal: boolean) =>
        this.host.showPanel(key, `Claim ${short8(hex)}`, claimPage({ ...base, now: Date.now(), ...(checkEntries.length ? { checks: { entries: checkEntries.map((e, i) => ({ label: e.label, state: states[i] as CheckState })) } } : {}) }, nonce()), onMessage, reveal);
      const runChecks = (force: boolean): void => {
        checkEntries.forEach((e, i) => {
          if (force) states[i] = { status: "running" };
          else if (states[i]?.status !== "running") return;
          const run = ++(runs[i] as number);
          void this.packages.runCheck(hex, e, subject).then((r) => {
            // dropped: a newer opening of this claim took over, or the panel was closed meanwhile
            if (this.claimChecks.get(key) !== mine || !this.host.openPanels().includes(key) || runs[i] !== run) return;
            states[i] = r;
            paint(false);
          });
        });
        if (force) paint(false);
      };
      const onMessage = (m: unknown): void => {
        const msg = (m ?? {}) as { kind?: unknown; id?: unknown; index?: unknown };
        if (msg.kind === "open" && typeof msg.id === "string" && hexOfId(msg.id) && /^sha256:/.test(msg.id)) void this.openById(msg.id);
        else if ((msg.kind === "signed" || msg.kind === "compare") && typeof msg.index === "number") void this.openSignedFile(signed[msg.index], msg.kind === "compare", meta["when"], (m as { width?: unknown }).width);
        else if (msg.kind === "slot" && typeof msg.index === "number") {
          const k = nodes[msg.index]?.command?.args[0];
          if (typeof k === "string") void this.openSlot(k, subject);
        } else if (msg.kind === "check-again") runChecks(true);
      };
      paint(!this.quiet);
      runChecks(false);
      return `Opened the claim sha256:${hex}`;
    } catch (e) {
      const why = `The claim could not be read: ${e instanceof Error ? e.message : String(e)}`;
      this.host.error(why);
      return why;
    }
  }

  /** S3.7: an option on the Home card: the same checked intent and the same dialog as the Decision panel. */
  async chooseOption(msg: string, option: string): Promise<SignResult> {
    this.openedFrom.delete(msg); // an act of the side bar: no view comes back after it
    const row = this.openDecisions().find((d) => d["msg"] === msg);
    if (!row) {
      this.host.error("That decision is no longer open.");
      return "failed";
    }
    const id = idOf(msg);
    return this.onDecisionIntent(row, { kind: "sign", about: id, fields: { answers: id, choice: option } }, { optionClick: true });
  }

  /**
   * An option clicked in the Decisions view: the one person sign dialog, titled `Sign: <option> on <decision>`, with an
   * optional note field in that same dialog. The click only opens the dialog: Sign there signs, Escape or Cancel signs nothing.
   */
  async decideOption(msg: string, option: string): Promise<SignResult> {
    this.openedFrom.delete(msg); // an act of the side bar: no view comes back after it
    const row = this.openDecisions().find((d) => d["msg"] === msg);
    const opt = row ? parseOptions(row["options"]).find((x) => x.id === option) : undefined;
    if (!row || !opt) {
      this.host.error(row ? "That option is not one of the decision's options." : "That decision is no longer open.");
      return "failed";
    }
    const id = idOf(msg);
    return this.onDecisionIntent(row, { kind: "sign", about: id, fields: { answers: id, choice: option } }, { title: `Sign: ${opt.label} on ${row["title"] ?? id}`, note: { label: "Note (optional)", required: false }, optionClick: true });
  }

  /**
   * Reject or Answer differently on a decision in the Decisions view: the same dialog, titled `Sign: Reject on <decision>`
   * (an optional note) or `Sign: Answer differently on <decision>` (the answer, required, typed into the dialog).
   */
  async answerDecision(msg: string, how: "reject" | "answer"): Promise<SignResult> {
    const row = this.openDecisions().find((d) => d["msg"] === msg);
    if (!row) {
      this.host.error("That decision is no longer open.");
      return "failed";
    }
    const id = idOf(msg);
    const reject = how === "reject";
    return this.onDecisionIntent(row, { kind: "sign", about: id, fields: { answers: id, [OUTCOME]: reject ? REJECT : MODIFIED } }, {
      title: `Sign: ${reject ? "Reject" : "Answer differently"} on ${row["title"] ?? id}`,
      note: reject ? { label: "Note (optional)", required: false } : { label: "Your answer", required: true },
    });
  }

  /**
   * The acts a decision in the Decisions view has: Reject and Answer differently where its decision template takes that
   * outcome (and, for an answer, a text) and this window can sign; Open the lane's session for each lane of the proposal's
   * signer (lane@1's lane query bound KEY to the signer's key id, never an area's route) that has a Sessions row here. An act
   * that would be refused is not shown (decisionNoSession says why there is none).
   */
  decisionActs(row: Row): DecisionAct[] {
    const out: DecisionAct[] = [];
    const choice = this.cannotSign("decision") ? undefined : this.decideControlFor(row, {});
    const tpl = choice?.control ? templateFor(choice.control, this.templates) : undefined;
    const outcomes = tpl?.fields[OUTCOME]?.values ?? [];
    if (outcomes.includes(REJECT)) out.push({ kind: "reject" });
    if (outcomes.includes(MODIFIED) && noteFieldOf(tpl, [OUTCOME, "thread"]) !== undefined) out.push({ kind: "answer" });
    for (const lane of this.proposerSessions(row) ?? []) if (this.sideBar?.hasLane(lane)) out.push({ kind: "session", lane });
    return out;
  }

  /** The sessions of the proposal signer's lane (lane@1 `lane`, KEY = the signer's key id); undefined while not known yet. */
  private proposerSessions(row: Row): readonly string[] | undefined {
    const key = signerKeyId(row["s"]);
    if (key === undefined) return [];
    if (!this.laneOfKey.available()) return [];
    return this.laneOfKey.sessionsOf(key);
  }

  /**
   * Why a decision has no Open the lane's session: its signer has no lane here (no key id, no lane package, no lane claim for
   * the key) or that lane has no Sessions row here. A muted row, never a working act; nothing is guessed from the area.
   * Undefined while the lane is still being asked, or when there is an act.
   */
  decisionNoSession(row: Row): { readonly label: string; readonly tooltip: string } | undefined {
    const sessions = this.proposerSessions(row);
    if (sessions === undefined) return undefined;
    if (sessions.some((x) => this.sideBar?.hasLane(x))) return undefined;
    const who = signerLabel(row["from"], row["fromTier"]);
    const why =
      signerKeyId(row["s"]) === undefined
        ? "The proposal names no signer key, so its lane cannot be found."
        : !this.laneOfKey.available()
          ? "No admitted package brings the lane query, so the proposer's lane cannot be found."
          : sessions.length
            ? `The proposer's lane runs as ${sessions.join(", ")}, which has no Sessions row in this window.`
            : "No current lane claim names the proposer's key.";
    return { label: `${who} has no session here`, tooltip: why };
  }

  /** `Actions…` on a decision in the Decisions view: a pick of its acts (decisionActs); nothing is signed from the pick itself. */
  async decisionActions(nodeId: string | undefined): Promise<SignResult | "opened" | undefined> {
    const msg = nodeId?.startsWith("dv:") ? nodeId.slice(3) : undefined;
    const row = msg ? this.openDecisions().find((d) => d["msg"] === msg) : undefined;
    if (!row || !msg) return undefined;
    const acts = this.decisionActs(row);
    if (!acts.length) return undefined;
    const labels = acts.map(actLabel);
    const chosen = await this.host.pick(`Actions: ${row["title"] ?? "decision"}`, labels);
    const act = acts[labels.indexOf(chosen ?? "")];
    if (!act) return undefined;
    if (act.kind === "session") {
      // a stopped lane is never attached: its message offers Start
      this.laneNotices.open(act.lane);
      return "opened";
    }
    this.openedFrom.delete(msg); // an act of the side bar: no view comes back after it
    return this.answerDecision(msg, act.kind);
  }

  /** The Decisions view and its badge: the decisions waiting for this person (the same list as Home's). */
  private renderDecisionsView(decisions: readonly Row[]): void {
    const notRead = this.notReadLine("decisions");
    this.host.setTree("decisions", decisionsViewNodes({ decisions, now: Date.now(), acts: (r) => this.decisionActs(r), noSession: (r) => this.decisionNoSession(r), slots: (r) => this.packages.slotNodes(claimSubject(r["msg"] ?? "", r["type"])), ...(notRead ? { notRead } : {}), ...(this.cannotSign("decision") ? { cannotSign: this.cannotSign("decision") as string } : {}) }));
    const n = notRead ? 0 : decisions.length;
    this.decisionsBadge(n);
  }

  /**
   * The plan the dialog's Sign stands for: with a note field, the note typed into the dialog in its field (withNote: the digest
   * covers it); an answer that must have text and has none, or a note the template cannot take, signs nothing and says so
   * in the dialog.
   */
  private notedPlan(dialogId: string, p: SignPlan, answer: boolean | { readonly note: string }, note: NoteAsk | undefined): SignPlan | undefined {
    if (!note) return p;
    const text = typeof answer === "object" ? answer.note : "";
    const why = note.required && text.trim() === "" ? `${note.label} is empty` : undefined;
    const out = why === undefined ? withNote(p, note.field, text, this.templates) : undefined;
    if (out?.ok) return out.value;
    const reason = `Not signed: ${why ?? (out && !out.ok ? out.refusal.reason : "")}`;
    this.host.signOutcome(dialogId, false, reason);
    this.signRefused(reason);
    return undefined;
  }

  /** the decision clicks being prepared (proposal and option): a second click on one starts no second plan */
  private readonly clicking = new Set<string>();

  /** An intent from the decision page or the Home card: untrusted. Checked, planned, shown in the dialog, then signed. */
  /** The comments typed on decision pages and not signed yet, by decision id, the newest last; kept over a reload. */
  private commentDrafts(): Array<readonly [string, string]> {
    const v = this.host.memo?.get(COMMENT_DRAFTS);
    return Array.isArray(v) ? v.filter((x): x is [string, string] => Array.isArray(x) && typeof x[0] === "string" && typeof x[1] === "string") : [];
  }
  private commentDraft(msg: string): string {
    return this.commentDrafts().find(([d]) => d === idOf(msg))?.[1] ?? "";
  }
  private keepCommentDraft(msg: string, text: string): void {
    const rest = this.commentDrafts().filter(([d]) => d !== idOf(msg));
    this.host.memo?.set(COMMENT_DRAFTS, [...rest, ...(text.trim() ? [[idOf(msg), text] as const] : [])].slice(-COMMENT_DRAFTS_MAX));
  }

  /**
   * The answer given on a decision's page (a window with an Archive): the chosen option with a comment, or an answer that is none
   * of the options. It goes through the one sign dialog, which shows both. The comment is kept until it is signed.
   */
  async onDecisionAnswer(row: Row, raw: unknown): Promise<SignResult> {
    const msg = row["msg"] ?? "";
    const id = idOf(msg);
    const { comment: said, ...intent } = (typeof raw === "object" && raw !== null ? raw : {}) as { kind?: unknown; comment?: unknown; fields?: Record<string, unknown> };
    const comment = typeof said === "string" ? said : "";
    if (intent.kind === "draft") {
      this.keepCommentDraft(msg, comment);
      return "cancelled";
    }
    const name = row["title"] ?? id;
    let done: SignResult;
    if (intent.kind === "differently") {
      // without a comment the dialog asks for the answer, as from the Decisions view
      done = comment.trim() ? await this.onDecisionIntent(row, { kind: "sign", about: id, fields: { answers: id, [OUTCOME]: MODIFIED } }, { title: `Sign: Answer differently on ${name}`, comment }) : await this.answerDecision(msg, "answer");
    } else {
      const opt = parseOptions(row["options"]).find((x) => x.id === intent.fields?.["choice"]);
      if (!opt) {
        this.signRefused("Not signed: that option is not one of the decision's options");
        return "failed";
      }
      done = await this.onDecisionIntent(row, intent, { title: `Sign: ${opt.label} on ${name}`, comment });
    }
    if (done === "signed") this.keepCommentDraft(msg, "");
    return done;
  }

  /**
   * A decision was signed here. Its page shows it as taken at once, from what was signed: the read that finds the claim can take
   * long, and until then the page would offer to sign again. When the sign dialog closes, the view the decision was opened from
   * is in front. Then the views that list proposals ask again.
   */
  private async decisionTaken(row: Row, s: SignedClaim): Promise<void> {
    const msg = row["msg"] ?? "";
    const from = this.openedFrom.get(msg);
    if (from !== undefined) this.host.afterSigning?.(s.dialogId, from);
    const who = await this.signer("person");
    const key = this.identity.person.keyId;
    // the next read replaces this row by the claim's own
    if (!this.decides.some((d) => d["answers"] === msg && this.counts(d))) {
      const said = { answers: msg, s: `https://kton.dev/agent/${key}`, by: who.verified ? who.name : who.hint, byTier: who.verified ? who.tier : "unverified", when: new Date().toISOString().replace(/\.\d+Z$/, "Z") };
      this.decides = [...this.decides, { ...said, ...Object.fromEntries((["choice", "outcome", "text"] as const).flatMap((k) => (s.fields[k] === undefined ? [] : [[k, s.fields[k]]]))) }];
    }
    const show = () => {
      const by = this.decides.filter((d) => d["answers"] === msg && this.counts(d));
      if (by.length && this.host.openPanels().includes(`decision:${msg}`)) this.host.showPanel(`decision:${msg}`, row["title"] ?? "Decision", takenPage(row, by, nonce()), undefined, false);
      if (!this.host.openPanels().includes("archive:decisions")) return;
      const was = this.quiet;
      this.quiet = true;
      try {
        this.openArchiveDecisions();
      } finally {
        this.quiet = was;
      }
    };
    show();
    this.render();
    void this.settled().then(() => {
      if (this.stopped) return;
      // once more from the claim as it was read: its time, and its signer as the cockpit verified it
      show();
      // with change events the claim's own event asks the views again
      if (!this.live) this.packages.claimsChanged();
    });
  }

  async onDecisionIntent(row: Row, raw: unknown, o: { readonly comment?: string; readonly title?: string; readonly note?: Omit<NoteAsk, "field">; readonly optionClick?: true } = {}): Promise<SignResult> {
    const id = idOf(row["msg"] ?? "");
    const r = raw as { fields?: Record<string, unknown> } | null;
    const option = typeof r?.fields?.["choice"] === "string" ? r.fields["choice"] : typeof r?.fields?.["outcome"] === "string" ? r.fields["outcome"] : "?";
    const label = `decision click: ${row["title"] || id.replace(/^sha256:/, "").slice(0, 8)}, option ${option}`;
    // at once, whatever the click then waits for: a click is never silent
    this.host.log(label);
    const key = `${row["msg"] ?? ""}\n${option}`;
    if (this.clicking.has(key)) {
      this.host.log(`${label}: this option is being prepared already; this click starts nothing`);
      return "failed";
    }
    this.clicking.add(key);
    this.host.statusMessage?.(Workbench.PREPARING, { sticky: true });
    const track = this.clickWaits(label);
    try {
      const ctx: SlotContext = { subject: { id, kind: "claim" }, identityName: this.identity.hintName };
      const intent = checkIntent(raw, DECISION_ENTRY, ctx);
      if (!intent.ok) {
        this.signRefused(`Not signed: the intent was refused: ${intent.refusal.reason}: ${intent.refusal.detail}`);
        return "failed";
      }
      if (intent.value.kind !== "sign") return "failed";
      await track.wait("the packages' files", this.packagesIn);
      // the control and the fields it keeps are chosen against the list the plan is made against: the start's own read of
      // the templates. The kept list (the last start's) may lack a package's decision template or list an older one, and its
      // fields would drop the choice the plan then requires.
      if (await track.wait("the cockpit's template list and doctor report", this.startupStale())) {
        this.signRefused(`Not signed: ${Workbench.REBUILT}`);
        return "failed";
      }
      const picked = this.decideControlFor(row, intent.value.fields);
      if (picked.cannot !== undefined) {
        this.signRefused(`Not signed: ${picked.cannot}`);
        return "failed";
      }
      // an option click from Home or the Decisions view signs the outcome its decision template gives an option (optionOutcome),
      // chosen here, against the start's own read of the templates, never before it (a page
      // carries its own, but one drawn before that read has none)
      const tplNow = templateFor(picked.control, this.templates);
      const optionValue = o.optionClick && intent.value.fields[OUTCOME] === undefined ? optionOutcome(tplNow, this.packages.control(picked.control.package, picked.control.name)) : undefined;
      const choice = optionValue === undefined ? picked : { ...picked, fields: { ...picked.fields, [OUTCOME]: optionValue } };
      // a note asked in the dialog goes into the decision template's one prose field the act leaves open; without one, no note field
      const noteField = o.note ? noteFieldOf(templateFor(choice.control, this.templates), Object.keys(choice.fields)) : undefined;
      const note = o.note && noteField !== undefined ? { field: noteField, ...o.note } : undefined;
      if (o.note?.required && !note) {
        this.signRefused(`Not signed: ${choice.control.template} has no free text field for the answer`);
        return "failed";
      }
      // a comment from the page is a field of the plan, so the dialog shows it; one that could not be signed refuses the act
      const comment = (o.comment ?? "").trim();
      const commentField = comment ? commentFieldOf(templateFor(choice.control, this.templates), Object.keys(choice.fields)) : undefined;
      if (comment && commentField === undefined) {
        this.signRefused(`Not signed: ${choice.control.template} has no free text field for the comment`);
        return "failed";
      }
      const fields = commentField === undefined ? choice.fields : { ...choice.fields, [commentField]: comment };
      let signed: SignedClaim | undefined;
      const done = await this.signThroughDialog({ ...intent.value, fields }, choice.control, o.title ?? `Sign decision: ${row["title"] ?? id}`, undefined, (s) => void (signed = s), track, undefined, note);
      if (signed) await this.decisionTaken(row, signed).catch((e: unknown) => this.host.log(`after the decision: ${describe(e)}`));
      return done;
    } finally {
      track.end();
      this.clicking.delete(key);
    }
  }

  static readonly NOT_ANSWERED = "The cockpit has not answered for 30 s: the sign dialog is not open yet. It opens when the cockpit answers.";
  static readonly PREPARING = "Preparing the sign dialog…";
  /**
   * A decision click's waits: each one that takes more than 2 s is logged (at 2 s and when it is over); a dialog still not
   * shown 30 s after the click says so once (nothing is cancelled).
   */
  private clickWaits(label: string): ClickWaits {
    const clock = this.cfg.clickClock ?? UNREF_CLOCK;
    let shown = false;
    let over = false;
    // the notice closes when the dialog shows or the click ends; a host without closable notices says it as an error
    let notice: { close(): void } | undefined;
    const late = clock.setTimeout(() => {
      if (shown || over) return;
      if (this.host.waitNotice) notice = this.host.waitNotice(Workbench.NOT_ANSWERED);
      else this.host.error(Workbench.NOT_ANSWERED);
    }, 30_000);
    return {
      wait: async <T>(what: string, p: Promise<T>): Promise<T> => {
        const from = clock.now();
        let slow = false;
        const t = clock.setTimeout(() => {
          slow = true;
          this.host.log(`${label}: waiting for ${what} (2 s)`);
        }, 2000);
        try {
          return await p;
        } finally {
          clock.clearTimeout(t);
          const ms = clock.now() - from;
          if (slow || ms > 2000) this.host.log(`${label}: waiting for ${what} (${Math.round(ms / 1000)} s), over`);
        }
      },
      shown: () => {
        shown = true;
        clock.clearTimeout(late);
        notice?.close();
        // the dialog replaces "Preparing the sign dialog…"
        this.host.statusMessage?.("", { onlyIf: Workbench.PREPARING });
      },
      end: () => {
        over = true;
        clock.clearTimeout(late);
        notice?.close();
        // a click that ends without a dialog leaves no "Preparing…" behind (a refusal shown in its place stays)
        this.host.statusMessage?.("", { onlyIf: Workbench.PREPARING });
      },
    };
  }

  /**
   * Plan, dialog (for the person key), sign. Never throws. A locked registry is retried and shown in the
   * status bar (S7.4); a timeout or any failure after the say was sent is "unknown whether signed", and the
   * registry decides whether a claim exists (S7.3); "Not signed" only when it never reached the cockpit.
   */
  private async signThroughDialog(intent: { kind: "sign"; about: string; fields: Readonly<Record<string, string>>; scope?: string; opened?: readonly string[]; checks?: SignPlan["checks"]; picked?: SignPlan["picked"] }, control: ControlInfo, title: string, expect?: ExpectRevision, onSigned?: (s: SignedClaim) => void, track: ClickWaits = NO_WAITS, wording?: SignWording, note?: NoteAsk): Promise<SignResult> {
    if (await this.startupStale()) {
      this.signRefused(`Not signed: ${Workbench.REBUILT}`);
      return "failed";
    }
    const cannot = this.cannotSign(control.kind);
    if (cannot) {
      this.signRefused(`Not signed: ${cannot}`);
      return "failed";
    }
    const p = plan(intent, control, this.templates, this.identity);
    if (!p.ok) {
      this.signRefused(`Not signed: ${p.refusal.reason}`);
      return "failed";
    }
    // a panel's act: the template must come from the package revision the panel showed (else the panel is stale)
    if (expect && p.value.expect.revision !== undefined && p.value.expect.revision !== expect.revision) {
      this.signRefused(`Not signed: package ${expect.package} changed since the panel was opened${AGAIN}.`);
      return "failed";
    }
    let consent: DialogConsent | undefined;
    // what is signed: the plan, with the note typed into the dialog when it has a note field
    let planned: SignPlan = p.value;
    let dialogId = "";
    const viaDialog = p.value.keyRole === "person" || p.value.needsDialog;
    if (viaDialog) {
      const who = await track.wait("the signer's key", this.signer(p.value.keyRole));
      dialogId = randomUUID();
      // the ids in the prose fields and what the window knows of each: shown under the text, never signed, never blocking. One lookup at most
      // (the threads query, kept for a minute); the check itself resolves against what the window has read
      const tplFields = this.templates.find((t) => t.name === p.value.template);
      let shownPlan = p.value;
      // only when a field it signs is prose: a plan without one has nothing to check, and the lookup (the threads query) must not
      // hold its dialog (a decision's outcome, choice and thread waited 13 s for it; a cockpit that never answered held it for good)
      const prose = Object.keys(p.value.fields).some((k) => isProseField(k, tplFields?.fields[k] ?? { type: "string" }));
      if (prose) {
        try {
          const refs = resolveFieldRefs(p.value.fields, tplFields, await track.wait("the references in the fields", this.knownRefs(intent.about, true)));
          if (refs.length) shownPlan = { ...p.value, references: refs };
        } catch (e) {
          this.host.log(`references: not checked (${describe(e)})`);
        }
      }
      // a commit field (picked, or the template's own): what the window can read of it, said under "Commit referenced" (never blocking)
      try {
        const k = Object.keys(shownPlan.fields).find((f) => shownPlan.picked?.commitFields?.includes(f) || isCommitField(shownPlan.template, f));
        const line = k !== undefined ? await track.wait("the commit named in the fields", checkCommitRef(shownPlan.fields[k] ?? "", (r, s) => this.commitFactOf(r, s), (f) => this.fileExistsIn(f))) : undefined;
        if (line) shownPlan = { ...shownPlan, commit: line };
      } catch (e) {
        this.host.log(`commit: not checked (${describe(e)})`);
      }
      track.shown();
      const yes = await this.host.signDialog(dialogId, title, signDialogDetail(shownPlan, who), `${this.identity.hintName} (${this.identity.person.keyName})`, { plan: shownPlan, signer: who, ...(wording ? { wording } : {}), ...(note ? { note } : {}) });
      if (!yes) {
        this.host.log(`not signed: the dialog was closed (${p.value.template} about ${p.value.subject})`);
        this.host.info("Not signed.");
        return "cancelled";
      }
      const noted = this.notedPlan(dialogId, p.value, yes, note);
      if (!noted) return "failed";
      consent = DialogConsent.fromDialog(noted);
      planned = noted;
    }
    const fail = (text: string): SignResult => {
      if (viaDialog) this.host.signOutcome(dialogId, false, text);
      this.signRefused(text);
      return "failed";
    };
    // one signature at a time: a second one is refused (its dialog says so), never mixed with the first
    if (viaDialog) {
      if (this.signBusy) return fail(`Not signed: ${ANOTHER_SIGNATURE}`);
      this.signBusy = true;
    }
    try {
    // what the person saw is what say signs: the expectations (template hash, revision, predicate) go with the say
    // request, and say refuses template.changed when the template it would sign with is another (SPEC §8.5)
    for (let attempt = 1; ; attempt++) {
      try {
        const out = await sign(this.t, planned, consent);
        if (!out.ok) {
          // A refusal store.busy (cockpit v0.5.2) means the registry was busy and NOTHING was signed: retry.
          if (out.refusal.code === "store.busy" && attempt < this.cfg.lockRetry.attempts) {
            this.host.setStatus("poll", `registry locked: retrying say (${attempt}/${this.cfg.lockRetry.attempts - 1})`, out.refusal.reason);
            this.host.log(`registry busy, nothing signed, retry ${attempt}: ${out.refusal.reason}`);
            await sleep(this.cfg.lockRetry.delayMs);
            continue;
          }
          if (out.refusal.code === "template.changed") return fail(`Not signed: the template changed since the dialog showed it (${out.refusal.reason})${AGAIN}.`);
          // only a refusal known to come before storing says "Not signed"; the others may have stored and committed it
          if (storeState(out.refusal).kind !== "clean") return fail(`${unknownSigned(out.refusal.reason)}.`);
          return fail(`Not signed: the cockpit refused: ${out.refusal.reason}`);
        }
        if (out.value.afterStore) {
          // the cockpit refused after it stored the claim: it is signed, never retried, never said again
          const a = out.value.afterStore;
          const text = `Signed ${out.value.id}, stored although the cockpit then refused (${a.code}: ${a.reason})${a.waiting ? "; it is waiting for what it chains onto" : ""}; do not sign it again`;
          if (viaDialog) this.host.signOutcome(dialogId, true, text);
          this.storedRefused(text, `signed, stored, refused after (${a.code}: ${a.reason}): ${out.value.id}`);
          onSigned?.({ id: out.value.id, fields: planned.fields, dialogId });
          break;
        }
        this.noteKept(out.value.id, out.value.kept);
        // the claim chained onto another key's head: said with the result (the window's own other key muted, another person's as a warning)
        const note = await this.signedNote(out.value.chain, planned.keyRole === "person" ? this.identity.person.keyId : this.identity.agent.keyId);
        if (note) this.host.log(`signed into a scope another key started: ${note.text}`);
        if (out.value.pending) {
          // Signed and stored, not yet committed: the next write commits it. Never sign it again.
          const text = `Signed ${out.value.id}, not yet committed (${out.value.pending.reason || out.value.pending.code}); the next write commits it`;
          if (viaDialog) this.host.signOutcome(dialogId, true, text, note);
          this.showSigned(text, note);
          this.host.log(`signed, pending ${out.value.pending.code}: ${out.value.id}`);
          onSigned?.({ id: out.value.id, fields: planned.fields, dialogId });
          break;
        }
        // a clean success: the dialog closes itself (DESIGN §6.10); a warning note stays to be read
        if (viaDialog) this.host.signOutcome(dialogId, true, `Signed ${out.value.id}`, note, note?.tone === "warning" ? undefined : { close: true });
        this.showSigned(wording?.signed ?? `Signed ${out.value.id}`, note);
        onSigned?.({ id: out.value.id, fields: planned.fields, dialogId });
        break;
      } catch (e) {
        // "Not signed" only when the say never reached the cockpit (kton-review N2 on #196). After it was sent, a
        // failure (a timeout, a lost connection, an unreadable answer) leaves it unknown, and it is never retried:
        // the claim may already be signed (kton-review, cockpit v0.5.2).
        if (e instanceof TransportNotSent) return fail(`Not signed: ${describe(e)}`);
        return fail(`Unknown whether signed: ${describe(e)}. Check the registry before signing again.`);
      }
    }
    } finally {
      // released when the say is over: the poll after it (which can take long) must not hold the next signature
      if (viaDialog) this.signBusy = false;
    }
    this.afterOwnWrite();
    return "signed";
  }

  /**
   * sign@1 / record@1 from a package's composition: the act's control decides the key (O1): a decision
   * control through the one sign dialog with the person key, a record control with the agent key and no
   * dialog. Same path as every other signature (signThroughDialog), so the dialog has one call site.
   */
  async signAct(c: Control, about: string, fields: Readonly<Record<string, string>>, title: string, expect?: ExpectRevision, into?: ActInto): Promise<SignResult> {
    const control: ControlInfo = { package: c.package, name: c.name, template: c.template, kind: c.kind, ...(c.meaning !== undefined ? { meaning: c.meaning } : {}), ...(c.title ? { title: c.title } : {}) };
    // the evidence this view session opened is offered for a template's lookedAt (after what the frame proposed), and
    // listed in the dialog; it is kept nowhere else and counted nowhere
    const tpl = templateFor(control, this.templates);
    const opened = tpl?.fields["lookedAt"] && into?.opened?.length ? into.opened : undefined;
    const proposed = { ...(into?.proposed ?? {}) };
    // a template with an optional string field `origin` (a request's: rerun-requested v9) says where the act is, as the job monitor's origin JSON; a
    // value the frame or the act already gave is left alone, and a template without the field gets nothing
    const originField = tpl?.fields["origin"];
    if (into?.origin && originField && (originField.type === undefined || originField.type === "string") && !originField.values && fields["origin"] === undefined && proposed["origin"] === undefined) {
      fields = { ...fields, origin: JSON.stringify(into.origin) };
    }
    if (opened) proposed["lookedAt"] = [...new Set([...(proposed["lookedAt"] ?? "").split(/\s+/).filter(Boolean), ...opened])].join(" ");
    // a record is signed with the agent key and no dialog: nobody would see a value taken from a proposal, so a record
    // takes none (its open fields are asked as if nothing was proposed)
    // a record takes no proposed value, except the key field of a per-key ask (askEach): asked in the input box with the
    // row's value as its default, so the person sees and confirms it before the per-key values are asked
    const keys = new Set((into?.asks ?? []).map((a) => a.key));
    const recordProposed = Object.fromEntries(Object.entries(proposed).filter(([k]) => keys.has(k)));
    // evidence picked from the run's artifacts (pickArtifact): before anything is asked, and a declared field is never an input box
    const pickedEv = await this.pickEvidence(control, tpl, into?.picks, into?.opened);
    if (!pickedEv) return "cancelled";
    if (pickedEv.refs.length && tpl?.fields["lookedAt"]) proposed["lookedAt"] = [...new Set([...(proposed["lookedAt"] ?? "").split(/\s+/).filter(Boolean), ...pickedEv.refs])].join(" ");
    // a declared field is only ever what was picked: neither the frame's value nor a proposal (an input box's default) nor a per-key ask reaches it
    const declared = new Set((into?.picks ?? []).filter((d) => tpl?.fields[d.field] !== undefined).map((d) => d.field));
    const notDeclared = (o: Readonly<Record<string, string>>) => Object.fromEntries(Object.entries(o).filter(([k]) => !declared.has(k)));
    const unfilled = [...declared].find((k) => tpl?.fields[k]?.required === true && pickedEv.fields[k] === undefined);
    if (unfilled !== undefined) {
      this.host.error(`${unfilled} is required and was not picked; nothing was filled.`);
      return "cancelled";
    }
    const asked = await this.askOpenFields(control, { ...notDeclared(fields), ...pickedEv.fields }, notDeclared(c.kind === "record" ? recordProposed : proposed), (into?.asks ?? []).filter((a) => !declared.has(a.field)), keys, into?.defaults);
    if (!asked) return "cancelled";
    // checkAgainst: the values about to be signed against the query's current answer; the differences are shown in the
    // dialog (signing stays possible) and, where the template has the note field, added to it
    let checks: SignPlan["checks"];
    let fieldsToSign: Record<string, string> = asked;
    // requireReviewed: the commits under the rerun with their reviews; a decision's dialog lists them, a record says them
    if (into?.reviewed?.length) {
      checks = { query: "the commits under this rerun", differs: [], values: [...into.reviewed] };
      if (c.kind === "record") this.host.info(`${title}: ${into.reviewed.join(" · ")}`);
    }
    if (into?.check) {
      let rows: Array<Record<string, string>> | undefined;
      try {
        rows = await into.check.rows();
      } catch (e) {
        checks = { query: into.check.query, differs: [`not checked: ${describe(e)}`], values: [] };
      }
      if (rows) {
        const r = checkValues(into.check, asked, rows);
        checks = { query: into.check.query, ...r, ...(checks ? { values: [...r.values, ...checks.values] } : {}) };
        const nf = into.check.noteField;
        if (r.differs.length && nf && tpl?.fields[nf]) {
          const add = `checked against ${into.check.query}: ${r.differs.join("; ")}`;
          fieldsToSign = { ...asked, [nf]: asked[nf] ? `${asked[nf]} · ${add}` : add };
        }
      }
    }
    return this.signThroughDialog({ kind: "sign", about, fields: fieldsToSign, ...(into?.scope ? { scope: into.scope } : {}), ...(opened ? { opened } : {}), ...(checks ? { checks } : {}), ...(pickedEv.refs.length || Object.keys(pickedEv.labels).length ? { picked: { labels: pickedEv.labels, refs: pickedEv.refs, notes: pickedEv.notes, ...(pickedEv.commitFields.length ? { commitFields: pickedEv.commitFields } : {}) } } : {}) }, control, title, expect, into?.signed);
  }

  private async fileExistsIn(path: string): Promise<boolean> {
    try {
      return (await this.host.fileExists?.(path)) === true;
    } catch {
      return false;
    }
  }

  /** One commit's facts as the check and the label say them (read-only git over the mirrors); undefined: this host cannot read it. */
  private async commitFactOf(repo: string, sha: string): Promise<CommitFacts> {
    return this.host.commitFact ? ((await this.host.commitFact(repo, sha)) ?? undefined) : undefined;
  }

  /**
   * pickCommit (D25 Q2): a commit field is picked, never typed: "On this row", "Waiting for review", "Opened in this view" and, when the
   * declaration says `|recent` (always in Compose), "Recent in <repo>". `|free` ends with "Type something else…". A single commit on
   * the row is preselected. value undefined with a result: the pick was left empty (no change); undefined: cancelled.
   */
  private async pickCommitField(template: string | undefined, p: ActPick, opened: readonly string[]): Promise<{ value?: string; label: string } | undefined> {
    const spec = p.commit as NonNullable<ActPick["commit"]>;
    if (!this.host.pickReference) {
      this.host.error("This window cannot pick a commit; nothing was filled.");
      return undefined;
    }
    const cands = await this.commitCandidates({ ...(spec.repo ? { repo: spec.repo } : {}), ...(spec.commit ? { commit: spec.commit } : {}) }, { waiting: spec.waiting, repos: spec.repos(), opened, recent: spec.recent });
    const { items, preselect } = commitPickItems(cands.cands, Date.now(), { noMirror: cands.noMirror, free: spec.free });
    if (!items.some((i) => i.kind === "item")) {
      this.host.info(spec.free ? "No commits to pick here." : "No commits to pick here: nothing is waiting, opened or on the row.");
      return undefined;
    }
    for (;;) {
      const hex = await this.host.pickReference(commitPickTitle(template, p.field), "Type a subject, author or hex", items, preselect);
      if (!hex) return undefined;
      if (hex === FILE_HEX) {
        const path = await this.host.pickFile?.();
        if (path === undefined) continue;
        return { value: path, label: path };
      }
      if (hex === FREE_HEX) {
        const typed = await this.host.input(`${p.field}: the commit, a file path or other text`);
        if (typed === undefined) continue;
        const v = typed.trim();
        const ref = parseCommitRef(v);
        const fact = ref ? await this.commitFactOf(ref.repo, ref.sha) : undefined;
        return { value: v, label: ref ? commitLabel({ ...ref, ...(fact ? { subject: fact.subject } : {}) }) : v };
      }
      const ref = parseCommitRef(hex);
      if (!ref) continue;
      const c = cands.cands.find((x) => x.repo === ref.repo && x.sha === ref.sha);
      return { value: hex, label: commitLabel({ ...ref, ...(c?.subject ? { subject: c.subject } : {}) }) };
    }
  }

  /** The candidates of a commit pick: the row's commit, the waiting ones, the opened ones and, when asked, the recent ones of each repository. */
  private async commitCandidates(row: { repo?: string; commit?: string }, o: { waiting?: () => Promise<ReadonlyArray<{ repo: string; commit: string; title: string; author: string; since: string; review: string }>>; repos: ReadonlyArray<{ repo: string; head: string }>; opened: readonly string[]; recent: boolean }): Promise<{ cands: CommitCand[]; noMirror: Array<{ repo: string; reason?: "ownership" }> }> {
    const cands: CommitCand[] = [];
    const noMirror: Array<{ repo: string; reason?: "ownership" }> = [];
    if (row.repo && row.commit && isFullSha(row.commit)) {
      const f = await this.commitFactOf(row.repo, row.commit);
      cands.push({ group: "row", repo: row.repo, sha: row.commit, subject: f?.subject ?? "", author: f?.author ?? "", date: f?.date ?? "" });
    }
    if (o.waiting) {
      try {
        for (const w of await o.waiting()) if (isFullSha(w.commit)) cands.push({ group: "waiting", repo: w.repo, sha: w.commit, subject: w.title, author: w.author, date: w.since, review: w.review ? (/^reviewed/.test(w.review) ? "reviewed" : "not reviewed") : "not reviewed" });
      } catch (e) {
        this.host.log(`commit pick: the waiting commits could not be read (${describe(e)})`);
      }
    }
    for (const x of o.opened.length ? openedCommits(o.opened) : []) {
      if (row.repo && x.repo !== row.repo) continue;
      const f = await this.commitFactOf(x.repo, x.sha);
      cands.push({ group: "opened", repo: x.repo, sha: x.sha, subject: f?.subject ?? "", author: f?.author ?? "", date: f?.date ?? "" });
    }
    if (o.recent && this.host.recentCommits) {
      for (const r of [...new Map(o.repos.map((x) => [x.repo, x])).values()]) {
        const got = await this.host.recentCommits(r.repo, undefined, 30);
        if ("why" in got) noMirror.push({ repo: r.repo, ...(got.reason ? { reason: got.reason } : {}) });
        else for (const c of got.commits) cands.push({ group: "recent", repo: r.repo, sha: c.sha, subject: c.subject, author: c.author, date: c.date });
      }
    }
    return { cands, noMirror };
  }

  /**
   * pickArtifact (B12): each declared field is picked from the run's artifacts in a quick pick, never typed. A ref field takes the
   * artifact claim's id (`sha256:<hex>`), a string field its sha256; a file field is not supported yet. The picked artifact's
   * bytes are checked against its claim when this window has the artifacts folder; a mismatch fills nothing and stops the act.
   * Undefined: cancelled or refused (the reason was shown).
   */
  private async pickEvidence(control: ControlInfo, tpl: TemplateInfo | undefined, picks: readonly ActPick[] | undefined, opened?: readonly string[]): Promise<{ fields: Record<string, string>; labels: Record<string, string>; refs: string[]; notes: string[]; commitFields: string[] } | undefined> {
    const out = { fields: {} as Record<string, string>, labels: {} as Record<string, string>, refs: [] as string[], notes: [] as string[], commitFields: [] as string[] };
    for (const p of picks ?? []) {
      const f = tpl?.fields[p.field];
      if (!f) {
        this.host.log(`pickArtifact: ${control.name} has no field ${p.field}: ignored`);
        continue;
      }
      if (p.commit) {
        if (f.type !== "string") {
          this.host.error(`Picking a commit fills a string field; ${p.field} is ${f.type}.`);
          return undefined;
        }
        const got = await this.pickCommitField(control.template, p, opened ?? []);
        if (!got) return undefined;
        if (got.value !== undefined) {
          out.fields[p.field] = got.value;
          out.labels[p.field] = got.label;
          out.commitFields.push(p.field);
        } else if (f.required) {
          this.host.error(`${p.field} is required and was not picked; nothing was filled.`);
          return undefined;
        }
        continue;
      }
      if (f.type === "file") {
        // a follow-up: a file field takes a repo path, which an artifact outside the checkout is not
        this.host.error("Picking a file field isn't supported yet; type its repo path.");
        return undefined;
      }
      if (f.type !== "string" && f.type !== "ref") {
        this.host.error(`Picking evidence fills a string or a ref field; ${p.field} is ${f.type}.`);
        return undefined;
      }
      if (!p.run) {
        this.host.error("This act has no run to pick evidence from.");
        return undefined;
      }
      if (!this.host.pickEvidence) {
        this.host.error("This window cannot pick evidence; nothing was filled.");
        return undefined;
      }
      let rows: Row[];
      try {
        rows = await p.rows();
      } catch (e) {
        this.host.error(`Could not read the run's artifacts: ${describe(e)}`);
        return undefined;
      }
      const view = pickItems(rows, { field: p.field, run: p.run, many: p.many, optional: f.required !== true, ...(p.test ? { test: p.test } : {}) });
      for (;;) {
        const chosen = await this.host.pickEvidence(view, { many: p.many });
        if (!chosen) return undefined;
        const items = chosen.filter((x) => x.kind === "item");
        if (items.some((x) => x.removed)) {
          this.host.error(REMOVED_NOTE);
          continue;
        }
        if (!items.length) {
          if (f.required) continue;
          break;
        }
        const values: string[] = [];
        const checked: string[] = [];
        let failed = false;
        for (const it of items) {
          const value = f.type === "ref" ? it.claim : it.value;
          if (!value || !it.name || !it.value) {
            this.host.error(`${it.name ?? "The artifact"} has no ${f.type === "ref" ? "claim id" : "sha256"} to fill; nothing was filled.`);
            failed = true;
            break;
          }
          const v = this.host.verifyArtifact ? await this.host.verifyArtifact({ run: p.run, name: it.name, sha256: it.value, ...(it.mediaType ? { mediaType: it.mediaType } : {}) }) : "no-folder";
          if (typeof v === "object") {
            this.host.error(`${it.name} doesn't match its recorded hash; nothing was filled.`);
            this.host.log(`pickArtifact ${p.field}: ${it.name}: ${v.why}`);
            return undefined;
          }
          if (v === "no-folder") checked.push(it.name);
          values.push(value);
          out.refs.push(artifactRef({ run: p.run, name: it.name, sha256: it.value }));
        }
        if (failed) return undefined;
        out.fields[p.field] = values.join(" ");
        out.labels[p.field] = items.map((it) => `${it.name} · ${it.artifactKind ?? "artifact"} · run ${runLabel(p.run as string)}`).join("; ");
        if (checked.length) out.notes.push("not checked against the file: no artifacts folder in this window");
        break;
      }
    }
    out.refs = [...new Set(out.refs)];
    out.notes = [...new Set(out.notes)];
    return out;
  }

  /**
   * Several decisions of one control behind ONE sign dialog (batch signing). The person sees all of them and consents once;
   * the consent is bound to the digest over the ordered plans. Each claim is planned and checked exactly as a single one is
   * (template and control from the cockpit's listing, field values, the key, the panel's package revision, the cockpit's
   * local say checks); if any of them fails, none is signed and the failing one is named. Values come from the items (a
   * row's proposals): nothing is asked per claim, so a required field no item has refuses the batch. Only decisions: a
   * record has no dialog to batch. The first failure while signing ends the run; what was signed before it is reported.
   */
  async signBatchAct(c: Control, items: readonly BatchItem[], title: string, expect?: ExpectRevision, into?: ActInto): Promise<BatchOutcome> {
    const none = (why: string): BatchOutcome => {
      this.signRefused(`Not signed: ${why}`);
      return { result: "failed", signed: [], why };
    };
    if (await this.startupStale()) return none(Workbench.REBUILT);
    if (c.kind !== "decision") return none(`${c.package}/${c.name} is a record control: a record needs no dialog, so there is nothing to batch`);
    const cannot = this.cannotSign("decision");
    if (cannot) return none(cannot);
    const control: ControlInfo = { package: c.package, name: c.name, template: c.template, kind: c.kind, ...(c.meaning !== undefined ? { meaning: c.meaning } : {}), ...(c.title ? { title: c.title } : {}) };
    const tpl = templateFor(control, this.templates);
    const opened = tpl?.fields["lookedAt"] && into?.opened?.length ? into.opened : undefined;
    const plans: SignPlan[] = [];
    for (const [i, item] of items.entries()) {
      const where = `claim ${i + 1} of ${items.length} (${item.about})`;
      const proposed = { ...item.proposed };
      if (opened) proposed["lookedAt"] = [...new Set([...(proposed["lookedAt"] ?? "").split(/\s+/).filter(Boolean), ...opened])].join(" ");
      const out: Record<string, string> = { ...item.fields };
      for (const [k, f] of Object.entries(tpl?.fields ?? {})) {
        if (out[k] !== undefined || (tpl && k === meaningField(control, tpl)) || (control.meaning !== undefined && f.values?.includes(control.meaning))) continue;
        const p = proposed[k];
        if (p !== undefined) out[k] = p;
        else if (f.required) return none(`${where}: ${k} is required and has no value from its row; a batch asks nothing per claim`);
      }
      const p = plan({ kind: "sign", about: item.about, fields: out, ...(into?.scope ? { scope: into.scope } : {}), ...(opened ? { opened } : {}) }, control, this.templates, this.identity);
      if (!p.ok) return none(`${where}: ${p.refusal.reason}`);
      if (expect && p.value.expect.revision !== undefined && p.value.expect.revision !== expect.revision) return none(`package ${expect.package} changed since the panel was opened${AGAIN}.`);
      plans.push(p.value);
    }
    const b = planBatch(plans);
    if (!b.ok) return none(b.refusal.reason);
    const who = await this.signer("person");
    const dialogId = randomUUID();
    const yes = await this.host.signDialog(dialogId, title, signBatchDetail(plans, who), `${this.identity.hintName} (${this.identity.person.keyName})`, { batch: plans, signer: who });
    if (!yes) {
      this.host.log(`not signed: the dialog was closed (${plans.length} claims of ${control.package}/${control.name})`);
      this.host.info("Not signed.");
      return { result: "cancelled", signed: [] };
    }
    if (this.signBusy) {
      const text = `Not signed: ${ANOTHER_SIGNATURE}`;
      this.host.signOutcome(dialogId, false, text);
      this.signRefused(text);
      return { result: "failed", signed: [], why: text };
    }
    this.signBusy = true;
    let signed: { index: number; id: string; fields: Readonly<Record<string, string>> }[] = [];
    let outcome: BatchOutcome;
    try {
    const consent = DialogConsent.fromBatchDialog(b.value);
    const attempts = this.cfg.lockRetry.attempts;
    let r;
    // the same statements again after an unknown outcome: claims this key already said are not signed again (SPEC §8.10)
    const again = this.unknownBatches.has(b.value.digest);
    try {
      r = await signBatch(this.t, b.value, consent, { attempts, delayMs: this.cfg.lockRetry.delayMs, onRetry: (i, a, why) => {
        this.host.setStatus("poll", `registry locked: retrying say ${i + 1} of ${plans.length} (${a}/${attempts - 1})`, why);
        this.host.log(`registry busy, nothing signed, retry ${a} (claim ${i + 1}): ${why}`);
      } }, again ? { unlessSaid: true } : undefined);
    } catch (e) {
      this.unknownBatches.add(b.value.digest);
      const text = `Unknown whether signed: ${describe(e)}. Check the registry before signing again.`;
      this.host.signOutcome(dialogId, false, text);
      this.signRefused(text);
      return { result: "failed", signed: [], why: text };
    }
    if (!r.ok) {
      const text = `Not signed: ${r.refusal.reason}`;
      this.host.signOutcome(dialogId, false, text);
      this.signRefused(text);
      return { result: "failed", signed: [], why: text };
    }
    // an unknown outcome is remembered by the batch's digest: signing the same statements again asks the cockpit to skip what it already signed
    if (r.value.stopped?.unknown) this.unknownBatches.add(b.value.digest);
    else this.unknownBatches.delete(b.value.digest);
    signed = r.value.signed.map((s) => ({ index: s.index, id: s.id, fields: plans[s.index]?.fields ?? {} }));
    for (const s of signed) into?.signedEach?.(s.index, { id: s.id, fields: s.fields });
    const ids = signed.map((s) => s.id.slice(0, 15)).join(", ");
    if (r.value.stopped) {
      const st = r.value.stopped;
      const after = plans.length - st.index - 1;
      const kept = (n: number, what: string) => (n ? `, ${n} ${what}` : "");
      const text = st.afterStore
        ? `Signed ${signed.length} of ${plans.length} (${ids}${kept(r.value.signed.filter((x) => x.waiting).length, "waiting")}${kept(r.value.signed.filter((x) => x.hanging).length, "hanging on a refused claim")}), stored: do not say them again. Claim ${st.index + 1} of ${plans.length} (${plans[st.index]?.subject ?? "?"}): ${st.reason}`
        : st.whole
        ? st.unknown ? `Unknown whether signed: the ${plans.length} claims were said in one write (${st.reason}). Check the registry before signing again.` : `Not signed: none of the ${plans.length} claims: ${st.reason}`
        : `${signed.length ? `Signed ${signed.length} of ${plans.length} (${ids}). ` : st.unknown ? "" : "Not signed: "}Claim ${st.index + 1} of ${plans.length} (${plans[st.index]?.subject ?? "?"}) ${st.unknown ? `may or may not be signed (${st.reason}); check the registry before signing again` : `was refused: ${st.reason}`}; the ${after} after it ${after === 1 ? "was" : "were"} not tried.`;
      this.host.signOutcome(dialogId, false, text);
      this.signRefused(text);
      outcome = { result: "failed", signed, why: text };
    } else {
      const pending = r.value.signed.filter((s) => s.pending).length;
      const waiting = r.value.signed.filter((s) => s.waiting).length;
      const skipped = r.value.signed.filter((s) => s.skipped).length;
      const repeats = !again ? "" : r.value.skipRepeats === false ? "; this cockpit cannot skip claims it already signed: check the registry for duplicates" : skipped ? `; ${skipped} of them ${skipped === 1 ? "was" : "were"} already signed and ${skipped === 1 ? "was" : "were"} not signed again` : "";
      const text = `Signed ${signed.length} claims${repeats}${pending ? `, ${pending} not yet committed (the next write commits them)` : ""}${waiting ? `, ${waiting} waiting for what they chain onto` : ""}: ${ids}${r.value.afterStore ? `; stored although the cockpit then refused (${r.value.afterStore.code}: ${r.value.afterStore.reason}), do not say them again` : ""}`;
      // all signed and nothing more to say (no store refused after, none pending, waiting or repeated): the dialog closes itself
      const clean = !r.value.afterStore && !pending && !waiting && !repeats;
      this.host.signOutcome(dialogId, true, text, undefined, clean ? { close: true } : undefined);
      if (r.value.afterStore) this.storedRefused(text, `signed ${signed.length}, stored, refused after (${r.value.afterStore.code}: ${r.value.afterStore.reason})`);
      else this.host.info(text);
      outcome = { result: "signed", signed };
    }
    } finally {
      this.signBusy = false;
    }
    if (signed.length) this.afterOwnWrite();
    return outcome;
  }

  /** The default of an enum field the shell asks (option defaults): it must be one of the field's values; else it is ignored, with a warning in the output channel. */
  private defaultOf(control: string, field: string, values: readonly string[], defaults: Readonly<Record<string, string>>): string | undefined {
    const d = defaults[field];
    if (d === undefined) return undefined;
    if (values.includes(d)) return d;
    this.host.log(`warning: the default ${JSON.stringify(d)} for ${control}.${field} is not one of its values (${values.join("|")}); ignored`);
    return undefined;
  }

  /**
   * The fields a template requires that the act leaves open are asked of the person here, by the shell (a pick for
   * a field with values, else an input), never taken from a frame: a decision's open outcome is picked
   * (approved or rejected, C3.4), a note its text. Before the dialog, which then shows them. Undefined: cancelled.
   */
  private async askOpenFields(control: ControlInfo, fields: Readonly<Record<string, string>>, proposed: Readonly<Record<string, string>> = {}, asks: readonly AskEach[] = [], askKeys: ReadonlySet<string> = new Set(), defaults: Readonly<Record<string, string>> = {}): Promise<Record<string, string> | undefined> {
    const tpl = templateFor(control, this.templates);
    const out: Record<string, string> = { ...fields };
    const each = new Map(asks.filter((a) => tpl?.fields[a.field] !== undefined && out[a.field] === undefined).map((a) => [a.field, a]));
    for (const [k, f] of Object.entries(tpl?.fields ?? {})) {
      const a = each.get(k);
      if (a) {
        // per key of the act's key field: a value picked (or none), or a text typed (empty: none); a JSON object
        const keys = (out[a.key] ?? "").split(/\s*;;\s*/).map((x) => x.trim()).filter(Boolean);
        const obj: Record<string, string> = {};
        for (const key of keys) {
          if (a.values) {
            const none = "(none)";
            const v = await this.host.pick(`${control.name}: ${k} for ${key}`, [...a.values, none]);
            if (v === undefined) return undefined;
            if (v !== none) obj[key] = v;
          } else {
            const v = await this.host.input(`${control.name}: ${k} for ${key} (empty: none)`);
            if (v === undefined) return undefined;
            if (v.trim() !== "") obj[key] = v.trim();
          }
        }
        if (Object.keys(obj).length) out[k] = JSON.stringify(obj);
        else if (f.required) return undefined;
        continue;
      }
      // a field the control's meaning fixes is never asked, nor taken from a proposal: the meaning shown is the meaning
      // signed (F2/O1 on #187); the plan refuses any other value for it
      if (out[k] !== undefined || (tpl && k === meaningField(control, tpl)) || (control.meaning !== undefined && f.values?.includes(control.meaning))) continue;
      const p = proposed[k];
      // a proposed value of a field with fixed values is taken as one of them (the dialog shows it); a proposed
      // free value is only the input box's default; an optional field nobody proposed is left out
      if (f.values && p !== undefined && f.values.includes(p) && !askKeys.has(k)) {
        out[k] = p;
        continue;
      }
      if (!f.required && p === undefined) continue;
      // a key field of a per-key ask is never taken unseen, not even a value of a fixed set: the person confirms it
      const v = f.values && !askKeys.has(k) ? await this.host.pick(`${control.name}: ${k}`, f.values, this.defaultOf(control.name, k, f.values, defaults)) : await this.host.input(`${control.name}: ${k}`, p);
      if (v === undefined || (v === "" && f.required)) return undefined;
      if (v !== "") out[k] = v;
    }
    return out;
  }

  /** open@1: a claim this window knows opens its thread or decision; anything else is named, not fetched. */
  private openTarget(target: Readonly<Record<string, unknown>>): string | Promise<string> {
    const ref = String(target["hash"] ?? target["uri"] ?? target["id"] ?? "");
    // an approval's marker: its Claim page (read-only), where Signed files offers the compare
    if (target["claimPage"]) {
      const hex = hexOfId(ref);
      return hex ? this.openClaimById(hex, hex.slice(0, 8)) : `Not a claim id: ${ref}`;
    }
    const iri = /^sha256:[0-9a-f]{64}$/.test(ref) ? `https://kton.dev/o/${ref.slice(7)}` : ref;
    if (this.openDecisions().some((d) => d["msg"] === iri)) {
      this.openDecision(iri, this.host.activePanel?.());
      return `Opened the decision ${ref}`;
    }
    if (this.messages.some((m) => m["msg"] === iri)) {
      this.openThread(iri);
      return `Opened the thread ${ref}`;
    }
    this.host.info(`Open: ${ref} (not a claim in this window; nothing was fetched)`);
    return `Named ${ref}; this window does not open it`;
  }

  /** whether the start's review view was looked for already (once per workbench) */
  private startOpened = false;

  /** The waiting decisions (in the current surface) a review-view entry applies to. */
  private decisionsFor(key: string): Row[] {
    const inSurface = this.areaFilter();
    return this.openDecisions().filter((d) => inSurface(d["area"]) && this.packages.reviewEntriesFor(claimSubject(d["msg"] ?? "", d["type"])).includes(key));
  }

  /**
   * A review-view entry clicked under Home → Packages: it needs its proposal. One waiting proposal it applies to: that
   * one opens; several: a pick; none: where it opens from.
   */
  async openEntry(key: string): Promise<void> {
    const ds = this.decisionsFor(key);
    let d: Row | undefined = ds[0];
    if (ds.length === 0) {
      this.host.info("This review view opens from its proposal under Decisions waiting; no waiting decision is one it applies to.");
      return;
    }
    if (ds.length > 1) {
      const labels = ds.map((x, i) => `${i + 1}. ${x["title"] ?? x["msg"]}`);
      const pick = await this.host.pick("Open the review view for which proposal?", labels);
      if (!pick) return;
      d = ds[labels.indexOf(pick)];
    }
    if (d) await this.packages.openSlot(key, claimSubject(d["msg"] ?? "", d["type"]));
  }

  /** kton.home.openOnStart: exactly one waiting decision with a review view: its (first) review view opens. */
  private async openOnStart(): Promise<void> {
    const inSurface = this.areaFilter();
    const withView = this.openDecisions()
      .filter((d) => inSurface(d["area"]))
      .map((d) => ({ d, keys: this.packages.reviewEntriesFor(claimSubject(d["msg"] ?? "", d["type"])) }))
      .filter((x) => x.keys.length > 0);
    const one = withView.length === 1 ? withView[0] : undefined;
    if (!one) return;
    this.host.log(`open on start: ${one.keys[0]} for ${one.d["msg"]} (kton.home.openOnStart)`);
    await this.packages.openSlot(one.keys[0] as string, claimSubject(one.d["msg"] ?? "", one.d["type"]));
  }

  /** A slot entry for a subject, from the Home tree or a command (C2.1). */
  async openSlot(key: string, subject: Subject): Promise<void> {
    await this.packages.openSlot(key, subject);
  }

  /** The architecture view: what this cockpit holds (read only). Opening it again reads everything again. */
  async openArchitecture(tab?: string): Promise<void> {
    await this.packages.openArchitecture(tab);
  }

  /** Command palette: kton: ask. */
  /**
   * "kton workbench: print jobs tree": the tree below a root path (the job monitor's tree builder, JOB-MONITOR-PLAN.md) in the output channel, for
   * checking by hand. No jobs yet: only the nodes and the acts each can start.
   */
  async printJobsTree(root?: string, depth = 2): Promise<void> {
    const loaded = this.packages.loaded;
    if (!loaded || !Object.keys(loaded.packages).length) {
      this.host.info("No package is loaded: no jobs tree.");
      return;
    }
    const given = root ?? (await this.host.input("Root of the jobs tree: <package>[/<composition>[/<part>…]]", Object.keys(loaded.packages).sort()[0] ?? ""));
    if (!given?.trim()) return;
    const tree = jobsTree(loaded, given.trim(), depth);
    if ("why" in tree) {
      this.host.error(`No jobs tree: ${tree.why}.`);
      return;
    }
    // the runs this window knows, placed in the tree by their origin keys
    const placed = placeRuns(tree, this.runs.rows() as RunRow[]);
    const now = Date.now();
    const jobs = [...placed.byNode.values()].flat().sort((a, b) => (Date.parse(b.at ?? "") || 0) - (Date.parse(a.at ?? "") || 0));
    const lines = jobs.map((j) => `  ${stateWord(j, now).text} · ${j.node}${j.act ? ` · ${j.act}` : ""}${j.run ? ` · run ${j.run.id.slice(-8)}` : ""}`);
    const rest = placed.elsewhere.length ? `\n${placed.elsewhere.length} run${placed.elsewhere.length === 1 ? "" : "s"} started elsewhere (cli, schedule, other)` : "";
    this.host.log(`jobs tree of ${given.trim()} (depth ${depth}):\n${formatJobsTree(tree, placed)}${lines.length ? `\njobs:\n${lines.join("\n")}` : ""}${rest}`);
    this.host.openLog?.();
  }

  /**
   * The jobs status item's click (and "kton workbench: show jobs"): the jobs view, a tree of where jobs start with the runs this window knows placed in it,
   * rooted at the package of the newest run this shell started (else every package). The failures the item announced are seen then.
   */
  async showJobs(): Promise<void> {
    // the jobs were opened: a failure the status item announced is seen
    this.runs.opened();
    this.showJobsStatus();
    const loaded = this.packages.loaded;
    // rooted at the package of the newest run this shell started, else at every package
    const newest = this.runs.rows().map((r) => (typeof r.origin === "object" && r.origin !== null ? (r.origin as Record<string, unknown>) : undefined)).find((o) => o && o["kind"] === "act" && typeof o["package"] === "string");
    const pkg = newest ? (newest["package"] as string) : "";
    const root = pkg && loaded?.packages[pkg] ? pkg : ALL_PACKAGES;
    if (!loaded || !Object.keys(loaded.packages).length) {
      this.host.info("No package is loaded: no jobs to show.");
      return;
    }
    await this.packages.openJobs(root);
  }

  async askCommand(): Promise<void> {
    const name = await this.host.pick("Ask which question?", [...this.queries.keys()]);
    if (!name) return;
    try {
      const rows = await this.rows(name);
      this.host.showPanel(`ask:${name}`, `ask ${name}`, resultsPage(`ask ${name}`, rows, nonce()));
    } catch (e) {
      this.host.error(describe(e));
    }
  }

  /** The templates as the cockpit lists them now (never a file in the checkout). */
  private async listedTemplates(): Promise<TemplateInfo[] | undefined> {
    try {
      const out = await this.t.templates();
      if (!out.ok) {
        this.host.error(`The cockpit refused its template listing: ${out.refusal.reason}`);
        return undefined;
      }
      this.templates = out.value;
      return out.value;
    } catch (e) {
      this.host.error(describe(e));
      return undefined;
    }
  }

  /** A template is a decision when an admitted package's control of kind decision signs it (ADR-035); all others are records. */
  private kindOfTemplate(name: string): "decision" | "record" {
    const t = this.templates.find((x) => x.name === name);
    return t && this.packages.decisionTemplates().some((d) => templateFor(d, [t]) === t) ? "decision" : "record";
  }

  /** Command palette: kton: say. Decision templates go through the dialog with the person key; others are records. */
  async sayCommand(): Promise<SignResult> {
    const templates = await this.listedTemplates();
    if (!templates) return "failed";
    const name = await this.host.pick("Say which template?", templates.map((t) => t.name));
    if (!name) return "cancelled";
    const tpl = templates.find((t) => t.name === name);
    if (!tpl) return "failed";
    const cannot = this.cannotSign(this.kindOfTemplate(name));
    if (cannot) {
      this.signRefused(`Not signed: ${cannot}`);
      return "failed";
    }
    const about = await this.host.input("About (a sha256 id)");
    if (!about || !SHA.test(about)) {
      this.signRefused("Not signed: the subject must be a sha256 id.");
      return "failed";
    }
    // a decides about a proposal this window shows is counted only in the template the proposal's vocabulary (or its
    // package's review view) names: any other is refused here, before a field is asked, with the one that counts
    const proposal = this.kindOfTemplate(name) === "decision" ? this.proposals.find((p) => idOf(p["msg"] ?? "") === about) : undefined;
    if (proposal) {
      const choice = this.decideControlFor(proposal, {});
      const counted = choice.control ? (templateFor(choice.control, templates)?.name ?? choice.control.template) : undefined;
      if (choice.cannot !== undefined || counted !== name) {
        this.signRefused(`Not signed: ${choice.cannot ?? `a decision on this proposal is counted only as ${counted} (${choice.why}), not as ${name}. Open the proposal and choose an option there.`}`);
        return "failed";
      }
    }
    const fields: Record<string, string> = {};
    for (const [k, f] of Object.entries(tpl.fields)) {
      const v = await this.host.input(`${k}${f.required ? " (required)" : ""}${f.values ? ` — one of ${f.values.join("|")}` : ""}`);
      if (v === undefined) return "cancelled";
      if (v !== "") fields[k] = v;
    }
    // a package's template is signed as that package's (templateFor matches a template to its own package's controls)
    const control: ControlInfo = { package: tpl.package ?? "command palette", name: "say", template: name, kind: this.kindOfTemplate(name) };
    return this.signThroughDialog({ kind: "sign", about, fields }, control, `Sign ${name}`);
  }

  /**
   * Compose a claim (S2.5, S2.6): a form with the listed template's fields. A required field left empty
   * blocks Send and is named; Cancel in the dialog keeps the draft. Until a package declares control
   * kinds (C2), a composed message is a person-key decision through the dialog.
   */
  async composeCommand(name?: string): Promise<void> {
    const templates = await this.listedTemplates();
    if (!templates) return;
    const choices = templates.filter((t) => this.kindOfTemplate(t.name) !== "decision").map((t) => t.name);
    const choice = name ?? (await this.host.pick("Compose which template?", choices));
    const tpl = templates.find((t) => t.name === choice);
    if (!tpl) return;
    // about: a claim about a claim (target "claim") is about that claim; for any other the scopes of this folder's config
    // (claims.scopes) are offered in the field's list, by name. Nothing is prefilled: a template's target "either" also covers
    // claims about an IRI that is no scope, and a prefilled scope would be signed unnoticed.
    const scopes = tpl.target === "claim" ? [] : await this.configScopes();
    this.aboutChoices.set(tpl.name, scopes);
    this.showCompose(tpl, {});
  }

  /** the compose form's about choices per template: the scopes of this folder's config */
  private readonly aboutChoices = new Map<string, readonly ScopeChoice[]>();

  /** The scopes this folder's cockpit config names (claims.scopes, name to id), by name; none when it cannot be read. */
  private async configScopes(): Promise<ScopeChoice[]> {
    try {
      const r = await this.t.configGet();
      if (!r.ok) return [];
      return scopeChoices(r.value.config);
    } catch {
      return [];
    }
  }

  // ---- references in prose (D25) ----

  /** the evidence this window opened (run artifacts), newest last: "Opened in this view" in the Insert pick, and known to the check */
  private readonly windowOpened: OpenedRefs;
  /** claims whose page this window opened */
  private readonly seenClaims = new Map<string, RefCandidate>();
  /** more sources of candidates, by group (a thread query, a run's artifacts): see registerRefSource */
  private readonly refSources: Array<{ group: RefCandidate["group"]; items: (ctx: { about?: string; ask: boolean }) => Promise<readonly RefCandidate[]> | readonly RefCandidate[] }> = [];
  /** a thread's claims as the threads package's query answered, kept for a short time (the live check never asks) */
  private readonly threadRefs = new Map<string, { at: number; items: readonly RefCandidate[] }>();

  /** Plug in a source of candidates for the Insert pick and the check (D25): `ask` says whether it may ask the cockpit (not while typing). */
  registerRefSource(s: { group: RefCandidate["group"]; items: (ctx: { about?: string; ask: boolean }) => Promise<readonly RefCandidate[]> | readonly RefCandidate[] }): void {
    this.refSources.push(s);
  }

  private noteOpened(t: import("./artifacts.js").ArtifactTarget): void {
    const hex = t.sha256.replace(/^sha256:/, "");
    const name = t.name.split("/").pop() ?? t.name;
    const kind = /trace.*\.zip$/i.test(name) ? "trace" : /\.(png|jpe?g|gif|webp)$/i.test(name) ? "screenshot" : "file";
    this.windowOpened.add({ hex, title: name, kind: `${kind} · run ${t.run.slice(0, 8)}`, at: new Date().toISOString(), group: "opened" });
  }

  /** "Claims here": the claims of the thread the text is about when an admitted package brings a `thread` query (threads@1), else the claims this window shows. */
  private async claimsHere(about: string | undefined, ask: boolean): Promise<RefCandidate[]> {
    const hex = about && SHA.test(about) ? about.replace(/^sha256:/, "") : undefined;
    const pkgs = this.packages.queryProviders("thread") ?? [];
    if (hex && pkgs.length) {
      const kept = this.threadRefs.get(hex);
      if (kept && Date.now() - kept.at < 60_000) return [...kept.items];
      if (ask) {
        try {
          const rows = (await Promise.all(pkgs.map((pkg) => this.packages.askQuery(pkg, "thread", { THREAD: { type: "iri", value: iriOfHex(hex) } }, 20)))).flat();
          const replaced = new Set(rows.flatMap((r) => (r["replaces"] ?? "").split(/[\s,]+/)).map((x) => hexOfId(x)).filter(Boolean));
          const items = rows
            .map((r): RefCandidate | undefined => {
              const id = hexOfId(r["c"]);
              if (!id || replaced.has(id)) return undefined; // a claim another listed claim replaces is left out
              const text = (r["text"] ?? "").replace(/\s+/g, " ").trim();
              // threads@7 answers ?template (nk:template: posts, reviews, …) as its last column, empty when the index does not know it: the kind is that
              // when it is there; else the guess from the predicate, as before (threads@6 has no such column)
              const kind = (r["template"] ?? "").trim() || kindOf(r["kind"] ?? "") || "claim";
              return { hex: id, title: r["title"] || (text.length > 60 ? `${text.slice(0, 59)}…` : text) || kind, kind, ...(r["when"] ? { at: r["when"] } : {}), group: "claims" };
            })
            .filter((x): x is RefCandidate => x !== undefined);
          this.threadRefs.set(hex, { at: Date.now(), items });
          if (items.length) return items;
        } catch (e) {
          this.host.log(`references: the thread query could not be read (${describe(e)}); the claims this window shows are used`);
        }
      }
    }
    // a row of the proposals query is a proposal; a message says its kind by its type (the predicate), else its kind column
    const proposals = new Set(this.proposals);
    const feed = [...this.proposals, ...this.messages].flatMap((r): RefCandidate[] => {
      const id = hexOfId(r["msg"]);
      return id ? [{ hex: id, title: r["title"] || r["text"]?.slice(0, 60) || "claim", kind: proposals.has(r) ? "proposal" : kindOf(r["type"] ?? r["kind"] ?? "") || "message", ...(r["when"] ? { at: r["when"] } : {}), group: "claims" as const }] : [];
    });
    return [...feed, ...this.seenClaims.values()];
  }

  /** Every candidate the window knows for a text about `about`, by group. */
  private async refCandidates(about: string | undefined, ask: boolean): Promise<RefCandidate[]> {
    const out: RefCandidate[] = [...this.windowOpened.items(), ...(await this.claimsHere(about, ask))];
    for (const src of this.refSources) out.push(...(await src.items({ ...(about ? { about } : {}), ask })));
    return out;
  }

  /** What the window knows, for the check: id -> title and kind. No ask unless `ask` (the dialog's one lookup). */
  private async knownRefs(about: string | undefined, ask: boolean): Promise<Known> {
    const known = new Map<string, { title: string; kind: string; at?: string }>();
    for (const c of await this.refCandidates(about, ask)) if (!known.has(c.hex)) known.set(c.hex, { title: c.title, kind: c.kind, ...(c.at ? { at: c.at } : {}) });
    return known;
  }

  /** The compose page's own messages: the live check of a prose field, and Insert reference…; anything else is the form's Send. */
  private async onComposeMessage(tpl: TemplateInfo, raw: unknown): Promise<void> {
    const m = (raw ?? {}) as { kind?: unknown; field?: unknown; text?: unknown; about?: unknown; from?: unknown; to?: unknown };
    const key = `compose:${tpl.name}`;
    const field = typeof m.field === "string" ? m.field : "";
    // Pick… on a ref field: the same pick as Insert reference…, titled for the field; the chosen id replaces the value, its name is shown before the field
    if (m.kind === "pick" && isRefField(field, tpl.fields[field])) {
      if (!this.host.pickReference) return;
      const about = typeof m.about === "string" && SHA.test(m.about.trim()) ? m.about.trim() : undefined;
      const cands = await this.refCandidates(about, true);
      const items = refPickItems(cands, Date.now());
      if (!items.length) {
        this.host.info("Nothing to pick: no opened evidence or claims here yet.");
        return;
      }
      const hex = await this.host.pickReference(`Pick the claim or file for ${field}`, "Type a title or hex", items);
      if (!hex) return;
      this.host.postToPanel?.(key, { type: "fill", field, value: `sha256:${hex}`, label: cands.find((c) => c.hex === hex)?.title ?? "" });
      return;
    }
    // a commit field (reviews.ref, opens.ref): Pick… fills <repo>@<40 hex>, and the live check says what the window can read of what is there
    if ((m.kind === "pick" || m.kind === "refs") && isCommitField(tpl.name, field)) {
      if (m.kind === "refs") {
        const line = await checkCommitRef(typeof m.text === "string" ? m.text : "", (r, s) => this.commitFactOf(r, s), (f) => this.fileExistsIn(f));
        this.host.postToPanel?.(key, { type: "refs", field, html: commitSectionHtml(line) });
        return;
      }
      const pick: ActPick = { field, many: false, rows: async () => [], commit: { recent: true, free: false, waiting: () => this.packages.waitingCommits(), repos: () => this.packages.commitRepos() } };
      const got = await this.pickCommitField(tpl.name, pick, []);
      if (got?.value !== undefined) this.host.postToPanel?.(key, { type: "fill", field, value: got.value, label: got.label });
      return;
    }
    if (m.kind === "refs" && isRefField(field, tpl.fields[field])) {
      const known = await this.knownRefs(typeof m.about === "string" && SHA.test(m.about.trim()) ? m.about.trim() : undefined, false);
      this.host.postToPanel?.(key, { type: "refs", field, html: refLinesHtml(resolveRefs(typeof m.text === "string" ? m.text : "", known)) });
      return;
    }
    if ((m.kind === "refs" || m.kind === "insert") && isProseField(field, tpl.fields[field])) {
      const about = typeof m.about === "string" && SHA.test(m.about.trim()) ? m.about.trim() : undefined;
      if (m.kind === "refs") {
        const known = await this.knownRefs(about, false);
        this.host.postToPanel?.(key, { type: "refs", field, html: refLinesHtml(resolveRefs(typeof m.text === "string" ? m.text : "", known)) });
        return;
      }
      if (!this.host.pickReference) return;
      const items = refPickItems(await this.refCandidates(about, true), Date.now());
      if (!items.length) {
        this.host.info("Nothing to insert: no opened evidence or claims here yet.");
        return;
      }
      const hex = await this.host.pickReference("Insert a reference", "Type a title or hex", items);
      if (!hex) return;
      this.host.postToPanel?.(key, { type: "insert", field, insert: insertionOf(hex), from: Number(m.from) || 0, to: Number(m.to) || 0 });
      return;
    }
    await this.onCompose(tpl, raw);
  }

  private showCompose(tpl: TemplateInfo, view: { error?: string; missing?: string[] }): void {
    const cannot = this.cannotSign("decision");
    this.host.showPanel(
      `compose:${tpl.name}`,
      `Compose ${tpl.name}`,
      composePage(tpl, nonce(), { values: this.drafts.get(tpl.name) ?? {}, aboutChoices: this.aboutChoices.get(tpl.name) ?? [], ...view, ...(cannot ? { cannotSign: cannot } : {}) }),
      (m) => void this.onComposeMessage(tpl, m),
      !this.quiet,
    );
  }

  /** The compose form's Send: untrusted values, checked against the listed template before any dialog. */
  async onCompose(tpl: TemplateInfo, raw: unknown): Promise<SignResult> {
    const m = raw as { kind?: unknown; values?: unknown };
    if (m?.kind !== "compose" || typeof m.values !== "object" || m.values === null) return "failed";
    const values: Record<string, string> = {};
    for (const [k, v] of Object.entries(m.values as Record<string, unknown>)) {
      if (k === "about" || tpl.fields[k]) values[k] = String(v ?? "");
    }
    this.drafts.set(tpl.name, values);
    const missing = ["about", ...Object.entries(tpl.fields).filter(([, f]) => f.required).map(([k]) => k)].filter((k) => !(values[k] ?? "").trim());
    if (missing.length) {
      this.showCompose(tpl, { missing, error: `Not sent: ${missing.join(", ")} ${missing.length > 1 ? "are" : "is"} required.` });
      return "failed";
    }
    const about = values["about"] ?? "";
    if (!SHA.test(about)) {
      this.showCompose(tpl, { missing: ["about"], error: "Not sent: about must be a sha256 id." });
      return "failed";
    }
    const fields = Object.fromEntries(Object.entries(values).filter(([k, v]) => k !== "about" && v !== ""));
    // a package's template (threads@1's opens) is signed as that package's, as the noted control does
    const control: ControlInfo = { package: tpl.package ?? "workbench", name: "compose", template: tpl.name, kind: "decision" };
    const r = await this.signThroughDialog({ kind: "sign", about, fields }, control, `Send ${tpl.name}`);
    if (r === "signed") {
      this.drafts.delete(tpl.name);
      this.host.closePanel(`compose:${tpl.name}`);
    } else this.showCompose(tpl, { error: r === "cancelled" ? "Not sent: the dialog was cancelled. The draft is kept." : "Not sent. The draft is kept." });
    return r;
  }
}

/** A message a person can act on: what broke, without a stack. */
export function describe(e: unknown): string {
  if (e instanceof TransportError) {
    if (e.exitCode === null && /cannot run/.test(e.message)) return `${e.message}. Check the setting kton.cockpit.path.`;
    return e.message;
  }
  return e instanceof Error ? e.message : String(e);
}

function firstLine(s: string): string {
  return s.trim().split("\n")[0] ?? "";
}


function time(d: Date | undefined): string {
  return d ? d.toISOString().slice(11, 19) : "?";
}

function sleep(ms: number): Promise<void> {
  return new Promise((r) => setTimeout(r, ms));
}

function nonce(): string {
  return randomBytes(16).toString("base64url");
}

/**
 * Until every package's queries leave them out themselves (transitional revisions of an older vocabulary may not), the
 * inbox leaves out, by type: a proposal its own proposer withdrew (a withdrawals row about it with byProposer true), and
 * a withdrawal brought as a message (a row whose type, else kind, is a withdraws predicate). Another key's withdrawal
 * withdraws nothing.
 */
export function withdrawnLeftOut(proposals: Row[], messages: Row[], withdrawals: readonly Row[]): { proposals: Row[]; messages: Row[] } {
  const withdrawn = new Set(withdrawals.filter((w) => w["byProposer"] === "true" && w["answers"]).map((w) => idOf(w["answers"] as string)));
  const isWithdrawal = (r: Row) => kindOf(r["type"] ?? r["kind"] ?? "") === "withdraws";
  return {
    proposals: proposals.filter((p) => !withdrawn.has(idOf(p["msg"] ?? "")) && !isWithdrawal(p)),
    messages: messages.filter((m) => !isWithdrawal(m)),
  };
}

/** A claim of the feed as a slot subject: its IRI and its claim id (the registration claim, subject.claim). */
export function claimSubject(iri: string, type?: string): Subject {
  const id = idOf(iri);
  return { kind: "claim", iri, id, claim: id, ...(type ? { type } : {}) };
}

/**
 * The values about to be signed against a query's answer (option checkAgainst): the row whose keyColumn is the act's
 * keyField, its valueColumn against the act's field (a difference, or no row for that key); and every row's key and value
 * ("both ways": what the person signs beside what the claims give). A row may add a ?remark (e.g. which rows it counts).
 */
export function checkValues(c: { keyColumn: string; valueColumn: string; field: string; keyField: string }, fields: Readonly<Record<string, string>>, rows: ReadonlyArray<Record<string, string>>): { differs: string[]; values: string[] } {
  const key = fields[c.keyField];
  const mine = fields[c.field];
  const differs: string[] = [];
  if (key !== undefined && mine !== undefined) {
    const row = rows.find((r) => r[c.keyColumn] === key);
    if (!row) differs.push(`${c.keyField} ${key}: you sign ${c.field} ${mine}; the claims give none`);
    else if (String(row[c.valueColumn] ?? "") !== mine) differs.push(`${c.keyField} ${key}: you sign ${c.field} ${mine}; the claims give ${row[c.valueColumn] ?? ""}${row["remark"] ? ` (${row["remark"]})` : ""}`);
  }
  const values = rows.map((r) => `${r[c.keyColumn] ?? ""}: ${r[c.valueColumn] ?? ""}${r[c.keyColumn] === key && mine !== undefined ? ` (you sign ${mine})` : ""}`);
  return { differs, values };
}

/**
 * The hex an id names, lowercased: a full id (sha256:…, its kton IRI, 64 hex) or a prefix of at least 8 hex digits
 * (optionally after "sha256:"). Undefined: not an id.
 */
export function idPrefix(raw: string): string | undefined {
  const t = raw.trim().toLowerCase();
  const m = /^(?:https:\/\/kton\.dev\/o\/|sha256:)?([0-9a-f]{8,64})$/.exec(t);
  return m ? m[1] : undefined;
}

/** The status bar's decisions item: "1 unread decision", "2 unread decisions"; none: "" (the item goes away). */
export function decisionsText(n: number): string {
  return n ? `${n} unread decision${n === 1 ? "" : "s"}` : "";
}
/** The decisions item in a window whose admitted packages bring no decisions queries (ADR-035): muted, no count, no link. */
export const DECISIONS_UNAVAILABLE = "Decisions: not available here";
export const DECISIONS_UNAVAILABLE_TOOLTIP = "Decisions can't be shown in this window: no admitted package brings the decisions queries. Once one is admitted, they appear in Home.";

/**
 * A message relayed by a configured relay (relayKeys: key ids): its text starts with "[from <sender> · <original time>]".
 * Only when the row's signer (?s) is one of the relay keys, the sender is shown as the sender, relayed by the signer
 * (whose tier stays shown), the time is the original's, and the prefix is not part of the text. Any other row is
 * returned as it is: a prefix written by any other key is only text, and its real signer stays the sender. The claim
 * is still the relay's: the signer is never replaced, only named beside the sender.
 */
export function relayed(row: Row, relayKeys: readonly string[]): Row {
  const kid = signerKeyId(row["s"]);
  if (!kid || !relayKeys.includes(kid)) return row;
  const m = /^\[from ([^\]·]+?) · ([^\]]+)\]\s*/.exec(row["text"] ?? "");
  if (!m) return row;
  const via = signerLabel(row["from"], row["fromTier"]);
  return { ...row, text: (row["text"] ?? "").slice(m[0].length), from: (m[1] ?? "").trim(), fromTier: `via ${via}`, when: (m[2] ?? "").trim(), relayedWhen: row["when"] ?? "" };
}

/** What a decision signs with: the control and fields, why that template, or why nothing can be signed here. */
export type DecideChoice =
  | { readonly control: ControlInfo; readonly fields: Readonly<Record<string, string>>; readonly why: string; readonly cannot?: undefined }
  | { readonly control?: undefined; readonly fields: Readonly<Record<string, string>>; readonly why?: undefined; readonly cannot: string };

/**
 * The control a decision on this proposal signs with (Workbench.decideControlFor), from what the window has admitted
 * (ADR-035 §5), in this order:
 *   1. a review view that names its control and whose `when.type` is the proposal's type takes the decision over (review);
 *   2. else the control of kind `decision` whose template declares that it answers the proposal's template (decisions@1's
 *      `decide`: decides answers proposes); one from the package the proposal came from first;
 *   3. else none, and why.
 * Never another vocabulary's: a decision there would not be counted. The fields kept are those the control's template
 * has; a `thread` field the template has is the proposal's thread when the click gives none.
 */
export function chooseDecideControl(
  row: Readonly<Record<string, string | undefined>>,
  fields: Readonly<Record<string, string>>,
  templates: readonly TemplateInfo[],
  review: ControlInfo | undefined,
  answering: { readonly template: string | undefined; readonly package: string | undefined; readonly controls: readonly ControlInfo[] },
): DecideChoice {
  const keep = (c: ControlInfo): Record<string, string> => {
    const tpl = templateFor(c, templates);
    const out = Object.fromEntries(Object.entries(fields).filter(([k]) => tpl?.fields[k] !== undefined));
    if (tpl?.fields["thread"] !== undefined && out["thread"] === undefined && row["thread"]) out["thread"] = idOf(row["thread"]);
    return out;
  };
  const control = (c: ControlInfo, why: string): ControlInfo => ({ package: c.package, name: c.name, template: c.template, kind: c.kind, ...(c.meaning !== undefined ? { meaning: c.meaning } : {}), ...(c.title ? { title: c.title } : {}), why });
  if (review) {
    const why = `${review.package}'s review view applies to this proposal, and its decisions are counted in ${review.template}`;
    return { control: control(review, why), fields: keep(review), why };
  }
  const tpl = answering.template;
  if (tpl === undefined) return { fields, cannot: "No admitted package here declares the template this proposal is a claim of, so no decision control is known for it." };
  const own = answering.controls.filter((c) => c.package === answering.package);
  // a template's answers names a template of its own package (ktonpkg): another package's control never answers this one
  const pool = own;
  const [only, ...more] = pool;
  if (!only) return { fields, cannot: `No admitted package declares a control of kind decision whose template answers ${tpl}: a decision in another vocabulary would not be counted, so none is offered.` };
  if (more.length) return { fields, cannot: `Several controls of kind decision answer ${tpl} (${pool.map((c) => `${c.package}/${c.name}`).join(", ")}): none of them is chosen by order.` };
  const why = `the ${only.name} control of ${only.package} signs ${only.template}, which answers ${tpl}, and its decisions are counted there`;
  return { control: control(only, why), fields: keep(only), why };
}

/** A scope a claim can be about: its name in the config and its id. */
export interface ScopeChoice {
  readonly name: string;
  readonly id: string;
}

/** The config's claims.scopes as choices: ids made full (sha256:), only well-formed ones, sorted by name (a name and its -2 sibling: the name first). */
export function scopeChoices(config: Readonly<Record<string, unknown>>): ScopeChoice[] {
  const claims = config["claims"];
  const scopes = claims && typeof claims === "object" ? (claims as Record<string, unknown>)["scopes"] : undefined;
  if (!scopes || typeof scopes !== "object" || Array.isArray(scopes)) return [];
  const out: ScopeChoice[] = [];
  for (const [name, v] of Object.entries(scopes as Record<string, unknown>)) {
    if (typeof v !== "string") continue;
    const id = v.startsWith("sha256:") ? v : `sha256:${v}`;
    if (SHA.test(id)) out.push({ name, id });
  }
  return out.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
}
