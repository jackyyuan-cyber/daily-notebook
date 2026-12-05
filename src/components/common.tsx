import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ComponentType,
  type ReactNode,
} from "react";
import { createPortal } from "react-dom";
import { FLUSH_EVENT, trackSave } from "../lib/saves";

/**
 * Where the list column's header goes instead of atop the list: the 邮件
 * layout's toolbar provides its list section here. Null keeps it in place.
 */
export const HeaderSlot = createContext<HTMLElement | null>(null);

/** The 36px row atop a list or page: a title on the left, actions on the right. */
export function ColHeader({ children, className }: { children: ReactNode; className?: string }) {
  const slot = useContext(HeaderSlot);
  const header = <div className={"col-header" + (className ? " " + className : "")}>{children}</div>;
  return slot ? createPortal(header, slot) : header;
}

/** A quiet placeholder: a short line of text and, optionally, an action. */
export function Empty({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="empty">
      <div className="empty-title">{title}</div>
      {children}
    </div>
  );
}

/** On/off for one setting: a checkbox drawn as a switch. */
export function Switch({
  checked,
  onChange,
  disabled,
  label,
}: {
  checked: boolean;
  onChange: (on: boolean) => void;
  disabled?: boolean;
  label: string;
}) {
  return (
    <input
      type="checkbox"
      role="switch"
      className="switch"
      aria-label={label}
      checked={checked}
      disabled={disabled}
      onChange={(e) => onChange(e.target.checked)}
    />
  );
}

/** A settings row: the label (and a short note when it says something new) on the left, the control on the right. */
export function SettingRow({ label, hint, children }: { label: string; hint?: ReactNode; children: ReactNode }) {
  return (
    <div className="settings-row">
      <div className="settings-row-text">
        <div className="settings-row-label">{label}</div>
        {hint && <div className="settings-row-hint">{hint}</div>}
      </div>
      <div className="settings-row-control">{children}</div>
    </div>
  );
}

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

export interface TabItem<K extends string> {
  key: K;
  label: ReactNode;
}

/** Underlined tabs whose underline slides to the selected one. */
export function Tabs<K extends string>({
  items,
  value,
  onChange,
  className = "",
}: {
  items: TabItem<K>[];
  value: K;
  onChange: (key: K) => void;
  className?: string;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const [ink, setInk] = useState<{ left: number; width: number } | null>(null);
  useLayoutEffect(() => {
    const el = ref.current?.querySelector<HTMLElement>("button.on");
    if (el) setInk({ left: el.offsetLeft, width: el.offsetWidth });
  }, [value, items.length]);
  return (
    <div className={"tabs " + className} ref={ref} role="tablist">
      {items.map((it) => (
        <button
          key={it.key}
          type="button"
          role="tab"
          aria-selected={it.key === value}
          className={it.key === value ? "on" : ""}
          onClick={() => onChange(it.key)}
        >
          {it.label}
        </button>
      ))}
      {ink && <span className="tab-ink" style={{ transform: `translateX(${ink.left}px)`, width: ink.width }} />}
    </div>
  );
}

export const isTyping = (t: EventTarget | null) =>
  t instanceof HTMLElement && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName));

/**
 * ↑ / ↓ move the selection through a list when nothing is being typed in,
 * keeping the selected row in view.
 */
export function useListKeys(ids: string[], current: string | null, select: (id: string) => void) {
  const state = useRef({ ids, current, select });
  state.current = { ids, current, select };
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.key !== "ArrowDown" && e.key !== "ArrowUp") || e.metaKey || e.altKey || isTyping(e.target)) return;
      if (document.querySelector(".overlay, .menu")) return;
      const { ids, current, select } = state.current;
      if (!ids.length) return;
      e.preventDefault();
      const i = current ? ids.indexOf(current) : -1;
      const next = ids[e.key === "ArrowDown" ? Math.min(i + 1, ids.length - 1) : Math.max(i - 1, 0)]!;
      select(next);
      requestAnimationFrame(() =>
        document.querySelector(`[data-row-id="${CSS.escape(next)}"]`)?.scrollIntoView({ block: "nearest" }),
      );
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
}
