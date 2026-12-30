// CliTransport (contract C1.2): the shell's default transport; `cockpit serve --stdio` (v0.5.6) is opt-in.
//
// - The executable is a setting (`cockpit` on git, another binary for another backend).
// - It is always run with an argv array and `shell: false`. Field values come from viewers and
//   packages, so nothing ever passes through a shell (review check 4). No argv element that is a
//   flag VALUE or a positional may start with "-": names are checked against NAME, ids against SHA,
//   paths are refused when they start with "-", and field values travel as "key=value", which
//   starts with the key.
// - say uses the FLAG form (`cockpit say <template> <sha256:…> k=v … [--as NAME] [--scope NAME]
//   --json`). Since v0.5.1 every form resolves a file subject (#148) and refuses a link out of the
//   repository or a non-regular file; the shell keeps the flag form because it only ever passes
//   sha256 ids, which need no resolution, and each field travels as its own argv element.
// - ask and publish use the JSON argument form (cockpit/cli/main.go callVerb): one argv element
//   carries the request, unknown fields are refused by the cockpit, the answer is one JSON object.
// - Templates and queries come from the cockpit's own listings (`say --json`, `ask --json`), never
//   from files in the checkout (review check 2).
// - Exit codes (cockpit/cli/main.go): 0 answer, 1 failure (also an argument error found before the
//   handler), 2 refusal, 3 doctor not ready. A refusal is {code, clause, reason} on stdout under
//   `--json`; older builds wrote text on stderr. Both are read.

import { parsePull, parsePullJson, type PullResult } from "./pull.js";
import { execFileGrouped } from "../proc.js";
import { assertUiListing, type UiListing } from "../packages/listing.js";
import { parseConfigShown, parseFederation, parseSessionTree, parseWakes, parseIndexRegistries, parseIndexStatus, parseTiers, type ConfigShown, type IndexRegistries, type IndexStatus, type SessionTree, type SourceStatus, type Tier, type WakeState } from "./setup.js";
import type {
  AskRequest,
  AskResult,
  DoctorReport,
  InstallRequest,
  Listing,
  Outcome,
  PublishRequest,
  PublishResult,
  QueryInfo,
  Refusal,
  SayRequest,
  SayResult,
  SayBatchOptions,
  SayBatchResult,
  TemplateInfo,
  Transport,
  WorkflowRunRequest,
} from "./port.js";
import { cockpitHasFederationPull, cockpitHasSessionOpen, cockpitHasSessionAttach, cockpitHasTakeRefresh, cockpitHasTakeConversation, cockpitHasSessionMachines, cockpitHasOpenRequest, OPEN_REQUEST_UNAVAILABLE, type OpenClaim, SESSION_OPEN_UNAVAILABLE, type SessionOpened, cockpitHasRuns, RUNS_UNAVAILABLE, cockpitHasUnlessSaid, BATCH_UNSUPPORTED, IDENTITY_UNAVAILABLE, SESSION_TREE_UNAVAILABLE, OperatorConfirmation, type IdentityResult, cockpitFeatures, cockpitRelease, cockpitReportsStored, refusalOf, TransportError, TransportNotSent, TransportTimeout } from "./port.js";
import { parseRunRecord, type RunRecord } from "../events.js";
import { assertIdentityResult, assertSayBatchResult, assertSayResult, assertAskResult, assertPublishResult, assertDoctorReport, assertObject } from "./schema.js";

export interface CliTransportOptions {
  /** Path or name of the cockpit executable. A setting, never derived from data. */
  readonly executable: string;
  /** The workspace folder the window opened; the cockpit's binding check runs against it. */
  readonly cwd: string;
  /** Extra environment (tests: registry, identity file). Merged over process.env. */
  readonly env?: Readonly<Record<string, string>>;
  /**
   * The folder's session home (KTON_SESSION_HOME from its host.json), read at each call: every `session` command runs with it, so
   * the window's own take, open, release and refresh find the sessions the pane lists. {} or absent: the cockpit finds its home.
   */
  readonly sessionEnv?: () => Readonly<Record<string, string>>;
  /** How long one call may take; a call that takes longer is killed and reported as timed out. */
  readonly timeoutMs?: number;
  /** How much one call may write to stdout (default MAX_BUFFER); more is reported as too large, not as "cannot run". */
  readonly maxBufferBytes?: number;
}

interface RunResult {
  readonly code: number | null;
  readonly stdout: string;
  readonly stderr: string;
  /** stdout as bytes (ui cat) */
  readonly bytes?: Uint8Array;
}

/** What one cockpit call may write to stdout (a member through `ui cat`, a listing). */
export const MAX_BUFFER = 64 * 1024 * 1024;

