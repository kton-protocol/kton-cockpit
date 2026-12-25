// The architecture view's derivation: what the cockpit lists now (`ui list`, the loaded packages, `say/templates`,
// `ask/questions`), turned into the rows, the wiring trees and the package graph the view shows. Pure: no VS Code, no
// calls, nothing cached. Visibility rule: a package that is installed but not admitted, or refused, is a row with its
// state and nothing else; its blocks, compositions, templates and queries are neither listed nor counted.
import type { Control, Loaded } from "../packages/model.js";
import { sealedDate, type UiListing, type UiPackage, type UiReference, type UiRequire, type UiSource } from "../packages/listing.js";
import type { QueryInfo, TemplateInfo } from "../transport/port.js";

/** the manifest allows at most this many levels of nested parts */
export const MAX_DEPTH = 8;

export type PackageState = "admitted" | "installed, not loaded" | "not admitted" | "refused";

export interface Ref {
  readonly package: string;
  readonly name: string;
}
const keyOf = (r: Ref): string => `${r.package}/${r.name}`;

/** A use of a block, and where: composition › part › use. */
export interface UseSite {
  readonly composition: string;
  /** the part ids from the top, joined with " › " */
  readonly part: string;
  readonly use: string;
}

export interface ActInfo {
  readonly intent: string;
  readonly label: string;
  /** the control it names, resolved to its package; absent when the declaration names none */
  readonly control?: Ref;
  /** the template the control signs, as the loaded control names it */
  readonly template?: string;
  readonly kind?: "decision" | "record";
}

export interface UseNode {
  readonly id: string;
  readonly block: Ref;
  readonly viewer: string;
  readonly query?: Ref;
  readonly acts: readonly ActInfo[];
  /** event -> the composition var it feeds */
  readonly emits: Readonly<Record<string, string>>;
  /** the var.<name> reads in options and params */
  readonly reads: readonly string[];
  /** a use that repeats over a query's rows */
  readonly every: boolean;
}
export interface PartNode {
  readonly id: string;
  readonly heading: string;
  readonly uses: readonly UseNode[];
  readonly nested?: Ref;
  readonly parts: readonly PartNode[];
}

export interface CompositionRow {
  readonly key: string;
  readonly name: string;
  readonly package: string;
  readonly kind: string;
  readonly subject: string;
  readonly layout: string;
  readonly params: readonly string[];
  readonly vars: readonly string[];
  /** parts of the composition itself, nested ones included (not those of a composition it nests) */
  readonly partCount: number;
  readonly useCount: number;
  readonly tree: readonly PartNode[];
  /** the declaration is deeper than the manifest allows: the tree stops at MAX_DEPTH */
  readonly truncated: boolean;
  readonly hash: string;
  /** the slot entries that open it: `<slot> (ui/<file>)` */
  readonly openedFrom: readonly string[];
  /** the compositions that nest it */
  readonly usedIn: readonly string[];
  /** the scopes a narrowed entry opens it on (records, reads): what its queries read; empty for a wide view */
  readonly reads: readonly string[];
}

export interface BlockRow {
  readonly key: string;
  readonly name: string;
  readonly package: string;
  /** the last name segment of the pinned viewer (kton-web/table -> table) */
  readonly viewer: string;
  readonly requires: readonly string[];
  readonly optional: readonly string[];
  readonly options: Readonly<Record<string, string>>;
  readonly emits: Readonly<Record<string, string>>;
  readonly accepts: Readonly<Record<string, string>>;
  readonly pin: { readonly at: string; readonly tree: string };
  readonly hash: string;
  readonly usedBy: readonly UseSite[];
}

export interface TemplateRow {
  readonly name: string;
  readonly package?: string;
  readonly predicate?: string;
  readonly target?: string;
  readonly fields: ReadonlyArray<{ readonly name: string; readonly type: string; readonly required: boolean; readonly values?: readonly string[] }>;
  readonly hash?: string;
  readonly revision?: string;
  /** the controls that say it (admitted packages only) */
  readonly controls: readonly Control[];
  /** the uses whose acts sign it, through those controls */
  readonly acts: ReadonlyArray<UseSite & { readonly label: string }>;
  /** declared by the template (advisory): absent when it declares none */
  readonly signerRoles?: readonly string[];
  readonly scopes?: readonly string[];
  /** the cockpit lists it (say/templates); false: an admitted package declares it, the cockpit does not list it */
  readonly listed: boolean;
}

