// The frame code itself (kton-web's base/compose/compose.js, vendored), not just the host: ctx.request must send each
// use's own key and must not hand one use another use's answer. The host keyed its answers per use from the
// start; the frame's query@1 cache was keyed by the query alone, so a second use on the same query never
// reached the host (the approvals part stayed plain). The stand-in DOM below is the little compose.js needs.
import { test } from "node:test";
import assert from "node:assert/strict";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

class El {
  children: El[] = [];
  dataset: Record<string, string> = {};
  style: Record<string, string> = {};
  attrs: Record<string, string> = {};
  hidden = false;
  className = "";
  textContent = "";
  parent: El | null = null;
  ownerDocument = { createElement: () => new El() };
  setAttribute(k: string, v: string) {
    this.attrs[k] = v;
  }
  append(...c: El[]) {
    for (const x of c) {
      x.parent = this;
      this.children.push(x);
    }
  }
  replaceWith(n: El) {
    const i = this.parent?.children.indexOf(this) ?? -1;
    if (this.parent && i >= 0) {
      this.parent.children[i] = n;
      n.parent = this.parent;
    }
  }
  addEventListener() {}
}

type Req = { cap: string; args: { use: string; options?: unknown }; key: string };

test("compose.js: two uses on one query with the same params ask the host once each, tagged with their own key, and get their own answer", async () => {
  const { render } = (await import(pathToFileURL(join(process.cwd(), "media", "kton-web", "base", "compose", "compose.js")).href)) as {
    render: (root: unknown, plan: unknown, host: unknown, state: unknown, onState: unknown, mods: unknown) => unknown;
  };
  const use = (id: string, options: Record<string, unknown>) => ({
    key: `${id}/q`, id: "q", section: id, block: "asks", viewer: "asks", module: "viewers/asks/asks.js",
    requires: ["query@1"], optional: [], ask: "same", params: {}, options, acts: [], emits: {},
  });
  const section = (id: string) => ({ key: id, id, pid: id, heading: id, level: 1, rules: [], uses: [`${id}/q`], composition: "", parent: undefined, unnamed: false });
  const plan = {
    compositions: [{ key: "", package: "p", name: "c", kind: "view", parent: null }],
    sections: [section("records"), section("approvals")],
    uses: [use("records", {}), use("approvals", { annotate: [{ column: "approvals" }] })],
    subject: { identifier: "s" }, root: { package: "p", composition: "c" }, vars: {},
  };
  const shown = new Map<string, string>();
  const asks = {
    mount(_el: El, ctx: { use: { key: string }; request: (cap: string, a: object) => Promise<{ answer: string }> }) {
      void ctx.request("query@1", {}).then((r) => shown.set(ctx.use.key, r.answer));
    },
  };
  const seen: Req[] = [];
  const host = {
    provides: ["query@1"],
    request: async (cap: string, args: Req["args"], key: string) => {
      seen.push({ cap, args, key });
      return { answer: `answer for ${args.use}` };
    },
    intent: async () => ({ refused: "no" }),
  };
  render(new El(), plan, host, {}, () => {}, { "viewers/asks/asks.js": asks });
  for (let i = 0; i < 5; i++) await new Promise((r) => setImmediate(r));
  assert.deepEqual(seen.map((r) => r.args.use).sort(), ["approvals/q", "records/q"], "each use reached the host once");
  assert.ok(seen.every((r) => r.key === r.args.use), "each request carries its own key");
  assert.equal(shown.get("records/q"), "answer for records/q");
  assert.equal(shown.get("approvals/q"), "answer for approvals/q");
});

test("compose.js (kton-web 05519b9): an act's tip from the plan is its button's title, as plain text; none, an empty one or a non-string leaves the button without a title", async () => {
  const { render } = (await import(pathToFileURL(join(process.cwd(), "media", "kton-web", "base", "compose", "compose.js")).href)) as {
    render: (root: unknown, plan: unknown, host: unknown, state: unknown, onState: unknown, mods: unknown) => unknown;
  };
  const acts = [
    { intent: "run", label: "Render", ray: "render", fields: {}, tip: "Stops if this window closes.\nCLI: cockpit workflow run render" },
    { intent: "run", label: "Plain", ray: "plain", fields: {} },
    { intent: "run", label: "Empty", ray: "e", fields: {}, tip: "" },
    { intent: "run", label: "Number", ray: "n", fields: {}, tip: 5 },
    { intent: "run", label: "Markup", ray: "m", fields: {}, tip: "<b>x</b> & y" },
  ];
  const use = { key: "s/a", id: "a", section: "s", block: "asks", viewer: "asks", module: "viewers/asks/asks.js", requires: [], optional: [], ask: "k", params: {}, options: {}, acts, emits: {} };
  const plan = {
    compositions: [{ key: "", package: "p", name: "c", kind: "view", parent: null }],
    sections: [{ key: "s", id: "s", pid: "s", heading: "s", level: 1, rules: [], uses: ["s/a"], composition: "", parent: undefined, unnamed: false }],
    uses: [use], subject: { identifier: "s" }, root: { package: "p", composition: "c" }, vars: {},
  };
  const root = new El();
  render(root, plan, { provides: [], request: async () => ({}), intent: async () => ({}) }, {}, () => {}, { "viewers/asks/asks.js": { mount() {} } });
  for (let i = 0; i < 5; i++) await new Promise((r) => setImmediate(r));
  const buttons: El[] = [];
  const walk = (e: El) => {
    if (e.attrs["data-intent"] === "run" && e.textContent) buttons.push(e);
    e.children.forEach(walk);
  };
  walk(root);
  assert.deepEqual(buttons.map((b) => [b.textContent, b.attrs["title"]]), [
    ["Render", "Stops if this window closes.\nCLI: cockpit workflow run render"],
    ["Plain", undefined],
    ["Empty", undefined],
    ["Number", undefined],
    ["Markup", "<b>x</b> & y"],
  ]);
});
