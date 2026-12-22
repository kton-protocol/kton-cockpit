// The transport port (contract C1.2). The shell reaches the cockpit only through this interface:
// the CLI (CliTransport, the default), `cockpit serve --stdio` from cockpit v0.5.6 (StdioTransport, same
// objects). No registry reads, no trust decisions, no git calls happen in the shell (ADR-011 §6).

/** The cockpit declining to act (cockpit/refusal.go). Programs branch on `code`, never on `reason`. */
export interface Refusal {
  readonly code: string;
  readonly clause?: string;
  readonly reason: string;
  /**
   * A refusal AFTER a claim was stored (cockpit v0.5.16, SPEC §6): `stored` are the ids of the claims in the cockpit's
   * registry (never say them again), `waiting` the stored ones it holds waiting, `hanging` (a batch) the stored ones
   * chained onto a refused claim, `refused` (a batch) the positions from 1 of the claims the store refused, as the
   * cockpit writes them ("2, 3"). A refusal with none of them, from a cockpit that sends them, stored nothing.
   */
  readonly stored?: readonly string[];
  readonly waiting?: readonly string[];
  readonly hanging?: readonly string[];
  readonly refused?: string;
  /** `binding.branch-mismatch` (cockpit SPEC §5.2): the branch the configuration names and the one checked out ("" on a detached HEAD), as fields */
  readonly branch?: { readonly written: string; readonly checkout: string };
  /** Set by the transport on a say's refusal: this cockpit sends the stored fields, so their absence means nothing was stored. */
  readonly reportsStored?: boolean;
}

const idList = (v: unknown): string[] | undefined => (Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : undefined);

/** The refusal object the cockpit sent ({code, clause, reason} and, after a store, the stored fields), or undefined if it is none. */
/** `branch: {written, checkout}` of a branch-mismatch refusal; undefined when it is not that shape. */
function branchOf(v: unknown): { written: string; checkout: string } | undefined {
  if (!v || typeof v !== "object") return undefined;
  const o = v as Record<string, unknown>;
  return typeof o["written"] === "string" && typeof o["checkout"] === "string" ? { written: o["written"], checkout: o["checkout"] } : undefined;
}

export function refusalOf(v: unknown): Refusal | undefined {
  if (!v || typeof v !== "object") return undefined;
  const o = v as Record<string, unknown>;
  if (typeof o["code"] !== "string" || typeof o["reason"] !== "string") return undefined;
  const refused = typeof o["refused"] === "string" ? o["refused"] : Array.isArray(o["refused"]) ? o["refused"].map(String).join(", ") : undefined;
  const [stored, waiting, hanging] = [idList(o["stored"]), idList(o["waiting"]), idList(o["hanging"])];
  return {
    code: o["code"],
    ...(typeof o["clause"] === "string" && o["clause"] ? { clause: o["clause"] } : {}),
    reason: o["reason"],
    ...(stored ? { stored } : {}),
    ...(waiting ? { waiting } : {}),
    ...(hanging ? { hanging } : {}),
    ...(refused !== undefined ? { refused } : {}),
    ...(branchOf(o["branch"]) ? { branch: branchOf(o["branch"]) as { written: string; checkout: string } } : {}),
  };
}

/** Whether a cockpit of this version text sends the stored fields on a refusal: v0.5.16 and later; a version not read: no (the older rule then holds). */
/** The cockpit's own version from `version` (`--json`: its "cockpit" field; plain text: the first line). Kernel versions never count. */
export function cockpitVersionText(text: string): string {
  try {
    const j = JSON.parse(text) as { cockpit?: unknown };
    if (j && typeof j === "object" && typeof j.cockpit === "string") return j.cockpit;
  } catch {
    // not JSON: the plain form
  }
  return text.split(/\r?\n/, 1)[0] ?? "";
}

/** [major, minor, patch] when the cockpit's own version starts with one ("v0.5.16", "v0.5.16+ktonpkg-…"); a branch build ("main-b33cc05+ktonpkg-v0.9.13") has none. */
export function cockpitRelease(text: string): [number, number, number] | undefined {
  const m = /^v?(\d+)\.(\d+)\.(\d+)(?![\d.])/.exec(cockpitVersionText(text).trim().replace(/^cockpit\s+/, ""));
  return m ? [Number(m[1]), Number(m[2]), Number(m[3])] : undefined;
}

