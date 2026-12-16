// The architecture view as one built-in composition (spec §0-5, §8), written here from what the cockpit lists and
// answers, planned like any package's (`withBuiltin`, as qm-area.ts does): a head above four tabs (Compositions,
// Templates, Packages, Data), each tab holding `rows` blocks. The rows are not a cockpit query: each block names a
// built-in query `arch-<table>` that the window answers from the tables built here (PackagesArea.synthesize), so the
// blocks, their options and their look are the workbench's own. Nothing here names a package, a composition or a
// template of any repository (S6.6): every name comes from what is listed.
//
// Visibility: a package that is not admitted or is refused is a row with its state; claims from keys no tier trusts
// are not in the answers, so they are not counted. A section that could not be read says so in its own place.
import { ageText } from "../ui/waiting.js";
import { ago, headFrom, mismatchHead, readAtCell } from "../transport-state.js";
import { BUILTIN } from "../packages/vendored.js";
import { dayLocal } from "../packages/listing.js";
import type { Loaded, MirrorPackage } from "../packages/model.js";
import type { Term } from "./../composition/host.js";
import { deriveInventory, type Inventory, type PartNode, type TemplateRow, type UseSite } from "./inventory.js";
import { branchOf, isTemplate, scopeLabelText, topSigners } from "./queries.js";
import type { ArchRead, Loadable } from "./load.js";
import { kindOf } from "../ui/queries.js";
import { oneGraph, packageGraph, wiringDiagram, type Diagram } from "./diagrams.js";
import { CLAIMS_READ, CLAIMS_STEP, chainNotice, nameOf, type ClaimRow, type ScopeClaims, type ScopeSeal } from "./claims.js";
import type { OwnKeys } from "../ui/writers.js";

/** The built-in queries the view's blocks name (answered by the window, never sent to the cockpit). */
/** The federation table's and the head's own-repository wording, in one place. */
export const FED_TEXT = {
  where: "Remote",
  readAt: "Read at",
  problem: "Problem",
} as const;

/**
 * A source's remote the way git says it, "<remote>/<branch>": the cockpit gives a url, not the remote's name, so the url's short form
 * (its repository's name, without ".git") stands for it, and "/<branch>" follows when the source names one. The full url is the tooltip.
 */
export function remoteShort(url: string, branch: string | undefined): string {
  const last = url.replace(/\/+$/, "").split(/[/:\\]/).filter(Boolean).pop() ?? url;
  const name = last.replace(/\.git$/, "") || url;
  return branch ? `${name}/${branch}` : name;
}

/**
 * The head's line for the checkout's own branch: "origin/<branch> @ <head> · read <age>" (DESIGN §9). Without the checked-out head (the
 * cockpit gives it only with R1) it is the remote and the branch as written; with no branch written, the remote alone. Nothing is guessed.
 */
export function ownLine(own: { remote: string; branch?: string; head?: string; readAgo?: string }): string {
  if (!own.branch) return own.remote;
  const at = own.head ? ` @ ${own.head.slice(0, 7)}${own.readAgo ? ` \u00b7 read ${own.readAgo}` : ""}` : "";
  return `origin/${own.branch}${at}${own.head ? "" : ` \u00b7 ${own.remote}`}`;
}

/** The checkout's own remote, and its branch when written, from the configuration as written (never guessed, never read from git). */
export function ownRepo(config: Readonly<Record<string, unknown>> | undefined): { remote: string; branch?: string } | undefined {
  const repo = (config?.["repo"] ?? undefined) as Record<string, unknown> | undefined;
  if (!repo || typeof repo !== "object") return undefined;
  const str = (v: unknown): string => (typeof v === "string" ? v.trim() : "");
  const remote = str(repo["remote"]) || (str(repo["owner"]) && str(repo["name"]) ? `github.com/${str(repo["owner"])}/${str(repo["name"])}` : "");
  if (!remote) return undefined;
  const branch = str(repo["branch"]);
  return { remote, ...(branch ? { branch } : {}) };
}

/** The Incoming section's wording, in one place. */
export const INCOMING_VIEW = {
  heading: "Incoming",
  seenAt: "seen by this window at",
  all: "All sources",
  empty: "No claim has arrived from a federation source since this window started. Claims that arrive from a source's pull show here.",
} as const;

export const ARCH_TABLES = ["head", "compositions", "blocks", "templates", "queries", "installed", "scopes", "federations", "derived", "incoming"] as const;
export type ArchTable = (typeof ARCH_TABLES)[number];
export const archQuery = (t: ArchTable): string => `arch-${t}`;
/** The scheme of the targets a row opens (src/arch/reveal.ts): arch:<kind>/<package>/<name>, arch:package/<name>, arch:scope/<id>. */
export const ARCH_TARGET = "arch:";

export interface ArchTableData {
  readonly vars: readonly string[];
  readonly rows: ReadonlyArray<Readonly<Record<string, string>>>;
}
export interface ArchBuilt {
  readonly decl: Record<string, unknown>;
  readonly params: Record<string, Term>;
  readonly packages: string[];
  /** each table as the SPARQL JSON the rows block reads, by built-in query name */
  readonly answers: Readonly<Record<string, unknown>>;
  /** the diagrams drawn under their tables, by block id */
  readonly diagrams: Readonly<Record<string, Diagram>>;
  /** the table rows by table, for the tests and the tab labels */
  readonly tables: Readonly<Record<ArchTable, ArchTableData>>;
  /** key id -> name, as read (the scope panel names signers with it) */
  readonly names: Readonly<Record<string, string>>;
}