export interface QueryRow {
  readonly name: string;
  readonly package?: string;
  readonly parameters: readonly string[];
  readonly usedBy: readonly UseSite[];
  /** the cockpit lists it (ask/questions); false: an admitted package declares it, the cockpit does not list it */
  readonly listed: boolean;
}

export interface PackageEdge {
  readonly from: string;
  readonly to: string;
  readonly kind: "requires" | "references";
  /** requires: why; references: what and where */
  readonly note: string;
}

export interface PackageRow {
  readonly name: string;
  readonly id: string;
  readonly revision: string;
  readonly version: string;
  /** the day this revision was sealed (display only), "" when the listing had none */
  readonly sealed?: string;
  readonly dir: string;
  readonly state: PackageState;
  /** "installed, not loaded": the revision of the name that is loaded instead */
  readonly loadedRevision?: string;
  /** and the day that revision was sealed (display only), when the listing gave one */
  readonly loadedSealed?: string;
  readonly refused: ReadonlyArray<{ readonly file: string; readonly code: string; readonly reason: string }>;
  /** admitted packages only */
  readonly counts?: { readonly compositions: number; readonly blocks: number; readonly templates: number; readonly queries: number };
  readonly members?: Readonly<Record<string, number>>;
  /** the union of what its blocks require (capabilities) */
  readonly capabilities: readonly string[];
  readonly requires: readonly UiRequire[] | null;
  readonly source: UiSource | null;
  /** packages it references, and packages that reference it */
  readonly uses: readonly string[];
  readonly usedBy: readonly string[];
}

export interface Inventory {
  readonly packages: readonly PackageRow[];
  readonly compositions: readonly CompositionRow[];
  readonly blocks: readonly BlockRow[];
  readonly templates: readonly TemplateRow[];
  readonly queries: readonly QueryRow[];
  readonly edges: readonly PackageEdge[];
  readonly tiles: { readonly packages: number; readonly compositions: number; readonly blocks: number; readonly templates: number };
}

export interface InventoryInput {
  readonly listing: UiListing;
  readonly loaded: Loaded;
  readonly templates: readonly TemplateInfo[];
  readonly queries: readonly QueryInfo[];
}

// ---- reading a declaration (it was shape-checked by ktonpkg; here every access is guarded) ----

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);
const strs = (v: unknown): string[] => (Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : isObj(v) ? Object.keys(v) : []);
const strMap = (v: unknown): Record<string, string> => (isObj(v) ? Object.fromEntries(Object.entries(v).map(([k, x]) => [k, typeof x === "string" ? x : JSON.stringify(x)])) : {});

/** "name" (this package's) or {package, <field>: name}; undefined for anything else (an input reference, say). */
function refOf(v: unknown, field: "block" | "composition" | "query" | "control" | "name", own: string): Ref | undefined {
  if (typeof v === "string" && v) return { package: own, name: v };
  if (isObj(v) && typeof v["package"] === "string" && typeof v[field] === "string") return { package: v["package"], name: v[field] as string };
  return undefined;
}

/** The var names a value reads: `var.<name>` as a whole string, in options and params (any depth of strings). */
function varReads(v: unknown, out: Set<string>): void {
  if (typeof v === "string") {
    const m = /^var\.([A-Za-z_]\w*)$/.exec(v);
    if (m) out.add(m[1] as string);
  } else if (Array.isArray(v)) for (const x of v) varReads(x, out);
  else if (isObj(v)) for (const x of Object.values(v)) varReads(x, out);
}

const viewerForm = (pin: unknown): string => {
  const v = isObj(pin) && typeof pin["viewer"] === "string" ? pin["viewer"] : "";
  return v.slice(v.lastIndexOf("/") + 1);
};

interface Walk {
  readonly parts: number;
  readonly uses: number;
  readonly truncated: boolean;
}

