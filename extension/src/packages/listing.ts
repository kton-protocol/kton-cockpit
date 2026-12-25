// `cockpit ui list --json` (C2.4): what the installed packages declare for a frontend. The shell reads
// declarations from here, never from package folders, and every package byte it loads it checks by hash.
//
// cockpit v0.5.4 (#170): {packages: [{name, package, revision, label, dir, allowed, ui[], blocks[], compositions[],
// members[], refused[]}]}. Declarations and members are listed only for a package a frontend may use (admitted,
// passing its check); the others come with refused or allowed: false, not hidden. ui entries are named by their
// path (ui/<name>.json), compositions carry their hash, members {role, name, hash} are fetched with `ui cat`.
import { TransportError } from "../transport/port.js";

export interface UiWhen {
  readonly kind: string;
  readonly type?: string;
}
export interface UiEntry {
  readonly file: string;
  readonly slot: string;
  readonly label: string;
  readonly when?: UiWhen;
  readonly query?: string;
  readonly viewer?: string;
  readonly control?: string;
  readonly ray?: string;
  readonly composition?: string;
  readonly inputs?: Readonly<Record<string, string>>;
  readonly order?: number;
  /** an `activity` entry's QM area (C3.2, ktonpkg v0.9.3): every name in it is the package's (or the named one's) */
  readonly area?: AreaDecl;
  /** a review-view / record-view entry's scopes (ktonpkg v0.9.11, the area's shape): its acts sign into `records` */
  readonly scopes?: ScopesDecl;
}
export interface ScopesDecl {
  readonly records?: string;
  readonly reads?: readonly string[];
  /** ktonpkg #16: the entry's queries are narrowed to `records` and `reads` (opt-in; absent: the view reads wide) */
  readonly narrow?: boolean;
}
export interface AreaDecl {
  readonly scopes?: ScopesDecl;
  readonly record?: string;
  readonly raci?: string;
  readonly training?: string;
  readonly approvals?: string;
  readonly history?: string;
  readonly params?: Readonly<Record<string, string>>;
  readonly actions?: readonly string[];
  readonly documents?: readonly string[];
  readonly governing?: string;
  readonly findings?: { readonly package: string; readonly rules: readonly string[] };
}
export interface Member {
  readonly role: string;
  /** the member's name within its role: a file name without extension, or <viewer>/<path> for a viewer file */
  readonly name: string;
  readonly hash: string;
}
export interface Refusal {
  readonly file: string;
  readonly code: string;
  readonly reason: string;
}
/** Where a package's revision was built from (ktonpkg Revision.Source): a git commit, optionally a path in it. */
export interface UiSource {
  readonly repo?: string;
  readonly commit: string;
  readonly path?: string;
  readonly dirty?: boolean;
}
/** A package a package declares it needs (requires.json): solid edges of the architecture view. */
export interface UiRequire {
  readonly package: string;
  readonly at?: string;
  readonly head?: string;
  readonly why?: string;
}
/** A place a package's compositions name another package: dashed edges. */
export interface UiReference {
  readonly where: string;
  readonly what: string;
  readonly name: string;
  readonly package: string;
  readonly at?: string;
  readonly head?: string;
}
const SEALED_AT = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/;
/** The date a revision was sealed, as a short date (the day as signed, no time zone conversion: "2026-12-03"); "" when the listing gave none. */
export const sealedDate = (at: string | undefined): string => (at && SEALED_AT.test(at) ? at.slice(0, 10) : "");

/**
 * The day of `sealedDate` as the workbench writes a day in prose, local form first: "2026-12-03" -> "03.12.2026". The digits are the ones signed (the day as signed, no zone
 * conversion, no Date); anything that is not an ISO day is "". Raw values (a JSON summary) keep the ISO form.
 */
export const dayLocal = (isoDay: string | undefined): string => {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(isoDay ?? "");
  return m ? `${m[3]}.${m[2]}.${m[1]}` : "";
};

export interface UiPackage {
  readonly name: string;
  readonly package: string;
  readonly revision: string;
  readonly label: string;
  readonly dir: string;
  readonly allowed: boolean;
  /** the cockpit's mark for the install of a name that is used (kton-cockpit: packages.Usable, coming to ui list): see `pickVersion` */
  readonly usable?: boolean;
  /**
   * When the seal claim of this revision was signed (RFC 3339, as signed: kton-cockpit #543, beside `seal`). The chain orders
   * revisions, never this date: no revision is picked or sorted by it. One place compares it between packages, to choose
   * which view opens by itself on start (viewToOpen, kton.home.openViewOnStart); elsewhere it is display only. Absent: an older cockpit, or a seal that carries none.
   */
  readonly sealedAt?: string;
  readonly ui: readonly UiEntry[];
  readonly blocks: readonly Readonly<Record<string, unknown>>[];
  readonly compositions: readonly Readonly<Record<string, unknown>>[];
  readonly refused: readonly Refusal[];
  readonly members: readonly Member[];
  /**
   * cockpit v0.5.13 (G7): listed under the same rule as the declarations. null = not listed (the package is not
   * admitted, fails its check, or has none: a revision from before the field, or a folder outside git for `source`);
   * absent = a cockpit that does not list them. Never read as "empty".
   */
  readonly source?: UiSource | null;
  readonly requires?: readonly UiRequire[] | null;
  readonly references?: readonly UiReference[] | null;
  /**
   * The package's host sources (`ui list`, cockpit ui-host-sources): each {id, format, columns?, read?}. Read as objects and
   * kept; nothing reads them yet (a package's host act needs only the window's own config).
   */
  readonly hostSources?: readonly Readonly<Record<string, unknown>>[] | null;
}
export interface UiListing {
  readonly packages: readonly UiPackage[];
}

