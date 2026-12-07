// Transient messages. Plain ones go to the window's own toasts (Editor.Toast);
// those with an action, such as 撤销, show at the bottom of the page.
import { useEffect, useRef, useState } from "react";
import { create } from "zustand";
import { X } from "lucide-react";
import { Editor } from "../mygo";
import { inApp } from "../lib/env";

interface Toast {
  id: number;
  message: string;
  action?: { label: string; run: () => void | Promise<void> };
  tone?: "error";
}

interface ToastState {
  toasts: Toast[];
  dismiss(id: number): void;
}

const useToasts = create<ToastState>((set) => ({
  toasts: [],
  dismiss: (id) => set((s) => ({ toasts: s.toasts.filter((t) => t.id !== id) })),
}));

let next = 1;

/** Shows a message; with an action such as 撤销 it stays a little longer. */
export function toast(message: string, opts: Omit<Toast, "id" | "message"> = {}) {
  if (!opts.action && inApp()) {
    void Editor.toast(message);
    return;
  }
  const t: Toast = { id: next++, message, ...opts };
  // One at a time reads calmer than a stack; the newest replaces the rest.
  useToasts.setState({ toasts: [t] });
}

export function undoToast(message: string, undo: () => void | Promise<void>) {
  toast(message, { action: { label: "撤销", run: undo } });
}

export function Toaster() {
  const toasts = useToasts((s) => s.toasts);
  return (
    <div className="toaster" aria-live="polite">
      {toasts.map((t) => (
        <ToastItem key={t.id} toast={t} />
      ))}
    </div>
  );
}

function ToastItem({ toast: t }: { toast: Toast }) {
  const dismiss = useToasts((s) => s.dismiss);
  const [leaving, setLeaving] = useState(false);
  const timer = useRef<number | undefined>(undefined);

  const close = () => {
    setLeaving(true);
    window.setTimeout(() => dismiss(t.id), 160);
  };
  const arm = () => {
    clearTimeout(timer.current);
    timer.current = window.setTimeout(close, t.action ? 5000 : 3000);
  };

  useEffect(() => {
    arm();
    return () => clearTimeout(timer.current);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  return (
    <div
      className={"toast" + (leaving ? " leaving" : "") + (t.tone === "error" ? " error" : "")}
      onMouseEnter={() => clearTimeout(timer.current)}
      onMouseLeave={arm}
    >
      <span className="toast-msg">{t.message}</span>
      {t.action && (
        <button
          className="toast-action"
          onClick={async () => {
            close();
            await t.action!.run();
          }}
        >
          {t.action.label}
        </button>
      )}
      <button className="toast-close" onClick={close} title="关闭">
        <X size={13} />
      </button>
    </div>
  );
}
