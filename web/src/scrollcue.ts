import { useEffect } from "react";

/** Marks which side of a scrolling table still has columns, for the CSS fade. */
function mark(el: HTMLElement) {
  const left = el.scrollLeft > 1;
  const right = el.scrollLeft + el.clientWidth < el.scrollWidth - 1;
  const cue = left && right ? "both" : left ? "left" : right ? "right" : "";
  if ((el.dataset.cue ?? "") !== cue) {
    if (cue) el.dataset.cue = cue;
    else delete el.dataset.cue;
  }
}

/**
 * Keeps data-cue up to date on every .table-wrap: on scroll, on resize and
 * when pages render new tables. One listener for the whole app.
 */
export function useScrollCue() {
  useEffect(() => {
    let frame = 0;
    const all = () => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => document.querySelectorAll<HTMLElement>(".table-wrap").forEach(mark));
    };
    const onScroll = (e: Event) => {
      if (e.target instanceof HTMLElement && e.target.classList.contains("table-wrap")) mark(e.target);
    };
    const mo = new MutationObserver(all);
    mo.observe(document.body, { childList: true, subtree: true });
    window.addEventListener("resize", all);
    document.addEventListener("scroll", onScroll, true);
    all();
    return () => {
      cancelAnimationFrame(frame);
      mo.disconnect();
      window.removeEventListener("resize", all);
      document.removeEventListener("scroll", onScroll, true);
    };
  }, []);
}