const HASH = /^sha256:[0-9a-f]{64}$/;
const bad = (what: string): never => {
  throw new TransportError(`ui list: ${what}`, 0, "");
};
const str = (o: Record<string, unknown>, k: string, what: string, optional = false): string | undefined => {
  const v = o[k];
  if (v === undefined && optional) return undefined;
  if (typeof v !== "string") return bad(`${what}.${k} must be a string`);
  return v;
};
// v0.5.2 writes null for declarations it could not read (the reason is under refused): nothing to load
const list = (v: unknown, what: string): unknown[] => (v === undefined || v === null ? [] : Array.isArray(v) ? v : bad(`${what} must be a list`));
const obj = (v: unknown, what: string): Record<string, unknown> => (typeof v === "object" && v !== null && !Array.isArray(v) ? (v as Record<string, unknown>) : bad(`${what} must be an object`));

const strings = (v: unknown, what: string): string[] => list(v, what).map((x, i) => (typeof x === "string" ? x : bad(`${what}[${i}] must be a string`)));
/** A scopes object (an area's, or a review-view / record-view entry's since ktonpkg v0.9.11), shape-checked. */
function scopesOf(v: unknown, w: string): ScopesDecl {
  const s = obj(v, w);
  if (s["narrow"] !== undefined && typeof s["narrow"] !== "boolean") bad(`${w}.narrow must be a boolean`);
  return { ...(s["records"] !== undefined ? { records: str(s, "records", w) as string } : {}), ...(s["reads"] !== undefined ? { reads: strings(s["reads"], `${w}.reads`) } : {}), ...(s["narrow"] === true ? { narrow: true } : {}) };
}
/** An area object (C3.2): every field the shell reads, shape-checked; unknown fields are not read. */
function areaOf(v: unknown, w: string): AreaDecl {
  const a = obj(v, w);
  const s = a["scopes"] === undefined ? undefined : scopesOf(a["scopes"], `${w}.scopes`);
  const params = a["params"] === undefined ? undefined : obj(a["params"], `${w}.params`);
  if (params) for (const [k, x] of Object.entries(params)) if (typeof x !== "string" || !/^[A-Za-z_]\w*$/.test(k)) bad(`${w}.params.${k} must name a $VAR and a string source`);
  const f = a["findings"] === undefined ? undefined : obj(a["findings"], `${w}.findings`);
  const one = (k: string) => str(a, k, w, true);
  const out: AreaDecl = {
    ...(s ? { scopes: s } : {}),
    ...Object.fromEntries((["record", "raci", "training", "approvals", "history", "governing"] as const).filter((k) => a[k] !== undefined).map((k) => [k, one(k)])),
    ...(params ? { params: params as Record<string, string> } : {}),
    ...(a["actions"] !== undefined ? { actions: strings(a["actions"], `${w}.actions`) } : {}),
    ...(a["documents"] !== undefined ? { documents: strings(a["documents"], `${w}.documents`) } : {}),
    ...(f ? { findings: { package: str(f, "package", `${w}.findings`) as string, rules: strings(f["rules"], `${w}.findings.rules`) } } : {}),
  };
  return out;
}

const optStr = (o: Record<string, unknown>, k: string, w: string): Record<string, string> => (o[k] === undefined ? {} : { [k]: str(o, k, w) as string });
/** `source`, `requires`, `references`: absent stays absent, null stays null, a list or object is shape-checked. */
function sourceOf(v: unknown, w: string): UiSource | null | undefined {
  if (v === undefined || v === null) return v;
  const o = obj(v, w);
  return { ...optStr(o, "repo", w), commit: str(o, "commit", w) as string, ...optStr(o, "path", w), ...(typeof o["dirty"] === "boolean" ? { dirty: o["dirty"] } : {}) };
}
function requiresOf(v: unknown, w: string): UiRequire[] | null | undefined {
  if (v === undefined || v === null) return v;
  return list(v, w).map((r, i) => {
    const o = obj(r, `${w}[${i}]`);
    return { package: str(o, "package", `${w}[${i}]`) as string, ...optStr(o, "at", `${w}[${i}]`), ...optStr(o, "head", `${w}[${i}]`), ...optStr(o, "why", `${w}[${i}]`) };
  });
}
function referencesOf(v: unknown, w: string): UiReference[] | null | undefined {
  if (v === undefined || v === null) return v;
  return list(v, w).map((r, i) => {
    const o = obj(r, `${w}[${i}]`);
    const x = `${w}[${i}]`;
    return { where: str(o, "where", x) as string, what: str(o, "what", x) as string, name: str(o, "name", x) as string, package: str(o, "package", x) as string, ...optStr(o, "at", x), ...optStr(o, "head", x) };
  });
}

