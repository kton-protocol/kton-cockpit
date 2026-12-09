// A small installed world for the architecture view's tests: two admitted packages (a composition with a nested one,
// blocks, a query, a control and a template), one not admitted and one refused.
import type { Control, Loaded, MirrorPackage, SlotEntry } from "../src/packages/model.js";
import type { UiListing, UiPackage } from "../src/packages/listing.js";
import type { QueryInfo, TemplateInfo } from "../src/transport/port.js";

export const H = (c: string) => `sha256:${c.repeat(64)}`;
export const pin = { viewer: "kton-web/table", at: "x@1", tree: H("1") };

export function pkg(name: string, over: Partial<MirrorPackage> = {}): MirrorPackage {
  return { name, id: H("a"), revision: H("b"), blocks: {}, compositions: {}, queries: {}, content: {}, controls: {}, templates: {}, viewers: {}, leaves: {}, ...over };
}
export function row(name: string, over: Partial<UiPackage> = {}): UiPackage {
  return { name, package: `sha256:${name.length.toString(16).repeat(64)}`, revision: H("b"), label: "1", dir: `.kton/packages/${name}@1`, allowed: true, ui: [], blocks: [], compositions: [], refused: [], members: [], ...over };
}
const control = (package_: string, name: string, template: string, kind: "decision" | "record" = "decision"): Control => ({ package: package_, name, template, kind });

export function fixture() {
  const alpha = pkg("alpha", {
    blocks: { grid: { decl: { block: "grid", viewer: pin, requires: ["query@1"], accepts: { source: "literal" }, options: { label: "literal" }, emits: { pick: "literal" } }, hash: H("2") } },
    compositions: {
      main: {
        hash: H("3"),
        text: "",
        decl: {
          composition: "main", kind: "view", subject: { kind: "claim", type: "note" }, params: ["scope"], vars: { picked: { type: "literal" } },
          layout: { type: "tabs" },
          parts: [
            { id: "top", heading: "Top", blocks: [{ id: "list", use: "grid", query: "items", options: { label: "var.picked" }, emits: { pick: "picked" }, acts: [{ intent: "sign", label: "Approve", control: "approve" }] }], parts: [{ id: "deep", blocks: [{ id: "x", use: { package: "beta", block: "card" } }] }] },
            { id: "side", composition: { package: "beta", composition: "inner" } },
          ],
        },
      },
    },
    queries: { items: { path: "queries/items.rq", hash: H("4"), text: "SELECT * {}" } },
    templates: { note: { decl: {} } },
  });
  const beta = pkg("beta", {
    blocks: { card: { decl: { block: "card", viewer: { ...pin, viewer: "card" }, requires: ["open@1"] }, hash: H("5") } },
    compositions: { inner: { hash: H("6"), text: "", decl: { composition: "inner", kind: "view", subject: { kind: "scope" }, parts: [{ id: "p", blocks: [{ id: "c", use: "card" }] }] } } },
  });
  const entries = [{ file: "ui/main.json", slot: "activity", label: "Main", composition: "main", package: "alpha", revision: H("b") } as SlotEntry];
  const loaded: Loaded = {
    packages: { alpha, beta },
    entries,
    controls: new Map([["alpha/approve", control("alpha", "approve", "note")]]),
    refusals: [],
    notAdmitted: ["gamma"],
    versions: [],
    byHash: new Map(),
  };
  const listing: UiListing = {
    packages: [
      row("alpha", { members: [{ role: "block", name: "grid", hash: H("2") }, { role: "query", name: "items", hash: H("4") }], requires: [{ package: "beta", why: "cards" }], references: [{ where: "main/top/deep", what: "block", name: "card", package: "beta" }, { where: "main/side", what: "composition", name: "inner", package: "beta" }], source: { commit: "c".repeat(40) } }),
      row("beta", { references: [] }),
      row("gamma", { allowed: false }),
      row("hostile", { refused: [{ file: "", code: "package.check", reason: "seal broken" }] }),
    ],
  };
  const templates: TemplateInfo[] = [{ name: "note", target: "claim", predicate: "https://example.org/p/notes", package: "alpha", fields: { text: { type: "string", required: true }, kind: { type: "string", values: ["a", "b"] } }, signerRoles: ["https://example.org/role/r"] }, { name: "plain", fields: {} }];
  const queries: QueryInfo[] = [{ name: "items", parameters: [], package: "alpha" }, { name: "beta/other", parameters: ["X"] }];
  return { loaded, listing, templates, queries };
}