const short = (id: string): string => id.replace(/^sha256:/, "").slice(0, 8);
const day = (s: string | undefined): string => (s ? s.replace("T", " ").slice(0, 16) : "-");
const plural = (n: number, one: string, many = `${one}s`): string => `${n} ${n === 1 ? one : many}`;
const site = (s: UseSite): string => `${s.composition} › ${s.part} › ${s.use}`;

/** The SPARQL JSON of a table: every value a plain literal. */
export function sparqlOf(t: ArchTableData): unknown {
  return { head: { vars: [...t.vars] }, results: { bindings: t.rows.map((r) => Object.fromEntries(t.vars.filter((v) => r[v] !== undefined && r[v] !== "").map((v) => [v, { type: "literal", value: r[v] as string }]))) } };
}

/** The wiring tree as text, one line per part and use, nested by depth. */
export function wiringText(tree: readonly PartNode[], depth = 0): string {
  const pad = "  ".repeat(depth);
  const lines: string[] = [];
  for (const p of tree) {
    lines.push(`${pad}${p.heading ? `${p.id} (${p.heading})` : p.id}${p.nested ? ` -> ${p.nested.package}/${p.nested.name}` : ""}`);
    for (const u of p.uses) {
      const bits = [`${u.id || "use"}: ${u.block.package}/${u.block.name}${u.viewer ? ` (${u.viewer})` : ""}${u.every ? " per row" : ""}`];
      if (u.query) bits.push(`query ${u.query.package}/${u.query.name}`);
      for (const a of u.acts) bits.push(`act ${a.intent} "${a.label}"${a.control ? ` -> ${a.control.package}/${a.control.name}` : ""}${a.template ? ` signs ${a.template}` : ""}`);
      for (const [ev, v] of Object.entries(u.emits)) bits.push(`emits ${ev} -> ${v}`);
      if (u.reads.length) bits.push(`reads ${u.reads.map((r) => `var.${r}`).join(", ")}`);
      lines.push(`${pad}  ${bits.join(" · ")}`);
    }
    if (p.parts.length) lines.push(wiringText(p.parts, depth + 1));
  }
  return lines.join("\n");
}

const sec = <T>(l: Loadable<T>): T | undefined => (l.ok ? l.value : undefined);

/** The registries that admit a package, named: the roots the index lists for it, else (an admitted package) this window's own. */
function registryOf(r: ArchRead, pkg: string, admitted: boolean): string {
  const root = sec(r.config) ? dirOfRepo(sec(r.config)?.path ?? "") : "";
  const base = (d: string): string => `${d.split("/").pop() || d}${root && (d === root || d.startsWith(`${root}/`)) ? " (this window)" : ""}`;
  const listed = r.registries.ok ? r.registries.value.roots.filter((x) => x.packages.some((q) => q.name === pkg)).map((x) => base(x.root)) : [];
  if (listed.length) return [...new Set(listed)].join(", ");
  return admitted && root ? `${root.split("/").pop() || root} (this window)` : "";
}

function templateRows(inv: Inventory, r: ArchRead): ArchTableData {
  const counts = sec(r.templates);
  const signers = sec(r.signers);
  const where = sec(r.templateScopes);
  const claimsOf = (t: TemplateRow): number | undefined => (counts ? counts.filter((c) => isTemplate(c.template, t.name)).reduce((a, c) => a + c.n, 0) : undefined);
  const rows = inv.templates.map((t) => {
    const first = t.acts[0];
    const required = t.fields.filter((f) => f.required).map((f) => f.name);
    const mine = signers ? [...new Set(signers.filter((s) => isTemplate(s.template, t.name)).map((s) => s.template))] : [];
    const top = mine.flatMap((m) => topSigners(signers ?? [], m)).sort((a, b) => b.n - a.n).slice(0, 5);
    const written = where ? where.filter((w) => isTemplate(w.template, t.name)) : [];
    return {
      template: t.name,
      package: t.package ?? "",
      predicate: t.predicate ? kindOf(t.predicate) : "",
      claims: claimsOf(t) === undefined ? "" : String(claimsOf(t)),
      required: required.join(", "),
      actLine: first ? `${first.composition} / ${first.label}${t.acts.length > 1 ? ` +${t.acts.length - 1}` : ""}` : "",
      fields: t.fields.map((f) => `${f.name}: ${f.type}${f.required ? " (required)" : ""}${f.values ? ` [${f.values.join("|")}]` : ""}`).join("\n"),
      revision: t.revision ? short(t.revision) : "",
      controls: t.controls.map((c) => `${c.package}/${c.name} (${c.kind}${c.meaning ? `, ${c.meaning}` : ""})`).join("\n"),
      acts: t.acts.map((a) => `${site(a)} · ${a.label}`).join("\n"),
      signers: top.map((s) => `${nameOf(r.names, s.keyId)} ×${s.n}`).join(", "),
      scopes: written.map((w) => `${short(w.scope)} ×${w.n}`).join(", "),
      declared: [t.listed ? "" : "declared by its package; the cockpit does not list it for signing", t.signerRoles ? `signer roles: ${t.signerRoles.map(kindOf).join(", ")}` : "", t.scopes ? `scopes: ${t.scopes.map((s) => short(kindOf(s))).join(", ")}` : t.signerRoles ? "scopes: any" : ""].filter(Boolean).join("\n"),
      target: `${ARCH_TARGET}template/${t.package ?? ""}/${t.name}`,
    };
  });
  return { vars: ["template", "package", "predicate", "claims", "required", "actLine", "fields", "revision", "controls", "acts", "signers", "scopes", "declared", "target"], rows };
}