/** The shape check for every field the shell reads (review check 5). Unknown fields are kept, not read. */
export function assertUiListing(v: unknown): UiListing {
  const top = obj(v, "the answer");
  const packages = list(top["packages"], "packages").map((raw, i) => {
    const p = obj(raw, `packages[${i}]`);
    const what = `packages[${i}]`;
    const refused = list(p["refused"], `${what}.refused`).map((r, j) => {
      const o = obj(r, `${what}.refused[${j}]`);
      return { file: str(o, "file", `${what}.refused[${j}]`) ?? "", code: str(o, "code", `${what}.refused[${j}]`) ?? "", reason: str(o, "reason", `${what}.refused[${j}]`) ?? "" };
    });
    // a package that fails its check may have no name or revision: it is shown by its dir and refusals
    const failed = refused.some((r) => r.file === "");
    const ui = list(p["ui"], `${what}.ui`).map((r, j) => {
      const o = obj(r, `${what}.ui[${j}]`);
      const w = `${what}.ui[${j}]`;
      const when = o["when"] === undefined ? undefined : obj(o["when"], `${w}.when`);
      const inputs = o["inputs"] === undefined ? undefined : obj(o["inputs"], `${w}.inputs`);
      if (inputs) for (const [k, x] of Object.entries(inputs)) if (typeof x !== "string") bad(`${w}.inputs.${k} must be a string`);
      if (o["order"] !== undefined && typeof o["order"] !== "number") bad(`${w}.order must be a number`);
      const e: UiEntry = {
        file: str(o, "file", w) ?? "",
        slot: str(o, "slot", w) ?? "",
        label: str(o, "label", w) ?? "",
        ...(when ? { when: { kind: str(when, "kind", `${w}.when`) ?? "", ...(when["type"] !== undefined ? { type: str(when, "type", `${w}.when`) ?? "" } : {}) } } : {}),
        ...Object.fromEntries((["query", "viewer", "control", "ray", "composition"] as const).filter((k) => o[k] !== undefined).map((k) => [k, str(o, k, w)])),
        ...(inputs ? { inputs: inputs as Record<string, string> } : {}),
        ...(typeof o["order"] === "number" ? { order: o["order"] } : {}),
        ...(o["area"] !== undefined ? { area: areaOf(o["area"], `${w}.area`) } : {}),
        ...(o["scopes"] !== undefined ? { scopes: scopesOf(o["scopes"], `${w}.scopes`) } : {}),
      };
      return e;
    });
    const members = list(p["members"], `${what}.members`).map((r, j) => {
      const o = obj(r, `${what}.members[${j}]`);
      const m = { role: str(o, "role", `${what}.members[${j}]`) ?? "", name: str(o, "name", `${what}.members[${j}]`) ?? "", hash: str(o, "hash", `${what}.members[${j}]`) ?? "" };
      if (!HASH.test(m.hash)) bad(`${what}.members[${j}].hash is not sha256:<hex>`);
      // a member name that is not a plain path refuses its package at load (model.ts), not the whole listing
      return m;
    });
    const source = sourceOf(p["source"], `${what}.source`);
    const requires = requiresOf(p["requires"], `${what}.requires`);
    const references = referencesOf(p["references"], `${what}.references`);
    return {
      name: str(p, "name", what, failed) ?? "",
      package: str(p, "package", what, failed) ?? "",
      revision: str(p, "revision", what, failed) ?? "",
      label: str(p, "label", what, failed) ?? "",
      dir: str(p, "dir", what) ?? "",
      allowed: typeof p["allowed"] === "boolean" ? p["allowed"] : bad(`${what}.allowed must be a boolean`),
      ...(typeof p["usable"] === "boolean" ? { usable: p["usable"] } : {}),
      ...(typeof p["sealedAt"] === "string" && SEALED_AT.test(p["sealedAt"]) && Number.isFinite(Date.parse(p["sealedAt"])) ? { sealedAt: p["sealedAt"] } : {}),
      ui,
      blocks: list(p["blocks"], `${what}.blocks`).map((b, j) => obj(b, `${what}.blocks[${j}]`)),
      compositions: list(p["compositions"], `${what}.compositions`).map((c, j) => obj(c, `${what}.compositions[${j}]`)),
      refused,
      members,
      ...(source !== undefined ? { source } : {}),
      ...(requires !== undefined ? { requires } : {}),
      ...(references !== undefined ? { references } : {}),
      // nothing reads them yet, so a shape this shell does not know is left out, never a refusal of the whole listing
      ...(Array.isArray(p["hostSources"]) ? { hostSources: p["hostSources"].filter((h): h is Record<string, unknown> => typeof h === "object" && h !== null && !Array.isArray(h)) } : {}),
    } satisfies UiPackage;
  });
  return { packages };
}
