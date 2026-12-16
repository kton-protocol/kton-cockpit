// The sign dialog model (contract C1.4; decision O1: a person key for decisions, an agent key for records).
//
// - The one path for every signature. It shows what `cockpit say` will actually sign: the control
//   and its template from the cockpit's listing, the subject, the field values. The meaning comes
//   from the control/template, never from labels an intent brings (review check 2).
// - Decisions sign with the person key and need the dialog every time: "I know I signed this now",
//   never one click. Records sign with the agent key and need no dialog per write.
// - The person key is reachable only with the dialog's consent for exactly this plan: sign() gates on
//   the KEY (keyRole "person"), not on the needsDialog label (review check 6).
// - Footer: a kton signature is not yet a QMS e-signature. Rules show as "not enforced" until the
//   cockpit's rule gate (ADR-013) exists.
// - The result returns the claim id (kton-mignon: to chain replaces).

import { createHash } from "node:crypto";
import type { Intent } from "./intents.js";
import type { WindowIdentity } from "./identity.js";
import { keyFor } from "./identity.js";
import { BATCH_UNSUPPORTED, TransportNotSent, type Outcome, type Refusal, type SayRequest, type TemplateInfo, type Transport } from "./transport/port.js";
import { checkSay } from "./transport/cli.js";

/** A control as the installed package declares it (ktonpkg controls/). */
export interface ControlInfo {
  readonly package: string;
  readonly name: string;
  readonly template: string;
  /** Fixed by the control, if it fixes one; otherwise a template field the person picks in the dialog. */
  readonly meaning?: string;
  /** O1: a decision (person key, dialog) or a record (agent key, no dialog). Declared by the package. */
  readonly kind: "decision" | "record";
  /** the control's title, shown in the dialog (and covered by the digest, as everything shown) */
  readonly title?: string;
  /** why this control's template is the one signed (e.g. the proposal's vocabulary), shown in the dialog and digested */
  readonly why?: string;
}

export const FOOTER = "A kton signature is not yet a QMS e-signature: every signature here is test-only.";
export const RULES_NOTE = "Rules shown for information: not enforced until the cockpit's rule gate exists.";

export interface SignPlan {
  readonly control: ControlInfo;
  readonly template: string;
  readonly subject: string;
  readonly fields: Readonly<Record<string, string>>;
  readonly meaning?: string;
  /** the scope the claim goes into (an area's or an entry's records scope), shown in the dialog; none: the registry's default */
  readonly scope?: string;
  /** the evidence the view session opened (offered for lookedAt): listed in the dialog before signing */
  readonly opened?: readonly string[];
  /** evidence picked from a run's artifacts (B12): per field a label (name · kind · run), the references joined to lookedAt, and notes. Shown in the dialog only: not signed, not in the digest. */
  readonly picked?: { readonly labels: Readonly<Record<string, string>>; readonly refs: readonly string[]; readonly notes: readonly string[]; /** the fields picked as a commit (pickCommit): checked under "Commit referenced" */ readonly commitFields?: readonly string[] };
  /** the commit a commit field holds and what the window can say of it (D25 Q2): shown in the dialog, never signed, not in the digest, never blocking */
  readonly commit?: import("./ui/commits.js").CommitLine;
  /** the ids found in the prose fields and what the window knows of each (D25): shown in the dialog under the text, never signed, not in the digest, never blocking */
  readonly references?: readonly import("./ui/refs.js").RefLine[];
  /** what the values were checked against before the dialog (option checkAgainst): shown in the dialog, digested */
  readonly checks?: { readonly query: string; readonly differs: readonly string[]; readonly values: readonly string[] };
  readonly as: string;
  readonly keyRole: "person" | "agent";
  readonly needsDialog: boolean;
  readonly footer: string;
  readonly rules: string;
  /** What the claim says (the template's predicate), when the listing names it. Shown in the dialog. */
  readonly predicate?: string;
  /** The field the control's meaning fixes (its value is the meaning), if the template has one; else the meaning is
   * the act's (the control's), shown as such and not a claim field (composition-format decision 4). */
  readonly meaningField?: string;
  /**
   * What say must still sign with (SPEC §8.5, cockpit v0.5.5): the template's hash and, for a package template, its
   * sealed revision, and its predicate, all as `say --json` listed them when the dialog was built. say refuses
   * template.changed otherwise. The digest covers them.
   */
  readonly expect: { readonly template?: string; readonly revision?: string; readonly predicate?: string };
  /** Hash of exactly what is shown; a dialog confirmation is bound to it. */
  readonly digest: string;
  /** What the digest covers (the shown object): a batch's digest covers the ordered array of these. */
  readonly shown: Readonly<Record<string, unknown>>;
}

