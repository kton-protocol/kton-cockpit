// filter: one choice out of a few, as a segmented control (a radio group), that sets a variable of the composition.
// It asks nothing and acts on nothing: the chosen value is emitted as `value`, and the blocks that read the variable
// ask again. Options:
//   choices  "value|Label" each (the label is optional): the segments, in this order
//   default  the segment shown as chosen at first (default: the first choice); keep it the same as the variable's own
//            default in the composition: nothing is emitted until the reader chooses
//   label    the group's legend (default "Show")
// The choice is kept in the view's state (ctx.state), so it survives a redraw of the frame. Keys: the arrow keys move
// within the group (native radios); the chosen segment is the one that is checked.
let seq = 0;
export function mount(el, ctx) {
  const esc = ctx.kit.esc;
  const o = ctx.use.options ?? {};
  const list = choicesOf(o.choices);
  const id = `flt-${seq++}`;
  let at = chosen(list, ctx.state?.value, o.default);
  const draw = () => {
    el.innerHTML = list.length
      ? `<div class="kton-filter" data-filter><fieldset class="seg" data-choices="filter"><legend>${esc(o.label ?? "Show")}</legend><span class="opts">${list
          .map((c) => `<label><input type="radio" name="${id}" value="${esc(c.value)}" data-testid="filter-${esc(c.value)}"${c.value === at ? " checked" : ""}><span>${esc(c.label)}</span></label>`)
          .join("")}</span></fieldset></div>`
      : `<p class="kton-muted" data-filter-empty>No choices.</p>`;
    for (const r of el.querySelectorAll("input[type=radio]")) {
      r.addEventListener("change", () => {
        if (!r.checked || r.value === at) return;
        at = r.value;
        ctx.setState({ value: at });
      });
    }
  };
  draw();
  return { set() {}, destroy() {} };
}

/** "value|Label" → [{value, label}], without empty values and repeats. */
export function choicesOf(list) {
  const seen = new Set();
  const out = [];
  for (const x of Array.isArray(list) ? list : []) {
    const s = String(x);
    const i = s.indexOf("|");
    const value = (i < 0 ? s : s.slice(0, i)).trim();
    if (!value || seen.has(value)) continue;
    seen.add(value);
    out.push({ value, label: i < 0 ? value : s.slice(i + 1) || value });
  }
  return out;
}

/** The value in force: the kept one, else the default, else the first choice; only a value that is a choice. */
export function chosen(list, kept, dflt) {
  const has = (v) => list.some((c) => c.value === v);
  if (has(kept)) return kept;
  if (has(dflt)) return dflt;
  return list[0]?.value ?? "";
}
