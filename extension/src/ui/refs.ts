// References in prose (D25): the ids a person writes into a text field (a post's text, a note, a why) are found, resolved against what the
// window knows, and shown beside the text. Pure: nothing is asked of the cockpit here, and nothing is blocked.

const esc = (s: string): string => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;").replace(/'/g, "&#39;");

/** The template fields that hold prose: a string field (no fixed values) with one of these names gets "Insert reference…" and the check. */
export const PROSE_FIELDS: ReadonlySet<string> = new Set("text note why".split(" "));
export const isProseField = (name: string, f: { type?: string; values?: readonly string[] } | undefined): boolean => PROSE_FIELDS.has(name) && !f?.values && (f?.type === undefined || f.type === "string");

/** A ref field of a template (not `about`, which every claim has): it holds one full id, picked or typed. */
export const isRefField = (name: string, f: { type?: string } | undefined): boolean => name !== "about" && f?.type === "ref";

/** One id found in a text: `hex` is lowercase; `short` when it is a run of 7 to 63 hex characters that looks like an attempt at an id. */
export interface FoundRef {
  readonly hex: string;
  readonly short: boolean;
}

/**
 * The ids in a text, one per distinct value, in text order. Forms: `sha256:<64 hex>`, `https://kton.dev/o/<64 hex>`, a bare 64 hex, and a
 * shorter run. A shorter run counts as an attempt at an id (shown as "too short") only when it is 7 to 63 hex characters, has at least one
 * digit and at least one letter, stands alone (no letter or digit touching it) and is not a git commit id (40 hex: a commit is a legitimate
 * reference of its own and is not flagged). Words of hex letters ("decade"), numbers, dates and 6-character runs are never flagged.
 */
export function scanRefs(text: string): FoundRef[] {
  const out: FoundRef[] = [];
  const seen = new Set<string>();
  const add = (hex: string, short: boolean) => {
    const h = hex.toLowerCase();
    if (seen.has(h)) return;
    seen.add(h);
    out.push({ hex: h, short });
  };
  for (const m of text.matchAll(/(?:sha256:|https:\/\/kton\.dev\/o\/)?(?<![0-9A-Za-z])([0-9a-fA-F]{7,})(?![0-9A-Za-z])/g)) {
    const hex = m[1] as string;
    const prefixed = /^(?:sha256:|https:\/\/kton\.dev\/o\/)/.test(m[0]);
    if (hex.length === 64) add(hex, false);
    else if (hex.length === 40 && !prefixed) continue; // a git commit id
    else if (hex.length < 64 && /\d/.test(hex) && /[a-fA-F]/.test(hex)) add(hex, true);
  }
  return out;
}

/** What the window knows about an id: a claim (its title and kind) or an artifact (its name, kind and run). */
export interface KnownRef {
  readonly title: string;
  /** the muted part: "decision", "trace.zip · trace · run 1a2b3c4d" */
  readonly kind: string;
  readonly at?: string;
}
export type Known = ReadonlyMap<string, KnownRef>;

export interface RefLine {
  readonly chip: string;
  readonly state: "known" | "unknown" | "short";
  readonly title?: string;
  readonly kind?: string;
}

/** The lines for the ids in `text`: resolved against `known` only (no ask), a short run shown as such. */
export function resolveRefs(text: string, known: Known): RefLine[] {
  return scanRefs(text).map((r) => {
    if (r.short) return { chip: r.hex, state: "short" as const };
    const k = known.get(r.hex);
    return k ? { chip: r.hex.slice(0, 8), state: "known" as const, title: k.title, kind: k.kind } : { chip: r.hex.slice(0, 8), state: "unknown" as const };
  });
}

/** The lines of every prose field of a claim's fields, in field order then text order, one per distinct id. */
export function resolveFieldRefs(fields: Readonly<Record<string, string>>, tpl: { fields: Readonly<Record<string, { type?: string; values?: readonly string[] }>> } | undefined, known: Known): RefLine[] {
  const seen = new Set<string>();
  const out: RefLine[] = [];
  for (const [k, v] of Object.entries(fields)) {
    if (!isProseField(k, tpl?.fields[k] ?? { type: "string" })) continue;
    for (const l of resolveRefs(v, known)) {
      if (seen.has(l.chip)) continue;
      seen.add(l.chip);
      out.push(l);
    }
  }
  return out;
}

/** One line as text (the dialog's plain detail). */
export function refLineText(l: RefLine): string {
  if (l.state === "known") return `[${l.chip}] ${l.title ?? ""}${l.kind ? ` · ${l.kind}` : ""}`;
  if (l.state === "unknown") return `[${l.chip}] not a claim or artifact this window knows`;
  return `${l.chip} · too short to be an id`;
}