/**
 * The cockpit's own feature list from `version --json` ("features", cockpit #287), or undefined when it sends none (an
 * older cockpit, or plain text): then the release number decides. A list that is present is the whole answer.
 */
export function cockpitFeatures(text: string): readonly string[] | undefined {
  try {
    const j = JSON.parse(text) as { features?: unknown };
    if (j && typeof j === "object" && Array.isArray(j.features)) return j.features.filter((f): f is string => typeof f === "string");
  } catch {
    // plain text: no feature list
  }
  return undefined;
}

/**
 * What a workflow run answered: over serve (`workflow/run`) the run's id at once and the run still going (`background`); on the command line the answer
 * comes when the run ended and names its work folder. The one place a field of that answer is read; the rest of the shell reads none (review check 5).
 */
export function runStartedOf(out: Outcome<Readonly<Record<string, unknown>>>): { readonly runId?: string; readonly background: boolean } {
  if (!out.ok) return { background: false };
  const id = out.value["runId"];
  const runId = typeof id === "string" && id !== "" ? id : undefined;
  return { ...(runId ? { runId } : {}), background: runId !== undefined && out.value["name"] === undefined };
}

/** The feature word `runs` (kton-cockpit #562): workflow/run answering its id at once, run/list, run/status and the run events. A cockpit without a feature list has none. */
export function cockpitHasRuns(text: string): boolean {
  return cockpitFeatures(text)?.includes("runs") ?? false;
}

/** The feature word `federation.pull` (kton-cockpit #590): serve's `federation/pull` and initialize's `events.pullMs`, `federation pull --json`, and `sourcePulled` with from/to. */
export function cockpitHasFederationPull(text: string): boolean {
  return cockpitFeatures(text)?.includes("federation.pull") ?? false;
}

/** The feature word `session.open` (kton-cockpit #617): `session open <name>` hands a session's conversation from tmux to a window tab. */
export function cockpitHasSessionOpen(text: string): boolean {
  const f = cockpitFeatures(text);
  return f?.includes("session.open") ?? false;
}

/** The feature words that say the session module has `session attach`: session.attach, or session.open (attach is older than open). */
export function cockpitHasSessionAttach(text: string): boolean {
  const f = cockpitFeatures(text);
  return (f?.includes("session.attach") || f?.includes("session.open")) ?? false;
}

/** The feature word `session.take-refresh` (cockpit-runtime's session module): `session take <node> --refresh [--ttl S] [--as WHO]` refreshes a take, and the host ends a take whose refreshes stopped. */
export function cockpitHasTakeRefresh(text: string): boolean {
  return cockpitFeatures(text)?.includes("session.take-refresh") ?? false;
}
/** Whether the session module marks a take as a window's conversation view's (`session take … --conversation`, kton-cockpit #933): an older module refuses the flag. */
export function cockpitHasTakeConversation(text: string): boolean {
  return cockpitFeatures(text)?.includes("session.take-conversation") ?? false;
}

/** The feature word that says `session list --json --machines` lists the sessions of every configured machine, and that start, stop, attach and open take `--machine <name>`. ONE constant. */
export const MACHINES_WORD = "session.machines";
/** Whether the session module lists other machines (MACHINES_WORD): an older module refuses `--machines`, so it is never sent there. */
export function cockpitHasSessionMachines(text: string): boolean {
  return cockpitFeatures(text)?.includes(MACHINES_WORD) ?? false;
}

/**
 * The feature word that says `session open-request <name> --machine M` records on M a request to open that session's conversation in
 * the next window on its folder (about 120 s), and `session open-request --claim --dir D --json` there takes it. ONE constant.
 */
export const OPEN_REQUEST_WORD = "session.open-request";
export function cockpitHasOpenRequest(text: string): boolean {
  return cockpitFeatures(text)?.includes(OPEN_REQUEST_WORD) ?? false;
}
/** The refusal code of the open-request calls when this cockpit has no OPEN_REQUEST_WORD: nothing is sent. */
export const OPEN_REQUEST_UNAVAILABLE = "session.open-request.unavailable";
/** A request this window claimed: open the session's conversation here (its folder is this window's). */
export interface OpenClaim {
  readonly session: string;
  readonly dir: string;
  readonly at: string;
}