/**
 * The field a control's meaning fixes: the template's `meaning` field, else the one field whose fixed values include
 * the meaning (a control meaning approved fixes a field whose values include approved, e.g. an outcome). Undefined: the meaning is the
 * act's, not a field of the claim.
 */
export function meaningField(control: Pick<ControlInfo, "meaning">, tpl: TemplateInfo): string | undefined {
  if (control.meaning === undefined) return undefined;
  if (tpl.fields["meaning"]) return "meaning";
  const carrying = meaningCarriers(control, tpl);
  return carrying.length === 1 ? carrying[0] : undefined;
}

/** The template's fields whose fixed values include the control's meaning (more than one: which it fixes is unclear). */
function meaningCarriers(control: Pick<ControlInfo, "meaning">, tpl: TemplateInfo): string[] {
  if (control.meaning === undefined || tpl.fields["meaning"]) return [];
  return Object.entries(tpl.fields).filter(([, f]) => f.values?.includes(control.meaning as string)).map(([k]) => k);
}

/** The template a control signs: its own package's (named <package>/<name> on a clash, cockpit v0.5.3), else by name. */
export function templateFor(control: Pick<ControlInfo, "package" | "template">, templates: readonly TemplateInfo[]): TemplateInfo | undefined {
  const mine = (t: TemplateInfo) => t.package === undefined || t.package === control.package;
  return templates.find((t) => t.name === `${control.package}/${control.template}` && mine(t)) ?? templates.find((t) => t.name === control.template && mine(t));
}

