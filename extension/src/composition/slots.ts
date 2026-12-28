// Slots (C2.1): where a package's ui entries appear in the shell, and how an entry becomes something to show.
//
// Every entry that shows a viewer is a composition: the one it names (`composition`), or, for an entry that
// names a viewer (with a query and a control), a one-part composition the shell writes for it from the
// package's own block on that viewer. One renderer, one host, one set of checks either way.
//
// Unknown slot names (a newer package, version skew) are delivered and listed, never rendered and given no
// default place (C1.5).
import { planRounds } from "../../media/kton-web/base/plan/plan.js";
import type { Loaded, MirrorPackage, SlotEntry } from "../packages/model.js";
import type { Plan, Term } from "./host.js";
import { ROW_ONLY, termsOf } from "./host.js";
import type { BoundTerm } from "../transport/port.js";

export const SLOTS = ["activity", "home-tile", "status-item", "review-view", "record-view", "run-action", "finding-source", "material-editor"] as const;
/** Slots this shell renders in PR 2. finding-source (C3) and material-editor (after P5) are listed, not shown. */
export const RENDERED = ["activity", "home-tile", "status-item", "review-view", "record-view", "run-action"] as const;

export interface Subject {
  readonly kind: "claim" | "foton" | "scope";
  readonly iri: string;
  readonly id: string;
  readonly claim?: string;
  readonly type?: string;
  readonly path?: string;
  readonly scope?: string;
}

/** Does an entry apply to this subject? `when` = {kind, type?}; no `when` applies to none (a viewer needs one). */
export function applies(e: SlotEntry, s: Subject): boolean {
  return !!e.when && e.when.kind === s.kind && (e.when.type === undefined || e.when.type === s.type);
}

/**
 * An `activity` entry that names a composition and no area (C2.1: a place of its own, a view not hung on a proposal
 * or a record). Its subject is the place itself ({kind: scope}), so it needs `when: {kind: "scope"}`.
 */
export const isView = (e: SlotEntry): boolean => e.slot === "activity" && !!e.composition && !e.area && e.when?.kind === "scope";

/**
 * open@1 `view:<package>` or `view:<package>/<its entry's file>` (a row of one package opens another package's view): the view of an
 * admitted package it names, or why there is none (a string); undefined: no such target, the shell goes on. A name is only looked
 * up among the views listed, never read as a path. A package with several views must say which.
 */
export function viewOf(uri: unknown, entries: readonly SlotEntry[]): SlotEntry | string | undefined {
  if (typeof uri !== "string" || !uri.startsWith("view:")) return undefined;
  const name = uri.slice("view:".length);
  const views = entries.filter(isView);
  const exact = views.find((e) => `${e.package}/${e.file}` === name);
  if (exact) return exact;
  const of = views.filter((e) => e.package === name);
  if (of.length > 1) return `${name} has ${of.length} views: name one of ${of.map((e) => `view:${e.package}/${e.file}`).join(", ")}`;
  return of[0] ?? `no installed and accepted package has the view ${name || "(no name)"}`;
}

/** A package name against a pattern in which `*` stands for any characters; everything else is literal, the whole name must match. */
export function nameMatches(pattern: string, name: string): boolean {
  const [first = "", ...rest] = pattern.split("*");
  const last = rest.pop();
  if (last === undefined) return name === pattern;
  const end = name.length - last.length;
  if (end < first.length || !name.startsWith(first) || !name.endsWith(last)) return false;
  let at = first.length;
  for (const part of rest) {
    const i = name.indexOf(part, at);
    if (i < 0 || i + part.length > end) return false;
    at = i + part.length;
  }
  return true;
}

/** A package whose view the window has shown, and when the package was first sealed (absent: the listing gave no date). */
export interface ShownView {
  readonly package: string;
  readonly sealedAt?: string;
}
export const newer = (a: ShownView, b: ShownView): boolean => {
  const at = (v: ShownView): number => {
    const n = Date.parse(v.sealedAt ?? "");
    return Number.isFinite(n) ? n : -Infinity;
  };
  return at(a) > at(b) || (at(a) === at(b) && a.package > b.package);
};

/**
 * The view that opens by itself (kton.home.openViewOnStart): of the packages whose name matches and whose view was not shown yet, the
 * newest, when it is newer than every matching one shown. So a corrected older package (sealed again) does not hold a new one back, and
 * older ones not shown do not come up one per start. Newer: first sealed later (`sealedAt` by package name); one
 * without a seal date is older than any with one, and of equal ones the name that sorts last is newer. `any`: whether a view matches at all.
 */