/** The answer of `session open <name>`: the session's folder and conversation id, and the command line that resumes it (for a terminal tab). */
export interface SessionOpened {
  readonly dir: string;
  readonly id: string;
  readonly program: string;
  readonly args: readonly string[];
  /** set over the window's own environment for the tab's process (the session home's, e.g. HOME and PATH; kton-cockpit #655); absent: nothing */
  readonly env?: Readonly<Record<string, string>>;
}

/** The refusal code of the session-tab calls when this cockpit has no `session open` (the feature word session.open is not listed). */
export const SESSION_OPEN_UNAVAILABLE = "session.open.unavailable";

export function cockpitReportsStored(text: string): boolean {
  const f = cockpitFeatures(text);
  if (f) return f.includes("say.stored-fields");
  // the cockpit's own version is on the first line ("cockpit v0.5.16"); later lines name the kernels and the Go toolchain, whose numbers say nothing about this cockpit
  const r = cockpitRelease(text);
  if (!r) return false;
  const [a, b, c] = r;
  return a > 0 || b > 5 || (b === 5 && c >= 16);
}

/**
 * Whether this cockpit has `say --unless-said` / say/batch's unlessSaid (SPEC §8.10): its feature word `say.unless-said` first (a list
 * without it means no, whatever the release); with no list, v0.5.26 and later. A build from main with no list is not assumed to have it.
 */
export function cockpitHasUnlessSaid(text: string): boolean {
  const f = cockpitFeatures(text);
  if (f) return f.includes("say.unless-said");
  const r = cockpitRelease(text);
  if (!r) return false;
  const [a, b, c] = r;
  return a > 0 || b > 5 || (b === 5 && c >= 26);
}

/** An answer is either a value or a refusal. A crash (exit 1, unparseable output) is thrown instead. */
export type Outcome<T> =
  | { readonly ok: true; readonly value: T }
  | { readonly ok: false; readonly refusal: Refusal };

/** Something broke underneath: not a refusal. Shown as an error, never as "the cockpit said no". */
export class TransportError extends Error {
  constructor(
    message: string,
    readonly exitCode: number | null,
    readonly stderr: string,
  ) {
    super(message);
    this.name = "TransportError";
  }
}

/**
 * The call took longer than its timeout and was killed. Whether the cockpit got as far as signing is
 * unknown: the registry decides, never the shell.
 */
export class TransportTimeout extends TransportError {
  constructor(message: string, stderr: string) {
    super(message, null, stderr);
    this.name = "TransportTimeout";
  }
}

/**
 * The request never reached the cockpit (it could not be started, the connection was not running, the write
 * failed at once): nothing can have been signed. Only this, a refusal or a local check says "Not signed"; any
 * other failure of a say after it was sent is "unknown whether signed" (kton-review N2 on #196).
 */
export class TransportNotSent extends TransportError {
  constructor(message: string, stderr: string, readonly refusal?: Refusal) {
    super(message, null, stderr);
    this.name = "TransportNotSent";
  }
}

// --- request and result shapes (the JSON objects of cockpit/say.go, ask.go, publish.go) ---

export interface SayRequest {
  readonly template: string;
  /** sha256 foton id or hash the claim is about. */
  readonly subject: string;
  readonly fields?: Readonly<Record<string, string>>;
  readonly scope?: string;
  readonly expectHead?: string;
  /** SPEC §8.5 (v0.5.5): the template's hash, package revision and predicate as say --json listed them */
  readonly expectTemplate?: string;
  readonly expectRevision?: string;
  readonly expectPredicate?: string;
  /** Key name of identity.keyring. The shell sets it from the window's key choice, never from an intent. */
  readonly as?: string;
}

export interface SayResult {
  readonly claimId: string;
  readonly level?: string;
  readonly confirmation: string;
  /**
   * Where the claim chained. headSigner: the key id that signed the head it chained onto, when that is another key than the one
   * signing now (the claim joined a scope another key started); warning: the cockpit's words for that; branch: the branch of a branch scope.
   */
  readonly chain?: { readonly scope: string; readonly prev: string; readonly length?: number; readonly headSigner?: string; readonly warning?: string; readonly branch?: string };
  /**
   * cockpit v0.5.2: the claim is signed and stored, but the registry was busy, so it is not committed yet; the next
   * write commits it. Never a reason to sign again.
   */
  readonly pending?: { readonly code: string; readonly reason: string };
  /** with unlessSaid (SPEC §8.10): the claim was a repeat, `claimId` is the claim in force, nothing was written for it */
  readonly skipped?: boolean;
  /** cockpit v0.5.12: the files the claim is about and where each one's bytes were kept (shared, local or no, with why) */
  readonly kept?: ReadonlyArray<{ readonly path: string; readonly hash?: string; readonly size?: number; readonly where: string; readonly why?: string }>;
}

