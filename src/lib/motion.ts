// Small helpers for motion that CSS alone cannot express.

const reduced = () => matchMedia("(prefers-reduced-motion: reduce)").matches;

/**
 * Collapses a list row out of view before the data behind it goes away, so
 * the rows below slide up instead of jumping. Resolves when it is done (at
 * once when the row is not on screen or motion is reduced).
 */
export async function exitRow(id: string): Promise<void> {
  const el = document.querySelector<HTMLElement>(`[data-row-id="${CSS.escape(id)}"]`);
  if (!el || reduced()) return;
  const h = el.offsetHeight;
  const anim = el.animate(
    [
      { opacity: 1, height: `${h}px`, marginTop: getComputedStyle(el).marginTop },
      { opacity: 0, height: "0px", paddingTop: "0px", paddingBottom: "0px", marginTop: "0px" },
    ],
    { duration: 200, easing: "cubic-bezier(0.4, 0, 0.2, 1)", fill: "forwards" },
  );
  el.style.overflow = "hidden";
  el.style.pointerEvents = "none";
  await anim.finished.catch(() => {});
}

export const wait = (ms: number) => new Promise<void>((r) => setTimeout(r, reduced() ? 0 : ms));

/** The id of the row after (or else before) a row, to select once it goes. */
export function neighborRowId(id: string): string | null {
  const row = document.querySelector<HTMLElement>(`[data-row-id="${CSS.escape(id)}"]`);
  if (!row) return null;
  const pick = (el: Element | null): string | null => {
    while (el && !(el instanceof HTMLElement && el.dataset.rowId)) el = el.nextElementSibling;
    return el instanceof HTMLElement ? (el.dataset.rowId ?? null) : null;
  };
  const after = pick(row.nextElementSibling);
  if (after) return after;
  let prev = row.previousElementSibling;
  while (prev && !(prev instanceof HTMLElement && prev.dataset.rowId)) prev = prev.previousElementSibling;
  return prev instanceof HTMLElement ? (prev.dataset.rowId ?? null) : null;
}