export function viewToOpen(entries: readonly SlotEntry[], pattern: string, sealedAt: (pkg: string) => string | undefined, shown: readonly ShownView[] = []): { readonly any: boolean; readonly entry?: SlotEntry } {
  const views = entries.filter((e) => isView(e) && nameMatches(pattern, e.package));
  const had = new Set(shown.map((v) => v.package));
  const dated = (e: SlotEntry): ShownView => {
    const at = sealedAt(e.package);
    return at ? { package: e.package, sealedAt: at } : { package: e.package };
  };
  let best: SlotEntry | undefined;
  for (const e of views) if (!had.has(e.package) && (!best || newer(dated(e), dated(best)))) best = e;
  if (!best) return { any: views.length > 0 };
  const candidate = dated(best);
  return shown.every((v) => !nameMatches(pattern, v.package) || newer(candidate, v)) ? { any: true, entry: best } : { any: true };
}

/** Entries the shell renders, and the ones it only lists (unknown or not yet rendered slot names). */
export function partition(entries: readonly SlotEntry[]): { rendered: SlotEntry[]; listed: Array<SlotEntry & { why: string }> } {
  const rendered: SlotEntry[] = [];
  const listed: Array<SlotEntry & { why: string }> = [];
  for (const e of entries) {
    // a claim-check is no view and no button: it belongs to the Claim page (claim-checks.ts), so it is neither rendered here nor "listed, not rendered"
    if (e.slot === "claim-check") continue;
    if ((RENDERED as readonly string[]).includes(e.slot)) rendered.push(e);
    else listed.push({ ...e, why: (SLOTS as readonly string[]).includes(e.slot) ? `slot ${e.slot} is not shown by this shell yet` : `unknown slot ${e.slot}: delivered, not rendered` });
  }
  return { rendered, listed };
}

/** The composition an entry shows: {package, composition} plus the packages to plan with (with a written one added). */
export function compositionOf(e: SlotEntry, loaded: Loaded): { ref: { package: string; composition: string }; packages: Record<string, MirrorPackage> } {
  if (e.composition) return { ref: { package: e.package, composition: e.composition }, packages: { ...loaded.packages } };
  const pkg = loaded.packages[e.package];
  if (!pkg) throw new Error(`${e.package} is not loaded`);
  if (!e.viewer) throw new Error(`${e.package}/${e.file} names neither a composition nor a viewer`);
  // the package's block on that viewer: the entry names the viewer, the block carries the pin and the types
  const viewer = e.viewer;
  const block = Object.entries(pkg.blocks).find(([name, b]) => (b.decl["viewer"] as { viewer?: string }).viewer === viewer || name === viewer || pkg.viewers[viewer]?.tree === (b.decl["viewer"] as { tree?: string }).tree);
  if (!block) throw new Error(`${e.package}/${e.file}: the package has no block on viewer ${e.viewer}`);
  const control = e.control ? pkg.controls[e.control] : undefined;
  if (e.control && !control) throw new Error(`${e.package}/${e.file}: the package has no control ${e.control}`);
  const kind = control ? ((control.decl["kind"] ?? "decision") === "record" ? "record" : "sign") : undefined;
  const name = `slot:${e.file}`;
  const use: Record<string, unknown> = { id: "view", use: block[0], ...(e.query ? { query: e.query } : {}), ...(e.inputs && e.query ? { params: e.inputs } : {}) };
  if (control && e.control) use["acts"] = [{ intent: kind, label: e.label, control: e.control }];
  const decl = { composition: name, kind: "view", parts: [{ id: "main", heading: e.label, blocks: [use] }] };
  const text = JSON.stringify(decl);
  const written = { ...pkg, compositions: { ...pkg.compositions, [name]: { decl, hash: `slot:${e.package}/${e.file}`, text } } };
  return { ref: { package: e.package, composition: name }, packages: { ...loaded.packages, [e.package]: written } };
}

/** Plan a composition of the given packages for a subject, with the root's params (terms). */
export async function planComposition(ref: { package: string; composition: string }, packages: Readonly<Record<string, MirrorPackage>>, subject: Subject, params: Readonly<Record<string, Term>>, identityName: string, query: (pkg: string, name: string, terms: Record<string, BoundTerm>) => Promise<unknown>): Promise<Plan> {
  const mirrorSubject = { iri: subject.iri, id: subject.id, ...(subject.claim ? { claim: subject.claim } : {}), kind: subject.kind, ...(subject.scope ? { scope: subject.scope } : {}) };
  return (await planRounds(ref, mirrorSubject, {}, packages, { identity: { name: identityName }, params }, async (n: { query: { package: string; name: string }; params: Record<string, Term> }) => {
    const r = (await query(n.query.package, n.query.name, termsOf(n.params))) as { results?: { bindings?: unknown[] } };
    return r.results?.bindings ?? [];
  })) as unknown as Plan;
}