/**
 * Many claims said in one write (SPEC §8.9): all or none, one commit, one confirmation. `claims` answers the requests in
 * the order asked. `pending` is the batch's commit that met the registry's lock: the claims exist, never say them again.
 */
export interface SayBatchResult {
  readonly claims: readonly SayResult[];
  readonly pending?: { readonly code: string; readonly reason: string };
  /** `unlessSaid` was sent and the cockpit took it: a claim this key already said was not signed again (SPEC §8.10) */
  readonly unlessSaid?: true;
  /** the number of claims that were repeats and not signed (with unlessSaid) */
  readonly skipped?: number;
}

/** What a batch may ask for beyond its claims. */
export interface SayBatchOptions {
  /** do not sign a claim this key already said (SPEC §8.10): a retry of a batch whose outcome was unknown */
  readonly unlessSaid?: boolean;
}

/** The refusal code of sayBatch when this transport's cockpit has no batch say: nothing was sent, say one by one. */
export const BATCH_UNSUPPORTED = "batch.unsupported";

export interface BoundTerm {
  readonly type: "iri" | "literal";
  readonly value: string;
  readonly datatype?: string;
}

export interface AskRequest {
  readonly query: string;
  readonly ref?: string;
  readonly sparql?: string;
  /** A query an allowed package brings (claims.allowedPackages). */
  readonly name?: string;
  /** Values for the query's variables, appended as VALUES: nothing is spliced into query text. */
  readonly bind?: Readonly<Record<string, string>>;
  /** Typed values (cockpit v0.5.3, SPEC §9.9): an IRI, or a literal with a datatype; never query text. */
  readonly bindTerms?: Readonly<Record<string, BoundTerm>>;
  readonly limit?: number;
  /** query feed: where to read from (the previous answer's cursor); absent: the beginning */
  readonly cursor?: string;
  /**
   * Narrow a plain query to these scopes (names or seeds) and loaded files (hashes): kton-cockpit #386, SPEC §9.9. The unscoped
   * claims and the steps stay in. A cockpit that does not take the field is asked again without it (the view is wide, never
   * refused, never empty); a name that is no scope of the repository is the cockpit's refusal (`argument`).
   */
  readonly graphs?: readonly string[];
  readonly dataset?: "claims" | "nanopub";
  readonly format?: "sparql-results+json";
  /** How long the cockpit may run the query (1–120 s; its default is 30 s). A view's first ask after a signature waits
   * for the index to be built again, which takes longer than 30 s on a federated registry. */
  readonly timeoutSeconds?: number;
}

/** The ask answer. Only the fields the shell reads are typed; the rest stays opaque. */
export interface AskResult {
  readonly query: string;
  readonly ref: string;
  readonly raw: string;
  readonly included?: readonly string[];
  readonly excluded?: readonly string[];
  /** cockpit #405: what the person should know about this answer (e.g. the checkout's own key is in no trust tier); never changes it */
  readonly warnings?: readonly string[];
  readonly results?: SparqlResults;
  /** `ask kept` (cockpit SPEC §9.12): the files a claim is about, as its say recorded them */
  readonly kept?: KeptAnswer;
  /** `ask feed` (SPEC §9.10): the trusted records after a cursor, each with the registry it came from (`own`, or a source's name) */
  readonly feed?: FeedPage;
  /** federation sources the cockpit went past (kton-cockpit #554, SPEC §9.8): `{name, code: "source.unreadable", reason}` each; absent when every source was read (src/unread.ts reads it) */
  readonly unreadSources?: unknown;
  readonly [more: string]: unknown;
}

/** `ask feed`'s answer (SPEC §9.10). */
export interface FeedPage {
  readonly records: ReadonlyArray<{ readonly kind: string; readonly id: string; readonly registry: string }>;
  readonly untrusted?: number;
  readonly cursor: string;
  readonly more?: boolean;
  /** registries read from their start although the cursor was not the beginning: their records after the cursor include old ones */
  readonly reread?: readonly string[];
}

