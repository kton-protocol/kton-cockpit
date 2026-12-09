// Identity of a window (contract C1.3; decision O1: two keys per window).
//
// - One person per window. Changing the person means another window.
// - Two keys per window: the PERSON key signs decisions, always through the sign dialog; the
//   AGENT (home) key signs records stored in nekton, without a dialog per write. An agent-key record
//   never counts as a decision.
// - Name and tier are shown only from the cockpit's re-verified answer for this render, looked up by
//   key in the reader's trust config (view vocabulary 1: nk:signer → rdfs:label, nk:tier). Never
//   derived here, never from viewer data, never cached (review checks 1 and 3). The name in
//   .kton/local/identity.json is a hint and is shown as one.
// - A key the window was not given is MISSING and named as such; neither key stands in for the other.

import { createHash } from "node:crypto";
import { readFile } from "node:fs/promises";
import { homedir } from "node:os";
import { join } from "node:path";
import type { DoctorReport, Transport } from "./transport/port.js";
import { IDENTITY_UNAVAILABLE } from "./transport/port.js";

/** What .kton/local/identity.json says (ADR-016). A hint: nothing in it is verified. */
export interface IdentityHint {
  readonly sessionId: string;
  readonly planktonKey?: string;
  readonly nektonKey?: string;
  /** The folder `say --as NAME` takes NAME's keys from. */
  readonly keyring?: string;
}

/** Read the checkout's identity file. Missing or malformed: undefined (the window shows "no identity"). */
export async function readIdentityHint(repoRoot: string): Promise<IdentityHint | undefined> {
  try {
    const o = JSON.parse(await readFile(join(repoRoot, ".kton", "local", "identity.json"), "utf8")) as Record<string, unknown>;
    if (typeof o["session_id"] !== "string" || o["session_id"] === "") return undefined;
    return {
      sessionId: o["session_id"],
      ...(typeof o["plankton_key"] === "string" ? { planktonKey: o["plankton_key"] } : {}),
      ...(typeof o["nekton_key"] === "string" ? { nektonKey: o["nekton_key"] } : {}),
      ...(typeof o["keyring"] === "string" ? { keyring: o["keyring"] } : {}),
    };
  } catch {
    return undefined;
  }
}

/**
 * Where name and tier may come from. "none": the cockpit has no identity verb (or it is off), everything shows
 * "unverified" (the fallback; checkKey / identityShown carry the verb's three states into the status bar and the
 * architecture view).
 * "view" asks the claim view; on cockpit/kton-layout its rdfs:label is the key FILE name and the
 * view is still vocabulary 0, so it is not used for the status bar yet.
 */
export type SignerSource = "none" | "view";

export type KeyRole = "person" | "agent";

export interface WindowKey {
  readonly role: KeyRole;
  /** Key name of identity.keyring, passed to `say` as `as`. */
  readonly keyName: string;
  /**
   * The key id of the key this window's claims are signed with (`<keyName>-claims`), as the claim view
   * names its signer: https://kton.dev/agent/<keyId>. Derived from that key's public half (see
   * claimKeyId); "" when it could not be. A decision is recognised by this id, never by a label.
   */
  readonly keyId: string;
}

export interface WindowIdentity {
  /** The name from identity.json: a hint only. */
  readonly hintName: string;
  readonly person: WindowKey;
  readonly agent: WindowKey;
}

export type ShownSigner =
  | { readonly verified: true; readonly keyId: string; readonly name: string; readonly tier: string }
  | { readonly verified: false; readonly keyId: string; readonly hint: string; readonly why: string };

/** The view-vocabulary-1 query. KEYID is bound as a literal (VALUES), nothing spliced into the text. */
export const SIGNER_QUERY = `PREFIX nk: <https://kton.dev/v/>
PREFIX rdfs: <http://www.w3.org/2000/01/rdf-schema#>
SELECT ?name ?tier WHERE {
  BIND(IRI(CONCAT("https://kton.dev/agent/", STR(?KEYID))) AS ?agent)
  ?agent rdfs:label ?name ; nk:tier ?tier .
}`;

/**
 * Resolve how a key is shown, from the cockpit's answer, for this render only. There is no cache:
 * a trust-config change shows at the next render.
 */
