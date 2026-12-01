// mermaid: a diagram from Mermaid text the host wrote into an option. Options:
//   source   the Mermaid text (the host builds it with generated node ids and escaped labels: src/arch/diagrams.ts)
//   caption  a line under the diagram
//   alt      the image's text ("Diagram: 14 packages, 9 references; the same data as the table above")
// The kit draws it in the sandboxed Mermaid frame and hands back SVG text; it is shown as an <img> from a data: URL, so
// nothing in the SVG runs or reaches this frame's DOM. A diagram never links anywhere; navigation goes through the
// tables' rows. Without a Mermaid frame the block says so and the tables stand.
export function mount(el, ctx) {
  el.classList.add("kton-diagram");
  const o = ctx.use.options ?? {};
  const esc = ctx.kit.esc;
  const source = o.source;
  if (typeof source !== "string" || source === "") {
    el.innerHTML = '<div class="kton-error">This diagram has no Mermaid source.</div>';
    el.dataset.drawn = "false";
    return { set() {}, destroy() {} };
  }
  el.innerHTML = '<div class="wb-skel lines" data-area-loading aria-busy="true" role="status"><span class="sr-only">Drawing…</span><i></i><i></i><i></i></div>';
  ctx.kit.mermaid(source).then(
    (r) => {
      const size = r.width ? ` width="${r.width}" height="${r.height}"` : "";
      el.innerHTML = `<img${size} alt="${esc(o.alt ?? o.caption ?? "diagram")}" src="data:image/svg+xml;charset=utf-8,${encodeURIComponent(r.svg)}">${o.caption ? `<div class="kton-caption">${esc(o.caption)}</div>` : ""}`;
      el.dataset.labels = JSON.stringify(r.labels ?? []);
      el.dataset.foreignObjects = String(r.foreignObjects ?? 0);
      el.dataset.drawn = "true";
    },
    (e) => {
      el.innerHTML = `<div class="kton-error">Could not draw the diagram: ${esc(String(e?.message ?? e))}</div>`;
      el.dataset.drawn = "false";
    },
  );
  return { set() {}, destroy() {} };
}