/** One file of `ask kept`: the record's path, hash, size, where and why, and how it stands now. */
export interface KeptFileState {
  readonly path: string;
  readonly hash?: string;
  readonly size?: number;
  readonly where?: string;
  readonly why?: string;
  /** the working copy against the hash: same, changed or gone; empty when the record has no hash or the path is not one in the repository */
  readonly current?: string;
  /** the signed bytes are in this checkout's content stores now */
  readonly here?: boolean;
  /** the claim, in this repository's registry, carries the hash (the record itself is unsigned) */
  readonly signed?: boolean;
}

export interface KeptAnswer {
  readonly claim: string;
  /** the record read: local, shared or none */
  readonly record: "local" | "shared" | "none";
  readonly files: readonly KeptFileState[];
}

export interface SparqlResults {
  readonly head: { readonly vars: readonly string[] };
  readonly results: { readonly bindings: ReadonlyArray<Readonly<Record<string, SparqlTerm>>> };
}

export interface SparqlTerm {
  readonly type: "uri" | "literal" | "bnode" | "triple";
  readonly value: string;
  readonly datatype?: string;
  readonly "xml:lang"?: string;
}

export interface PublishRequest {
  readonly inputs: readonly string[];
  readonly outputs?: readonly string[];
  readonly outputsIn?: string;
  readonly cmd: string;
  readonly environment?: string;
  readonly envRef?: string;
}

export interface PublishResult {
  readonly fotonId?: string;
  readonly revision: string;
  readonly outputHashes?: Readonly<Record<string, string>>;
  readonly locators?: Readonly<Record<string, string>>;
  readonly executedIn?: string;
  readonly networkAllowed?: boolean;
}

export interface WorkflowRunRequest {
  readonly workflow: string;
  /** where the run was started from (the job monitor's origin: one JSON object, at most 4 KiB, opaque to the cockpit); sent only to a cockpit that reports `runs` */
  readonly origin?: Readonly<Record<string, unknown>>;
  /** Hole bindings. Each value travels as one argv element; it is never parsed by a shell. */
  readonly bind: Readonly<Record<string, string>>;
  readonly check?: boolean;
}

export interface InstallRequest {
  readonly packageDir: string;
  readonly allow: boolean;
}

/** What the checkout has checked out (`doctor --json`'s `repo`, cockpit SPEC §9.8): absent on a cockpit before it. */
export interface RepoState {
  readonly mode: string;
  readonly remote?: string;
  /** repo.branch when written, else the branch checked out; "" on a detached HEAD */
  readonly branch: string;
  readonly branchFrom?: "written" | "checkout";
  readonly head?: string;
  readonly detached: boolean;
  readonly problem?: string;
}

export interface DoctorReport {
  readonly ready: boolean;
  readonly steps: ReadonlyArray<{ readonly must: boolean; readonly text: string }>;
  readonly fields: Readonly<Record<string, unknown>>;
  readonly repo?: RepoState;
  /** the cockpit refused to act (a branch mismatch): why, and the two branches when it says them as fields (never parsed from the text) */
  readonly refused?: { readonly reason: string; readonly code?: string; readonly written?: string; readonly checkout?: string };
}

export interface TemplateField {
  readonly type: string;
  readonly required?: boolean;
  readonly values?: readonly string[];
}

export interface TemplateInfo {
  readonly name: string;
  /** What the claim may be about: "claim", "foton" or "either" (the listing's `about`). */
  readonly target?: string;
  readonly fields: Readonly<Record<string, TemplateField>>;
  /** The package that brings the template, when it comes from one. */
  readonly package?: string;
  /** What a claim from it says (`say --json`'s predicate): the dialog shows it, and say must still mean it. */
  readonly predicate?: string;
  /** The template whose claims a claim from it answers (ktonpkg's template field `answers`, e.g. decides answers proposes), when the listing gives it. */
  readonly answers?: string;
  /** `say --json`'s hash of the template as say signs with it, and a package template's sealed revision (v0.5.5) */
  readonly hash?: string;
  readonly revision?: string;
  /**
   * The template's declared intent (cockpit v0.5.13+, advisory: say neither checks nor enforces it): the role IRIs
   * who should sign a claim from it, and the scope seed IRIs it is meant for. Absent when it declares none.
   */
  readonly signerRoles?: readonly string[];
  readonly scopes?: readonly string[];
}