export async function showSigner(t: Transport, keyId: string, hint: string, source: SignerSource = "none"): Promise<ShownSigner> {
  if (source === "none") {
    return { verified: false, keyId, hint, why: "this cockpit has no identity verb yet" };
  }
  if (!/^[0-9a-f]{16,128}$/.test(keyId)) {
    return { verified: false, keyId, hint, why: "not a key id" };
  }
  const out = await t.ask({ query: "sparql", sparql: SIGNER_QUERY, bind: { KEYID: keyId }, format: "sparql-results+json", limit: 2 });
  if (!out.ok) return { verified: false, keyId, hint, why: out.refusal.reason };
  const rows = out.value.results?.results.bindings ?? [];
  const row = rows[0];
  if (rows.length !== 1 || !row || !row["name"] || !row["tier"]) {
    return { verified: false, keyId, hint, why: rows.length === 0 ? "the key is not in this reader's trust config" : "the trust config names the key twice" };
  }
  return { verified: true, keyId, name: row["name"].value, tier: row["tier"].value };
}

/** Which key a control signs with: decisions with the person key (dialog), records with the agent key. */
export function keyFor(identity: WindowIdentity, kind: "decision" | "record"): WindowKey {
  return kind === "decision" ? identity.person : identity.agent;
}

/**
 * Status bar text: the two key NAMES, short and distinct ("person key demo-person · agent key demo-person-agent ·
 * unverified"); a verified key shows its verified name and tier; a missing key is named as missing. The hint
 * from identity.json and the reason a key is unverified go in the tooltip (statusTooltip), not in the bar.
 */
export function statusText(person: ShownSigner | "missing", agent: ShownSigner | "missing", names: { readonly person: string; readonly agent: string }, test = false): string {
  const one = (label: string, s: ShownSigner | "missing", name: string) => (s === "missing" ? `${label} missing` : s.verified ? `${label} ${s.name} (${s.tier})` : `${label} ${name}`);
  const unverified = [person, agent].some((s) => s !== "missing" && !s.verified);
  // in test mode the keys are test keys: "test" says that; why the name is not verified is in the tooltip
  return `${one("person key", person, names.person)} · ${one("agent key", agent, names.agent)}${unverified ? (test ? " · test" : " · unverified") : ""}`;
}

/** Why the bar says "test" / "unverified": the first line of the identity tooltip (none when both keys are verified). */
export function unverifiedWhy(person: ShownSigner | "missing", agent: ShownSigner | "missing", test = false): string | undefined {
  if (![person, agent].some((s) => s !== "missing" && !s.verified)) return undefined;
  return `${test ? "Test keys; this" : "This"} cockpit has no identity verb, so the name isn't verified.`;
}

/** The status bar item's tooltip: per key, the hint from identity.json and why it is unverified (or its tier). */
export function statusTooltip(person: ShownSigner | "missing", agent: ShownSigner | "missing"): string {
  const one = (label: string, s: ShownSigner | "missing") =>
    s === "missing" ? `${label}: missing` : s.verified ? `${label}: ${s.name}, tier ${s.tier} (verified by the cockpit)` : `${label}: ${s.hint} — unverified: ${s.why}`;
  return `${one("Person key", person)}\n${one("Agent key", agent)}`;
}

// ---- the identity verb (cockpit #410, the architecture view spec, "Identity line"): three states

/** What the cockpit said about one window key, asked for as `identity {as: keyName}`, or why nothing was checked. */
export type KeyCheck =
  | {
      readonly kind: "checked";
      readonly name: string;
      readonly verified: boolean;
      readonly tier: string;
      /** the claims key's id, 8 hex digits: the id its claims are signed with */
      readonly keyShort: string;
      /** the facts that do not hold, as words with their why: "fotons key: public key not found" */
      readonly failing: readonly string[];
    }
  | { readonly kind: "unchecked"; readonly why: string };

const FACT_WORDS: Readonly<Record<string, string>> = {
  configured: "identity not configured",
  "one-tier": "keys not in one tier",
  key: "key not usable",
  public: "public half missing or wrong",
  tier: "no trust tier holds it",
  name: "name differs from its tier file",
};
const factWords = (f: string): string => FACT_WORDS[f] ?? f;

/** Where the person finds the cockpit's whole text of a failing fact (the output channel), named on every failing line. */
export const FULL_TEXT_POINTER = "(full text and key: Output › kton workbench)";