/** The Scopes table (spec §5): the config's scopes and the ones the claims name, most claims first, empty ones last. */
function scopeRows(r: ArchRead, inv: Inventory, own?: OwnKeys): { table: ArchTableData; notInScope: number } {
  const cfg = sec(r.config)?.config as { claims?: { scopes?: Record<string, string> } } | undefined;
  const named = new Map<string, string>();
  for (const [name, id] of Object.entries(cfg?.claims?.scopes ?? {})) if (typeof id === "string") named.set(id.startsWith("sha256:") ? id : `sha256:${id}`, name);
  const counts = new Map((sec(r.scopes) ?? []).map((s) => [s.scope, s]));
  const ids = [...new Set([...named.keys(), ...counts.keys()])];
  const owners = sec(r.owners);
  const signers = r.scopeSigners ? sec(r.scopeSigners) : undefined;
  const tscopes = sec(r.templateScopes) ?? [];
  const names = new Set(inv.templates.map((t) => t.name));
  const tplLabel = (t: string): string => [...names].find((n) => isTemplate(t, n)) ?? t;
  // a scope's name: the configuration's, else the seed's own label as the cockpit read it (claimGraphs)
  const labelOf = (id: string): string | undefined => named.get(id) ?? r.scopeNames?.get(id);
  // ADR-031 (ui-design 14.12.): every scope labelled branch/<b> is one row "branch <b>" (one seed per signing key is the
  // design); any other label several seeds share stays a row per seed, marked: two writers of one name (SPEC §8.5)
  const groups = new Map<string, string[]>();
  for (const id of ids) {
    const label = labelOf(id);
    const key = branchOf(label) !== undefined ? `label:${label}` : `seed:${id}`;
    groups.set(key, [...(groups.get(key) ?? []), id]);
  }
  const shared = new Map<string, number>();
  for (const id of ids) {
    const label = labelOf(id);
    if (label !== undefined && branchOf(label) === undefined) shared.set(label, (shared.get(label) ?? 0) + 1);
  }
  const rows = [...groups.entries()]
    .map(([key, seeds]) => {
      const label = labelOf(seeds[0] as string);
      const n = seeds.reduce((a, id) => a + (counts.get(id)?.n ?? 0), 0);
      const last = seeds.map((id) => counts.get(id)?.last).filter((x): x is string => !!x).sort().pop();
      const byTpl = new Map<string, number>();
      for (const w of tscopes) if (seeds.includes(w.scope)) byTpl.set(w.template, (byTpl.get(w.template) ?? 0) + w.n);
      const here = [...byTpl].map(([template, k]) => ({ template, n: k })).sort((a, b) => b.n - a.n);
      const group = key.startsWith("label:");
      // the branch's people, newest writer first (each by its last claim, as the row's "last"; ties by name), never in the order the
      // cockpit listed them: up to three and "+n" from 560 px, "first +n" below (narrowAlt), all of them in the tooltip and the details.
      // A branch's people are the keys that signed into its seeds (Q7: a key that only joined is one), else each seed's owner by the
      // seed's last claim; the window's person key and agent key are one person, its tooltip names which of them wrote.
      // as an instant, not as text: a claim may carry its time with another zone offset (any RFC 3339); no time sorts last
      const instant = (x: string | undefined): number => ((t) => (Number.isNaN(t) ? -Infinity : t))(Date.parse(x ?? ""));
      const lastBy = new Map<string, number>();
      const bump = (k: string, t: number): void => void (!lastBy.has(k) || t > (lastBy.get(k) as number) ? lastBy.set(k, t) : undefined);
      for (const id of seeds) {
        const mine = group && signers ? signers.filter((x) => x.scope === id) : [];
        for (const x of mine) bump(x.keyId, instant(x.last));
        const k = owners?.get(id);
        if (k && !mine.length) bump(k, instant(counts.get(id)?.last));
      }
      const roleOf = (k: string): string | undefined => (!group || !own?.person ? undefined : k === own.person ? "person key" : own.agent && k === own.agent ? "agent key" : undefined);
      const newest = new Map<string, { t: number; roles: string[] }>();
      for (const [k, t] of lastBy) {
        const role = roleOf(k);
        const name = nameOf(r.names, role ? (own?.person as string) : k);
        const e = newest.get(name) ?? { t, roles: [] };
        if (t > e.t) e.t = t;
        if (role && !e.roles.includes(role)) e.roles.push(role);
        newest.set(name, e);
      }
      const people = [...newest].sort((a, b) => (a[1].t === b[1].t ? a[0].localeCompare(b[0]) : b[1].t - a[1].t));
      const keys = people.map(([name]) => name);
      // "user-a: person key, agent key" for the window's person; the tooltip then names each person, one by one
      const tips = people.map(([name, e]) => (e.roles.length ? `${name}: ${["person key", "agent key"].filter((x) => e.roles.includes(x)).join(", ")}` : name));
      const ownerTip = people.some(([, e]) => e.roles.length) ? tips.join("; ") : keys.length > 1 ? keys.join(", ") : "";
      const writers = !group && label !== undefined ? (shared.get(label) ?? 0) : 0;
      return {
        n,
        row: {
          scope: label !== undefined ? scopeLabelText(label) : short(seeds[0] as string),
          owner: keys.length <= 3 ? keys.join(", ") : `${keys.slice(0, 3).join(", ")} +${keys.length - 3}`,
          ownerShort: keys.length <= 1 ? "" : `${keys[0] as string} +${keys.length - 1}`,
          ownerTip,
          claims: String(n),
          last: day(last),
          templates: here.slice(0, 3).map((w) => `${tplLabel(w.template)} ×${w.n}`).join(", "),
          seed: seeds.map(short).join(", "),
          allTemplates: here.map((w) => `${tplLabel(w.template)} ×${w.n}`).join(", "),
          keys: group ? keys.join(", ") : "",
          shared: writers > 1 ? `${writers} writers use this name` : "",
          seeds: seeds.join(" "),
          chain: "",
          // a branch opens on all its seeds (by its label), any other row on its own seed
          target: group && label !== undefined ? `${ARCH_TARGET}scope/${label}` : `${ARCH_TARGET}scope/${seeds[0] as string}`,
        },
      };
    })
    .sort((a, b) => b.n - a.n || a.row.scope.localeCompare(b.row.scope))
    .map((x) => x.row);
  const total = sec(r.total);
  const sum = [...counts.values()].reduce((a, s) => a + s.n, 0);
  const notInScope = total !== undefined && sec(r.scopes) !== undefined && total > sum ? total - sum : 0;
  if (notInScope) rows.push({ scope: "not in a scope", owner: "", claims: String(notInScope), last: "-", templates: "", seed: "", allTemplates: "", keys: "", shared: "", seeds: "", ownerShort: "", ownerTip: "", chain: "", target: "" });
  return { table: { vars: ["scope", "owner", "claims", "last", "templates", "seed", "allTemplates", "keys", "shared", "seeds", "ownerShort", "ownerTip", "chain", "target"], rows }, notInScope };
}

