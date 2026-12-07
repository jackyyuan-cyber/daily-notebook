// A Markdown file put into a note can become the note's text or stay a file:
// a small menu where it landed asks which.
import { create } from "zustand";
import { FileText, Paperclip } from "lucide-react";
import { PopupMenu } from "../common";

export type MdChoice = "render" | "attach";

interface Ask {
  x: number;
  y: number;
  count: number;
  resolve(choice: MdChoice | null): void;
}

const useAsk = create<{ ask: Ask | null }>(() => ({ ask: null }));

/** Asks at a point; null when the menu is dismissed (nothing should be inserted). */
export function chooseMarkdown(at: { x: number; y: number }, count: number): Promise<MdChoice | null> {
  return new Promise((resolve) => {
    useAsk.getState().ask?.resolve(null); // a newer drop replaces the question
    useAsk.setState({ ask: { ...at, count, resolve } });
  });
}

// PopupMenu closes before it runs the item, so the dismissal waits a tick:
// the item's answer gets there first, and a promise only settles once.
function close() {
  const ask = useAsk.getState().ask;
  if (!ask) return;
  useAsk.setState({ ask: null });
  queueMicrotask(() => ask.resolve(null));
}

/** Mounted once (App): shows the question while there is one. */
export function MarkdownChoice() {
  const ask = useAsk((s) => s.ask);
  if (!ask) return null;
  return (
    <PopupMenu
      x={ask.x}
      y={ask.y}
      onClose={close}
      items={[
        {
          label: "作为正文",
          icon: FileText,
          hint: ask.count > 1 ? `${ask.count} 个文件` : undefined,
          onClick: () => ask.resolve("render"),
        },
        { label: "作为附件", icon: Paperclip, onClick: () => ask.resolve("attach") },
      ]}
    />
  );
}
