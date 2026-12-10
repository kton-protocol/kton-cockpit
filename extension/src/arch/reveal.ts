// open@1 for the architecture view (spec G1): a package, composition, block, template or query is shown read-only as
// the text the cockpit's checked members hold. The rules:
//   1. the package must be one of the loaded (admitted, checked) packages, by name: never a path, never a fetch;
//   2. the member must be one that package holds, by its own name: a name is only ever looked up, never joined into a path;
//   3. what is shown is what was loaded through `ui cat` and hash-checked at load (model.ts); nothing is read again;
//   4. any other combination is refused with the reason named.
// A target arrives as the row's `arch:<kind>/<package>/<name>` (the rows block opens a column's value as `uri`), or as
// the object a block passes: {package, composition|block|template|query}, {package}, {scope}.
import type { Loaded } from "../packages/model.js";
import { sealedDate, type UiListing } from "../packages/listing.js";

export const KINDS = ["package", "composition", "block", "template", "query", "scope", "claim", "claimpage"] as const;
export type ArchKind = (typeof KINDS)[number];
export interface ArchTarget {
  readonly kind: ArchKind;
  /** the package's name (absent for a scope) */
  readonly package?: string;
  /** the member's name, or the scope's label or seed id, or a claim's 64 hex */
  readonly name?: string;
}

export interface Reveal {
  /** `<package>/<kind>/<name>` */
  readonly title: string;
  readonly text: string;
  readonly language: "json" | "sparql" | "plaintext";
}

/**
 * Is this open target the architecture view's? undefined: not ours (the shell goes on); a string: ours, and refused
 * for that reason; else the target.
 */
export function archTargetOf(target: Readonly<Record<string, unknown>>): ArchTarget | string | undefined {
  const uri = target["uri"];
  if (typeof uri === "string" && uri.startsWith("arch:")) {
    const m = /^arch:([a-z]+)\/(.*)$/.exec(uri);
    if (!m || !(KINDS as readonly string[]).includes(m[1] as string)) return `${uri} is not a target of this view`;
    const kind = m[1] as ArchKind;
    const rest = m[2] as string;
    if (kind === "claim" || kind === "claimpage") return /^[0-9a-f]{64}$/.test(rest) ? { kind, name: rest } : `${uri} is not a claim id`;
    if (kind === "scope" || kind === "package") return rest ? (kind === "scope" ? { kind, name: rest } : { kind, package: rest }) : `${uri} names nothing`;
    const slash = rest.indexOf("/");
    const pkg = slash < 0 ? "" : rest.slice(0, slash);
    const name = slash < 0 ? "" : rest.slice(slash + 1);
    return pkg && name ? { kind, package: pkg, name } : `${uri} needs a package and a name`;
  }
  const kinds = (["composition", "block", "template", "query", "scope"] as const).filter((k) => target[k] !== undefined);
  if (kinds.length === 0 && target["package"] === undefined) return undefined;
  if (uri !== undefined || target["hash"] !== undefined || target["id"] !== undefined || target["source"] !== undefined || target["artifact"] !== undefined) return undefined;
  const pkg = target["package"];
  if (kinds.length > 1) return `a target names one of ${kinds.join(", ")}, not ${kinds.length}`;
  if (pkg !== undefined && typeof pkg !== "string") return "package must be a name";
  const k = kinds[0];
  if (!k) return typeof pkg === "string" && pkg ? { kind: "package", package: pkg } : "package must be a name";
  const name = target[k];
  if (typeof name !== "string" || !name) return `${k} must be a name`;
  if (k === "scope") return pkg === undefined ? { kind: "scope", name } : "a scope has no package";
  return typeof pkg === "string" && pkg ? { kind: k, package: pkg, name } : `${k} ${name} needs its package`;
}

const own = <T>(o: Readonly<Record<string, T>>, k: string): T | undefined => (Object.prototype.hasOwnProperty.call(o, k) ? o[k] : undefined);
const json = (v: unknown): string => `${JSON.stringify(v, null, 2)}\n`;
const base = (n: string): string => n.slice(n.lastIndexOf("/") + 1);

/** The read-only text of a target, or why it is not opened. A scope is not handled here (it is a claims list). */
export function revealText(t: ArchTarget, loaded: Loaded, listing: UiListing | undefined): Reveal | string {
  if (t.kind === "scope" || t.kind === "claim" || t.kind === "claimpage") return `the claims of a ${t.kind === "scope" ? "scope" : "claim"} are not shown as a declaration`;
  const pkgName = t.package ?? "";
  const pkg = own(loaded.packages, pkgName);
  if (!pkg) return `${pkgName === "" ? "(no package)" : pkgName} is not admitted here, so nothing of it is shown`;
  if (t.kind === "package") {
    // the loaded revision's row first: with two versions of a name, the first row may be the one not loaded
    const row = listing?.packages.find((p) => p.name === pkgName && p.revision === pkg.revision) ?? listing?.packages.find((p) => p.name === pkgName && p.package === pkg.id) ?? listing?.packages.find((p) => p.name === pkgName);
    const summary = {
      package: pkg.name,
      id: pkg.id,
      revision: pkg.revision,
      // the day the revision was sealed, as signed (display only); absent when the listing gave none
      ...(sealedDate(row?.sealedAt) ? { sealed: sealedDate(row?.sealedAt) } : {}),
      label: row?.label ?? "",
      source: row?.source ?? null,
      requires: row?.requires ?? null,
      members: (row?.members ?? []).map((m) => ({ role: m.role, name: m.name, hash: m.hash })),
    };
    return { title: `${pkg.name}/package`, text: json(summary), language: "json" };
  }
  const name = t.name ?? "";
  const title = `${pkg.name}/${t.kind}/${name}`;
  const pick = <V>(m: Readonly<Record<string, V>>): V | undefined => own(m, name) ?? (name.includes("/") ? own(m, base(name)) : undefined);
  switch (t.kind) {
    case "composition": {
      const c = pick(pkg.compositions);
      return c ? { title, text: c.text.endsWith("\n") ? c.text : `${c.text}\n`, language: "json" } : `${pkg.name} has no composition ${name}`;
    }
    case "block": {
      const b = pick(pkg.blocks);
      return b ? { title, text: json(b.decl), language: "json" } : `${pkg.name} has no block ${name}`;
    }
    case "template": {
      const x = pick(pkg.templates);
      return x ? { title, text: json(x.decl), language: "json" } : `${name} is not a template ${pkg.name} brings`;
    }
    case "query": {
      const q = pick(pkg.queries);
      return q ? { title, text: q.text.endsWith("\n") ? q.text : `${q.text}\n`, language: "sparql" } : `${pkg.name} has no query ${name}`;
    }
  }
}