/** Plan an entry for a subject: compose rounds answered with named queries through the transport. */
export async function planEntry(e: SlotEntry, subject: Subject, loaded: Loaded, identityName: string, query: (pkg: string, name: string, terms: Record<string, BoundTerm>) => Promise<unknown>, builtin?: MirrorPackage): Promise<Plan> {
  const { ref, packages: own } = compositionOf(e, loaded);
  // the workbench's own blocks are there for every composition, as the package "@workbench"
  const packages = builtin ? { ...own, [builtin.name]: builtin } : own;
  // a subject without a claim (a view's own place) plans its acts about ROW_ONLY: the JS mirror needs a claim for a
  // sign/record act, ktonpkg does not; the host signs such an act only about a row the block was shown (option target)
  const mirrorSubject = { iri: subject.iri, id: subject.id, claim: subject.claim ?? ROW_ONLY };
  return (await planRounds(ref, mirrorSubject, {}, packages, { identity: { name: identityName } }, async (n: { query: { package: string; name: string }; params: Record<string, Term> }) => {
    const r = (await query(n.query.package, n.query.name, termsOf(n.params))) as { results?: { bindings?: unknown[] } };
    return r.results?.bindings ?? [];
  })) as unknown as Plan;
}

/** A home-tile or status-item: its query's one number, or why there is none (an error tile, C2.1). */
export function oneNumber(answer: unknown): { n: number } | { why: string } {
  const b = (answer as { results?: { bindings?: Array<Record<string, { value?: string }>> } }).results?.bindings ?? [];
  const vals = b.length === 1 ? Object.values(b[0] ?? {}) : [];
  if (b.length !== 1 || vals.length !== 1) return { why: `the query answers ${b.length} row(s) of ${vals.length || "?"} value(s), not one number` };
  const n = Number(vals[0]?.value);
  return Number.isFinite(n) ? { n } : { why: `${JSON.stringify(vals[0]?.value)} is not a number` };
}

/**
 * A status-item whose query answers a `?text` column (a line, not a number): the line as the status bar shows it, and its
 * tooltip. `{col}` in the text is that column's value, `{col|time}` its time of day (hh:mm, this window's clock zone).
 * Freshness, when the row says it: `?checkedAt` (when the source last looked) and `?staleAfterMinutes`; a check older than
 * that shows `?staleText` (default "status check stopped") with the time of the last check, never the stale line as if it
 * were current. Several rows: their lines joined with " · ". No `text` column: undefined (a number item, oneNumber).
 */
export function statusLine(answer: unknown, now: Date = new Date()): { text: string; tooltip: string; stale: boolean } | undefined {
  const b = (answer as { results?: { bindings?: Array<Record<string, { value?: string }>> } }).results?.bindings ?? [];
  if (!b.length || !b.every((r) => typeof r["text"]?.value === "string")) return undefined;
  const hhmm = (v: string) => {
    const d = new Date(v);
    return Number.isNaN(d.getTime()) ? v : `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
  };
  let stale = false;
  const lines = b.map((r) => {
    const v = (k: string) => r[k]?.value ?? "";
    const fill = (t: string) => t.replace(/\{([A-Za-z_][A-Za-z0-9_]*)(\|time)?\}/g, (_m, k: string, f?: string) => (f ? (v(k) ? hhmm(v(k)) : "?") : v(k)));
    const checked = v("checkedAt") ? new Date(v("checkedAt")) : undefined;
    const after = Number(v("staleAfterMinutes"));
    if (checked && !Number.isNaN(checked.getTime()) && Number.isFinite(after) && after > 0 && now.getTime() - checked.getTime() > after * 60_000) {
      stale = true;
      return `${fill(v("staleText") || "status check stopped")} (last check ${hhmm(v("checkedAt"))})`;
    }
    return fill(v("text"));
  });
  const tips = b.map((r) => (r["tooltip"]?.value ? r["tooltip"].value : Object.entries(r).filter(([k]) => !["text", "tooltip", "staleText", "staleAfterMinutes"].includes(k)).map(([k, x]) => `${k}: ${x.value ?? ""}`).join("\n")));
  return { text: lines.join(" · "), tooltip: tips.join("\n\n"), stale };
}
