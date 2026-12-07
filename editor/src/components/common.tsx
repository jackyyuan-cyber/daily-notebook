// The few shared controls the document uses: popup menus, debounced saves,
// the growing title field.
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ComponentType } from "react";
import { createPortal } from "react-dom";
import { FLUSH_EVENT, trackSave } from "../lib/saves";

export interface MenuEntry {
  label?: string;
  icon?: ComponentType<{ size?: number }>;
  danger?: boolean;
  hint?: string;
  /** Nesting level, for tree-shaped lists such as folders. */
  indent?: number;
  separator?: boolean;
  onClick?: () => void;
}

/** A popup menu at a point, closed by clicking outside or Escape. */
export function PopupMenu({ x, y, items, onClose }: { x: number; y: number; items: MenuEntry[]; onClose: () => void }) {
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState({ x, y });
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const r = el.getBoundingClientRect();
    setPos({ x: Math.min(x, innerWidth - r.width - 8), y: Math.min(y, innerHeight - r.height - 8) });
  }, [x, y]);
  useEffect(() => {
    const down = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) onClose();
    };
    const key = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("mousedown", down, true);
    window.addEventListener("keydown", key);
    window.addEventListener("blur", onClose);
    return () => {
      window.removeEventListener("mousedown", down, true);
      window.removeEventListener("keydown", key);
      window.removeEventListener("blur", onClose);
    };
  }, [onClose]);
  return createPortal(
    <div className="menu" ref={ref} style={{ left: pos.x, top: pos.y }}>
      {items.map((it, i) =>
        it.separator ? (
          <div className="menu-sep" key={i} />
        ) : (
          <button
            key={i}
            className={"menu-item" + (it.danger ? " danger" : "")}
            style={it.indent ? { paddingLeft: 8 + it.indent * 16 } : undefined}
            onClick={() => {
              onClose();
              it.onClick?.();
            }}
          >
            {it.icon && <it.icon size={15} />}
            {it.label}
            {it.hint && <span className="menu-hint">{it.hint}</span>}
          </button>
        ),
      )}
    </div>,
    document.body,
  );
}

/** State for a PopupMenu opened from a click or a right-click. */
export function useMenu() {
  const [menu, setMenu] = useState<{ x: number; y: number; items: MenuEntry[] } | null>(null);
  const close = useCallback(() => setMenu(null), []);
  const open = useCallback((e: { clientX: number; clientY: number; preventDefault(): void }, items: MenuEntry[]) => {
    e.preventDefault();
    setMenu({ x: e.clientX, y: e.clientY, items });
  }, []);
  const openBelow = useCallback((el: HTMLElement, items: MenuEntry[]) => {
    const r = el.getBoundingClientRect();
    setMenu({ x: r.right - 180, y: r.bottom + 4, items });
  }, []);
  const node = menu && <PopupMenu {...menu} onClose={close} />;
  return { open, openBelow, node };
}

/**
 * Debounces saves and flushes the pending one when the component unmounts
 * or the key (e.g. the note id) changes, so switching notes never loses text.
 */
export function useSaver<T>(save: (value: T) => Promise<void> | void, delay = 400) {
  const pending = useRef<{ value: T } | null>(null);
  const timer = useRef<number | undefined>(undefined);
  const saveRef = useRef(save);
  saveRef.current = save;
  const [status, setStatus] = useState<"idle" | "pending" | "saved">("idle");

  const flush = useCallback(() => {
    clearTimeout(timer.current);
    const p = pending.current;
    pending.current = null;
    if (p) {
      void trackSave(Promise.resolve(saveRef.current(p.value))).then(() => setStatus("saved"));
    }
  }, []);

  const schedule = useCallback(
    (value: T) => {
      pending.current = { value };
      setStatus("pending");
      clearTimeout(timer.current);
      timer.current = window.setTimeout(flush, delay);
    },
    [delay, flush],
  );

  useEffect(() => {
    window.addEventListener(FLUSH_EVENT, flush);
    return () => {
      window.removeEventListener(FLUSH_EVENT, flush);
      flush();
    };
  }, [flush]);
  return { schedule, flush, status };
}

/** A textarea that grows with its content, used for document titles. */
export function AutoTextarea({
  ref: outer,
  ...props
}: React.TextareaHTMLAttributes<HTMLTextAreaElement> & { value: string; ref?: React.Ref<HTMLTextAreaElement> }) {
  const ref = useRef<HTMLTextAreaElement>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    el.style.height = "0px";
    el.style.height = el.scrollHeight + "px";
  }, [props.value]);
  const setRef = useCallback(
    (el: HTMLTextAreaElement | null) => {
      ref.current = el;
      if (typeof outer === "function") outer(el);
      else if (outer) (outer as React.RefObject<HTMLTextAreaElement | null>).current = el;
    },
    [outer],
  );
  return <textarea ref={setRef} rows={1} {...props} />;
}