function readActs(raw: unknown, own: string, loaded: Loaded): ActInfo[] {
  if (!Array.isArray(raw)) return [];
  return raw.filter(isObj).map((a) => {
    // the declaration's own forms: "name", {package, name}, or {control, from: {package, at, head}} (a foreign control)
    const from = isObj(a["from"]) && typeof a["from"]["package"] === "string" ? a["from"]["package"] : undefined;
    const c = a["control"];
    const control: Ref | undefined = typeof c === "string" && c ? { package: from ?? own, name: c } : isObj(c) && typeof c["package"] === "string" && typeof c["name"] === "string" ? { package: c["package"], name: c["name"] } : undefined;
    const loadedControl = control ? loaded.controls.get(keyOf(control)) : undefined;
    return {
      intent: typeof a["intent"] === "string" ? a["intent"] : "",
      label: typeof a["label"] === "string" ? a["label"] : "",
      ...(control ? { control } : {}),
      ...(loadedControl ? { template: loadedControl.template, kind: loadedControl.kind } : {}),
    };
  });
}

function readUse(u: Record<string, unknown>, own: string, loaded: Loaded): UseNode | undefined {
  const block = refOf(u["use"], "block", own);
  if (!block) return undefined;
  const reads = new Set<string>();
  varReads(u["options"], reads);
  varReads(u["params"], reads);
  const pin = loaded.packages[block.package]?.blocks[block.name]?.decl["viewer"];
  const q = refOf(u["query"], "query", own);
  return {
    id: typeof u["id"] === "string" ? u["id"] : "",
    block,
    viewer: viewerForm(pin),
    ...(q ? { query: q } : {}),
    acts: readActs(u["acts"], own, loaded),
    emits: strMap(u["emits"]),
    reads: [...reads].sort(),
    every: u["every"] !== undefined,
  };
}

function readPart(p: Record<string, unknown>, own: string, loaded: Loaded, depth: number, w: { parts: number; uses: number; truncated: boolean }): PartNode {
  w.parts++;
  const uses = (Array.isArray(p["blocks"]) ? p["blocks"] : []).filter(isObj).map((u) => readUse(u, own, loaded)).filter((u): u is UseNode => !!u);
  w.uses += uses.length;
  const sub = Array.isArray(p["parts"]) ? p["parts"].filter(isObj) : [];
  let parts: PartNode[] = [];
  if (depth >= MAX_DEPTH) {
    if (sub.length) w.truncated = true;
  } else parts = sub.map((c) => readPart(c, own, loaded, depth + 1, w));
  const nested = refOf(p["composition"], "composition", own);
  return { id: typeof p["id"] === "string" ? p["id"] : "", heading: typeof p["heading"] === "string" ? p["heading"] : "", uses, ...(nested ? { nested } : {}), parts };
}

/** Every use of a tree, with its part path. */
function* usesOf(tree: readonly PartNode[], path: string[] = []): Generator<{ readonly part: string; readonly use: UseNode }> {
  for (const p of tree) {
    const here = [...path, p.id];
    for (const use of p.uses) yield { part: here.join(" › "), use };
    yield* usesOf(p.parts, here);
  }
}

function* nestedOf(tree: readonly PartNode[]): Generator<Ref> {
  for (const p of tree) {
    if (p.nested) yield p.nested;
    yield* nestedOf(p.parts);
  }
}

const subjectOf = (d: Record<string, unknown>): string => {
  const s = d["subject"];
  if (!isObj(s) || typeof s["kind"] !== "string") return "";
  return typeof s["type"] === "string" ? `${s["kind"]}/${s["type"]}` : s["kind"];
};

const layoutOf = (d: Record<string, unknown>): string => (isObj(d["layout"]) && typeof d["layout"]["type"] === "string" ? d["layout"]["type"] : "stack");

