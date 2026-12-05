import { useEffect, useLayoutEffect, useRef, useState, type CSSProperties } from "react";
import { createPortal } from "react-dom";
import { CalendarDays, ChevronLeft, ChevronRight, X } from "lucide-react";
import { addDays, addMonths, daysInMonth, monthLabel, monthOf, parseISODate, today, weekday } from "../lib/date";

const HEADS = ["一", "二", "三", "四", "五", "六", "日"];

/** 12月2日 周三, with the year when it isn't this year. */
function label(iso: string): string {
  const d = parseISODate(iso);
  const md = `${d.getMonth() + 1}月${d.getDate()}日 ${weekday(iso)}`;
  return d.getFullYear() === new Date().getFullYear() ? md : `${d.getFullYear()}年${md}`;
}

/** The 6×7 grid of days shown for a month, Monday first. */
function gridDays(month: string): string[] {
  const first = `${month}-01`;
  const lead = (parseISODate(first).getDay() + 6) % 7;
  const start = addDays(first, -lead);
  return Array.from({ length: 42 }, (_, i) => addDays(start, i));
}

/**
 * A date field in the app's own style: a button showing the date and a
 * calendar popover. Values are YYYY-MM-DD; "" means no date (only reachable
 * when `clearable`).
 */
export function DateInput({
  value,
  onChange,
  min,
  clearable,
  placeholder = "选择日期",
  className,
  style,
}: {
  value: string;
  onChange: (iso: string) => void;
  min?: string;
  clearable?: boolean;
  placeholder?: string;
  className?: string;
  style?: CSSProperties;
}) {
  const btn = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const close = (refocus = true) => {
    setOpen(false);
    if (refocus) btn.current?.focus();
  };

  return (
    <>
      <button
        ref={btn}
        type="button"
        className={"field date-input" + (open ? " open" : "") + (className ? " " + className : "")}
        style={style}
        onClick={() => setOpen((o) => !o)}
        onKeyDown={(e) => {
          if (e.key === "ArrowDown" && !open) {
            e.preventDefault();
            setOpen(true);
          }
        }}
      >
        <CalendarDays size={14} className="date-input-icon" />
        <span className={"date-input-text" + (value ? "" : " placeholder")}>{value ? label(value) : placeholder}</span>
        {clearable && value && (
          <span
            className="date-input-clear"
            role="button"
            aria-label="清除日期"
            onClick={(e) => {
              e.stopPropagation();
              onChange("");
            }}
          >
            <X size={12} />
          </span>
        )}
      </button>
      {open && btn.current && (
        <Calendar
          anchor={btn.current}
          value={value}
          min={min}
          clearable={clearable}
          onPick={(iso) => {
            onChange(iso);
            close();
          }}
          onClose={close}
        />
      )}
    </>
  );
}

function Calendar({
  anchor,
  value,
  min,
  clearable,
  onPick,
  onClose,
}: {
  anchor: HTMLElement;
  value: string;
  min?: string;
  clearable?: boolean;
  onPick: (iso: string) => void;
  onClose: (refocus?: boolean) => void;
}) {
  const t = today();
  const ref = useRef<HTMLDivElement>(null);
  const [focus, setFocus] = useState(value || (min && min > t ? min : t));
  const [month, setMonth] = useState(monthOf(focus));
  const [pos, setPos] = useState<{ left: number; top: number } | null>(null);

  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const a = anchor.getBoundingClientRect();
    const r = el.getBoundingClientRect();
    const below = a.bottom + 4 + r.height <= innerHeight - 8;
    setPos({
      left: Math.max(8, Math.min(a.left, innerWidth - r.width - 8)),
      top: below ? a.bottom + 4 : Math.max(8, a.top - 4 - r.height),
    });
  }, [anchor]);

  useEffect(() => {
    ref.current?.querySelector<HTMLElement>(".cal-day.focus")?.focus();
  }, [focus, pos]);

  useEffect(() => {
    const down = (e: MouseEvent) => {
      const n = e.target as Node;
      if (!ref.current?.contains(n) && !anchor.contains(n)) onClose(false);
    };
    const blur = () => onClose(false);
    window.addEventListener("mousedown", down, true);
    window.addEventListener("blur", blur);
    return () => {
      window.removeEventListener("mousedown", down, true);
      window.removeEventListener("blur", blur);
    };
  }, [anchor, onClose]);

  const blocked = (iso: string) => !!min && iso < min;
  const moveFocus = (iso: string) => {
    setFocus(iso);
    setMonth(monthOf(iso));
  };
  const shiftMonth = (delta: number) => {
    const m = addMonths(month, delta);
    setMonth(m);
    const day = Math.min(parseISODate(focus).getDate(), daysInMonth(m));
    setFocus(`${m}-${String(day).padStart(2, "0")}`);
  };

  const onKey = (e: React.KeyboardEvent) => {
    const step: Record<string, number> = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -7, ArrowDown: 7 };
    if (e.key in step) moveFocus(addDays(focus, step[e.key]!));
    else if (e.key === "PageUp") shiftMonth(e.shiftKey ? -12 : -1);
    else if (e.key === "PageDown") shiftMonth(e.shiftKey ? 12 : 1);
    else if (e.key === "Home") moveFocus(addDays(focus, -((parseISODate(focus).getDay() + 6) % 7)));
    else if (e.key === "End") moveFocus(addDays(focus, 6 - ((parseISODate(focus).getDay() + 6) % 7)));
    else if (e.key === "Escape") onClose();
    else if (e.key === "Tab") return onClose(false);
    else return;
    e.preventDefault();
    e.stopPropagation();
  };

  return createPortal(
    <div
      ref={ref}
      className="menu cal"
      role="dialog"
      aria-label="选择日期"
      style={pos ?? { visibility: "hidden", left: 0, top: 0 }}
      onKeyDown={onKey}
    >
      <div className="cal-head">
        <span className="cal-title">{monthLabel(month)}</span>
        <button type="button" className="cal-nav" tabIndex={-1} aria-label="上个月" onClick={() => shiftMonth(-1)}>
          <ChevronLeft size={15} />
        </button>
        <button type="button" className="cal-nav" tabIndex={-1} aria-label="下个月" onClick={() => shiftMonth(1)}>
          <ChevronRight size={15} />
        </button>
      </div>
      <div className="cal-grid" role="grid">
        {HEADS.map((h) => (
          <span key={h} className="cal-wd">
            {h}
          </span>
        ))}
        {gridDays(month).map((iso) => {
          const cls =
            "cal-day" +
            (monthOf(iso) !== month ? " out" : "") +
            (iso === t ? " today" : "") +
            (iso === value ? " on" : "") +
            (iso === focus ? " focus" : "");
          return (
            <button
              key={iso}
              type="button"
              className={cls}
              tabIndex={iso === focus ? 0 : -1}
              disabled={blocked(iso)}
              aria-pressed={iso === value}
              aria-label={label(iso)}
              onClick={() => onPick(iso)}
            >
              {parseISODate(iso).getDate()}
            </button>
          );
        })}
      </div>
      <div className="cal-foot">
        <button type="button" className="cal-link" disabled={blocked(t)} onClick={() => onPick(t)}>
          今天
        </button>
        {clearable && value && (
          <button type="button" className="cal-link quiet" onClick={() => onPick("")}>
            清除
          </button>
        )}
      </div>
    </div>,
    document.body,
  );
}