/**
 * One failing fact for the tooltip: `<who>: <fact in words>; <action>` and the pointer. The cockpit ends each why with what
 * to do: after its last "; ", or, in a why with no "; ", after its last ": " ("x.pub is not the public half of x: replace
 * its content with …"). That part is the action: hex runs of 16 or more characters (key ids, a public half) are dropped,
 * the home folder is written ~, and nothing before it (an OS error text, the first sentence) is shown. A why with neither
 * is the fact in words alone. The whole why, unchanged, goes to the output channel (checkKey's `log`).
 */
export function failingFact(who: string, fact: string, why: string | undefined, home: string): string {
  const words = factWords(fact);
  // "not checked: …" is the cockpit's status prefix, not a sentence the action follows
  const text = (why ?? "").replace(/^not checked: /, "");
  const parts = text.includes("; ") ? text.split("; ") : text.split(": ");
  const raw = parts.length > 1 ? (parts[parts.length - 1] ?? "") : "";
  let action = raw.replace(/\s*\b[0-9a-fA-F]{16,}\b/g, "").replace(/\s{2,}/g, " ").trim();
  if (home && home !== "/") action = action.split(home).join("~");
  return `${who}: ${words}${action ? `; ${action}` : ""} ${FULL_TEXT_POINTER}`;
}

/** Ask the cockpit who the window key `keyName` is. Never throws: a failed ask is "not checked", never "verified". */
export async function checkKey(t: Transport, keyName: string, log?: (line: string) => void, home: string = homedir()): Promise<KeyCheck> {
  if (!t.identity) return { kind: "unchecked", why: "this cockpit has no identity verb" };
  let out;
  try {
    out = await t.identity({ as: keyName });
  } catch (e) {
    return { kind: "unchecked", why: `the identity could not be read: ${e instanceof Error ? e.message : String(e)}` };
  }
  if (!out.ok) {
    const c = out.refusal.code;
    return { kind: "unchecked", why: c === "verb.disabled" ? "the cockpit's identity verb is off (verbs.identity in cockpit.config.json)" : c === IDENTITY_UNAVAILABLE ? "this cockpit has no identity verb" : `the cockpit refused the identity check: ${out.refusal.reason}` };
  }
  const r = out.value;
  // the cockpit's whole why goes to the output channel once per check; the tooltip gets the short line
  const note = (who: string, f: { fact: string; why?: string }) => log?.(`identity ${keyName}: ${who}: ${f.fact}: ${f.why ?? ""}`);
  const failing = [
    ...r.facts.filter((f) => !f.ok).map((f) => (note("identity", f), failingFact("identity", f.fact, f.why, home))),
    ...r.keys.flatMap((k) => k.facts.filter((f) => !f.ok).map((f) => (note(`${k.role} key`, f), failingFact(`${k.role} key`, f.fact, f.why, home)))),
  ];
  const claims = r.keys.find((k) => k.role === "claims") ?? r.keys[0];
  return { kind: "checked", name: r.name || keyName, verified: r.verified, tier: r.tier || claims?.tier || "", keyShort: (claims?.keyId ?? "").slice(0, 8), failing };
}

export interface IdentityShown {
  /** "verified", "failed" (checked, a fact does not hold) or "unchecked" (verb off, older cockpit, or not asked) */
  readonly state: "verified" | "failed" | "unchecked";
  readonly text: string;
  readonly tooltip: string;
  /** the warning colour: a failed check is shown answer-first, never muted */
  readonly tone?: "warning";
}

/**
 * The three states, in words, for the status bar item and the architecture view's head line.
 *  - verified: `as <name> · <tier>`; the agent key's state only in the tooltip, unless it fails:
 *    then `· agent key not verified`;
 *  - checked and failed: `as <name> · not verified` (warning colour), the tooltip names each failing fact with its why;
 *  - not checked: `as <name> · not checked`, the tooltip says why. Never shown as verified.
 * The tooltip has one line per key: `person: <name> · tier <tier> · key <8 hex> · verified`; no file path.
 */