/** Build the plan from an intent. The intent supplies only `about` and field values (and the area's records scope). */
export function plan(
  intent: Extract<Intent, { kind: "sign" }> & { readonly scope?: string; readonly opened?: readonly string[]; readonly checks?: SignPlan["checks"]; readonly picked?: SignPlan["picked"] },
  control: ControlInfo,
  templates: readonly TemplateInfo[],
  identity: WindowIdentity,
): Outcome<SignPlan> {
  const tpl = templateFor(control, templates);
  if (!tpl) return refuse("template.not-allowed", `${control.package}/${control.name} signs ${control.template}, which is not installed here`);

  // what say must still sign with (SPEC §8.5): without the listing's hash (and a package template's revision) the
  // gap between the dialog and say is open, so nothing is signed (cockpit-runtime N1 on #187)
  if (!tpl.hash) return refuse("cockpit.version", `the cockpit lists no hash for the template ${tpl.name}: signing needs cockpit v0.5.5 or later (say --json with hash and revision), so that what the dialog shows is what is signed`);
  if (tpl.package !== undefined && !tpl.revision) return refuse("cockpit.version", `the cockpit lists no package revision for the template ${tpl.name}: signing needs cockpit v0.5.5 or later (say --json with hash and revision)`);
  const carriers = meaningCarriers(control, tpl);
  if (carriers.length > 1) return refuse("control.meaning", `${control.package}/${control.name} means ${control.meaning}, a value of several fields of ${tpl.name} (${carriers.join(", ")}): which one it fixes is not clear, so nothing is signed`);
  const fixed = meaningField(control, tpl);
  const fields: Record<string, string> = {};
  for (const [k, v] of Object.entries(intent.fields)) {
    if (k === "as") return refuse("argument", "an intent cannot set as");
    // the meaning shown is the meaning signed: a field the control's meaning fixes takes no other value
    if (k === fixed && v !== control.meaning) return refuse("argument", `${control.package}/${control.name} means ${control.meaning}: its ${k} is ${control.meaning}, not ${v}`);
    const f = tpl.fields[k];
    if (!f) return refuse("argument", `template ${tpl.name} has no field ${k}`);
    if (f.values && !f.values.includes(v)) return refuse("argument", `${k} must be one of ${f.values.join("|")}`);
    fields[k] = v;
  }
  // a meaning declared on the control (C3.4, ktonpkg v0.9.2) is signed in the field it fixes; with none, it is the
  // act's meaning (composition-format decision 4), shown as that and covered by the digest, never as a claim field
  if (fixed) fields[fixed] = control.meaning as string;
  for (const [k, f] of Object.entries(tpl.fields)) {
    if (f.required && fields[k] === undefined) return refuse("argument", `${k} is required by ${tpl.name}`);
  }

  const key = keyFor(identity, control.kind);
  // No fallback: a decision needs the person key, a record the agent key; a missing one is named.
  if (!key.keyName) return refuse("identity.key-missing", `this window has no ${key.role} key, so it cannot sign a ${control.kind}`);
  const meaning = control.meaning ?? fields["meaning"];
  const expect = { ...(tpl.hash ? { template: tpl.hash } : {}), ...(tpl.revision ? { revision: tpl.revision } : {}), ...(tpl.predicate ? { predicate: tpl.predicate } : {}) };
  const shown = { template: tpl.name, expect, subject: intent.about, fields, as: key.keyName, control: `${control.package}/${control.name}`, meaning: meaning ?? null, meaningField: fixed ?? null, scope: intent.scope ?? null, opened: intent.opened ?? [], ...(control.title ? { title: control.title } : {}), ...(control.why ? { why: control.why } : {}), ...(intent.checks ? { checks: intent.checks } : {}) };
  // canonical JSON (keys sorted at every level): a key list as JSON.stringify's replacer would also filter the nested
  // objects' keys, and leave expect.revision and expect.predicate out of the digest
  const digest = digestOf(shown, fields);
  return {
    ok: true,
    value: {
      control,
      template: tpl.name,
      ...(tpl.predicate !== undefined ? { predicate: tpl.predicate } : {}),
      ...(fixed ? { meaningField: fixed } : {}),
      expect,
      subject: intent.about,
      fields,
      ...(meaning !== undefined ? { meaning } : {}),
      ...(intent.scope !== undefined ? { scope: intent.scope } : {}),
      ...(intent.opened?.length ? { opened: [...intent.opened] } : {}),
      ...(intent.checks ? { checks: intent.checks } : {}),
      ...(intent.picked ? { picked: intent.picked } : {}),
      as: key.keyName,
      keyRole: key.role,
      needsDialog: control.kind === "decision",
      footer: FOOTER,
      rules: RULES_NOTE,
      digest,
      shown,
    },
  };
}

/** The digest a dialog confirmation is bound to: the shown object and the fields, as plan() makes it. */
function digestOf(shown: Readonly<Record<string, unknown>>, fields: Readonly<Record<string, string>>): string {
  return createHash("sha256").update(canonical(shown)).update(JSON.stringify(Object.entries(fields).sort())).digest("hex");
}

/**
 * What the sign dialog asks besides the confirmation: a note typed into the dialog itself (a decision's optional note, or
 * the answer of Answer differently), signed in `field`, a field of the plan's template. One step: the note is part of the
 * dialog the person confirms, never a box before it.
 */
export interface NoteAsk {
  /** the template field the note is signed in */
  readonly field: string;
  /** the label above the note field */
  readonly label: string;
  /** Sign stays disabled until the note has text (Answer differently: the answer is the note) */
  readonly required: boolean;
}

/**
 * The plan with the note the person typed into the dialog, signed in the note's field: the same plan otherwise, its shown
 * object and digest made again as plan() makes them, so the consent is bound to what is signed, the note included. An empty
 * note leaves the plan as it is; a note field the template does not have is refused.
 */
export function withNote(p: SignPlan, field: string, note: string, templates: readonly TemplateInfo[]): Outcome<SignPlan> {
  const text = note.trim();
  if (text === "") return { ok: true, value: p };
  const tpl = templateFor(p.control, templates);
  if (!tpl?.fields[field]) return refuse("argument", `template ${tpl?.name ?? p.template} has no field ${field}`);
  if (field === p.meaningField) return refuse("argument", `${field} is fixed by the control's meaning`);
  const fields = { ...p.fields, [field]: text };
  const shown = { ...p.shown, fields };
  return { ok: true, value: { ...p, fields, shown, digest: digestOf(shown, fields) } };
}

