// Open any claim by an id prefix: the questions asked of the cockpit, and the read-only Claim page.
// The page shows what the window can read and nothing else: it has no acts and never counts or hints at what it cannot read.

import type { Row } from "./queries.js";
import { scopeLabelText } from "../arch/queries.js";
import { HASH_STYLE, esc, pageShell, parseOptions, shortenHashes, type DecisionOption } from "./pages.js";
import { ageText } from "./waiting.js";
import { SIGNED_TEXT } from "./signed.js";
import { placeChecks, withChecks, type ChecksState } from "./claim-checks.js";
import { alsoWrittenHtml, type OwnKeys } from "./writers.js";

const NS = "PREFIX nk: <https://kton.dev/v/>\nPREFIX dct: <http://purl.org/dc/terms/>\nPREFIX rdfs: <http://www.w3.org/2000/01/rdf-schema#>\n";

/**
 * Claims this window can read whose id starts with ?HEX (bound as a literal, never spliced): one row per claim and scope
 * with its template or predicate, signer, tier, creation time and scope, and a title when it has a field called title.
 * A claim's node is `https://kton.dev/o/<64 hex>`.
 */
export const FIND_QUERY = `${NS}SELECT ?c ?pred ?tpl ?s ?from ?fromTier ?when ?scope ?scopeLabel ?title WHERE {
  ?c a nk:Claim .
  FILTER(STRSTARTS(STR(?c), CONCAT("https://kton.dev/o/", ?HEX)))
  OPTIONAL { ?c nk:predicate ?pred }
  OPTIONAL { ?c nk:template ?tpl }
  OPTIONAL { ?c nk:signer ?s . OPTIONAL { ?s rdfs:label ?from } OPTIONAL { ?s nk:tier ?fromTier } }
  OPTIONAL { ?c dct:created ?when }
  OPTIONAL { ?c nk:scope ?scope . OPTIONAL { ?scope rdfs:label ?scopeLabel } }
  OPTIONAL { ?c ?tp ?title . FILTER(STRENDS(STR(?tp), "/title")) }
} LIMIT 20`;

/** Every triple of the claim (?C bound as an IRI); an object that is a claim this window reads says so (?ref) and gives its title. */
export const FIELDS_QUERY = `${NS}SELECT ?p ?o ?ref ?rt ?rtpl ?rpred ?rfrom WHERE {
  ?C ?p ?o .
  OPTIONAL { ?o a nk:Claim . BIND(true AS ?ref) OPTIONAL { ?o ?tp ?rt . FILTER(STRENDS(STR(?tp), "/title")) }
    OPTIONAL { ?o nk:template ?rtpl } OPTIONAL { ?o nk:predicate ?rpred }
    OPTIONAL { ?o nk:signer ?rsg . ?rsg rdfs:label ?rfrom } }
} LIMIT 300`;

/** Claims this window reads that point at the claim (?C bound as an IRI): what answers, closes or withdraws it. */
export const RELATED_QUERY = `${NS}SELECT ?x ?p ?pred ?s ?from ?when ?title WHERE {
  ?x ?p ?C . ?x a nk:Claim .
  OPTIONAL { ?x nk:predicate ?pred }
  OPTIONAL { ?x nk:signer ?s . OPTIONAL { ?s rdfs:label ?from } }
  OPTIONAL { ?x dct:created ?when }
  OPTIONAL { ?x ?tp ?title . FILTER(STRENDS(STR(?tp), "/title")) }
} LIMIT 50`;

const ID = /^(?:https:\/\/kton\.dev\/o\/|sha256:)?([0-9a-f]{64})$/i;
export const hexOfId = (v: string | undefined): string | undefined => ID.exec((v ?? "").trim())?.[1]?.toLowerCase();
export const short8 = (hex: string): string => hex.slice(0, 8);
export const iriOfHex = (hex: string): string => `https://kton.dev/o/${hex}`;

/** Fewer than 8 hex digits (bare, after sha256:, or after the IRI): the one case that says how many to give. */
export function tooShortId(raw: string): boolean {
  return /^(?:https:\/\/kton\.dev\/o\/|sha256:)?[0-9a-f]{1,7}$/.test(raw.trim().toLowerCase());
}