export function identityShown(person: KeyCheck, agent: KeyCheck | undefined, names: { readonly person: string; readonly agent: string }): IdentityShown {
  if (person.kind === "unchecked") {
    return { state: "unchecked", text: `as ${names.person} · not checked`, tooltip: `Not checked: ${person.why}. The name is the key's file name, not verified.` };
  }
  const line = (role: string, k: KeyCheck | undefined, name: string): string =>
    !k ? `${role}: ${name}` : k.kind === "unchecked" ? `${role}: ${name} · not checked` : `${role}: ${k.name} · tier ${k.tier || "none"}${k.keyShort ? ` · key ${k.keyShort}` : ""} · ${k.verified ? "verified" : "not verified"}`;
  const lines = [line("person", person, names.person), ...(agent ? [line("agent", agent, names.agent)] : [])];
  const fails = (who: string, k: KeyCheck | undefined) => (k?.kind === "checked" && !k.verified ? k.failing.map((f) => (who === "person" ? f : `${who} ${f}`)) : []);
  if (!person.verified) {
    return { state: "failed", tone: "warning", text: `as ${person.name} · not verified`, tooltip: [...lines, ...fails("person", person), ...fails("agent", agent)].map((x, i) => (i < lines.length ? x : `  ${x}`)).join("\n") };
  }
  const agentFailed = agent?.kind === "checked" && !agent.verified;
  return {
    state: "verified",
    text: `as ${person.name}${person.tier ? ` · ${person.tier}` : ""}${agentFailed ? " · agent key not verified" : ""}`,
    ...(agentFailed ? { tone: "warning" as const } : {}),
    tooltip: [...lines, ...fails("agent", agent)].map((x, i) => (i < lines.length ? x : `  ${x}`)).join("\n"),
  };
}

/** A key the window was given (a key name), or not. */
export function hasKey(k: WindowKey): boolean {
  return k.keyName !== "";
}

/** A key id as the kernels make it: the first 16 hex digits of the SHA-256 of the 32-byte public key. */
export function keyIdOfPublicKey(publicHex: string): string | undefined {
  const hex = publicHex.trim().toLowerCase();
  if (!/^[0-9a-f]{64}$/.test(hex)) return undefined;
  return createHash("sha256").update(Buffer.from(hex, "hex")).digest("hex").slice(0, 16);
}

/** The key id in a claim view signer IRI (https://kton.dev/agent/<keyid>); undefined for anything else. */
export function signerKeyId(signer: string | undefined): string | undefined {
  const m = /^https:\/\/kton\.dev\/agent\/([0-9a-f]{16})$/.exec(signer ?? "");
  return m?.[1];
}

export type ClaimKeyId = { readonly ok: true; readonly keyId: string; readonly checkedByDoctor: boolean } | { readonly ok: false; readonly why: string };

/**
 * The key id a window key signs its claims with, from the public key the window is configured with:
 * `<keyring>/<keyName>-claims.pub`, the public half of what `say --as keyName` signs with. Never from a
 * label. When the cockpit's `doctor` answers for the same key (its default claim key is that file's
 * private half), its key id, which it derives from the private seed, must agree; if it does not, the
 * .pub is not this key's and the window has no key id.
 */
export async function claimKeyId(hint: IdentityHint | undefined, keyName: string, doctor?: DoctorReport): Promise<ClaimKeyId> {
  if (!keyName) return { ok: false, why: "no key configured" };
  if (!hint?.keyring) return { ok: false, why: "the identity file names no keyring" };
  let id: string | undefined;
  try {
    id = keyIdOfPublicKey(await readFile(join(hint.keyring, `${keyName}-claims.pub`), "utf8"));
  } catch {
    return { ok: false, why: `no public key ${keyName}-claims.pub in the keyring` };
  }
  if (!id) return { ok: false, why: `${keyName}-claims.pub is not an ed25519 public key in hex` };
  const ident = doctor?.fields["identity"] as { nektonKeyId?: unknown } | undefined;
  const same = hint.nektonKey !== undefined && hint.nektonKey === join(hint.keyring, `${keyName}-claims.key`);
  if (same && typeof ident?.nektonKeyId === "string" && ident.nektonKeyId !== "") {
    if (ident.nektonKeyId !== id) return { ok: false, why: `${keyName}-claims.pub does not belong to the key the cockpit signs with (doctor: ${ident.nektonKeyId})` };
    return { ok: true, keyId: id, checkedByDoctor: true };
  }
  return { ok: true, keyId: id, checkedByDoctor: false };
}

/** The person's short name from the setting kton.identity.personName: trimmed (a padded value is the same name), "" when it is none. */
export function personNameOf(v: unknown): string {
  return typeof v === "string" ? v.trim() : "";
}
