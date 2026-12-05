import { useLayoutEffect, useRef } from "react";

interface Props {
  axis: "x" | "y";
  /** CSS variable that holds the size, set on the element `scope` returns. */
  cssVar: string;
  storageKey: string;
  /** Where the variable lives, found from the handle. */
  scope: (handle: HTMLElement) => HTMLElement | null;
  min: number;
  /** Largest size for the current window, found from the handle. */
  max: (handle: HTMLElement) => number;
  className: string;
}

/**
 * A divider that resizes the element right before it. The size goes into a CSS
 * variable on the fly, so a drag re-renders nothing, and is kept across
 * launches. Double-click goes back to the stylesheet's default.
 */
export function Resizer({ axis, cssVar, storageKey, scope, min, max, className }: Props) {
  const ref = useRef<HTMLDivElement>(null);

  useLayoutEffect(() => {
    const host = scope(ref.current!);
    const saved = Number(localStorage.getItem(storageKey));
    if (host && saved) host.style.setProperty(cssVar, `${saved}px`);
    return () => {
      host?.style.removeProperty(cssVar);
    };
  }, [cssVar, storageKey]);

  const start = (e: React.PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return;
    const handle = e.currentTarget;
    const host = scope(handle);
    const sized = handle.previousElementSibling as HTMLElement | null;
    if (!host || !sized) return;
    e.preventDefault();
    handle.setPointerCapture(e.pointerId);
    const from = axis === "x" ? e.clientX : e.clientY;
    const box = sized.getBoundingClientRect();
    const base = axis === "x" ? box.width : box.height;
    const top = max(handle);
    let size = base;
    const cursor = axis === "x" ? "col-resize" : "row-resize";
    document.documentElement.classList.add("resizing");
    document.documentElement.style.cursor = cursor;

    const move = (ev: PointerEvent) => {
      const delta = (axis === "x" ? ev.clientX : ev.clientY) - from;
      size = Math.round(Math.min(top, Math.max(min, base + delta)));
      host.style.setProperty(cssVar, `${size}px`);
    };
    const up = () => {
      handle.removeEventListener("pointermove", move);
      handle.removeEventListener("pointerup", up);
      handle.removeEventListener("pointercancel", up);
      document.documentElement.classList.remove("resizing");
      document.documentElement.style.cursor = "";
      if (size !== base) localStorage.setItem(storageKey, String(size));
    };
    handle.addEventListener("pointermove", move);
    handle.addEventListener("pointerup", up);
    handle.addEventListener("pointercancel", up);
  };

  return (
    <div
      ref={ref}
      className={`resizer ${axis} ${className}`}
      role="separator"
      aria-orientation={axis === "x" ? "vertical" : "horizontal"}
      title="拖动调整大小，双击复原"
      onPointerDown={start}
      onDoubleClick={(e) => {
        scope(e.currentTarget)?.style.removeProperty(cssVar);
        localStorage.removeItem(storageKey);
      }}
    />
  );
}