/** The lines as HTML (escaped): a chip, the title, the kind muted; unknown in the warning colour; a short run muted. */
export function refLinesHtml(lines: readonly RefLine[]): string {
  return lines
    .map((l) =>
      l.state === "known"
        ? `<div class="ref-line" data-ref="known"><span class="chip" title="sha256:${esc(l.chip)}">[${esc(l.chip)}]</span> <span>${esc(l.title ?? "")}</span>${l.kind ? ` <span class="muted">· ${esc(l.kind)}</span>` : ""}</div>`
        : l.state === "unknown"
        ? `<div class="ref-line warn" data-ref="unknown"><span class="chip">[${esc(l.chip)}]</span> not a claim or artifact this window knows</div>`
        : `<div class="ref-line muted" data-ref="short">${esc(l.chip)} · too short to be an id</div>`,
    )
    .join("");
}

/** What the sign dialog shows under the text: nothing when the text holds no id. */
export function refsSectionHtml(lines: readonly RefLine[] | undefined): string {
  return lines?.length ? `<section class="blk" data-testid="references"><h2>References in this text</h2>${refLinesHtml(lines)}</section>` : "";
}

/** The CSS for the lines (the page's own style block carries it). */
export const REFS_STYLE = ".ref-line{margin:2px 0;font-size:12px}.ref-line .chip{font-family:var(--vscode-editor-font-family);border-bottom:1px dotted var(--wb-muted)}.ref-pick{display:flex;gap:6px;align-items:center}.ref-pick input{flex:1;min-width:0}.evlabel{font-weight:600;margin-right:6px}.ref-line.warn{color:var(--vscode-editorWarning-foreground,#bf8803)}";

/** A candidate of the Insert pick. */
export interface RefCandidate {
  readonly hex: string;
  readonly title: string;
  readonly kind: string;
  /** ISO time, for newest first and the age */
  readonly at?: string;
  readonly group: "opened" | "claims" | "artifacts";
}
export const REF_GROUPS: ReadonlyArray<readonly [RefCandidate["group"], string]> = [
  ["opened", "Opened in this view"],
  ["claims", "Claims here"],
  ["artifacts", "Run artifacts"],
];

/** "2 h" from an ISO time (as the rows' age: now, min, h, d), "" when it is none. */
export function ageWords(at: string | undefined, now: number): string {
  const t = at ? Date.parse(at) : NaN;
  if (!Number.isFinite(t)) return "";
  const min = Math.max(0, Math.floor((now - t) / 60_000));
  if (min < 1) return "now";
  if (min < 60) return `${min} min`;
  const h = Math.floor(min / 60);
  return h < 24 ? `${h} h` : `${Math.floor(h / 24)} d`;
}

export interface RefPickItem {
  readonly kind: "separator" | "item";
  readonly label: string;
  readonly description?: string;
  readonly detail?: string;
  /** the full id, for an item */
  readonly hex?: string;
}

/** The pick: the three groups in order, each newest first, empty groups left out, one item per id within a group. */
export function refPickItems(cands: readonly RefCandidate[], now: number): RefPickItem[] {
  const out: RefPickItem[] = [];
  for (const [g, name] of REF_GROUPS) {
    const mine = cands.filter((c) => c.group === g);
    if (!mine.length) continue;
    const seen = new Set<string>();
    out.push({ kind: "separator", label: name });
    for (const c of [...mine].sort((a, b) => (Date.parse(b.at ?? "") || 0) - (Date.parse(a.at ?? "") || 0))) {
      if (seen.has(c.hex)) continue;
      seen.add(c.hex);
      const age = ageWords(c.at, now);
      out.push({ kind: "item", label: escapeIcons(c.title), description: escapeIcons(`${c.kind}${age ? ` · ${age}` : ""}`), detail: `sha256 ${c.hex.slice(0, 8)}`, hex: c.hex });
    }
  }
  return out;
}

/** What is inserted: the full id and a space. */
export const insertionOf = (hex: string): string => `sha256:${hex} `;

/**
 * What the person opened (run artifacts), newest first, at most `cap`: "Opened in this view" in the Insert pick. Kept in memory by the
 * extension, once, and handed to each workbench instance, so a settings change that rebuilds the workbench does not forget it. Never written to disk.
 */
export class OpenedRefs {
  private list: RefCandidate[] = [];
  constructor(private readonly cap = 50) {}
  add(c: RefCandidate): void {
    this.list = [c, ...this.list.filter((x) => x.hex !== c.hex)].slice(0, this.cap);
  }
  items(): readonly RefCandidate[] {
    return this.list;
  }
}
/** Text from others' claims and artifact names in a quick pick: VS Code draws `$(icon)`, so each `$(` gets a backslash (the form its own escapeIcons writes). */
export const escapeIcons = (t: string): string => t.replace(/\$\(/g, "\\$(");