/** JSON with every object's keys sorted, at every level. */
function canonical(v: unknown): string {
  if (Array.isArray(v)) return `[${v.map(canonical).join(",")}]`;
  if (v && typeof v === "object") return `{${Object.keys(v).sort().map((k) => `${JSON.stringify(k)}:${canonical((v as Record<string, unknown>)[k])}`).join(",")}}`;
  return JSON.stringify(v ?? null);
}

/** Several plans signed behind one dialog: their ordered list and a digest over the ordered array of their shown objects. */
export interface BatchPlan {
  readonly plans: readonly SignPlan[];
  readonly digest: string;
}

/**
 * Plans for one dialog. Nothing is signed unless every plan is sound: an empty batch, a plan that does not pass the
 * cockpit's local say checks (the same ones a single say goes through), or two plans that say the same thing are refused,
 * naming the plan (1-based) and why. The digest is the canonical digest over the ordered array of the plans' shown objects:
 * the person's consent is bound to all of them, in this order.
 */
export function planBatch(plans: readonly SignPlan[]): Outcome<BatchPlan> {
  if (plans.length === 0) return refuse("batch.empty", "nothing to sign");
  const seen = new Map<string, number>();
  for (const [i, p] of plans.entries()) {
    const why = checkSay(sayRequestOf(p));
    if (why) return refuse("batch.check", `claim ${i + 1} of ${plans.length} (${p.subject}): ${why}`);
    const again = seen.get(p.digest);
    if (again !== undefined) return refuse("batch.duplicate", `claims ${again + 1} and ${i + 1} of ${plans.length} are the same (${p.subject}): signing both would say it twice`);
    seen.set(p.digest, i);
  }
  const digest = createHash("sha256").update("batch:").update(canonical(plans.map((p) => p.shown))).digest("hex");
  return { ok: true, value: { plans, digest } };
}

/** What say receives for a plan. */
export function sayRequestOf(p: SignPlan): SayRequest {
  return { template: p.template, subject: p.subject, fields: p.fields, as: p.as, ...(p.scope !== undefined ? { scope: p.scope } : {}), ...(p.expect.template ? { expectTemplate: p.expect.template } : {}), ...(p.expect.revision ? { expectRevision: p.expect.revision } : {}), ...(p.expect.predicate ? { expectPredicate: p.expect.predicate } : {}) };
}

/** The person pressed Sign in the dialog that showed exactly this plan. Bound to the plan's digest. */
export class DialogConsent {
  private static readonly mint = Symbol("consent");
  private constructor(
    readonly digest: string,
    token: symbol,
  ) {
    if (token !== DialogConsent.mint) throw new Error("consent comes from the dialog only");
  }
  static fromDialog(p: SignPlan): DialogConsent {
    return new DialogConsent(p.digest, DialogConsent.mint);
  }
  /** The person pressed Sign in the dialog that showed exactly these plans, in this order. */
  static fromBatchDialog(b: BatchPlan): DialogConsent {
    return new DialogConsent(b.digest, DialogConsent.mint);
  }
}

/**
 * Sign. A plan that signs with the person key (or is marked as needing the dialog) without the dialog's
 * consent for this very plan is refused before the cockpit is called.
 */
export async function sign(t: Transport, p: SignPlan, consent: DialogConsent | undefined): Promise<Outcome<{ readonly id: string; readonly kept?: import("./transport/port.js").SayResult["kept"]; readonly chain?: import("./transport/port.js").SayResult["chain"]; readonly pending?: { readonly code: string; readonly reason: string }; /** the cockpit refused after it stored the claim: signed, never say it again */ readonly afterStore?: StoredSay }>> {
  if (p.keyRole === "person" || p.needsDialog) {
    if (!(consent instanceof DialogConsent)) return refuse("dialog.required", "a decision is signed through the sign dialog, never in one click");
    if (consent.digest !== p.digest) return refuse("dialog.mismatch", "the dialog showed something else than what would be signed");
  }
  const out = await t.say(sayRequestOf(p));
  if (!out.ok) {
    const st = storeState(out.refusal);
    const id = st.kind === "stored" ? st.stored[0] : undefined;
    if (st.kind === "stored" && id !== undefined) return { ok: true, value: { id, afterStore: { code: out.refusal.code, reason: out.refusal.reason, waiting: st.waiting.includes(id) } } };
    return out;
  }
  return { ok: true, value: { id: out.value.claimId, ...(out.value.kept ? { kept: out.value.kept } : {}), ...(out.value.pending ? { pending: out.value.pending } : {}), ...(out.value.chain ? { chain: out.value.chain } : {}) } };
}