const local = (iri: string): string => iri.replace(/[#/]$/, "").split(/[#/]/).pop() ?? iri;

/** "doneWith" / "does-this" / "does_this" → "Done with" (a template's or field's local name in words). */
export function inWords(name: string): string {
  const w = local(name).replace(/([a-z0-9])([A-Z])/g, "$1 $2").replace(/[-_]+/g, " ").trim().toLowerCase();
  return w ? w[0]?.toUpperCase() + w.slice(1) : name;
}

/** The title a claim is shown under: its title field, else "<template in words> by <signer>". Never the raw predicate. */
export function claimTitle(title: string | undefined, templateOrPredicate: string | undefined, signer: string | undefined): string {
  if (title && title.trim()) return title;
  return `${templateOrPredicate ? inWords(templateOrPredicate) : "Claim"} by ${signer ?? "an unknown signer"}`;
}

/** "08.12." from an ISO time (UTC); empty when it is none. */
export function dayMonth(when: string | undefined): string {
  const t = when ? Date.parse(when) : NaN;
  if (!Number.isFinite(t)) return "";
  const d = new Date(t);
  return `${String(d.getUTCDate()).padStart(2, "0")}.${String(d.getUTCMonth() + 1).padStart(2, "0")}.`;
}

/** How many hex digits the pick rows show: 8, or more when two matches would read alike (so a label names one claim). */
export function pickDigits(rows: readonly Row[]): number {
  const hexes = rows.map((r) => hexOfId(r["c"]) ?? "");
  let n = 8;
  while (n < 64 && new Set(hexes.map((h) => h.slice(0, n))).size < hexes.length) n++;
  return n;
}

/** One row of the pick: "<title> · <signer> · 2 d · 5053d3d2". */
export function pickLabel(r: Row, now: number, digits = 8): string {
  const hex = hexOfId(r["c"]) ?? r["c"] ?? "";
  return [claimTitle(r["title"], r["tpl"] ?? r["pred"], r["from"]), r["from"] ?? "unknown signer", ageText(r["when"], now), hex.slice(0, digits)].filter(Boolean).join(" · ");
}

/** The matches of the find query, one per claim (a claim in two scopes or with two titles reads as the first row). */
export function distinctClaims(rows: readonly Row[], prefix: string): Row[] {
  const seen = new Set<string>();
  const out: Row[] = [];
  for (const r of rows) {
    const hex = hexOfId(r["c"]);
    if (!hex || !hex.startsWith(prefix) || seen.has(hex)) continue;
    seen.add(hex);
    out.push(r);
  }
  return out;
}

export interface FieldRow {
  readonly p: string;
  readonly o: string;
  readonly ref?: boolean;
  readonly rt?: string;
}

export interface RelatedRow {
  readonly x: string;
  readonly p: string;
  readonly pred?: string;
  readonly s?: string;
  readonly from?: string;
  readonly when?: string;
  readonly title?: string;
}

/** A withdrawal of the claim, as the admitted packages' withdrawals query gives it (decisions@1): byProposer says whether its proposer signed it. */
export interface WithdrawalRow {
  readonly x: string;
  readonly byProposer: boolean;
  readonly from?: string;
  readonly when?: string;
}

export interface SignedRow {
  /** the file's path when this window knows it (the claim carries only the hash), else a label from the field */
  readonly name: string;
  readonly hex: string;
  /** found: the verified bytes are here; mismatch: a kept copy that does not hash to the claim's; the others say why none is here */
  readonly state: "found" | "binary" | "mismatch" | "notHere" | "otherCheckout" | "big" | "off";
  /** the size in words, for a binary file */
  readonly size?: string;
  /** the row comes from the cockpit's record: its status shows whatever the state of the copy */
  readonly record?: true;
  /** false: no Compare (the claim does not carry the hash, or the path is no path of the repository); absent: offered when changed */
  readonly compare?: boolean;
  /** the working file against the signed hash, by hashing it; absent when the path is not known */
  readonly work?: "unchanged" | "changed" | "absent";
}

export interface ClaimView {
  readonly id: string;
  readonly meta: Row;
  readonly fields: readonly FieldRow[];
  readonly related: readonly RelatedRow[];
  /** the claims that close this one, as the admitted packages' `answers` query says (ADR-035: threads' closes) */
  readonly closers?: readonly RelatedRow[];
  /** its withdrawals, as the admitted packages' `withdrawals` query says (ADR-035: decisions@1) */
  readonly withdrawals?: readonly WithdrawalRow[];
  /** claims about this one whose template declares that it answers this one's (a decision on a proposal) */
  readonly answeredBy?: readonly RelatedRow[];
  /** a proposal for another decider, with no decision known when the page was opened: whom it names */
  readonly decider?: string;
  /** the name the claims this window read give that key; none known: the key is shown */
  readonly deciderName?: string;
  readonly now: number;
  /** the files the claim signed (its subject and file fields), as the controller found them */
  readonly signed?: readonly SignedRow[];
  /** package views for the subject: label and package, in this order (a click opens by index) */
  readonly slots?: ReadonlyArray<{ readonly label: string; readonly description?: string }>;
  /** the package checks that apply to the claim and what came of each (absent or empty: no section) */
  readonly checks?: ChecksState;
  /** another key's head the claim chained after (src/ui/writers.ts chainedAfter): the scope line says who also wrote */
  readonly after?: { readonly keyId: string; readonly name?: string };
  /** the window's own keys: its other key is named as "your … key" */
  readonly own?: OwnKeys;
  /** per field, the words its package gives its values (the controls that sign its template: JSON Schema titles) */
  readonly labels?: Readonly<Record<string, Readonly<Record<string, string>>>>;
}

// predicates of the claim itself (not its fields)
const INFRA = new Set(["type", "predicate", "signer", "scope", "template", "position", "prev", "replacedBy", "genesis", "created"]);
const REF_FIELDS: ReadonlyArray<readonly [string, string]> = [["answers", "Answers"], ["evidence", "Evidence"], ["closes", "Closes"], ["original", "Original"]];

/**
 * One line of References: "<Label>: <title> (5053d3d2)" with a link that opens the id, or, for an id this window cannot
 * read, "<Label>: 5053d3d2 · no claim with this id that this window can read" (muted, copyable, no link). A wrong id and a
 * hidden claim give exactly the same line, so nothing tells them apart. The one place to change that wording.
 */
export function referenceLine(label: string, hex: string, readable: boolean, title: string | undefined): string {
  const id = `sha256:${hex}`;
  const chip = `<span class="hash mono" tabindex="0" role="button" title="${esc(id)}" data-copy="${esc(id)}">${short8(hex)}</span>`;
  if (!readable) return `<div class="ref muted" data-testid="reference">${esc(label)}: ${chip} · no claim with this id that this window can read</div>`;
  return `<div class="ref" data-testid="reference">${esc(label)}: <a href="#" data-open="${esc(id)}">${esc(title && title.trim() ? title : "claim")}</a> (${chip})</div>`;
}

/** The claim's subject (its nk:about value) as a line: a link when it is a claim id that opens, text otherwise. */
function aboutLine(value: string, f: FieldRow | undefined): string {
  const hex = hexOfId(value);
  if (!hex) return `<div data-testid="about">About: ${shortenHashes(value)}</div>`;
  return referenceLine("About", hex, f?.ref === true, f?.rt).replace('data-testid="reference"', 'data-testid="about"');
}

/** The hashes the claim may be about as files: its subject and its other fields' sha256 values. Reference fields only when `named` is false. */
export function fileCandidates(fields: readonly FieldRow[]): Array<{ hex: string; label: string; reference: boolean; field: string }> {
  const out: Array<{ hex: string; label: string; reference: boolean; field: string }> = [];
  const refNames = REF_FIELDS.map(([n]) => n);
  for (const f of fields) {
    const n = local(f.p);
    const hex = hexOfId(f.o);
    if (!hex || f.ref === true || INFRA.has(n) || out.some((c) => c.hex === hex)) continue;
    out.push({ hex, label: n === "about" ? "Subject" : inWords(f.p), reference: refNames.includes(n), field: n });
  }
  return out;
}

/** The Signed files section: the name is the link when the bytes are here; otherwise plain, with the reason, muted (a mismatch in the warning colour). */
function signedSection(rows: readonly SignedRow[] | undefined): string {
  if (!rows?.length) return "";
  const T = SIGNED_TEXT;
  const lines = rows.map((r, i) => {
    const h8 = short8(r.hex);
    const head = r.state === "found" ? `<a href="#" data-signed="${i}" data-testid="signed-open">${esc(r.name)}</a>` : `<span data-testid="signed-name">${esc(r.name)}</span>`;
    const work = r.work === undefined ? "" : ` · ${r.work === "unchanged" ? T.unchanged : r.work === "changed" ? T.changed : T.absent}`;
    const cmp = r.state === "found" && r.work === "changed" && r.compare !== false ? ` · <a href="#" data-compare="${i}" data-testid="signed-compare">${esc(T.compare)}</a>` : "";
    const why = r.state === "found" ? "" : r.state === "binary" ? ` · <span class="muted" data-testid="signed-binary">${esc(T.binary(r.size ?? ""))}</span>` : r.state === "mismatch" ? ` · <span class="warn" data-testid="signed-mismatch">${esc(T.mismatch)}</span>` : ` · <span class="muted">${esc(r.state === "big" ? T.big : r.state === "off" ? T.off : r.state === "otherCheckout" ? T.otherCheckout : T.notHere)}</span>`;
    return `<div class="ref" data-testid="signed-file">${head} · <span class="hash mono" tabindex="0" role="button" title="sha256:${esc(r.hex)}" data-copy="sha256:${esc(r.hex)}">${esc(T.signed(h8))}</span>${r.state === "found" || r.state === "binary" || r.record ? work : ""}${cmp}${why}</div>`;
  }).join("");
  return `<h2>${esc(T.heading)}</h2>${lines}`;
}

/**
 * Fallback only, for a value its package gives no words for: the two outcome IRIs the shell worded before packages could
 * (decisions@1 labels none of its values; a template field has no labels, so words come from its controls' input titles).
 */
const FALLBACK_WORDS: Readonly<Record<string, string>> = { "https://schema.org/AcceptAction": "accepted", "https://schema.org/RejectAction": "rejected" };

/**
 * A field value in words: the package's label for it (`labels`, value -> words) with the value in a tooltip; else the
 * shell's fallback word; else an IRI as its last segment with the IRI in a tooltip; text as it is.
 */
export function outcomeHtml(v: string, labels?: Readonly<Record<string, string>>): string {
  const label = labels?.[v];
  if (label !== undefined) return `<span title="${esc(v)}">${esc(label)}</span>`;
  const word = FALLBACK_WORDS[v];
  if (word !== undefined) return word;
  if (/^https?:\/\/\S+$/.test(v) && !hexOfId(v)) return `<span title="${esc(v)}">${esc(inWords(v))}</span>`;
  return shortenHashes(v);
}

/**
 * The options in a field's value, when every entry of it is one and has nothing the list would not show (a further key, a consequence
 * that is no text); else undefined, and the value is shown as it is: nothing is left out unseen.
 */
function optionList(raw: string): DecisionOption[] | undefined {
  const opts = parseOptions(raw);
  if (!opts.length) return undefined;
  const all = JSON.parse(raw) as Array<Record<string, unknown>>;
  return opts.length === all.length && all.every((o, i) => Object.keys(o).length === Object.keys(opts[i] ?? {}).length) ? opts : undefined;
}

export function claimPage(v: ClaimView, nonce: string): string {
  const hex = hexOfId(v.id) ?? "";
  const m = v.meta;
  const byLocal = (name: string): FieldRow[] => v.fields.filter((f) => local(f.p) === name);
  const first = (name: string): string | undefined => byLocal(name)[0]?.o;
  const signer = m["from"];
  const title = claimTitle(first("title"), m["tpl"] ?? m["pred"], signer);
  const when = m["when"];
  const age = ageText(when, v.now);
  // a branch's scope (ADR-031, branch/<b>) reads "branch <b>"
  const scope = (m["scopeLabel"] !== undefined ? scopeLabelText(m["scopeLabel"]) : undefined) ?? (hexOfId(m["scope"]) ? short8(hexOfId(m["scope"]) as string) : m["scope"]);
  const meta = [
    esc(signer ?? "unknown signer"),
    ...(m["fromTier"] ? [esc(m["fromTier"])] : []),
    ...(age ? [`<span title="${esc(when ?? "")}">${esc(age)} ago</span>`] : []),
    // the scope and the note are each one unit: a narrow page wraps before them, never inside
    ...(scope ? [`<span class="nw">scope ${esc(scope)}</span>${v.after ? ` ${alsoWrittenHtml(v.after, v.own)}` : ""}`] : []),
  ].join(" · ");
  // withdrawn, by the packages' withdrawals query: by its proposer, it is withdrawn; by another key, it is not, and who signed it is said.
  // Else closed, by a claim the packages' answers query says closes it, by anyone.
  const at = (w: string | undefined) => (dayMonth(w) ? ` · ${dayMonth(w)}` : "");
  const byProposer = v.withdrawals?.find((w) => w.byProposer);
  const byOthers = (v.withdrawals ?? []).filter((w) => !w.byProposer);
  const closer = byProposer ? undefined : v.closers?.[0];
  const closedLine = byProposer
    ? `<div class="muted" data-testid="closed">Withdrawn by its proposer, ${esc(byProposer.from ?? "an unknown signer")}${at(byProposer.when)}</div>`
    : closer
      ? `<div class="muted" data-testid="closed">Closed by ${esc(closer.from ?? "an unknown signer")}${at(closer.when)}</div>`
      : "";
  const otherLines = byOthers.map((w) => `<div class="muted" data-testid="withdrawal-other">A withdrawal by ${esc(w.from ?? "an unknown signer")}, who is not its proposer${at(w.when)}: it stays as it was</div>`).join("");
  // withdrawn or closed is said above and says enough
  const deciderLine = v.decider && !closedLine ? `<div class="for" data-testid="for-another">This is for ${v.deciderName ? `<b title="key ${esc(v.decider)}">${esc(v.deciderName)}</b>` : `<span class="mono">${esc(v.decider)}</span>`} to decide. When this page was opened, this window did not have that key and knew of no decision on it.</div>` : "";
  const bodyName = ["text", "outcome"].find((n) => first(n) !== undefined);
  const body = bodyName ? `<div class="box" data-testid="claim-body">${bodyName === "outcome" ? outcomeHtml(first(bodyName) ?? "", v.labels?.["outcome"]) : shortenHashes(first(bodyName) ?? "")}</div>` : "";
  // a hash that is one of the claim's signed files is a file, not an unreadable claim: it shows under Signed files only
  const fileHexes = new Set((v.signed ?? []).map((r) => r.hex));
  const aboutAll = byLocal("about")[0];
  const about = aboutAll && !fileHexes.has(hexOfId(aboutAll.o) ?? "") ? aboutAll : undefined;
  const refs = REF_FIELDS.flatMap(([n, label]) => byLocal(n).map((f) => ({ label, f, hex: hexOfId(f.o) }))).filter((r): r is { label: string; f: FieldRow; hex: string } => r.hex !== undefined && !fileHexes.has(r.hex));
  const withdrawn = new Set((v.withdrawals ?? []).map((w) => w.x));
  const answeredBy = [...v.related.filter((r) => local(r.p) === "answers" && !withdrawn.has(r.x)), ...(v.answeredBy ?? []).filter((r) => !withdrawn.has(r.x))];
  // a proposal's options, to read: nothing is chosen on this page. The recommended one is marked in the list, so it needs no line
  const optField = byLocal("options").length === 1 ? byLocal("options")[0] : undefined;
  const opts = optField ? optionList(optField.o) : undefined;
  const marked = byLocal("recommended").length === 1 ? opts?.find((o) => o.id === first("recommended")) : undefined;
  const optionsHtml = (opts ?? []).map((o) => `<div class="option" data-testid="option-${esc(o.id)}"><b>${esc(o.id)} · ${shortenHashes(o.label)}</b>${o === marked ? '<span class="rec" data-testid="recommended">recommended</span>' : ""}${o.consequence ? `<div class="muted">${shortenHashes(o.consequence)}</div>` : ""}</div>`).join("");
  const shownNames = new Set(["title", bodyName ?? "", "about", ...(opts ? ["options"] : []), ...(marked ? ["recommended"] : []), ...REF_FIELDS.map(([n]) => n)]);
  const others = v.fields.filter((f) => !INFRA.has(local(f.p)) && !shownNames.has(local(f.p)));
  // the fields with a line of their own: a package check's problem about one goes under it
  const lined = new Set<string>([...refs.map((r) => local(r.f.p)), ...others.map((f) => local(f.p)), ...(about ? ["about"] : []), ...(opts ? ["options"] : [])]);
  const checks = placeChecks(v.checks, lined);
  const refsHtml = [
    ...refs.map((r) => withChecks(referenceLine(r.label, r.hex, r.f.ref === true, r.f.rt), local(r.f.p), checks.byField)),
    ...answeredBy.map((r) => referenceLine("Answered by", hexOfId(r.x) ?? "", true, claimTitle(r.title, r.pred, r.from))),
  ].join("");
  const otherHtml = others.map((f) => withChecks(`<div class="ln"><span class="k">${esc(inWords(f.p))}</span><span class="v">${local(f.p) === "outcome" || v.labels?.[local(f.p)] ? outcomeHtml(f.o, v.labels?.[local(f.p)]) : shortenHashes(f.o)}</span></div>`, local(f.p), checks.byField)).join("");
  const all = v.fields.map((f) => `<tr><td><code>${esc(f.p)}</code></td><td>${shortenHashes(f.o)}</td></tr>`).join("");
  const slots = (v.slots ?? []).map((s, i) => `<div class="slot"><button class="secondary" data-slot="${i}" data-testid="package-view">${esc(s.label)}</button>${s.description ? ` <span class="muted">${esc(s.description)}</span>` : ""}</div>`).join("");
  const page = `<h1 data-testid="claim-title">${esc(title)}</h1>
<div class="muted" data-testid="claim-meta">${meta}</div>
${closedLine}${deciderLine}${otherLines}
${checks.answer}
${body}
${opts ? withChecks(`<div class="options" data-testid="options"><h2>Options</h2>${optionsHtml}</div>`, "options", checks.byField) : ""}
${about ? withChecks(aboutLine(about.o, about), "about", checks.byField) : ""}
${signedSection(v.signed)}
${refsHtml ? `<h2>References</h2>${refsHtml}` : ""}
${checks.section}
${otherHtml ? `<div class="fields" data-testid="other-fields">${otherHtml}</div>` : ""}
<details data-testid="all-fields"><summary>All fields</summary><table>${all}</table></details>
${slots ? `<h2>Package views</h2>${slots}` : ""}
<p><button class="secondary" data-copy="${esc(`sha256:${hex}`)}" data-testid="copy-id">Copy id</button> <span class="muted mono">sha256:${esc(hex)}</span></p>`;
  const script = `const vscode=acquireVsCodeApi();${COPY}document.addEventListener('click',(e)=>{const t=e.target&&e.target.closest;if(!t)return;const o=e.target.closest('[data-open]');if(o){e.preventDefault();vscode.postMessage({kind:'open',id:o.dataset.open});return;}const g=e.target.closest('[data-signed]');if(g){e.preventDefault();vscode.postMessage({kind:'signed',index:Number(g.dataset.signed),width:document.documentElement.clientWidth});return;}const c=e.target.closest('[data-compare]');if(c){e.preventDefault();vscode.postMessage({kind:'compare',index:Number(c.dataset.compare),width:document.documentElement.clientWidth});return;}const s=e.target.closest('[data-slot]');const cf=e.target.closest('[data-check-first]');if(cf){e.preventDefault();const p=document.querySelector('[data-testid=check-problem]');if(p)p.scrollIntoView({block:'center'});return;}if(e.target.closest('[data-check-again]')){vscode.postMessage({kind:'check-again'});return;}if(s)vscode.postMessage({kind:'slot',index:Number(s.dataset.slot)});});`;
  return shell(`Claim ${short8(hex)}`, page, nonce, script);
}

const COPY = "document.addEventListener('click',(e)=>{const h=e.target&&e.target.closest&&e.target.closest('[data-copy]');if(h&&navigator.clipboard)navigator.clipboard.writeText(h.dataset.copy);});document.addEventListener('keydown',(e)=>{const h=e.target&&e.target.closest&&e.target.closest('[data-copy]');if(h&&e.key==='Enter'&&navigator.clipboard)navigator.clipboard.writeText(h.dataset.copy);});";
// the hash chips' own rules, the screen-reader-only .hide among them, as every page with chips carries them
const CLAIM_STYLE = HASH_STYLE + " .mono{font-family:var(--vscode-editor-font-family);font-size:12px} .ln{display:grid;grid-template-columns:minmax(7em,max-content) minmax(0,1fr);gap:0 12px;margin:2px 0} .ln .k{color:var(--wb-muted)} .ref{margin:2px 0} .slot + .slot{margin-top:8px} .for{margin-top:8px} .options{margin-bottom:16px} .option{margin:6px 0} button.secondary{margin-right:4px} a{color:var(--vscode-textLink-foreground)} .warn{color:var(--vscode-editorWarning-foreground,#bf8803)} details{margin:12px 0;min-width:0} details table{table-layout:fixed;width:100%} details td{overflow-wrap:anywhere;word-break:break-all} details td:first-child{width:38%} details code{overflow-wrap:anywhere;word-break:break-all} .meta,.ref{overflow-wrap:anywhere} .chk{color:var(--vscode-editorWarning-foreground,#bf8803);margin:2px 0 2px 1.2em;overflow-wrap:anywhere} .chk-field{border-left:3px solid var(--vscode-editorWarning-foreground,#bf8803);padding-left:8px;margin:4px 0} .chk-entry{margin:4px 0} section.checks{margin:8px 0} button.ghost{background:none;color:var(--vscode-textLink-foreground);border:1px solid var(--vscode-panel-border)} .chk code{font-family:var(--vscode-editor-font-family)}";
const shell = (title: string, body: string, nonce: string, script: string): string => pageShell(title, body, nonce, script, CLAIM_STYLE);