const rowsBlock = (id: string, table: ArchTable, options: Record<string, unknown>) => ({ id, use: { package: BUILTIN, block: "rows" }, query: { package: BUILTIN, query: archQuery(table) }, options, empty: "show" });
const notice = (id: string, text: string, tone?: string, extra: Record<string, unknown> = {}) => ({ id, use: { package: BUILTIN, block: "notice" }, options: { text, ...(tone ? { tone } : {}), ...extra } });
const part = (id: string, heading: string, blocks: unknown[]) => ({ id, heading, blocks });
/** A diagram under its table: the host-built Mermaid text, as an option of the workbench's `mermaid` block. */
const diagramBlock = (id: string, d: Diagram, caption: string) => ({ id, use: { package: BUILTIN, block: "mermaid" }, options: { source: d.source, alt: d.alt, caption }, empty: "show" });
/** Wiring diagrams of compositions, at most this many (the rest are said). */
export const MAX_WIRING = 12;
/** A cockpit's refusal as a sentence: its usage text (an older cockpit that does not know the subcommand or flag) is never shown. */
export const plainWhy = (message: string): string => (/\busage:/i.test(message) ? "this cockpit cannot list this (needs v0.5.13 or later)" : message);
const failed = <T>(id: string, what: string, l: Loadable<T>): unknown | undefined => (l.ok ? undefined : notice(id, `${what} could not be read: ${plainWhy(l.message)}`, "warning"));

/** The repository folder of a config path (<root>/.kton/cockpit.config.json). */
const dirOfRepo = (p: string): string => p.replace(/\/\.kton\/[^/]+$/, "");

/**
 * The registries this view covers, named: the ones the index lists (this window's marked) and this window's own
 * registry, which the cockpit answers from even when the index lists none (its folder is the config's). undefined: nothing
 * can say (no config, no listing).
 */
export function coveredRegistries(r: ArchRead): string[] | undefined {
  const root = sec(r.config) ? dirOfRepo(sec(r.config)?.path ?? "") : "";
  const here = (d: string): boolean => !!root && !!d && (d === root || d.startsWith(`${root}/`) || root.startsWith(`${d}/`));
  const listed = r.registries.ok ? r.registries.value.registries.map((x) => (x.dir ? `${x.dir}${here(x.dir) ? " (this window)" : ""}` : short(x.id))) : [];
  const roots = r.registries.ok && listed.length === 0 ? r.registries.value.roots.map((x) => `${x.root}${here(x.root) ? " (this window)" : ""}`) : [];
  const names = [...listed, ...roots];
  const own = root ? [`${root.split("/").pop() || root} (this window)`] : [];
  if (root && !names.some((n) => n.endsWith(" (this window)"))) names.unshift(...own);
  return !root && !r.registries.ok ? undefined : names;
}

/** Said with the coverage: the counts are of claims whose chain resolves, so a registry's raw record count can be higher. */
const COUNT_NOTE = " Counts are claims whose chain resolves, so they can be below a registry's raw record count.";

/** The coverage notice: the registries this window reads, this window's own marked, a failure named (spec §1, §8). */
function coverage(r: ArchRead): string {
  const names = coveredRegistries(r) ?? [];
  const tail = (): string => {
    const problems = r.registries.ok ? r.registries.value.roots.filter((x) => x.problem).map((x) => `${x.root}: could not be read: ${x.problem}`) : [];
    return `${problems.length ? ` ${problems.join(". ")}.` : ""}${r.status.ok && r.status.value.building.length ? " The index is being built: counts may change." : ""}`;
  };
  if (!r.registries.ok) {
    const why = /\busage:/i.test(r.registries.message) ? "this cockpit cannot list its registries (needs v0.5.13 or later)" : `could not be read: ${r.registries.message}`;
    return `${names.length ? `Covers ${names.join(", ")}. ` : ""}Registries: ${why}.${COUNT_NOTE}`;
  }
  return `Covers ${names.length ? names.join(", ") : "no registry"}.${tail()}${COUNT_NOTE}`;
}