/** What a batch signed, and where it stopped (if it did). */
export interface BatchResult {
  /** the claims signed, in order (index: the plan's place in the batch, 0-based) */
  /** with unlessSaid asked for: whether the cockpit took it (false: it signs repeats, as before) */
  readonly skipRepeats?: boolean;
  readonly signed: ReadonlyArray<{ readonly index: number; readonly id: string; /** a repeat of a claim already said: not signed again, `id` is the claim in force */ readonly skipped?: true; readonly pending?: { readonly code: string; readonly reason: string }; /** stored, waiting for what it chains onto */ readonly waiting?: true; /** stored, chained onto a claim the store refused */ readonly hanging?: true }>;
  /** every claim signed was stored although the cockpit then refused (anchor, union, commit, confirm ...): signed, never said again */
  readonly afterStore?: { readonly code: string; readonly reason: string };
  /** the first plan that was not signed, and why; the plans after it were not tried */
  readonly stopped?: { readonly index: number; readonly code: string; readonly reason: string; /** the say may have reached the cockpit: whether it signed is for the registry to say */ readonly unknown: boolean; /** the whole batch was written in one say: all or none, so `index` is 0 and nothing before it was signed */ readonly whole?: boolean; /** the claims in `signed` were stored although this one was refused: they stay, and are not said again */ readonly afterStore?: true };
}

export interface BatchRetry {
  readonly attempts: number;
  readonly delayMs: number;
  readonly wait?: (ms: number) => Promise<void>;
  /** told before a retry after store.busy (nothing was signed by that say) */
  readonly onRetry?: (index: number, attempt: number, reason: string) => void;
}

/**
 * Sign every plan of a batch, in order, after one dialog. A person-key plan without the consent for exactly this batch is
 * refused before the cockpit is called (the key is only ever used through the dialog); every plan was checked in
 * planBatch, so a failure of one is the cockpit's (its refusal, a lost connection), and then the plans after it are not
 * signed. The first failure ends the run: those signed before it stay signed and are returned with it.
 */
/**
 * Refusal codes the cockpit (and this shell, before it calls) gives only before any claim is stored (cockpit/saybatch.go).
 * One list for every sign path (single say, per-claim fallback, one-write batch): any other refusal (store, anchor, union,
 * kernel, material, ...) can come after the claim was stored and committed locally, so it is "unknown whether signed".
 */
export const BEFORE_STORING: ReadonlySet<string> = new Set(["argument", "binding", "binding.branch-mismatch", "verb.disabled", "vocabulary", "scope.unknown", "scope.moved", "template.changed", BATCH_UNSUPPORTED, "store.busy", "dialog.required", "dialog.mismatch"]);

/** The one text for a refusal that may have come after the claim was stored. */
export function unknownSigned(reason: string): string {
  return `Unknown whether signed: ${reason}; read the registry before saying again`;
}

/**
 * What a say refusal tells about the store (cockpit v0.5.16, SPEC §6). `stored`: the claims named are in the registry, said
 * again they would be a duplicate or a fork. `clean`: nothing was written. `unknown`: it may have been.
 * The rule: stored fields present (any of stored, waiting, hanging, refused) are the cockpit's word; a cockpit that sends
 * them (the transport stamps `reportsStored`: version >= 0.5.16, or serve lists say/batch) and sent none wrote nothing;
 * an older cockpit sends none, so BEFORE_STORING decides as before. `claim.unconfirmed` is always stored, waiting.
 */
export type StoreState =
  | { readonly kind: "stored"; readonly stored: readonly string[]; readonly waiting: readonly string[]; readonly hanging: readonly string[]; /** 0-based positions the store refused */ readonly refused: readonly number[] }
  | { readonly kind: "clean" }
  | { readonly kind: "unknown" };

