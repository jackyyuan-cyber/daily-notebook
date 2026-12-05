// The floating quick capture panel (⌥Space from anywhere): one box whose text
// is appended to today's journal. It runs in its own window, as /?quick.
import { useEffect, useRef, useState } from "react";
import { isMyGo } from "mygo-runtime";
import { Quick } from "../../mygo";
import { applyTheme, type ThemePref } from "../../store/ui";
import { friendlyDate, today } from "../../lib/date";
import { ACCENT_KEY, applyAccent, savedAccent } from "../../lib/accent";
import { captureToJournal } from "./quick";

const DRAFT_KEY = "dn-quick-draft";
const themePref = () => (localStorage.getItem("dn-theme") as ThemePref | null) ?? "system";

async function hide() {
  if (isMyGo()) await Quick.hide();
}

export function QuickCapture() {
  // A draft put away with Esc or by clicking elsewhere is there next time.
  const [text, setText] = useState(() => localStorage.getItem(DRAFT_KEY) ?? "");
  const [date, setDate] = useState(today);
  const [saving, setSaving] = useState(false);
  const ref = useRef<HTMLTextAreaElement>(null);

  useEffect(() => {
    applyTheme(themePref());
    applyAccent(savedAccent());
    // The main window changes the theme or the day rolls over while hidden.
    const onStorage = (e: StorageEvent) => {
      if (e.key === "dn-theme") applyTheme(themePref());
      if (e.key === ACCENT_KEY) applyAccent(savedAccent());
    };
    const onFocus = () => {
      setDate(today());
      const el = ref.current;
      if (el) {
        el.focus();
        el.setSelectionRange(el.value.length, el.value.length);
      }
    };
    window.addEventListener("storage", onStorage);
    window.addEventListener("focus", onFocus);
    onFocus();
    return () => {
      window.removeEventListener("storage", onStorage);
      window.removeEventListener("focus", onFocus);
    };
  }, []);

  useEffect(() => {
    if (text) localStorage.setItem(DRAFT_KEY, text);
    else localStorage.removeItem(DRAFT_KEY);
    // Grow with the text, up to the panel's height.
    const el = ref.current;
    if (el) {
      el.style.height = "auto";
      el.style.height = `${el.scrollHeight}px`;
    }
  }, [text]);

  const save = async () => {
    const t = text.trim();
    if (!t || saving) return;
    setSaving(true);
    try {
      // The main window appends it when open (through the editor, if today's
      // entry is on screen); with no main window this one writes it.
      const delivered = isMyGo() && (await Quick.submit(t));
      if (!delivered) await captureToJournal(t);
      setText("");
      await hide();
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="quick">
      <div className="quick-head">
        <span>记到日记</span>
        <span className="quick-date">{friendlyDate(date)}</span>
      </div>
      <textarea
        ref={ref}
        className="quick-input"
        value={text}
        rows={1}
        placeholder="写点什么"
        title="↵ 记下　⇧↵ 换行　esc 收起"
        spellCheck={false}
        onChange={(e) => setText(e.target.value)}
        onKeyDown={(e) => {
          if (e.nativeEvent.isComposing) return; // Enter picks the IME candidate
          if (e.key === "Enter" && !e.shiftKey) {
            e.preventDefault();
            void save();
          } else if (e.key === "Escape") {
            e.preventDefault();
            void hide();
          }
        }}
      />
    </div>
  );
}
