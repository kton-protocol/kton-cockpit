// Neutral packages for the job monitor's tests: p1 and p2, compositions c1..c3, parts, acts, controls and templates (no real names).
import type { MirrorPackage } from "../src/packages/model.js";

const use = (id: string, acts: unknown[] = []) => ({ id, use: { package: "@workbench", block: "notice" }, options: {}, acts });
const pkg = (name: string, o: Omit<Partial<MirrorPackage>, "compositions"> & { compositions?: Record<string, Record<string, unknown>> }): MirrorPackage => ({
  name, id: name, revision: "1", blocks: {}, queries: {}, content: {}, viewers: {}, leaves: {}, controls: {}, templates: {},
  ...o,
  compositions: Object.fromEntries(Object.entries(o.compositions ?? {}).map(([k, decl]) => [k, { decl, hash: `h-${k}`, text: JSON.stringify(decl) }])),
}) as MirrorPackage;

export function jobsFixture(): { packages: Record<string, MirrorPackage> } {
  const p1 = pkg("p1", {
    requires: [{ package: "p2" }],
    controls: { "ask-control": { decl: { template: "ask-thing" } }, decide: { decl: { template: "decides" } }, "ask-two-control": { decl: { template: "ask-two" } }, "orig-control": { decl: { template: "orig-ask" } }, "bare-control": { decl: { template: "bare-ask" } } },
    templates: { "ask-thing": { decl: {} }, "ask-thing-result": { decl: { answers: "ask-thing" } }, decides: { decl: {} }, "ask-two": { decl: { fields: {} } }, "orig-ask": { decl: { fields: { origin: { type: "string" } } } }, "bare-ask": { decl: { fields: { text: { type: "string" } } } } },
    compositions: {
      c1: {
        composition: "c1", kind: "view",
        parts: [
          { id: "a", blocks: [use("b1", [{ intent: "run", ray: "render", label: "Render" }, { intent: "sign", control: "ask-control", label: "Ask" }, { intent: "sign", control: "decide", label: "Decide" }, { intent: "open" }])],
            parts: [{ id: "a1", blocks: [use("b2")] }] },
          { id: "b", composition: { package: "p2", composition: "c2" }, blocks: [use("b3", [{ intent: "record", control: "far", from: { package: "p2" }, label: "Far ask" }])] },
          { id: "c", composition: "c1", blocks: [] },
        ],
        eachPart: [use("e1", [{ intent: "run", ray: "each-ray", label: "Each" }])],
      },
      c3: { composition: "c3", kind: "view", parts: [{ id: "z", blocks: [use("b5", [
        { intent: "record", control: "ask-two-control", label: "Ask two" }, // answered by a template of ANOTHER package (p2)
        { intent: "record", control: "orig-control", label: "With origin" }, // no answer template anywhere, but it declares `origin`
        { intent: "record", control: "bare-control", label: "Bare" }, // neither: not a request
      ])] }] },
    },
  });
  const p2 = pkg("p2", {
    requires: [{ package: "p1" }],
    controls: { far: { decl: { template: "ask-thing" } } },
    templates: { "ask-two-result": { decl: { answers: "ask-two" } } },
    compositions: { c2: { composition: "c2", kind: "view", parts: [{ id: "x", blocks: [use("b4", [{ intent: "run", ray: "far-ray" }])] }] } },
  });
  return { packages: { p1, p2 } };
}