export function storeState(r: Refusal): StoreState {
  const fielded = r.stored !== undefined || r.waiting !== undefined || r.hanging !== undefined || r.refused !== undefined;
  const stored = r.stored ?? [];
  if (fielded || r.code === "claim.unconfirmed") {
    if (stored.length > 0) {
      const refused = (r.refused ?? "").split(/[\s,]+/).filter(Boolean).map((x) => Number(x) - 1).filter((n) => Number.isInteger(n) && n >= 0);
      const waiting = r.code === "claim.unconfirmed" && !r.waiting?.length ? stored : (r.waiting ?? []);
      return { kind: "stored", stored, waiting, hanging: r.hanging ?? [], refused };
    }
    // only refused positions named (the store refused every claim): nothing is stored; anything else without a stored id is not understood
    return (r.waiting?.length ?? 0) === 0 && (r.hanging?.length ?? 0) === 0 && r.code !== "claim.unconfirmed" ? { kind: "clean" } : { kind: "unknown" };
  }
  if (r.reportsStored === true) return { kind: "clean" };
  return BEFORE_STORING.has(r.code) ? { kind: "clean" } : { kind: "unknown" };
}

/** A say that the cockpit refused after storing it: signed, stored, never said again. */
export interface StoredSay {
  readonly code: string;
  readonly reason: string;
  readonly waiting: boolean;
}