/** An http(s) IRI subject for say: no whitespace, quotes or angle brackets, and not a flag. */
const IRI_SUBJECT = /^https?:\/\/[^\s"'<>\\]+$/;

export class CliTransport implements Transport {
  /** Every argv the transport ran, newest last. For the local output channel (O7) and tests. */
  readonly calls: string[][] = [];

  /** Whether this cockpit has `say --batch` (v0.5.10): asked once per process, from `version --json`. */
  private batchKnown?: Promise<boolean>;

  constructor(protected readonly opts: CliTransportOptions) {}

  /** Whether this cockpit sends the stored fields on a refusal (v0.5.16): asked once, from `version --json`. */
  private storedKnown?: Promise<boolean>;

  /** Whether this cockpit puts `stored` (and the others) on a say refusal that came after the store: then none of them means nothing was stored. */
  protected reportsStored(): Promise<boolean> {
    this.storedKnown ??= this.readVersion().then(
      (v) => cockpitReportsStored(v.facts),
      () => false,
    );
    return this.storedKnown;
  }

  /** A say's refusal says whether this cockpit sends the stored fields; an answer that is not a refusal is as it is. */
  protected async stamped<T>(out: Outcome<T>): Promise<Outcome<T>> {
    if (out.ok || out.refusal.stored || out.refusal.waiting || out.refusal.hanging || out.refusal.refused !== undefined) return out;
    return (await this.reportsStored()) ? { ok: false, refusal: { ...out.refusal, reportsStored: true } } : out;
  }

  private batchSupported(): Promise<boolean> {
    this.batchKnown ??= this.readVersion().then(
      (v) => cockpitHasBatch(v.facts),
      () => true, // the version could not be read: unknown, so the batch is tried (and refused before it writes if it is unknown)
    );
    return this.batchKnown;
  }

  private run(args: readonly string[], binary = false, stdin?: string, env?: Readonly<Record<string, string>>): Promise<RunResult> {
    const argv = [...args];
    this.calls.push(argv);
    return new Promise((resolve, reject) => {
      const child = execFileGrouped(
        this.opts.executable,
        argv,
        {
          cwd: this.opts.cwd,
          env: { ...process.env, ...(this.opts.env ?? {}), ...(argv[0] === "session" ? (this.opts.sessionEnv?.() ?? {}) : {}), ...(env ?? {}) },
          shell: false,
          timeout: this.opts.timeoutMs ?? 120_000,
          maxBuffer: this.opts.maxBufferBytes ?? MAX_BUFFER,
          windowsHide: true,
          encoding: "buffer",
        },
        (err, stdout, stderr) => {
          if (err && (err as NodeJS.ErrnoException).code === "ERR_CHILD_PROCESS_STDIO_MAXBUFFER") {
            // it ran, and answered more than the transport reads: not "cannot run"
            reject(new TransportError(`cockpit ${argv.slice(0, 2).join(" ")}: the answer is larger than ${this.opts.maxBufferBytes ?? MAX_BUFFER} bytes, more than the workbench reads`, null, ""));
            return;
          }
          if (err && typeof (err as NodeJS.ErrnoException).code === "string") {
            // ENOENT, EACCES, …: the executable could not be started at all.
            reject(new TransportNotSent(`cannot run ${this.opts.executable}: ${err.message}`, String(stderr)));
            return;
          }
          const code = err ? ((err as { code?: number | null }).code ?? null) : 0;
          if (err && (err as { killed?: boolean }).killed) {
            reject(new TransportTimeout(`${argv[0] ?? "cockpit"} timed out after ${Math.round((this.opts.timeoutMs ?? 120_000) / 1000)} s`, String(stderr)));
            return;
          }
          resolve({ code, stdout: String(stdout), stderr: String(stderr), ...(binary ? { bytes: new Uint8Array(stdout as Buffer) } : {}) });
        },
      );
      // `say --batch -` reads its requests from stdin; a process that ends first must not crash the shell on EPIPE
      child.stdin?.on("error", () => undefined);
      child.stdin?.end(stdin ?? "");
    });
  }

  /** Map one run to an Outcome: 0 → parsed value, 2 → refusal, anything else → TransportError. */
  private async outcome<T>(args: readonly string[], check: (v: unknown) => T, silent?: { readonly value: T }): Promise<Outcome<T>> {
    const r = await this.run(args);
    if (r.code === 2) return { ok: false, refusal: parseRefusal(r) };
    if (r.code !== 0) {
      throw new TransportError(firstLine(r.stderr) || `exit ${String(r.code)}`, r.code, r.stderr);
    }
    // a command that answers nothing when it succeeds (session handover): done, not "the answer is not JSON"
    if (silent && r.stdout.trim() === "") return { ok: true, value: silent.value };
    let parsed: unknown;
    try {
      parsed = JSON.parse(r.stdout);
    } catch {
      throw new TransportError(`${args[0] ?? "cockpit"}: the answer is not JSON`, r.code, r.stderr);
    }
    return { ok: true, value: check(parsed) };
  }

  async say(req: SayRequest): Promise<Outcome<SayResult>> {
    const why = checkSay(req);
    if (why) return bad(why); // never left: nothing to say about the store
    return this.stamped(await this.sayOnce(req));
  }

  private sayOnce(req: SayRequest): Promise<Outcome<SayResult>> {
    if (!SHA.test(req.subject)) {
      // an IRI subject (an element, a rule case): the JSON form. Since v0.5.1 the word form takes an IRI subject as it
      // is too, unless a file of that name exists; the JSON form stays the choice (one argv element, every field named)
      return this.outcome(["say", sayJson(req)], assertSayResult);
    }
    const args = ["say", req.template, req.subject];
    for (const k of Object.keys(req.fields ?? {}).sort()) args.push(`${k}=${(req.fields ?? {})[k] ?? ""}`);
    if (req.as !== undefined) args.push("--as", req.as);
    if (req.scope !== undefined) args.push("--scope", req.scope);
    if (req.expectHead !== undefined) args.push("--expect-head", req.expectHead);
    // SPEC §8.5 (cockpit v0.5.5): the template, its revision and its predicate the dialog showed
    if (req.expectTemplate !== undefined) args.push("--expect-template", req.expectTemplate);
    if (req.expectRevision !== undefined) args.push("--expect-revision", req.expectRevision);
    if (req.expectPredicate !== undefined) args.push("--expect-predicate", req.expectPredicate);
    args.push("--json");
    return this.outcome(args, assertSayResult);
  }

  /**
   * `cockpit say --batch -` (SPEC §8.9): one say request as JSON per line on stdin, one JSON document answered
   * ({claims: [...], pending?}); a refusal (exit 2, the same JSON shape as any) names the claim and nothing is written.
   * Every claim passes the local checks of a say first. An answer that cannot be read is an unknown outcome: it throws.
   */
  async sayBatch(reqs: readonly SayRequest[], opts?: SayBatchOptions): Promise<Outcome<SayBatchResult>> {
    if (reqs.length === 0) return bad("a batch needs at least one claim");
    for (const [i, r] of reqs.entries()) {
      const why = checkSay(r);
      if (why) return bad(`claim ${i + 1}: ${why}`);
    }
    // a cockpit older than v0.5.10 would read '--batch' as a template: nothing is sent, the caller says one by one
    if (!(await this.batchSupported())) return { ok: false, refusal: { code: BATCH_UNSUPPORTED, reason: "this cockpit has no say --batch (before v0.5.10): the claims are said one by one" } };
    // --unless-said only where the cockpit has it (v0.5.26): an older one reads the flag as a usage error, an unknown outcome
    const unless = opts?.unlessSaid === true && (await this.unlessSaidSupported());
    return this.stamped(await this.sayBatchSent(reqs, unless));
  }

  /** Whether this cockpit has `say --unless-said`: asked once, from `version --json` (its feature word, else the release v0.5.26). */
  private unlessSaidKnown?: Promise<boolean>;
  private unlessSaidSupported(): Promise<boolean> {
    this.unlessSaidKnown ??= this.readVersion().then(
      (v) => cockpitHasUnlessSaid(v.facts),
      () => false,
    );
    return this.unlessSaidKnown;
  }

  private async sayBatchSent(reqs: readonly SayRequest[], unlessSaid = false): Promise<Outcome<SayBatchResult>> {
    const r = await this.run(["say", "--batch", "-", ...(unlessSaid ? ["--unless-said"] : [])], false, reqs.map(sayJson).join("\n") + "\n");
    if (r.code === 2) return { ok: false, refusal: parseRefusal(r) };
    if (r.code !== 0) throw new TransportError(firstLine(r.stderr) || `say --batch: exit ${String(r.code)}`, r.code, r.stderr);
    let parsed: unknown;
    try {
      parsed = JSON.parse(r.stdout);
    } catch {
      throw new TransportError("say --batch: the answer is not JSON", r.code, r.stderr);
    }
    return { ok: true, value: { ...assertSayBatchResult(parsed, reqs.length), ...(unlessSaid ? { unlessSaid: true as const } : {}) } };
  }

  ask(req: AskRequest): Promise<Outcome<AskResult>> {
    const why = checkAsk(req);
    if (why) return bad(why);
    return this.withGraphs(req, (r) => this.outcome(["ask", JSON.stringify(dropUndefined(r))], assertAskResult));
  }

  /** The cockpit did not take `graphs` on an ask (it is older than kton-cockpit #386): asked again wide, and no more narrowed asks are sent. */
  protected graphsUnsupported = false;

  /**
   * An ask narrowed to scopes (`graphs`). A cockpit that does not know the field refuses it as an unknown field (the JSON
   * argument form, or serve's params): the ask is made again without it, so a narrow view reads wide there, never refused,
   * never empty; that is remembered, and later narrowed asks go out wide at once. A name that is no scope is the cockpit's
   * own refusal and passes through.
   */
  protected async withGraphs(req: AskRequest, send: (r: AskRequest) => Promise<Outcome<AskResult>>): Promise<Outcome<AskResult>> {
    const { graphs, ...wide } = req;
    const names = (graphs ?? []).filter((g) => g !== "");
    if (names.length === 0 || this.graphsUnsupported) return send(wide);
    // an unknown field (the JSON argument, serve's params), or a cockpit from before plain asks could narrow (v0.5.12-v0.5.19:
    // an `argument` "graphs narrows a query run: ask with reproducible")
    const unknown = (why: string) => /unknown field[^\n]*graphs|graphs[^\n]*unknown field|graphs narrows a query run/i.test(why);
    try {
      const out = await send({ ...wide, graphs: names });
      if (!out.ok && unknown(out.refusal.reason)) {
        this.graphsUnsupported = true;
        return send(wide);
      }
      return out;
    } catch (e) {
      if (e instanceof TransportError && unknown(`${e.message} ${e.stderr}`)) {
        this.graphsUnsupported = true;
        return send(wide);
      }
      throw e;
    }
  }

  publish(req: PublishRequest): Promise<Outcome<PublishResult>> {
    return this.outcome(["publish", JSON.stringify(dropUndefined(req))], assertPublishResult);
  }

  async workflowRun(req: WorkflowRunRequest): Promise<Outcome<Readonly<Record<string, unknown>>>> {
    if (!NAME.test(req.workflow)) return bad(`workflow ${JSON.stringify(req.workflow)} is not a name`);
    const args = ["workflow", "run", req.workflow];
    if (req.check) args.push("--check");
    // the origin goes to a cockpit that reports runs: an older one would refuse the flag
    if (req.origin && (await this.runsAvailable())) args.push("--origin", JSON.stringify(req.origin));
    for (const [k, v] of Object.entries(req.bind)) {
      if (!/^[A-Za-z_][A-Za-z0-9_-]*$/.test(k)) {
        return Promise.resolve({ ok: false, refusal: { code: "argument", reason: `hole name ${JSON.stringify(k)} is not a name` } });
      }
      args.push("--bind", `${k}=${v}`);
    }
    args.push("--json");
    return this.outcome(args, (v) => assertObject(v, "workflow run"));
  }

  /** Whether `version --json` lists the feature `runs`; a version that cannot be read is "no". */
  async runsAvailable(): Promise<boolean> {
    try {
      return cockpitHasRuns((await this.readVersion()).facts);
    } catch {
      return false;
    }
  }

  async runList(req: { readonly origin?: Readonly<Record<string, unknown>>; readonly limit?: number } = {}): Promise<Outcome<RunRecord[]>> {
    if (!(await this.runsAvailable())) return RUNS_REFUSED;
    const args = ["workflow", "runs"];
    if (req.origin) args.push("--origin", JSON.stringify(req.origin));
    if (req.limit !== undefined) args.push("--limit", String(Math.max(1, Math.trunc(req.limit))));
    args.push("--json");
    return this.outcome(args, parseRunList);
  }

  async runStatus(id: string): Promise<Outcome<RunRecord>> {
    if (!(await this.runsAvailable())) return RUNS_REFUSED;
    if (!/^[A-Za-z0-9][A-Za-z0-9._-]*$/.test(id)) return bad(`${JSON.stringify(id)} is not a run id`);
    return this.outcome(["workflow", "status", id, "--json"], parseRunOne);
  }

  install(req: InstallRequest, confirmation: OperatorConfirmation | undefined): Promise<Outcome<Readonly<Record<string, unknown>>>> {
    if (!(confirmation instanceof OperatorConfirmation)) {
      return Promise.resolve({
        ok: false,
        refusal: { code: "operator.unconfirmed", reason: "install is an operator command: a person confirms it in the window" },
      });
    }
    if (req.packageDir === "" || req.packageDir.startsWith("-")) return bad("a package folder must not start with '-'");
    const args = ["install", req.packageDir];
    if (req.allow) args.push("--allow");
    args.push("--json");
    return this.outcome(args, (v) => assertObject(v, "install"));
  }

  /** `cockpit ui list --json` (v0.5.4): packages, admission, refusals, ui entries, blocks, compositions, members. */
  uiList(): Promise<Outcome<UiListing>> {
    return this.outcome(["ui", "list", "--json"], assertUiListing);
  }

  /**
   * `cockpit ui cat <package> <sha256:hash>` (v0.5.4): one member's bytes of a usable package, from stdout. The
   * caller checks them against the hash again; the shell reads no package folder itself (C1.5).
   */
  async uiCat(pkg: string, hash: string): Promise<Uint8Array> {
    if (!/^sha256:[0-9a-f]{64}$/.test(hash)) throw new TransportError(`${JSON.stringify(hash)} is not sha256:<hex>`, 0, "");
    if (pkg === "" || pkg.startsWith("-")) throw new TransportError(`${JSON.stringify(pkg)} is not a package`, 0, "");
    const r = await this.run(["ui", "cat", pkg, hash], true);
    if (r.code === 2) {
      // v0.5.4: ui.package = the package is not usable here (not admitted, failing its check, not installed);
      // ui.member = the package has no member with that hash
      const why = parseRefusal(r);
      const what = why.code === "ui.package" ? `package ${pkg} is not usable here (not admitted, failing its check or not installed)` : why.code === "ui.member" ? `package ${pkg} has no member ${hash}` : "refused";
      throw new TransportError(`ui cat: ${what}: ${why.reason}`, 2, r.stderr);
    }
    if (r.code !== 0) throw new TransportError(firstLine(r.stderr) || `ui cat: exit ${String(r.code)}`, r.code, r.stderr);
    return r.bytes ?? new Uint8Array();
  }

  /**
   * `cockpit ui cat <package> <sha256:hash>... --json`: {members: [{hash, bytes}]}, bytes base64 (standard), in the
   * order asked; one process for all of them. Every hash is read before anything is written: one that is no member
   * refuses the whole call.
   */
  async uiCatMany(pkg: string, hashes: readonly string[]): Promise<Map<string, Uint8Array>> {
    checkCatMany(pkg, hashes);
    const r = await this.run(["ui", "cat", pkg, ...hashes, "--json"]);
    if (r.code === 2) throw catRefusal(pkg, parseRefusal(r), r.stderr, hashes.length === 1 ? hashes[0] : undefined);
    if (r.code !== 0) throw new TransportError(firstLine(r.stderr) || `ui cat: exit ${String(r.code)}`, r.code, r.stderr);
    let parsed: unknown;
    try {
      parsed = JSON.parse(r.stdout);
    } catch {
      throw new TransportError("ui cat: the answer is not JSON", r.code, r.stderr);
    }
    return decodeMembers(parsed, hashes);
  }

  /**
   * graph@1's data: `cockpit show --json` (v0.5.3), the snapshot a viewer fetches: every record with the ring to
   * verify them (union, keys, names) and the admitted packages' build keys, labelled ({keyid: {key, packages:
   * [{package, id, dir}]}}: a label, never trust). Shape-checked; packages is passed on unchanged.
   */
  graph(): Promise<Outcome<{ records: unknown[]; keys: Record<string, unknown>; names: Record<string, unknown>; packages: Record<string, unknown> }>> {
    return this.outcome(["show", "--json"], checkShow);
  }

  /** The setup listings, read only: `federation list`, `trust list`, `config`, `index status`, `index registries`, each `--json`. */
  federationList(): Promise<Outcome<SourceStatus[]>> {
    return this.outcome(["federation", "list", "--json"], parseFederation);
  }
  /**
   * `federation pull [name]` (see src/transport/pull.ts for what it prints). The exit code is non-zero when one source failed, though the others were pulled: the printed
   * lines are the result, and a refusal only when no source is named in them (no source to pull, a config that cannot be read).
   */
  async federationPull(name?: string): Promise<Outcome<PullResult>> {
    // a cockpit with the feature federation.pull prints one JSON array (one entry per source, a failed one with its error); an older one prints text
    const json = await this.federationPullJson();
    const r = await this.run(["federation", "pull", ...(name ? [name] : []), ...(json ? ["--json"] : [])]);
    const parsed = (json ? parsePullJson(r.stdout) : undefined) ?? parsePull(r.stdout, r.stderr);
    if (r.code === 0 || parsed.failed.length > 0) return { ok: true, value: parsed };
    const reason = (r.stderr.trim() || parsed.lines.join("; ") || `exit ${r.code}`).split("\n")[0] as string;
    return { ok: false, refusal: { code: "federation.pull", reason } };
  }
  private pullJsonKnown: Promise<boolean> | undefined;
  /** Whether `version --json` lists the feature federation.pull (read once); a version that cannot be read is "no". */
  protected federationPullJson(): Promise<boolean> {
    this.pullJsonKnown ??= this.readVersion().then(
      (v) => cockpitHasFederationPull(v.facts),
      () => false,
    );
    return this.pullJsonKnown;
  }
  private sessionOpenKnown: Promise<boolean> | undefined;
  /** Whether this cockpit lists the feature word session.open (asked once). */
  sessionOpenAvailable(): Promise<boolean> {
    // a module cannot add a feature word yet (cockpit-runtime 11.12.): the word, else the line "cockpit session open" in `session help`
    this.sessionOpenKnown ??= this.readVersion().then(
      async (v) => cockpitHasSessionOpen(v.facts) || sessionHelpHasOpen((await this.run(["session", "help"]).catch(() => ({ stdout: "", stderr: "" }))) as { stdout: string; stderr: string }),
      () => false,
    );
    return this.sessionOpenKnown;
  }
  private attachKnown: Promise<boolean> | undefined;
  /**
   * Whether this cockpit's session module has `session attach` (asked once): a click on a session row attaches. The feature words
   * session.attach or session.open say so (attach is older than open in the module), else the line "attach" in `session help`.
   */
  sessionAttachAvailable(): Promise<boolean> {
    this.attachKnown ??= this.readVersion().then(
      (v) => cockpitHasSessionAttach(v.facts),
      () => false,
    ).then(async (yes) => yes || sessionHelpHasAttach((await this.run(["session", "help"]).catch(() => ({ stdout: "", stderr: "" }))) as { stdout: string; stderr: string }));
    return this.attachKnown;
  }
  private machinesKnown: Promise<boolean> | undefined;
  /** Whether this cockpit lists the feature word MACHINES_WORD (asked once); a version that cannot be read: no. */
  sessionMachinesAvailable(): Promise<boolean> {
    this.machinesKnown ??= this.readVersion().then(
      (v) => cockpitHasSessionMachines(v.facts),
      () => false,
    );
    return this.machinesKnown;
  }
  private openRequestKnown: Promise<boolean> | undefined;
  /** Whether this cockpit lists the feature word OPEN_REQUEST_WORD (asked once); a version that cannot be read: no. */
  sessionOpenRequestAvailable(): Promise<boolean> {
    this.openRequestKnown ??= this.readVersion().then(
      (v) => cockpitHasOpenRequest(v.facts),
      () => false,
    );
    return this.openRequestKnown;
  }
  /** Run an open-request line: only with the word; a failing exit (ssh's 255 too) is a refusal with the module's reason. */
  private async openRequestRun(args: readonly string[], env?: Readonly<Record<string, string>>): Promise<{ ok: true; stdout: string } | { ok: false; refusal: { code: string; reason: string } }> {
    if (!(await this.sessionOpenRequestAvailable())) return { ok: false, refusal: { code: OPEN_REQUEST_UNAVAILABLE, reason: "this cockpit cannot ask another machine to open a conversation (no feature session.open-request)" } };
    const r = await this.run(["session", "open-request", ...args], false, undefined, env);
    if (r.code === 0) return { ok: true, stdout: r.stdout };
    return { ok: false, refusal: sessionRefusal(r.stderr) ?? { code: "session.open-request", reason: firstLine(r.stderr) || `exit ${String(r.code)}` } };
  }
  async sessionOpenRequest(name: string, machine: string, env?: Readonly<Record<string, string>>): Promise<Outcome<unknown>> {
    const r = await this.openRequestRun([name, "--machine", machine], env);
    return r.ok ? { ok: true, value: {} } : r;
  }
  async sessionOpenRequestClaim(dir: string, env?: Readonly<Record<string, string>>): Promise<Outcome<OpenClaim | undefined>> {
    const r = await this.openRequestRun(["--claim", "--dir", dir, "--json"], env);
    if (!r.ok) return r;
    const c = parseOpenClaim(r.stdout);
    return typeof c === "string" ? { ok: false, refusal: { code: "session.open-request", reason: c } } : { ok: true, value: c };
  }
  private takeRefreshKnown: Promise<boolean> | undefined;
  /**
   * Whether this cockpit lists the feature word session.take-refresh (asked once). A version that cannot be read throws and is asked
   * again: taken for a no, every session of this window would open under a take that never lapses.
   */
  sessionTakeRefreshAvailable(): Promise<boolean> {
    this.takeRefreshKnown ??= this.readVersion().then(
      (v) => cockpitHasTakeRefresh(v.facts),
      (e: unknown) => {
        this.takeRefreshKnown = undefined;
        throw e;
      },
    );
    return this.takeRefreshKnown;
  }
  private takeConversationKnown: Promise<boolean> | undefined;
  /** Whether this cockpit lists the feature word session.take-conversation (asked once); a version that cannot be read: no. */
  sessionTakeConversationAvailable(): Promise<boolean> {
    this.takeConversationKnown ??= this.readVersion().then(
      (v) => cockpitHasTakeConversation(v.facts),
      () => false,
    );
    return this.takeConversationKnown;
  }
  /** `--conversation` when asked for and the module lists it; an older module refuses the flag, so it is never sent there. */
  private async conversationFlag(conversation: boolean | undefined): Promise<string[]> {
    return conversation && (await this.sessionTakeConversationAvailable()) ? ["--conversation"] : [];
  }
  private async sessionCall<T>(args: readonly string[], check: (v: unknown) => T, silent?: { readonly value: T }): Promise<Outcome<T>> {
    if (!(await this.sessionOpenAvailable())) return { ok: false, refusal: { code: SESSION_OPEN_UNAVAILABLE, reason: "this cockpit cannot open a session in a tab (no feature session.open)" } };
    try {
      return await this.outcome(["session", ...args], check, silent);
    } catch (e) {
      // the module says no as an error (exit 1, "cockpit: session.busy: <reason>" on stderr), not as a refusal (exit 2)
      const r = e instanceof TransportError ? sessionRefusal(e.stderr) : undefined;
      if (r) return { ok: false, refusal: r };
      throw e;
    }
  }
  async sessionTake(node: string, as: string, conversation?: boolean): Promise<Outcome<unknown>> {
    return this.sessionCall(["take", node, "--as", as, ...(await this.conversationFlag(conversation))], (v) => v);
  }
  /** `session take <node> --as <who> --refresh --ttl <s>` (--as before --refresh, as a take's words): only with the feature session.take-refresh, else nothing is sent. */
  async sessionTakeRefresh(node: string, as: string, ttl: number, conversation?: boolean): Promise<Outcome<unknown>> {
    if (!(await this.sessionTakeRefreshAvailable())) return { ok: false, refusal: { code: SESSION_OPEN_UNAVAILABLE, reason: "this cockpit cannot refresh a take (no feature session.take-refresh)" } };
    return this.sessionCall(["take", node, "--as", as, "--refresh", "--ttl", String(ttl), ...(await this.conversationFlag(conversation))], (v) => v);
  }
  sessionOpen(name: string): Promise<Outcome<SessionOpened>> {
    return this.sessionCall(["open", name], parseSessionOpened);
  }
  sessionHandover(name: string, waitPid?: number): Promise<Outcome<unknown>> {
    // the module prints nothing when tmux took the session back (kton-review #628): that is done
    return this.sessionCall(["handover", name, ...(waitPid !== undefined ? ["--wait-pid", String(waitPid)] : [])], (v) => v, { value: {} });
  }
  sessionRelease(node: string): Promise<Outcome<unknown>> {
    return this.sessionCall(["release", node], (v) => v);
  }
  sessionWakes(): Promise<Outcome<WakeState[]>> {
    return this.outcome(["session", "wakes"], parseWakes);
  }
  /** `cockpit session tree` (JSON). A cockpit that does not know the command is "no tree": the refusal SESSION_TREE_UNAVAILABLE. */
  async sessionTree(): Promise<Outcome<SessionTree>> {
    const r = await this.run(["session", "tree"]);
    if (r.code === 0) {
      try {
        return { ok: true, value: parseSessionTree(JSON.parse(r.stdout)) };
      } catch (e) {
        throw new TransportError(`session tree: ${(e as Error).message}`, r.code, r.stderr);
      }
    }
    const noTree = { ok: false as const, refusal: { code: SESSION_TREE_UNAVAILABLE, reason: "this cockpit has no session tree" } };
    // a cockpit whose session module has no tree says so (exit 1); one without the module prints its usage (exit 2, no JSON)
    if (/the session module has no command "tree"|unknown (sub)?command|no such command/i.test(r.stderr)) return noTree;
    if (r.code === 2) {
      const refusal = parseRefusal(r);
      if (refusal.code === "module.absent" || (refusal.code === "refused" && /^usage:/m.test(r.stderr))) return noTree;
      return { ok: false, refusal };
    }
    throw new TransportError(firstLine(r.stderr) || `session tree: exit ${String(r.code)}`, r.code, r.stderr);
  }
  trustList(): Promise<Outcome<Tier[]>> {
    return this.outcome(["trust", "list", "--json"], parseTiers);
  }
  configGet(): Promise<Outcome<ConfigShown>> {
    return this.outcome(["config", "--json"], parseConfigShown);
  }
  indexStatus(): Promise<Outcome<IndexStatus>> {
    return this.outcome(["index", "status", "--json"], parseIndexStatus);
  }
  indexRegistries(): Promise<Outcome<IndexRegistries>> {
    return this.outcome(["index", "registries", "--json"], parseIndexRegistries);
  }

  /** `cockpit workflow list --json`: the workflow names (stdio has no method for it: the command line answers). */
  protected workflows(): Promise<Outcome<string[]>> {
    return this.outcome(["workflow", "list", "--json"], parseWorkflowNames);
  }

  /** The templates this checkout's cockpit allows, with their fields (`cockpit say --json`, v0.5.0). */
  templates(): Promise<Outcome<TemplateInfo[]>> {
    return this.outcome(["say", "--json"], parseTemplates);
  }

  /** Templates, queries and workflows. A folder whose packages bring no workflows refuses `workflow list` (query.unknown): it has none, and keeps the rest. */
  async list(): Promise<Outcome<Listing>> {
    const t = await this.templates();
    if (!t.ok) return t;
    const q = await this.queries();
    if (!q.ok) return q;
    const wf = await this.workflows();
    if (!wf.ok && wf.refusal.code !== "query.unknown") return wf;
    return { ok: true, value: { templates: t.value, queries: q.value, workflows: wf.ok ? wf.value : [] } };
  }

  /** `cockpit ask --json`: the named queries offered here. */
  protected queries(): Promise<Outcome<QueryInfo[]>> {
    return this.outcome(["ask", "--json"], parseQueries);
  }

  async doctor(): Promise<DoctorReport> {
    const r = await this.run(["doctor", "--json"]);
    if (r.code !== 0 && r.code !== 3) {
      throw new TransportError(firstLine(r.stderr) || `doctor exit ${String(r.code)}`, r.code, r.stderr);
    }
    try {
      return assertDoctorReport(JSON.parse(r.stdout));
    } catch (e) {
      throw new TransportError(`doctor: ${(e as Error).message}`, r.code, r.stderr);
    }
  }

  /**
   * `cockpit identity [--as NAME] --json` (cockpit #410). Exit 0 and 3 both carry the answer (3: it ran and a fact does not
   * hold: `verified: false`); exit 2 is a refusal (`verb.disabled` when verbs.identity is off). A cockpit whose version
   * features do not list `identity` is not asked: IDENTITY_UNAVAILABLE.
   */
  async identity(req: { readonly as?: string }): Promise<Outcome<IdentityResult>> {
    let offered = false;
    try {
      offered = cockpitHasIdentity((await this.readVersion()).facts);
    } catch {
      /* the version could not be read: not offered */
    }
    if (!offered) return { ok: false, refusal: { code: IDENTITY_UNAVAILABLE, reason: "this cockpit has no identity verb" } };
    if (req.as !== undefined && (req.as === "" || req.as.startsWith("-"))) return bad(`${JSON.stringify(req.as)} is not a key name`);
    const r = await this.run(["identity", ...(req.as ? ["--as", req.as] : []), "--json"]);
    if (r.code === 2) return { ok: false, refusal: parseRefusal(r) };
    if (r.code !== 0 && r.code !== 3) throw new TransportError(firstLine(r.stderr) || `identity exit ${String(r.code)}`, r.code, r.stderr);
    try {
      return { ok: true, value: assertIdentityResult(JSON.parse(r.stdout)) };
    } catch (e) {
      throw new TransportError(`identity: ${(e as Error).message}`, r.code, r.stderr);
    }
  }

  async version(): Promise<Outcome<{ readonly text: string }>> {
    return { ok: true, value: { text: (await this.readVersion()).text } };
  }

  /**
   * `version --json` (since v0.5.0): {cockpit, revision, modified, go, kernels} and, from cockpit #287, `features`. `text` is
   * what the window shows ("cockpit <version> <revision>"); `facts` is what the shell decides by, the cockpit's own version
   * and its feature list as JSON (cockpitFeatures, cockpitReportsStored, cockpitHasBatch read it): a build from main has no
   * release number, so only its feature list says what it can do.
   */
  protected async readVersion(): Promise<{ readonly text: string; readonly facts: string }> {
    const r = await this.run(["version", "--json"]);
    if (r.code !== 0) throw new TransportError(firstLine(r.stderr) || "version failed", r.code, r.stderr);
    let v: { cockpit?: unknown; revision?: unknown; features?: unknown };
    try {
      v = JSON.parse(r.stdout) as typeof v;
    } catch {
      throw new TransportError("version: the answer is not JSON", r.code, r.stderr);
    }
    if (typeof v.cockpit !== "string") throw new TransportError("version: no cockpit field", r.code, r.stderr);
    const rev = typeof v.revision === "string" && v.revision ? ` ${v.revision.slice(0, 12)}` : "";
    const features = Array.isArray(v.features) ? v.features.filter((f): f is string => typeof f === "string") : undefined;
    return { text: `cockpit ${v.cockpit}${rev}`, facts: JSON.stringify({ cockpit: v.cockpit, ...(features ? { features } : {}) }) };
  }
}

const NAME = /^[A-Za-z][A-Za-z0-9_.-]*$/;
/** a name, or <package>/<name> as the cockpit offers a name two sources bring (v0.5.3, per-package vocabulary) */
const QNAME = /^([A-Za-z][A-Za-z0-9_.-]*\/)?[A-Za-z][A-Za-z0-9_.-]*$/;
const SHA = /^sha256:[0-9a-f]{64}$/;
/** Queries whose ref is a record or content hash (cockpit/ask.go). */
const LINEAGE: ReadonlySet<string> = new Set(["record", "producer", "uses", "lineage", "reproductions", "about"]);

/**
 * The local checks of a say, before any cockpit is asked (both transports, kton-cockpit on #196): a sha256 subject
 * (never a path), names for the template, fields, `as` and scope, sha256 expectations, an IRI predicate.
 * The reason, or undefined when the request may go.
 */
export function checkSay(req: SayRequest): string | undefined {
  if (!QNAME.test(req.template)) return `template ${JSON.stringify(req.template)} is not a name`;
  if (!SHA.test(req.subject) && !IRI_SUBJECT.test(req.subject)) return "say takes a sha256 id or an http(s) IRI as its subject, never a path";
  for (const k of Object.keys(req.fields ?? {})) if (!NAME.test(k)) return `field ${JSON.stringify(k)} is not a name`;
  if (req.as !== undefined && !NAME.test(req.as)) return "as is not a key name";
  if (req.scope !== undefined && !NAME.test(req.scope)) return `scope ${JSON.stringify(req.scope)} is not a name`;
  if (req.expectHead !== undefined && !SHA.test(req.expectHead)) return "expectHead is not a sha256 id";
  if (req.expectTemplate !== undefined && !SHA.test(req.expectTemplate)) return "expectTemplate is not a sha256 hash";
  if (req.expectRevision !== undefined && !SHA.test(req.expectRevision)) return "expectRevision is not a sha256 id";
  if (req.expectPredicate !== undefined && !/^https?:\/\/[^\s"'<>\\]+$/.test(req.expectPredicate)) return "expectPredicate is not an IRI";
  return undefined;
}

/** The local check of an ask: a lineage query takes a sha256 id as its ref, never a path. */
export function checkAsk(req: AskRequest): string | undefined {
  if (LINEAGE.has(req.query) && (req.ref === undefined || !SHA.test(req.ref))) return `ask ${req.query} takes a sha256 id, never a path`;
  return undefined;
}

export function bad(reason: string): Promise<{ ok: false; refusal: Refusal }> {
  return Promise.resolve({ ok: false, refusal: { code: "argument", reason } });
}

/** One say request as the cockpit's JSON form (`say '{...}'`, and one line of `say --batch`). */
export function sayJson(req: SayRequest): string {
  return JSON.stringify({ template: req.template, subject: req.subject, fields: req.fields ?? {}, ...(req.as !== undefined ? { as: req.as } : {}), ...(req.scope !== undefined ? { scope: req.scope } : {}), ...(req.expectHead !== undefined ? { expectHead: req.expectHead } : {}), ...(req.expectTemplate ? { expectTemplate: req.expectTemplate } : {}), ...(req.expectRevision ? { expectRevision: req.expectRevision } : {}), ...(req.expectPredicate ? { expectPredicate: req.expectPredicate } : {}) });
}

const RUNS_REFUSED = { ok: false as const, refusal: { code: RUNS_UNAVAILABLE, reason: "this cockpit does not report runs" } };
/** `{runs: [...]}` as `run/list` and `workflow runs --json` answer it: rows that name no id or state are left out. */
export function parseRunList(v: unknown): RunRecord[] {
  const rows = (v as { runs?: unknown } | null)?.runs;
  if (!Array.isArray(rows)) throw new Error("the answer has no runs list");
  return rows.map(parseRunRecord).filter((r): r is RunRecord => r !== undefined);
}
export function parseRunOne(v: unknown): RunRecord {
  const r = parseRunRecord(v);
  if (!r) throw new Error("the answer is no run");
  return r;
}

/** Whether the cockpit lists the identity verb among its features (cockpit #410): a cockpit without a feature list has none. */
export function cockpitHasIdentity(text: string): boolean {
  return cockpitFeatures(text)?.includes("identity") ?? false;
}

/** "cockpit v0.5.9 abc" -> false; v0.5.10 and later, or a build whose version is not a release number -> true. */
export function cockpitHasBatch(text: string): boolean {
  const f = cockpitFeatures(text); // the cockpit's own list (#287) is the answer when it sends one
  if (f) return f.includes("say.batch");
  const r = cockpitRelease(text); // the cockpit's own release, never a kernel's or a linked package's
  if (!r) return true;
  const [a, b, c] = r;
  return a > 0 || b > 5 || (b === 5 && c >= 10);
}

function parseRefusal(r: RunResult): Refusal {
  try {
    const ref = refusalOf(JSON.parse(r.stdout));
    if (ref) return ref;
  } catch {
    /* refusals before v0.5.0: reason on stderr */
  }
  return { code: "refused", reason: r.stderr.trim() || "the cockpit refused without a reason" };
}

function firstLine(s: string): string {
  return s.trim().split("\n")[0] ?? "";
}

function dropUndefined<T extends object>(o: T): T {
  return Object.fromEntries(Object.entries(o).filter(([, v]) => v !== undefined)) as T;
}

export function parseWorkflowNames(v: unknown): string[] {
  const arr = Array.isArray(v) ? v : Array.isArray((v as { workflows?: unknown }).workflows) ? (v as { workflows: unknown[] }).workflows : null;
  if (!arr) throw new TransportError("workflow list: expected a list", 0, "");
  return arr.map((w) => (typeof w === "string" ? w : String((w as { name?: unknown }).name ?? ""))).filter((n) => n !== "");
}

/** An optional list of strings of a template listing; anything else is not read (advisory fields). */
function strList(o: object, k: "signerRoles" | "scopes"): Partial<Record<typeof k, string[]>> {
  const v = (o as Record<string, unknown>)[k];
  return Array.isArray(v) && v.length > 0 && v.every((x) => typeof x === "string") ? { [k]: v as string[] } : {};
}

export function parseTemplates(v: unknown): TemplateInfo[] {
  const arr = Array.isArray(v) ? v : (v as { templates?: unknown }).templates;
  if (!Array.isArray(arr)) throw new TransportError("template listing: expected a list", 0, "");
  return arr.map((t) => {
    const o = t as Partial<TemplateInfo> & { about?: unknown };
    if (typeof o.name !== "string" || typeof o.fields !== "object" || o.fields === null || Array.isArray(o.fields)) {
      throw new TransportError("template listing: an entry has no name or fields", 0, "");
    }
    for (const [k, f] of Object.entries(o.fields)) {
      if (typeof f !== "object" || f === null || typeof (f as { type?: unknown }).type !== "string") throw new TransportError(`template listing: ${o.name}.${k} has no type`, 0, "");
    }
    return { name: o.name, fields: o.fields, ...(typeof o.about === "string" ? { target: o.about } : {}), ...(typeof o.package === "string" ? { package: o.package } : {}), ...(typeof o.predicate === "string" ? { predicate: o.predicate } : {}), ...(typeof (o as { answers?: unknown }).answers === "string" && (o as { answers: string }).answers ? { answers: (o as { answers: string }).answers } : {}), ...(typeof (o as { hash?: unknown }).hash === "string" && SHA.test((o as { hash: string }).hash) ? { hash: (o as { hash: string }).hash } : {}), ...(typeof (o as { revision?: unknown }).revision === "string" && SHA.test((o as { revision: string }).revision) ? { revision: (o as { revision: string }).revision } : {}), ...strList(o, "signerRoles"), ...strList(o, "scopes") };
  });
}

export function parseQueries(v: unknown): QueryInfo[] {
  const arr = Array.isArray(v) ? v : (v as { queries?: unknown }).queries;
  if (!Array.isArray(arr)) throw new TransportError("query listing: expected a list", 0, "");
  return arr.map((q) => {
    // `ask --json` names a package query's parameters `params` (v0.5.0, the shipped name).
    const o = q as { name?: unknown; params?: unknown; package?: unknown };
    if (typeof o.name !== "string") throw new TransportError("query listing: an entry has no name", 0, "");
    return { name: o.name, parameters: Array.isArray(o.params) ? o.params.map(String) : [], ...(typeof o.package === "string" ? { package: o.package } : {}) };
  });
}

/** `show --json`'s shape: the records, the ring and the admitted packages' build keys (a label, never trust). */
export function checkShow(v: unknown): { records: unknown[]; keys: Record<string, unknown>; names: Record<string, unknown>; packages: Record<string, unknown> } {
  const o = assertObject(v, "show") as Record<string, unknown>;
  if (!Array.isArray(o["union"])) throw new TransportError("show: union is not a list of records", 0, "");
  const keys = assertObject(o["keys"] ?? {}, "show keys") as Record<string, unknown>;
  const names = assertObject(o["names"] ?? {}, "show names") as Record<string, unknown>;
  const packages = assertObject(o["packages"] ?? {}, "show packages") as Record<string, unknown>;
  for (const [k, e] of Object.entries(packages)) {
    const pk = e as { key?: unknown; packages?: unknown };
    if (typeof pk !== "object" || pk === null || typeof pk.key !== "string" || !Array.isArray(pk.packages)) throw new TransportError(`show: packages.${k} is not {key, packages: [...]}`, 0, "");
  }
  return { records: o["union"] as unknown[], keys, names, packages };
}

/** The checks every ui cat call makes before anything runs. */
export function checkCatMany(pkg: string, hashes: readonly string[]): void {
  if (pkg === "" || pkg.startsWith("-")) throw new TransportError(`${JSON.stringify(pkg)} is not a package`, 0, "");
  if (hashes.length === 0) throw new TransportError("ui cat: no member hash", 0, "");
  for (const h of hashes) if (!/^sha256:[0-9a-f]{64}$/.test(h)) throw new TransportError(`${JSON.stringify(h)} is not sha256:<hex>`, 0, "");
}

/** A refused ui cat as an error that says what is wrong. */
export function catRefusal(pkg: string, why: { code: string; reason: string }, stderr: string, hash?: string): TransportError {
  const what = why.code === "ui.package" ? `package ${pkg} is not usable here (not admitted, failing its check or not installed)` : why.code === "ui.member" ? (hash ? `package ${pkg} has no member ${hash}` : `package ${pkg} has no such member`) : "refused";
  return new TransportError(`ui cat: ${what}: ${why.reason}`, 2, stderr);
}

/** The members of a `ui cat --json` answer ({members: [{hash, bytes}]}, base64) by hash; every hash asked must be in it. */
export function decodeMembers(v: unknown, hashes: readonly string[]): Map<string, Uint8Array> {
  const ms = (v as { members?: unknown } | null)?.members;
  if (!Array.isArray(ms)) throw new TransportError("ui cat: the answer has no members", 0, "");
  const out = new Map<string, Uint8Array>();
  for (const m of ms as Array<{ hash?: unknown; bytes?: unknown }>) {
    if (typeof m?.hash === "string" && typeof m.bytes === "string") out.set(m.hash, new Uint8Array(Buffer.from(m.bytes, "base64")));
  }
  for (const h of hashes) if (!out.has(h)) throw new TransportError(`ui cat: the answer has no bytes for ${h}`, 0, "");
  return out;
}

/** `session open`'s answer: {dir, id, program, args}; anything else is a TransportError (never a tab started on a guess). */
export function parseSessionOpened(v: unknown): SessionOpened {
  const o = v as Record<string, unknown> | null;
  const str = (k: string): string => {
    const x = o?.[k];
    if (typeof x !== "string" || x === "") throw new TransportError(`session open: ${k} is missing`, 0, "");
    return x;
  };
  const args = o?.["args"];
  if (!Array.isArray(args) || !args.every((a): a is string => typeof a === "string")) throw new TransportError("session open: args is not a list of strings", 0, "");
  const env = o?.["env"];
  if (env !== undefined && env !== null && (typeof env !== "object" || Array.isArray(env) || !Object.values(env).every((x) => typeof x === "string"))) throw new TransportError("session open: env is not a map of names to strings", 0, "");
  const vars = env && typeof env === "object" ? Object.fromEntries(Object.entries(env as Record<string, string>).filter(([k]) => /^[A-Za-z_][A-Za-z0-9_]*$/.test(k))) : {};
  return { dir: str("dir"), id: str("id"), program: str("program"), args, ...(Object.keys(vars).length ? { env: vars } : {}) };
}

/** The session module's no (an error line "cockpit: session.<code>: <reason>" on stderr) as a refusal; anything else is not one. */
export function sessionRefusal(stderr: string): { code: string; reason: string } | undefined {
  const m = /^(?:cockpit:\s*)?(session\.[a-z][a-z-]*):\s*(.*)$/m.exec(stderr);
  return m ? { code: m[1] ?? "", reason: (m[2] ?? "").trim() } : undefined;
}

/**
 * stdout of `session open-request --claim --dir D --json`: {session, dir, at} when a request was claimed; `{}`, `null` or nothing when
 * none was. Anything else is the reason it cannot be read (a string): never a guessed session.
 */
export function parseOpenClaim(stdout: string): OpenClaim | undefined | string {
  const t = stdout.trim();
  if (t === "") return undefined;
  let j: unknown;
  try {
    j = JSON.parse(t);
  } catch {
    return "the claim's answer is not JSON";
  }
  if (j === null) return undefined;
  if (typeof j !== "object" || Array.isArray(j)) return "the claim's answer is not an object";
  const o = j as Record<string, unknown>;
  if (Object.keys(o).length === 0) return undefined;
  const str = (k: string): string | undefined => (typeof o[k] === "string" && o[k] !== "" ? (o[k] as string) : undefined);
  const session = str("session");
  const dir = str("dir");
  if (!session || !dir) return `the claim's answer has no ${!session ? "session" : "dir"}`;
  return { session, dir, at: str("at") ?? "" };
}

/** `cockpit session help` lists the command attach (a line "cockpit session attach ..." or one starting with "attach"). */
export function sessionHelpHasAttach(r: { stdout: string; stderr: string }): boolean {
  return /^\s*(?:cockpit\s+session\s+)?attach\b/m.test(`${r.stdout}\n${r.stderr}`);
}

/** `cockpit session help` lists the command open: a line "cockpit session open ..." (or one starting with "open"), in its output or its usage on stderr. */
export function sessionHelpHasOpen(r: { stdout: string; stderr: string }): boolean {
  return /^\s*(?:cockpit\s+session\s+)?open\b/m.test(`${r.stdout}\n${r.stderr}`);
}