/** Derive everything the view shows from what the cockpit listed now. */
export function deriveInventory(input: InventoryInput): Inventory {
  const { listing, loaded } = input;
  const pkgs = Object.values(loaded.packages);
  // what loading raised, per listing row (revision and dir): the listing's own refusals are the row's `refused` already, once
  const rowKey = (revision: string | undefined, dir: string | undefined): string => `${revision ?? ""}\0${dir ?? ""}`;
  const refusedAtLoad = new Map<string, Array<{ file: string; code: string; reason: string }>>();
  for (const r of loaded.refusals) if (r.atLoad) refusedAtLoad.set(rowKey(r.revision, r.dir), [...(refusedAtLoad.get(rowKey(r.revision, r.dir)) ?? []), { file: r.file, code: r.code, reason: r.reason }]);

  // ---- compositions and their uses ----
  const compositions: CompositionRow[] = [];
  const sites = { blocks: new Map<string, UseSite[]>(), queries: new Map<string, UseSite[]>() };
  const actSites = new Map<string, Array<UseSite & { label: string }>>();
  const nestedBy = new Map<string, Set<string>>();
  const openedFrom = new Map<string, string[]>();
  const narrowReads = new Map<string, string[]>();
  for (const e of loaded.entries) {
    if (!e.composition) continue;
    const k = `${e.package}/${e.composition}`;
    if (e.scopes?.narrow) narrowReads.set(k, [...new Set([...(narrowReads.get(k) ?? []), ...(e.scopes.records ? [e.scopes.records] : []), ...(e.scopes.reads ?? [])])]);
    openedFrom.set(k, [...(openedFrom.get(k) ?? []), `${e.slot} (ui/${e.file.replace(/^ui\//, "")})`]);
  }
  for (const p of pkgs) {
    for (const [name, c] of Object.entries(p.compositions)) {
      const d = c.decl;
      const w = { parts: 0, uses: 0, truncated: false };
      const tree = (Array.isArray(d["parts"]) ? d["parts"].filter(isObj) : []).map((x) => readPart(x, p.name, loaded, 1, w));
      const key = `${p.name}/${name}`;
      for (const { part, use } of usesOf(tree)) {
        const site: UseSite = { composition: key, part, use: use.id };
        const bk = keyOf(use.block);
        sites.blocks.set(bk, [...(sites.blocks.get(bk) ?? []), site]);
        if (use.query) sites.queries.set(keyOf(use.query), [...(sites.queries.get(keyOf(use.query)) ?? []), site]);
        for (const a of use.acts) if (a.template !== undefined && a.control) actSites.set(keyOf(a.control), [...(actSites.get(keyOf(a.control)) ?? []), { ...site, label: a.label }]);
      }
      for (const n of nestedOf(tree)) nestedBy.set(keyOf(n), new Set([...(nestedBy.get(keyOf(n)) ?? []), key]));
      compositions.push({
        key,
        name,
        package: p.name,
        kind: typeof d["kind"] === "string" ? d["kind"] : "",
        subject: subjectOf(d),
        layout: layoutOf(d),
        params: strs(d["params"]),
        vars: strs(d["vars"]),
        partCount: w.parts,
        useCount: w.uses,
        tree,
        truncated: w.truncated,
        hash: c.hash,
        openedFrom: [],
        usedIn: [],
        reads: [],
      });
    }
  }
  const compositionsOut = compositions
    .map((c) => ({ ...c, openedFrom: openedFrom.get(c.key) ?? [], reads: narrowReads.get(c.key) ?? [], usedIn: [...(nestedBy.get(c.key) ?? [])].sort() }))
    .sort((a, b) => a.key.localeCompare(b.key));

  // ---- blocks ----
  const blocks: BlockRow[] = [];
  const capabilities = new Map<string, Set<string>>();
  for (const p of pkgs) {
    for (const [name, b] of Object.entries(p.blocks)) {
      const d = b.decl;
      const pin = isObj(d["viewer"]) ? d["viewer"] : {};
      const requires = strs(d["requires"]);
      capabilities.set(p.name, new Set([...(capabilities.get(p.name) ?? []), ...requires]));
      blocks.push({
        key: `${p.name}/${name}`,
        name,
        package: p.name,
        viewer: viewerForm(d["viewer"]),
        requires,
        optional: strs(d["optional"]),
        options: strMap(d["options"]),
        emits: strMap(d["emits"]),
        accepts: Array.isArray(d["accepts"]) ? Object.fromEntries(strs(d["accepts"]).map((x) => [x, ""])) : strMap(d["accepts"]),
        pin: { at: typeof pin["at"] === "string" ? pin["at"] : "", tree: typeof pin["tree"] === "string" ? pin["tree"] : "" },
        hash: b.hash,
        usedBy: sites.blocks.get(`${p.name}/${name}`) ?? [],
      });
    }
  }
  blocks.sort((a, b) => a.key.localeCompare(b.key));

  // ---- each installed package's state, and what the cockpit lists of the visible ones ----
  // another allowed version of the name is the one in use: this row is installed, not loaded (its content is not the loaded package's)
  const unused = new Set((loaded.versions ?? []).flatMap((v) => v.others.map((r) => `${v.name}\0${r}`)));
  const stateOf = (p: UiPackage): { readonly state: PackageState; readonly refused: PackageRow["refused"] } => {
    // another revision of the name is the one loaded: this install is a version, not a refusal (even when the cockpit refused it as package.unusable)
    if (unused.has(`${p.name}\0${p.revision}`)) return { state: "installed, not loaded", refused: [] };
    const refused = [...p.refused, ...(refusedAtLoad.get(rowKey(p.revision, p.dir)) ?? [])];
    return { state: refused.length ? "refused" : !p.allowed ? "not admitted" : "admitted", refused };
  };
  // the cockpit lists the templates and queries of every package it allows, also of one this window refuses at load: the
  // visibility rule leaves those out (a package `ui list` does not name at all stays: nothing refused it)
  const admittedNames = new Set(listing.packages.filter((p) => stateOf(p).state === "admitted").map((p) => p.name));
  const hidden = new Set(listing.packages.map((p) => p.name).filter((n) => n && !admittedNames.has(n)));
  const visible = (x: { readonly name: string; readonly package?: string }): boolean => !hidden.has(x.package ?? (x.name.includes("/") ? x.name.slice(0, x.name.indexOf("/")) : ""));
  const listed = { templates: input.templates.filter(visible), queries: input.queries.filter(visible) };

  // ---- templates: the cockpit's listing, joined to controls and acts by the control's template name ----
  // plus the templates the admitted packages declare and the cockpit does not list, so the tab, the head and a package's
  // contents count the same things
  const declaredTemplates: TemplateInfo[] = pkgs.flatMap((p) =>
    Object.entries(p.templates)
      .filter(([n]) => !listed.templates.some((t) => (t.package === p.name || t.package === undefined) && (t.name === n || t.name.endsWith(`/${n}`))))
      .map(([n, { decl }]): TemplateInfo => {
        const fields = isObj(decl["fields"]) ? decl["fields"] : {};
        return {
          name: typeof decl["name"] === "string" && decl["name"] ? decl["name"] : n,
          package: p.name,
          ...(typeof decl["target"] === "string" ? { target: decl["target"] } : {}),
          ...(typeof decl["predicate"] === "string" ? { predicate: decl["predicate"] } : {}),
          fields: Object.fromEntries(Object.entries(fields).filter(([, f]) => isObj(f)).map(([k, f]) => { const o = f as Record<string, unknown>; return [k, { type: typeof o["type"] === "string" ? o["type"] : "", ...(o["required"] === true ? { required: true } : {}), ...(Array.isArray(o["values"]) ? { values: strs(o["values"]) } : {}) }]; })),
        };
      }),
  );
  const listedNames = new Set(listed.templates.map((t) => t));
  const templates: TemplateRow[] = [...listed.templates, ...declaredTemplates].map((t) => {
    const named = (c: Control): boolean => t.name === c.template || t.name === `${c.package}/${c.template}` || (t.package === c.package && t.name.endsWith(`/${c.template}`));
    const controls = [...loaded.controls.values()].filter(named);
    return {
      name: t.name,
      ...(t.package !== undefined ? { package: t.package } : {}),
      ...(t.predicate !== undefined ? { predicate: t.predicate } : {}),
      ...(t.target !== undefined ? { target: t.target } : {}),
      fields: Object.entries(t.fields).map(([name, f]) => ({ name, type: f.type, required: f.required === true, ...(f.values ? { values: f.values } : {}) })),
      ...(t.hash !== undefined ? { hash: t.hash } : {}),
      ...(t.revision !== undefined ? { revision: t.revision } : {}),
      controls,
      acts: controls.flatMap((c) => actSites.get(keyOf(c)) ?? []),
      ...(t.signerRoles ? { signerRoles: t.signerRoles } : {}),
      ...(t.scopes ? { scopes: t.scopes } : {}),
      listed: listedNames.has(t),
    };
  });
  templates.sort((a, b) => a.name.localeCompare(b.name));

  // ---- queries: the cockpit's listing ("<package>/<name>" or a plain name with its package) ----
  const queryRow = (q: QueryInfo, listed: boolean): QueryRow => {
    const slash = q.name.indexOf("/");
    const pkg = q.package ?? (slash < 0 ? undefined : q.name.slice(0, slash));
    const base = slash < 0 ? q.name : q.name.slice(slash + 1);
    return { name: q.name, ...(pkg !== undefined ? { package: pkg } : {}), parameters: q.parameters, usedBy: pkg !== undefined ? sites.queries.get(`${pkg}/${base}`) ?? [] : [], listed };
  };
  const listedQueries = listed.queries.map((q) => queryRow(q, true));
  const declaredQueries = pkgs.flatMap((p) => Object.keys(p.queries).filter((n) => !listed.queries.some((q) => (q.package === p.name || q.name.startsWith(`${p.name}/`)) && (q.name === n || q.name.endsWith(`/${n}`)))).map((n) => queryRow({ name: n, parameters: [], package: p.name }, false)));
  const queries: QueryRow[] = [...listedQueries, ...declaredQueries];
  queries.sort((a, b) => a.name.localeCompare(b.name));

  // ---- packages and the package graph ----
  const idToName = new Map(listing.packages.filter((p) => p.package && p.name).map((p) => [p.package, p.name]));
  const edges: PackageEdge[] = [];
  const uses = new Map<string, Set<string>>();
  const usedBy = new Map<string, Set<string>>();
  const link = (m: Map<string, Set<string>>, a: string, b: string): void => void m.set(a, new Set([...(m.get(a) ?? []), b]));
  const usedOf = new Map((loaded.versions ?? []).map((v) => [v.name, v.used]));
  // the day the revision in use was sealed, as the versions record it (display only)
  const usedSealed = new Map((loaded.versions ?? []).map((v) => [v.name, v.sealed?.[v.used] ?? ""]));
  const packages: PackageRow[] = listing.packages.map((p: UiPackage) => {
    const who = p.name || p.dir;
    const { state, refused } = stateOf(p);
    const shown = state === "admitted";
    const mine = shown ? loaded.packages[p.name] : undefined;
    if (shown) {
      for (const r of (p.requires ?? []) as readonly UiRequire[]) {
        const to = idToName.get(r.package) ?? r.package;
        edges.push({ from: who, to, kind: "requires", note: r.why ?? "" });
      }
      const seen = new Set<string>();
      for (const r of (p.references ?? []) as readonly UiReference[]) {
        const to = idToName.get(r.package) ?? r.package;
        if (to === who) continue;
        link(uses, who, to);
        link(usedBy, to, who);
        const k = `${to}\0${r.what}\0${r.name}`;
        if (!seen.has(k)) edges.push({ from: who, to, kind: "references", note: `${r.what} ${r.name} (${r.where})` });
        seen.add(k);
      }
    }
    const roles: Record<string, number> = {};
    if (shown) for (const m of p.members) roles[m.role] = (roles[m.role] ?? 0) + 1;
    return {
      name: who,
      id: p.package,
      revision: p.revision,
      version: p.label,
      sealed: sealedDate(p.sealedAt),
      dir: p.dir,
      state,
      ...(state === "installed, not loaded" && usedOf.get(p.name) ? { loadedRevision: usedOf.get(p.name) as string } : {}),
      ...(state === "installed, not loaded" && usedSealed.get(p.name) ? { loadedSealed: usedSealed.get(p.name) as string } : {}),
      refused,
      ...(mine ? { counts: { compositions: Object.keys(mine.compositions).length, blocks: Object.keys(mine.blocks).length, templates: Object.keys(mine.templates).length, queries: Object.keys(mine.queries).length }, members: roles } : {}),
      capabilities: shown ? [...(capabilities.get(p.name) ?? [])].sort() : [],
      requires: shown ? p.requires ?? null : null,
      source: shown ? p.source ?? null : null,
      uses: [],
      usedBy: [],
    };
  });
  const packagesOut = packages
    .map((p) => ({ ...p, uses: [...(uses.get(p.name) ?? [])].sort(), usedBy: [...(usedBy.get(p.name) ?? [])].sort() }))
    .sort((a, b) => a.name.localeCompare(b.name) || a.version.localeCompare(b.version));

  return {
    packages: packagesOut,
    compositions: compositionsOut,
    blocks,
    templates,
    queries,
    edges,
    tiles: { packages: new Set(packagesOut.filter((p) => p.state === "admitted").map((p) => p.name)).size, compositions: compositionsOut.length, blocks: blocks.length, templates: templates.length },
  };
}
