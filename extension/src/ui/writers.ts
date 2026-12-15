// Another key wrote into the scope a claim chained into (ADR-031: a branch has one writer). The window's own other key is
// information (muted); another person's key is the warning (the warning colour). One place for the words of the sign result,
// the Claim page and the message page.

import { nameOf } from "../arch/claims.js";
import { branchOf, keyIdOf, scopeLabelText } from "../arch/queries.js";
import { esc } from "./pages.js";
import type { Row } from "./queries.js";

/** The window's own two keys by key id ("" when not known). */
export interface OwnKeys {
  readonly person: string;
  readonly agent: string;
}

export type WriterTone = "muted" | "warning";

/** A key in words: "your person key" or "your agent key" (own), else its name, else its short key id. */
export function writerOf(keyId: string, own: OwnKeys | undefined, names: Readonly<Record<string, string>>): { readonly who: string; readonly own: boolean } {
  const k = keyId.toLowerCase();
  if (own?.person && k === own.person.toLowerCase()) return { who: "your person key", own: true };
  if (own?.agent && k === own.agent.toLowerCase()) return { who: "your agent key", own: true };
  return { who: nameOf(names, keyId), own: false };
}

/** Where a claim went, in words: "branch <b>" (the chain's branch, or a branch/<b> label), else "scope <label>" (a seed id as its 8 hex). */
export function placeOf(scope: string | undefined, branch?: string): string {
  if (branch) return `branch ${branch}`;
  const s = scope ?? "";
  const hex = /^(?:https:\/\/kton\.dev\/o\/|sha256:)?([0-9a-f]{64})$/.exec(s)?.[1];
  if (hex) return `scope ${hex.slice(0, 8)}`;
  return branchOf(s) !== undefined ? scopeLabelText(s) : `scope ${s}`;
}

/**
 * The sign result's note after a say whose answer names the key that signed the head the claim chained onto (chain.headSigner):
 * "Signed into branch b, started by your person key" (muted), or "Signed into branch b, which user-a started: a branch has one
 * writer" (warning). None when the head is the signing key's own.
 */
export function signedIntoNote(
  chain: { readonly scope?: string; readonly headSigner?: string; readonly warning?: string; readonly branch?: string } | undefined,
  own: OwnKeys | undefined,
  names: Readonly<Record<string, string>>,
  signedWith?: string,
): { readonly text: string; readonly tone: WriterTone } | undefined {
  const head = chain?.headSigner;
  // a head whose signer the cockpit cannot verify (headSigner empty, the other-writer warning set): another key, never named by the
  // keyid the record merely declares, in the warning tone
  if (!head && chain?.warning) {
    const place = placeOf(chain.scope, chain.branch);
    return { text: `Signed into ${place}, which another key started: a ${place.startsWith("branch ") ? "branch" : "scope"} has one writer`, tone: "warning" };
  }
  if (!head || (signedWith && head.toLowerCase() === signedWith.toLowerCase())) return undefined;
  const place = placeOf(chain.scope, chain.branch);
  const w = writerOf(head, own, names);
  if (w.own) return { text: `Signed into ${place}, started by ${w.who}`, tone: "muted" };
  return { text: `Signed into ${place}, which ${w.who} started: a ${place.startsWith("branch ") ? "branch" : "scope"} has one writer`, tone: "warning" };
}

const NS = "PREFIX nk: <https://kton.dev/v/>\nPREFIX rdfs: <http://www.w3.org/2000/01/rdf-schema#>\n";

/** The claim (?C bound as an IRI): its signers, its scope and label, and the key(s) that signed the claim it chains after (its prev). */
export const WRITERS_QUERY = `${NS}SELECT ?s ?scope ?scopeLabel ?prev ?ps ?pfrom WHERE {
  ?C nk:prev ?prev . ?prev nk:signer ?ps .
  OPTIONAL { ?ps rdfs:label ?pfrom }
  OPTIONAL { ?C nk:signer ?s }
  OPTIONAL { ?C nk:scope ?scope . OPTIONAL { ?scope rdfs:label ?scopeLabel } }
} LIMIT 20`;

const hexOf = (v: string | undefined): string => /([0-9a-f]{64})$/.exec(v ?? "")?.[1] ?? "";

/** Another key's head the claim chained after: its key id, name (when the window reads one) and the claim's scope label. None when prev is the scope's seed or the claim's own signer's claim. */
export function chainedAfter(rows: readonly Row[]): { readonly keyId: string; readonly name?: string; readonly scope?: string; readonly scopeLabel?: string } | undefined {
  const signers = new Set(rows.map((r) => (r["s"] ? keyIdOf(r["s"]) : "")).filter(Boolean));
  const usable = rows.filter((r) => r["ps"] && !(r["scope"] && hexOf(r["prev"]) === hexOf(r["scope"])));
  // a prev the claim's own signer signed (or verified) is its own head: no note
  if (usable.some((r) => signers.has(keyIdOf(r["ps"] as string)))) return undefined;
  const r = usable[0];
  if (!r) return undefined;
  return { keyId: keyIdOf(r["ps"] as string), ...(r["pfrom"] ? { name: r["pfrom"] } : {}), ...(r["scope"] ? { scope: r["scope"] } : {}), ...(r["scopeLabel"] ? { scopeLabel: r["scopeLabel"] } : {}) };
}

/** The note's markup: "· also written by …" (prefix "in branch b, " on the message page) as one unbreakable unit, its tone as the class, the key id as the tooltip. */
export function alsoWrittenHtml(after: { readonly keyId: string; readonly name?: string }, own: OwnKeys | undefined, prefix = ""): string {
  const w = writerOf(after.keyId, own, after.name ? { [after.keyId]: after.name } : {});
  return `<span class="nw ${w.own ? "muted" : "warn"}" data-testid="also-written" title="key id ${esc(after.keyId)}">· ${esc(prefix)}also written by ${esc(w.who)}</span>`;
}