export interface ArchOptions {
  readonly loaded: Loaded;
  readonly listing: import("../packages/listing.js").UiListing;
  readonly templates: readonly import("../transport/port.js").TemplateInfo[];
  readonly queries: readonly import("../transport/port.js").QueryInfo[];
  readonly read: ArchRead;
  readonly identity: string;
  /** the identity verb's line (`as <name> · …`, three states); absent: the verb was not asked, so "not checked" */
  readonly identityLine?: string;
  readonly at: Date;
  /** the window's own keys: on a branch row its person key and agent key are one person */
  readonly own?: OwnKeys;
  /** the tab the view opens on (one of its tabs' ids); absent: the first */
  readonly activeTab?: string;
  /** claims that arrived from federation sources as this window saw them (src/incoming.ts), newest first; absent: none read */
  readonly incoming?: readonly import("../incoming.js").IncomingRow[];
}

/** Build the view: the composition declaration, and every table it shows as the answer of its built-in query. */
export function archComposition(o: ArchOptions): ArchBuilt {
  const { read: r } = o;
  const inv = deriveInventory({ listing: o.listing, loaded: o.loaded, templates: o.templates, queries: o.queries });
  const tables = {} as Record<ArchTable, ArchTableData>;

  const hhmm = `${String(o.at.getHours()).padStart(2, "0")}:${String(o.at.getMinutes()).padStart(2, "0")}`;
  const nReg = coveredRegistries(r)?.length;
  const { table: scopes, notInScope } = scopeRows(r, inv, o.own);
  const scopeCount = scopes.rows.length - (notInScope ? 1 : 0);
  const total = sec(r.total);

  tables.head = { vars: ["admitted", "compositions", "blocks", "templates", "scopes", "claims"], rows: [{ admitted: String(inv.tiles.packages), compositions: String(inv.tiles.compositions), blocks: String(inv.tiles.blocks), templates: String(inv.tiles.templates), scopes: sec(r.config) || sec(r.scopes) ? String(scopeCount) : "", claims: total === undefined ? "" : String(total) }] };

  tables.compositions = {
    vars: ["composition", "kind", "package", "parts", "uses", "subject", "layout", "params", "vars", "wiring", "hash", "openedFrom", "usedIn", "reads", "target"],
    rows: inv.compositions.map((c) => ({
      composition: c.name, kind: c.kind, package: c.package, parts: String(c.partCount), uses: String(c.useCount), subject: c.subject, layout: c.layout, params: c.params.join(", "), vars: c.vars.join(", "),
      wiring: wiringText(c.tree) + (c.truncated ? "\n(deeper parts are not shown)" : ""), hash: short(c.hash), openedFrom: c.openedFrom.join(", "), usedIn: c.usedIn.join(", "), reads: c.reads.length ? `Reads: ${c.reads.join(", ")}` : "", target: `${ARCH_TARGET}composition/${c.package}/${c.name}`,
    })),
  };
  tables.blocks = {
    vars: ["block", "package", "viewer", "usedBy", "requires", "optional", "options", "emits", "accepts", "pin", "uses", "target"],
    rows: inv.blocks.map((b) => ({
      block: b.name, package: b.package, viewer: b.viewer, usedBy: String(b.usedBy.length), requires: b.requires.join(", "), optional: b.optional.join(", "),
      options: Object.entries(b.options).map(([k, v]) => `${k}: ${v}`).join("\n"), emits: Object.entries(b.emits).map(([k, v]) => `${k}: ${v}`).join(", "), accepts: Object.keys(b.accepts).join(", "),
      pin: `${b.pin.at} · ${short(b.pin.tree)}`, uses: b.usedBy.map(site).join("\n"), target: `${ARCH_TARGET}block/${b.package}/${b.name}`,
    })),
  };
  tables.templates = templateRows(inv, r);
  tables.queries = {
    vars: ["query", "package", "params", "usedBy", "uses", "target"],
    rows: inv.queries.map((q) => ({ query: q.name, package: q.package ?? "", params: q.parameters.join(", "), usedBy: String(q.usedBy.length), uses: q.usedBy.map(site).join("\n"), target: `${ARCH_TARGET}query/${q.package ?? ""}/${q.name}` })),
  };
  tables.installed = {
    vars: ["package", "version", "sealed", "registry", "state", "contents", "installed", "id", "members", "capabilities", "refused", "uses", "usedBy", "source", "requires", "target"],
    rows: inv.packages.map((p) => ({
      package: p.name, version: p.version, sealed: dayLocal(p.sealed), registry: registryOf(r, p.name, p.state === "admitted"), state: p.state === "refused" ? `refused ${p.refused.length}` : p.state === "installed, not loaded" && p.loadedRevision ? `installed, not loaded: ${short(p.loadedRevision)}${dayLocal(p.loadedSealed) ? ` (sealed ${dayLocal(p.loadedSealed)})` : ""} is used` : p.state,
      contents: p.counts ? `${plural(p.counts.compositions, "composition")} · ${plural(p.counts.blocks, "block")} · ${plural(p.counts.templates, "template")} · ${plural(p.counts.queries, "query", "queries")}` : "",
      installed: p.dir, id: p.id ? short(p.id) : "", members: p.members ? Object.entries(p.members).map(([k, n]) => `${k} ${n}`).join(", ") : "", capabilities: p.capabilities.join(", "),
      refused: p.refused.map((x) => `${x.file || "package"}: ${x.code}: ${x.reason}`).join("\n"), uses: p.uses.join(", "), usedBy: p.usedBy.join(", "),
      source: p.state !== "admitted" ? "" : p.source ? [p.source.repo, short(p.source.commit), p.source.path, p.source.dirty ? "dirty" : ""].filter(Boolean).join(" · ") : "unknown",
      requires: p.requires ? p.requires.map((q) => `${q.package}${q.at ? ` at ${q.at}` : ""}${q.why ? `: ${q.why}` : ""}`).join("\n") : "", target: p.state === "admitted" ? `${ARCH_TARGET}package/${p.name}` : "",
    })),
  };
  tables.scopes = scopes;
  const fed = sec(r.federation);
  tables.federations = {
    vars: ["source", "kind", "where", "whereTip", "readAt", "readAtTip", "readAtWarn", "readAtWarnTip", "claims", "problem"],
    rows: (fed ?? []).map((s) => ({ source: s.name, kind: s.kind, where: s.url || s.path ? remoteShort(s.url || s.path || "", s.branch) : "", whereTip: [s.url || s.path, s.branch ? `branch ${s.branch}` : ""].filter(Boolean).join(" \u00b7 "), ...readAtCell(s, o.at.getTime()), claims: `${s.verifiedClaims} of ${s.claims}`, problem: s.problem ? `could not be read: ${s.problem}` : "" })),
  };
  const preds = sec(r.predicates);
  const fedBy = new Map((fed ?? []).map((x) => [x.name, x]));
  const hhmmOf = (t: number) => `${String(new Date(t).getHours()).padStart(2, "0")}:${String(new Date(t).getMinutes()).padStart(2, "0")}`;
  tables.incoming = {
    vars: ["title", "from", "seen", "seenTip", "ran", "source", "target"],
    rows: (o.incoming ?? []).map((e) => {
      const f = fedBy.get(e.source);
      const where = f && (f.url || f.path) ? remoteShort(f.url || f.path || "", f.branch) : "";
      const age = ageText(new Date(e.seenAt).toISOString(), o.at.getTime());
      return { title: e.title, from: [e.source, where].filter(Boolean).join(" \u00b7 "), seen: age ? `${age} ago` : "just now", seenTip: `${INCOMING_VIEW.seenAt} ${hhmmOf(e.seenAt)}`, ran: e.ran, source: e.source, target: `arch:claimpage/${e.id.replace(/^.*([0-9a-f]{64})$/, "$1")}` };
    }),
  };
  tables.derived = { vars: ["family", "predicate", "claims"], rows: (preds ?? []).map((p) => ({ family: p.kind, predicate: p.predicate, claims: String(p.n) })) };

  const blocksOf = (t: ArchTable, id: string, options: Record<string, unknown>) => rowsBlock(id, t, { ...options });
  const diagrams: Record<string, Diagram> = {};
  const wiring = inv.compositions.flatMap((c) => {
    const d = wiringDiagram(c);
    return d ? [{ c, d }] : [];
  });
  const wiringBlocks: unknown[] = wiring.slice(0, MAX_WIRING).map(({ c, d }, i) => (diagrams[`wiring-${i + 1}`] = d, diagramBlock(`wiring-${i + 1}`, d, `Wiring of ${c.key}`)));
  if (wiring.length > MAX_WIRING) wiringBlocks.push(notice("wiring-more", `${wiring.length - MAX_WIRING} more compositions have wiring: see each one's details in the table.`));
  const compositionsPart = part("compositions", `Compositions · ${tables.compositions.rows.length}`, [
    blocksOf("compositions", "compositions", { title: "Compositions", cols: ["composition", "kind", "package", "parts"], line2: ["uses|Uses", "subject|Subject", "layout|Layout", "reads|Reads"], details: ["params|Params", "vars|Vars", "wiring|Wiring", "hash|Member hash", "openedFrom|Opened from", "usedIn|Used in"], openAct: "target", emptyText: "No admitted package declares a composition yet. Packages with ui/compositions/*.json appear here after install and admission." }),
    blocksOf("blocks", "blocks", { title: "Blocks", cols: ["block", "package", "viewer", "usedBy"], labels: ["usedBy|used by"], line2: ["requires|Requires", "optional|Optional"], details: ["options|Options", "emits|Emits", "accepts|Accepts", "pin|Viewer pin", "uses|Used by"], openAct: "target", emptyText: "No admitted package declares a block yet." }),
    ...wiringBlocks,
  ]);
  const templatesPart = part("templates", `Templates · ${tables.templates.rows.length}`, [
    ...[failed("templates-claims", "Claim counts of the templates", r.templates)].filter((x): x is object => !!x),
    blocksOf("templates", "templates", { title: "Templates", cols: ["template", "package", "predicate", "claims"], line2: ["required|Required fields", "actLine|Signed by act"], details: ["fields|Fields", "revision|Revision", "controls|Controls that say it", "acts|Acts that sign it", "signers|Signed or verified by", "scopes|Written into scopes", "declared|Declared"], numeric: ["claims"], openAct: "target", emptyText: "The cockpit lists no template here. Templates of admitted packages appear after admission." }),
    blocksOf("queries", "queries", { title: "Queries", cols: ["query", "package", "usedBy"], labels: ["usedBy|used by"], line2: ["params|Params"], details: ["uses|Used by"], numeric: ["usedBy"], openAct: "target", emptyText: "The cockpit lists no package query here." }),
  ]);
  const packagesPart = part("installed", `Packages · ${tables.installed.rows.length}`, [
    blocksOf("installed", "installed", { title: "Packages", cols: ["package", "version", "state"], line2: ["sealed|Sealed", "registry|In", "contents|Contents"], details: ["installed|Installed at", "id|Package id", "members|Members", "capabilities|Capabilities its blocks need", "refused|Refused", "uses|Uses", "usedBy|Used by", "source|Source", "requires|Declared requires"], openAct: "target", emptyText: "No package is installed here. Packages appear after `cockpit install`." }),
    ...[packageGraph(inv)].flatMap((d) => (d ? ((diagrams["package-graph"] = d), [diagramBlock("package-graph", d, "Packages and the references between them: solid = declared requires, dashed = a composition names another package")]) : [])),
  ]);
  const dataBlocks: unknown[] = [];
  const cfgFail = failed("scopes-config", "The configured scopes", r.config);
  const scopeFail = failed("scopes-claims", "Claims per scope", r.scopes);
  for (const f of [cfgFail, scopeFail, failed("scopes-total", "The claim total", r.total), failed("scopes-owners", "Scope owners", r.owners)]) if (f) dataBlocks.push(f);
  dataBlocks.push(blocksOf("scopes", "scopes", { title: "Scopes", cols: ["scope", "owner", "claims", "last"], line2: ["shared|"], narrowLine2: ["claims", "shared", "last"], narrowAlt: ["owner|ownerShort"], details: ["allTemplates|Templates written here", "keys|Keys", "seed|Seed"], numeric: ["claims"], openAct: "target", emptyText: "The cockpit holds no scope here. Scopes declared in the configuration and scopes claims name appear here." }));
  const fedFail = failed("federations-read", "Federated sources", r.federation);
  if (fedFail) dataBlocks.push(fedFail);
  dataBlocks.push(blocksOf("federations", "federations", { title: "Federations", cols: ["source", "kind", "where", "readAt", "claims"], narrowKeep: ["source", "where", "readAt"], line2: [`problem|${FED_TEXT.problem}`], labels: [`where|${FED_TEXT.where}`, `readAt|${FED_TEXT.readAt}`], emptyText: "No federated sources in this registry. Read-only sources added with `cockpit federation add` appear here." }));
  const predFail = failed("derived-read", "Predicates present", r.predicates);
  if (predFail) dataBlocks.push(predFail);
  dataBlocks.push(blocksOf("derived", "derived", { title: "Derived graphs", cols: ["family", "predicate", "claims"], numeric: ["claims"], emptyText: "Build, test, spec and PR records appear here once the kton graph (O10) is in this registry." }));
  // a branch's seeds are one scope node in the diagram, as they are one row (ADR-031)
  const cfgScopes = (sec(r.config)?.config as { claims?: { scopes?: Record<string, string> } } | undefined)?.claims?.scopes ?? {};
  const configName = (id: string): string | undefined => Object.entries(cfgScopes).find(([, v]) => typeof v === "string" && (v.startsWith("sha256:") ? v : `sha256:${v}`) === id)?.[0];
  const nodeOf = (id: string): string => {
    const label = configName(id) ?? r.scopeNames?.get(id);
    return branchOf(label) !== undefined ? `label:${label as string}` : id;
  };
  const writtenBy = new Map<string, { template: string; scope: string; n: number }>();
  for (const w of sec(r.templateScopes) ?? []) {
    const t = inv.templates.find((x) => isTemplate(w.template, x.name));
    if (!t) continue;
    const k = `${t.name}\u0000${nodeOf(w.scope)}`;
    const e = writtenBy.get(k);
    writtenBy.set(k, { template: t.name, scope: nodeOf(w.scope), n: (e?.n ?? 0) + w.n });
  }
  const written = [...writtenBy.values()];
  const one = oneGraph({ inventory: inv, written, sources: fed?.map((x) => x.name) ?? [], scopeText: (s) => (s.startsWith("label:") ? scopeLabelText(s.slice(6)) : s.replace(/^sha256:/, "").slice(0, 8)) });
  if (one) {
    diagrams["one-graph"] = one;
    dataBlocks.push(diagramBlock("one-graph", one, "Packages, templates, scopes and sources: a package declares a template, a template is written into a scope (with the claim count)"));
  }
  const dataPart = part("data", `Data · ${scopes.rows.length}`, dataBlocks);
  const incomingPart = part("incoming", INCOMING_VIEW.heading, [
    blocksOf("incoming", "incoming", { title: INCOMING_VIEW.heading, cols: ["title", "from", "seen"], narrowKeep: ["title"], line2: ["ran|"], labels: ["from|From", "seen|Seen"], openAct: "target", openLabel: "Open", chunk: "50", filterBy: "source", filterAll: INCOMING_VIEW.all, emptyText: INCOMING_VIEW.empty }),
  ]);

  const own = ownRepo(sec(r.config)?.config);
  // the head's line: the cockpit's own word on the branch and the commit when it gives one, else the remote and the written branch
  const headLine = headFrom(r.repo, ago(r.repoReadAt, o.at.getTime()));
  const head = { id: "head", blocks: [
    notice("head", "What this cockpit holds", "head", { eyebrow: `Architecture · ${sec(r.config) ? dirOfRepo(sec(r.config)?.path ?? "").split("/").pop() || "registry" : "registry"}${r.version ? ` · ${r.version}` : ""}`, lede: `Read ${hhmm} from ${nReg === undefined ? "the registries" : plural(nReg, "registry", "registries")} in this window.` }),
    rowsBlock("tiles", "head", { card: "yes", tiles: "yes", columns: ["admitted", "compositions", "blocks", "templates", "scopes", "claims"], labels: ["admitted|Admitted packages", "compositions|Compositions", "blocks|Blocks", "templates|Templates", "scopes|Scopes", "claims|Claims"] }),
    ...(r.refused ? [notice("own", mismatchHead({ message: r.refused.reason, ...(r.refused.written ? { written: r.refused.written } : {}), ...(r.refused.checkout !== undefined ? { checkout: r.refused.checkout } : {}) }).line, "error"), notice("own-fix", mismatchHead({ message: r.refused.reason, ...(r.refused.written ? { written: r.refused.written } : {}) }).fix, "error")] : headLine ? [notice("own", headLine.text), ...(headLine.problem ? [notice("own-problem", headLine.problem, "info")] : [])] : own ? [notice("own", ownLine(own))] : []),
    notice("identity", o.identityLine ?? `as ${o.identity} · not checked`),
    notice("coverage", coverage(r), "info"),
  ] };
  const decl = {
    composition: "architecture",
    kind: "view",
    subject: { kind: "scope" },
    params: [] as string[],
    parts: [head, { id: "sections", layout: { type: "tabs", ...(o.activeTab && ["incoming", "compositions", "templates", "installed", "data"].includes(o.activeTab) ? { active: o.activeTab } : {}) }, parts: [incomingPart, compositionsPart, templatesPart, packagesPart, dataPart] }],
  };
  return { decl, params: {}, packages: [], answers: Object.fromEntries(ARCH_TABLES.map((t) => [archQuery(t), sparqlOf(tables[t])])), diagrams, tables, names: r.names };
}

