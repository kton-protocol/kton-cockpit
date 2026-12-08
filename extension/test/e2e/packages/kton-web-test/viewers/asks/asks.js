// asks: a test viewer that asks its use's query once (query@1) and shows whose answer came back. The test
// shell answers every query@1 with the asking use's key, so two uses on one query must each show their own.
export function mount(el, ctx) {
  el.innerHTML = `<div>answer for: <b data-asks-out>…</b></div>`;
  const out = el.querySelector("[data-asks-out]");
  ctx.request("query@1", {}).then(
    (r) => (out.textContent = r?.results?.bindings?.[0]?.use?.value ?? "(no rows)"),
    (e) => (out.textContent = `refused: ${e.message}`));
}