export async function signBatch(t: Transport, b: BatchPlan, consent: DialogConsent | undefined, retry?: BatchRetry, opts?: { readonly unlessSaid?: boolean }): Promise<Outcome<BatchResult>> {
  if (b.plans.some((p) => p.keyRole === "person" || p.needsDialog)) {
    if (!(consent instanceof DialogConsent)) return refuse("dialog.required", "decisions are signed through the sign dialog, never in one click");
    if (consent.digest !== b.digest) return refuse("dialog.mismatch", "the dialog showed something else than what would be signed");
  }
  // checked again here: a batch is never signed on the strength of an earlier check alone
  const again = planBatch(b.plans);
  if (!again.ok) return again;
  if (again.value.digest !== b.digest) return refuse("dialog.mismatch", "the plans changed after the dialog showed them");
  const signed: Array<BatchResult["signed"][number]> = [];
  const wait = retry?.wait ?? ((ms: number) => new Promise<void>((r) => setTimeout(r, ms)));
  // One write when the transport offers it (SPEC §8.9: all or none, one commit): N says would be N registry writes, N
  // claim locks and N index rebuilds. A refusal signs nothing; an unknown outcome is never retried.
  if (t.sayBatch) {
    const reqs = b.plans.map(sayRequestOf);
    for (let attempt = 1; ; attempt++) {
      let out: Awaited<ReturnType<NonNullable<Transport["sayBatch"]>>>;
      try {
        out = await t.sayBatch(reqs, opts?.unlessSaid ? { unlessSaid: true } : undefined);
      } catch (e) {
        const notSent = e instanceof TransportNotSent;
        return { ok: true, value: { signed: [], stopped: { index: 0, code: notSent ? "not-sent" : "unknown", reason: e instanceof Error ? e.message : String(e), unknown: !notSent, whole: true } } };
      }
      if (out.ok) {
        const claims = out.value.claims;
        if (claims.length !== b.plans.length) return { ok: true, value: { signed: [], stopped: { index: 0, code: "unknown", reason: `the cockpit answered ${claims.length} claims for ${b.plans.length}`, unknown: true, whole: true } } };
        return { ok: true, value: { signed: claims.map((c, index) => { const pending = c.pending ?? out.value.pending; return { index, id: c.claimId, ...(pending ? { pending } : {}), ...(c.skipped ? { skipped: true as const } : {}) }; }), ...(opts?.unlessSaid ? { skipRepeats: out.value.unlessSaid === true } : {}) } };
      }
      if (out.refusal.code === BATCH_UNSUPPORTED) break; // nothing was sent: one by one, as before
      const st = storeState(out.refusal);
      if (st.kind === "stored") return { ok: true, value: storedBatch(b.plans.length, st, out.refusal) };
      if (out.refusal.code === "store.busy" && st.kind === "clean" && retry && attempt < retry.attempts) {
        retry.onRetry?.(0, attempt, out.refusal.reason);
        await wait(retry.delayMs);
        continue;
      }
      // only a refusal known to come before storing means "nothing signed"; any other (anchor, union, kernel, material,
      // store, ...) can come after claims were stored, so it is unknown and never said again
      const before = st.kind === "clean";
      return { ok: true, value: { signed: [], stopped: { index: 0, code: out.refusal.code, reason: before ? out.refusal.reason : `${out.refusal.reason}; read the registry before saying again`, unknown: !before, whole: true } } };
    }
  }
  for (const [index, p] of b.plans.entries()) {
    for (let attempt = 1; ; attempt++) {
      let out: Outcome<{ readonly claimId: string; readonly pending?: { readonly code: string; readonly reason: string } }>;
      try {
        out = await t.say(sayRequestOf(p));
      } catch (e) {
        // sent or not: only a say that never reached the cockpit is known not to have signed
        const notSent = e instanceof TransportNotSent;
        return { ok: true, value: { signed, stopped: { index, code: notSent ? "not-sent" : "unknown", reason: e instanceof Error ? e.message : String(e), unknown: !notSent } } };
      }
      if (out.ok) {
        signed.push({ index, id: out.value.claimId, ...(out.value.pending ? { pending: out.value.pending } : {}) });
        break;
      }
      const st = storeState(out.refusal);
      if (st.kind === "stored" && st.stored[0] !== undefined) {
        // stored although refused afterwards: signed, and the run ends here (the cockpit's store is not in a state to go on)
        const id = st.stored[0];
        signed.push({ index, id, ...(st.waiting.includes(id) ? { waiting: true as const } : {}) });
        const rest = index + 1 < b.plans.length;
        const why = `claim ${index + 1} was stored, the cockpit then refused (${out.refusal.code}): ${out.refusal.reason}`;
        return { ok: true, value: rest ? { signed, stopped: { index: index + 1, code: out.refusal.code, reason: why, unknown: false, afterStore: true } } : { signed, afterStore: { code: out.refusal.code, reason: out.refusal.reason } } };
      }
      // store.busy: the registry was busy and nothing was signed by this say: again
      if (out.refusal.code === "store.busy" && st.kind === "clean" && retry && attempt < retry.attempts) {
        retry.onRetry?.(index, attempt, out.refusal.reason);
        await wait(retry.delayMs);
        continue;
      }
      // the same allow-list as above: a refusal not known to precede storing is unknown, and ends the run at this claim
      const before = st.kind === "clean";
      return { ok: true, value: { signed, stopped: { index, code: out.refusal.code, reason: before ? out.refusal.reason : `${out.refusal.reason}; read the registry before saying again`, unknown: !before } } };
    }
  }
  return { ok: true, value: { signed } };
}

/**
 * A batch refused after the store: the claims named `stored` are signed, in the order of the plans without the positions the
 * store refused (SPEC §8.9); waiting and hanging ones keep that wording. The positions follow only when the count says so.
 */
function storedBatch(n: number, st: Extract<StoreState, { kind: "stored" }>, r: Refusal): BatchResult {
  const refused = new Set(st.refused.filter((i) => i < n));
  const at = [...Array(n).keys()].filter((i) => !refused.has(i));
  if (at.length !== st.stored.length) {
    // the positions of the stored claims are not told: unknown which, but they are stored, and never said again
    return { signed: [], stopped: { index: 0, code: r.code, reason: `${r.reason}; read the registry before saying again`, unknown: true, whole: true } };
  }
  const signed = at.map((index, k) => {
    const id = st.stored[k] as string;
    return { index, id, ...(st.waiting.includes(id) ? { waiting: true as const } : {}), ...(st.hanging.includes(id) ? { hanging: true as const } : {}) };
  });
  const first = [...refused].sort((a, b) => a - b)[0];
  if (first === undefined) return { signed, afterStore: { code: r.code, reason: r.reason } };
  return { signed, stopped: { index: first, code: r.code, reason: r.reason, unknown: false, afterStore: true } };
}

function refuse(code: string, reason: string): { ok: false; refusal: Refusal } {
  return { ok: false, refusal: { code, reason } };
}