/** The packages to plan with: the admitted ones, and the workbench's own with the architecture composition and its built-in queries. */
export function withArch(loaded: Loaded, builtin: MirrorPackage, built: ArchBuilt): Record<string, MirrorPackage> {
  const name = String(built.decl["composition"]);
  const text = JSON.stringify(built.decl);
  const queries = Object.fromEntries(ARCH_TABLES.map((t) => [archQuery(t), { path: `arch/${t}`, hash: `builtin:${archQuery(t)}`, text: `# answered by the window from what the cockpit listed\nSELECT * WHERE {}` }]));
  return { ...loaded.packages, [BUILTIN]: { ...builtin, compositions: { [name]: { decl: built.decl, hash: `builtin:${name}`, text } }, queries } };
}

export interface ScopeBuilt {
  readonly decl: Record<string, unknown>;
  readonly name: string;
  /** the built-in query the claims block reads, and its answer */
  readonly query: string;
  readonly answer: unknown;
}
export interface ScopeOptions {
  readonly label: string;
  readonly hex: string;
  /** the claims read, or why they could not be */
  readonly claims: Loadable<ScopeClaims>;
  /** the chain state, or why it could not be read (undefined: the cockpit gave none) */
  readonly seal: Loadable<ScopeSeal | undefined>;
  readonly names: Readonly<Record<string, string>>;
}

