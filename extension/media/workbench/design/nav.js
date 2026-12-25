// The section nav's highlight: the link of the section on screen is on (it used to follow only clicks, so it could name
// another section than the one on screen). Pure: the frame decorator (frame-design.js) measures, this decides.
//
// parts:   the nav's sections in document order, {id, top, bottom} relative to the viewport (getBoundingClientRect)
// line:    where the sticky bar ends (its height plus a few pixels): a section whose head has passed it is the one read
// viewH:   the viewport's height
// atBottom the page cannot scroll further: the last sections may never reach the line, so the one clicked (if it is on
//          screen) or else the last one on screen is shown
// clicked: the id of the link last clicked (kept while its section is on screen at the bottom of the page)
// a section scrolled to the bar lands within a pixel of the line (rounded heights, fractional offsets): it counts as reached
const EPS = 1;

/** The id of the section the reader is in, or "" when there is none. */
export function shownSection(parts, { line = 0, viewH = Infinity, atBottom = false, clicked = "" } = {}) {
  const ps = (parts ?? []).filter((p) => p && typeof p.id === "string" && Number.isFinite(p.top) && Number.isFinite(p.bottom) && p.bottom > p.top);
  if (!ps.length) return "";
  const onScreen = ps.filter((p) => p.bottom > line && p.top < viewH);
  if (atBottom && onScreen.length) {
    if (clicked && onScreen.some((p) => p.id === clicked)) return clicked;
    return onScreen[onScreen.length - 1].id;
  }
  // the section whose head passed the line last: the greatest top at or above it; sections side by side (equal tops,
  // e.g. summary | spot check) keep the first
  let best = null;
  for (const p of ps) if (p.top <= line + EPS && (!best || p.top > best.top)) best = p;
  return (best ?? ps[0]).id;
}

/**
 * The sections the nav links to, from the view's top sections (elements): a section that only groups others beside each
 * other stands for those; the banner's is none; and a section inside tabs is none, as the tabs already lead to it (a nav
 * above them would be a second tab bar).
 */
export function navSections(top) {
  return [...top].flatMap((p) => {
    if (p.classList.contains("wb-banner-part") || p.closest(".kton-layout-tabs")) return [];
    const group = !p.querySelector(":scope > .kton-block") && p.querySelector(":scope > .kton-layout:not(.kton-layout-tabs)");
    return group ? [...group.querySelectorAll(":scope > .kton-cell > section.kton-part")] : [p];
  });
}

/**
 * The count a nav link shows for a part: the cards' count when it has cards, else the row count of the part's MAIN table,
 * else nothing. The main table is the first table of the part in document order that carries a count (`counts`: the
 * data-count of each of the part's tables, in document order; a table in the part's tabs included). Other tables of the
 * part (evidence, details) are never added: the badge is the number the part's heading names. Returns a string or undefined.
 */
export function navCount(cardsCount, counts = []) {
  if (cardsCount !== undefined && cardsCount !== null && cardsCount !== "") return String(cardsCount);
  const first = counts.map((c) => (c === "" || c === null || c === undefined ? NaN : Number(c))).find((x) => Number.isFinite(x));
  return first === undefined ? undefined : String(first);
}

/**
 * The height of what stays on screen at the top. Wide: the whole bar (banner, loading line, nav). Narrow (below 440 px):
 * only the banner and the loading line; the nav scrolls away with the page. `h`: {bar, banner, index} heights in px.
 */
export function stickyHeight(h, narrow) {
  const n = (x) => (Number.isFinite(x) && x > 0 ? x : 0);
  return narrow ? n(h?.banner) + n(h?.index) : n(h?.bar);
}
