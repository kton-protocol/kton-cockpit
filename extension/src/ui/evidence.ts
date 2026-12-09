// Evidence picked from a run's artifacts, never typed (B12). Pure functions: the rows option `pickArtifact` and the items of the quick pick.
//
// A rows use declares which field of an act is picked and from where: `pickArtifact: ["[control:]<field>|<package>/<query>|<param>=<column>[|many]"]`,
// e.g. "evidence|runs.pkg/artifacts-of-run|run=run": the act's field `evidence` is picked from the rows of that query, whose $run is the
// row's `run` column. `many` is a list field (several hashes, joined with a space).

import type { Row } from "./queries.js";

export interface PickDecl {
  readonly field: string;
  readonly package: string;
  readonly query: string;
  /** the query's $param that names the run (or test) */
  readonly param: string;
  /** the column of the act's row that holds its value */
  readonly column: string;
  readonly many: boolean;
}

const NAME = /^[A-Za-z_][A-Za-z0-9_]*$/;
const PKG = /^[A-Za-z0-9][A-Za-z0-9._-]*$/;

/** The declarations of an option value for one control, and what is wrong with the ones that are not well formed. */
export function parsePickArtifact(raw: unknown, control: string): { decls: PickDecl[]; errors: string[] } {
  const list = Array.isArray(raw) ? raw : typeof raw === "string" ? [raw] : [];
  const decls: PickDecl[] = [];
  const errors: string[] = [];
  for (const x of list) {
    if (typeof x !== "string") {
      errors.push(`pickArtifact: ${JSON.stringify(x)} is not a text`);
      continue;
    }
    const m = /^(?:([^:|]+):)?([^|]*)\|([^|]*)\|([^|]*?)(?:\|(many))?$/.exec(x.trim());
    const bad = (why: string) => errors.push(`pickArtifact ${JSON.stringify(x)}: ${why}; it reads "[control:]<field>|<package>/<query>|<param>=<column>[|many]"`);
    if (!m) {
      bad("not that shape");
      continue;
    }
    const [, ctl, field, source, bind, many] = m;
    if (ctl !== undefined && ctl !== control) continue; // another control's
    const s = /^([^/]+)\/([^/]+)$/.exec(source ?? "");
    const b = /^([^=]+)=([^=]+)$/.exec(bind ?? "");
    if (!field || !NAME.test(field)) bad("the field is not a name");
    else if (!s || !PKG.test(s[1] as string) || !/^[A-Za-z0-9][A-Za-z0-9._-]*$/.test(s[2] as string)) bad("the query is not <package>/<query>");
    else if (!b || !NAME.test(b[1] as string) || !NAME.test(b[2] as string)) bad("the binding is not <param>=<column>");
    else decls.push({ field, package: s[1] as string, query: s[2] as string, param: b[1] as string, column: b[2] as string, many: many === "many" });
  }
  return { decls, errors };
}

/** One entry of the pick. A separator has no value; a removed artifact has one but picking it refuses. */
export interface EvidenceItem {
  readonly kind: "none" | "item" | "separator";
  readonly label: string;
  readonly description?: string;
  /** a detail line under the label: none (the hash is in the label) */
  readonly detail?: string;
  /** the artifact's sha256 (an item) */
  readonly value?: string;
  readonly name?: string;
  readonly removed?: boolean;
  /** the artifact's other fields, for the hash check that follows a pick */
  readonly run?: string;
  readonly mediaType?: string;
  /** what kind of artifact it is (screenshot, trace, …), for the dialog's label */
  readonly artifactKind?: string;
  /** the artifact claim's id as `sha256:<hex>` (what a ref field takes) */
  readonly claim?: string;
}

/** A declaration resolved against the act's row: the run (and the row's own test) the pick reads, and how to ask for its rows. */
export interface ActPick {
  readonly field: string;
  readonly many: boolean;
  readonly run?: string;
  readonly test?: string;
  readonly rows: () => Promise<Row[]>;
  /** pickCommit: a commit field (D25 Q2): what the act's row names, the commits waiting for review, and the declaration's flags */
  readonly commit?: {
    readonly repo?: string;
    readonly commit?: string;
    readonly recent: boolean;
    readonly free: boolean;
    readonly waiting: () => Promise<ReadonlyArray<{ repo: string; commit: string; title: string; author: string; since: string; review: string }>>;
    readonly repos: () => ReadonlyArray<{ repo: string; head: string }>;
  };
}