/**
 * The claims of one scope (the Open of a Scopes row): a head with the chain state, then the claims newest first:
 * cols Date, Template, Signer, About; line 2 the claim id and what it replaces or is replaced by; details its fields;
 * an Open act per row (the claim as JSON, read-only); 50 rows at a time, a ghost button for 50 more.
 */
export function scopeComposition(o: ScopeOptions): ScopeBuilt {
  const query = `arch-claims-${o.hex.slice(0, 16)}`;
  const table = o.claims.ok ? o.claims.value : { vars: ["date"], rows: [] as ClaimRow[], capped: false };
  const chain = !o.seal.ok ? notice("chain", `The chain state could not be read: ${o.seal.message}`, "warning") : o.seal.value ? ((c) => notice("chain", c.text, o.seal.ok && o.seal.value?.complete ? "info" : "warning", c.more ? { more: c.more } : {}))(chainNotice(o.seal.value, o.names)) : notice("chain", "The cockpit gave no chain state for this scope.", "info");
  const capNote = o.claims.ok && o.claims.value.capped ? [notice("capped", `Only the newest ${CLAIMS_READ} claims are read; older claims of this scope are not listed.`, "info")] : [];
  const list = !o.claims.ok
    ? [notice("claims-read", `The claims of this scope could not be read: ${o.claims.message}`, "warning")]
    : [
        ...capNote,
        {
          id: "claims",
          use: { package: BUILTIN, block: "rows" },
          query: { package: BUILTIN, query },
          options: {
            cols: ["date", "template", "signer", "about"],
            line2: ["claim|Claim", "replaces|replaces", "replacedBy|replaced by"],
            details: ["fields|Fields"],
            openAct: "target",
            chunk: String(CLAIMS_STEP),
            emptyText: `No claims in this scope yet. Claims signed into ${o.label} appear here, newest first.`,
          },
          empty: "show",
        },
      ];
  const decl = {
    composition: `architecture-scope-${o.hex.slice(0, 16)}`,
    kind: "view",
    subject: { kind: "scope" },
    params: [] as string[],
    parts: [
      { id: "head", blocks: [notice("head", o.label, "head", { eyebrow: "Architecture · Scope", lede: `Seed ${short(o.hex)}.` }), chain] },
      { id: "claims", heading: `Claims · ${table.rows.length}${table.capped ? "+" : ""}`, blocks: list },
    ],
  };
  return { decl, name: String(decl.composition), query, answer: sparqlOf({ vars: table.vars, rows: table.rows }) };
}

/** The packages to plan the scope panel with: the admitted ones, and the workbench's own with the claims query. */
export function withScope(loaded: Loaded, builtin: MirrorPackage, built: ScopeBuilt): Record<string, MirrorPackage> {
  const text = JSON.stringify(built.decl);
  const queries = { [built.query]: { path: `arch/${built.query}`, hash: `builtin:${built.query}`, text: `# answered by the window from what the cockpit listed\nSELECT * WHERE {}` } };
  return { ...loaded.packages, [BUILTIN]: { ...builtin, compositions: { [built.name]: { decl: built.decl, hash: `builtin:${built.name}`, text } }, queries } };
}