export interface QueryInfo {
  readonly name: string;
  readonly parameters: readonly string[];
  readonly package?: string;
}

export interface Listing {
  readonly templates: readonly TemplateInfo[];
  readonly queries: readonly QueryInfo[];
  readonly workflows: readonly string[];
}

/**
 * A person's confirmation of an operator command (ADR-011 §6). It can only be made by the UI
 * adapter after showing the person what will happen; an agent or a viewer cannot construct one.
 */
export class OperatorConfirmation {
  private static readonly mint = Symbol("confirmation");
  private constructor(
    readonly summary: string,
    readonly at: Date,
    token: symbol,
  ) {
    if (token !== OperatorConfirmation.mint) throw new Error("confirmations come from the UI only");
  }
  /** Called by the UI after the person pressed Confirm on a dialog that showed `summary`. */
  static fromPerson(summary: string, at: Date = new Date()): OperatorConfirmation {
    return new OperatorConfirmation(summary, at, OperatorConfirmation.mint);
  }
}

import type { UiListing } from "../packages/listing.js";
import type { IndexMoved, RunEvent, RunRecord, SourcePullFailed, SourcePulled } from "../events.js";
import type { ConfigShown, IndexRegistries, IndexStatus, SessionTree, SourceStatus, Tier, WakeState } from "./setup.js";

/** Who hears the cockpit's change events (SPEC §12.5): `moved` for each indexMoved, `state` when events start or stop arriving. */
export interface EventsListener {
  moved(ev: IndexMoved): void;
  /** a federation source holds records it did not hold (`events/sourcePulled`): which claim, is read from the feed */
  pulled?(ev: SourcePulled): void;
  /** a pull of a federation source failed (`events/sourcePullFailed`) */
  pullFailed?(ev: SourcePullFailed): void;
  /** a run of the jobs journal started, changed state or ended (`events/runStarted|runState|runFinished`, a cockpit that lists the feature `runs`) */
  run?(ev: RunEvent): void;
  /** true: the connection delivers events now; false: it ended (the window polls until it says true again) */
  state?(live: boolean): void;
}

/**
 * Where the change events come from (SPEC §12.5): a transport that has them (the stdio one), kept apart from Transport:
 * the events are the cockpit's own notifications, no ask and no write, so they take no slot in the ask gate.
 * Resolves true when this cockpit delivers them to the listener; false when it does not (a cockpit without events, a
 * window that did not ask): the caller keeps its poll.
 */
export interface EventsSource {
  events(listener: EventsListener): Promise<boolean>;
}

/** One fact the identity verb checked (cockpit #410, SPEC §12.8): `why` says what was found when it does not hold. */
export interface IdentityFact {
  readonly fact: string;
  readonly ok: boolean;
  readonly why?: string;
}
/** One key of an identity: its role (claims, fotons), key id, trust tier, name in that tier, and its own facts. */
export interface IdentityKey {
  readonly role: string;
  readonly path?: string;
  readonly publicPath?: string;
  readonly keyId?: string;
  readonly encrypted?: boolean;
  readonly tier: string;
  readonly trustedAs?: string;
  readonly name?: string;
  readonly verified: boolean;
  readonly facts: readonly IdentityFact[];
}
/** Who an identity is, re-verified by the cockpit now (`cockpit identity --json`, serve's `identity`). */
export interface IdentityResult {
  readonly name: string;
  readonly own: boolean;
  readonly verified: boolean;
  readonly tier: string;
  readonly keys: readonly IdentityKey[];
  readonly facts: readonly IdentityFact[];
}
/** The refusal code of identity() when this cockpit has no identity verb: nothing was sent. */
export const IDENTITY_UNAVAILABLE = "identity.unavailable";
/** the cockpit does not list the feature `runs`: no run method is called */
export const RUNS_UNAVAILABLE = "runs.unavailable";
/** The refusal code of sessionTree() when this cockpit has no session tree: it is not asked again by the surface source. */
export const SESSION_TREE_UNAVAILABLE = "session.tree.unavailable";