/** A claim id of any form a query answers (`https://kton.dev/o/<hex>`, `sha256:<hex>`, the hex) as `sha256:<hex>`; undefined when it is none. */
export function claimIdOf(v: string | undefined): string | undefined {
  const hex = /(?:^|[/:])([0-9a-f]{64})$/i.exec((v ?? "").trim())?.[1];
  return hex ? `sha256:${hex.toLowerCase()}` : undefined;
}
export interface EvidencePick {
  readonly title: string;
  readonly placeholder: string;
  readonly items: readonly EvidenceItem[];
}

export const REMOVED_NOTE = "held a secret that couldn't be cleaned";
export const PICK_CAP = 500;
const REMOVED = /(^|\/)trace[^/]*\.zip\.REMOVED$/i;
const HASH = /^sha256:[0-9a-f]{64}$/;

/** 812 → "812 B", 2_100_000 → "2.0 MB" (1024-based, one decimal from KB up). */
export function humanSize(n: number): string {
  if (!Number.isFinite(n) || n < 0) return "";
  if (n < 1024) return `${Math.round(n)} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let v = n;
  let i = -1;
  do {
    v /= 1024;
    i++;
  } while (v >= 1024 && i < units.length - 1);
  return `${v.toFixed(1)} ${units[i]}`;
}

/** A run named in a title: its first 8 hex when it is one, else the run as it is (a short name). */
export function runLabel(run: string): string {
  const hex = /^(?:sha256:)?([0-9a-f]{8,})/i.exec(run)?.[1];
  return hex ? hex.slice(0, 8) : run.slice(0, 24);
}

/**
 * The items of the quick pick for one field, from the rows of the artifacts query: replaced artifacts and rows without a name or a
 * sha256 are left out; the row's own test first, then by name; "(none)" first for an optional field; removed traces last, under a
 * "Removed" separator; at most `cap` artifacts, with the number said in the placeholder.
 */
/**
 * Text from other people's claims and artifact names in a quick pick's label, description or detail: VS Code renders `$(icon)` in them, so each
 * `$(` is escaped with a backslash (`\$(`), the form its own `escapeIcons` writes. The pick shows the text as it was written.
 */
export const escapeIcons = (t: string): string => t.replace(/\$\(/g, "\\$(");

export function pickItems(rows: readonly Row[], o: { field: string; run: string; many: boolean; optional: boolean; test?: string; cap?: number }): EvidencePick {
  const cap = o.cap ?? PICK_CAP;
  const usable = rows.filter((r) => r["status"] !== "replaced" && (r["name"] ?? "") !== "" && HASH.test(r["sha256"] ?? ""));
  const own = (r: Row) => (o.test !== undefined && o.test !== "" && r["test"] === o.test ? 0 : 1);
  const order = (a: Row, b: Row) => own(a) - own(b) || (a["name"] ?? "").localeCompare(b["name"] ?? "") || (a["sha256"] ?? "").localeCompare(b["sha256"] ?? "");
  const total = usable.length;
  const sorted = [...usable.filter((r) => !REMOVED.test(r["name"] ?? "")).sort(order), ...usable.filter((r) => REMOVED.test(r["name"] ?? "")).sort(order)].slice(0, cap);
  const item = (r: Row): EvidenceItem => {
    const removed = REMOVED.test(r["name"] ?? "");
    const size = r["bytes"] !== undefined && r["bytes"] !== "" ? humanSize(Number(r["bytes"])) : "";
    return {
      kind: "item",
      // the 8 hex in the label: two artifacts of one name (a retry) differ visibly
      label: escapeIcons(`${r["name"]} · ${(r["sha256"] as string).slice(7, 15)}`),
      description: removed ? REMOVED_NOTE : escapeIcons([r["kind"], r["test"], size].filter((x) => x !== undefined && x !== "").join(" · ")),
      value: r["sha256"] as string,
      name: r["name"] as string,
      ...(removed ? { removed: true } : {}),
      run: o.run,
      ...(r["kind"] ? { artifactKind: r["kind"] } : {}),
      ...(claimIdOf(r["claim"]) ? { claim: claimIdOf(r["claim"]) as string } : {}),
      ...(r["mediaType"] ? { mediaType: r["mediaType"] } : {}),
    };
  };
  const live = sorted.filter((r) => !REMOVED.test(r["name"] ?? "")).map(item);
  const gone = sorted.filter((r) => REMOVED.test(r["name"] ?? "")).map(item);
  return {
    title: `Evidence for ${o.field} · run ${runLabel(o.run)}${o.many ? " · pick several" : ""}`,
    placeholder: total > cap ? `${cap} of ${total} shown; type to filter` : "Type to filter by name",
    items: [...(o.optional ? [{ kind: "none", label: "(none)" } as EvidenceItem] : []), ...live, ...(gone.length ? [{ kind: "separator", label: "Removed" } as EvidenceItem, ...gone] : [])],
  };
}
