// Quick capture: thoughts typed in the floating panel (⌥Space) land at the end
// of today's journal, each starting with the time it was written. Go sends
// them here (events.quickNote) so that a page showing today's journal appends
// them through its editor: written to the database behind its back, the
// editor's next save would put back the document without them. With no such
// page, Go writes them to the store itself.
import type { Editor, JSONContent } from "@tiptap/react";
import { today } from "../../lib/date";
import { captured } from "./captured";

/** Appends nodes after the last block, taking the place of a trailing empty line. */
export function appendToEditor(editor: Editor, nodes: JSONContent[]) {
  const doc = editor.state.doc;
  const end = doc.content.size;
  const last = doc.lastChild;
  const from = last && last.type.name === "paragraph" && last.content.size === 0 ? end - last.nodeSize : end;
  editor.commands.insertContentAt({ from, to: end }, nodes);
}

/** The journal open in this page's editor, by date. */
const openEditors = new Map<string, (nodes: JSONContent[]) => void>();

export function registerJournalEditor(date: string, append: (nodes: JSONContent[]) => void) {
  openEditors.set(date, append);
  return () => {
    if (openEditors.get(date) === append) openEditors.delete(date);
  };
}

/** Appends a captured thought when this page shows today's journal; reports whether it did. */
export function captureToJournal(text: string): boolean {
  if (!text.trim()) return false;
  const open = openEditors.get(today());
  if (!open) return false;
  open(captured(text).nodes);
  return true;
}