export interface Transport {
  /**
   * Optional: who the key `as` is, checked now (cockpit #410). A cockpit without the verb (its version features or its
   * serve methods do not list `identity`) answers the refusal IDENTITY_UNAVAILABLE without sending anything; one that has
   * it with `verbs.identity` off refuses `verb.disabled`. A fact that does not hold is an answer (`verified: false`), not a refusal.
   */
  identity?(req: { readonly as?: string }): Promise<Outcome<IdentityResult>>;
  /** `opts.supersede`: the window's ask queue drops a waiting ask of the same key for this one (transport/gate.ts). */
  ask(req: AskRequest, opts?: { readonly supersede?: string; /** low priority: runs when no view's ask waits (and is not counted among the asks the views wait for) */ readonly background?: boolean }): Promise<Outcome<AskResult>>;
  say(req: SayRequest): Promise<Outcome<SayResult>>;
  /**
   * Optional (SPEC §8.9): the claims in ONE write, all or none. A refusal means nothing was signed; a throw other than
   * TransportNotSent means unknown whether it signed (never retried). A refusal coded BATCH_UNSUPPORTED means this cockpit
   * has no batch say: nothing was sent, and the caller says them one by one.
   */
  sayBatch?(reqs: readonly SayRequest[], opts?: SayBatchOptions): Promise<Outcome<SayBatchResult>>;
  publish(req: PublishRequest): Promise<Outcome<PublishResult>>;
  /**
   * Starts a ray. Over serve (a cockpit with the feature `runs`) it answers `{runId}` at once and the run goes on in the background, for as long as
   * the connection (the window) lasts; on the command line it answers when the run ends. `origin` goes only to a cockpit that reports `runs`.
   */
  workflowRun(req: WorkflowRunRequest): Promise<Outcome<Readonly<Record<string, unknown>>>>;
  /** Whether this cockpit reports runs (the feature word `runs` of `version --json` / initialize): without it the shell calls none of the run methods. */
  runsAvailable?(): Promise<boolean>;
  /** Whether a run act starts in the background over serve (and so stops when the window's connection ends): the run goes over serve only for a cockpit that reports `runs` on the stdio connection; the command line waits for it. */
  runsInBackground?(): Promise<boolean>;
  /** `run/list {origin?, limit?}` (CLI: `workflow runs`): newest first; RUNS_UNAVAILABLE, nothing sent, without the feature. */
  /**
   * `cockpit federation pull`: every federation source is fetched again (a git source's copy changes only on a pull, ADR-027; serve itself
   * never pulls). `name` pulls that source only. The result names the sources that moved (`changed`), the ones pulled (`ok`) and the ones that failed with their reasons
   * (`failed`: the command exits non-zero when one failed, but the others were pulled; a refusal is only a failure that names no source). `lines` is what it printed. Optional: a transport may have none.
   */
  /**
   * Whether the connection's cockpit pulls the federation sources itself (initialize was asked for `events.pullMs` and the cockpit lists `federation.pull`): then the window
   * runs no pull of its own and learns of pulls from `sourcePulled` and `sourcePullFailed`. Undefined: a transport without a connection (the command line).
   */
  federationServed?(): Promise<boolean>;
  federationPull?(name?: string): Promise<Outcome<import("./pull.js").PullResult>>;
  runList?(req?: { readonly origin?: Readonly<Record<string, unknown>>; readonly limit?: number }): Promise<Outcome<RunRecord[]>>;
  /** `run/status {id}` (CLI: `workflow status`); RUNS_UNAVAILABLE without the feature. */
  runStatus?(id: string): Promise<Outcome<RunRecord>>;
  /** Operator command: refused without a person's confirmation. */
  install(req: InstallRequest, confirmation: OperatorConfirmation | undefined): Promise<Outcome<Readonly<Record<string, unknown>>>>;
  /** The templates the cockpit allows here, with their fields: the only source of templates. */
  templates(): Promise<Outcome<TemplateInfo[]>>;
  list(): Promise<Outcome<Listing>>;
  doctor(): Promise<DoctorReport>;
  version(): Promise<Outcome<{ readonly text: string }>>;
  /** `cockpit ui list --json` (C2.4): the installed packages' ui declarations, checked in shape. */
  uiList(): Promise<Outcome<UiListing>>;
  /** A usable package's member bytes by content hash: `cockpit ui cat <package> <hash>` (v0.5.4). Checked again by the caller. */
  uiCat(pkg: string, hash: string): Promise<Uint8Array>;
  /**
   * Several members of one package in one call: `cockpit ui cat <package> <hash>... --json` (v0.5.14+), or `ui/cat` with
   * {package, hashes}. Bytes by hash; the caller checks them again. Optional: without it the caller reads one by one.
   * It runs as background work in the ask gate: it never holds the slots ahead of a view's ask.
   */
  uiCatMany?(pkg: string, hashes: readonly string[]): Promise<Map<string, Uint8Array>>;
  /** graph@1's data: `cockpit show --json` (v0.5.3): records, the trusted ring, names, admitted packages' build keys. */
  /** The repository's setup, read only (cockpit v0.5.13): federation sources, trust tiers, the configuration file, the index. */
  federationList(): Promise<Outcome<SourceStatus[]>>;
  /** Optional: every wake of the session module (cockpit serve's `session/wakes`, read only); a refusal means this cockpit has none. */
  sessionWakes?(): Promise<Outcome<WakeState[]>>;
  /**
   * Optional: the session module's control tree (`cockpit session tree`, serve `session/tree`; read only). A cockpit without it
   * (an unknown command or method) answers the refusal SESSION_TREE_UNAVAILABLE, and the window has no surfaces.
   */
  sessionTree?(): Promise<Outcome<SessionTree>>;
  /**
   * Optional, a lane opened in a tab (cockpit-runtime's session module, feature word session.open): `session take <node> --as <who>`
   * holds it (rule wakes are kept), `session open <name>` ends its tmux process at a clean point and answers how to resume it,
   * `session handover <name> --wait-pid <pid>` continues it in tmux once that process is gone, `session release <node>` ends the take.
   * Without the feature each answers the refusal SESSION_OPEN_UNAVAILABLE and nothing is sent.
   */
  /** Whether this cockpit lists session.open (asked once); a cockpit without it: false. */
  sessionOpenAvailable?(): Promise<boolean>;
  /** `conversation`: the take is a window's conversation view's (`--conversation`, only where the module lists session.take-conversation) */
  sessionTake?(node: string, as: string, conversation?: boolean): Promise<Outcome<unknown>>;
  sessionOpen?(name: string): Promise<Outcome<SessionOpened>>;
  sessionHandover?(name: string, waitPid?: number): Promise<Outcome<unknown>>;
  sessionRelease?(node: string): Promise<Outcome<unknown>>;
  /**
   * Optional, a take kept alive while its window lives (feature word session.take-refresh): `session take <node> --as <who> --refresh --ttl <s>`
   * sets the take's refreshedAt and ttl; the host takes back a session whose take was not refreshed within its ttl. It refuses with
   * session.not-held (no take of that node) or session.take-other (another owner's take). Without the feature: SESSION_OPEN_UNAVAILABLE, nothing sent.
   */
  sessionTakeRefreshAvailable?(): Promise<boolean>;
  sessionTakeRefresh?(node: string, as: string, ttl: number, conversation?: boolean): Promise<Outcome<unknown>>;
  /** Optional: whether the session module has `session attach` (asked once); none: false. */
  sessionAttachAvailable?(): Promise<boolean>;
  /** Optional: whether the session module lists other machines (feature word MACHINES_WORD, asked once); none: false. */
  sessionMachinesAvailable?(): Promise<boolean>;
  /** Optional: whether the session module takes open requests (feature word OPEN_REQUEST_WORD, asked once); none: false. */
  sessionOpenRequestAvailable?(): Promise<boolean>;
  /** `session open-request <name> --machine <m>`: the module records the request on that machine (over ssh). Without the word: OPEN_REQUEST_UNAVAILABLE, nothing sent. */
  sessionOpenRequest?(name: string, machine: string, env?: Readonly<Record<string, string>>): Promise<Outcome<unknown>>;
  /** `session open-request --claim --dir <dir> --json`: the fresh request for the session in that folder, taken (undefined: none). Without the word: OPEN_REQUEST_UNAVAILABLE. */
  sessionOpenRequestClaim?(dir: string, env?: Readonly<Record<string, string>>): Promise<Outcome<OpenClaim | undefined>>;
  trustList(): Promise<Outcome<Tier[]>>;
  configGet(): Promise<Outcome<ConfigShown>>;
  indexStatus(): Promise<Outcome<IndexStatus>>;
  indexRegistries(): Promise<Outcome<IndexRegistries>>;
  graph(): Promise<Outcome<{ readonly records: readonly unknown[]; readonly keys: Readonly<Record<string, unknown>>; readonly names: Readonly<Record<string, unknown>>; readonly packages: Readonly<Record<string, unknown>> }>>;
}
