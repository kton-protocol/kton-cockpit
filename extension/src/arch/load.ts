// What the architecture view reads from the cockpit on open and on Refresh: the setup listings and the questions Q0-Q7.
// Every part is read on its own; one that fails is a message for its own section, never a failure of the others
// (spec §8). Nothing is cached here. Per spec §12.5 none of these answers is forwarded to hosted content: they feed
// host-built text only.
import { ARCH_QUERIES, ARCH_SUPERSEDE, claimTotal, predicateCounts, scopeCounts, scopeNames, scopeOwners, scopeSigners, templateCounts, templateScopes, templateSigners, type ScopeCount, type ScopeSigner, type TemplateScope, type TemplateSigner } from "./queries.js";
import type { Outcome, Transport } from "../transport/port.js";
import type { ConfigShown, IndexRegistries, IndexStatus, SourceStatus } from "../transport/setup.js";

/** A part read, or why it could not be. */
export type Loadable<T> = { readonly ok: true; readonly value: T } | { readonly ok: false; readonly message: string };

export interface ArchRead {
  readonly config: Loadable<ConfigShown>;
  readonly registries: Loadable<IndexRegistries>;
  readonly status: Loadable<IndexStatus>;
  readonly federation: Loadable<SourceStatus[]>;
  readonly version: string;
  /** what the checkout has checked out (doctor's `repo`); absent on a cockpit before it, or when doctor could not be read */
  readonly repo?: import("../transport/port.js").RepoState;
  /** when doctor was read (ms): the head line says how long ago */
  readonly repoReadAt?: number;
  /** doctor's refusal (a branch mismatch), as the cockpit says it */
  readonly refused?: { readonly reason: string; readonly code?: string; readonly written?: string; readonly checkout?: string };
  /** key id -> name, from the trust ring (`show/snapshot` names) */
  readonly names: Readonly<Record<string, string>>;
  readonly total: Loadable<number>;
  readonly scopes: Loadable<ScopeCount[]>;
  /** each seed's label as the cockpit read it (the claims dataset's claimGraphs of the same answer); empty when it sends none */
  readonly scopeNames?: ReadonlyMap<string, string>;
  readonly templates: Loadable<Array<{ readonly template: string; readonly n: number }>>;
  readonly signers: Loadable<TemplateSigner[]>;
  readonly templateScopes: Loadable<TemplateScope[]>;
  readonly owners: Loadable<Map<string, string>>;
  /** who signed into each scope (a branch row's people); absent: not read (the seeds' owners stand for them) */
  readonly scopeSigners?: Loadable<ScopeSigner[]>;
  readonly predicates: Loadable<Array<{ readonly predicate: string; readonly kind: string; readonly n: number }>>;
}

const message = (e: unknown): string => (e instanceof Error ? e.message : String(e));

async function part<T>(read: () => Promise<Outcome<T>>): Promise<Loadable<T>> {
  try {
    const out = await read();
    return out.ok ? { ok: true, value: out.value } : { ok: false, message: `the cockpit refused: ${out.refusal.reason}` };
  } catch (e) {
    return { ok: false, message: message(e) };
  }
}

/** Read everything the view shows that is not the package listing. All parts run at once (the window's queue limits how many are in flight). */
export async function readArch(t: Transport): Promise<ArchRead> {
  const ask = <R>(name: keyof typeof ARCH_QUERIES, read: (a: import("../transport/port.js").AskResult) => R): Promise<Loadable<R>> =>
    part(async () => {
      const out = await t.ask({ query: "sparql", sparql: ARCH_QUERIES[name] as string, format: "sparql-results+json", timeoutSeconds: 110 }, { supersede: ARCH_SUPERSEDE(name) });
      return out.ok ? { ok: true as const, value: read(out.value) } : out;
    });
  const [config, registries, status, federation, version, graph, total, scopesRead, templates, signers, tscopes, owners, predicates, signersRead] = await Promise.all([
    part(() => t.configGet()),
    part(() => t.indexRegistries()),
    part(() => t.indexStatus()),
    part(() => t.federationList()),
    t.version().then((v) => (v.ok ? v.value.text : ""), () => ""),
    part(() => t.graph()),
    ask("arch_claims", claimTotal),
    ask("arch_scopes", (a) => ({ counts: scopeCounts(a), names: scopeNames(a) })),
    ask("arch_templates", templateCounts),
    ask("arch_template_signers", templateSigners),
    ask("arch_template_scopes", templateScopes),
    ask("arch_scope_owners", scopeOwners),
    ask("arch_predicates", predicateCounts),
    ask("arch_scope_signers", scopeSigners),
  ]);
  const scopes: Loadable<ScopeCount[]> = scopesRead.ok ? { ok: true, value: scopesRead.value.counts } : scopesRead;
  const scopeNamesRead: ReadonlyMap<string, string> = scopesRead.ok ? scopesRead.value.names : new Map();
  let repo: import("../transport/port.js").RepoState | undefined;
  let refused: import("../transport/port.js").DoctorReport["refused"];
  const repoReadAt = Date.now();
  try {
    const d = await t.doctor();
    repo = d.repo;
    refused = d.refused;
  } catch {
    // a doctor that cannot be read says nothing here: the head keeps what the configuration writes
  }
  const names: Record<string, string> = {};
  if (graph.ok) for (const [k, v] of Object.entries(graph.value.names)) if (typeof v === "string") names[k] = v;
  return { config, registries, status, federation, version, ...(repo ? { repo, repoReadAt } : {}), ...(refused ? { refused } : {}), names, total, scopes, scopeNames: scopeNamesRead, templates, signers, templateScopes: tscopes, owners, predicates, scopeSigners: signersRead };
}
